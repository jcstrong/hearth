package widgetproxy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
)

// upstreamFunc adapts a function to Upstream.
type upstreamFunc func(ctx context.Context, appID, name string) (string, error)

func (f upstreamFunc) WidgetUpstream(ctx context.Context, appID, name string) (string, error) {
	return f(ctx, appID, name)
}

// muxFor mounts the proxy the way S7 will: GET /w/{app_id}/{name}.
func muxFor(h http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("GET /w/{app_id}/{name}", h)
	return mux
}

func doGet(t *testing.T, mux *http.ServeMux, path string, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Result()
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInjectKit(t *testing.T) {
	link := `<link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=desktop&v=3"><script src="/w/_kit/kit.js?v=1"></script>`
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"after head tag", `<HEAD lang="x"><title>t</title>`, `<HEAD lang="x">` + link + `<title>t</title>`},
		{"no head", `<div>hi</div>`, link + `<div>hi</div>`},
		{"header is not head", `<header>x</header>`, link + `<header>x</header>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(InjectKit([]byte(tc.in), "/w/_kit/kit.css?mode=dark&device=desktop&v=3"))
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestErrorPage(t *testing.T) {
	got := string(ErrorPage("a<b", "dark", "phone", "7"))
	want := `<!doctype html><html><head><link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=phone&v=7"></head><body><div class="w"><div class="capn">暂时无法显示</div><div class="foot">a&lt;b</div></div></body></html>`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFilterHeaders(t *testing.T) {
	src := http.Header{}
	src.Set("Content-Type", "text/html; charset=utf-8")
	src.Add("Set-Cookie", "a=1")
	src.Set("Content-Security-Policy", "default-src 'none'")
	src.Set("Content-Security-Policy-Report-Only", "x")
	src.Set("X-Frame-Options", "DENY")
	src.Set("Strict-Transport-Security", "max-age=1")
	src.Set("Content-Length", "999")
	src.Set("X-Custom", "keep me")
	out := FilterHeaders(src)
	for _, d := range []string{"Set-Cookie", "Content-Security-Policy-Report-Only", "X-Frame-Options", "Strict-Transport-Security", "Content-Length"} {
		if out.Get(d) != "" {
			t.Errorf("%s must be dropped, got %q", d, out.Get(d))
		}
	}
	if out.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("Content-Type must survive, got %q", out.Get("Content-Type"))
	}
	if out.Get("X-Custom") != "keep me" {
		t.Errorf("unknown headers pass through, got %q", out.Get("X-Custom"))
	}
	if got := out.Get("Content-Security-Policy"); got != "sandbox allow-scripts" {
		t.Errorf("CSP = %q", got)
	}
	if got := out.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if got := out.Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache-control = %q", got)
	}
	if got := out.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("referrer-policy = %q", got)
	}
}

// seenRequest records the last request an upstream received.
type seenRequest struct {
	mu           sync.Mutex
	method, path string
	query        string
	header       http.Header
}

func (s *seenRequest) record(r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.method, s.path, s.query = r.Method, r.URL.Path, r.URL.RawQuery
	s.header = r.Header.Clone()
}

func (s *seenRequest) snapshot() (method, path, query string, header http.Header) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.method, s.path, s.query, s.header
}

