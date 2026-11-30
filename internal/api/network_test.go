package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// netTailnet is memTailnet with the states the network page can show.
type netTailnet struct {
	memTailnet
	state  string // unconfigured | denied | stopped | running
	writes int
}

func (n *netTailnet) Status(ctx context.Context) (tailscale.Status, error) {
	switch n.state {
	case "unconfigured":
		return tailscale.Status{}, fmt.Errorf("%w: dial unix: no such file", tailscale.ErrNotInstalled)
	case "denied":
		return tailscale.Status{}, fmt.Errorf("%w: not the operator", tailscale.ErrDenied)
	case "stopped":
		return tailscale.Status{BackendState: "Stopped"}, nil
	}
	st := tailscale.Status{BackendState: "Running", CertDomains: []string{"box.tailnet-name.ts.net"}}
	st.Self.DNSName = "box.tailnet-name.ts.net."
	return st, nil
}

func (n *netTailnet) SetServeConfig(ctx context.Context, raw []byte, etag string) error {
	n.writes++
	if n.state == "read-only" {
		// Reads are answered, writes are not: a user who is not the operator.
		return &tailscale.StatusError{Code: http.StatusForbidden, Body: "serve config denied"}
	}
	return n.memTailnet.SetServeConfig(ctx, raw, etag)
}

// dialSet is a dialer over the addresses that answer.
type dialSet map[string]bool

func (d dialSet) dial(_ context.Context, addr string) error {
	if d[addr] {
		return nil
	}
	return errors.New("connection refused")
}

var netClock = time.Date(2026, 11, 25, 9, 0, 0, 0, time.Local)

