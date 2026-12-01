package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/icons"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// V1 route tests (批次计划 S7): happy paths, status codes, the ping event,
// favicon injection and the /w/ fallback.

// errOutlet fails deliveries for one named device (the "bad" device of the
// notify shapes); every other device succeeds.
type errOutlet struct {
	mu         sync.Mutex
	failDevice string
}

func (e *errOutlet) Send(_ context.Context, d outlet.Device, _ outlet.Message) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failDevice != "" && d.Name == e.failDevice {
		return errors.New("bark: HTTP 500")
	}
	return nil
}

func (e *errOutlet) failOn(name string) {
	e.mu.Lock()
	e.failDevice = name
	e.mu.Unlock()
}

// fakeDiscover stands in for /proc and the Docker socket.
type fakeDiscover struct {
	listens    []discover.Listen
	procs      map[uint64]discover.Proc
	containers []discover.Container
}

func (f *fakeDiscover) Listeners(context.Context) ([]discover.Listen, error) { return f.listens, nil }
func (f *fakeDiscover) Processes(context.Context) (map[uint64]discover.Proc, error) {
	return f.procs, nil
}
func (f *fakeDiscover) Containers(context.Context) ([]discover.Container, error) {
	return f.containers, nil
}
func (f *fakeDiscover) Probe(context.Context, string) (discover.Probe, error) {
	return discover.Probe{HTML: true, Status: 200, Title: "OpenClaw Gateway"}, nil
}
func (f *fakeDiscover) LANIPv4() string { return "192.168.1.10" }

// v1Env bundles the handler under test with its store and fakes.
type v1Env struct {
	srv    *httptest.Server
	svc    *service.Services
	st     *store.Store
	probes prober
	disc   *fakeDiscover
	out    *errOutlet
}

func newV1Env(t *testing.T) *v1Env {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	probes := prober{5199: netprobe.Loopback, 6000: netprobe.AllInterfaces}
	disc := &fakeDiscover{
		listens: []discover.Listen{{Port: 18789, Bind: "loopback", Inodes: []uint64{41001}}},
		procs:   map[uint64]discover.Proc{41001: {Name: "node"}},
		containers: []discover.Container{
			{Name: "jellyfin", Image: "jellyfin/jellyfin:latest",
				Ports: []discover.ContainerPort{{Public: 8096, Bind: "all"}}},
			{Name: "immich_server", Image: "ghcr.io/immich-app/immich-server:release",
				Ports: []discover.ContainerPort{{Public: 2283, Bind: "all"}}},
		},
	}
	fo := &errOutlet{}
	keySeq := 0
	svc := service.New(service.Deps{
		Store:    st,
		Tailnet:  &memTailnet{raw: "{}"},
		Outlet:   fo,
		Prober:   probes,
		Icons:    icons.New(st, t.TempDir()),
		Discover: disc,
		DataDir:  t.TempDir(), // static publishing installs under <DataDir>/static
		NewKey:   func() string { keySeq++; return fmt.Sprintf("testkey%d", keySeq) },
		// fixed at local noon so default quiet hours (00:30-07:30) never apply
		Now: func() time.Time { return time.Date(2026, 11, 16, 12, 0, 0, 0, time.Local) },
	})
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &v1Env{srv: srv, svc: svc, st: st, probes: probes, disc: disc, out: fo}
}

func portOf(t *testing.T, raw string) int {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func post(t *testing.T, url string) (int, []byte) {
	t.Helper()
	return do(t, http.MethodPost, url, "")
}

// writeBigZip writes a one-entry zip whose single file is size bytes of zeros
// (small on disk, over the static per-file limit when inflated).
func writeBigZip(path string, size int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "index.html", Method: zip.Deflate})
	if err != nil {
		return err
	}
	if _, err := w.Write(bytes.Repeat([]byte{0}, size)); err != nil {
		return err
	}
	return zw.Close()
}

