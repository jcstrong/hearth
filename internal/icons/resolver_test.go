package icons

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
)

// ---- test helpers ----

type fakeLib struct {
	aliases map[string]string // normalized name/id -> slug
	icons   map[string]string // slug -> svg body
}

func (f fakeLib) Match(id, name string) string {
	for _, k := range []string{id, name} {
		k = strings.ToLower(strings.Join(strings.Fields(k), ""))
		if slug, ok := f.aliases[k]; ok {
			return slug
		}
	}
	return ""
}

func (f fakeLib) Icon(slug string) ([]byte, string, bool) {
	b, ok := f.icons[slug]
	if !ok {
		return nil, "", false
	}
	sum := sha256.Sum256([]byte(b))
	return []byte(b), hex.EncodeToString(sum[:])[:16], true
}

func testResolver(t *testing.T) *Resolver {
	t.Helper()
	r := newResolver(t.TempDir())
	r.lib = fakeLib{aliases: map[string]string{}, icons: map[string]string{}}
	return r
}

func (r *Resolver) withDefs(raw map[string]string) *Resolver {
	r.defOf = func(_ context.Context, appID string) (string, error) {
		return raw[appID], nil
	}
	return r
}

func app(id, name string) service.App {
	return service.App{ID: id, Name: name}
}

var (
	pngMagic = []byte("\x89PNG\r\n\x1a\n")
	icoMagic = []byte("\x00\x00\x01\x00\x00\x00")
)

func pngBytes(tag string) []byte { return append(append([]byte{}, pngMagic...), []byte(tag)...) }

func dataURI(b []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
}

func errCode(t *testing.T, err error) string {
	t.Helper()
	var he *herr.Error
	if !errors.As(err, &he) {
		t.Fatalf("error %v is not an herr.Error", err)
	}
	return he.Code
}

// freedPort returns a loopback port with nothing listening on it.
func freedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

// awaitQuiet waits until every background refresh goroutine has finished, so
// none of them outlives the test: a goroutine fetching after srv.Close() logs
// a connection-refused warning during whichever test runs next.
func awaitQuiet(t *testing.T, r *Resolver) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r.refMu.Lock()
		quiet := len(r.busy) == 0
		r.refMu.Unlock()
		if quiet {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("background refresh still running after 3s")
}

// ---- source priority ----

