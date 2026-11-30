package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/hoststat"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// metricsHost is what the data endpoints read: the frame it is given, and
// whether a collector is said to be running.
type metricsHost struct {
	frame   *hoststat.Frame
	running bool
}

func (h *metricsHost) Latest() *hoststat.Frame { return h.frame }
func (h *metricsHost) Running() bool           { return h.running }
func (h *metricsHost) Run(context.Context)     {}

// builtinServer is a server on a fresh store with the official apps
// registered, and the source of the machine's frames it answers from.
func builtinServer(t *testing.T) (*httptest.Server, *store.Store, *metricsHost) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	host := &metricsHost{}
	svc := service.New(service.Deps{
		Store: st, Tailnet: &memTailnet{raw: "{}"}, Outlet: &fakeOutlet{},
		Now:         func() time.Time { return time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC) },
		HostMetrics: host,
	})
	if err := svc.Apps.EnsureBuiltinApps(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv, st, host
}

// head is the status and headers of a GET.
func head(t *testing.T, url string) (int, http.Header) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, resp.Header
}

// TestOfficialAppsAreRegistered: a store that hearth serve started on holds
// both official apps, and starting again adds nothing.
func TestOfficialAppsAreRegistered(t *testing.T) {
	srv, st, _ := builtinServer(t)
	for range 2 {
		code, body := get(t, srv.URL+"/api/apps")
		if code != http.StatusOK {
			t.Fatalf("status = %d body = %s", code, body)
		}
		var out struct {
			Apps []struct {
				ID     string `json:"id"`
				Name   string `json:"name"`
				Kind   string `json:"kind"`
				Source string `json:"source"`
				Owner  string `json:"owner"`
			} `json:"apps"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Apps) != 2 {
			t.Fatalf("%d apps: %s", len(out.Apps), body)
		}
		seen := map[string]bool{}
		for _, a := range out.Apps {
			seen[a.ID] = true
			if a.Kind != "builtin" || a.Source != "builtin" || a.Owner != "hearth" || a.Name == "" {
				t.Errorf("app %+v is not an official app as registered", a)
			}
		}
		if !seen["system"] || !seen["containers"] {
			t.Errorf("the official apps are not both there: %s", body)
		}
		// What starting again does: the rows stay as they are.
		svc := service.New(service.Deps{Store: st, Now: time.Now})
		if err := svc.Apps.EnsureBuiltinApps(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if apps, err := st.ListApps(context.Background()); err != nil || len(apps) != 2 {
		t.Errorf("%d rows after three starts: %v", len(apps), err)
	}
}

// TestBuiltinMetricsRoute: the data endpoint answers with the app's part of
// the frame, readable from any origin and never cached; an error is readable
// the same way and comes in the herr envelope.
func TestBuiltinMetricsRoute(t *testing.T) {
	srv, _, host := builtinServer(t)

	// An app that is not official, and one that is not there.
	for _, id := range []string{"weather", "nope"} {
		code, body := get(t, srv.URL+"/apps/"+id+"/api/metrics")
		var out struct {
			Error struct{ Code string } `json:"error"`
		}
		if err := json.Unmarshal(body, &out); err != nil || code != http.StatusNotFound || out.Error.Code != "not_found" {
			t.Errorf("%s: status %d, body %s", id, code, body)
		}
		if _, hd := head(t, srv.URL+"/apps/"+id+"/api/metrics"); hd.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s: the error is not readable from another origin: %v", id, hd)
		}
	}

	// A machine that is not Linux.
	host.frame = &hoststat.Frame{Supported: false, Reason: "needs Linux: host metrics are read from /proc (this machine runs darwin)"}
	host.running = true
	code, body := get(t, srv.URL+"/apps/system/api/metrics")
	var env struct {
		Error struct{ Code, Message, FixHint string } `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil || code != http.StatusNotImplemented || env.Error.Code != "metrics_unsupported" ||
		!strings.Contains(env.Error.Message, "needs Linux") {
		t.Fatalf("not Linux: status %d, body %s", code, body)
	}
	_, hd := head(t, srv.URL+"/apps/system/api/metrics")
	if hd.Get("Access-Control-Allow-Origin") != "*" || hd.Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(hd.Get("Content-Type"), "application/json") {
		t.Errorf("headers %v", hd)
	}

	// A frame of an example machine.
	busy := 25.0
	host.frame = &hoststat.Frame{
		At: time.Date(2026, 11, 25, 12, 0, 5, 0, time.UTC), Supported: true, Hostname: "box",
		CPU:    hoststat.CPU{Cores: 2, Percent: &busy},
		Disks:  hoststat.Disks{Mounts: []hoststat.Disk{}},
		Net:    hoststat.Net{Interfaces: []string{}},
		Docker: &hoststat.Docker{State: hoststat.DockerOK},
		Containers: &hoststat.Containers{List: []hoststat.Container{
			{Name: "weather", State: "running", Memory: &hoststat.ContainerMemory{Current: 100, InactiveFile: 30}},
			{Name: "nas", State: "exited"},
		}},
	}
	code, body = get(t, srv.URL+"/apps/system/api/metrics")
	var system map[string]any
	if err := json.Unmarshal(body, &system); err != nil || code != http.StatusOK {
		t.Fatalf("system: status %d, body %s", code, body)
	}
	if system["hostname"] != "box" || system["processes"] != nil || system["disks"] == nil {
		t.Errorf("the machine status's part: %s", body)
	}
	// The containers are the summary: counts and, per container, its name,
	// state and memory; no image, no id.
	if c := system["containers"].(map[string]any); c["running"] != float64(1) || c["stopped"] != float64(1) || c["total"] != float64(2) {
		t.Errorf("the container summary: %s", body)
	} else if list := c["list"].([]any); list[0].(map[string]any)["memory_bytes"] != float64(70) ||
		len(list[1].(map[string]any)) != 2 {
		t.Errorf("the container summary's list: %s", body)
	}

	_, body = get(t, srv.URL+"/apps/containers/api/metrics")
	var containers map[string]any
	if err := json.Unmarshal(body, &containers); err != nil {
		t.Fatal(err)
	}
	if _, has := containers["cpu"]; has {
		t.Errorf("the containers app's part holds the cpu: %s", body)
	}
	if c := containers["containers"].(map[string]any); c["stopped"] != float64(1) {
		t.Errorf("the container list: %s", body)
	} else if list := c["list"].([]any); list[0].(map[string]any)["state"] != "running" {
		t.Errorf("the container list's entries: %s", body)
	}

	// Without Docker: the reason as a code, and in words.
	host.frame = &hoststat.Frame{At: time.Now(), Supported: true, Docker: &hoststat.Docker{State: hoststat.DockerMissing, Detail: "the Docker socket was not found"}}
	code, body = get(t, srv.URL+"/apps/containers/api/metrics")
	var out struct {
		Containers json.RawMessage        `json:"containers"`
		Docker     struct{ State string } `json:"docker"`
	}
	if err := json.Unmarshal(body, &out); err != nil || code != http.StatusOK || len(out.Containers) != 0 || out.Docker.State != "missing" {
		t.Errorf("without docker: status %d, body %s", code, body)
	}

	// The endpoint only reads.
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		code, _ := do(t, m, srv.URL+"/apps/system/api/metrics", "")
		if code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", m, code)
		}
	}
}

