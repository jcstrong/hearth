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

// A service whose root is an API and whose page sits under a known path: a
// mihomo controller answers 401 JSON at the root of its port and serves its
// dashboard under /ui/. The scan asks for the pages in discover.SubPaths once
// the root answered HTTP without a page, and the path that answered belongs
// to every address of the service (162, 2026-12-01: the service on port 9090
// was not found at all).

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

// controllerAnswers is what a mihomo controller answers on port 9090.
func controllerAnswers(rawURL string) (discover.Probe, error) {
	switch rawURL {
	case "http://127.0.0.1:9090/":
		return discover.Probe{Status: 401}, nil // {"message":"Unauthorized"}
	case "http://127.0.0.1:9090/ui/":
		return discover.Probe{HTML: true, Status: 200, Title: "Proxy Panel"}, nil
	}
	return discover.Probe{}, errors.New("unexpected probe " + rawURL)
}

func TestScanAsksSubPathsWhenTheRootIsNotAPage(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		listeners: []discover.Listen{{Port: 9090, Bind: discover.BindAll, Inodes: []uint64{31}}},
		procs:     map[uint64]discover.Proc{31: {Name: "mihomo"}},
		lan:       "192.168.1.10",
	}
	asked := recording(src, controllerAnswers)
	tn := newFakeTailnet(`{}`)
	tn.ips = []string{"100.64.0.1"}
	svc, _ := newDiscSvc(t, src, tn, nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	// The root, then the first sub-path, which answered: nothing more.
	if got := asked(); !slices.Equal(got, []string{"http://127.0.0.1:9090/", "http://127.0.0.1:9090/ui/"}) {
		t.Fatalf("asked %q", got)
	}
	if len(res.Candidates) != 1 {
		t.Fatalf("candidates = %+v", res.Candidates)
	}
	c := res.Candidates[0]
	if c.ID != "port:9090" || c.Name != "Proxy Panel" || c.Title != "Proxy Panel" || c.Process != "mihomo" || c.Bind != "all" {
		t.Fatalf("candidate = %+v", c)
	}
	if c.LocalURL != "http://192.168.1.10:9090/ui/" || c.RemoteURL != "http://100.64.0.1:9090/ui/" || c.URL != c.LocalURL {
		t.Fatalf("addresses = %+v", c)
	}
	// Adopted, it opens the dashboard from the LAN and from the tailnet alike.
	app, err := svc.Discovery.Adopt(bg, ActorUser, "port:9090")
	if err != nil {
		t.Fatal(err)
	}
	if app.LocalURL != "http://192.168.1.10:9090/ui/" || app.RemoteURL != "http://100.64.0.1:9090/ui/" || app.URL != app.LocalURL || app.Port != 9090 {
		t.Fatalf("app = %+v", app)
	}
}

// Only a root that answered HTTP without a page is asked further: a page at
// the root needs nothing, and where nothing speaks HTTP (or the service is
// down) a page under another path is not what is missing.
func TestScanAsksSubPathsOnlyOfARootThatAnsweredHTTP(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer discover.Probe
		err    error
		asks   int
		cands  int
	}{
		{"a page at the root", discover.Probe{HTML: true, Status: 200, Title: "Home"}, nil, 1, 1},
		{"JSON at the root", discover.Probe{Status: 200}, nil, 1 + len(discover.SubPaths), 0},
		{"an error at the root", discover.Probe{}, errors.New("connection refused"), 1, 0},
		{"a page that is down", discover.Probe{HTML: true, Status: 503}, nil, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var (
				now  int64 = 1763100000000
				mu   sync.Mutex
				asks int
			)
			src := &fakeSource{listeners: []discover.Listen{{Port: 4000, Bind: discover.BindAll}}}
			src.probeFn = func(context.Context, string) (discover.Probe, error) {
				mu.Lock()
				asks++
				mu.Unlock()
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
			mu.Lock()
			defer mu.Unlock()
			if asks != tc.asks {
				t.Fatalf("asked %d times, want %d", asks, tc.asks)
			}
		})
	}
}

