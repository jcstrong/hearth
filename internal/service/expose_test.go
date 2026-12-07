package service

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/discover"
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
	if app.Kind != "link" || app.Managed {
		t.Fatalf("kind = %q managed = %v, want link / false (identity preserved)", app.Kind, app.Managed)
	}
	if app.Port != port {
		t.Fatalf("port = %d, want %d", app.Port, port)
	}
	want := "https://box.tail1.ts.net:" + strconv.Itoa(port) + "/"
	if app.RemoteURL != want {
		t.Fatalf("remote_url = %q, want %q", app.RemoteURL, want)
	}
	if app.URL != "http://192.168.1.10:2283/" {
		t.Fatalf("url must be preserved, got %q", app.URL)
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

func TestExposeUpgradesHTTPDirectTailnetToHTTPS(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.tn.ips = []string{"100.90.80.9"}
	e.svc.Apps.d.Prober = fakeProber{8333: netprobe.AllInterfaces}
	e.src.listeners = []discover.Listen{{Port: 8333, Bind: discover.BindAll}}
	e.src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		return discover.Probe{HTML: true, Status: 200}, nil
	}
	e.dial["127.0.0.1:8333"] = true

	e.seed(t, store.App{
		ID: "ssnm", Name: "SS Node Manager", Kind: "link", Source: "discovered",
		URL: "http://192.168.1.10:8333/", LocalURL: "http://127.0.0.1:8333/",
		RemoteURL: "http://100.90.80.9:8333/", Port: 8333,
	})

	// Before upgrade: can_expose is true for plain HTTP directTailnet.
	if c, err := e.svc.UI.AppContext(bg, "ssnm"); err != nil || !c.CanExpose {
		t.Fatalf("can_expose before upgrade = %v (err %v), want true", c.CanExpose, err)
	}

	app, err := e.svc.Apps.Expose(bg, "ssnm")
	if err != nil {
		t.Fatalf("Expose: %v", err)
	}
	if app.Kind != "link" || app.Managed {
		t.Fatalf("identity changed: kind=%q managed=%v", app.Kind, app.Managed)
	}
	if app.URL != "http://192.168.1.10:8333/" {
		t.Fatalf("url changed: %q", app.URL)
	}
	if app.RemoteURL != "https://box.tailnet-name.ts.net:8443/" {
		t.Fatalf("remote_url = %q, want pool HTTPS URL", app.RemoteURL)
	}
	if got := e.serve().ProxyTarget(remoteDNS, 8443); got != "http://127.0.0.1:8333" {
		t.Fatalf("serve target = %q", got)
	}
	// After upgrade: can_expose is false.
	if c, err := e.svc.UI.AppContext(bg, "ssnm"); err != nil || c.CanExpose {
		t.Fatalf("can_expose after upgrade = %v (err %v), want false", c.CanExpose, err)
	}
}

func TestExposeProxyRejectedRollsBackAndKeepsHTTPDirect(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.tn.ips = []string{"100.90.80.9"}
	e.svc.Apps.d.Prober = fakeProber{8123: netprobe.AllInterfaces}
	e.src.listeners = []discover.Listen{{Port: 8123, Bind: discover.BindAll}}
	e.dial["127.0.0.1:8123"] = true

	const direct = "http://100.90.80.9:8123/"
	e.seed(t, store.App{
		ID: "ha", Name: "Home Assistant", Kind: "link", Source: "discovered",
		URL: "http://192.168.1.10:8123/", LocalURL: "http://127.0.0.1:8123/",
		RemoteURL: direct, Port: 8123,
	})

	// 1. Proxy returns 400 while local returns 200 -> rollback and keep HTTP direct.
	e.src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		if strings.HasPrefix(rawURL, "https://") {
			return discover.Probe{Status: 400}, nil
		}
		return discover.Probe{HTML: true, Status: 200}, nil
	}
	if _, err := e.svc.Apps.Expose(bg, "ha"); code(err) != "serve_proxy_rejected" {
		t.Fatalf("Expose on proxy 400: %v, want serve_proxy_rejected", err)
	}
	if len(e.tn.ports()) != 0 {
		t.Fatalf("serve entry not rolled back: ports = %v", e.tn.ports())
	}
	if a, _ := e.st.GetApp(bg, "ha"); a.RemoteURL != direct {
		t.Fatalf("app remote_url = %q, want %q", a.RemoteURL, direct)
	}
	if exps, _ := e.st.ListExposuresOf(bg, "ha", store.KindTailscaleServe); len(exps) != 0 {
		t.Fatalf("exposures written on rollback: %+v", exps)
	}

	// 2. Proxy probe times out (inconclusive) -> do not false-rollback.
	e.src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		if strings.HasPrefix(rawURL, "https://") {
			return discover.Probe{}, context.DeadlineExceeded
		}
		return discover.Probe{HTML: true, Status: 200}, nil
	}
	app, err := e.svc.Apps.Expose(bg, "ha")
	if err != nil {
		t.Fatalf("Expose on inconclusive timeout: %v", err)
	}
	if app.RemoteURL != "https://box.tailnet-name.ts.net:8443/" {
		t.Fatalf("remote_url = %q", app.RemoteURL)
	}
}

