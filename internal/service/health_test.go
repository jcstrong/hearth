package service

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

// mapDialer is a dialer over a set of listening addresses.
type mapDialer map[string]bool

func (m mapDialer) dial(_ context.Context, addr string) error {
	if m[addr] {
		return nil
	}
	return errors.New("connection refused")
}

// recordingTransport answers every request with a fixed status and records
// the URLs it saw.
type recordingTransport struct {
	mu     sync.Mutex
	urls   []string
	status int
}

func (rt *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.mu.Lock()
	rt.urls = append(rt.urls, r.URL.String())
	st := rt.status
	rt.mu.Unlock()
	return &http.Response{
		StatusCode: st, Status: strconv.Itoa(st),
		Body: io.NopCloser(strings.NewReader("")), Header: http.Header{},
	}, nil
}

func (rt *recordingTransport) seen() []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return append([]string(nil), rt.urls...)
}

// healthEnv wires a service set with a movable clock, a fake dialer and a
// recording HTTP transport; mutate can swap either for the real thing.
type healthEnv struct {
	svc  *Services
	st   *store.Store
	hc   *HealthChecker
	now  *time.Time
	dial mapDialer
	rt   *recordingTransport
}

func newHealthEnv(t *testing.T, mutate func(d *Deps)) *healthEnv {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := time.Unix(3000, 0)
	e := &healthEnv{st: st, now: &clock, dial: mapDialer{}, rt: &recordingTransport{status: 200}}
	d := Deps{
		Store: st, Tailnet: newFakeTailnet(existing), Prober: fakeProber{},
		Now:  func() time.Time { return *e.now },
		Dial: e.dial.dial,
		HTTP: &http.Client{Transport: e.rt},
	}
	if mutate != nil {
		mutate(&d)
	}
	e.svc = New(d)
	e.hc = e.svc.NewHealthChecker(time.Hour, time.Hour)
	return e
}

func (e *healthEnv) insert(t *testing.T, a store.App) {
	t.Helper()
	if err := e.st.InsertApp(bg, a); err != nil {
		t.Fatal(err)
	}
}

func (e *healthEnv) app(t *testing.T, id string) store.App {
	t.Helper()
	a, err := e.st.GetApp(bg, id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (e *healthEnv) check(t *testing.T) {
	t.Helper()
	if err := e.hc.CheckOnce(bg); err != nil {
		t.Fatal(err)
	}
}

func (e *healthEnv) advance(d time.Duration) { *e.now = e.now.Add(d) }

func TestHealthServiceUpAndDown(t *testing.T) {
	// Real listener and the real default dialer (Deps.Dial nil).
	e := newHealthEnv(t, func(d *Deps) { d.Dial = nil })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	e.insert(t, store.App{ID: "svc", HostID: "local", Name: "Svc", Kind: "service", Owner: "t", Source: "cli",
		Status: "active", Port: port, CreatedAt: 1, UpdatedAt: 1})

	e.check(t)
	if got := e.app(t, "svc").Health; got != "up" {
		t.Fatalf("round 1 health = %q, want up", got)
	}
	l.Close()
	e.check(t)
	if got := e.app(t, "svc").Health; got != "up" {
		t.Fatalf("first failure must keep up, got %q", got)
	}
	e.check(t)
	if got := e.app(t, "svc").Health; got != "down" {
		t.Fatalf("second failure must be down, got %q", got)
	}
	l2, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	e.check(t)
	if got := e.app(t, "svc").Health; got != "up" {
		t.Fatalf("one success must recover up, got %q", got)
	}
}

func TestHealthStaticPort(t *testing.T) {
	e := newHealthEnv(t, nil)
	e.dial["127.0.0.1:17800"] = true
	e.insert(t, store.App{ID: "site", HostID: "local", Name: "Site", Kind: "static", Owner: "t", Source: "cli",
		Status: "active", Port: 17800, CreatedAt: 1, UpdatedAt: 1})
	e.check(t)
	if got := e.app(t, "site").Health; got != "up" {
		t.Fatalf("health = %q, want up", got)
	}
	delete(e.dial, "127.0.0.1:17800")
	e.check(t)
	e.check(t)
	if got := e.app(t, "site").Health; got != "down" {
		t.Fatalf("health = %q, want down", got)
	}
}

func TestHealthLinkLocalURL(t *testing.T) {
	// A real local server through the real default HTTP client.
	e := newHealthEnv(t, func(d *Deps) { d.HTTP = nil })
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	e.insert(t, store.App{ID: "lnk", HostID: "local", Name: "Lnk", Kind: "link", Owner: "t", Source: "discovered",
		Status: "active", LocalURL: srv.URL, CreatedAt: 1, UpdatedAt: 1})

	e.check(t)
	if got := e.app(t, "lnk").Health; got != "up" {
		t.Fatalf("200 must be up, got %q", got)
	}
	status = 503
	e.check(t)
	if got := e.app(t, "lnk").Health; got != "up" {
		t.Fatalf("one 503 must keep up, got %q", got)
	}
	e.check(t)
	if got := e.app(t, "lnk").Health; got != "down" {
		t.Fatalf("two 503s must be down, got %q", got)
	}
}

func TestHealthLinkRedirectNotFollowed(t *testing.T) {
	// The real default HTTP client, which follows redirects unless told not to.
	e := newHealthEnv(t, func(d *Deps) { d.HTTP = nil })
	// Where the redirect leads: https on a self-signed certificate, the way
	// Cockpit answers plain http on a LAN address.
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	t.Cleanup(secure.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, secure.URL, http.StatusMovedPermanently)
	}))
	t.Cleanup(srv.Close)
	e.insert(t, store.App{ID: "redir", HostID: "local", Name: "Redir", Kind: "link", Owner: "t", Source: "discovered",
		Status: "active", LocalURL: srv.URL, CreatedAt: 1, UpdatedAt: 1})

	// Two rounds: a followed redirect fails the certificate check every time,
	// which would judge the service down.
	for range 2 {
		e.check(t)
	}
	if got := e.app(t, "redir").Health; got != "up" {
		t.Fatalf("a 301 from the service itself must be up, got %q", got)
	}
}