// TestBuiltinPageRoute: the full page of an official app comes from the
// binary, with headers that let its own inline script run and nothing else
// in; other paths under /apps/ are not the front end's.
func TestBuiltinPageRoute(t *testing.T) {
	srv, _, _ := builtinServer(t)
	for _, id := range []string{"system", "containers"} {
		resp, err := http.Get(srv.URL + "/apps/" + id + "/")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `data-builtin="`+id+`"`) {
			t.Errorf("%s: status %d, body %s", id, resp.StatusCode, body)
		}
		hd := resp.Header
		if !strings.HasPrefix(hd.Get("Content-Type"), "text/html") || hd.Get("Cache-Control") != "no-cache" ||
			hd.Get("X-Content-Type-Options") != "nosniff" || hd.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers %v", id, hd)
		}
		csp := hd.Get("Content-Security-Policy")
		// The page is of Hearth's own origin and reads its data from it; its
		// own inline script and style run; nothing comes from anywhere else.
		for _, want := range []string{"default-src 'self'", "script-src 'self' 'unsafe-inline'", "style-src 'self' 'unsafe-inline'",
			"connect-src 'self'", "frame-ancestors 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: the policy lacks %q: %s", id, want, csp)
			}
		}
		if strings.Contains(csp, "http:") || strings.Contains(csp, "https:") {
			t.Errorf("%s: the policy lets something in from the network: %s", id, csp)
		}
	}
	// No such app, another file, another method: an error in the herr
	// envelope, never the front end.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/apps/weather/"}, {http.MethodGet, "/apps/system/other.html"}, {http.MethodGet, "/apps/system/api/other"},
		{http.MethodGet, "/apps/system/deeper/"}, {http.MethodPost, "/apps/system/"}, {http.MethodGet, "/apps/"},
	} {
		code, body := do(t, tc.method, srv.URL+tc.path, "")
		if code != http.StatusNotFound || !strings.Contains(string(body), `"error"`) {
			t.Errorf("%s %s: status %d, body %s", tc.method, tc.path, code, body)
		}
	}
	// The front end's fallback is where it was, for every other path.
	code, body := get(t, srv.URL+"/some/front/end/route")
	if code != http.StatusOK || !strings.HasPrefix(strings.TrimSpace(string(body)), "<!doctype html>") {
		t.Errorf("the front end: status %d, body %s", code, body[:min(len(body), 200)])
	}
}