func TestExposeAndUnexposeBypassDeniedCacheAndClearOnSuccess(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.dial["127.0.0.1:8333"] = true
	e.seed(t, store.App{
		ID: "ssnm", Name: "SS Node Manager", Kind: "link", Source: "discovered",
		URL: "http://192.168.1.10:8333/", LocalURL: "http://127.0.0.1:8333/", Port: 8333,
	})

	// Initial write refusal caches deniedAt.
	e.tn.writeDenied = true
	if _, err := e.svc.Apps.Expose(bg, "ssnm"); code(err) != "serve_write_failed" {
		t.Fatalf("first Expose while denied: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetDenied {
		t.Fatalf("state after denial = %q, want denied", ns.Tailscale.State)
	}

	// Operator granted: Expose succeeds immediately and clears deniedAt.
	e.tn.writeDenied = false
	if _, err := e.svc.Apps.Expose(bg, "ssnm"); err != nil {
		t.Fatalf("Expose after operator granted: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetConnected {
		t.Fatalf("state after Expose recovery = %q, want connected", ns.Tailscale.State)
	}

	// Denied again on Unexpose, then granted -> Unexpose succeeds immediately and clears deniedAt.
	e.tn.writeDenied = true
	if _, err := e.svc.Apps.Unexpose(bg, "ssnm"); code(err) != "serve_write_failed" {
		t.Fatalf("Unexpose while denied: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetDenied {
		t.Fatalf("state after Unexpose denial = %q, want denied", ns.Tailscale.State)
	}
	e.tn.writeDenied = false
	if _, err := e.svc.Apps.Unexpose(bg, "ssnm"); err != nil {
		t.Fatalf("Unexpose after operator granted: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetConnected {
		t.Fatalf("state after Unexpose recovery = %q, want connected", ns.Tailscale.State)
	}
}

func TestExposePreservesHTTPRemoteURLInAltURLs(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.tn.ips = []string{"100.64.0.2"}
	e.dial["127.0.0.1:8333"] = true
	e.src.listeners = []discover.Listen{{Port: 8333, Bind: discover.BindAll}}
	e.seed(t, store.App{
		ID: "ssnm", Name: "SS Node Manager", Kind: "link", Source: "discovered",
		URL: "http://192.168.1.10:8333/", LocalURL: "http://127.0.0.1:8333/",
		RemoteURL: "http://100.64.0.2:8333/", Port: 8333,
	})

	app, err := e.svc.Apps.Expose(bg, "ssnm")
	if err != nil {
		t.Fatalf("Expose: %v", err)
	}
	if app.RemoteURL != "https://box.tailnet-name.ts.net:8333/" {
		t.Fatalf("remote_url = %q", app.RemoteURL)
	}
	if len(app.AltURLs) != 1 || app.AltURLs[0] != "http://100.64.0.2:8333/" {
		t.Fatalf("alt_urls after expose = %v, want [http://100.64.0.2:8333/]", app.AltURLs)
	}

	// Unexpose restores the direct HTTP URL as remote_url and removes it from alt_urls.
	unexposed, err := e.svc.Apps.Unexpose(bg, "ssnm")
	if err != nil {
		t.Fatalf("Unexpose: %v", err)
	}
	if unexposed.RemoteURL != "http://100.64.0.2:8333/" {
		t.Fatalf("remote_url after unexpose = %q", unexposed.RemoteURL)
	}
	if len(unexposed.AltURLs) != 0 {
		t.Fatalf("alt_urls after unexpose = %v, want empty", unexposed.AltURLs)
	}
}