func TestMetaPriorityDefBeatsAppIconBeatsLib(t *testing.T) {
	r := testResolver(t)
	png := pngBytes("explicit")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(png)
	}))
	defer srv.Close()
	r.lib = fakeLib{
		aliases: map[string]string{"app-a": "jellyfin"},
		icons:   map[string]string{"jellyfin": "<svg>j</svg>"},
	}
	r.withDefs(map[string]string{"app-a": `{"src":"` + srv.URL + `/logo.png"}`})

	meta, err := r.Meta(context.Background(), app("app-a", "App A"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Type != "image" || meta.Src != srv.URL+"/logo.png" {
		t.Fatalf("uncached def URL should be served raw, got %q (%s)", meta.Src, meta.Type)
	}

	// warm the cache via File, then Meta must point at the local endpoint
	f, err := r.File(context.Background(), app("app-a", "App A"), "")
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Data) != string(png) {
		t.Fatalf("File returned %q", f.Data)
	}
	meta, err = r.Meta(context.Background(), app("app-a", "App A"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("/api/apps/app-a/icon?v=%s", etagOf(png))
	if meta.Src != want {
		t.Fatalf("cached def URL should be local, got %q want %q", meta.Src, want)
	}

	// without a def, app.icon wins over the library
	meta, err = r.Meta(context.Background(), service.App{ID: "app-b", Name: "App B", Icon: srv.URL + "/i.png"})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Type != "image" {
		t.Fatalf("app.icon should produce an image, got %s", meta.Type)
	}
	// both Meta calls above started background refreshes; let them finish
	// while the server is still up (see awaitQuiet).
	awaitQuiet(t, r)
}

func TestMetaDefEmojiAndDataURI(t *testing.T) {
	r := testResolver(t).withDefs(map[string]string{
		"e1": `{"src":"🔥"}`,
		"e2": `{"src":"` + dataURI(pngBytes("d")) + `"}`,
	})
	meta, _ := r.Meta(context.Background(), app("e1", "Emoji One"))
	if meta.Type != "emoji" || meta.Emoji != "🔥" || meta.Src != "" {
		t.Fatalf("emoji def: %+v", meta)
	}
	uri := dataURI(pngBytes("d"))
	meta, _ = r.Meta(context.Background(), app("e2", "Data Two"))
	if meta.Type != "image" || meta.Src != uri {
		t.Fatalf("data URI def: %+v", meta)
	}
	f, err := r.File(context.Background(), app("e2", "Data Two"), "")
	if err != nil || f.ContentType != "image/png" || string(f.Data) != string(pngBytes("d")) || f.ETag != etagOf(pngBytes("d")) {
		t.Fatalf("data URI File: %+v %v", f, err)
	}
	// an emoji has no image bytes
	if _, err := r.File(context.Background(), app("e1", "Emoji One"), ""); errCode(t, err) != "icon_not_found" {
		t.Fatalf("emoji File error = %v", err)
	}
}

func TestMetaDefDarkMonoGlyphOverlay(t *testing.T) {
	r := testResolver(t).withDefs(map[string]string{
		"a": `{"src":"🔥","dark":"` + dataURI(pngBytes("k")) + `","mono":"<svg/>","glyph":"X"}`,
	})
	// dark/mono only carry through when the stored ref is usable; mono is not
	// a URL or data URI here, so it must not break anything.
	meta, err := r.Meta(context.Background(), app("a", "Whatever"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Emoji != "🔥" || meta.Glyph.Char != "X" {
		t.Fatalf("overlay: %+v", meta)
	}
	f, err := r.File(context.Background(), app("a", "Whatever"), "dark")
	if err != nil || f.ContentType != "image/png" {
		t.Fatalf("dark variant: %+v %v", f, err)
	}
	if _, err := r.File(context.Background(), app("a", "Whatever"), "mono"); err == nil {
		t.Fatal("unusable mono ref should not be served")
	}
}

func TestMetaLibMatchByIdAndName(t *testing.T) {
	r := testResolver(t)
	r.lib = fakeLib{
		aliases: map[string]string{"jellyfin": "jellyfin", "homeassistant": "home-assistant", "hass": "home-assistant"},
		icons:   map[string]string{"jellyfin": "<svg>j</svg>", "home-assistant": "<svg>h</svg>"},
	}
	meta, _ := r.Meta(context.Background(), app("jellyfin", "Whatever"))
	if !strings.HasPrefix(meta.Src, "/api/apps/jellyfin/icon?v=") || meta.Type != "image" {
		t.Fatalf("by id: %+v", meta)
	}
	meta, _ = r.Meta(context.Background(), app("x-1", "Home Assistant"))
	if !strings.HasPrefix(meta.Src, "/api/apps/x-1/icon?v=") {
		t.Fatalf("by name: %+v", meta)
	}
	f, err := r.File(context.Background(), app("x-1", "Home Assistant"), "")
	if err != nil || f.ContentType != "image/svg+xml" || string(f.Data) != "<svg>h</svg>" {
		t.Fatalf("lib File: %+v %v", f, err)
	}
}

// ---- home page discovery ----

func discoveryServer(t *testing.T, html string, files map[string]string, hits *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if hits != nil {
			atomic.AddInt32(hits, 1)
		}
		switch req.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(html))
		default:
			if b, ok := files[req.URL.Path]; ok {
				_, _ = w.Write([]byte(b))
				return
			}
			http.NotFound(w, req)
		}
	}))
}

func portOf(srv *httptest.Server) int {
	i := strings.LastIndex(srv.URL, ":")
	n, _ := strconv.Atoi(srv.URL[i+1:])
	return n
}