// newUpstream starts a recording test upstream and returns its base URL.
func newUpstream(t *testing.T, serve func(w http.ResponseWriter, r *http.Request)) (base string, seen *seenRequest) {
	t.Helper()
	seen = &seenRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.record(r)
		serve(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, seen
}

func writeHTML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// fixedUpstream returns an Upstream always answering base.
func fixedUpstream(base string) Upstream {
	return upstreamFunc(func(context.Context, string, string) (string, error) { return base, nil })
}

func TestProxyHTML(t *testing.T) {
	base, _ := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "sid=1")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Content-Security-Policy-Report-Only", "x")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Strict-Transport-Security", "max-age=1")
		writeHTML(w, 200, `<html><head><title>t</title></head><body>hi</body></html>`)
	})
	mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))

	resp := doGet(t, mux, "/w/a/today?mode=dark&device=phone&v=7", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for _, d := range []string{"Set-Cookie", "Content-Security-Policy-Report-Only", "X-Frame-Options", "Strict-Transport-Security"} {
		if resp.Header.Get(d) != "" {
			t.Errorf("%s must be dropped, got %q", d, resp.Header.Get(d))
		}
	}
	if got := resp.Header.Get("Content-Security-Policy"); got != "sandbox allow-scripts" {
		t.Errorf("CSP = %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache-control = %q", got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("referrer-policy = %q", got)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("content-type = %q", got)
	}
	wantLink := `<head><link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=phone&v=7"><script src="/w/_kit/kit.js?v=1"></script>`
	if b := readBody(t, resp); !strings.Contains(b, wantLink) {
		t.Fatalf("body missing injected link %q: %s", wantLink, b)
	}
}

func TestProxyQueryAndHeaders(t *testing.T) {
	base, seen := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		writeHTML(w, 200, "<html><head></head></html>")
	})
	mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))

	resp := doGet(t, mux, "/w/a/today?size=m&device=phone&mode=dark&v=7&r=3&evil=1", map[string]string{
		"Cookie":          "sid=1",
		"Authorization":   "Bearer secret",
		"Accept-Language": "zh",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	readBody(t, resp)
	method, path, query, header := seen.snapshot()
	if method != http.MethodGet {
		t.Errorf("upstream method = %s", method)
	}
	if path != "/hearth/widget/today" {
		t.Errorf("upstream path = %s", path)
	}
	if query != "size=m&device=phone&mode=dark" {
		t.Errorf("upstream query = %s", query)
	}
	if got := header.Get("Cookie"); got != "" {
		t.Errorf("Cookie must not be forwarded, got %q", got)
	}
	if got := header.Get("Authorization"); got != "" {
		t.Errorf("Authorization must not be forwarded, got %q", got)
	}
	if got := header.Get("Accept-Language"); got != "zh" {
		t.Errorf("Accept-Language = %q", got)
	}
	if got := header.Get("User-Agent"); got != "Hearth/test" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestProxyNonHTML(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0, 1, 2, 3}
	base, _ := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Add("Set-Cookie", "sid=1")
		_, _ = w.Write(png)
	})
	mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))

	resp := doGet(t, mux, "/w/a/today?mode=light&v=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "image/png" {
		t.Errorf("content-type = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("headers must still be filtered, cache-control = %q", got)
	}
	if b := readBody(t, resp); b != string(png) {
		t.Fatalf("body changed: %x", b)
	}
}

func TestProxyFailures(t *testing.T) {
	t.Run("upstream 500", func(t *testing.T) {
		base, _ := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			writeHTML(w, 500, "oops")
		})
		mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))
		resp := doGet(t, mux, "/w/a/today?mode=dark&v=2", nil)
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		b := readBody(t, resp)
		if !strings.Contains(b, "widget_upstream_failed") || !strings.Contains(b, "/w/_kit/kit.css") {
			t.Fatalf("error page = %s", b)
		}
		if got := resp.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("content-type = %q", got)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		base, _ := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(500 * time.Millisecond)
			writeHTML(w, 200, "late")
		})
		mux := muxFor(NewHandler(fixedUpstream(base), "test", &http.Client{Timeout: 200 * time.Millisecond}))
		resp := doGet(t, mux, "/w/a/today", nil)
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if b := readBody(t, resp); !strings.Contains(b, "widget_upstream_failed") {
			t.Fatalf("body = %s", b)
		}
	})
	t.Run("too large", func(t *testing.T) {
		base, _ := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(make([]byte, maxWidgetBody+1))
		})
		mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))
		resp := doGet(t, mux, "/w/a/today", nil)
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if b := readBody(t, resp); !strings.Contains(b, "widget_upstream_failed") {
			t.Fatalf("body = %s", b)
		}
	})
	t.Run("redirect not followed", func(t *testing.T) {
		base, _ := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Location", "/login")
			w.WriteHeader(302)
		})
		mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))
		resp := doGet(t, mux, "/w/a/today", nil)
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("status = %d", resp.StatusCode)
		}
	})
	t.Run("404 passes through with injection", func(t *testing.T) {
		base, _ := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			writeHTML(w, 404, `<html><head></head><body>gone</body></html>`)
		})
		mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))
		resp := doGet(t, mux, "/w/a/today?mode=light&v=4", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if b := readBody(t, resp); !strings.Contains(b, "/w/_kit/kit.css?mode=light&device=desktop&v=4") {
			t.Fatalf("body = %s", b)
		}
	})
}

