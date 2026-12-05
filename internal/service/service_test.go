package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// fakeTailnet is an in-memory tailscaled: it enforces ETags like the real one.
type fakeTailnet struct {
	state  string
	dns    string
	raw    string
	etag   int
	writes int
	// denied makes every call answer 403, as tailscaled does for a user who is not the operator.
	denied bool
	// knownRefused makes Refused say tailscaled would refuse a change from
	// this process: its rule read in advance, for a user who is not the
	// operator, before any write has failed.
	knownRefused bool
	// conflictOnce makes the first write fail with 412 to exercise the retry.
	conflictOnce bool
	down         bool
	// ips are the node's Tailscale addresses, as Status reports them; empty
	// until a test sets them.
	ips []string
}

func newFakeTailnet(raw string) *fakeTailnet {
	return &fakeTailnet{state: "Running", dns: "box.tail1.ts.net.", raw: raw, etag: 1}
}

func (f *fakeTailnet) Status(context.Context) (tailscale.Status, error) {
	if f.down {
		return tailscale.Status{}, fmt.Errorf("%w: dial unix %s: connect: no such file or directory", tailscale.ErrNotInstalled, tailscale.DefaultSocket)
	}
	if f.denied {
		return tailscale.Status{}, fmt.Errorf("%w: access denied: tester is not the operator", tailscale.ErrDenied)
	}
	st := tailscale.Status{BackendState: f.state, CertDomains: []string{strings.TrimSuffix(f.dns, ".")}}
	st.Self.DNSName = f.dns
	st.Self.TailscaleIPs = f.ips
	return st, nil
}

func (f *fakeTailnet) Refused(context.Context) (bool, error) { return f.knownRefused, nil }

func (f *fakeTailnet) GetServeConfig(context.Context) ([]byte, string, error) {
	return []byte(f.raw), itoa(f.etag), nil
}

func (f *fakeTailnet) SetServeConfig(_ context.Context, raw []byte, etag string) error {
	if f.conflictOnce {
		f.conflictOnce = false
		f.etag++
		return &tailscale.StatusError{Code: http.StatusPreconditionFailed, Body: "etag mismatch"}
	}
	if etag != itoa(f.etag) {
		return &tailscale.StatusError{Code: http.StatusPreconditionFailed, Body: "etag mismatch"}
	}
	f.raw = string(raw)
	f.etag++
	f.writes++
	return nil
}

func (f *fakeTailnet) ports() []int {
	sc, _ := tailscale.ParseServeConfig([]byte(f.raw))
	return sc.UsedPorts()
}

func itoa(i int) string { return string(rune('0' + i)) }

type fakeProber map[int]netprobe.Binding

func (p fakeProber) Probe(_ context.Context, port int) (netprobe.Binding, error) {
	if b, ok := p[port]; ok {
		return b, nil
	}
	return netprobe.NotListening, nil
}

const existing = `{"TCP":{"5111":{"HTTPS":true}},"Web":{"box.tail1.ts.net:5111":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:5111"}}}},"Foreground":{"x":{}}}`

func newSvc(t *testing.T, tn *fakeTailnet, pr fakeProber) *Services {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(Deps{
		Store: st, Prober: pr, Tailnet: tn, PortPool: [2]int{8443, 8445},
		Now:    func() time.Time { return time.Unix(1000, 0) },
		NewKey: func() string { return "testkey" },
	})
}

func code(err error) string {
	var he *herr.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return "<nil or not herr>"
}

func TestListReturnsEmptySliceNotNil(t *testing.T) {
	svc := newSvc(t, newFakeTailnet(existing), fakeProber{})
	apps, err := svc.Apps.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if apps == nil || len(apps) != 0 {
		t.Fatalf("want empty non-nil slice, got %#v", apps)
	}
}

