// Package lanproxy gives every app one listener of Hearth's own that forwards
// to the app. Apps stay bound to loopback; phones and other machines reach
// them through Hearth's access ports instead, which follow the scope of
// Hearth's own --listen: loopback only by default, the LAN when asked for.
package lanproxy

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"

	"github.com/jcstrong/hearth/internal/config"
)

// Target is one app the manager should be forwarding to: the port of its
// access port and where the app itself answers.
type Target struct {
	AppID string
	Port  int
	// Target is the app's base address, like http://127.0.0.1:5111. The path
	// of the request is appended to it, so it ends without a slash.
	Target string
}

type proxyState struct {
	port   int
	target string
	cancel context.CancelFunc
	srv    *http.Server
}

// Manager keeps one listener per target in sync with the target list, each
// bound to the host of Hearth's own listen address. A port that cannot be
// bound is logged and tried again on the next reconcile.
type Manager struct {
	list func(ctx context.Context) ([]Target, error)
	bind string
	log  *slog.Logger

	mu      sync.Mutex
	running map[string]*proxyState
}

// NewManager creates a manager; list is consulted on every reconcile and must
// be safe for concurrent use. listen is the address Hearth itself listens on:
// the proxies bind the same host, so they are never wider open than Hearth.
func NewManager(list func(ctx context.Context) ([]Target, error), listen string, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	return &Manager{list: list, bind: config.HostOf(listen), log: log, running: map[string]*proxyState{}}
}

// Reconcile starts, stops and retargets listeners so they match the target
// list. The only error it returns is a failure of the list callback itself; a
// target that cannot be served is logged and retried next time.
func (m *Manager) Reconcile(ctx context.Context) error {
	targets, err := m.list(ctx)
	if err != nil {
		return err
	}
	want := make(map[string]Target, len(targets))
	for _, t := range targets {
		want[t.AppID] = t
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, st := range m.running {
		t, ok := want[id]
		if !ok || t.Port != st.port || t.Target != st.target {
			m.stop(st)
			delete(m.running, id)
		}
	}
	for id, t := range want {
		if _, ok := m.running[id]; ok {
			continue
		}
		if err := m.start(id, t); err != nil {
			m.log.Warn("lanproxy: cannot serve app, will retry on the next reconcile",
				"app", id, "port", t.Port, "err", err.Error())
		}
	}
	return nil
}

// start opens the listener of one target and adds it to the running set.
func (m *Manager) start(id string, t Target) error {
	if t.Port <= 0 {
		return fmt.Errorf("no access port")
	}
	handler, err := newProxy(t.Target, id, m.log)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(m.bind, fmt.Sprint(t.Port)))
	if err != nil {
		return err
	}
	// Its own context, not the reconcile's: requests live as long as the
	// listener does, and are cut when the listener goes away.
	pctx, cancel := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		// No read, write or idle timeout: WebSocket connections and streamed
		// responses stay open for as long as the client keeps them.
		BaseContext: func(net.Listener) context.Context { return pctx },
	}
	m.running[id] = &proxyState{port: t.Port, target: t.Target, cancel: cancel, srv: srv}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			m.log.Warn("lanproxy: listener exited", "app", id, "port", t.Port, "err", err.Error())
		}
	}()
	return nil
}

// stop shuts a listener down, giving active requests one second, then drops
// whatever is left (upgraded WebSocket connections outlive Shutdown).
func (m *Manager) stop(st *proxyState) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = st.srv.Shutdown(ctx)
	_ = st.srv.Close()
	st.cancel()
}

// Run reconciles once, then again on every kick signal and every tick, until
// ctx is done; every listener is closed on the way out.
func (m *Manager) Run(ctx context.Context, kick <-chan struct{}, every time.Duration) {
	_ = m.Reconcile(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			m.closeAll()
			return
		case _, ok := <-kick:
			if !ok {
				kick = nil
				continue
			}
			_ = m.Reconcile(ctx)
		case <-t.C:
			_ = m.Reconcile(ctx)
		}
	}
}

// closeAll stops every listener; Run calls it on its way out.
func (m *Manager) closeAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, st := range m.running {
		m.stop(st)
		delete(m.running, id)
	}
}

// Running reports which apps currently hold a listener (app id → port).
func (m *Manager) Running() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]int, len(m.running))
	for id, st := range m.running {
		out[id] = st.port
	}
	return out
}

// newProxy builds the forwarder of one app.
func newProxy(target, appID string, log *slog.Logger) (http.Handler, error) {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("invalid target %q", target)
	}
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			// Replaces whatever the client sent along these names, so an app
			// can trust them: the client address, the scheme and the address
			// that was asked for.
			pr.SetXForwarded()
			pr.Out.Header.Del("X-Real-Ip")
			// The app sees the address the browser used (host and access
			// port), not the app's own, so pages that build links from Host
			// keep pointing at the access port.
			pr.Out.Host = pr.In.Host
		},
		// Flush after every write: server-sent events and other streams must
		// reach the client as they are produced.
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			// The client went away or the app is down; either way it is per
			// request, so it is not worth an error line.
			log.Info("lanproxy: app did not answer", "app", appID, "err", err.Error())
			http.Error(w, "app is not reachable", http.StatusBadGateway)
		},
	}, nil
}
