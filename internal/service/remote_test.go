package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

const emptyServe = `{}`

// remoteTailnet is fakeTailnet with the knobs the remote reconcile reacts to.
type remoteTailnet struct {
	fakeTailnet
	certs []string
	// writeDenied makes every write answer 403 with tailscaled's own words,
	// as it does for a user who is not the operator while still answering
	// reads.
	writeDenied bool
	// reject makes every write answer with it, as tailscaled does with a
	// config it will not take.
	reject *tailscale.StatusError
}

func (f *remoteTailnet) Status(ctx context.Context) (tailscale.Status, error) {
	st, err := f.fakeTailnet.Status(ctx)
	if err == nil && f.certs != nil {
		st.CertDomains = f.certs
	}
	return st, err
}

func (f *remoteTailnet) SetServeConfig(ctx context.Context, raw []byte, etag string) error {
	switch {
	case f.writeDenied:
		return &tailscale.StatusError{Code: http.StatusForbidden, Body: "serve config denied"}
	case f.reject != nil:
		return f.reject
	}
	return f.fakeTailnet.SetServeConfig(ctx, raw, etag)
}

// remoteEnv is a service over a fresh database and an in-memory tailscaled.
type remoteEnv struct {
	svc  *Services
	st   *store.Store
	tn   *remoteTailnet
	dial mapDialer
	src  *diagSource
}

const remoteDNS = "box.tailnet-name.ts.net."

func newRemoteEnv(t *testing.T, raw string) *remoteEnv {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tn := &remoteTailnet{fakeTailnet: *newFakeTailnet(raw), certs: []string{"box.tailnet-name.ts.net"}}
	tn.dns = remoteDNS
	e := &remoteEnv{st: st, tn: tn, dial: mapDialer{}, src: &diagSource{}}
	keys := 0
	e.svc = New(Deps{
		Store: st, Tailnet: tn, Prober: fakeProber{}, PortPool: [2]int{8443, 8445},
		Now: func() time.Time { return time.Unix(5000, 0) },
		NewKey: func() string {
			keys++
			return fmt.Sprintf("key%02d", keys)
		},
		Discover: e.src, Dial: e.dial.dial, SelfListen: "127.0.0.1:7700", SelfExe: discSelfExe,
		Hostname: func() string { return "box" }, LANIPv4: func() string { return "" },
	})
	return e
}

// pass runs one reconcile, which must go through.
func (e *remoteEnv) pass(t *testing.T) {
	t.Helper()
	if err := e.svc.NewReconciler(time.Hour, time.Hour).Reconcile(bg); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
}

func (e *remoteEnv) state(t *testing.T) NetworkState {
	t.Helper()
	ns, err := e.svc.Network.State(bg)
	if err != nil {
		t.Fatal(err)
	}
	return ns
}

// remoteOf is the tailnet column of one app on the network page.
func remoteOf(t *testing.T, ns NetworkState, id string) AppRemote {
	t.Helper()
	for _, a := range ns.Apps {
		if a.ID == id {
			return a.Remote
		}
	}
	t.Fatalf("app %s is not on the network page: %+v", id, ns.Apps)
	return AppRemote{}
}

// seed stores an app the way Publish or Adopt would have left it.
func (e *remoteEnv) seed(t *testing.T, a store.App) {
	t.Helper()
	a.HostID, a.Status = "local", "active"
	if a.CreatedAt == 0 {
		a.CreatedAt, a.UpdatedAt = 1, 1
	}
	if err := e.st.InsertApp(bg, a); err != nil {
		t.Fatal(err)
	}
}

func (e *remoteEnv) serve() *tailscale.ServeConfig {
	sc, err := tailscale.ParseServeConfig([]byte(e.tn.raw))
	if err != nil {
		panic(err)
	}
	return sc
}

func TestClassifyTailnet(t *testing.T) {
	running := tailscale.Status{BackendState: "Running", CertDomains: []string{"box.ts.net"}}
	running.Self.DNSName = "box.ts.net."
	noCerts := tailscale.Status{BackendState: "Running"}
	noCerts.Self.DNSName = "box.ts.net."
	stopped := tailscale.Status{BackendState: "Stopped", CertDomains: []string{"box.ts.net"}}
	stopped.Self.DNSName = "box.ts.net."
	cases := []struct {
		name  string
		st    tailscale.Status
		err   error
		state string
		code  string
	}{
		{"running", running, nil, TailnetConnected, "<nil or not herr>"},
		{"no certificate domain", noCerts, nil, TailnetNoHTTPS, "tailscale_no_https"},
		{"no node name", tailscale.Status{BackendState: "Running", CertDomains: []string{"box.ts.net"}}, nil, TailnetNoHTTPS, "tailscale_no_https"},
		{"logged out", stopped, nil, TailnetNotRunning, "tailscale_not_running"},
		{"denied", running, fmt.Errorf("%w: access denied", tailscale.ErrDenied), TailnetDenied, "tailscale_denied"},
		{"not installed", tailscale.Status{}, fmt.Errorf("%w: no such file", tailscale.ErrNotInstalled), TailnetUnconfigured, "tailscale_unavailable"},
		{"some other transport error", tailscale.Status{}, errors.New("localapi: EOF"), TailnetUnconfigured, "tailscale_unavailable"},
		{"timeouts are not a refusal", tailscale.Status{}, context.DeadlineExceeded, TailnetUnconfigured, "tailscale_unavailable"},
	}
	for _, tc := range cases {
		l := classifyTailnet(tc.st, tc.err)
		if l.State != tc.state || code(l.Err) != tc.code {
			t.Errorf("%s: state %s code %s, want %s %s", tc.name, l.State, code(l.Err), tc.state, tc.code)
		}
		if tc.err != nil && l.State != TailnetUnconfigured && !errors.Is(l.Err, tailscale.ErrDenied) {
			t.Errorf("%s: the refused cause must stay visible", tc.name)
		}
	}
}