func TestPublishHappyPath(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()

	res, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo App", Port: 5199, Owner: "openclaw", Source: "mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.ID != "demo-app" || res.App.RemoteURL != "https://box.tail1.ts.net:5199/" || res.NotifyKey != "testkey" {
		t.Fatalf("got %+v", res)
	}
	if res.App.NotifyKey != "" {
		t.Fatal("notify key must not be embedded in the app struct of the result")
	}
	if res.Exposure == nil || res.Exposure.RemotePort != 5199 || !res.Exposure.Managed {
		t.Fatalf("exposure = %+v", res.Exposure)
	}
	if got := tn.ports(); len(got) != 2 || got[1] != 5199 {
		t.Fatalf("serve ports = %v", got)
	}
	if !strings.Contains(tn.raw, `"Foreground"`) {
		t.Fatal("unknown serve sections must survive the write")
	}
	// list output never leaks the key
	apps, _ := svc.Apps.List(ctx)
	b, _ := json.Marshal(apps)
	if strings.Contains(string(b), "testkey") {
		t.Fatalf("notify key leaked into list JSON: %s", b)
	}
	// publishing the same id again is refused before touching tailscale
	_, err = svc.Apps.Publish(ctx, PublishRequest{Name: "Demo App", Port: 5199})
	if code(err) != "already_exists" {
		t.Fatalf("err = %v", err)
	}
	if tn.writes != 1 {
		t.Fatalf("writes = %d, want 1", tn.writes)
	}
}

func TestPublishFallsBackToPoolWhenLocalPortServed(t *testing.T) {
	tn := newFakeTailnet(existing) // 5111 is already served by someone else
	svc := newSvc(t, tn, fakeProber{5111: netprobe.Loopback})
	res, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "jjz", Port: 5111})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exposure.RemotePort != 8443 || res.App.RemoteURL != "https://box.tail1.ts.net:8443/" {
		t.Fatalf("got %+v", res.Exposure)
	}
	// the pre-existing 5111 entry is untouched
	sc, _ := tailscale.ParseServeConfig([]byte(tn.raw))
	if sc.ProxyTarget("box.tail1.ts.net", 5111) != "http://127.0.0.1:5111" {
		t.Fatal("existing entry was modified")
	}
}

func TestPublishRejectsBadPorts(t *testing.T) {
	svc := newSvc(t, newFakeTailnet(existing), fakeProber{
		6000: netprobe.AllInterfaces,
	})
	ctx := context.Background()
	cases := []struct {
		req  PublishRequest
		want string
	}{
		{PublishRequest{Name: "x", Port: 7000}, "port_not_listening"},
		{PublishRequest{Name: "x", Port: 6000}, "port_bound_to_all_interfaces"},
		{PublishRequest{Name: "", Port: 6000}, "invalid_argument"},
		{PublishRequest{Name: "x", Port: 0}, "invalid_argument"},
		{PublishRequest{Name: "x", Port: 6000, ID: "Bad_ID"}, "invalid_argument"},
	}
	for _, tc := range cases {
		_, err := svc.Apps.Publish(ctx, tc.req)
		if code(err) != tc.want {
			t.Errorf("%+v: got %v, want %s", tc.req, err, tc.want)
		}
	}
}

func TestPublishChineseNameNeedsNoID(t *testing.T) {
	svc := newSvc(t, newFakeTailnet(existing), fakeProber{5120: netprobe.Loopback})
	res, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "电源控制", Port: 5120, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.App.ID != "app-5120" || res.App.RemoteURL != "" || res.Exposure != nil {
		t.Fatalf("got %+v", res)
	}
}

