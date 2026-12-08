package service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/store"
)

// recording makes src's probes answer with answer and returns what was
// asked, in order.
func recording(src *fakeSource, answer func(rawURL string) (discover.Probe, error)) func() []string {
	var (
		mu    sync.Mutex
		asked []string
	)
	src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		mu.Lock()
		asked = append(asked, rawURL)
		mu.Unlock()
		return answer(rawURL)
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

// A port whose root answers HTTP (200..499) without HTML (e.g. a mihomo
// controller answering 401 JSON) is probed once at "/" and lands under
// 「发现 · 未采纳」(Other: true) instead of being dropped or brute-forced.
func TestScanPlacesNonHTMLLiveHTTPInOther(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		listeners: []discover.Listen{{Port: 9090, Bind: discover.BindAll, Inodes: []uint64{31}}},
		procs:     map[uint64]discover.Proc{31: {Name: "mihomo"}},
		lan:       "192.168.1.10",
	}
	asked := recording(src, func(rawURL string) (discover.Probe, error) {
		if rawURL == "http://127.0.0.1:9090/" {
			return discover.Probe{Status: 401}, nil // {"message":"Unauthorized"}
		}
		return discover.Probe{}, errors.New("unexpected probe " + rawURL)
	})
	tn := newFakeTailnet(`{}`)
	tn.ips = []string{"100.64.0.1"}
	svc, _ := newDiscSvc(t, src, tn, nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	// Only "/" is probed — no blind subpath guessing.
	if got := asked(); !slices.Equal(got, []string{"http://127.0.0.1:9090/"}) {
		t.Fatalf("asked %q", got)
	}
	if len(res.Candidates) != 1 {
		t.Fatalf("candidates = %+v", res.Candidates)
	}
	c := res.Candidates[0]
	if c.ID != "port:9090" || !c.Other || c.Process != "mihomo" || c.Name != "mihomo" {
		t.Fatalf("candidate = %+v", c)
	}
	if c.LocalURL != "http://192.168.1.10:9090/" || c.RemoteURL != "http://100.64.0.1:9090/" {
		t.Fatalf("addresses = %+v", c)
	}

	// Restoring it from「发现 · 未采纳」moves it back into「发现」and survives a rescan.
	restored, err := svc.Discovery.RestoreCandidate(bg, "port:9090")
	if err != nil {
		t.Fatal(err)
	}
	if restored.Other {
		t.Fatalf("restored candidate should not be Other: %+v", restored)
	}
	now += 60_000
	res, err = svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].Other {
		t.Fatalf("after rescan restored candidate must stay out of Other: %+v", res.Candidates)
	}
}

// Restoring a non-HTML candidate from「发现 · 未采纳」moves it into「发现 · 端口」
// and survives rescans and stale purge; adopting it directly also clears Other.
func TestRestoreAndAdoptNonHTMLCandidateSurviveRescan(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		listeners: []discover.Listen{{Port: 8080, Bind: discover.BindAll, Inodes: []uint64{10}}},
		procs:     map[uint64]discover.Proc{10: {Name: "web"}},
		lan:       "192.168.1.10",
	}
	src.probeFn = func(context.Context, string) (discover.Probe, error) {
		return discover.Probe{Status: 200}, nil
	}
	svc, st := newDiscSvc(t, src, newFakeTailnet(`{}`), nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 || !res.Candidates[0].Other {
		t.Fatalf("initial scan: %+v", res.Candidates)
	}

	// Restore brings it into normal discovery and survives rescans.
	restored, err := svc.Discovery.RestoreCandidate(bg, "port:8080")
	if err != nil {
		t.Fatal(err)
	}
	if restored.Other {
		t.Fatalf("restored candidate should not be Other: %+v", restored)
	}
	now += 60_000
	res, err = svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].Other {
		t.Fatalf("restored candidate must stay out of Other after rescan: %+v", res.Candidates)
	}

	// Even if it goes offline for >24h, the explicit override row is not purged.
	src.listeners = nil
	now += 60_000
	if _, err := svc.Discovery.Scan(bg); err != nil {
		t.Fatal(err)
	}
	if n, err := st.DeleteStaleCandidates(bg, now+48*3600*1000); err != nil || n != 0 {
		t.Fatalf("DeleteStaleCandidates = %d, %v; want 0 (explicit override kept)", n, err)
	}

	// Directly adopting a non-HTML candidate promotes its visibility to normal too.
	src.listeners = []discover.Listen{{Port: 9091, Bind: discover.BindAll, Inodes: []uint64{11}}}
	src.procs[11] = discover.Proc{Name: "api"}
	now += 60_000
	res, err = svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	var apiCand *Candidate
	for i := range res.Candidates {
		if res.Candidates[i].ID == "port:9091" {
			apiCand = &res.Candidates[i]
		}
	}
	if apiCand == nil || !apiCand.Other {
		t.Fatalf("port:9091 should start in Other: %+v", res.Candidates)
	}
	if _, err := svc.Discovery.Adopt(bg, ActorUser, "port:9091"); err != nil {
		t.Fatal(err)
	}
	cands, err := svc.Discovery.Candidates(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cands {
		if c.ID == "port:9091" && c.Other {
			t.Fatalf("adopted candidate must have Other=false: %+v", c)
		}
	}
}