func TestNetworkStateWithoutTailscale(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.seed(t, store.App{ID: "svc", Name: "Service", Kind: "service", Source: "cli", Port: 5199, LocalURL: "http://127.0.0.1:5199/"})
	e.seed(t, store.App{ID: "quiet", Name: "Quiet", Kind: "service", Source: "cli", Port: 5201, LocalURL: "http://127.0.0.1:5201/", NoExpose: true})
	e.seed(t, store.App{ID: "link", Name: "Link", Kind: "link", Source: "discovered", LocalURL: "http://127.0.0.1:8096/"})
	e.seed(t, store.App{ID: "served", Name: "Served", Kind: "link", Source: "discovered", LocalURL: "http://127.0.0.1:8097/", RemoteURL: "https://box.tailnet-name.ts.net:8097/"})
	e.seed(t, store.App{ID: "ext", Name: "Ext", Kind: "link", Source: "manual", URL: "https://example.com/"})
	e.seed(t, store.App{ID: "sys", Name: "System", Kind: "builtin", Source: "builtin"})
	if err := e.st.PublishTx(bg, store.App{ID: "old", HostID: "local", Name: "Old", Kind: "service", Owner: "o", Source: "cli", Status: "active",
		Port: 5300, LocalURL: "http://127.0.0.1:5300", RemoteURL: "https://box.tailnet-name.ts.net:5300/", CreatedAt: 2, UpdatedAt: 2},
		&store.Exposure{ID: "ts:5300", AppID: "old", Kind: store.KindTailscaleServe, RemotePort: 5300, Target: "http://127.0.0.1:5300",
			URL: "https://box.tailnet-name.ts.net:5300/", Managed: true, CreatedAt: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Apps.d.ensureLan(bg); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"svc": RemoteAutoPending, "quiet": RemoteNoExpose, "link": RemoteManualPending, "served": RemoteManual,
		"ext": RemoteExternal, "sys": RemoteSelf, "old": RemoteExposed,
	}
	check := func(t *testing.T, wantState, detail string, https bool) {
		t.Helper()
		ns := e.state(t)
		if ns.Tailscale.State != wantState || ns.Tailscale.HTTPS != https || ns.Serve != nil || ns.Hearth.RemoteState != SelfNone || ns.Hearth.RemoteURL != "" {
			t.Fatalf("tailscale = %+v, serve = %+v, hearth = %+v", ns.Tailscale, ns.Serve, ns.Hearth)
		}
		if !strings.Contains(ns.Tailscale.Detail, detail) {
			t.Errorf("detail = %q, want it to say %q", ns.Tailscale.Detail, detail)
		}
		for id, w := range want {
			if got := remoteOf(t, ns, id).State; got != w {
				t.Errorf("%s: state = %s, want %s", id, got, w)
			}
		}
		if r := remoteOf(t, ns, "old"); !r.Managed || r.Port != 5300 || r.URL != "https://box.tailnet-name.ts.net:5300/" {
			t.Errorf("a recorded entry is still shown: %+v", r)
		}
		if ns.Hearth.Listen != "127.0.0.1:7700" || ns.Hearth.LanReachable || !sameStrings(ns.Hearth.LanAddresses, []string{"http://box:7700/"}) {
			t.Errorf("hearth = %+v", ns.Hearth)
		}
		if ns.CheckedAt != 5000000 || ns.Apps == nil {
			t.Errorf("checked_at = %d, apps = %v", ns.CheckedAt, ns.Apps)
		}
	}

	t.Run("not installed", func(t *testing.T) {
		e.tn.down = true
		check(t, TailnetUnconfigured, "连不上 Tailscale 的本地接口", false)
		if ns := e.state(t); ns.Tailscale.Fix != operatorFix {
			t.Errorf("fix = %q", ns.Tailscale.Fix)
		}
	})
	t.Run("denied", func(t *testing.T) {
		e.tn.down, e.tn.denied = false, true
		// Refused at the first call: nothing about certificates is known.
		check(t, TailnetDenied, "没有权限", false)
		if ns := e.state(t); ns.Tailscale.Fix != operatorFix {
			t.Errorf("fix = %q", ns.Tailscale.Fix)
		}
	})
	t.Run("not running", func(t *testing.T) {
		e.tn.denied, e.tn.state = false, "Stopped"
		check(t, TailnetNotRunning, "登录", true)
		if ns := e.state(t); ns.Tailscale.Fix != "tailscale up" {
			t.Errorf("fix = %q", ns.Tailscale.Fix)
		}
	})
	t.Run("no https", func(t *testing.T) {
		e.tn.state, e.tn.certs = "Running", []string{}
		ns := e.state(t)
		if ns.Tailscale.State != TailnetNoHTTPS || ns.Tailscale.HTTPS || ns.Serve != nil || ns.Tailscale.DNSName != "box.tailnet-name.ts.net" {
			t.Fatalf("tailscale = %+v serve = %+v", ns.Tailscale, ns.Serve)
		}
	})

	// Asking for a tailnet address by hand still says why there is none.
	e.tn.down = true
	if err := e.svc.Apps.ExposeSelf(bg); code(err) != "tailscale_unavailable" {
		t.Errorf("ExposeSelf: %v", err)
	}
	if err := e.svc.NewReconciler(time.Hour, time.Hour).Reconcile(bg); code(err) != "tailscale_unavailable" {
		t.Errorf("reconcile: %v", err)
	}
	if e.tn.writes != 0 {
		t.Fatalf("nothing may be written: %d writes", e.tn.writes)
	}
}

func TestReconcileWritesHearthsOwnEntry(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.pass(t)

	if got := e.serve().ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:7700" {
		t.Fatalf("443 forwards to %q", got)
	}
	if e.tn.writes != 1 || RemoteSelfURL(bg, e.st) != "https://box.tailnet-name.ts.net/" {
		t.Fatalf("writes = %d, remote self = %q", e.tn.writes, RemoteSelfURL(bg, e.st))
	}
	// A second pass finds nothing to do.
	e.pass(t)
	if e.tn.writes != 1 {
		t.Fatalf("the second pass wrote again: %d writes", e.tn.writes)
	}

	// Nothing answers on Hearth's port yet: the entry leads nowhere.
	ns := e.state(t)
	if ns.Hearth.RemoteState != RemoteBroken || ns.Hearth.RemoteURL != "https://box.tailnet-name.ts.net/" || ns.Hearth.RemotePort != 443 {
		t.Fatalf("hearth = %+v", ns.Hearth)
	}
	e.dial["127.0.0.1:7700"] = true
	ns = e.state(t)
	if ns.Hearth.RemoteState != SelfOK || ns.Serve == nil || ns.Serve.Managed != 1 || ns.Serve.Others != 0 || len(ns.Serve.Broken) != 0 || len(ns.Warnings) != 0 {
		t.Fatalf("hearth = %+v serve = %+v warnings = %v", ns.Hearth, ns.Serve, ns.Warnings)
	}
}