// newNetworkEnv seeds the apps the network fixtures show: a published service
// on the tailnet, one whose service is down, a static page published without
// exposure, an adopted link, a link the user serves themselves, a link
// elsewhere and an official app. Tailscale is in the given state; with it
// running one reconcile has already happened, as hearth serve would have.
func newNetworkEnv(t *testing.T, state, listen string) (*httptest.Server, *store.Store, *service.Services, *netTailnet, dialSet) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tn := &netTailnet{state: state, memTailnet: memTailnet{raw: "{}"}}
	dial := dialSet{"127.0.0.1:7700": true, "127.0.0.1:5111": true}
	keys := 0
	svc := service.New(service.Deps{
		Store: st, Tailnet: tn, Outlet: &fakeOutlet{}, Prober: prober{},
		Now: func() time.Time { return netClock },
		NewKey: func() string {
			keys++
			return fmt.Sprintf("key%02d", keys)
		},
		SelfListen: listen, NotifyBase: "http://" + listen, Dial: dial.dial,
		LANIPv4: func() string { return "192.168.1.20" }, Hostname: func() string { return "box" },
	})
	ctx := context.Background()
	created := int64(0)
	seed := func(a store.App) {
		t.Helper()
		created++
		a.HostID, a.Status, a.Owner, a.CreatedAt, a.UpdatedAt = "local", "active", "openclaw", created, created
		if err := st.InsertApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	seed(store.App{ID: "jjz", Name: "进京证管家", Kind: "service", Source: "mcp", Port: 5111, LocalURL: "http://127.0.0.1:5111/"})
	seed(store.App{ID: "daily", Name: "家庭日报", Kind: "static", Source: "cli", Port: 17800, LocalURL: "http://127.0.0.1:17800/", NoExpose: true})
	seed(store.App{ID: "immich", Name: "Immich", Kind: "link", Source: "discovered", Port: 2283, LocalURL: "http://127.0.0.1:2283/", URL: "http://192.168.1.20:2283/"})
	seed(store.App{ID: "served", Name: "Served", Kind: "link", Source: "discovered", Port: 2284, LocalURL: "http://127.0.0.1:2284/",
		URL: "https://box.tailnet-name.ts.net:2284/", RemoteURL: "https://box.tailnet-name.ts.net:2284/"})
	seed(store.App{ID: "github", Name: "GitHub", Kind: "link", Source: "manual", URL: "https://github.com/"})
	seed(store.App{ID: "system", Name: "机器状态", Kind: "builtin", Source: "builtin"})
	seed(store.App{ID: "ghost", Name: "Ghost", Kind: "service", Source: "cli", Port: 5222, LocalURL: "http://127.0.0.1:5222/"})
	// What hearth serve keeps in step: the access ports, and the tailnet entries.
	if _, err := svc.Apps.LanTargets(ctx); err != nil {
		t.Fatal(err)
	}
	if state == "running" {
		if err := svc.NewReconciler(time.Hour, time.Hour).Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, st, svc, tn, dial
}

// checkShapeWith is checkShape with the rules of one file of this batch.
func checkShapeWith(t *testing.T, name, rulesFile string, actual []byte) {
	t.Helper()
	fixtureRaw, err := contractFS.ReadFile("testdata/contract/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	rulesRaw, err := contractFS.ReadFile("testdata/contract/" + rulesFile)
	if err != nil {
		t.Fatalf("read %s: %v", rulesFile, err)
	}
	var rules map[string]shapeOpts
	if err := json.Unmarshal(rulesRaw, &rules); err != nil {
		t.Fatalf("parse %s: %v", rulesFile, err)
	}
	fixture, err := jsonValue(fixtureRaw)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	actualV, err := jsonValue(actual)
	if err != nil {
		t.Fatalf("parse actual response for %s: %v\n%s", name, err, actual)
	}
	var probs []string
	shapeCompare("", fixture, actualV, rules[name], &probs)
	for _, p := range probs {
		t.Errorf("%s: %s", name, p)
	}
}

func TestNetworkPageOnTheTailnet(t *testing.T) {
	srv, st, svc, tn, dial := newNetworkEnv(t, "running", "0.0.0.0:7700")
	_ = st
	code, body := get(t, srv.URL+"/api/network")
	if code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
	checkShapeWith(t, "network.json", "network.rules.json", body)

	var ns service.NetworkState
	if err := json.Unmarshal(body, &ns); err != nil {
		t.Fatal(err)
	}
	if ns.CheckedAt != netClock.UnixMilli() {
		t.Errorf("checked_at = %d", ns.CheckedAt)
	}
	if ns.Tailscale.State != service.TailnetConnected || ns.Tailscale.Detail != "" || ns.Tailscale.Fix != "" {
		t.Errorf("tailscale = %+v", ns.Tailscale)
	}
	if ns.Hearth.RemoteState != service.SelfOK || !ns.Hearth.LanReachable ||
		!sameList(ns.Hearth.LanAddresses, []string{"http://192.168.1.20:7700/", "http://box:7700/"}) {
		t.Errorf("hearth = %+v", ns.Hearth)
	}
	want := map[string]struct {
		port  int
		state string
	}{
		"jjz":    {8500, service.RemoteExposed},
		"daily":  {8501, service.RemoteNoExpose},
		"immich": {8502, service.RemoteManualPending},
		"served": {8503, service.RemoteManual},
		"github": {0, service.RemoteExternal},
		"system": {0, service.RemoteSelf},
		"ghost":  {8504, service.RemoteBroken},
	}
	if len(ns.Apps) != len(want) {
		t.Fatalf("apps = %+v", ns.Apps)
	}
	for _, a := range ns.Apps {
		w, ok := want[a.ID]
		if !ok {
			t.Errorf("unexpected app %s", a.ID)
			continue
		}
		if a.LanPort != w.port || a.Remote.State != w.state {
			t.Errorf("%s = lan %d, %s; want lan %d, %s", a.ID, a.LanPort, a.Remote.State, w.port, w.state)
		}
	}
	// The entry the user made themselves is shown as it is, and never counted as Hearth's.
	for _, a := range ns.Apps {
		if a.ID == "served" && (a.Remote.Managed || a.Remote.URL != "https://box.tailnet-name.ts.net:2284/") {
			t.Errorf("served = %+v", a.Remote)
		}
	}
	// Hearth's own entry and two app entries are Hearth's; nothing else is served.
	if tn.writes != 3 || ns.Serve == nil || ns.Serve.Managed != 3 || ns.Serve.Others != 0 || !sameList(ns.Serve.Broken, []string{"Ghost"}) {
		t.Errorf("writes = %d serve = %+v", tn.writes, ns.Serve)
	}
	if len(ns.Warnings) != 0 {
		t.Errorf("warnings = %v", ns.Warnings)
	}
	_ = svc
	_ = dial
}

func TestNetworkPageWithoutTailscale(t *testing.T) {
	for _, tc := range []struct{ state, want, detail string }{
		{"unconfigured", service.TailnetUnconfigured, "连不上 Tailscale 的本地接口"},
		{"denied", service.TailnetDenied, "没有权限"},
		{"stopped", service.TailnetNotRunning, "登录"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			srv, _, _, tn, _ := newNetworkEnv(t, tc.state, "127.0.0.1:7700")
			code, body := get(t, srv.URL+"/api/network")
			if code != http.StatusOK {
				t.Fatalf("status = %d body = %s", code, body)
			}
			checkShapeWith(t, "network.off.json", "network.rules.json", body)
			var ns service.NetworkState
			if err := json.Unmarshal(body, &ns); err != nil {
				t.Fatal(err)
			}
			if ns.Tailscale.State != tc.want || !strings.Contains(ns.Tailscale.Detail, tc.detail) || ns.Tailscale.Fix == "" {
				t.Errorf("tailscale = %+v", ns.Tailscale)
			}
			if ns.Serve != nil || ns.Hearth.RemoteState != service.SelfNone || ns.Hearth.RemoteURL != "" {
				t.Errorf("serve = %+v hearth = %+v", ns.Serve, ns.Hearth)
			}
			// Not reachable from the LAN, but the address it would have is shown next to the command.
			if ns.Hearth.LanReachable || ns.Hearth.Listen != "127.0.0.1:7700" || !sameList(ns.Hearth.LanAddresses, []string{"http://192.168.1.20:7700/", "http://box:7700/"}) {
				t.Errorf("hearth = %+v", ns.Hearth)
			}
			// Exposing anything by hand says why there is nothing to expose on.
			code, body = post(t, srv.URL+"/api/network/expose-self")
			if code != http.StatusServiceUnavailable || flatCode(body) != map[string]string{
				"unconfigured": "tailscale_unavailable", "denied": "tailscale_denied", "stopped": "tailscale_not_running"}[tc.state] {
				t.Errorf("expose-self: %d %s", code, body)
			}
			if tn.writes != 0 {
				t.Errorf("writes = %d", tn.writes)
			}
		})
	}
}

func TestExposeSaysWhatTailscaledAnswered(t *testing.T) {
	// The button on a machine where the user running Hearth is not the
	// Tailscale operator: tailscaled's own words are in the body, with the
	// one hint that fits, and nothing was written.
	srv, st, _, tn, dial := newNetworkEnv(t, "read-only", "127.0.0.1:7700")
	dial["127.0.0.1:2283"] = true
	code, body := post(t, srv.URL+"/api/apps/immich/expose")
	var flat struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		FixHint string `json:"fix_hint"`
	}
	if err := json.Unmarshal(body, &flat); err != nil {
		t.Fatalf("status = %d body = %s", code, body)
	}
	if code < 400 || flat.Code != "serve_write_failed" || !strings.Contains(flat.Message, "HTTP 403 Forbidden: serve config denied") ||
		!strings.Contains(flat.FixHint, "operator") || !strings.Contains(flat.FixHint, "nothing was changed") {
		t.Fatalf("status = %d body = %s", code, body)
	}
	if a, err := st.GetApp(context.Background(), "immich"); err != nil || a.RemoteURL != "" {
		t.Fatalf("the app changed: %+v %v", a, err)
	}
	if tn.writes != 1 {
		t.Fatalf("writes = %d, want the one that was refused", tn.writes)
	}
}

