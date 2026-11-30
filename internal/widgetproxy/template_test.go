package widgetproxy

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
)

// templateUpstream is an upstream that renders templates beside proxying the
// pages of the other widgets, and remembers what it was asked.
type templateUpstream struct {
	base       string // where the pages of the other widgets come from
	page       []byte // what it answers a template with
	isTemplate bool
	err        error

	mu    sync.Mutex
	asked int
	last  TemplateParams
	key   string
}

func (u *templateUpstream) WidgetUpstream(context.Context, string, string) (string, error) {
	return u.base, nil
}

func (u *templateUpstream) ResolveTemplate(_ context.Context, appID, name string, p TemplateParams) ([]byte, bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.asked++
	u.last, u.key = p, appID+"/"+name
	return u.page, u.isTemplate, u.err
}

const templatePage = `<!doctype html><html><head><title>t</title></head><body>template</body></html>`

// newTemplateUpstream starts the page source of an upstream that answers every
// template with page.
func newTemplateUpstream(t *testing.T, page string) (*templateUpstream, *seenRequest) {
	t.Helper()
	base, seen := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		writeHTML(w, 200, `<html><head></head><body>upstream</body></html>`)
	})
	return &templateUpstream{base: base, page: []byte(page), isTemplate: true}, seen
}

// TestTemplateIsServed checks that a widget the upstream renders is answered
// with the kit stylesheet injected for the mode and device asked for, under
// the proxy's security headers, for every mode and device class.
func TestTemplateIsServed(t *testing.T) {
	for _, mode := range uikit.Modes() {
		for _, device := range []string{"desktop", "phone"} {
			for _, size := range []string{"s", "m", "l", "xl"} {
				up, seen := newTemplateUpstream(t, templatePage)
				mux := muxFor(NewHandler(up, "test", nil))
				resp := doGet(t, mux, "/w/weather/now?size="+size+"&device="+device+"&mode="+string(mode)+"&v=7", nil)
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("%s/%s/%s: status = %d", mode, device, size, resp.StatusCode)
				}
				want := string(InjectKit([]byte(templatePage), "/w/_kit/kit.css?mode="+string(mode)+"&device="+device+"&v=7"))
				if got := readBody(t, resp); got != want {
					t.Errorf("%s/%s/%s: body = %q, want %q", mode, device, size, got, want)
				}
				if got := resp.Header.Get("Content-Security-Policy"); got != "sandbox allow-scripts" {
					t.Errorf("CSP = %q", got)
				}
				for header, want := range map[string]string{
					"X-Content-Type-Options": "nosniff",
					"Cache-Control":          "no-store",
					"Referrer-Policy":        "no-referrer",
					"Content-Type":           "text/html; charset=utf-8",
				} {
					if got := resp.Header.Get(header); got != want {
						t.Errorf("%s = %q, want %q", header, got, want)
					}
				}
				// The size goes on as asked, xl included: folding it to l is the renderer's.
				if up.last != (TemplateParams{Size: size, Phone: device == "phone", Mode: mode}) || up.key != "weather/now" {
					t.Errorf("asked for %+v of %q, want size %s, phone %v, mode %s of weather/now", up.last, up.key, size, device == "phone", mode)
				}
				if method, _, _, _ := seen.snapshot(); method != "" {
					t.Errorf("the page source was asked (%s) although the widget is a template", method)
				}
			}
		}
	}
}

// TestTemplateParamsAreNormalised checks that only the proxy's normalised
// values reach the renderer.
func TestTemplateParamsAreNormalised(t *testing.T) {
	up, _ := newTemplateUpstream(t, templatePage)
	mux := muxFor(NewHandler(up, "test", nil))
	doGet(t, mux, "/w/weather/now?size=huge&device=tablet&mode=sepia", nil)
	if up.last != (TemplateParams{Size: "", Phone: false, Mode: uikit.ModeLight}) {
		t.Errorf("asked for %+v, want no size, a desktop and light", up.last)
	}
}

// TestTemplateThatIsNoneFallsThrough checks that a widget the upstream does
// not render is proxied as before, asked once.
func TestTemplateThatIsNoneFallsThrough(t *testing.T) {
	up, seen := newTemplateUpstream(t, templatePage)
	up.isTemplate = false
	mux := muxFor(NewHandler(up, "test", nil))
	resp := doGet(t, mux, "/w/svc/today?size=m&device=desktop&mode=dark&v=2", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	b := readBody(t, resp)
	if !strings.Contains(b, "upstream") || !strings.Contains(b, "/w/_kit/kit.css?mode=dark&device=desktop&v=2") || !strings.Contains(b, `<script src="/w/_kit/kit.js?v=1"></script>`) {
		t.Errorf("body = %s, want the upstream page with the kit", b)
	}
	if _, path, _, _ := seen.snapshot(); path != "/hearth/widget/today" {
		t.Errorf("upstream path = %q", path)
	}
	if up.asked != 1 || up.last.Size != "m" {
		t.Errorf("asked %d times, last %+v", up.asked, up.last)
	}
}

// TestTemplateErrors checks what a template that cannot be rendered answers:
// what is not there is not found, anything else is the server's fault; the
// error page is themed like every other.
func TestTemplateErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{herr.New("widget_not_found", "no such widget", ""), http.StatusNotFound, "widget_not_found"},
		{herr.New("app_not_found", "no such app", ""), http.StatusNotFound, "app_not_found"},
		{herr.New("store_error", "database is locked", ""), http.StatusInternalServerError, "store_error"},
		{context.DeadlineExceeded, http.StatusInternalServerError, "internal"},
	}
	for _, tc := range cases {
		up, seen := newTemplateUpstream(t, templatePage)
		up.err = tc.err
		mux := muxFor(NewHandler(up, "test", nil))
		resp := doGet(t, mux, "/w/weather/now?mode=night&v=3", nil)
		if resp.StatusCode != tc.status {
			t.Errorf("%v: status = %d, want %d", tc.err, resp.StatusCode, tc.status)
		}
		if b := readBody(t, resp); !strings.Contains(b, ">"+tc.code+"</div>") || !strings.Contains(b, "/w/_kit/kit.css?mode=night&device=desktop&v=3") {
			t.Errorf("%v: body = %s", tc.err, b)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != "sandbox allow-scripts" {
			t.Errorf("CSP = %q", got)
		}
		if method, _, _, _ := seen.snapshot(); method != "" {
			t.Errorf("the page source was asked (%s) for a template that failed", method)
		}
	}
}

// TestUpstreamWithoutRendererIsUnchanged checks that an upstream that renders
// nothing is served exactly as before: asked for the page, never for a template.
func TestUpstreamWithoutRendererIsUnchanged(t *testing.T) {
	base, seen := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		writeHTML(w, 200, `<html><head></head><body>page</body></html>`)
	})
	resp := doGet(t, muxFor(NewHandler(fixedUpstream(base), "test", nil)), "/w/svc/today", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(readBody(t, resp), "page") {
		t.Errorf("status = %d", resp.StatusCode)
	}
	if method, _, _, _ := seen.snapshot(); method != http.MethodGet {
		t.Errorf("upstream method = %q", method)
	}
}