func TestReconcileUsesThePoolWhile443IsTaken(t *testing.T) {
	// Somebody's own entry holds 443.
	raw := `{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8080"}}}}}`
	e := newRemoteEnv(t, raw)
	e.dial["127.0.0.1:7700"] = true
	e.pass(t)

	sc := e.serve()
	if got := sc.ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:8080" {
		t.Fatalf("the entry on 443 was changed: %q", got)
	}
	if got := sc.ProxyTarget(remoteDNS, 8443); got != "http://127.0.0.1:7700" {
		t.Fatalf("Hearth did not take the first pool port: %q", got)
	}
	ns := e.state(t)
	if ns.Hearth.RemoteURL != "https://box.tailnet-name.ts.net:8443/" || ns.Hearth.RemoteState != SelfOK || ns.Serve.Others != 1 {
		t.Fatalf("hearth = %+v serve = %+v", ns.Hearth, ns.Serve)
	}
}

func TestReconcileRecognizesAManualSelfEntry(t *testing.T) {
	// The user set up the entry to Hearth by hand before Hearth did it itself.
	t.Run("background", func(t *testing.T) {
		raw := `{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7700/"}}}}}`
		e := newRemoteEnv(t, raw)
		e.dial["127.0.0.1:7700"] = true
		e.pass(t)
		if e.tn.writes != 0 {
			t.Fatalf("a user's entry is read, never written: %d writes", e.tn.writes)
		}
		ns := e.state(t)
		if ns.Hearth.RemoteState != SelfManual || ns.Hearth.RemoteURL != "https://box.tailnet-name.ts.net/" || ns.Serve.Others != 1 || ns.Serve.Managed != 0 {
			t.Fatalf("hearth = %+v serve = %+v", ns.Hearth, ns.Serve)
		}
		if RemoteSelfURL(bg, e.st) != "" {
			t.Fatal("a user's entry is not recorded as Hearth's own")
		}
	})
	t.Run("foreground serve", func(t *testing.T) {
		// `tailscale serve` without --bg, address written without its scheme.
		raw := `{"Foreground":{"61bc":{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"127.0.0.1:7700"}}}}}}}`
		e := newRemoteEnv(t, raw)
		e.dial["127.0.0.1:7700"] = true
		e.pass(t)
		if e.tn.writes != 0 || len(e.tn.ports()) != 0 {
			t.Fatalf("the foreground entry must be left alone: %d writes, background ports %v", e.tn.writes, e.tn.ports())
		}
		if ns := e.state(t); ns.Hearth.RemoteState != SelfManual || ns.Hearth.RemoteURL != "https://box.tailnet-name.ts.net/" {
			t.Fatalf("hearth = %+v", ns.Hearth)
		}
	})
	t.Run("serve listens on another port than this process assumes", func(t *testing.T) {
		// The port a running Hearth binary listens on counts, found through /proc.
		raw := `{"TCP":{"8443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7794"}}}}}`
		e := newRemoteEnv(t, raw)
		e.src.listeners = []discover.Listen{{Port: 7794, Bind: discover.BindLoopback, Inodes: []uint64{900}}}
		e.src.procs = map[uint64]discover.Proc{900: {Name: "hearth", Exe: discSelfExe}}
		e.dial["127.0.0.1:7794"] = true
		e.pass(t)
		if e.tn.writes != 0 {
			t.Fatalf("%d writes", e.tn.writes)
		}
		if ns := e.state(t); ns.Hearth.RemoteState != SelfManual || ns.Hearth.RemoteURL != "https://box.tailnet-name.ts.net:8443/" {
			t.Fatalf("hearth = %+v", ns.Hearth)
		}
	})
}

func TestReconcileLeavesARemovedSelfEntryAlone(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.pass(t)

	// Removed by hand: it stays removed, and the page says so.
	e.tn.raw = emptyServe
	e.pass(t)
	if e.tn.writes != 1 {
		t.Fatalf("a removed entry must not be put back: %d writes", e.tn.writes)
	}
	if ns := e.state(t); ns.Hearth.RemoteState != SelfRemoved || ns.Hearth.RemotePort != 443 || ns.Hearth.RemoteURL != "" {
		t.Fatalf("hearth = %+v", ns.Hearth)
	}
	// The button puts it back, on the port it had, so the address is the same.
	if err := e.svc.Apps.ExposeSelf(bg); err != nil {
		t.Fatal(err)
	}
	if got := e.serve().ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:7700" || e.tn.writes != 2 {
		t.Fatalf("443 forwards to %q after %d writes", got, e.tn.writes)
	}
	// Asking again changes nothing.
	if err := e.svc.Apps.ExposeSelf(bg); err != nil || e.tn.writes != 2 {
		t.Fatalf("ExposeSelf with the entry in place: %v, %d writes", err, e.tn.writes)
	}
}

func TestReconcileRefusesFunnel(t *testing.T) {
	// Funnel open on 443: Hearth, which has no login, does not move itself to
	// another port on the user's behalf.
	e := newRemoteEnv(t, `{"AllowFunnel":{"box.tailnet-name.ts.net:443":{"AllowFunnel":true}}}`)
	e.pass(t)
	if e.tn.writes != 0 || RemoteSelfURL(bg, e.st) != "" {
		t.Fatalf("nothing may be written on a Funnel port: %d writes", e.tn.writes)
	}
	ns := e.state(t)
	if ns.Hearth.RemoteState != SelfFunnel || ns.Hearth.RemotePort != 443 || len(ns.Warnings) != 1 || !strings.Contains(ns.Warnings[0], "Funnel") {
		t.Fatalf("hearth = %+v warnings = %v", ns.Hearth, ns.Warnings)
	}
	if err := e.svc.Apps.ExposeSelf(bg); code(err) != "funnel_port" {
		t.Fatalf("ExposeSelf: %v, want funnel_port", err)
	}

	// The same for an app: its entry is skipped, the others still get theirs.
	e.seed(t, store.App{ID: "funnel", Name: "Funnel", Kind: "service", Source: "cli", Port: 5199, LocalURL: "http://127.0.0.1:5199/"})
	e.seed(t, store.App{ID: "plain", Name: "Plain", Kind: "service", Source: "cli", Port: 5200, LocalURL: "http://127.0.0.1:5200/"})
	e.tn.raw = `{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8080"}}}},
	 "AllowFunnel":{"box.tailnet-name.ts.net:5199":{"AllowFunnel":true}}}`
	e.dial["127.0.0.1:5200"] = true
	e.pass(t)
	sc := e.serve()
	if sc.HasPort(5199) {
		t.Fatal("an app was put on a Funnel port")
	}
	if got := sc.ProxyTarget(remoteDNS, 5200); got != "http://127.0.0.1:5200" {
		t.Fatalf("the other app's entry = %q", got)
	}
	ns = e.state(t)
	if r := remoteOf(t, ns, "funnel"); r.State != RemoteFunnel || r.Port != 5199 || r.Managed {
		t.Fatalf("funnel app = %+v", r)
	}
	if r := remoteOf(t, ns, "plain"); r.State != RemoteExposed {
		t.Fatalf("plain app = %+v", r)
	}
	joined := strings.Join(ns.Warnings, "\n")
	if !strings.Contains(joined, "「Funnel」") {
		t.Fatalf("warnings = %v", ns.Warnings)
	}
	// Asking by hand does not override it either.
	if _, err := e.svc.Apps.Expose(bg, "funnel"); code(err) != "funnel_port" {
		t.Fatalf("Expose: %v", err)
	}
}