func TestExposeSelfPutsHearthsEntryBack(t *testing.T) {
	srv, st, svc, tn, _ := newNetworkEnv(t, "running", "127.0.0.1:7700")
	ctx := context.Background()
	if err := st.SetSetting(ctx, service.SettingServerListen, "127.0.0.1:7700"); err != nil {
		t.Fatal(err)
	}
	// The user removed Hearth's entry by hand.
	raw, _, _ := tn.memTailnet.GetServeConfig(ctx)
	sc, err := tailscale.ParseServeConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := sc.ProxyTarget("box.tailnet-name.ts.net.", 443); got != "http://127.0.0.1:7700" {
		t.Fatalf("the first pass did not write Hearth's own entry: %q", got)
	}
	if !sc.RemovePort("box.tailnet-name.ts.net.", 443) {
		t.Fatal("nothing to remove")
	}
	out, err := sc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	tn.memTailnet.raw = string(out)
	code, body := get(t, srv.URL+"/api/network")
	if code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var ns service.NetworkState
	if err := json.Unmarshal(body, &ns); err != nil {
		t.Fatal(err)
	}
	if ns.Hearth.RemoteState != service.SelfRemoved {
		t.Fatalf("remote_state = %s, want removed: serve config %s", ns.Hearth.RemoteState, tn.memTailnet.raw)
	}
	// A reconcile leaves it removed: still the three writes of the first pass.
	if err := svc.NewReconciler(time.Hour, time.Hour).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if tn.writes != 3 {
		t.Fatalf("a removed entry must not be put back: %d writes", tn.writes)
	}
	// The button writes it again, on the port it had, and answers with the page.
	code, body = post(t, srv.URL+"/api/network/expose-self")
	if code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
	if tn.writes != 4 {
		t.Errorf("writes = %d, want one more", tn.writes)
	}
	checkShapeWith(t, "network.json", "network.rules.json", body)
	ns = service.NetworkState{}
	if err := json.Unmarshal(body, &ns); err != nil {
		t.Fatal(err)
	}
	if ns.Hearth.RemoteState != service.SelfOK || ns.Hearth.RemoteURL != "https://box.tailnet-name.ts.net/" || ns.Hearth.RemotePort != 443 {
		t.Errorf("hearth = %+v", ns.Hearth)
	}
	if service.RemoteSelfURL(ctx, st) != "https://box.tailnet-name.ts.net/" {
		t.Errorf("the entry is not recorded as Hearth's own: %q", service.RemoteSelfURL(ctx, st))
	}
}

// flatCode is the code of a V1 error body: {code, message, fix_hint}.
func flatCode(body []byte) string {
	var e struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &e)
	return e.Code
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
