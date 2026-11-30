package service

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/url"
	"os"
	"reflect"
	"sync"
	"syscall"
	"testing"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/store"
)

// refused is what a client gets when nothing listens at the address.
func refused() error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}
}

// entryRefused is a probe of address that could not get a TLS handshake up,
// as when the port is held by a service speaking plain HTTP.
func entryRefused(address string) error {
	return &url.Error{Op: "Get", URL: address, Err: tls.RecordHeaderError{Msg: "wrong version number"}}
}

func TestEntryAnswers(t *testing.T) {
	page := discover.Probe{HTML: true, Status: 200}
	notFound := discover.Probe{Status: 404}
	badCert := &url.Error{Op: "Get", URL: "https://box.tail1.ts.net:8443/", Err: &tls.CertificateVerificationError{Err: errors.New("x509: certificate signed by unknown authority")}}
	noName := &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "box.tail1.ts.net"}}
	for _, tc := range []struct {
		name    string
		p       discover.Probe
		err     error
		own     discover.Probe
		answers bool
	}{
		{"the page", page, nil, page, true},
		{"a redirect", discover.Probe{Status: 302}, nil, page, true},
		{"a login", discover.Probe{Status: 401}, nil, page, true},
		{"forbidden", discover.Probe{Status: 403}, nil, page, true},
		{"an error the service does not give itself, as Home Assistant's 400", discover.Probe{Status: 400}, nil, page, false},
		{"a 404 the service does not give itself", notFound, nil, page, false},
		{"a 404 the service gives itself too", notFound, nil, notFound, true},
		{"a 5xx", discover.Probe{Status: 502}, nil, page, false},
		{"nothing listens", discover.Probe{}, refused(), page, false},
		{"the TLS handshake fails", discover.Probe{}, entryRefused("https://box.tail1.ts.net:32400/"), page, false},
		{"the certificate is not trusted", discover.Probe{}, badCert, page, false},
		{"a timeout is not held against the entry", discover.Probe{}, context.DeadlineExceeded, page, true},
		{"a name that does not resolve here is not held against the entry", discover.Probe{}, noName, page, true},
		{"a reset is not held against the entry", discover.Probe{}, errors.New("read: connection reset by peer"), page, true},
	} {
		if got := entryAnswers(tc.p, tc.err, tc.own); got != tc.answers {
			t.Errorf("%s: entryAnswers = %v, want %v", tc.name, got, tc.answers)
		}
	}
}