func TestBuildCandidatesKeepsThePagePath(t *testing.T) {
	in := scanInput{
		listeners: []discover.Listen{{Port: 9090, Bind: discover.BindAll}, {Port: 9091, Bind: discover.BindAll}},
		probes: map[int]discover.Probe{
			9090: {HTML: true, Status: 200, Title: "Proxy Panel", Path: "/ui/"},
			9091: {HTML: true, Status: 200, Title: "Home"}, // the root, as every probe reports it
		},
		lanIPv4: "192.168.1.10", tailscaleIP: "100.64.0.1",
		scanAt: 1763200000000,
	}
	rows := buildCandidates(in)
	if c := findByID(rows, "port:9090"); c.LocalURL != "http://192.168.1.10:9090/ui/" ||
		c.RemoteURL != "http://100.64.0.1:9090/ui/" || c.URL != c.LocalURL {
		t.Fatalf("direct: %+v", c)
	}
	if c := findByID(rows, "port:9091"); c.LocalURL != "http://192.168.1.10:9091/" || c.RemoteURL != "http://100.64.0.1:9091/" {
		t.Fatalf("the root is unchanged: %+v", c)
	}

	// Behind a serve entry, the entry serves the whole service.
	in.remote = map[int]string{9090: "https://box.tail1.ts.net:8446/"}
	if c := findByID(buildCandidates(in), "port:9090"); c.RemoteURL != "https://box.tail1.ts.net:8446/ui/" {
		t.Fatalf("entry: %+v", c)
	}

	// With no LAN address to record, the tailnet address stands for the
	// candidate.
	in.remote, in.lanIPv4 = nil, ""
	if c := findByID(buildCandidates(in), "port:9090"); c.URL != "http://100.64.0.1:9090/ui/" {
		t.Fatalf("url: %+v", c)
	}
}

// An entry the user made for the service serves the whole service: the
// candidate's and the app's tailnet address are the entry's, at the page's
// path, and so is the direct address when the entry does not answer.
func TestScanKeepsThePagePathWithAUsersServeEntry(t *testing.T) {
	var now int64 = 1763100000000
	// The LAN address a scan records must be this machine's for the app's
	// local address to be recognised as its service's.
	ip := lanAddressOfThisMachine()
	if ip == "" {
		t.Skip("this machine has no network card address to test with")
	}
	const entry = "https://box.tail1.ts.net:8446/ui/"
	entryStatus := 200
	src := &fakeSource{
		listeners: []discover.Listen{{Port: 9090, Bind: discover.BindAll, Inodes: []uint64{31}}},
		procs:     map[uint64]discover.Proc{31: {Name: "mihomo"}},
		lan:       ip,
	}
	asked := recording(src, func(rawURL string) (discover.Probe, error) {
		if p, err := controllerAnswers(rawURL); err == nil {
			return p, nil
		}
		if rawURL != entry {
			return discover.Probe{}, errors.New("unexpected probe " + rawURL)
		}
		return discover.Probe{HTML: true, Status: entryStatus, Title: "Proxy Panel"}, nil
	})
	tn := newFakeTailnet(`{"TCP":{"8446":{"HTTPS":true}},
	  "Web":{"box.tail1.ts.net:8446":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9090"}}}}}`)
	tn.ips = []string{"100.64.0.1"}
	svc, st := newDiscSvc(t, src, tn, nil, &now)
	// Adopted by a scan that saw no entry.
	if err := st.InsertApp(bg, store.App{ID: "mihomo", HostID: "local", Name: "Dashboard", Kind: "link", Owner: "user", Source: "discovered",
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
	if c, err := st.Reads().GetCandidate(bg, "port:9090"); err != nil || c.RemoteURL != entry {
		t.Fatalf("candidate = %+v err = %v", c, err)
	}
	if a := app(); a.RemoteURL != entry || a.UpdatedAt <= 1 {
		t.Fatalf("app = %+v", a)
	}
	// The service for its root and its page, then the entry for the page.
	if got := asked(); !slices.Equal(got, []string{"http://127.0.0.1:9090/", "http://127.0.0.1:9090/ui/", entry}) {
		t.Fatalf("asked %q", got)
	}

	// The entry goes dead: the next scan gives the direct address, at the
	// page's path.
	stamp := app().UpdatedAt
	entryStatus = 502
	scan()
	const direct = "http://100.64.0.1:9090/ui/"
	if c, err := st.Reads().GetCandidate(bg, "port:9090"); err != nil || c.RemoteURL != direct {
		t.Fatalf("candidate = %+v err = %v", c, err)
	}
	if a := app(); a.RemoteURL != direct || a.UpdatedAt <= stamp {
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
	// The entry forwards to the service's root; the path is the app's.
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