func TestProxyUnknown(t *testing.T) {
	mux := muxFor(NewHandler(upstreamFunc(func(context.Context, string, string) (string, error) {
		return "", herr.New("widget_not_found", "no such widget", "")
	}), "test", nil))
	resp := doGet(t, mux, "/w/ghost/none?mode=dark&v=9", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	b := readBody(t, resp)
	if !strings.Contains(b, "暂时无法显示") || !strings.Contains(b, "widget_not_found") {
		t.Fatalf("error page = %s", b)
	}
	if !strings.Contains(b, "/w/_kit/kit.css?mode=dark&device=desktop&v=9") {
		t.Fatalf("kit link = %s", b)
	}
}

func TestProxyParams(t *testing.T) {
	base, seen := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		writeHTML(w, 200, "<html><head></head></html>")
	})
	mux := muxFor(NewHandler(fixedUpstream(base), "test", nil))

	resp := doGet(t, mux, "/w/a/today?mode=weird&device=tv&size=huge", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	b := readBody(t, resp)
	if !strings.Contains(b, "/w/_kit/kit.css?mode=light&device=desktop&v=0") {
		t.Errorf("kit link = %s", b)
	}
	_, _, query, _ := seen.snapshot()
	if query != "device=desktop&mode=light" {
		t.Errorf("upstream query = %s, want device=desktop&mode=light", query)
	}
}

func TestProxyUpstreamErrorVariants(t *testing.T) {
	mux := muxFor(NewHandler(upstreamFunc(func(context.Context, string, string) (string, error) {
		return "", errors.New("boom")
	}), "test", nil))
	resp := doGet(t, mux, "/w/a/today", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("any upstream lookup error is a 404 page, got %d", resp.StatusCode)
	}
}

// recordingKit renders a minimal kit and records what it was asked for.
type recordingKit struct {
	mode  uikit.Mode
	phone bool
}

func (k *recordingKit) KitCSS(_ context.Context, mode uikit.Mode, phone bool) (string, error) {
	k.mode, k.phone = mode, phone
	css := "/* Hearth widget kit v1 */\n:root{color-scheme:" + string(mode) + ";--x:1;"
	if phone {
		return css + "--pad:12px;--hero:32px}", nil
	}
	return css + "--pad:16px;--hero:40px}", nil
}