func TestHealthLinkURLScope(t *testing.T) {
	e := newHealthEnv(t, nil)
	e.insert(t, store.App{ID: "far", HostID: "local", Name: "Far", Kind: "link", Owner: "t", Source: "manual",
		Status: "active", URL: "https://example.com/", CreatedAt: 1, UpdatedAt: 1})
	e.insert(t, store.App{ID: "lan", HostID: "local", Name: "Lan", Kind: "link", Owner: "t", Source: "manual",
		Status: "active", URL: "http://192.168.1.10/", CreatedAt: 2, UpdatedAt: 2})

	e.check(t)
	// A public url is never probed: health stays unknown, no request made.
	if got := e.app(t, "far").Health; got != "unknown" {
		t.Errorf("far health = %q, want unknown", got)
	}
	if got := e.app(t, "far").HealthCheckedAt; got != 0 {
		t.Errorf("far must not be probed, health_checked_at = %d", got)
	}
	if urls := e.rt.seen(); len(urls) != 1 {
		t.Fatalf("requests = %v, want exactly the lan probe", urls)
	}
	// A private url is probed and, with the fake transport answering 200, up.
	if got := e.app(t, "lan").Health; got != "up" {
		t.Errorf("lan health = %q, want up", got)
	}
	if urls := e.rt.seen(); urls[0] != "http://192.168.1.10/" {
		t.Errorf("probed url = %q", urls[0])
	}
}

func TestHealthRun(t *testing.T) {
	var (
		mu    sync.Mutex
		calls int
		e     *healthEnv
	)
	e = newHealthEnv(t, func(d *Deps) {
		d.Dial = func(ctx context.Context, addr string) error {
			mu.Lock()
			calls++
			mu.Unlock()
			return e.dial.dial(ctx, addr)
		}
	})
	e.dial["127.0.0.1:7001"] = true
	e.insert(t, store.App{ID: "svc", HostID: "local", Name: "Svc", Kind: "service", Owner: "t", Source: "cli",
		Status: "active", Port: 7001, CreatedAt: 1, UpdatedAt: 1})

	ctx, cancel := context.WithCancel(bg)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.svc.NewHealthChecker(5*time.Millisecond, 10*time.Millisecond).Run(ctx)
	}()
	time.Sleep(120 * time.Millisecond)
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if calls < 2 {
		t.Fatalf("dial calls = %d, want at least 2 rounds", calls)
	}
	if got := e.app(t, "svc").Health; got != "up" {
		t.Fatalf("health = %q", got)
	}
}

func TestHealthStampAndCheckedAt(t *testing.T) {
	e := newHealthEnv(t, nil)
	e.dial["127.0.0.1:6001"] = true
	e.insert(t, store.App{ID: "svc", HostID: "local", Name: "Svc", Kind: "service", Owner: "t", Source: "cli",
		Status: "active", Port: 6001, CreatedAt: 1, UpdatedAt: 1})

	stamp := func() (int, int64) {
		n, m, err := e.st.Reads().AppsStamp(bg)
		if err != nil {
			t.Fatal(err)
		}
		return n, m
	}
	e.check(t)
	count, maxUpdated := stamp()
	checked := e.app(t, "svc").HealthCheckedAt
	if e.app(t, "svc").Health != "up" {
		t.Fatalf("health = %q", e.app(t, "svc").Health)
	}

	// A quiet round: same judgement, health_checked_at moves, updated_at does not.
	e.advance(time.Minute)
	e.check(t)
	if n, m := stamp(); n != count || m != maxUpdated {
		t.Fatalf("quiet round must not bump updated_at: stamp %d/%d, want %d/%d", n, m, count, maxUpdated)
	}
	if got := e.app(t, "svc").HealthCheckedAt; got <= checked {
		t.Fatalf("health_checked_at must move every round: %d then %d", checked, got)
	}

	// A state change bumps updated_at.
	delete(e.dial, "127.0.0.1:6001")
	e.check(t)
	e.check(t)
	if _, m := stamp(); m <= maxUpdated {
		t.Fatalf("state change must bump updated_at: %d, want > %d", m, maxUpdated)
	}
	if got := e.app(t, "svc").Health; got != "down" {
		t.Fatalf("health = %q, want down", got)
	}
}
