package static

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Site is one static app the manager should be serving: the directory of the
// installed version and its entry file.
type Site struct {
	AppID string
	Port  int
	Dir   string
	Entry string
}

// handlerSlot lets a running listener swap its handler without a restart.
type handlerSlot struct {
	h atomic.Pointer[staticHandler]
}

func (s *handlerSlot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h := s.h.Load(); h != nil {
		h.ServeHTTP(w, r)
		return
	}
	http.Error(w, "not found", http.StatusNotFound)
}

type siteState struct {
	port  int
	dir   string
	entry string
	slot  *handlerSlot
	srv   *http.Server
}

// Manager keeps one 127.0.0.1 listener per static app in sync with the site
// list. Rebinding failures are logged and retried on the next reconcile.
type Manager struct {
	list func(ctx context.Context) ([]Site, error)
	log  *slog.Logger

	mu      sync.Mutex
	running map[string]*siteState
}

// NewManager creates a manager; list is consulted on every reconcile and must
// be safe for concurrent use.
func NewManager(list func(ctx context.Context) ([]Site, error), log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	return &Manager{list: list, log: log, running: map[string]*siteState{}}
}

// Reconcile starts, stops and retargets listeners so they match the site
// list. The only error it returns is a failure of the list callback itself; a
// port that cannot be bound is logged and retried next time.
func (m *Manager) Reconcile(ctx context.Context) error {
	sites, err := m.list(ctx)
	if err != nil {
		return err
	}
	want := make(map[string]Site, len(sites))
	for _, s := range sites {
		want[s.AppID] = s
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, st := range m.running {
		s, ok := want[id]
		if !ok || s.Port != st.port {
			m.stop(st)
			delete(m.running, id)
			continue
		}
		if s.Dir != st.dir || s.Entry != st.entry {
			st.dir, st.entry = s.Dir, s.Entry
			st.slot.h.Store(newHandler(s.Dir, s.Entry))
		}
	}
	for id, s := range want {
		if _, ok := m.running[id]; ok {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.Port))
		if err != nil {
			m.log.Warn("static: cannot bind port, will retry on the next reconcile",
				"app", id, "port", s.Port, "err", err.Error())
			continue
		}
		slot := &handlerSlot{}
		slot.h.Store(newHandler(s.Dir, s.Entry))
		st := &siteState{port: s.Port, dir: s.Dir, entry: s.Entry, slot: slot, srv: &http.Server{Handler: slot}}
		m.running[id] = st
		go func() {
			if err := st.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				m.log.Warn("static: server exited", "app", id, "err", err.Error())
			}
		}()
	}
	return nil
}

// stop shuts a listener down, giving active requests one second.
func (m *Manager) stop(st *siteState) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := st.srv.Shutdown(ctx); err != nil {
		_ = st.srv.Close()
	}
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
			m.mu.Lock()
			for id, st := range m.running {
				m.stop(st)
				delete(m.running, id)
			}
			m.mu.Unlock()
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