func TestKitHandler(t *testing.T) {
	k := &recordingKit{}
	mux := http.NewServeMux()
	mux.Handle("GET /w/_kit/kit.css", NewKitHandler(k))
	prefix := "/* Hearth widget kit v1 */\n:root{color-scheme:"

	resp := doGet(t, mux, "/w/_kit/kit.css?mode=dark&device=desktop&v=3", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/css; charset=utf-8" {
		t.Errorf("content-type = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("cache-control = %q", got)
	}
	if b := readBody(t, resp); !strings.HasPrefix(b, prefix+"dark;--") {
		t.Fatalf("body = %q", b)
	}
	if k.mode != uikit.ModeDark || k.phone {
		t.Errorf("kit saw mode=%v phone=%v", k.mode, k.phone)
	}

	resp = doGet(t, mux, "/w/_kit/kit.css?mode=light&device=phone", nil)
	b := readBody(t, resp)
	if !strings.HasPrefix(b, prefix+"light;--") {
		t.Fatalf("body = %q", b)
	}
	if !strings.Contains(b, "--pad:12px") {
		t.Errorf("phone variant missing --pad:12px: %q", b)
	}
	if k.mode != uikit.ModeLight || !k.phone {
		t.Errorf("kit saw mode=%v phone=%v", k.mode, k.phone)
	}

	// garbage mode/device fall back to light / desktop (D14)
	doGet(t, mux, "/w/_kit/kit.css?mode=x&device=y", nil)
	if k.mode != uikit.ModeLight || k.phone {
		t.Errorf("normalised mode=%v phone=%v", k.mode, k.phone)
	}
}

type errKit struct{}

func (errKit) KitCSS(context.Context, uikit.Mode, bool) (string, error) {
	return "", errors.New("no theme")
}

func TestKitHandlerError(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("GET /w/_kit/kit.css", NewKitHandler(errKit{}))
	resp := doGet(t, mux, "/w/_kit/kit.css?mode=dark", nil)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

type targetResolver func(ctx context.Context, appID, name string) (Target, error)

func (f targetResolver) WidgetUpstream(ctx context.Context, appID, name string) (string, error) {
	t, err := f(ctx, appID, name)
	return t.UpstreamURL, err
}

func (f targetResolver) ResolveWidget(ctx context.Context, appID, name string) (Target, error) {
	return f(ctx, appID, name)
}

func TestServeHostedFileAndPreviewCtx(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "index.html")
	if err := os.WriteFile(entry, []byte(`<!doctype html><html><head></head><body><div class="w">hosted</div></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	base, seen := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		writeHTML(w, http.StatusOK, `<html><head></head><body>up</body></html>`)
	})

	res := targetResolver(func(_ context.Context, appID, name string) (Target, error) {
		if appID == "xiao" && name == "card" {
			return Target{FilePath: entry}, nil
		}
		if appID == "svc" && name == "status" {
			return Target{UpstreamURL: base}, nil
		}
		return Target{}, herr.New("widget_not_found", "missing", "")
	})
	mux := muxFor(NewHandler(res, "1.0", nil))

	resp := doGet(t, mux, "/w/xiao/card?size=m&device=desktop&mode=dark&v=5", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hosted status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Security-Policy"); got != "sandbox allow-scripts" {
		t.Errorf("hosted CSP = %q", got)
	}
	body := readBody(t, resp)
	for _, want := range []string{
		`<base href="/w/xiao/card/">`,
		`<link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=desktop&v=5">`,
		`<script src="/w/_kit/kit.js?v=1"></script>`,
		"hosted",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("hosted body missing %q: %q", want, body)
		}
	}

	// ctx=preview reaches upstream; garbage ctx is ignored.
	resp = doGet(t, mux, "/w/svc/status?size=m&device=desktop&mode=light&ctx=preview", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", resp.StatusCode)
	}
	_, _, query, _ := seen.snapshot()
	if query != "size=m&device=desktop&mode=light&ctx=preview" {
		t.Errorf("preview query = %q", query)
	}
	doGet(t, mux, "/w/svc/status?size=m&device=desktop&mode=light&ctx=evil", nil)
	_, _, query, _ = seen.snapshot()
	if query != "size=m&device=desktop&mode=light" {
		t.Errorf("invalid ctx query = %q", query)
	}
}

func TestKitJSHandler(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("GET /w/_kit/kit.js", NewKitJSHandler())

	resp := doGet(t, mux, "/w/_kit/kit.js?v=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("content-type = %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("cache-control = %q", got)
	}
	body := readBody(t, resp)
	for _, want := range []string{
		"hearth:widget-report", "overflow_x", "overflow_y", "empty",
		"postMessage", "ResizeObserver", "MutationObserver", "hasVisibleSkeleton",
		"measureInnerOverflowY", "data-clip", "webkitLineClamp", "unhandledrejection", "runtime_error",
		"previewBar", "hearth:preview-actions", "hearth:preview-action",
		"hearth:preview-aspect", "setAspect", "resetAspect",
		"hearth:close-preview", "keydown",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("kit.js missing %q", want)
		}
	}

	req, err := http.NewRequest(http.MethodHead, "/w/_kit/kit.js?v=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("HEAD = %d len=%d ct=%q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}

	// Method check inside handler when mounted without method filter.
	rec = httptest.NewRecorder()
	req, _ = http.NewRequest(http.MethodPost, "/w/_kit/kit.js", nil)
	NewKitJSHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST status = %d, want 405", rec.Code)
	}
}