// TestBuiltinWidgetRoute: a size page that ships with Hearth is served like
// any other, with the kit stylesheet of the mode and device asked for, under
// the sandbox policy.
func TestBuiltinWidgetRoute(t *testing.T) {
	srv, _, _ := builtinServer(t)
	for _, tc := range []struct{ path, kit string }{
		{"/w/system/overview?size=m&mode=dark&v=4", `<link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=desktop&v=4">`},
		{"/w/containers/summary?size=l&mode=night&device=phone", `<link rel="stylesheet" href="/w/_kit/kit.css?mode=night&device=phone&v=0">`},
	} {
		code, body := get(t, srv.URL+tc.path)
		if code != http.StatusOK || !strings.Contains(string(body), tc.kit) || !strings.Contains(string(body), `<div class="w">`) {
			t.Errorf("%s: status %d, body %s", tc.path, code, body)
		}
		resp, err := http.Get(srv.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.Header.Get("Content-Security-Policy") != "sandbox allow-scripts" || resp.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: headers %v", tc.path, resp.Header)
		}
	}
	// A page the app does not ship, and a widget of another app under this path.
	for _, path := range []string{"/w/system/summary", "/w/system/nope"} {
		if code, _ := get(t, srv.URL+path); code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, code)
		}
	}
}

// TestBuiltinAppsRoutesKeepTheOldRules: the official apps are listed with
// their size pages, cannot be deleted through any route, and a write that
// would replace one of their pages is refused.
func TestBuiltinAppsRoutesKeepTheOldRules(t *testing.T) {
	srv, _, _ := builtinServer(t)
	code, body := get(t, srv.URL+"/api/ui/apps")
	if code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var apps []struct {
		ID      string                         `json:"id"`
		Kind    string                         `json:"kind"`
		LanPort int                            `json:"lan_port"`
		Icon    struct{ Type, Builtin string } `json:"icon"`
		Widgets []struct {
			Name, Source string
			Page         struct{ Hosting string }
		} `json:"widgets"`
	}
	if err := json.Unmarshal(body, &apps); err != nil || len(apps) != 2 {
		t.Fatalf("%d apps: %v", len(apps), err)
	}
	for _, a := range apps {
		if a.Kind != "builtin" || a.LanPort != 0 || a.Icon.Type != "builtin" || a.Icon.Builtin != a.ID || len(a.Widgets) == 0 {
			t.Errorf("%s: kind %s, port %d, icon %+v, %d widgets", a.ID, a.Kind, a.LanPort, a.Icon, len(a.Widgets))
		}
		for _, w := range a.Widgets {
			if w.Source != "page" || w.Page.Hosting != "builtin" {
				t.Errorf("%s/%s: source %s, hosting %s", a.ID, w.Name, w.Source, w.Page.Hosting)
			}
		}
	}
	for _, path := range []string{"/api/apps/system", "/api/apps/system?keep_serve=true"} {
		if code, body := do(t, http.MethodDelete, srv.URL+path, ""); code != http.StatusConflict || !strings.Contains(string(body), `"app_builtin"`) {
			t.Errorf("DELETE %s: status %d, body %s", path, code, body)
		}
	}
	code, body = do(t, http.MethodPut, srv.URL+"/api/apps/system/meta", `{"widgets":[{"name":"overview","source":"embed","sizes":["s"],"embed":{"url":"http://192.168.1.10:8080/"}}]}`)
	if code != http.StatusConflict || !strings.Contains(string(body), `"widget_builtin"`) {
		t.Errorf("replacing a shipped page: status %d, body %s", code, body)
	}
	code, body = do(t, http.MethodPut, srv.URL+"/api/apps/containers/widgets/notes", `{"source":"template","sizes":["s"],"template":{"kind":"status"}}`)
	if code != http.StatusOK || !strings.Contains(string(body), `"summary"`) {
		t.Errorf("a widget next to the shipped page: status %d, body %s", code, body)
	}
	code, body = do(t, http.MethodDelete, srv.URL+"/api/apps/containers/widgets/summary", "")
	if code != http.StatusConflict || !strings.Contains(string(body), `"widget_builtin"`) {
		t.Errorf("removing a shipped page: status %d, body %s", code, body)
	}
	// First-time open seeds the home screen with system (XL) and containers (L).
	code, body = get(t, srv.URL+"/api/layouts/desktop-horizontal")
	if code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var layout struct {
		Items []struct {
			AppID string `json:"app_id"`
			Size  string `json:"size"`
		} `json:"items"`
		Hidden []string `json:"hidden"`
	}
	if err := json.Unmarshal(body, &layout); err != nil || len(layout.Items) != 2 ||
		layout.Items[0].AppID != "system" || layout.Items[0].Size != "xl" ||
		layout.Items[1].AppID != "containers" || layout.Items[1].Size != "l" || len(layout.Hidden) != 0 {
		t.Errorf("initial layout = %+v, %s", layout, body)
	}
}