// TestV1Routes walks every V1 route through its happy path and
// checks status, content type and that the JSON parses. /api/events has its
// own test (TestPingEvent).
func TestV1Routes(t *testing.T) {
	env := newV1Env(t)
	base := env.srv.URL
	ctx := context.Background()

	// A real upstream so the /w/ proxy has something to fetch.
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hearth/widget/status" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><head><title>t</title></head><body>ok</body></html>")
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(up.Close)
	upPort := portOf(t, up.URL)
	env.probes[upPort] = netprobe.Loopback

	// a device so notify-test and devices/test have an outlet
	if _, err := env.svc.Notify.AddDevice(ctx, "iphone", "DEVICEKEY123456", ""); err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		check      func(t *testing.T, body []byte)
	}{
		{"publish", "POST", "/api/apps",
			`{"name":"Demo W","id":"demo-w","port":` + strconv.Itoa(upPort) + `}`, 201, jsonCheck},
		{"system info", "GET", "/api/system/info", "", 200, jsonCheck},
		{"ui apps", "GET", "/api/ui/apps", "", 200, jsonCheck},
		{"app context", "GET", "/api/apps/demo-w/context", "", 200, jsonCheck},
		{"meta", "PUT", "/api/apps/demo-w/meta", `{"description":"demo"}`, 200, jsonCheck},
		{"add link", "POST", "/api/apps/link", `{"name":"Immich","url":"http://192.168.1.10:2283/"}`, 201, jsonCheck},
		{"mute", "POST", "/api/apps/demo-w/mute", `{"until":253402300799000}`, 200, jsonCheck},
		{"unmute", "POST", "/api/apps/demo-w/mute", `{"until":null}`, 200, jsonCheck},
		{"rotate key", "POST", "/api/apps/demo-w/notify-key", "", 200, jsonCheck},
		{"notify test", "POST", "/api/apps/demo-w/notify-test", "", 200, jsonCheck},
		{"candidates", "GET", "/api/candidates", "", 200, jsonCheck},
		{"scan", "POST", "/api/discovery/scan", "", 200, jsonCheck},
		{"adopt", "POST", "/api/candidates/port:18789/adopt", "", 201, jsonCheck},
		{"candidate icon", "GET", "/api/candidates/docker:jellyfin:8096/icon", "", 200, svgCheck},
		{"recent", "GET", "/api/notifications/recent", "", 200, jsonCheck},
		{"seen", "POST", "/api/notifications/seen", `{"up_to_id":1}`, 200, jsonCheck},
		{"devices get", "GET", "/api/notify/devices", "", 200, jsonCheck},
		{"devices post", "POST", "/api/notify/devices", `{"name":"pixel","key":"DEVICEKEY654321"}`, 201, jsonCheck},
		{"devices test", "POST", "/api/notify/devices/test", "", 200, jsonCheck},
		{"device delete", "DELETE", "/api/notify/devices/pixel", "", 200, jsonCheck},
		{"dnd get", "GET", "/api/notify/dnd", "", 200, jsonCheck},
		{"dnd put", "PUT", "/api/notify/dnd", `{"enabled":true,"start":"01:00","end":"06:00"}`, 200, jsonCheck},
		{"settings get", "GET", "/api/settings", "", 200, jsonCheck},
		{"settings put", "PUT", "/api/settings", `{"display_name":"家里的服务器"}`, 200, jsonCheck},
		{"diagnostics", "GET", "/api/diagnostics", "", 200, jsonCheck},
		{"iconlib search", "GET", "/api/iconlib?q=imm", "", 200, jsonCheck},
		{"iconlib icon", "GET", "/api/iconlib/immich", "", 200, svgCheck},
		{"kit css", "GET", "/w/_kit/kit.css?mode=dark&device=phone", "", 200, kitCheck},
		{"delete app", "DELETE", "/api/apps/immich", "", 200, jsonCheck},
		{"deleted apps", "GET", "/api/deleted-apps", "", 200, jsonCheck},
		{"restore app", "POST", "/api/apps/immich/restore", "", 200, jsonCheck},
		{"delete candidate", "DELETE", "/api/candidates/docker:jellyfin:8096", "", 200, jsonCheck},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			code, body := do(t, s.method, base+s.path, s.body)
			if code != s.wantStatus {
				t.Fatalf("status = %d want %d body = %s", code, s.wantStatus, body)
			}
			s.check(t, body)
		})
	}

	// The trash, end to end: the deleted link is listed until it is restored,
	// the deleted candidate is listed in its turn and leaves the candidate
	// list; neither can be restored or deleted twice.
	code, body := get(t, base+"/api/deleted-apps")
	if code != 200 || !strings.Contains(string(body), `"id":"jellyfin"`) || !strings.Contains(string(body), `"deleted_at"`) {
		t.Fatalf("deleted apps = %d %s", code, body)
	}
	if strings.Contains(string(body), `"id":"immich"`) {
		t.Fatalf("the restored link is still listed: %s", body)
	}
	code, body = post(t, base+"/api/apps/jellyfin/restore")
	if code != 200 || !strings.Contains(string(body), `"kind":"link"`) || !strings.Contains(string(body), `"source":"discovered"`) {
		t.Fatalf("restore = %d %s", code, body)
	}
	code, _ = post(t, base+"/api/apps/immich/restore")
	if code != 404 {
		t.Fatalf("restore twice = %d", code)
	}
	code, _ = do(t, "DELETE", base+"/api/candidates/docker:jellyfin:8096", "")
	if code != 409 {
		t.Fatalf("delete candidate twice = %d", code)
	}
	code, body = get(t, base+"/api/candidates")
	if code != 200 || !strings.Contains(string(body), `"app_id":"jellyfin"`) {
		t.Fatalf("candidates after restore = %d %s", code, body)
	}

	// /api/notify needs the bearer key; the rotate step invalidated the
	// publish key, so rotate once more and use that.
	code, body = post(t, base+"/api/apps/demo-w/notify-key")
	if code != 200 {
		t.Fatalf("notify-key status = %d body = %s", code, body)
	}
	var keyOut struct {
		Key string `json:"notify_key"`
	}
	if err := json.Unmarshal(body, &keyOut); err != nil || keyOut.Key == "" {
		t.Fatalf("notify-key body = %s (%v)", body, err)
	}
	req, _ := http.NewRequest("POST", base+"/api/notify", strings.NewReader(`{"title":"t"}`))
	req.Header.Set("Authorization", "Bearer "+keyOut.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	nb, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("notify status = %d body = %s", resp.StatusCode, nb)
	}

	// The widget proxy fetches the real upstream and injects the kit link
	// with the request's mode, device and v.
	ws := []service.WidgetDecl{{Name: "status", Sizes: []uikit.Size{"s", "m"}}}
	if _, err := env.svc.UI.SetMeta(ctx, service.ActorUser, "demo-w", service.AppMetaPatch{Widgets: &ws}, false); err != nil {
		t.Fatal(err)
	}
	code, body = get(t, base+"/w/demo-w/status?size=m&device=desktop&mode=dark&v=3")
	if code != 200 {
		t.Fatalf("widget proxy status = %d body = %s", code, body)
	}
	if !strings.Contains(string(body), `<link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=desktop&v=3">`) {
		t.Fatalf("kit link not injected: %s", body)
	}

	// expose happy path: adopt a candidate whose local port is really
	// listening, then expose the link to the (in-memory) tailnet
	candID := "port:" + strconv.Itoa(upPort)
	if err := env.st.UpsertCandidates(ctx, time.Now().UnixMilli(), []store.CandidateRow{{
		ID: candID, Source: "port", Port: upPort, Bind: "loopback", Name: "Live",
		LocalURL:  "http://127.0.0.1:" + strconv.Itoa(upPort) + "/",
		FirstSeen: time.Now().UnixMilli(), LastSeen: time.Now().UnixMilli(),
	}}); err != nil {
		t.Fatal(err)
	}
	code, body = post(t, base+"/api/candidates/"+candID+"/adopt")
	if code != 201 {
		t.Fatalf("adopt live status = %d body = %s", code, body)
	}
	code, body = post(t, base+"/api/apps/live/expose")
	if code != 200 {
		t.Fatalf("expose status = %d body = %s", code, body)
	}
	if !strings.Contains(string(body), `"kind":"link"`) ||
		!strings.Contains(string(body), `"remote_url":"https://box.ts.net:`) {
		t.Fatalf("expose body = %s", body)
	}
}