func TestReconcileWarnsWhenAnExistingPortAllowsFunnel(t *testing.T) {
	// The user turned Funnel on for a port Hearth already uses: Hearth
	// neither adds nor removes anything, but says it.
	raw := `{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7700"}}}},
	 "AllowFunnel":{"box.tailnet-name.ts.net:443":{"AllowFunnel":true}}}`
	e := newRemoteEnv(t, raw)
	e.dial["127.0.0.1:7700"] = true
	e.pass(t)
	if e.tn.writes != 0 {
		t.Fatalf("%d writes", e.tn.writes)
	}
	ns := e.state(t)
	if ns.Hearth.RemoteState != SelfManual || len(ns.Warnings) != 1 || !strings.Contains(ns.Warnings[0], "允许 Funnel") {
		t.Fatalf("hearth = %+v warnings = %v", ns.Hearth, ns.Warnings)
	}
}

func TestReconcileRepointsItsOwnEntryWhenHearthMoves(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.pass(t)

	// serve is restarted on another port: the entry is still Hearth's, so it
	// follows, and the address on the tailnet stays the same.
	e.dial["127.0.0.1:7794"] = true
	if err := e.st.SetSetting(bg, SettingServerListen, "0.0.0.0:7794"); err != nil {
		t.Fatal(err)
	}
	e.pass(t)
	if got := e.serve().ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:7794" {
		t.Fatalf("443 forwards to %q, want Hearth's new port", got)
	}
	if RemoteSelfURL(bg, e.st) != "https://box.tailnet-name.ts.net/" {
		t.Fatalf("the address changed: %q", RemoteSelfURL(bg, e.st))
	}
	e.pass(t)
	if got := e.serve().ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:7794" || e.tn.writes != 2 {
		t.Fatalf("repointed again: %q, %d writes", got, e.tn.writes)
	}

	// Bound to one network card: 127.0.0.1 would not reach it.
	if err := e.st.SetSetting(bg, SettingServerListen, "192.0.2.5:7794"); err != nil {
		t.Fatal(err)
	}
	e.pass(t)
	if got := e.serve().ProxyTarget(remoteDNS, 443); got != "http://192.0.2.5:7794" {
		t.Fatalf("443 forwards to %q, want the address Hearth is bound to", got)
	}
}

func TestReconcileForgetsARepointedSelfEntry(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.pass(t)

	// Someone pointed Hearth's entry somewhere else: it is no longer
	// Hearth's, and the next pass gives Hearth a fresh one elsewhere.
	e.tn.raw = `{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8080"}}}}}`
	e.pass(t)
	if RemoteSelfURL(bg, e.st) != "" {
		t.Fatalf("the record must be dropped: %q", RemoteSelfURL(bg, e.st))
	}
	sc := e.serve()
	if got := sc.ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:8080" || sc.HasPort(8443) {
		t.Fatalf("the pass forgot the entry and did not write yet: 443 -> %q", got)
	}
	e.pass(t)
	sc = e.serve()
	if got := sc.ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:8080" {
		t.Fatalf("the repointed entry was touched: %q", got)
	}
	if got := sc.ProxyTarget(remoteDNS, 8443); got != "http://127.0.0.1:7700" {
		t.Fatalf("Hearth's new entry = %q, want the first pool port", got)
	}
	// The button does not replace the entry someone else pointed.
	if err := e.svc.Apps.ExposeSelf(bg); err != nil || e.serve().ProxyTarget(remoteDNS, 443) != "http://127.0.0.1:8080" {
		t.Fatalf("ExposeSelf: %v", err)
	}
}