// Errors and 5xx are still dropped; live 200..499 HTTP (HTML or not) is kept.
func TestScanProbeClassification(t *testing.T) {
	for _, tc := range []struct {
		name      string
		answer    discover.Probe
		err       error
		cands     int
		wantOther bool
	}{
		{"HTML page with title at root", discover.Probe{HTML: true, Status: 200, Title: "My Service"}, nil, 1, false},
		{"unnamed HTML page (端口 N)", discover.Probe{HTML: true, Status: 200}, nil, 1, true},
		{"JSON 200 at root", discover.Probe{Status: 200}, nil, 1, true},
		{"JSON 401 at root", discover.Probe{Status: 401}, nil, 1, true},
		{"connection error", discover.Probe{}, errors.New("connection refused"), 0, false},
		{"503 service unavailable", discover.Probe{HTML: true, Status: 503}, nil, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now int64 = 1763100000000
			src := &fakeSource{listeners: []discover.Listen{{Port: 4000, Bind: discover.BindAll}}}
			src.probeFn = func(context.Context, string) (discover.Probe, error) {
				return tc.answer, tc.err
			}
			svc, _ := newDiscSvc(t, src, newFakeTailnet(`{}`), nil, &now)
			res, err := svc.Discovery.Scan(bg)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Candidates) != tc.cands {
				t.Fatalf("candidates = %+v, want %d", res.Candidates, tc.cands)
			}
			if tc.cands == 1 && res.Candidates[0].Other != tc.wantOther {
				t.Fatalf("other = %v, want %v", res.Candidates[0].Other, tc.wantOther)
			}
		})
	}
}