func TestEntryJudgeTarget(t *testing.T) {
	const entry = "https://box.tail1.ts.net:8443/"
	own := discover.Probe{HTML: true, Status: 200}
	j := newEntryJudge([]discover.Listen{
		{Port: 8123, Bind: discover.BindAll},
		{Port: 18789, Bind: discover.BindLoopback},
		{Port: 2283, Bind: discover.BindIP, IP: "192.168.1.162"},
		{Port: 9443, Bind: discover.BindIP, IP: "100.90.80.9"},
	}, "100.90.80.9")
	if tg, ok := j.target(8123, entry, false, own); !ok || tg.port != 8123 || tg.url != entry ||
		tg.direct != "http://100.90.80.9:8123/" || tg.own.Status != 200 {
		t.Fatalf("a service on every interface: %+v ok = %v", tg, ok)
	}
	// Bound to the Tailscale address itself: that address is the direct one.
	if tg, ok := j.target(9443, entry, false, own); !ok || tg.direct != "http://100.90.80.9:9443/" {
		t.Fatalf("a service on the Tailscale address: %+v ok = %v", tg, ok)
	}
	for _, tc := range []struct {
		name string
		port int
	}{
		{"loopback only", 18789},
		{"bound to a LAN address", 2283},
		{"a port with no listener", 9999},
	} {
		if _, ok := j.target(tc.port, entry, false, own); ok {
			t.Errorf("%s: judged, want left alone", tc.name)
		}
	}
	// Answered only through loopback: it is a loopback service, whatever it is bound to.
	if _, ok := j.target(8123, entry, true, own); ok {
		t.Error("answered through loopback only: judged, want left alone")
	}
	// No Tailscale address known: nothing to fall back to.
	j = newEntryJudge([]discover.Listen{{Port: 8123, Bind: discover.BindAll}}, "")
	if _, ok := j.target(8123, entry, false, own); ok {
		t.Error("no Tailscale address: judged, want left alone")
	}
	// The entry on the service's own port number: from this machine the probe
	// would not go through the entry.
	j = newEntryJudge([]discover.Listen{{Port: 32400, Bind: discover.BindAll}}, "100.90.80.9")
	if _, ok := j.target(32400, "https://box.tail1.ts.net:32400/", false, own); ok {
		t.Error("the service's own port number: judged, want left alone")
	}
	// The entry's port held on every interface by some other service.
	j = newEntryJudge([]discover.Listen{{Port: 8123, Bind: discover.BindAll}, {Port: 8443, Bind: discover.BindAll}}, "100.90.80.9")
	if _, ok := j.target(8123, entry, false, own); ok {
		t.Error("the entry's port held by another service: judged, want left alone")
	}
	// 443 is written without a port.
	j = newEntryJudge([]discover.Listen{{Port: 8123, Bind: discover.BindAll}}, "100.90.80.9")
	if tg, ok := j.target(8123, "https://box.tail1.ts.net/", false, own); !ok || tg.url != "https://box.tail1.ts.net/" {
		t.Fatalf("443: %+v ok = %v", tg, ok)
	}
	// As buildCandidates reads the listeners, the last one for a port decides.
	j = newEntryJudge([]discover.Listen{{Port: 8123, Bind: discover.BindLoopback}, {Port: 8123, Bind: discover.BindAll}}, "100.90.80.9")
	if _, ok := j.target(8123, entry, false, own); !ok {
		t.Error("the last listener decides: not judged")
	}
}

func TestEntryFallback(t *testing.T) {
	src := &fakeSource{}
	var mu sync.Mutex
	asked := []string{}
	src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		mu.Lock()
		asked = append(asked, rawURL)
		mu.Unlock()
		switch rawURL {
		case "https://box.tail1.ts.net:8443/":
			return discover.Probe{Status: 400}, nil
		case "https://box.tail1.ts.net:10443/":
			return discover.Probe{}, refused()
		case "https://box.tail1.ts.net:9443/":
			return discover.Probe{}, context.DeadlineExceeded // cannot tell
		}
		return discover.Probe{HTML: true, Status: 200}, nil
	}
	page := discover.Probe{HTML: true, Status: 200}
	got := entryFallback(bg, src, []entryTarget{
		{port: 8123, url: "https://box.tail1.ts.net:8443/", direct: "http://100.90.80.9:8123/", own: page},
		{port: 5244, url: "https://box.tail1.ts.net:10443/", direct: "http://100.90.80.9:5244/", own: page},
		{port: 9095, url: "https://box.tail1.ts.net:9443/", direct: "http://100.90.80.9:9095/", own: page},
		{port: 2283, url: "https://box.tail1.ts.net:8444/", direct: "http://100.90.80.9:2283/", own: page},
	})
	want := map[int]string{8123: "http://100.90.80.9:8123/", 5244: "http://100.90.80.9:5244/"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entryFallback = %v, want %v", got, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 4 {
		t.Fatalf("probed %v, want each entry once", asked)
	}
}