func TestReconcileExposesPublishedApps(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.dial["127.0.0.1:7700"] = true
	e.dial["127.0.0.1:5199"] = true
	e.dial["127.0.0.1:17800"] = true
	e.seed(t, store.App{ID: "svc", Name: "Service", Kind: "service", Source: "cli", Port: 5199, LocalURL: "http://127.0.0.1:5199/"})
	e.seed(t, store.App{ID: "site", Name: "Site", Kind: "static", Source: "cli", Port: 17800, LocalURL: "http://127.0.0.1:17800/"})
	e.seed(t, store.App{ID: "quiet", Name: "Quiet", Kind: "service", Source: "cli", Port: 5201, LocalURL: "http://127.0.0.1:5201/", NoExpose: true})
	e.seed(t, store.App{ID: "link", Name: "Link", Kind: "link", Source: "discovered", LocalURL: "http://127.0.0.1:8096/"})
	e.seed(t, store.App{ID: "served", Name: "Served", Kind: "link", Source: "discovered", LocalURL: "http://127.0.0.1:8097/",
		URL: "https://box.tailnet-name.ts.net:8097/", RemoteURL: "https://box.tailnet-name.ts.net:8097/"})
	e.seed(t, store.App{ID: "ext", Name: "Ext", Kind: "link", Source: "manual", URL: "https://example.com/"})
	e.seed(t, store.App{ID: "sys", Name: "System", Kind: "builtin", Source: "builtin"})
	e.pass(t)

	// Hearth itself, and the two published apps that had no entry.
	if e.tn.writes != 3 {
		t.Fatalf("writes = %d, want Hearth + svc + site", e.tn.writes)
	}
	sc := e.serve()
	if got := sc.ProxyTarget(remoteDNS, 5199); got != "http://127.0.0.1:5199" {
		t.Errorf("svc entry = %q", got)
	}
	if got := sc.ProxyTarget(remoteDNS, 17800); got != "http://127.0.0.1:17800" {
		t.Errorf("site entry = %q", got)
	}
	for _, port := range []int{5201, 8096, 8097} {
		if sc.HasPort(port) {
			t.Errorf("port %d must not have been written", port)
		}
	}
	if got := sc.ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:7700" {
		t.Errorf("Hearth's own entry = %q", got)
	}
	svc, _ := e.svc.Apps.Get(bg, "svc")
	if svc.RemoteURL != "https://box.tailnet-name.ts.net:5199/" || svc.NotifyKey != "" {
		t.Errorf("svc = %+v: the address is recorded, no key is minted", svc)
	}
	exps, _ := e.st.ListExposuresOf(bg, "svc", store.KindTailscaleServe)
	if len(exps) != 1 || !exps[0].Managed || exps[0].ID != "ts:5199" {
		t.Errorf("svc exposures = %+v", exps)
	}
	if quiet, _ := e.svc.Apps.Get(bg, "quiet"); quiet.RemoteURL != "" {
		t.Errorf("a --no-expose app got an address: %+v", quiet)
	}
	if served, _ := e.svc.Apps.Get(bg, "served"); served.Kind != "link" {
		t.Errorf("a served link was converted: %+v", served)
	}

	ns := e.state(t)
	for id, w := range map[string]string{
		"svc": RemoteExposed, "site": RemoteExposed, "quiet": RemoteNoExpose, "link": RemoteManualPending,
		"served": RemoteManual, "ext": RemoteExternal, "sys": RemoteSelf,
	} {
		if got := remoteOf(t, ns, id).State; got != w {
			t.Errorf("%s: state = %s, want %s", id, got, w)
		}
	}
	if r := remoteOf(t, ns, "served"); r.Managed || r.URL != "https://box.tailnet-name.ts.net:8097/" {
		t.Errorf("a user's entry is shown as it is: %+v", r)
	}
	if ns.Serve == nil || ns.Serve.Managed != 3 || ns.Serve.Others != 0 || len(ns.Serve.Broken) != 0 {
		t.Errorf("serve = %+v: two apps and Hearth's own entry", ns.Serve)
	}

	// The next pass has nothing left to do.
	e.pass(t)
	if e.tn.writes != 3 {
		t.Fatalf("the second pass wrote again: %d writes", e.tn.writes)
	}

	// The service behind an entry goes down: the entry leads nowhere.
	delete(e.dial, "127.0.0.1:5199")
	ns = e.state(t)
	if r := remoteOf(t, ns, "svc"); r.State != RemoteBroken || !r.Managed {
		t.Errorf("svc = %+v", r)
	}
	if ns.Serve == nil || !sameStrings(ns.Serve.Broken, []string{"Service"}) {
		t.Errorf("serve = %+v", ns.Serve)
	}
}

func TestReconcileLeavesRemovedAndChangedAppEntriesAlone(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.seed(t, store.App{ID: "svc", Name: "Service", Kind: "service", Source: "cli", Port: 5199, LocalURL: "http://127.0.0.1:5199/"})
	e.pass(t)
	e.dial["127.0.0.1:5199"] = true

	// Removed by hand: it stays removed.
	e.tn.raw = `{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7700"}}}}}`
	e.pass(t)
	if e.serve().HasPort(5199) {
		t.Fatal("a removed entry was put back")
	}
	if ns := e.state(t); remoteOf(t, ns, "svc").State != RemoteRemoved {
		t.Fatalf("state = %+v", remoteOf(t, ns, "svc"))
	}

	// Asking for it puts it back, on the port it had.
	if _, err := e.svc.Apps.Expose(bg, "svc"); err != nil {
		t.Fatal(err)
	}
	if got := e.serve().ProxyTarget(remoteDNS, 5199); got != "http://127.0.0.1:5199" {
		t.Fatalf("svc entry = %q", got)
	}
	if _, err := e.svc.Apps.Expose(bg, "svc"); code(err) != "not_exposable" {
		t.Fatalf("with the entry in place: %v", err)
	}

	// Repointed by hand: left alone, and not replaced on request.
	e.tn.raw = `{"TCP":{"443":{"HTTPS":true},"5199":{"HTTPS":true}},
	 "Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7700"}}},
	        "box.tailnet-name.ts.net:5199":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6000"}}}}}`
	e.pass(t)
	if got := e.serve().ProxyTarget(remoteDNS, 5199); got != "http://127.0.0.1:6000" {
		t.Fatalf("a repointed entry was touched: %q", got)
	}
	if ns := e.state(t); remoteOf(t, ns, "svc").State != RemoteChanged {
		t.Fatalf("state = %+v", remoteOf(t, ns, "svc"))
	}
	if _, err := e.svc.Apps.Expose(bg, "svc"); code(err) != "serve_entry_changed" {
		t.Fatalf("Expose: %v", err)
	}
	// Taking the app away refuses to delete it too, as before.
	if _, err := e.svc.Apps.Unpublish(bg, "svc", false); code(err) != "serve_entry_changed" {
		t.Fatalf("Unpublish: %v", err)
	}
}

func TestReconcileRetriesAfterAConflict(t *testing.T) {
	// tailscaled answers 412 the first time: someone changed the config in
	// between, and the write is retried on the fresh one.
	e := newRemoteEnv(t, emptyServe)
	e.tn.conflictOnce = true
	e.pass(t)
	if got := e.serve().ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:7700" {
		t.Fatalf("443 forwards to %q", got)
	}
	if e.tn.writes != 1 {
		t.Fatalf("writes = %d", e.tn.writes)
	}
}