func jsonCheck(t *testing.T, body []byte) {
	t.Helper()
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("body is not JSON: %s (%v)", body, err)
	}
}

func svgCheck(t *testing.T, body []byte) {
	t.Helper()
	if !bytes.Contains(body, []byte("<svg")) {
		t.Fatalf("expected SVG, got %q", body)
	}
}

func kitCheck(t *testing.T, body []byte) {
	t.Helper()
	if !bytes.HasPrefix(body, []byte("/* Hearth widget kit v1 */")) {
		t.Fatalf("kit.css body = %q", body)
	}
}

// TestV1Status checks the V1 REST status codes.
func TestV1Status(t *testing.T) {
	env := newV1Env(t)
	base := env.srv.URL
	ctx := context.Background()

	if _, err := env.svc.Apps.Publish(ctx, service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{Name: "Immich", URL: "http://192.168.1.10:2283/"}); err != nil {
		t.Fatal(err)
	}
	if err := env.st.InsertApp(ctx, store.App{ID: "sys", HostID: "local", Name: "机器状态", Kind: "builtin",
		Owner: "hearth", Source: "builtin", Status: "active", CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	bigZip := t.TempDir() + "/big.zip"
	if err := writeBigZip(bigZip, 20*1024*1024+1); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		fn   func() (int, []byte)
		code string
		want int
	}{
		{"invalid_url", func() (int, []byte) {
			return do(t, "POST", base+"/api/apps/link", `{"name":"x","url":"ftp://h/"}`)
		}, "invalid_url", 400},
		{"app_already_exists_for_url", func() (int, []byte) {
			return do(t, "POST", base+"/api/apps/link", `{"name":"Immich Dup","url":"http://192.168.1.10:2283/"}`)
		}, "app_already_exists_for_url", 409},
		{"widget_size_taken", func() (int, []byte) {
			return do(t, "PUT", base+"/api/apps/demo/meta", `{"widgets":[{"name":"a","sizes":["m"]},{"name":"b","sizes":["m","l"]}]}`)
		}, "widget_size_taken", 409},
		{"candidate_not_found", func() (int, []byte) {
			return post(t, base+"/api/candidates/nope/adopt")
		}, "candidate_not_found", 404},
		{"app_builtin", func() (int, []byte) {
			return do(t, "DELETE", base+"/api/apps/sys", "")
		}, "app_builtin", 409},
		{"static_too_large", func() (int, []byte) {
			return do(t, "POST", base+"/api/apps",
				`{"name":"big","static_path":`+strconv.Quote(bigZip)+`,"no_expose":true}`)
		}, "static_too_large", 413},
		{"not_exposable", func() (int, []byte) {
			return post(t, base+"/api/apps/immich/expose")
		}, "not_exposable", 409},
		{"invalid_settings", func() (int, []byte) {
			return do(t, "PUT", base+"/api/settings", `{"display_name":"`+strings.Repeat("名", 41)+`"}`)
		}, "invalid_settings", 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := tc.fn()
			got := errCode(t, body)
			if code != tc.want {
				t.Fatalf("status = %d want %d (%s)", code, tc.want, body)
			}
			if got != tc.code {
				t.Fatalf("code = %s want %s (body %s)", got, tc.code, body)
			}
		})
	}
}