func TestMetaDiscoveryViaLinkIcon(t *testing.T) {
	var hits int32
	svg := "<svg xmlns=\"http://www.w3.org/2000/svg\"/>"
	srv := discoveryServer(t,
		`<html><head><link rel="icon" href="/icon.svg"></head><body></body></html>`,
		map[string]string{"/icon.svg": svg}, &hits)
	defer srv.Close()

	r := testResolver(t)
	appA := service.App{ID: "demo-a", Name: "Demo A", Port: portOf(srv)}
	meta, err := r.Meta(context.Background(), appA)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Type != "image" || !strings.HasPrefix(meta.Src, "/api/apps/demo-a/icon?v=") {
		t.Fatalf("discovery meta: %+v", meta)
	}
	f, err := r.File(context.Background(), appA, "")
	if err != nil || f.ContentType != "image/svg+xml" || string(f.Data) != svg {
		t.Fatalf("discovery File: %+v %v", f, err)
	}
	if f.ETag != etagOf([]byte(svg)) {
		t.Fatalf("etag %q", f.ETag)
	}
	// the probe result is cached: a second listing must not hit the server
	before := atomic.LoadInt32(&hits)
	meta, _ = r.Meta(context.Background(), appA)
	if !strings.HasPrefix(meta.Src, "/api/apps/demo-a/icon?v=") {
		t.Fatalf("cached discovery: %+v", meta)
	}
	if atomic.LoadInt32(&hits) != before {
		t.Fatalf("server was probed again (%d → %d hits)", before, atomic.LoadInt32(&hits))
	}
}

func TestDiscoveryPrefersLargestManifestIcon(t *testing.T) {
	small := pngBytes("small")
	big := pngBytes("big")
	html := `<head>
		<link rel="shortcut icon" href="/favicon-16.png" sizes="16x16">
		<link rel="manifest" href="/manifest.webmanifest">
	</head>`
	manifest := `{"icons":[
		{"src":"/icons/48.png","sizes":"48x48","type":"image/png"},
		{"src":"/icons/512.png","sizes":"512x512","type":"image/png"}
	]}`
	files := map[string]string{
		"/favicon-16.png":       string(small),
		"/manifest.webmanifest": manifest,
		"/icons/48.png":         string(pngBytes("48")),
		"/icons/512.png":        string(big),
	}
	srv := discoveryServer(t, html, files, nil)
	defer srv.Close()

	r := testResolver(t)
	appA := service.App{ID: "demo", Name: "Demo", Port: portOf(srv)}
	f, err := r.File(context.Background(), appA, "")
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Data) != string(big) {
		t.Fatalf("largest manifest icon not chosen: %q", f.Data)
	}
}

func TestDiscoverySkipsExternalLinksAndUsesFavicon(t *testing.T) {
	ico := append(append([]byte{}, icoMagic...), []byte("ico")...)
	html := `<head><link rel="icon" href="https://cdn.example.com/x.png"></head>`
	srv := discoveryServer(t, html, map[string]string{"/favicon.ico": string(ico)}, nil)
	defer srv.Close()

	r := testResolver(t)
	appA := service.App{ID: "demo", Name: "Demo", Port: portOf(srv)}
	meta, err := r.Meta(context.Background(), appA)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Type != "image" || !strings.HasPrefix(meta.Src, "/api/apps/demo/icon?v=") {
		t.Fatalf("favicon fallback: %+v", meta)
	}
	f, err := r.File(context.Background(), appA, "")
	if err != nil || f.ContentType != "image/x-icon" {
		t.Fatalf("favicon File: %+v %v", f, err)
	}
}

func TestDiscoveryMissIsCached(t *testing.T) {
	r := testResolver(t)
	appA := service.App{ID: "dead", Name: "Dead Port", Port: freedPort(t)}
	meta, err := r.Meta(context.Background(), appA)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Type != "glyph" {
		t.Fatalf("dead app should fall back to glyph: %+v", meta)
	}
	e := r.entry(appA, "")
	if e == nil || !e.Miss {
		t.Fatalf("miss not recorded: %+v", e)
	}
	meta, _ = r.Meta(context.Background(), appA)
	if meta.Type != "glyph" {
		t.Fatalf("second listing should use the cached miss: %+v", meta)
	}
}

