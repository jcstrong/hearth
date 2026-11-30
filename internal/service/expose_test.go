package service

import (
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

func TestExposeLink(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{})
	ctx := bg

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port

	// An adopted-style link: local loopback target plus a LAN url.
	if err := svc.Apps.d.Store.InsertApp(ctx, store.App{
		ID: "immich", HostID: "local", Name: "Immich", Kind: "link", Owner: "user", Source: "discovered",
		Status: "active", URL: "http://192.168.1.10:2283/", LocalURL: "http://127.0.0.1:" + strconv.Itoa(port) + "/",
		Port: port, CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// can_expose is true before exposing, false after.
	if c, err := svc.UI.AppContext(ctx, "immich"); err != nil {
		t.Fatal(err)
	} else if !c.CanExpose {
		t.Fatal("can_expose must be true before exposing")
	}

	app, err := svc.Apps.Expose(ctx, "immich")
	if err != nil {
		t.Fatal(err)
	}
	if app.Kind != "service" || !app.Managed {
		t.Fatalf("kind = %q managed = %v, want service / true", app.Kind, app.Managed)
	}
	if app.Port != port {
		t.Fatalf("port = %d, want %d", app.Port, port)
	}
	want := "https://box.tail1.ts.net:" + strconv.Itoa(port) + "/"
	if app.RemoteURL != want {
		t.Fatalf("remote_url = %q, want %q", app.RemoteURL, want)
	}
	if app.URL != "" {
		t.Fatalf("url must be cleared, got %q", app.URL)
	}
	if app.NotifyKey == "" {
		t.Fatal("exposing a link must mint a notify key")
	}
	exps, err := svc.Apps.d.Store.ListExposuresOf(ctx, "immich", store.KindTailscaleServe)
	if err != nil || len(exps) != 1 || !exps[0].Managed || exps[0].RemotePort != port || exps[0].Target != "http://127.0.0.1:"+strconv.Itoa(port) {
		t.Fatalf("exposures = %+v err = %v", exps, err)
	}
	found := false
	for _, p := range tn.ports() {
		if p == port {
			found = true
		}
	}
	if !found {
		t.Fatalf("serve ports = %v, want %d", tn.ports(), port)
	}
	c, err := svc.UI.AppContext(ctx, "immich")
	if err != nil {
		t.Fatal(err)
	}
	if c.CanExpose {
		t.Fatal("can_expose must be false after exposing")
	}
	// The app now is a service of this machine: it has its access port too.
	if c.App.LanPort != 8500 {
		t.Fatalf("lan_port = %d, want 8500", c.App.LanPort)
	}
}

func TestExposeNotExposable(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := bg

	// A manually added link to another machine: 203.0.113.0/24 is reserved
	// for documentation and is never an address of this one.
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Immich", URL: "http://203.0.113.10:2283/"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Apps.Expose(ctx, "immich")
	if code(err) != "not_exposable" || fixHint(err) != "a link is exposed only when it names a service of this machine, over http" {
		t.Fatalf("manual link: %v (hint %q)", err, fixHint(err))
	}

	// A link to this machine whose service is not running.
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Down", URL: "http://127.0.0.1:2283/"}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Apps.Expose(ctx, "down")
	if code(err) != "not_exposable" || !strings.HasPrefix(err.Error(), "not_exposable: nothing answers at http://127.0.0.1:2283") {
		t.Fatalf("link to a dead service: %v", err)
	}

	// A link that already carries a remote url.
	if err := svc.Apps.d.Store.InsertApp(ctx, store.App{
		ID: "linked", HostID: "local", Name: "Linked", Kind: "link", Owner: "user", Source: "discovered",
		Status: "active", URL: "https://box.tail1.ts.net:2283/", LocalURL: "http://127.0.0.1:2283/",
		RemoteURL: "https://box.tail1.ts.net:2283/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Apps.Expose(ctx, "linked")
	if code(err) != "not_exposable" || fixHint(err) != "already exposed at https://box.tail1.ts.net:2283/" {
		t.Fatalf("remote link: %v (hint %q)", err, fixHint(err))
	}

	// A service published through M1 already has its exposure.
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "d", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Apps.Expose(ctx, "d")
	if code(err) != "not_exposable" || fixHint(err) != "already exposed at https://box.tail1.ts.net:5199/" {
		t.Fatalf("exposed service: %v (hint %q)", err, fixHint(err))
	}
}

func TestExposeStatic(t *testing.T) {
	// Static helper env from S3 (DataDir + port range); publish with
	// --no-expose first, then expose.
	svc, tn, st, dataDir := newStaticSvc(t, fakeProber{}, [2]int{17800, 17899})
	_ = dataDir
	ctx := bg
	dir := siteDir(t, map[string]string{"index.html": "<h1>hi</h1>"})
	if _, err := svc.Apps.Publish(ctx, PublishRequest{
		Name: "日报", StaticPath: dir, NoExpose: true,
		Widgets: []WidgetDecl{{Name: "today", Sizes: []uikit.Size{uikit.SizeM}}},
	}); err != nil {
		t.Fatal(err)
	}
	app, err := svc.Apps.Expose(ctx, "app-17800")
	if err != nil {
		t.Fatal(err)
	}
	if app.Kind != "static" {
		t.Fatalf("kind = %q, exposing a static app must not change it", app.Kind)
	}
	if app.RemoteURL != "https://box.tail1.ts.net:17800/" {
		t.Fatalf("remote_url = %q", app.RemoteURL)
	}
	exps, err := st.ListExposuresOf(ctx, "app-17800", store.KindTailscaleServe)
	if err != nil || len(exps) != 1 || exps[0].Target != "http://127.0.0.1:17800" {
		t.Fatalf("exposures = %+v err = %v", exps, err)
	}
	found := false
	for _, p := range tn.ports() {
		if p == 17800 {
			found = true
		}
	}
	if !found {
		t.Fatalf("serve ports = %v", tn.ports())
	}
}

func TestExposeTailscaleDown(t *testing.T) {
	tn := newFakeTailnet(existing)
	tn.down = true
	svc := newSvc(t, tn, fakeProber{})
	ctx := bg

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	if err := svc.Apps.d.Store.InsertApp(ctx, store.App{
		ID: "immich", HostID: "local", Name: "Immich", Kind: "link", Owner: "user", Source: "discovered",
		Status: "active", URL: "http://192.168.1.10:2283/", LocalURL: "http://127.0.0.1:" + strconv.Itoa(port) + "/",
		Port: port, CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Apps.Expose(ctx, "immich")
	if code(err) != "tailscale_unavailable" {
		t.Fatalf("err = %v", err)
	}
	// The database is untouched.
	app, gerr := svc.Apps.Get(ctx, "immich")
	if gerr != nil {
		t.Fatal(gerr)
	}
	if app.Kind != "link" || app.URL != "http://192.168.1.10:2283/" || app.RemoteURL != "" || app.Managed {
		t.Fatalf("app changed under failure: %+v", app)
	}
	exps, _ := svc.Apps.d.Store.ListExposures(ctx, "immich")
	if len(exps) != 0 {
		t.Fatalf("exposures = %+v", exps)
	}
	if tn.writes != 0 {
		t.Fatalf("serve writes = %d", tn.writes)
	}
}