// errCode reads the error code from either body shape: the wrapped
// {"error":{...}} of the M1 routes or the flat V1/M3 UI body.
func errCode(t *testing.T, body []byte) string {
	t.Helper()
	var wrapped errorBody
	if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Error.Code != "" {
		return wrapped.Error.Code
	}
	var flat struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &flat); err != nil || flat.Code == "" {
		t.Fatalf("body is not an error object: %s", body)
	}
	return flat.Code
}

func TestPingEvent(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st})
	h := &handler{svc: svc, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		bus: service.NewEventBus(), heartbeat: 20 * time.Millisecond}
	srv := httptest.NewServer(http.HandlerFunc(h.events))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %s", ct)
	}
	buf := &bytes.Buffer{}
	_, _ = io.Copy(buf, resp.Body) // stops when the context cancels
	if !strings.Contains(buf.String(), "event: ping\ndata: {}\n") {
		t.Fatalf("no ping event within 100ms: %q", buf.String())
	}
}

func TestFaviconInjection(t *testing.T) {
	env := newV1Env(t)
	ctx := context.Background()
	fav := "lib:immich"
	if _, err := env.svc.UI.SetSettings(ctx, service.ActorUser, service.SettingsPatch{Favicon: &fav}, false); err != nil {
		t.Fatal(err)
	}
	withMarker := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(
		"<!doctype html><html><head><!--hearth:favicon--></head><body>hi</body></html>")}}
	srv := httptest.NewServer(NewHandlerWith(env.svc, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{Static: withMarker}))
	t.Cleanup(srv.Close)
	code, body := get(t, srv.URL+"/")
	if code != 200 {
		t.Fatalf("status = %d", code)
	}
	if want := `<link rel="icon" href="/api/iconlib/immich">`; !strings.Contains(string(body), want) {
		t.Fatalf("favicon link missing: %s", body)
	}

	plain := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(
		"<!doctype html><html><head><title>x</title></head></html>")}}
	srv2 := httptest.NewServer(NewHandlerWith(env.svc, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{Static: plain}))
	t.Cleanup(srv2.Close)
	_, body2 := get(t, srv2.URL+"/")
	if strings.Contains(string(body2), "rel=\"icon\"") {
		t.Fatalf("page without the marker must stay unchanged: %s", body2)
	}
}