func TestNoIconAnywhereIsGlyph(t *testing.T) {
	r := testResolver(t)
	meta, err := r.Meta(context.Background(), app("plain", "Plain App"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Type != "glyph" || meta.Glyph.Char != "P" {
		t.Fatalf("glyph fallback: %+v", meta)
	}
	if _, err := r.File(context.Background(), app("plain", "Plain App"), ""); errCode(t, err) != "icon_not_found" {
		t.Fatalf("File error = %v", err)
	}
}

// ---- cache invalidation ----

func TestCacheInvalidatedByUpdatedAtAndTTL(t *testing.T) {
	var hits int32
	srv := discoveryServer(t, `<link rel="icon" href="/i.png">`,
		map[string]string{"/i.png": string(pngBytes("v1"))}, &hits)
	defer srv.Close()

	now := time.Unix(1700000000, 0)
	r := testResolver(t)
	r.now = func() time.Time { return now }
	appA := service.App{ID: "demo", Name: "Demo", Port: portOf(srv), UpdatedAt: 10}
	if _, err := r.File(context.Background(), appA, ""); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != 2 { // GET / + GET /i.png
		t.Fatalf("hits = %d", got)
	}

	// same app state: served from cache
	if _, err := r.File(context.Background(), appA, ""); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("cache not used, hits = %d", got)
	}

	// updated_at moved: probe again
	appA.UpdatedAt = 11
	if _, err := r.File(context.Background(), appA, ""); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != 4 {
		t.Fatalf("updated_at should invalidate, hits = %d", got)
	}

	// 24 h passed: probe again
	now = now.Add(25 * time.Hour)
	if _, err := r.File(context.Background(), appA, ""); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != 6 {
		t.Fatalf("TTL should invalidate, hits = %d", got)
	}
}

// ---- async refresh does not block Meta ----

func TestMetaExternalURLTriggersBackgroundWarm(t *testing.T) {
	png := pngBytes("warm")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(png)
	}))
	defer srv.Close()

	r := testResolver(t).withDefs(map[string]string{"a": `{"src":"` + srv.URL + `/x.png"}`})
	meta, err := r.Meta(context.Background(), app("a", "Warm Me"))
	if err != nil {
		t.Fatal(err)
	}
	if meta.Src != srv.URL+"/x.png" {
		t.Fatalf("first Meta should serve the raw URL: %+v", meta)
	}
	// the background refresh eventually warms the cache
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if e := r.entry(app("a", "Warm Me"), ""); e != nil && !e.Miss {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	e := r.entry(app("a", "Warm Me"), "")
	if e == nil || e.Miss {
		t.Fatal("background refresh did not warm the cache")
	}
	meta, _ = r.Meta(context.Background(), app("a", "Warm Me"))
	if want := "/api/apps/a/icon?v=" + etagOf(png); meta.Src != want {
		t.Fatalf("warmed Meta = %q want %q", meta.Src, want)
	}
}

// The page is not always the root of the service: a mihomo controller
// answers 401 JSON there and serves its dashboard, the only page that
// advertises its icon, under /ui/.
func TestDiscoveryUsesThePagePath(t *testing.T) {
	svg := "<svg xmlns=\"http://www.w3.org/2000/svg\"/>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/ui/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><link rel="icon" href="icon.svg"></head><body></body></html>`))
		case "/ui/icon.svg":
			_, _ = w.Write([]byte(svg))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Unauthorized"}`))
		}
	}))
	defer srv.Close()

	r := testResolver(t)
	port := portOf(srv)
	app := service.App{ID: "controller", Name: "Dashboard", Port: port, LocalURL: "http://127.0.0.1:" + strconv.Itoa(port) + "/ui/"}
	meta, err := r.Meta(context.Background(), app)
	if err != nil || meta.Type != "image" || !strings.HasPrefix(meta.Src, "/api/apps/controller/icon?v=") {
		t.Fatalf("discovery meta: %+v %v", meta, err)
	}
	f, err := r.File(context.Background(), app, "")
	if err != nil || string(f.Data) != svg {
		t.Fatalf("discovery File: %+v %v", f, err)
	}
	awaitQuiet(t, r)
}