// TestScanFallsBackFromAnEntryThatDoesNotAnswer is 162 on 2026-12-01: Home
// Assistant on every interface behind a user-made entry that answers 400 to
// every proxied request, and Plex behind an entry on its own port number,
// which from this machine reaches Plex itself while it works from the
// tailnet. The first takes the direct address, the second keeps its entry.
func TestScanFallsBackFromAnEntryThatDoesNotAnswer(t *testing.T) {
	var now int64 = 1763100000000
	// The LAN address is the one a scan records, which must be this machine's
	// for the app's local address to be recognised as local.
	ip := lanAddressOfThisMachine()
	if ip == "" {
		t.Skip("this machine has no network card address to test with")
	}
	src := &fakeSource{lan: ip}
	src.listeners = []discover.Listen{{Port: 8123, Bind: discover.BindAll}, {Port: 32400, Bind: discover.BindAll}}
	haAnswers := 400
	var mu sync.Mutex
	asked := map[string]int{}
	src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		mu.Lock()
		asked[rawURL]++
		mu.Unlock()
		switch rawURL {
		case "http://127.0.0.1:8123/":
			return discover.Probe{HTML: true, Status: 200, Title: "Home Assistant"}, nil
		case "http://127.0.0.1:32400/":
			return discover.Probe{HTML: true, Status: 401}, nil
		case "https://box.tail1.ts.net:8443/":
			return discover.Probe{Status: haAnswers}, nil
		case "https://box.tail1.ts.net:32400/":
			return discover.Probe{}, entryRefused(rawURL)
		}
		return discover.Probe{}, errors.New("unexpected probe " + rawURL)
	}
	tn := newFakeTailnet(`{"TCP":{"8443":{"HTTPS":true},"32400":{"HTTPS":true}},
	  "Web":{"box.tail1.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8123"}}},
	         "box.tail1.ts.net:32400":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:32400"}}}}}`)
	tn.ips = []string{"100.90.80.9"}
	svc, st := newDiscSvc(t, src, tn, nil, &now)

	// Both apps were adopted while both entries were taken at their word.
	apps := []store.App{
		{ID: "ha", HostID: "local", Name: "Home Assistant", Kind: "link", Owner: "user", Source: "discovered", Status: "active",
			URL: "http://" + ip + ":8123/", LocalURL: "http://" + ip + ":8123/", Port: 8123,
			RemoteURL: "https://box.tail1.ts.net:8443/", CreatedAt: 1, UpdatedAt: 1},
		{ID: "plex", HostID: "local", Name: "Plex", Kind: "link", Owner: "user", Source: "discovered", Status: "active",
			URL: "http://" + ip + ":32400/", LocalURL: "http://" + ip + ":32400/", Port: 32400,
			RemoteURL: "https://box.tail1.ts.net:32400/", CreatedAt: 1, UpdatedAt: 1},
	}
	for _, a := range apps {
		if err := st.InsertApp(bg, a); err != nil {
			t.Fatal(err)
		}
	}
	scan := func() {
		t.Helper()
		now += 60_000
		if _, err := svc.Discovery.Scan(bg); err != nil {
			t.Fatal(err)
		}
	}
	app := func(id string) store.App {
		t.Helper()
		a, err := st.GetApp(bg, id)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	candidate := func(id string) store.CandidateRow {
		t.Helper()
		c, err := st.Reads().GetCandidate(bg, id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	const direct = "http://100.90.80.9:8123/"
	scan()
	local := "http://" + ip + ":8123/"
	if c := candidate("port:8123"); c.RemoteURL != direct || c.LocalURL != local || c.URL != local {
		t.Fatalf("the Home Assistant candidate = %+v", c)
	}
	if a := app("ha"); a.RemoteURL != direct || a.UpdatedAt <= 1 {
		t.Fatalf("the Home Assistant app = %+v", a)
	}
	if c := candidate("port:32400"); c.RemoteURL != "https://box.tail1.ts.net:32400/" {
		t.Fatalf("the Plex candidate = %+v, want its entry kept", c)
	}
	if a := app("plex"); a.RemoteURL != "https://box.tail1.ts.net:32400/" || a.UpdatedAt != 1 {
		t.Fatalf("Plex was touched: %+v", a)
	}
	mu.Lock()
	askedPlex := asked["https://box.tail1.ts.net:32400/"]
	askedHA := asked["https://box.tail1.ts.net:8443/"]
	mu.Unlock()
	if askedPlex != 0 || askedHA != 1 {
		t.Fatalf("probes: plex entry %d times, home assistant entry %d times", askedPlex, askedHA)
	}
	if ns, err := svc.Network.State(bg); err != nil {
		t.Fatal(err)
	} else if r := remoteOf(t, ns, "ha"); r.State != RemoteManual || r.Managed || r.URL != direct {
		t.Fatalf("the network page: %+v", r)
	}

	// Nothing moved: the next scan writes nothing.
	stamp := app("ha").UpdatedAt
	scan()
	if a := app("ha"); a.RemoteURL != direct || a.UpdatedAt != stamp {
		t.Fatalf("written again: %+v", a)
	}

	// An address set by hand is never touched, whichever it is.
	hand := "http://" + ip + ":8123/"
	if err := st.SetAppRemoteURL(bg, "ha", hand, 5); err != nil {
		t.Fatal(err)
	}
	scan()
	if a := app("ha"); a.RemoteURL != hand || a.UpdatedAt != 5 {
		t.Fatalf("a hand-set address was touched: %+v", a)
	}

	// The entry answers again: a candidate goes back to it; the app keeps
	// what it has until the address is cleared, then the next scan records
	// the entry's.
	haAnswers = 200
	scan()
	if c := candidate("port:8123"); c.RemoteURL != "https://box.tail1.ts.net:8443/" {
		t.Fatalf("once the entry answers, the candidate = %+v", c)
	}
	if a := app("ha"); a.RemoteURL != hand {
		t.Fatalf("the hand-set address was given up: %+v", a)
	}
	if err := st.SetAppRemoteURL(bg, "ha", "", 6); err != nil {
		t.Fatal(err)
	}
	scan()
	if a := app("ha"); a.RemoteURL != "https://box.tail1.ts.net:8443/" || a.UpdatedAt <= 6 {
		t.Fatalf("after clearing, the app = %+v", a)
	}

	// With no Tailscale address there is nothing to fall back to: the entry
	// stays, dead or not.
	haAnswers = 400
	tn.ips = nil
	scan()
	if c := candidate("port:8123"); c.RemoteURL != "https://box.tail1.ts.net:8443/" {
		t.Fatalf("without a Tailscale address the candidate = %+v, want the entry kept", c)
	}
}

func TestExposeJudgesTheUsersEntryLikeAScan(t *testing.T) {
	// The user cleared the address of an app whose hand-made entry answers
	// 400, and clicks「暴露」: the app gets the direct address, not the dead
	// entry's; once the entry answers, it gets the entry's.
	const entry = `{"TCP":{"8443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8123"}}}}}`
	e := newRemoteEnv(t, entry)
	e.tn.ips = []string{"100.90.80.9"}
	e.src.listeners = []discover.Listen{{Port: 8123, Bind: discover.BindAll}}
	haAnswers := 400
	e.src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		if rawURL == "http://127.0.0.1:8123/" {
			return discover.Probe{HTML: true, Status: 200}, nil
		}
		return discover.Probe{Status: haAnswers}, nil
	}
	link, err := e.svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "Home Assistant", URL: "http://127.0.0.1:8123/"})
	if err != nil {
		t.Fatal(err)
	}
	e.dial["127.0.0.1:8123"] = true

	const direct = "http://100.90.80.9:8123/"
	if _, err := e.svc.Apps.Expose(bg, link.ID); code(err) != "not_exposable" || fixHint(err) != "already exposed at "+direct {
		t.Fatalf("Expose: %v (hint %q)", err, fixHint(err))
	}
	if a, _ := e.svc.Apps.Get(bg, link.ID); a.RemoteURL != direct || a.Kind != "link" || a.Managed {
		t.Fatalf("app = %+v", a)
	}
	if e.tn.writes != 0 {
		t.Fatalf("tailscale serve was written %d times", e.tn.writes)
	}
	if r := remoteOf(t, e.state(t), link.ID); r.State != RemoteManual || r.URL != direct {
		t.Fatalf("the network page: %+v", r)
	}

	if err := e.st.SetAppRemoteURL(bg, link.ID, "", 3); err != nil {
		t.Fatal(err)
	}
	haAnswers = 200
	const want = "https://box.tailnet-name.ts.net:8443/"
	if _, err := e.svc.Apps.Expose(bg, link.ID); code(err) != "not_exposable" || fixHint(err) != "already exposed at "+want {
		t.Fatalf("Expose once the entry answers: %v (hint %q)", err, fixHint(err))
	}
	if a, _ := e.svc.Apps.Get(bg, link.ID); a.RemoteURL != want {
		t.Fatalf("app = %+v", a)
	}
}