func TestWFallback(t *testing.T) {
	env := newV1Env(t)
	code, body := do(t, http.MethodPost, env.srv.URL+"/w/x/y", "")
	if code != 404 {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var e errorBody
	if err := json.Unmarshal(body, &e); err != nil || e.Error.Code != "not_found" {
		t.Fatalf("body = %s (%v)", body, err)
	}
	if strings.Contains(string(body), "<!doctype html") {
		t.Fatalf("/w/ must not fall back to index.html: %s", body)
	}
}

func TestWidgetRoutesOnLinkApp(t *testing.T) {
	env := newV1Env(t)
	ctx := context.Background()
	if _, err := env.svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{
		Name: "小爱音箱", URL: "https://ubuntu.tail.ts.net:58090/",
	}); err != nil {
		t.Fatal(err)
	}
	apps, _ := env.svc.Apps.List(ctx)
	id := apps[0].ID

	// PUT embed widget directly on a link app
	code, body := do(t, http.MethodPut, env.srv.URL+"/api/apps/"+id+"/widgets/player",
		`{"source":"embed","sizes":["m"],"refresh":86400,"embed":{"url":"https://ubuntu.tail.ts.net:58090/static/default/index.html"}}`)
	if code != 200 || !strings.Contains(string(body), `"source":"embed"`) {
		t.Fatalf("put embed: status=%d body=%s", code, body)
	}

	// PUT Hearth-hosted page widget on link app & fetch via /w/{app_id}/{name}
	code, body = do(t, http.MethodPut, env.srv.URL+"/api/apps/"+id+"/widgets/panel",
		`{"source":"page","sizes":["l"],"html":"<!doctype html><html><head></head><body><div class=\"w\">ok</div></body></html>"}`)
	if code != 200 || !strings.Contains(string(body), `"hosting":"hearth"`) {
		t.Fatalf("put hosted page: status=%d body=%s", code, body)
	}
	code, body = get(t, env.srv.URL+"/w/"+id+"/panel?size=l&device=desktop&mode=dark&v=1")
	if code != 200 || !strings.Contains(string(body), `/w/_kit/kit.css?mode=dark&device=desktop&v=1`) {
		t.Fatalf("get hosted /w/: status=%d body=%s", code, body)
	}

	// DELETE widget
	code, body = do(t, http.MethodDelete, env.srv.URL+"/api/apps/"+id+"/widgets/panel", "")
	if code != 200 || strings.Contains(string(body), `"name":"panel"`) {
		t.Fatalf("delete widget: status=%d body=%s", code, body)
	}
}
