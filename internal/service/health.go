package service

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

// cgnat is the Tailscale address range (100.64.0.0/10) a link's url may be probed at.
var cgnat = func() *net.IPNet {
	_, n, err := net.ParseCIDR("100.64.0.0/10")
	if err != nil {
		panic(err)
	}
	return n
}()

// HealthChecker watches every app and records up / down. Two
// consecutive failures are needed before an app is judged down; one success
// brings it back. Only a state change bumps updated_at — that is what makes
// the Watcher emit apps.changed; quiet rounds touch health_checked_at alone.
type HealthChecker struct {
	d     Deps
	first time.Duration
	every time.Duration

	mu    sync.Mutex
	fails map[string]int // app id → consecutive failures
}

// NewHealthChecker builds the periodic health checker (default 15s initial delay / 60s interval;
// tests inject tiny intervals).
func (s *Services) NewHealthChecker(first, every time.Duration) *HealthChecker {
	return &HealthChecker{d: s.Apps.d, first: first, every: every, fails: map[string]int{}}
}

// Run waits first, checks once, then repeats every; errors only reach the log.
func (h *HealthChecker) Run(ctx context.Context) {
	t := time.NewTimer(h.first)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := h.CheckOnce(ctx); err != nil {
			slog.Warn("health: check round failed", "err", err.Error())
		}
		t.Reset(h.every)
	}
}

// CheckOnce probes every non-deleted app once and stores the outcomes.
func (h *HealthChecker) CheckOnce(ctx context.Context) error {
	apps, err := h.d.Store.ListApps(ctx)
	if err != nil {
		return storeErr(err, "failed to list apps")
	}
	now := h.d.Now()
	for i := range apps {
		if err := h.checkApp(ctx, apps[i], now); err != nil {
			return err
		}
	}
	return nil
}

// checkApp probes one app and persists the judgement.
func (h *HealthChecker) checkApp(ctx context.Context, a App, now time.Time) error {
	up, probed := probeApp(ctx, h.d, a)
	if !probed {
		return nil // builtin apps and off-machine links keep their state
	}
	h.mu.Lock()
	if up {
		delete(h.fails, a.ID)
	} else {
		h.fails[a.ID]++
	}
	fails := h.fails[a.ID]
	h.mu.Unlock()

	// A single failure does not change the judgement; two in a row mean down.
	// One success always means up.
	next := a.Health
	if up {
		next = "up"
	} else if fails >= 2 {
		next = "down"
	}
	if next == "" {
		next = "unknown"
	}
	stored := a.Health
	if stored == "" {
		stored = "unknown"
	}
	err := h.d.Store.SetAppHealth(ctx, a.ID, next, now.UnixMilli(), next != stored, now.Unix())
	if err == store.ErrNotFound {
		return nil // the app vanished while we probed; nothing to record
	}
	if err != nil {
		return storeErr(err, "failed to save health")
	}
	return nil
}

// probeApp runs the health check of one app. probed is false for
// builtin apps and links pointing off the machine.
func probeApp(ctx context.Context, d Deps, a App) (up, probed bool) {
	switch appKind(a) {
	case "service", "static":
		if a.Port <= 0 {
			return false, false
		}
		// Where the app is known to live (a link that became a service may
		// live on a network card, not on loopback), else loopback.
		host := "127.0.0.1:" + strconv.Itoa(a.Port)
		if origin, ok := d.localOrigin(a.LocalURL); ok {
			host = targetHost(origin)
		}
		return d.Dial(ctx, host) == nil, true
	case "link":
		return probeLink(ctx, d, a)
	}
	return false, false // builtin: never probed
}

// probeLink GETs the link's local url, or its public url when that stays on
// the machine or the tailnet; anything else is left unknown. The first answer
// is the judgement and redirects are not followed: a 3xx is the service
// answering too, and where it leads may not be reachable from the machine at
// all (Cockpit on a LAN address sends plain http to its own self-signed https).
func probeLink(ctx context.Context, d Deps, a App) (up, probed bool) {
	target := a.LocalURL
	if target == "" {
		u, err := url.Parse(a.URL)
		if err != nil || !healthProbeHost(u.Hostname()) {
			return false, false
		}
		target = a.URL
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, target, nil)
	if err != nil {
		return false, true
	}
	client := *d.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return false, true
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	return resp.StatusCode < 500, true
}

// healthProbeHost says whether a link's url may be probed: a loopback or
// private address, the Tailscale CGNAT range, or a .ts.net name.
func healthProbeHost(host string) bool {
	if host == "" {
		return false
	}
	if strings.HasSuffix(strings.ToLower(host), ".ts.net") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || cgnat.Contains(ip)
}
