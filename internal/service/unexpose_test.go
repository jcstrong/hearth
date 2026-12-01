package service

import (
	"context"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

func TestUnexposeTakesTheEntryAwayAndKeepsTheAppOffTheTailnet(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if p := tn.ports(); len(p) != 2 {
		t.Fatalf("serve ports before = %v, want the app's and the one that was there", p)
	}
	app, err := svc.Apps.Unexpose(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if app.RemoteURL != "" || !app.NoExpose || app.Port != 5199 || app.Kind != "service" {
		t.Fatalf("app after = %+v, want no tailnet address, left out of the automatic exposure, its port kept", app)
	}
	// The entry is gone; the one that was there before is nobody's to touch.
	if p := tn.ports(); len(p) != 1 || p[0] != 5111 {
		t.Fatalf("serve ports after = %v, want only 5111", p)
	}
	if exps, _ := svc.Apps.d.Store.ListExposuresOf(ctx, "demo", store.KindTailscaleServe); len(exps) != 0 {
		t.Fatalf("exposures left = %+v", exps)
	}
	// A reconcile pass does not put it back, and the page says so.
	if err := svc.NewReconciler(time.Hour, time.Hour).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if p := tn.ports(); len(p) != 2 || p[0] == 5199 || p[1] == 5199 {
		t.Fatalf("serve ports after the reconcile = %v, want Hearth's own and 5111, not the app's", p)
	}
	net, err := svc.Network.State(ctx)
	if err != nil || len(net.Apps) != 1 || net.Apps[0].Remote.State != RemoteNoExpose {
		t.Fatalf("network state = %+v (%v), want the app shown as not exposed", net.Apps, err)
	}
	// Asked for again, it gets its tailnet address back and is no longer left out.
	if app, err = svc.Apps.Expose(ctx, "demo"); err != nil || app.RemoteURL != "https://box.tail1.ts.net:5199/" || app.NoExpose {
		t.Fatalf("exposed again = %+v (%v), want the tailnet address and no_expose cleared", app, err)
	}
	if a, _ := svc.Apps.Get(ctx, "demo"); a.RemoteURL == "" || a.NoExpose {
		t.Fatalf("stored after exposing again = %+v", a)
	}
}

func TestUnexposeOnlyForgetsAnEntryChangedByHand(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	// Someone repointed the entry on the app's port.
	sc, _ := tailscale.ParseServeConfig([]byte(tn.raw))
	sc.RemovePort("box.tail1.ts.net", 5199)
	if err := sc.AddHTTPSProxy("box.tail1.ts.net", 5199, "http://127.0.0.1:5200"); err != nil {
		t.Fatal(err)
	}
	raw, _ := sc.Marshal()
	tn.raw = string(raw)
	if _, err := svc.Apps.Unexpose(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	if p := tn.ports(); len(p) != 2 {
		t.Fatalf("serve ports = %v, want the repointed entry left where it is", p)
	}
	if exps, _ := svc.Apps.d.Store.ListExposuresOf(ctx, "demo", store.KindTailscaleServe); len(exps) != 0 {
		t.Fatalf("exposures left = %+v, want the entry forgotten", exps)
	}
	if app, _ := svc.Apps.Get(ctx, "demo"); app.RemoteURL != "" {
		t.Fatalf("app still knows a tailnet address: %+v", app)
	}
}

func TestUnexposeOfAnEntryRemovedByHand(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	sc, _ := tailscale.ParseServeConfig([]byte(tn.raw))
	sc.RemovePort("box.tail1.ts.net", 5199)
	raw, _ := sc.Marshal()
	tn.raw = string(raw)
	if _, err := svc.Apps.Unexpose(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	if p := tn.ports(); len(p) != 1 || p[0] != 5111 {
		t.Fatalf("serve ports = %v, want only 5111", p)
	}
	if exps, _ := svc.Apps.d.Store.ListExposuresOf(ctx, "demo", store.KindTailscaleServe); len(exps) != 0 {
		t.Fatalf("exposures left = %+v", exps)
	}
	// No longer offered a way back: there is nothing to put back.
	net, err := svc.Network.State(ctx)
	if err != nil || net.Apps[0].Remote.State != RemoteNoExpose {
		t.Fatalf("network state = %+v (%v)", net.Apps, err)
	}
}

func TestUnexposeRefusesWhatIsNotHearthsToTake(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback, 5198: netprobe.Loopback})
	ctx := context.Background()
	st := svc.Apps.d.Store
	builtin := store.App{ID: "system", HostID: "local", Name: "System", Kind: "builtin", Owner: "hearth", Source: "builtin", Status: "active", Managed: true, CreatedAt: 1, UpdatedAt: 1}
	manual := store.App{ID: "notes", HostID: "local", Name: "Notes", Kind: "link", Owner: "user", Source: "discovered", Status: "active",
		RemoteURL: "https://box.tailnet-name.ts.net:8443/", URL: "https://box.tailnet-name.ts.net:8443/", CreatedAt: 1, UpdatedAt: 1}
	quiet := store.App{ID: "quiet", HostID: "local", Name: "Quiet", Kind: "service", Owner: "user", Source: "cli", Status: "active",
		LocalURL: "http://127.0.0.1:5198/", Port: 5198, NoExpose: true, NotifyKey: "quietkey", CreatedAt: 1, UpdatedAt: 1}
	for _, a := range []store.App{builtin, manual, quiet} {
		if err := st.InsertApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, code string }{
		{"nope", "app_not_found"},
		{"system", "not_exposable"},
		{"notes", "serve_entry_manual"},
		{"quiet", "not_exposed"},
	} {
		if _, err := svc.Apps.Unexpose(ctx, tc.id); code(err) != tc.code {
			t.Errorf("%s: err = %v, want %s", tc.id, err, tc.code)
		}
	}
	// The address of the link was left alone, and so was the serve config.
	if a, _ := st.GetApp(ctx, "notes"); a.RemoteURL != manual.RemoteURL {
		t.Errorf("the link lost its address: %+v", a)
	}
	if p := tn.ports(); len(p) != 2 {
		t.Errorf("serve ports = %v, want nothing touched", p)
	}

	// With an entry on record, Tailscale has to be usable: the entry may
	// still be served while Hearth cannot reach tailscaled to take it away.
	tn.down = true
	if _, err := svc.Apps.Unexpose(ctx, "demo"); code(err) != "tailscale_unavailable" {
		t.Errorf("Tailscale down: err = %v, want tailscale_unavailable", err)
	}
	if a, _ := st.GetApp(ctx, "demo"); a.RemoteURL == "" || a.NoExpose {
		t.Errorf("the app was changed while nothing could be taken away: %+v", a)
	}
	if exps, _ := st.ListExposuresOf(ctx, "demo", store.KindTailscaleServe); len(exps) != 1 {
		t.Errorf("exposures = %+v, want the record kept", exps)
	}
}

func TestUnexposeFallsBackToHTTPDirectTailnet(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.tn.ips = []string{"100.90.80.9"}
	e.svc.Apps.d.Prober = fakeProber{8333: netprobe.AllInterfaces, 8334: netprobe.Loopback}
	e.src.listeners = []discover.Listen{
		{Port: 8333, Bind: discover.BindAll},
		{Port: 8334, Bind: discover.BindLoopback},
	}
	e.dial["127.0.0.1:8333"] = true
	e.dial["127.0.0.1:8334"] = true

	e.seed(t, store.App{
		ID: "allif", Name: "All Interfaces", Kind: "link", Source: "discovered",
		URL: "http://192.168.1.10:8333/", LocalURL: "http://127.0.0.1:8333/",
		RemoteURL: "http://100.90.80.9:8333/", Port: 8333,
	})
	e.seed(t, store.App{
		ID: "loop", Name: "Loopback Only", Kind: "link", Source: "discovered",
		URL: "http://127.0.0.1:8334/", LocalURL: "http://127.0.0.1:8334/", Port: 8334,
	})

	if _, err := e.svc.Apps.Expose(bg, "allif"); err != nil {
		t.Fatalf("Expose allif: %v", err)
	}
	if _, err := e.svc.Apps.Expose(bg, "loop"); err != nil {
		t.Fatalf("Expose loop: %v", err)
	}

	// Unexpose on BindAll falls back to http://<Tailscale_IP>:<port>/.
	appAll, err := e.svc.Apps.Unexpose(bg, "allif")
	if err != nil {
		t.Fatalf("Unexpose allif: %v", err)
	}
	if appAll.RemoteURL != "http://100.90.80.9:8333/" || appAll.NoExpose {
		t.Fatalf("allif after Unexpose = %+v, want http://100.90.80.9:8333/ and no_expose=false", appAll)
	}
	if c, err := e.svc.UI.AppContext(bg, "allif"); err != nil || !c.CanExpose {
		t.Fatalf("allif can_expose after Unexpose = %v (err %v), want true", c.CanExpose, err)
	}

	// Unexpose on BindLoopback clears remote_url.
	appLoop, err := e.svc.Apps.Unexpose(bg, "loop")
	if err != nil {
		t.Fatalf("Unexpose loop: %v", err)
	}
	if appLoop.RemoteURL != "" || appLoop.NoExpose {
		t.Fatalf("loop after Unexpose = %+v, want empty remote_url and no_expose=false", appLoop)
	}
}