func TestPublishTailscaleDown(t *testing.T) {
	// Publishing does not depend on Tailscale: the app is registered with its
	// access port, and the result says why there is no tailnet entry.
	tn := newFakeTailnet(existing)
	tn.down = true
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback, 5200: netprobe.Loopback})
	res, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "d", ID: "d", Port: 5199})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exposure != nil || res.App.RemoteURL != "" || res.Plan != "" {
		t.Fatalf("no tailnet entry may be claimed: %+v", res)
	}
	if res.LanPort != 8500 || res.LanURL != "http://127.0.0.1:8500/" {
		t.Fatalf("lan = %d %q, want 8500 on loopback", res.LanPort, res.LanURL)
	}
	if len(res.Notes) != 2 || !strings.Contains(res.Notes[0], "Tailscale was not detected") {
		t.Fatalf("notes = %v", res.Notes)
	}
	app, err := svc.Apps.Get(context.Background(), "d")
	if err != nil || app.NoExpose || app.RemoteURL != "" {
		t.Fatalf("app = %+v err = %v", app, err)
	}
	exps, _ := svc.Apps.d.Store.ListExposures(context.Background(), "d")
	if len(exps) != 1 || exps[0].Kind != store.KindLanProxy || exps[0].RemotePort != 8500 ||
		exps[0].Target != "http://127.0.0.1:5199" {
		t.Fatalf("exposures = %+v, want only the access port", exps)
	}
	if tn.writes != 0 {
		t.Fatalf("serve writes = %d", tn.writes)
	}
	// --no-expose works without tailscale too, and is remembered on the app.
	// (A fresh database: the fake gives every app the same notify key.)
	svc2 := newSvc(t, tn, fakeProber{5200: netprobe.Loopback})
	res, err = svc2.Apps.Publish(context.Background(), PublishRequest{Name: "e", ID: "e", Port: 5200, NoExpose: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.App.NoExpose || res.Exposure != nil || res.LanPort != 8500 {
		t.Fatalf("--no-expose: %+v", res)
	}
	if len(res.Notes) != 2 || !strings.HasPrefix(res.Notes[0], "registered without tailnet exposure") {
		t.Fatalf("notes = %v", res.Notes)
	}
}

func TestPublishDryRunTailscaleDown(t *testing.T) {
	tn := newFakeTailnet(existing)
	tn.down = true
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	res, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "d", ID: "d", Port: 5199, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exposure != nil || res.App.RemoteURL != "" || res.LanPort != 8500 || !containsNote(res.Notes, "Tailscale was not detected") {
		t.Fatalf("dry run = %+v", res)
	}
	if apps, _ := svc.Apps.List(context.Background()); len(apps) != 0 || tn.writes != 0 {
		t.Fatal("a dry run writes nothing")
	}
}

func TestPublishRefusesRemotePortInsideTheAccessPorts(t *testing.T) {
	svc := newSvc(t, newFakeTailnet(existing), fakeProber{5199: netprobe.Loopback})
	_, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "d", ID: "d", Port: 5199, RemotePort: 8500})
	if code(err) != "invalid_argument" || !strings.Contains(err.Error(), "8500") {
		t.Fatalf("err = %v", err)
	}
	if apps, _ := svc.Apps.List(context.Background()); len(apps) != 0 {
		t.Fatal("nothing may be registered")
	}
}

func TestDeleteTailscaleDownLeavesTheEntryForTheReconcile(t *testing.T) {
	// Deleted while Tailscale is out of reach: the app goes, the entry stays
	// for now and is flagged, and the reconcile takes it away later.
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "d", ID: "d", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	tn.down = true
	if _, err := svc.Apps.Delete(ctx, "d"); err != nil {
		t.Fatalf("delete must not need tailscale: %v", err)
	}
	if _, err := svc.Apps.Get(ctx, "d"); code(err) != "not_found" {
		t.Fatalf("the app must be gone: %v", err)
	}
	orphans, err := svc.Apps.d.Store.OrphanExposures(ctx)
	if err != nil || len(orphans) != 1 || orphans[0].RemotePort != 5199 {
		t.Fatalf("orphans = %+v err = %v", orphans, err)
	}
	// Tailscale is back: one pass takes the entry and the record away.
	tn.down = false
	if err := svc.NewReconciler(time.Hour, time.Hour).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	// 443 is Hearth's own entry, written by the same pass; 5111 was there
	// all along and is nobody's to touch.
	if p := tn.ports(); len(p) != 2 || p[0] != 443 || p[1] != 5111 {
		t.Fatalf("serve ports = %v, want Hearth's own and the pre-existing one", p)
	}
	if orphans, _ := svc.Apps.d.Store.OrphanExposures(ctx); len(orphans) != 0 {
		t.Fatalf("orphans after the reconcile = %+v", orphans)
	}
}