func TestHostedPackageSubfiles(t *testing.T) {
	root := t.TempDir()
	v1Dir := filepath.Join(root, "1")
	v2Dir := filepath.Join(root, "2")
	outside := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{v1Dir, filepath.Join(v2Dir, "img"), filepath.Join(v2Dir, "sub")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(v1Dir, "old.css"):             "/* v1 */",
		filepath.Join(v2Dir, "sub", "card.html"):    `<html><head></head><body>ok</body></html>`,
		filepath.Join(v2Dir, "style.css"):           `body{color:var(--t1)}`,
		filepath.Join(v2Dir, "app.js"):              `console.log(1);`,
		filepath.Join(v2Dir, "img", "a.svg"):        `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
		filepath.Join(v2Dir, "extra.html"):          `<p>sub</p>`,
		filepath.Join(v2Dir, "notes.customunknown"): `raw text`,
	}
	for p, c := range files {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(v2Dir, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	base, _ := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		writeHTML(w, http.StatusOK, `<html><head></head><body>app</body></html>`)
	})

	var handlerUp Upstream = &hostedSubfileUpstream{
		resolve: func(_ context.Context, appID, name string) (Target, error) {
			switch appID + "/" + name {
			case "weather/card":
				return Target{
					FilePath: filepath.Join(v2Dir, "sub", "card.html"),
					RootDir:  v2Dir,
					Entry:    "sub/card.html",
				}, nil
			case "svc/self":
				return Target{UpstreamURL: base}, nil
			}
			return Target{}, herr.New("widget_not_found", "missing", "")
		},
		render: func(_ context.Context, appID, name string, _ TemplateParams) ([]byte, bool, error) {
			if appID == "weather" && name == "tpl" {
				return []byte(templatePage), true, nil
			}
			return nil, false, nil
		},
	}

	mux := http.NewServeMux()
	mux.Handle("GET /w/{app_id}/{name}", NewHandler(handlerUp, "1.0", nil))
	mux.Handle("GET /w/{app_id}/{name}/{path...}", NewFileHandler(handlerUp))

	// Entry page in subdir gets subdir base href.
	entryResp := doGet(t, mux, "/w/weather/card?size=m", nil)
	if entryResp.StatusCode != http.StatusOK {
		t.Fatalf("entry status = %d", entryResp.StatusCode)
	}
	if b := readBody(t, entryResp); !strings.Contains(b, `<base href="/w/weather/card/sub/">`) {
		t.Fatalf("entry missing subdir base tag: %s", b)
	}

	// Valid subfiles: css, js, svg, unknown ext, html subfile.
	for _, tc := range []struct {
		path, wantCT, wantBody, wantCSP string
	}{
		{"/w/weather/card/style.css", "text/css; charset=utf-8", "body{color:var(--t1)}", ""},
		{"/w/weather/card/app.js", "text/javascript; charset=utf-8", "console.log(1);", ""},
		{"/w/weather/card/img/a.svg", "image/svg+xml", "<svg", ""},
		{"/w/weather/card/notes.customunknown", "text/plain; charset=utf-8", "raw text", ""},
		{"/w/weather/card/extra.html", "text/html; charset=utf-8", "<p>sub</p>", "sandbox allow-scripts"},
	} {
		resp := doGet(t, mux, tc.path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status = %d", tc.path, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Type"); got != tc.wantCT {
			t.Errorf("%s: Content-Type = %q, want %q", tc.path, got, tc.wantCT)
		}
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: nosniff = %q", tc.path, got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q", tc.path, got)
		}
		if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy = %q", tc.path, got)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != tc.wantCSP {
			t.Errorf("%s: CSP = %q, want %q", tc.path, got, tc.wantCSP)
		}
		if b := readBody(t, resp); !strings.Contains(b, tc.wantBody) || strings.Contains(b, "kit.js") {
			t.Errorf("%s: unexpected body = %q", tc.path, b)
		}
	}

	// HEAD works on subfiles.
	req, _ := http.NewRequest(http.MethodHead, "/w/weather/card/style.css", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "text/css; charset=utf-8" {
		t.Errorf("HEAD subfile = %d len=%d ct=%q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}

	// Rejections via mux: escaped traversal, symlink, old version, missing, dir, app-hosted, template.
	for _, bad := range []string{
		"/w/weather/card/%2e%2e/secret.txt",
		"/w/weather/card/%2e%2e/1/old.css",
		"/w/weather/card/escape.txt",
		"/w/weather/card/old.css",
		"/w/weather/card/missing.css",
		"/w/weather/card/img",
		"/w/weather/card/",
		"/w/svc/self/style.css",
		"/w/weather/tpl/style.css",
	} {
		resp := doGet(t, mux, bad, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", bad, resp.StatusCode)
		}
		_ = readBody(t, resp)
	}

	// Direct traversal passed to NewFileHandler (without ServeMux path cleaning) is rejected with 404.
	for _, badPath := range []string{
		"../secret.txt",
		"img/../../secret.txt",
		`..\secret.txt`,
		"",
		".",
	} {
		rec = httptest.NewRecorder()
		req, _ = http.NewRequest(http.MethodGet, "/w/weather/card/x", nil)
		req.SetPathValue("app_id", "weather")
		req.SetPathValue("name", "card")
		req.SetPathValue("path", badPath)
		NewFileHandler(handlerUp).ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("direct path %q: status = %d, want 404", badPath, rec.Code)
		}
	}

	// Non-GET/HEAD method rejected.
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec = httptest.NewRecorder()
		req, _ = http.NewRequest(m, "/w/weather/card/style.css", nil)
		req.SetPathValue("app_id", "weather")
		req.SetPathValue("name", "card")
		req.SetPathValue("path", "style.css")
		NewFileHandler(handlerUp).ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status = %d, want 405", m, rec.Code)
		}
	}
}

type hostedSubfileUpstream struct {
	resolve func(ctx context.Context, appID, name string) (Target, error)
	render  func(ctx context.Context, appID, name string, p TemplateParams) ([]byte, bool, error)
}

func (u *hostedSubfileUpstream) WidgetUpstream(ctx context.Context, appID, name string) (string, error) {
	t, err := u.resolve(ctx, appID, name)
	return t.UpstreamURL, err
}

func (u *hostedSubfileUpstream) ResolveWidget(ctx context.Context, appID, name string) (Target, error) {
	return u.resolve(ctx, appID, name)
}

func (u *hostedSubfileUpstream) ResolveTemplate(ctx context.Context, appID, name string, p TemplateParams) ([]byte, bool, error) {
	return u.render(ctx, appID, name, p)
}

func TestPreviewTargetAllowsPopupsInCSP(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "index.html")
	if err := os.WriteFile(entry, []byte("<!doctype html><html><head></head><body>ok</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	subHTML := filepath.Join(dir, "sub.html")
	if err := os.WriteFile(subHTML, []byte("<!doctype html><html><body>sub</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}

	up := &hostedSubfileUpstream{
		resolve: func(_ context.Context, _, name string) (Target, error) {
			return Target{FilePath: entry, RootDir: dir, Entry: "index.html", AllowPopups: name == "preview"}, nil
		},
		render: func(_ context.Context, _, _ string, _ TemplateParams) ([]byte, bool, error) {
			return nil, false, nil
		},
	}

	// Normal card widget keeps strict sandbox allow-scripts.
	reqCard := httptest.NewRequest(http.MethodGet, "/w/plex/card", nil)
	reqCard.SetPathValue("app_id", "plex")
	reqCard.SetPathValue("name", "card")
	recCard := httptest.NewRecorder()
	NewHandler(up, "1.0", nil).ServeHTTP(recCard, reqCard)
	if got := recCard.Header().Get("Content-Security-Policy"); got != widgetSandboxCSP {
		t.Fatalf("card CSP = %q, want %q", got, widgetSandboxCSP)
	}

	// Normal card widget opened with ctx=preview gets previewSandboxCSP (including allow-top-navigation-by-user-activation).
	reqCardPrev := httptest.NewRequest(http.MethodGet, "/w/plex/card?ctx=preview", nil)
	reqCardPrev.SetPathValue("app_id", "plex")
	reqCardPrev.SetPathValue("name", "card")
	recCardPrev := httptest.NewRecorder()
	NewHandler(up, "1.0", nil).ServeHTTP(recCardPrev, reqCardPrev)
	if got := recCardPrev.Header().Get("Content-Security-Policy"); got != previewSandboxCSP {
		t.Fatalf("card preview CSP = %q, want %q", got, previewSandboxCSP)
	}

	// Preview target gets allow-popups + allow-popups-to-escape-sandbox.
	reqPrev := httptest.NewRequest(http.MethodGet, "/w/plex/preview", nil)
	reqPrev.SetPathValue("app_id", "plex")
	reqPrev.SetPathValue("name", "preview")
	recPrev := httptest.NewRecorder()
	NewHandler(up, "1.0", nil).ServeHTTP(recPrev, reqPrev)
	if got := recPrev.Header().Get("Content-Security-Policy"); got != previewSandboxCSP {
		t.Fatalf("preview CSP = %q, want %q", got, previewSandboxCSP)
	}

	// Subfile HTML under preview target also gets previewSandboxCSP.
	reqSub := httptest.NewRequest(http.MethodGet, "/w/plex/preview/sub.html", nil)
	reqSub.SetPathValue("app_id", "plex")
	reqSub.SetPathValue("name", "preview")
	reqSub.SetPathValue("path", "sub.html")
	recSub := httptest.NewRecorder()
	NewFileHandler(up).ServeHTTP(recSub, reqSub)
	if got := recSub.Header().Get("Content-Security-Policy"); got != previewSandboxCSP {
		t.Fatalf("preview subfile CSP = %q, want %q", got, previewSandboxCSP)
	}
}
