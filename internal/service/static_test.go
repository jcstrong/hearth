package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
	"github.com/jcstrong/hearth/internal/uikit"
)

// newStaticSvc is newSvc plus a DataDir and a settable static port range.
var staticKeySeq int

// staticKeys returns a generator of distinct keys (apps.notify_key is UNIQUE).
func staticKeys() func() string {
	return func() string {
		staticKeySeq++
		return "testkey" + strconv.Itoa(staticKeySeq)
	}
}

func newStaticSvc(t *testing.T, pr fakeProber, ports [2]int) (*Services, *fakeTailnet, *store.Store, string) {
	t.Helper()
	dataDir := t.TempDir()
	tn := newFakeTailnet(existing)
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{
		Store: st, Prober: pr, Tailnet: tn, PortPool: [2]int{8443, 8445},
		Now: func() time.Time { return time.Unix(1000, 0) }, NewKey: staticKeys(),
		DataDir: dataDir, StaticPorts: ports,
	})
	return svc, tn, st, dataDir
}

func siteDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func seedPortApp(t *testing.T, st *store.Store, id string, port int) {
	t.Helper()
	err := st.InsertApp(bg, store.App{
		ID: id, HostID: "local", Name: id, Kind: "service", Owner: "t", Source: "cli",
		Status: "active", Port: port, CreatedAt: 1, UpdatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func versionDir(dataDir, id string, v int) string {
	return filepath.Join(dataDir, "static", id, strconv.Itoa(v))
}

func TestPublishStaticNew(t *testing.T) {
	svc, _, st, dataDir := newStaticSvc(t, fakeProber{}, [2]int{})
	dir := siteDir(t, map[string]string{
		"index.html":               "<h1>日报</h1>",
		"hearth/widget/today.html": "today",
	})
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "家庭日报", StaticPath: dir, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.Kind != "static" || res.App.Port != 17800 || res.App.LocalURL != "http://127.0.0.1:17800/" {
		t.Fatalf("app = %+v", res.App)
	}
	if res.App.ID != "app-17800" {
		t.Fatalf("a Chinese name with no slug must fall back to app-<port>, got %q", res.App.ID)
	}
	if res.App.StaticVersion != 1 || !res.App.Managed {
		t.Fatalf("app = %+v", res.App)
	}
	if res.NotifyKey == "" || res.Notify == nil {
		t.Fatalf("a new publish returns the key once: %+v", res)
	}
	if b, err := os.ReadFile(filepath.Join(versionDir(dataDir, res.App.ID, 1), "index.html")); err != nil || string(b) != "<h1>日报</h1>" {
		t.Fatalf("index.html = %q err = %v", b, err)
	}
	a, err := st.GetApp(bg, res.App.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.Kind != "static" || a.StaticVersion != 1 || a.Health != "unknown" || !strings.HasPrefix(a.NotifyKey, "testkey") {
		t.Fatalf("stored app = %+v", a)
	}
	if rows, _ := st.Reads().StaticVersions(bg, res.App.ID); len(rows) != 1 || rows[0].Entry != "index.html" {
		t.Fatalf("version rows = %+v", rows)
	}
	notes := strings.Join(res.Notes, "\n")
	if !strings.Contains(notes, "静态页面由 hearth serve 托管；serve 没有运行时页面打不开") ||
		!strings.Contains(notes, "静态页面版本 1") ||
		!strings.Contains(notes, "notify_key is shown only once") {
		t.Fatalf("notes = %v", res.Notes)
	}

	// the second static app gets the next port
	res2, err := svc.Apps.Publish(bg, PublishRequest{Name: "notes", StaticPath: siteDir(t, map[string]string{"index.html": "n"}), NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if res2.App.ID != "notes" || res2.App.Port != 17801 {
		t.Fatalf("second app = %+v", res2.App)
	}
}

func TestPortAllocation(t *testing.T) {
	dir := siteDir(t, map[string]string{"index.html": "x"})

	// 17800 held by a live service app → 17801
	svc, _, st, _ := newStaticSvc(t, fakeProber{}, [2]int{})
	seedPortApp(t, st, "busy", 17800)
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "s", StaticPath: dir, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.Port != 17801 {
		t.Fatalf("port = %d, want 17801", res.App.Port)
	}

	// 17800 answers a probe → 17801
	svc2, _, _, _ := newStaticSvc(t, fakeProber{17800: netprobe.Loopback}, [2]int{})
	res2, err := svc2.Apps.Publish(bg, PublishRequest{Name: "s", StaticPath: dir, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if res2.App.Port != 17801 {
		t.Fatalf("port = %d, want 17801", res2.App.Port)
	}

	// a one-port range that is taken → exhausted
	svc3, _, st3, _ := newStaticSvc(t, fakeProber{}, [2]int{17800, 17800})
	seedPortApp(t, st3, "busy", 17800)
	_, err = svc3.Apps.Publish(bg, PublishRequest{Name: "s", StaticPath: dir, NoExpose: true})
	if code(err) != "static_ports_exhausted" {
		t.Fatalf("err = %v", err)
	}
}

func TestRepublish(t *testing.T) {
	svc, _, st, dataDir := newStaticSvc(t, fakeProber{}, [2]int{})
	first := siteDir(t, map[string]string{"index.html": "v1"})
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "daily", StaticPath: first, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	id, port := res.App.ID, res.App.Port

	second := siteDir(t, map[string]string{"index.html": "v2", "x.css": "c"})
	res2, err := svc.Apps.Publish(bg, PublishRequest{ID: id, Name: "daily", StaticPath: second, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if res2.NotifyKey != "" || res2.Notify != nil {
		t.Fatalf("republish must not return the key again: %+v", res2)
	}
	if res2.App.Port != port || res2.App.StaticVersion != 2 {
		t.Fatalf("republished app = %+v", res2.App)
	}
	if !strings.Contains(strings.Join(res2.Notes, "\n"), "静态页面版本 2（notify key 不变）") {
		t.Fatalf("notes = %v", res2.Notes)
	}
	if b, err := os.ReadFile(filepath.Join(versionDir(dataDir, id, 2), "index.html")); err != nil || string(b) != "v2" {
		t.Fatalf("v2 index.html = %q err = %v", b, err)
	}
	// the notify key itself is untouched
	a, _ := st.GetApp(bg, id)
	if !strings.HasPrefix(a.NotifyKey, "testkey") || a.Port != port {
		t.Fatalf("stored app = %+v", a)
	}

	// two more publishes → versions 3 and 4; only 2, 3, 4 survive
	for i, content := range []string{"v3", "v4"} {
		d := siteDir(t, map[string]string{"index.html": content})
		if _, err := svc.Apps.Publish(bg, PublishRequest{ID: id, Name: "daily", StaticPath: d, NoExpose: true}); err != nil {
			t.Fatalf("publish %d: %v", i+3, err)
		}
	}
	if _, err := os.Stat(versionDir(dataDir, id, 1)); !os.IsNotExist(err) {
		t.Fatal("version 1 directory must be pruned")
	}
	if _, err := os.Stat(versionDir(dataDir, id, 2)); err != nil {
		t.Fatal("version 2 directory must survive")
	}
	rows, _ := st.Reads().StaticVersions(bg, id)
	if len(rows) != 3 || rows[0].Version != 4 || rows[1].Version != 3 || rows[2].Version != 2 {
		t.Fatalf("version rows = %+v", rows)
	}

	sites, err := svc.Apps.StaticSites(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 1 {
		t.Fatalf("sites = %+v", sites)
	}
	want := versionDir(dataDir, id, 4)
	if sites[0].AppID != id || sites[0].Port != port || sites[0].Dir != want || sites[0].Entry != "index.html" {
		t.Fatalf("site = %+v, want dir %s", sites[0], want)
	}
}

func TestPublishStaticErrors(t *testing.T) {
	dir := siteDir(t, map[string]string{"index.html": "x"})
	svc, _, st, _ := newStaticSvc(t, fakeProber{}, [2]int{})
	seedPortApp(t, st, "x", 9000)

	cases := []struct {
		name string
		req  PublishRequest
		want string
	}{
		{"id held by a service app", PublishRequest{ID: "x", Name: "n", StaticPath: dir, NoExpose: true}, "already_exists"},
		{"explicit port", PublishRequest{Name: "n", StaticPath: dir, Port: 1234, NoExpose: true}, "invalid_argument"},
		{"relative path", PublishRequest{Name: "n", StaticPath: "relative/x", NoExpose: true}, "static_path_invalid"},
		{"widget sizes collide", PublishRequest{
			Name: "n", StaticPath: dir, NoExpose: true,
			Widgets: []WidgetDecl{
				{Name: "a", Sizes: []uikit.Size{uikit.SizeM}},
				{Name: "b", Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL}},
			},
		}, "widget_size_taken"},
		{"missing name", PublishRequest{StaticPath: dir, NoExpose: true}, "invalid_argument"},
		{"bad id", PublishRequest{ID: "Bad_ID", Name: "n", StaticPath: dir, NoExpose: true}, "invalid_argument"},
		{"missing source", PublishRequest{Name: "n", StaticPath: filepath.Join(t.TempDir(), "nope"), NoExpose: true}, "static_path_invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Apps.Publish(bg, tc.req)
			if code(err) != tc.want {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
		})
	}
	// an app derived from the name may not collide with a live id either
	seedPortApp(t, st, "collide", 8000)
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "collide", StaticPath: dir, NoExpose: true})
	if err == nil || code(err) != "already_exists" {
		t.Fatalf("err = %v (res %+v), want already_exists", err, res)
	}
}

func TestPublishStaticDataDirMissing(t *testing.T) {
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Prober: fakeProber{}, Tailnet: newFakeTailnet(existing),
		Now: func() time.Time { return time.Unix(1000, 0) }, NewKey: func() string { return "k" }})
	_, err = svc.Apps.Publish(bg, PublishRequest{Name: "n", StaticPath: siteDir(t, map[string]string{"index.html": "x"}), NoExpose: true})
	if code(err) != "store_error" {
		t.Fatalf("err = %v", err)
	}
}

func TestPublishStaticExpose(t *testing.T) {
	svc, tn, _, _ := newStaticSvc(t, fakeProber{}, [2]int{})
	dir := siteDir(t, map[string]string{"index.html": "x"})
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "demo", StaticPath: dir})
	if err != nil {
		t.Fatal(err)
	}
	sc, err := tailscale.ParseServeConfig([]byte(tn.raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := sc.ProxyTarget("box.tail1.ts.net", 17800); got != "http://127.0.0.1:17800" {
		t.Fatalf("serve target = %q", got)
	}
	if res.Exposure == nil || !res.Exposure.Managed || res.Exposure.RemotePort != 17800 {
		t.Fatalf("exposure = %+v", res.Exposure)
	}
	if res.App.RemoteURL != "https://box.tail1.ts.net:17800/" {
		t.Fatalf("remote url = %q", res.App.RemoteURL)
	}
}

func TestTombstoneStatic(t *testing.T) {
	svc, _, st, dataDir := newStaticSvc(t, fakeProber{}, [2]int{})
	dir1 := siteDir(t, map[string]string{"index.html": "v1"})
	if _, err := svc.Apps.Publish(bg, PublishRequest{ID: "x", Name: "x app", StaticPath: dir1, NoExpose: true}); err != nil {
		t.Fatal(err)
	}
	// a leftover marker inside the old version directory
	marker := filepath.Join(versionDir(dataDir, "x", 1), "marker.txt")
	if err := os.WriteFile(marker, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apps.Delete(bg, "x"); err != nil {
		t.Fatal(err)
	}

	dir2 := siteDir(t, map[string]string{"index.html": "v2"})
	res, err := svc.Apps.Publish(bg, PublishRequest{ID: "x", Name: "x app", StaticPath: dir2, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.StaticVersion != 1 || res.App.Port != 17800 {
		t.Fatalf("after a tombstone clear the version restarts at 1: %+v", res.App)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("the old static directory must be removed before reinstalling")
	}
	if rows, _ := st.Reads().StaticVersions(bg, "x"); len(rows) != 1 || rows[0].Version != 1 {
		t.Fatalf("version rows = %+v", rows)
	}
	if b, err := os.ReadFile(filepath.Join(versionDir(dataDir, "x", 1), "index.html")); err != nil || string(b) != "v2" {
		t.Fatalf("fresh index.html = %q err = %v", b, err)
	}
}

func TestPublishStaticDryRun(t *testing.T) {
	svc, tn, st, dataDir := newStaticSvc(t, fakeProber{17800: netprobe.Loopback}, [2]int{})
	dir := siteDir(t, map[string]string{"index.html": "x"})
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "dry", StaticPath: dir, NoExpose: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || res.NotifyKey != "" || res.Notify != nil {
		t.Fatalf("res = %+v", res)
	}
	if res.App.Port != 17801 { // 17800 is listening, dry run still allocates
		t.Fatalf("port = %d", res.App.Port)
	}
	if apps, _ := svc.Apps.List(bg); len(apps) != 0 {
		t.Fatal("dry run must not save the app")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "static")); !os.IsNotExist(err) {
		t.Fatal("dry run must not install files")
	}
	// with exposure the serve plan is computed but nothing is written
	res, err = svc.Apps.Publish(bg, PublishRequest{Name: "dry", StaticPath: dir, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Plan, "17801") || tn.writes != 0 {
		t.Fatalf("plan = %q writes = %d", res.Plan, tn.writes)
	}
	// a dry-run republish reports the next version without touching anything
	if _, err := svc.Apps.Publish(bg, PublishRequest{Name: "wet", StaticPath: dir, NoExpose: true}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.Apps.Publish(bg, PublishRequest{ID: "wet", Name: "wet", StaticPath: dir, NoExpose: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.StaticVersion != 2 {
		t.Fatalf("dry-run republish = %+v", res)
	}
	if rows, _ := st.Reads().StaticVersions(bg, "wet"); len(rows) != 1 || rows[0].Version != 1 {
		t.Fatalf("dry-run republish must not add a version, got %+v", rows)
	}
}

// TestRepublishStaticWorkdir: a code directory given when a static app is
// published again replaces the stored one — it used to be dropped — and one
// left out keeps it; a dry run shows what the version would store.
func TestRepublishStaticWorkdir(t *testing.T) {
	svc, _, st, _ := newStaticSvc(t, fakeProber{}, [2]int{})
	dir := siteDir(t, map[string]string{"index.html": "v1"})
	if _, err := svc.Apps.Publish(bg, PublishRequest{Name: "daily", StaticPath: dir, NoExpose: true, Workdir: "/home/user/src/daily"}); err != nil {
		t.Fatal(err)
	}
	app := func() store.App {
		t.Helper()
		a, err := st.GetApp(bg, "daily")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if app().Workdir != "/home/user/src/daily" {
		t.Fatalf("stored %q", app().Workdir)
	}

	// given again: replaced, and the result says so
	res, err := svc.Apps.Publish(bg, PublishRequest{ID: "daily", Name: "daily", StaticPath: dir, NoExpose: true, Workdir: "/home/user/apps/daily"})
	if err != nil || res.App.Workdir != "/home/user/apps/daily" || res.App.StaticVersion != 2 || app().Workdir != "/home/user/apps/daily" {
		t.Fatalf("republish = %+v, stored %q, err = %v", res.App, app().Workdir, err)
	}

	// left out: kept
	if res, err = svc.Apps.Publish(bg, PublishRequest{ID: "daily", Name: "daily", StaticPath: dir, NoExpose: true}); err != nil || res.App.StaticVersion != 3 || app().Workdir != "/home/user/apps/daily" {
		t.Fatalf("republish without one = %+v, stored %q, err = %v", res.App, app().Workdir, err)
	}

	// a dry run shows the directory the version would store and writes nothing
	if home, herr := os.UserHomeDir(); herr == nil {
		want := filepath.Join(home, "apps/daily")
		if res, err = svc.Apps.Publish(bg, PublishRequest{ID: "daily", Name: "daily", StaticPath: dir, NoExpose: true, Workdir: "~/apps/daily", DryRun: true}); err != nil || res.App.StaticVersion != 4 || res.App.Workdir != want {
			t.Fatalf("dry-run republish = %+v, err = %v", res.App, err)
		}
		if app().StaticVersion != 3 || app().Workdir != "/home/user/apps/daily" {
			t.Fatalf("the dry run wrote version %d, workdir %q", app().StaticVersion, app().Workdir)
		}
	}

	// a relative one is refused, before a version is installed
	if _, err := svc.Apps.Publish(bg, PublishRequest{ID: "daily", Name: "daily", StaticPath: dir, NoExpose: true, Workdir: "apps/daily"}); errCode(err) != "invalid_workdir" {
		t.Fatalf("a relative code directory: %s (%v)", errCode(err), err)
	}
	if app().StaticVersion != 3 {
		t.Fatalf("version %d after the refused publish", app().StaticVersion)
	}
}

func TestPublishServiceWritesKind(t *testing.T) {
	// a local variant of newSvc with distinct notify keys (apps.notify_key is
	// UNIQUE and this test publishes two apps)
	tn := newFakeTailnet(existing)
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{
		Store: st, Prober: fakeProber{5199: netprobe.Loopback, 5198: netprobe.Loopback},
		Tailnet: tn, PortPool: [2]int{8443, 8445},
		Now: func() time.Time { return time.Unix(1000, 0) }, NewKey: staticKeys(),
	})
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "Demo App", Port: 5199, Owner: "openclaw", Source: "mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.Kind != "service" {
		t.Fatalf("kind = %q", res.App.Kind)
	}
	a, err := svc.Apps.Get(bg, "demo-app")
	if err != nil {
		t.Fatal(err)
	}
	if a.Kind != "service" {
		t.Fatalf("stored kind = %q", a.Kind)
	}

	// declarations on a service publish are stored
	ws := []WidgetDecl{{Name: "today", Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL}, Refresh: 600}}
	res2, err := svc.Apps.Publish(bg, PublishRequest{
		Name: "wapp", Port: 5198, NoExpose: true,
		Widgets:      ws,
		Integrations: []Integration{{Name: "API"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2.App.ID != "wapp" {
		t.Fatalf("id = %q", res2.App.ID)
	}
	a2, _ := svc.Apps.Get(bg, "wapp")
	if a2.Widgets != `[{"name":"today","sizes":["m","l"],"refresh":600}]` {
		t.Fatalf("widgets = %s", a2.Widgets)
	}
	if a2.Integrations != `[{"name":"API"}]` {
		t.Fatalf("integrations = %s", a2.Integrations)
	}
	// the declarations round-trip through the parser
	decls := parseWidgets(a2.Widgets)
	b, _ := json.Marshal(decls)
	if string(b) != a2.Widgets {
		t.Fatalf("widgets round-trip = %s", b)
	}
}