func TestUnpublishKeepServeReleasesTheEntries(t *testing.T) {
	// --keep-serve leaves the entries in place on purpose: they stop being
	// Hearth's, so nothing removes them later.
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "d", ID: "d", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	writes := tn.writes
	if _, err := svc.Apps.Unpublish(ctx, "d", true); err != nil {
		t.Fatal(err)
	}
	if orphans, _ := svc.Apps.d.Store.OrphanExposures(ctx); len(orphans) != 0 {
		t.Fatalf("kept entries must not be flagged as left behind: %+v", orphans)
	}
	if err := svc.NewReconciler(time.Hour, time.Hour).Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range tn.ports() {
		if p == 5199 {
			found = true
		}
	}
	if !found || tn.writes != writes+1 { // the one write is Hearth's own entry
		t.Fatalf("the kept entry must stay: ports = %v, writes = %d", tn.ports(), tn.writes-writes)
	}
}

func containsNote(notes []string, want string) bool {
	for _, n := range notes {
		if strings.Contains(n, want) {
			return true
		}
	}
	return false
}

func TestPublishRetriesOnceOnConflict(t *testing.T) {
	tn := newFakeTailnet(existing)
	tn.conflictOnce = true
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	if _, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "d", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if tn.writes != 1 {
		t.Fatalf("writes = %d", tn.writes)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	res, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "d", Port: 5199, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || res.NotifyKey != "" || !strings.Contains(res.Plan, "5199") {
		t.Fatalf("got %+v", res)
	}
	// The tailnet entry a real run would write is part of the answer, the
	// way it is for a page.
	if e := res.Exposure; e == nil || e.Kind != "tailscale-serve" || e.AppID != res.App.ID || e.RemotePort != 5199 ||
		!e.Managed || e.URL == "" || res.App.RemoteURL != e.URL {
		t.Fatalf("planned entry = %+v, app remote %q", e, res.App.RemoteURL)
	}
	if tn.writes != 0 {
		t.Fatal("dry run must not write serve config")
	}
	apps, _ := svc.Apps.List(context.Background())
	if len(apps) != 0 {
		t.Fatal("dry run must not save the app")
	}
}

func TestUnpublishRemovesOnlyOwnEntry(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "d", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apps.Unpublish(ctx, "d", false); err != nil {
		t.Fatal(err)
	}
	if got := tn.ports(); len(got) != 1 || got[0] != 5111 {
		t.Fatalf("serve ports after unpublish = %v (5111 must stay)", got)
	}
	apps, _ := svc.Apps.List(ctx)
	if len(apps) != 0 {
		t.Fatal("app should be gone")
	}
	if _, err := svc.Apps.Unpublish(ctx, "d", false); code(err) != "not_found" {
		t.Fatalf("second unpublish err = %v", err)
	}
}

func TestUnpublishRefusesWhenEntryWasRetargeted(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "d", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	// a human re-points the entry by hand
	tn.raw = strings.Replace(tn.raw, "http://127.0.0.1:5199", "http://127.0.0.1:9999", 1)
	_, err := svc.Apps.Unpublish(ctx, "d", false)
	if code(err) != "serve_entry_changed" {
		t.Fatalf("err = %v", err)
	}
	// --keep-serve lets the user delete the record anyway
	if _, err := svc.Apps.Unpublish(ctx, "d", true); err != nil {
		t.Fatal(err)
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{"Demo App": "demo-app", "  JJZ  v2 ": "jjz-v2", "进京证": "", "a--b": "a-b"}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewKeyShape(t *testing.T) {
	k := newKey()
	if len(k) != 52 || strings.ToLower(k) != k || strings.Contains(k, "=") {
		t.Fatalf("key = %q", k)
	}
	if newKey() == k {
		t.Fatal("keys must differ")
	}
}

func TestRepublishSameIDAfterUnpublish(t *testing.T) {
	tn := newFakeTailnet(existing)
	svc := newSvc(t, tn, fakeProber{5199: netprobe.Loopback})
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "d", ID: "demo-a", Port: 5199}); err != nil {
			t.Fatalf("round %d publish: %v", i+1, err)
		}
		if _, err := svc.Apps.Unpublish(ctx, "demo-a", false); err != nil {
			t.Fatalf("round %d unpublish: %v", i+1, err)
		}
	}
	if got := tn.ports(); len(got) != 1 || got[0] != 5111 {
		t.Fatalf("serve ports = %v, want only the pre-existing 5111", got)
	}
}