func TestAReservedWriteIsTheDeniedState(t *testing.T) {
	// Reads are allowed, writes are not: the first pass learns it the hard
	// way, and from then on the state is "denied" without trying again.
	e := newRemoteEnv(t, emptyServe)
	e.tn.writeDenied = true
	e.svc.Apps.d.Prober = fakeProber{5199: netprobe.Loopback}
	err := e.svc.NewReconciler(time.Hour, time.Hour).Reconcile(bg)
	if code(err) != "serve_write_failed" || !errors.Is(err, tailscale.ErrDenied) {
		t.Fatalf("first pass: %v", err)
	}
	// What tailscaled said stays on the error for the log; what the wire
	// carries is the one sentence that says where to see about a 403.
	if he := herr.From(err); he.Message != deniedMessage || he.FixHint != "" {
		t.Fatalf("first pass, as the wire carries it: %+v", he)
	}
	if code, body, ok := tailscale.StatusOf(err); !ok || code != http.StatusForbidden || body != "serve config denied" {
		t.Fatalf("tailscaled's answer = %d %q %v", code, body, ok)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetDenied || ns.Serve != nil || len(ns.Warnings) != 0 {
		t.Fatalf("tailscale = %+v serve = %+v", ns.Tailscale, ns.Serve)
	}
	if err := e.svc.NewReconciler(time.Hour, time.Hour).Reconcile(bg); code(err) != "tailscale_denied" {
		t.Fatalf("second pass: %v", err)
	}
	// Explicit ExposeSelf is NOT short-circuited by deniedRecently: it tries
	// tailscaled again and reports the consistent 403 refusal while still denied.
	if err := e.svc.Apps.ExposeSelf(bg); code(err) != "serve_write_failed" || !errors.Is(err, tailscale.ErrDenied) {
		t.Fatalf("ExposeSelf while still denied: %v", err)
	}
	if e.tn.writes != 0 {
		t.Fatalf("writes = %d", e.tn.writes)
	}
	// Publishing goes through all the same, and says why.
	res, err := e.svc.Apps.Publish(bg, PublishRequest{Name: "d", ID: "d", Port: 5199})
	if err != nil || res.Exposure != nil || !containsNote(res.Notes, "did not let Hearth change its serve config") || res.LanPort != 8500 {
		t.Fatalf("publish = %+v, %v", res, err)
	}
	// Once operator permission is granted, explicit ExposeSelf succeeds
	// immediately without waiting 10 minutes, and clears deniedAt so the
	// network page immediately recovers to connected.
	e.tn.writeDenied = false
	if err := e.svc.Apps.ExposeSelf(bg); err != nil {
		t.Fatalf("ExposeSelf after operator granted: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetConnected {
		t.Fatalf("tailscale after recovery = %+v, want connected", ns.Tailscale)
	}
}

func TestNoPermissionIsKnownBeforeAWriteFails(t *testing.T) {
	// tailscaled's rule, read from its preferences, says this user is not
	// the operator: the state is "denied" from the first look, at every look.
	// Nothing has to fail first, and the reconcile does not try.
	e := newRemoteEnv(t, emptyServe)
	e.tn.knownRefused, e.tn.writeDenied = true, true
	if ns := e.state(t); ns.Tailscale.State != TailnetDenied || e.tn.writes != 0 {
		t.Fatalf("tailscale = %+v after %d writes", ns.Tailscale, e.tn.writes)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetDenied {
		t.Fatalf("second look = %+v, want denied again", ns.Tailscale)
	}
	if err := e.svc.NewReconciler(time.Hour, time.Hour).Reconcile(bg); code(err) != "tailscale_denied" || e.tn.writes != 0 {
		t.Fatalf("reconcile: %v after %d writes", err, e.tn.writes)
	}
	// A request of the user's still asks tailscaled itself, and gets refused.
	e.seed(t, store.App{ID: "ssnm", Name: "SS Node Manager", Kind: "link", Source: "discovered",
		URL: "http://192.168.1.10:8333/", LocalURL: "http://127.0.0.1:8333/", Port: 8333})
	e.dial["127.0.0.1:8333"] = true
	if _, err := e.svc.Apps.Expose(bg, "ssnm"); code(err) != "serve_write_failed" || !errors.Is(err, tailscale.ErrDenied) {
		t.Fatalf("Expose with the rule and the write both refusing: %v", err)
	}
	if err := e.svc.Apps.ExposeSelf(bg); code(err) != "serve_write_failed" {
		t.Fatalf("ExposeSelf with the rule and the write both refusing: %v", err)
	}
	// Granted: a change is taken, and the next look says connected.
	e.tn.knownRefused, e.tn.writeDenied = false, false
	if err := e.svc.Apps.ExposeSelf(bg); err != nil {
		t.Fatalf("ExposeSelf once granted: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetConnected {
		t.Fatalf("tailscale once granted = %+v, want connected", ns.Tailscale)
	}
}

func TestAChangeTakenOutranksTheRule(t *testing.T) {
	// The rule as read from here says refused, but tailscaled takes the
	// change all the same (another version, another rule): from then on it is
	// not said to refuse one, until it does.
	e := newRemoteEnv(t, emptyServe)
	e.tn.knownRefused = true
	if ns := e.state(t); ns.Tailscale.State != TailnetDenied {
		t.Fatalf("tailscale under the rule = %+v, want denied", ns.Tailscale)
	}
	e.seed(t, store.App{ID: "ssnm", Name: "SS Node Manager", Kind: "link", Source: "discovered",
		URL: "http://192.168.1.10:8333/", LocalURL: "http://127.0.0.1:8333/", Port: 8333})
	e.dial["127.0.0.1:8333"] = true
	if _, err := e.svc.Apps.Expose(bg, "ssnm"); err != nil {
		t.Fatalf("Expose, the change taken all the same: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetConnected {
		t.Fatalf("tailscale after the change was taken = %+v, want connected", ns.Tailscale)
	}
	e.tn.writeDenied = true
	if _, err := e.svc.Apps.Unexpose(bg, "ssnm"); code(err) != "serve_write_failed" {
		t.Fatalf("Unexpose, refused for real: %v", err)
	}
	if ns := e.state(t); ns.Tailscale.State != TailnetDenied {
		t.Fatalf("tailscale after a refusal = %+v, want denied", ns.Tailscale)
	}
}

func TestServeWriteFailureSaysWhatTailscaledSaid(t *testing.T) {
	// A 403 is the operator, and only says where to see about it: tailscaled's
	// words and the command are not for the message (the words are in the
	// cause, the command on the settings page the sentence names).
	message, hint := serveWriteFailure(&tailscale.StatusError{Code: http.StatusForbidden, Body: "serve config denied"})
	if message != deniedMessage || hint != "" {
		t.Fatalf("403: %q / %q", message, hint)
	}
	// A refused write remembered without the answer gets the same sentence.
	if message, hint := serveWriteFailure(fmt.Errorf("%w: the last write was refused", tailscale.ErrDenied)); message != deniedMessage || hint != "" {
		t.Fatalf("denied, no answer on record: %q / %q", message, hint)
	}
	// A config tailscaled will not take is not a permission problem.
	message, hint = serveWriteFailure(&tailscale.StatusError{Code: http.StatusBadRequest, Body: "serve web handler path /x conflicts"})
	if !strings.Contains(message, "rejected") || !strings.Contains(message, "HTTP 400 Bad Request: serve web handler path /x conflicts") ||
		strings.Contains(hint, "operator") || !strings.Contains(hint, "did not accept") || !strings.Contains(hint, "nothing was changed") {
		t.Fatalf("400: %q / %q", message, hint)
	}
	// A daemon that failed says so in one line.
	message, hint = serveWriteFailure(&tailscale.StatusError{Code: http.StatusBadGateway, Body: "  bad\n\tgateway  "})
	if !strings.Contains(message, "failed to apply") || !strings.Contains(message, "HTTP 502 Bad Gateway: bad gateway") ||
		!strings.Contains(hint, "retry") || strings.Contains(hint, "operator") {
		t.Fatalf("502: %q / %q", message, hint)
	}
	// No answer came back: nobody knows whether it was applied.
	message, hint = serveWriteFailure(errors.New("localapi POST /localapi/v0/serve-config: context deadline exceeded"))
	if !strings.Contains(message, "no answer") || !strings.Contains(message, "context deadline exceeded") || !strings.Contains(hint, "may or may not") {
		t.Fatalf("unanswered: %q / %q", message, hint)
	}
	message, hint = serveWriteFailure(fmt.Errorf("%w: dial unix /var/run/tailscale/tailscaled.sock: connect: no such file or directory", tailscale.ErrNotInstalled))
	if !strings.Contains(message, "could not reach tailscaled") || !strings.Contains(hint, "installed and running") || !strings.Contains(hint, "nothing was changed") {
		t.Fatalf("not installed: %q / %q", message, hint)
	}
	// A long answer is one line, cut short.
	message, _ = serveWriteFailure(&tailscale.StatusError{Code: http.StatusBadRequest, Body: strings.Repeat("x\n", 300)})
	if strings.Contains(message, "\n") || !strings.Contains(message, "…") || len([]rune(message)) > 270 {
		t.Fatalf("long body: %d runes, %q", len([]rune(message)), message)
	}
}

func TestARejectedServeWriteSaysWhy(t *testing.T) {
	// tailscaled takes the read and answers the write with 400: the error
	// carries what it said, not the operator hint.
	e := newRemoteEnv(t, emptyServe)
	e.tn.reject = &tailscale.StatusError{Code: http.StatusBadRequest, Body: "serve web handler path /x conflicts"}
	err := e.svc.NewReconciler(time.Hour, time.Hour).Reconcile(bg)
	he := herr.From(err)
	if he.Code != "serve_write_failed" || !strings.Contains(he.Message, "HTTP 400 Bad Request: serve web handler path /x conflicts") ||
		strings.Contains(he.FixHint, "operator") || e.tn.writes != 0 {
		t.Fatalf("as the wire carries it: %+v (writes %d)", he, e.tn.writes)
	}
	// The cause itself stays on the error, for the log and the CLI.
	if !strings.Contains(err.Error(), "localapi: HTTP 400: serve web handler path /x conflicts") {
		t.Fatalf("cause: %v", err)
	}
}

func TestReconcileRemovesWhatADeletedAppLeftBehind(t *testing.T) {
	e := newRemoteEnv(t, emptyServe)
	e.seed(t, store.App{ID: "svc", Name: "Service", Kind: "service", Source: "cli", Port: 5199, LocalURL: "http://127.0.0.1:5199/"})
	e.pass(t)

	// Deleted while tailscaled was out of reach: the entry stays for now.
	e.tn.down = true
	if _, err := e.svc.Apps.Delete(bg, "svc"); err != nil {
		t.Fatal(err)
	}
	if !e.serve().HasPort(5199) {
		t.Fatal("the entry could not be removed without tailscale")
	}
	e.tn.down = false
	e.pass(t)
	if e.serve().HasPort(5199) || !e.serve().HasPort(443) {
		t.Fatalf("ports = %v: the leftover entry must go, Hearth's own must stay", e.tn.ports())
	}
	if orphans, _ := e.st.OrphanExposures(bg); len(orphans) != 0 {
		t.Fatalf("orphans = %+v", orphans)
	}

	// A leftover entry that someone has repointed since is not theirs to remove.
	e.seed(t, store.App{ID: "two", Name: "Two", Kind: "service", Source: "cli", Port: 5200, LocalURL: "http://127.0.0.1:5200/"})
	e.pass(t)
	e.tn.down = true
	if _, err := e.svc.Apps.Delete(bg, "two"); err != nil {
		t.Fatal(err)
	}
	e.tn.down = false
	e.tn.raw = strings.Replace(e.tn.raw, "http://127.0.0.1:5200", "http://127.0.0.1:6200", 1)
	e.pass(t)
	if got := e.serve().ProxyTarget(remoteDNS, 5200); got != "http://127.0.0.1:6200" {
		t.Fatalf("the repointed leftover was touched: %q", got)
	}
	if orphans, _ := e.st.OrphanExposures(bg); len(orphans) != 0 {
		t.Fatalf("it is no longer tracked: %+v", orphans)
	}
}

func TestExposePointsTheEntryWhereTheAppLives(t *testing.T) {
	// A link to a service of this machine that is bound to a network card,
	// not to loopback: the entry, like the access port, forwards there.
	ip := lanAddressOfThisMachine()
	if ip == "" {
		t.Skip("this machine has no network card address to test with")
	}
	e := newRemoteEnv(t, emptyServe)
	link, err := e.svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "OnCard", URL: "http://" + ip + ":8096/"})
	if err != nil {
		t.Fatal(err)
	}
	e.dial[ip+":8096"] = true
	app, err := e.svc.Apps.Expose(bg, link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if app.Kind != "link" || app.Port != 8096 || app.RemoteURL != "https://box.tailnet-name.ts.net:8096/" {
		t.Fatalf("app = %+v", app)
	}
	if got := e.serve().ProxyTarget(remoteDNS, 8096); got != "http://"+ip+":8096" {
		t.Fatalf("the entry forwards to %q", got)
	}
	// The link stays a link and is already reachable directly on the LAN card,
	// so it does not get a redundant LAN access port.
	rows := lanRows(t, e.st)
	if len(rows) != 0 {
		t.Fatalf("access port = %+v, want none for non-loopback link", rows)
	}
}

func TestAnEntryTheUserMadeIsTheAppsAddress(t *testing.T) {
	// The user exposed a service of this machine by hand, in the foreground,
	// and only then added the link. Nothing of Hearth's says so until a scan
	// or「暴露」records it: the page shows what the record says, and「暴露」
	// takes the entry as the app's address instead of putting a second entry
	// beside it.
	const entry = `{"Foreground":{"a1":{"TCP":{"3000":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:3000":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000/"}}}}}}}`
	const want = "https://box.tailnet-name.ts.net:3000/"
	addLink := func(e *remoteEnv) App {
		t.Helper()
		link, err := e.svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "Music", URL: "http://127.0.0.1:3000/"})
		if err != nil {
			t.Fatal(err)
		}
		e.dial["127.0.0.1:3000"] = true
		return link
	}
	alreadyExposed := func(err error) bool {
		return code(err) == "not_exposable" && fixHint(err) == "already exposed at "+want
	}

	e := newRemoteEnv(t, entry)
	link := addLink(e)
	if r := remoteOf(t, e.state(t), link.ID); r.State != RemoteManualPending {
		t.Fatalf("the page before anything is recorded: %+v", r)
	}
	if a, _ := e.st.GetApp(bg, link.ID); a.RemoteURL != "" {
		t.Fatalf("the page recorded something: %+v", a)
	}
	if _, err := e.svc.Apps.Expose(bg, link.ID); !alreadyExposed(err) {
		t.Fatalf("Expose: %v (hint %q)", err, fixHint(err))
	}
	if a, _ := e.svc.Apps.Get(bg, link.ID); a.RemoteURL != want || a.Kind != "link" || a.Managed {
		t.Fatalf("app = %+v", a)
	}
	if rows, _ := e.st.ListExposuresOf(bg, link.ID, store.KindTailscaleServe); len(rows) != 0 || e.tn.writes != 0 {
		t.Fatalf("a second entry was made: rows = %+v, writes = %d", rows, e.tn.writes)
	}
	if r := remoteOf(t, e.state(t), link.ID); r.State != RemoteManual || r.URL != want {
		t.Fatalf("the page after: %+v", r)
	}

	// The same where Hearth may read but not write, as on a machine where it
	// is not the operator: before a refused write, and for ten minutes after.
	d := newRemoteEnv(t, entry)
	d.tn.writeDenied = true
	dlink := addLink(d)
	if err := d.svc.Apps.ExposeSelf(bg); code(err) != "serve_write_failed" {
		t.Fatalf("ExposeSelf: %v", err)
	}
	if _, err := d.svc.Apps.Expose(bg, dlink.ID); !alreadyExposed(err) {
		t.Fatalf("Expose with writes refused: %v (hint %q)", err, fixHint(err))
	}
	if d.tn.writes != 0 {
		t.Fatalf("writes = %d: the user's entry needs none", d.tn.writes)
	}

	// By the machine's LAN address, where it has one.
	if ip := lanAddressOfThisMachine(); ip != "" {
		l := newRemoteEnv(t, `{"TCP":{"3000":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:3000":{"Handlers":{"/":{"Proxy":"http://`+ip+`:3000"}}}}}`)
		llink := addLink(l)
		if _, err := l.svc.Apps.Expose(bg, llink.ID); !alreadyExposed(err) {
			t.Fatalf("Expose, entry by the LAN address: %v (hint %q)", err, fixHint(err))
		}
	}
}

func TestAnEntryOfHearthsOwnIsNotTheUsers(t *testing.T) {
	// A port with an entry Hearth made for another app: a link to the same
	// service, adopted from a candidate, is not "already exposed" by the
	// user's hand, and gets an entry of its own as before.
	e := newRemoteEnv(t, emptyServe)
	e.svc.Apps.d.Prober = fakeProber{5199: netprobe.Loopback}
	if _, err := e.svc.Apps.Publish(bg, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	e.seed(t, store.App{ID: "same-service", Name: "Same service", Kind: "link", Owner: "user", Source: "discovered",
		URL: "http://box.tailnet-name.ts.net:5199/", LocalURL: "http://127.0.0.1:5199/", Port: 5199})
	e.dial["127.0.0.1:5199"] = true
	if r := remoteOf(t, e.state(t), "same-service"); r.State != RemoteManualPending {
		t.Fatalf("the page: %+v", r)
	}
	app, err := e.svc.Apps.Expose(bg, "same-service")
	if err != nil {
		t.Fatal(err)
	}
	if app.RemoteURL != "https://box.tailnet-name.ts.net:8443/" || app.Kind != "link" {
		t.Fatalf("app = %+v", app)
	}
}

func TestAServiceOnEveryInterfaceGetsAPortOfThePool(t *testing.T) {
	// The service listens on every interface, so it holds the tailnet
	// address's :3000 as well: an entry on tailnet port 3000 would have no
	// listener of tailscaled's there. The entry takes a port of the pool, and
	// one on record keeps the port it had.
	e := newRemoteEnv(t, emptyServe)
	e.svc.Apps.d.Prober = fakeProber{3000: netprobe.AllInterfaces}
	link, err := e.svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "Music", URL: "http://127.0.0.1:3000/"})
	if err != nil {
		t.Fatal(err)
	}
	e.dial["127.0.0.1:3000"] = true
	app, err := e.svc.Apps.Expose(bg, link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if app.RemoteURL != "https://box.tailnet-name.ts.net:8443/" || app.Port != 3000 {
		t.Fatalf("app = %+v", app)
	}
	if got := e.serve().ProxyTarget(remoteDNS, 8443); got != "http://127.0.0.1:3000" || e.serve().HasPort(3000) {
		t.Fatalf("the entry forwards to %q, ports = %v", got, e.tn.ports())
	}
	// Removed by hand and asked back: on the port it had.
	e.tn.raw = emptyServe
	if app, err = e.svc.Apps.Expose(bg, link.ID); err != nil || app.RemoteURL != "https://box.tailnet-name.ts.net:8443/" {
		t.Fatalf("restored elsewhere: %+v %v", app, err)
	}
}

func TestReconcilerRunKicksAndStops(t *testing.T) {
	// The fake tailscaled has no lock of its own, so nothing of it is read
	// until Run has returned: the closed channel orders that.
	e := newRemoteEnv(t, emptyServe)
	ctx, cancel := context.WithCancel(context.Background())
	kick := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		e.svc.NewReconciler(time.Millisecond, 20*time.Millisecond).Run(ctx, kick)
		close(done)
	}()
	// A kick while the loop waits, then the end of ctx.
	time.Sleep(60 * time.Millisecond)
	kick <- struct{}{}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after ctx was cancelled")
	}
	sc := e.serve()
	if got := sc.ProxyTarget(remoteDNS, 443); got != "http://127.0.0.1:7700" {
		t.Fatalf("the loop never reconciled: 443 forwards to %q", got)
	}
	// Several ticks passed; the entry was written exactly once.
	if e.tn.writes != 1 {
		t.Fatalf("writes = %d", e.tn.writes)
	}
}