// An app configured via「应用设置」with a sub-path (e.g. /ui/) keeps its path
// across rescans, serve entry following, and Expose.
func TestScanKeepsThePagePathWithAUsersServeEntry(t *testing.T) {
	var now int64 = 1763100000000
	ip := lanAddressOfThisMachine()
	if ip == "" {
		t.Skip("this machine has no network card address to test with")
	}
	const entry = "https://box.tail1.ts.net:8446/"
	entryStatus := 401
	src := &fakeSource{
		listeners: []discover.Listen{{Port: 9090, Bind: discover.BindAll, Inodes: []uint64{31}}},
		procs:     map[uint64]discover.Proc{31: {Name: "mihomo"}},
		lan:       ip,
	}
	src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		switch rawURL {
		case "http://127.0.0.1:9090/":
			return discover.Probe{Status: 401}, nil
		case entry:
			return discover.Probe{Status: entryStatus}, nil
		}
		return discover.Probe{}, errors.New("unexpected probe " + rawURL)
	}
	tn := newFakeTailnet(`{"TCP":{"8446":{"HTTPS":true}},
	  "Web":{"box.tail1.ts.net:8446":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9090"}}}}}`)
	tn.ips = []string{"100.64.0.1"}
	svc, st := newDiscSvc(t, src, tn, nil, &now)
	if err := st.InsertApp(bg, store.App{ID: "mihomo", HostID: "local", Name: "MetaCubeXD", Kind: "link", Owner: "user", Source: "discovered",
		Status: "active", URL: "http://" + ip + ":9090/ui/", LocalURL: "http://" + ip + ":9090/ui/", Port: 9090, CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	scan := func() {
		t.Helper()
		now += 60_000
		if _, err := svc.Discovery.Scan(bg); err != nil {
			t.Fatal(err)
		}
	}
	app := func() store.App {
		t.Helper()
		a, err := st.GetApp(bg, "mihomo")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	scan()
	if a := app(); a.RemoteURL != "https://box.tail1.ts.net:8446/ui/" || a.Name != "MetaCubeXD" || a.LocalURL != "http://"+ip+":9090/ui/" {
		t.Fatalf("app = %+v", a)
	}

	// The entry goes dead: fallback direct address still preserves /ui/.
	entryStatus = 502
	scan()
	if a := app(); a.RemoteURL != "http://100.64.0.1:9090/ui/" {
		t.Fatalf("app = %+v", a)
	}
}

// An entry of Hearth's own serves the whole service too: the app's tailnet
// address is the entry's at the page's path, whether Hearth makes the entry
// or finds one the user made.
func TestExposeKeepsThePagePath(t *testing.T) {
	adopted := store.App{ID: "mihomo", HostID: "local", Name: "Dashboard", Kind: "link", Owner: "user", Source: "discovered",
		Status: "active", URL: "http://127.0.0.1:9090/ui/", LocalURL: "http://127.0.0.1:9090/ui/", Port: 9090, CreatedAt: 1, UpdatedAt: 1}

	e := newRemoteEnv(t, emptyServe)
	if err := e.st.InsertApp(bg, adopted); err != nil {
		t.Fatal(err)
	}
	e.dial["127.0.0.1:9090"] = true
	app, err := e.svc.Apps.Expose(bg, adopted.ID)
	if err != nil {
		t.Fatal(err)
	}
	if app.RemoteURL != "https://box.tailnet-name.ts.net:9090/ui/" || app.LocalURL != adopted.LocalURL || app.URL != adopted.URL {
		t.Fatalf("app = %+v", app)
	}
	if got := e.serve().ProxyTarget(remoteDNS, 9090); got != "http://127.0.0.1:9090" {
		t.Fatalf("the entry forwards to %q", got)
	}

	const want = "https://box.tailnet-name.ts.net:8446/ui/"
	u := newRemoteEnv(t, `{"Foreground":{"a1":{"TCP":{"8446":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:8446":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9090/"}}}}}}}`)
	if err := u.st.InsertApp(bg, adopted); err != nil {
		t.Fatal(err)
	}
	u.dial["127.0.0.1:9090"] = true
	if _, err := u.svc.Apps.Expose(bg, adopted.ID); code(err) != "not_exposable" || fixHint(err) != "already exposed at "+want {
		t.Fatalf("Expose: %v (hint %q)", err, fixHint(err))
	}
	if a, _ := u.st.GetApp(bg, adopted.ID); a.RemoteURL != want || u.tn.writes != 0 {
		t.Fatalf("app = %+v, writes = %d", a, u.tn.writes)
	}
}

// A tailscale serve frontend listener on the tailnet CGNAT IP (e.g. 10443
// proxying to Docker 5244) must not be probed as a standalone service and must
// not land in「发现 · 未采纳」. When serve shares a port with a loopback service
// (e.g. 8096), only loopback is probed.
func TestScanSkipsTailscaleServeFrontendPort(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		listeners: []discover.Listen{
			{Port: 5244, Bind: discover.BindAll, Inodes: []uint64{1}},
			{Port: 8096, Bind: discover.BindIP, IP: "100.64.0.2", Inodes: []uint64{2}, Loopback: true},
			{Port: 10443, Bind: discover.BindIP, IP: "100.64.0.2", Inodes: []uint64{3}},
		},
		containers: []discover.Container{
			{Name: "alist", Image: "xhofe/alist:latest", Ports: []discover.ContainerPort{{Public: 5244, Bind: discover.BindAll}}},
		},
		procs: map[uint64]discover.Proc{
			2: {Name: "jellyfin"},
			3: {Name: "tailscaled"},
		},
		lan: "192.168.1.10",
	}
	asked := recording(src, func(rawURL string) (discover.Probe, error) {
		switch rawURL {
		case "http://127.0.0.1:5244/":
			return discover.Probe{HTML: true, Status: 200, Title: "AList"}, nil
		case "http://127.0.0.1:8096/":
			return discover.Probe{HTML: true, Status: 200, Title: "Jellyfin"}, nil
		case "https://ubuntu.tailnet-name.ts.net:10443/", "https://ubuntu.tailnet-name.ts.net:8096/":
			return discover.Probe{HTML: true, Status: 200}, nil
		case "http://100.64.0.2:10443/", "http://100.64.0.2:8096/":
			t.Fatalf("must not probe tailscale serve frontend %s", rawURL)
		}
		return discover.Probe{}, errors.New("unexpected probe " + rawURL)
	})
	tn := newFakeTailnet(`{"TCP":{"10443":{"HTTPS":true},"8096":{"HTTPS":true}},
	  "Web":{
	    "ubuntu.tailnet-name.ts.net:10443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:5244"}}},
	    "ubuntu.tailnet-name.ts.net:8096":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8096"}}}
	  }}`)
	tn.dns = "ubuntu.tailnet-name.ts.net."
	tn.ips = []string{"100.64.0.2"}
	svc, _ := newDiscSvc(t, src, tn, nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 2 {
		t.Fatalf("candidates = %+v, want 2 (alist + jellyfin, no 10443)", res.Candidates)
	}
	byID := map[string]Candidate{}
	for _, c := range res.Candidates {
		byID[c.ID] = c
	}
	if c, ok := byID["docker:alist:5244"]; !ok || c.Other || c.RemoteURL != "https://ubuntu.tailnet-name.ts.net:10443/" {
		t.Fatalf("alist = %+v", c)
	}
	if c, ok := byID["port:8096"]; !ok || c.Other || c.Bind != "loopback" || c.RemoteURL != "https://ubuntu.tailnet-name.ts.net:8096/" {
		t.Fatalf("jellyfin = %+v", c)
	}
	for _, u := range asked() {
		if u == "http://100.64.0.2:10443/" || u == "http://100.64.0.2:8096/" {
			t.Fatalf("probed serve frontend %s", u)
		}
	}
}
