package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// Remote access over Tailscale. It is optional: everything works on the LAN
// without it. While Tailscale can be used, a reconcile (Reconciler) gives
// Hearth itself and every app published without `no_expose` a tailscale serve
// entry, takes away the entries of apps that are gone, and remembers Hearth's
// remote address. Entries the user made or changed by hand are only read.

// How Tailscale is doing, as the network page shows it. The first four mean
// nothing can be written.
const (
	TailnetUnconfigured = "unconfigured" // not installed, or not running
	TailnetDenied       = "denied"       // installed, but this user may not change the serve config
	TailnetNotRunning   = "not_running"  // reachable, but logged out or stopped
	TailnetNoHTTPS      = "no_https"     // connected, without a certificate domain: no https address
	TailnetConnected    = "connected"
)

// What became of Hearth's own entry.
const (
	SelfOK      = "ok"      // Hearth's entry is in place
	SelfManual  = "manual"  // a user-made entry forwarding to Hearth is used as it is
	SelfRemoved = "removed" // Hearth's entry was removed by hand
	SelfChanged = "changed" // the entry on Hearth's port now forwards somewhere else
	SelfFunnel  = "funnel"  // not written: the port allows Funnel
	SelfNone    = "none"    // nothing there yet
)

// What became of an app's tailnet address.
const (
	RemoteExposed       = "exposed"        // Hearth's entry, the app answers behind it
	RemoteBroken        = "broken"         // Hearth's entry, nothing answers behind it
	RemoteRemoved       = "removed"        // Hearth's entry was removed by hand
	RemoteChanged       = "changed"        // the entry on that port now forwards somewhere else
	RemoteManual        = "manual"         // exposed through an entry that is not Hearth's
	RemoteFunnel        = "funnel"         // not written: the port allows Funnel
	RemoteNoExpose      = "no_expose"      // published without tailnet exposure
	RemoteSelf          = "self"           // an official app: served from Hearth's own address
	RemoteExternal      = "external"       // a link to somewhere else
	RemoteAutoPending   = "auto_pending"   // published, waiting for Tailscale to expose it
	RemoteManualPending = "manual_pending" // a link to this machine; exposed only on request
)

const (
	// tailnetLookTimeout bounds one glance at tailscaled, so a page that
	// shows the network state does not wait on a stuck daemon.
	tailnetLookTimeout = 3 * time.Second
	// deniedMemory is how long a refused write counts as "no permission"
	// after the fact. Reads may stay allowed, so where tailscaled's rule
	// cannot be read in advance nothing else shows it.
	deniedMemory = 10 * time.Minute
	// settingRemoteSelf is the JSON selfRecord of the entry Hearth wrote
	// for itself; "" when Hearth has none.
	settingRemoteSelf = "remote.self"

	operatorHint = "the user running hearth must be the Tailscale operator: sudo tailscale set --operator=$USER"
	operatorFix  = "sudo tailscale set --operator=$USER"

	// deniedMessage is what a user is told when tailscaled lets Hearth read
	// its serve config but not change it: where to see about it, named as the
	// settings page is. The command is on that page, with the copy button.
	deniedMessage = "Hearth 没有 Tailscale 权限：请到 设置 › 网络与远程访问 中修复"
)

// tailnetLook is what one glance at Tailscale found.
type tailnetLook struct {
	State  string
	Status tailscale.Status
	// Err says why State is not connected; nil when it is.
	Err error
}

// classifyTailnet turns LocalAPI's answer into a state.
func classifyTailnet(st tailscale.Status, err error) tailnetLook {
	switch {
	case err == nil:
		if st.BackendState != "Running" {
			return tailnetLook{TailnetNotRunning, st,
				herr.New("tailscale_not_running", "tailscale backend state is "+st.BackendState, "run `tailscale up` and retry")}
		}
		if len(st.CertDomains) == 0 || st.Self.DNSName == "" {
			return tailnetLook{TailnetNoHTTPS, st,
				herr.New("tailscale_no_https", "this node has no HTTPS certificate domain",
					"enable MagicDNS and HTTPS certificates in the Tailscale admin console, then retry")}
		}
		return tailnetLook{TailnetConnected, st, nil}
	case errors.Is(err, tailscale.ErrDenied):
		return tailnetLook{TailnetDenied, st, herr.Wrap(err, "tailscale_denied", deniedMessage, "")}
	default:
		return tailnetLook{TailnetUnconfigured, st,
			herr.Wrap(err, "tailscale_unavailable", "cannot reach tailscaled LocalAPI",
				"is Tailscale installed and running? "+operatorHint)}
	}
}

// lookTailnet glances at Tailscale once.
func (s *AppService) lookTailnet(ctx context.Context) tailnetLook {
	cctx, cancel := context.WithTimeout(ctx, tailnetLookTimeout)
	defer cancel()
	st, err := s.d.Tailnet.Status(cctx)
	if errors.Is(err, tailscale.ErrDenied) {
		s.noteDenied()
	}
	return classifyTailnet(st, err)
}

// tailnetStatus is what an explicit request (Expose, taking an entry away)
// needs: a usable Tailscale, or the error that says why not.
func (s *AppService) tailnetStatus(ctx context.Context) (tailscale.Status, error) {
	l := s.tailnetLookForUse(ctx)
	return l.Status, l.Err
}

// tailnetLookForUse is lookTailnet with what is known about writing taken
// into account: tailscaled keeps answering reads while refusing writes to a
// user who is not the operator, and for everything Hearth does with the result
// that is the "denied" state all the same. A refused write is remembered for
// deniedMemory; where tailscaled's rule can be read in advance it is read at
// every look, so nothing has to fail first and the state does not go away
// with time, until a change of Hearth's was taken.
func (s *AppService) tailnetLookForUse(ctx context.Context) tailnetLook {
	l := s.lookTailnet(ctx)
	if l.Err != nil {
		return l
	}
	why := ""
	if s.deniedRecently() {
		why = "the last write was refused"
	} else if !s.wrote.Load() {
		cctx, cancel := context.WithTimeout(ctx, tailnetLookTimeout)
		refused, err := s.d.Tailnet.Refused(cctx)
		cancel()
		// An answer that could not be had is no answer: a refused write will say.
		if err == nil && refused {
			why = "this user is not the operator"
		}
	}
	if why != "" {
		return classifyTailnet(l.Status, fmt.Errorf("%w: %s", tailscale.ErrDenied, why))
	}
	return l
}

func (s *AppService) noteDenied()  { s.deniedAt.Store(s.d.Now().UnixMilli()); s.wrote.Store(false) }
func (s *AppService) clearDenied() { s.deniedAt.Store(0); s.wrote.Store(true) }

func (s *AppService) deniedRecently() bool {
	at := s.deniedAt.Load()
	return at != 0 && s.d.Now().UnixMilli()-at < deniedMemory.Milliseconds()
}

// readServe reads and decodes the live serve config.
func (s *AppService) readServe(ctx context.Context) (*tailscale.ServeConfig, error) {
	cctx, cancel := context.WithTimeout(ctx, tailnetLookTimeout)
	defer cancel()
	raw, _, err := s.d.Tailnet.GetServeConfig(cctx)
	if errors.Is(err, tailscale.ErrDenied) {
		s.noteDenied()
	}
	if err != nil {
		return nil, herr.Wrap(err, "serve_read_failed", "could not read tailscale serve config", "")
	}
	sc, err := tailscale.ParseServeConfig(raw)
	if err != nil {
		return nil, herr.Wrap(err, "serve_parse_failed", "tailscale serve config has an unexpected shape", "report this with your tailscale version")
	}
	return sc, nil
}

// sameTarget compares two serve proxy targets. tailscaled adds or drops a
// trailing slash between versions, and older ones wrote the address without
// its scheme; none of that means the entry was changed.
func sameTarget(a, b string) bool {
	return normalizeTarget(a) != "" && normalizeTarget(a) == normalizeTarget(b)
}

func normalizeTarget(t string) string {
	t = strings.TrimSuffix(strings.TrimSpace(t), "/")
	if t == "" {
		return ""
	}
	if !strings.Contains(t, "://") {
		t = "http://" + t
	}
	return strings.ToLower(t)
}

// targetPort is the port a proxy target or an address forwards to, 0 when it
// has none.
func targetPort(target string) int {
	t := strings.TrimSuffix(strings.TrimSpace(target), "/")
	if t != "" && !strings.Contains(t, "://") {
		t = "http://" + t
	}
	u, err := url.Parse(t)
	if err != nil {
		return 0
	}
	if _, port, err := net.SplitHostPort(u.Host); err == nil {
		if p, err := strconv.Atoi(port); err == nil {
			return p
		}
	}
	return 0
}

// targetHost is host:port of a proxy target, for dialing it; "" when the
// target names none. Older tailscale versions wrote the address without
// its scheme.
func targetHost(target string) string {
	t := strings.TrimSuffix(strings.TrimSpace(target), "/")
	if t != "" && !strings.Contains(t, "://") {
		t = "http://" + t
	}
	u, err := url.Parse(t)
	if err != nil {
		return ""
	}
	return u.Host
}

// funnelErr is why nothing was written on a port that allows Funnel.
func funnelErr(port int) error {
	return herr.New("funnel_port",
		fmt.Sprintf("tailnet port %d allows Funnel, which publishes it to the public internet", port),
		"Hearth has no login, so it writes nothing on that port; turn Funnel off first: tailscale funnel --https="+strconv.Itoa(port)+" off")
}

// ---- Hearth's own entry ----

// selfRecord is the tailscale serve entry Hearth wrote for itself. It is what
// tells a later reconcile which entry is Hearth's to fix up or leave alone.
type selfRecord struct {
	RemotePort int    `json:"port"`
	Target     string `json:"target"`
	URL        string `json:"url"`
	CreatedAt  int64  `json:"created_at"`
}

func (s *AppService) selfRecord(ctx context.Context) *selfRecord {
	raw, ok, err := s.d.Store.GetSetting(ctx, settingRemoteSelf)
	if err != nil || !ok || raw == "" {
		return nil
	}
	var rec selfRecord
	if json.Unmarshal([]byte(raw), &rec) != nil || rec.RemotePort <= 0 || rec.Target == "" {
		return nil
	}
	return &rec
}

func (s *AppService) saveSelfRecord(ctx context.Context, rec *selfRecord) error {
	raw := ""
	if rec != nil {
		b, err := json.Marshal(rec)
		if err != nil {
			return herr.Wrap(err, "store_error", "could not record Hearth's remote address", "")
		}
		raw = string(b)
	}
	if err := s.d.Store.SetSetting(ctx, settingRemoteSelf, raw); err != nil {
		return herr.Wrap(err, "store_error", "could not record Hearth's remote address", "check that the data directory is writable")
	}
	return nil
}

// RemoteSelfURL is the tailnet address Hearth wrote for itself, "" when it
// has none (no Tailscale, or the entry there is the user's own).
func RemoteSelfURL(ctx context.Context, st *store.Store) string {
	raw, ok, err := st.GetSetting(ctx, settingRemoteSelf)
	if err != nil || !ok {
		return ""
	}
	var rec selfRecord
	if json.Unmarshal([]byte(raw), &rec) != nil {
		return ""
	}
	return rec.URL
}

// selfPorts are the ports Hearth's own server answers on. The recorded one
// always; plus the ports a running Hearth binary listens on outside static
// hosting and the access ports, for when this process assumes another
// --listen than the serve that is running.
func (s *AppService) selfPorts(ctx context.Context) map[int]bool {
	ports := map[int]bool{}
	if p := selfPortOf(s.d.addresses(ctx).Listen); p > 0 {
		ports[p] = true
	}
	cctx, cancel := context.WithTimeout(ctx, tailnetLookTimeout)
	defer cancel()
	ls, err := s.d.Discover.Listeners(cctx)
	if err != nil {
		return ports
	}
	procs, err := s.d.Discover.Processes(cctx)
	if err != nil {
		return ports
	}
	for p := range discover.SelfPorts(ls, procs, s.d.SelfExe) {
		if !inRange(p, s.d.StaticPorts) && !inRange(p, s.d.proxyPorts()) {
			ports[p] = true
		}
	}
	return ports
}

// selfTarget is where Hearth's own serve entry forwards to: the address
// Hearth listens on, narrowed to loopback when it listens on every interface.
// A server bound to one network card is not reachable through 127.0.0.1, so
// this is never hard-coded.
func (s *AppService) selfTarget(ctx context.Context) string {
	return "http://" + s.d.addresses(ctx).Host
}

// selfParams is what judging Hearth's own entry takes from the caller.
type selfParams struct {
	dns       string
	pool      [2]int       // tailnet ports to choose from when 443 is taken
	selfPorts map[int]bool // ports Hearth itself answers on
	target    string       // where Hearth listens now
	rec       *selfRecord  // the entry Hearth remembers writing; nil when none
}

// selfView is the state of Hearth's own entry.
type selfView struct {
	State string
	Port  int // 0 when no port is free
	URL   string
	// Target is what the entry forwards to (ok), or would (none).
	Target string
	// Stale: the entry is Hearth's and in place, but forwards to where
	// Hearth used to listen.
	Stale bool
	// Funnel: the port Hearth would take allows Funnel, so nothing is
	// written on it.
	Funnel bool
}

// viewSelf judges Hearth's own entry from the live config, changing nothing.
func viewSelf(sc *tailscale.ServeConfig, p selfParams) selfView {
	if p.rec != nil {
		proxies := sc.ProxiesOnPort(p.rec.RemotePort)
		v := selfView{Port: p.rec.RemotePort, URL: tailscale.URL(p.dns, p.rec.RemotePort)}
		switch {
		case slices.ContainsFunc(proxies, func(t string) bool { return sameTarget(t, p.rec.Target) }):
			v.State, v.Target, v.Stale = SelfOK, p.rec.Target, !sameTarget(p.rec.Target, p.target)
		case len(proxies) > 0:
			v.State = SelfChanged
		default:
			v.State = SelfRemoved
		}
		return v
	}
	// The user's own entry that forwards to Hearth: recognized, never touched.
	if port, ok := manualSelfPort(sc, p.selfPorts); ok {
		return selfView{State: SelfManual, Port: port, URL: tailscale.URL(p.dns, port)}
	}
	port, free := selfCandidate(sc, p.pool)
	v := selfView{State: SelfNone, Target: p.target}
	if !free {
		return v
	}
	v.Port, v.URL, v.Funnel = port, tailscale.URL(p.dns, port), sc.FunnelAllowed(port)
	return v
}

// selfCandidate is where Hearth would put itself: 443 when free, else the
// lowest free port of the pool. free is false when neither is available.
func selfCandidate(sc *tailscale.ServeConfig, pool [2]int) (port int, free bool) {
	if !sc.HasPort(443) {
		return 443, true
	}
	for p := pool[0]; p <= pool[1]; p++ {
		if !sc.HasPort(p) {
			return p, true
		}
	}
	return 0, false
}

// manualSelfPort is the port of a serve entry that forwards to Hearth, 443
// before any other, among the background and the foreground entries alike.
func manualSelfPort(sc *tailscale.ServeConfig, selfPorts map[int]bool) (int, bool) {
	best, found := 0, false
	for _, port := range append(sc.UsedPorts(), sc.ForegroundPorts()...) {
		if !portPointsAt(sc, port, selfPorts) {
			continue
		}
		found = true
		if best == 0 || port == 443 || (best != 443 && port < best) {
			best = port
		}
	}
	return best, found
}

// portPointsAt reports whether some "/" handler served on port forwards to
// one of selfPorts.
func portPointsAt(sc *tailscale.ServeConfig, port int, selfPorts map[int]bool) bool {
	return slices.ContainsFunc(sc.ProxiesOnPort(port), func(t string) bool { return selfPorts[targetPort(t)] })
}

// ---- writing serve entries for apps ----

// addServeEntry writes the tailnet entry of an app through one read-modify-
// write and returns the row that records it. forcedPort is the tailnet port
// to use when given, else the app's own port, else the pool. The app's own
// port is left out when its service listens on every interface
// (portOnAllInterfaces). look must come from a glance that found Tailscale
// usable.
func (s *AppService) addServeEntry(ctx context.Context, app App, forcedPort int, look tailnetLook) (*store.Exposure, error) {
	target := s.d.remoteTarget(app)
	dns := look.Status.Self.DNSName
	// A link has no port of its own; the one in its address is it.
	port := app.Port
	if port == 0 {
		port = targetPort(target)
	}
	if forcedPort == 0 && s.portOnAllInterfaces(ctx, port) {
		port = 0 // a port of the pool, then
	}
	var exp *store.Exposure
	err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
		p, err := s.pickRemotePort(sc, PublishRequest{Port: port, RemotePort: forcedPort})
		if err != nil {
			return err
		}
		if sc.FunnelAllowed(p) {
			return funnelErr(p)
		}
		if err := sc.AddHTTPSProxy(dns, p, target); err != nil {
			return herr.Wrap(err, "remote_port_taken", err.Error(), "")
		}
		exp = &store.Exposure{
			ID: "ts:" + strconv.Itoa(p), AppID: app.ID, Kind: store.KindTailscaleServe,
			RemotePort: p, Target: target, URL: tailscale.URL(dns, p), Managed: true, CreatedAt: s.d.Now().Unix(),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return exp, nil
}

// portOnAllInterfaces reports whether the service on port listens on every
// interface. Such a service holds the tailnet address's port as well, where
// tailscaled would have to listen for an entry of the same number: on a home
// server that listener never came up over IPv4, and the tailnet address led
// straight to the service, without the HTTPS. A bind that cannot be read (not
// Linux, nothing answering on loopback) counts as not one, so the port is the
// app's own as it always was.
func (s *AppService) portOnAllInterfaces(ctx context.Context, port int) bool {
	if port <= 0 {
		return false
	}
	b, err := s.d.Prober.Probe(ctx, port)
	return err == nil && b == netprobe.AllInterfaces
}

// undoServeEntry takes an entry away again when recording it failed, so that
// nothing is left in tailscale serve without a row.
func (s *AppService) undoServeEntry(ctx context.Context, exp *store.Exposure) {
	if exp == nil {
		return
	}
	_ = s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
		sc.RemovePort(dnsOf(exp.URL), exp.RemotePort)
		return nil
	})
}

// ---- the reconcile ----

// Reconciler keeps tailscale serve in step with Hearth's records. One pass
// runs at a time, and lines up with an explicit Expose through the same lock.
type Reconciler struct {
	s     *AppService
	first time.Duration
	every time.Duration

	// announced is the state the log was last told about, so that a machine
	// without Tailscale gets one line, not one a minute.
	announced string
}

// NewReconciler builds the loop that maintains Hearth's own serve entry, the
// entries of published apps and the cleanup of removed apps. first is how
// long after start the first pass runs (3s), every how often it repeats (60s).
func (s *Services) NewReconciler(first, every time.Duration) *Reconciler {
	if first <= 0 {
		first = 3 * time.Second
	}
	if every <= 0 {
		every = time.Minute
	}
	return &Reconciler{s: s.Apps, first: first, every: every}
}

// Run waits first, reconciles once, and again on every kick and every tick
// until ctx ends. Problems only reach the log: the next pass retries.
func (r *Reconciler) Run(ctx context.Context, kick <-chan struct{}) {
	t := time.NewTimer(r.first)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return
	case <-t.C:
	}
	r.pass(ctx)
	tick := time.NewTicker(r.every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-kick:
			if !ok {
				kick = nil
				continue
			}
		case <-tick.C:
		}
		if ctx.Err() == nil {
			r.pass(ctx)
		}
	}
}

func (r *Reconciler) pass(ctx context.Context) {
	err := r.Reconcile(ctx)
	if err == nil {
		r.announced = ""
		return
	}
	he := herr.From(err)
	if he.Code != r.announced {
		// Not a warning: a machine without Tailscale is the normal case.
		slog.Info("remote: tailscale serve is not being maintained", "code", he.Code, "detail", he.Message)
		r.announced = he.Code
	}
}

// Reconcile brings tailscale serve in line with Hearth's records, in three
// steps: Hearth's own entry, the entries of published apps that never had
// one, and the entries left behind by apps removed while Tailscale could not
// be reached. Entries the user removed or changed by hand are left as they
// are. The error says why nothing could be done (Tailscale not usable) or
// what stopped the pass; a later pass goes on from there.
func (r *Reconciler) Reconcile(ctx context.Context) error {
	s := r.s
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()
	look := s.tailnetLookForUse(ctx)
	if look.Err != nil {
		return look.Err
	}
	sc, err := s.readServe(ctx)
	if err != nil {
		return err
	}
	dns := look.Status.Self.DNSName

	// 1. Hearth itself.
	if err := s.reconcileSelf(ctx, sc, dns); err != nil {
		return err
	}
	// 2. Published apps that were never exposed.
	if err := s.reconcileApps(ctx, look); err != nil {
		return err
	}
	// 3. Entries left behind by removed apps.
	return s.cleanOrphans(ctx, dns)
}

// reconcileSelf keeps Hearth's own entry right: creates it, repoints it when
// Hearth moved to another port, forgets it once someone else took the port
// over. An entry the user removed by hand is not put back; the network page
// has a button for that (ExposeSelf).
func (s *AppService) reconcileSelf(ctx context.Context, sc *tailscale.ServeConfig, dns string) error {
	rec := s.selfRecord(ctx)
	v := viewSelf(sc, selfParams{dns: dns, pool: s.d.PortPool, selfPorts: s.selfPorts(ctx), target: s.selfTarget(ctx), rec: rec})
	switch v.State {
	case SelfOK:
		if !v.Stale {
			return nil
		}
		// Hearth now listens on another port: the entry is still Hearth's,
		// so it is pointed at where Hearth listens now.
		target := s.selfTarget(ctx)
		err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
			if !sc.SetProxy(dns, rec.RemotePort, target) {
				return herr.New("serve_entry_changed", "Hearth's own serve entry disappeared while it was being updated",
					"the next pass writes it again")
			}
			return nil
		})
		if err != nil {
			return err
		}
		slog.Info("remote: Hearth's own serve entry now forwards to "+target, "port", rec.RemotePort)
		rec.Target = target
		return s.saveSelfRecord(ctx, rec)
	case SelfChanged:
		// Someone pointed it somewhere else: no longer Hearth's to touch.
		slog.Warn("remote: the serve entry Hearth wrote for itself was changed by hand; Hearth leaves it alone",
			"port", rec.RemotePort, "was", rec.Target)
		return s.saveSelfRecord(ctx, nil)
	case SelfRemoved, SelfManual:
		return nil
	}
	if v.Funnel || v.Port == 0 {
		// The network page shows why. Hearth never moves itself to another
		// port on the user's behalf.
		return nil
	}
	if err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
		return sc.AddHTTPSProxy(dns, v.Port, s.selfTarget(ctx))
	}); err != nil {
		return err
	}
	if err := s.saveSelfRecord(ctx, &selfRecord{RemotePort: v.Port, Target: v.Target, URL: v.URL, CreatedAt: s.d.Now().Unix()}); err != nil {
		return err
	}
	slog.Info("remote: Hearth is on the tailnet", "url", v.URL)
	return nil
}

// reconcileApps gives every published app that never had a tailnet entry its
// own. Apps that have one (whatever later happened to it) and apps exposed
// through an entry of the user's are left alone, and so are links: those are
// exposed only when asked.
func (s *AppService) reconcileApps(ctx context.Context, look tailnetLook) error {
	rows, err := s.d.Store.ListManagedExposures(ctx, store.KindTailscaleServe)
	if err != nil {
		return storeErr(err, "failed to list exposures")
	}
	has := make(map[string]bool, len(rows))
	for _, r := range rows {
		has[r.AppID] = true
	}
	apps, err := s.List(ctx)
	if err != nil {
		return err
	}
	for _, a := range apps {
		kind := appKind(a)
		if (kind != "service" && kind != "static") || a.NoExpose || has[a.ID] || a.RemoteURL != "" {
			continue
		}
		exp, err := s.addServeEntry(ctx, a, 0, look)
		if err != nil {
			if herr.From(err).Code == "funnel_port" {
				slog.Warn("remote: an app was not put on the tailnet", "app", a.ID, "detail", herr.From(err).Message)
				continue
			}
			return err
		}
		altURLs := preserveHTTPRemote(a.AltURLs, a.RemoteURL, exp.URL)
		if err := s.d.Store.ExposeTx(ctx, a.ID, *exp, a.Port, exp.URL, "", altURLs, s.d.Now().Unix()); err != nil {
			s.undoServeEntry(ctx, exp)
			if errors.Is(err, store.ErrNotFound) {
				continue // deleted in the meantime
			}
			return storeErr(err, "failed to save the exposure")
		}
		slog.Info("remote: app is on the tailnet", "app", a.ID, "url", exp.URL)
	}
	return nil
}

// cleanOrphans removes the tailnet entries of apps that were deleted while
// Tailscale could not be reached, and only those: the rows flagged at the
// time. An entry is taken away only while it still forwards where Hearth left
// it; one that someone repointed by hand stays, and is no longer tracked.
func (s *AppService) cleanOrphans(ctx context.Context, dns string) error {
	orphans, err := s.d.Store.OrphanExposures(ctx)
	if err != nil {
		return storeErr(err, "failed to list exposures left behind")
	}
	return s.removeOrphans(ctx, dns, orphans)
}

// removeOrphans deals with the given leftover entries: each is taken away
// while it still forwards where Hearth left it, and its row is then dropped
// either way, so that an entry someone repointed by hand is left alone and
// never looked at again.
func (s *AppService) removeOrphans(ctx context.Context, dns string, orphans []store.Exposure) error {
	for _, o := range orphans {
		sc, err := s.readServe(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(sc.ProxiesOnPort(o.RemotePort), func(t string) bool { return sameTarget(t, o.Target) }) {
			port := o.RemotePort
			if err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
				sc.RemovePort(dns, port)
				return nil
			}); err != nil {
				return err
			}
			slog.Info("remote: removed the serve entry a deleted app left behind", "port", port)
		}
		if err := s.d.Store.DeleteExposure(ctx, o.ID); err != nil {
			return storeErr(err, "failed to forget an exposure")
		}
	}
	return nil
}

// ExposeSelf writes Hearth's own serve entry again, for the user to put it
// back after removing it by hand. It reuses the port the entry had, so that
// the address, and with it the origin the home screen was installed from,
// stays the same.
func (s *AppService) ExposeSelf(ctx context.Context) error {
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()
	look := s.lookTailnet(ctx)
	if look.Err != nil {
		return look.Err
	}
	sc, err := s.readServe(ctx)
	if err != nil {
		return err
	}
	dns := look.Status.Self.DNSName
	rec := s.selfRecord(ctx)
	target := s.selfTarget(ctx)
	v := viewSelf(sc, selfParams{dns: dns, pool: s.d.PortPool, selfPorts: s.selfPorts(ctx), target: target, rec: rec})
	switch v.State {
	case SelfOK, SelfManual:
		return nil // already on the tailnet
	case SelfChanged:
		return herr.New("serve_entry_changed",
			fmt.Sprintf("the serve entry on tailnet port %d no longer forwards to Hearth", rec.RemotePort),
			"it is not Hearth's to replace; remove it yourself with `tailscale serve --https="+strconv.Itoa(rec.RemotePort)+" off`, then try again")
	}
	port := v.Port
	if v.State == SelfRemoved {
		port = rec.RemotePort
		if sc.HasPort(port) {
			// Taken by something else in the meantime: the pool has to do.
			p, err := s.pickPoolPort(sc)
			if err != nil {
				return err
			}
			port = p
		}
	}
	if port == 0 {
		return herr.New("no_free_remote_port", "no free tailnet port is left for Hearth itself",
			"unpublish an app you no longer use, or remove a serve entry you made yourself")
	}
	if sc.FunnelAllowed(port) {
		return funnelErr(port)
	}
	if err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
		return sc.AddHTTPSProxy(dns, port, target)
	}); err != nil {
		return err
	}
	return s.saveSelfRecord(ctx, &selfRecord{RemotePort: port, Target: target, URL: tailscale.URL(dns, port), CreatedAt: s.d.Now().Unix()})
}

// ---- the network page ----

// NetworkService answers the network settings page. It changes nothing.
type NetworkService struct {
	apps *AppService
}

// NetworkState is what the network settings page shows.
type NetworkState struct {
	CheckedAt int64        `json:"checked_at"` // ms
	Tailscale TailnetState `json:"tailscale"`
	Hearth    HearthState  `json:"hearth"`
	// Serve is null while the serve config cannot be read: Tailscale is not
	// connected, or this user may not read it.
	Serve    *ServeState  `json:"serve"`
	Apps     []AppNetwork `json:"apps"` // never null
	Warnings []string     `json:"warnings,omitempty"`
}

// TailnetState is how Tailscale is doing.
type TailnetState struct {
	State   string `json:"state"` // unconfigured | denied | not_running | no_https | connected
	DNSName string `json:"dns_name,omitempty"`
	HTTPS   bool   `json:"https"` // a certificate domain exists: https addresses can be served
	// Detail and Fix say in a sentence what is missing and the command for
	// it; both empty while connected.
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// HearthState is how Hearth itself is reached.
type HearthState struct {
	Listen       string   `json:"listen"`        // the address serve was started with, "0.0.0.0:7700" included
	LanReachable bool     `json:"lan_reachable"` // false while Hearth listens on loopback only
	LanAddresses []string `json:"lan_addresses"` // for devices on the LAN, best first
	RemoteURL    string   `json:"remote_url,omitempty"`
	RemotePort   int      `json:"remote_port,omitempty"`
	RemoteState  string   `json:"remote_state"` // ok | manual | removed | changed | broken | funnel | none
	// Managed: the entry on record is one Hearth wrote (in place or removed
	// by hand), as opposed to one the user made.
	Managed bool `json:"managed"`
}

// ServeState counts the entries of the serve config.
type ServeState struct {
	Managed int      `json:"managed"` // entries Hearth keeps for apps
	Others  int      `json:"others"`  // every other entry, the foreground ones included
	Broken  []string `json:"broken"`  // apps whose entry leads nowhere or is no longer Hearth's
}

// AppNetwork is one app on the page.
type AppNetwork struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	LocalURL string    `json:"local_url,omitempty"`
	LanPort  int       `json:"lan_port,omitempty"` // 0 for links elsewhere and official apps
	Remote   AppRemote `json:"remote"`
}

// AppRemote is an app's tailnet address.
type AppRemote struct {
	State string `json:"state"`
	// Managed: the entry is one Hearth wrote and keeps in step.
	Managed bool   `json:"managed"`
	Port    int    `json:"port,omitempty"`
	URL     string `json:"url,omitempty"`
}

// State looks at Tailscale, the serve config and the apps as they are now.
func (s *NetworkService) State(ctx context.Context) (NetworkState, error) {
	a := s.apps
	out := NetworkState{CheckedAt: a.d.Now().UnixMilli(), Apps: []AppNetwork{}}
	apps, err := a.List(ctx)
	if err != nil {
		return out, err
	}
	lanPorts, err := a.d.Store.Reads().LanPorts(ctx)
	if err != nil {
		return out, storeErr(err, "failed to read the access ports")
	}
	rows, err := a.d.Store.ListManagedExposures(ctx, store.KindTailscaleServe)
	if err != nil {
		return out, storeErr(err, "failed to list exposures")
	}
	byApp := make(map[string]store.ManagedExposureInfo, len(rows))
	for _, r := range rows {
		byApp[r.AppID] = r
	}

	loc := resolveLocale(ctx, a.d.Store.Reads())
	look := a.tailnetLookForUse(ctx)
	out.Tailscale = tailnetStateOf(look, loc)
	addr := a.d.addresses(ctx)
	out.Hearth = HearthState{Listen: addr.Listen, LanReachable: addr.LanReachable, LanAddresses: addr.LanAddresses, RemoteState: SelfNone}

	var sc *tailscale.ServeConfig
	if look.Err == nil {
		if sc, err = a.readServe(ctx); err != nil {
			if errors.Is(err, tailscale.ErrDenied) {
				look = classifyTailnet(look.Status, fmt.Errorf("%w: %v", tailscale.ErrDenied, err))
				out.Tailscale = tailnetStateOf(look, loc)
			} else {
				return out, err
			}
		}
	}
	if sc == nil {
		// What the records say, without the config to confirm it.
		for _, app := range apps {
			row := byApp[app.ID]
			r := AppRemote{State: RemoteAutoPending}
			switch {
			case appKind(app) == "builtin":
				r.State = RemoteSelf
			case row.AppID != "":
				r = AppRemote{State: RemoteExposed, Managed: true, Port: row.RemotePort, URL: row.URL}
			case app.RemoteURL != "":
				r = AppRemote{State: RemoteManual, Port: targetPort(app.RemoteURL), URL: app.RemoteURL}
			case appKind(app) == "link":
				r.State = RemoteExternal
				if a.d.lanTarget(app) != "" {
					r.State = RemoteManualPending
				}
			case app.NoExpose:
				r.State = RemoteNoExpose
			}
			out.Apps = append(out.Apps, AppNetwork{ID: app.ID, Name: app.Name, Kind: appKind(app), LocalURL: app.LocalURL, LanPort: lanPorts[app.ID], Remote: r})
		}
		return out, nil
	}

	dns := look.Status.Self.DNSName
	selfPorts := a.selfPorts(ctx)
	v := viewSelf(sc, selfParams{dns: dns, pool: a.d.PortPool, selfPorts: selfPorts, target: a.selfTarget(ctx), rec: a.selfRecord(ctx)})
	out.Hearth.RemoteState, out.Hearth.RemotePort = v.State, v.Port
	out.Hearth.Managed = v.State == SelfOK || v.State == SelfRemoved
	if v.State == SelfOK || v.State == SelfManual {
		// Only an entry that is there is an address; a removed one keeps its port, for the page to offer putting it back.
		out.Hearth.RemoteURL = v.URL
		if !slices.ContainsFunc(sc.ProxiesOnPort(v.Port), func(t string) bool {
			return portPointsAt(sc, v.Port, selfPorts) && listening(ctx, a.d, t)
		}) {
			out.Hearth.RemoteState = RemoteBroken
		}
	}
	switch {
	case v.State == SelfNone && v.Funnel:
		out.Hearth.RemoteState = SelfFunnel
		out.Warnings = append(out.Warnings, i18n.T(loc, "network.warn.selfFunnel", strconv.Itoa(v.Port)))
	case (v.State == SelfOK || v.State == SelfManual) && sc.FunnelAllowed(v.Port):
		out.Warnings = append(out.Warnings, i18n.T(loc, "network.warn.selfFunnelAllowed", strconv.Itoa(v.Port)))
	case v.State == SelfChanged:
		out.Warnings = append(out.Warnings, i18n.T(loc, "network.warn.selfChanged", strconv.Itoa(v.Port)))
	}

	serve := ServeState{Broken: []string{}}
	managedPorts := map[int]bool{}
	if v.State == SelfOK {
		// The entry Hearth wrote for itself is one of Hearth's too.
		serve.Managed++
		managedPorts[v.Port] = true
	}
	for _, app := range apps {
		row := byApp[app.ID]
		r := a.viewApp(ctx, app, row, sc)
		if r.Managed && r.Port != 0 {
			managedPorts[r.Port] = true
			serve.Managed++
		}
		switch r.State {
		case RemoteBroken, RemoteChanged:
			serve.Broken = append(serve.Broken, app.Name)
		case RemoteFunnel:
			out.Warnings = append(out.Warnings, i18n.T(loc, "network.warn.appFunnel", app.Name, strconv.Itoa(r.Port)))
		case RemoteExposed:
			if sc.FunnelAllowed(r.Port) {
				out.Warnings = append(out.Warnings, i18n.T(loc, "network.warn.appFunnelAllowed", app.Name, strconv.Itoa(r.Port)))
			}
		}
		out.Apps = append(out.Apps, AppNetwork{ID: app.ID, Name: app.Name, Kind: appKind(app), LocalURL: app.LocalURL, LanPort: lanPorts[app.ID], Remote: r})
	}
	seen := map[int]bool{}
	for _, port := range append(sc.UsedPorts(), sc.ForegroundPorts()...) {
		if !managedPorts[port] && !seen[port] {
			seen[port] = true
			serve.Others++
		}
	}
	out.Serve = &serve
	return out, nil
}

// viewApp is the tailnet column of one app. row is its recorded entry (empty
// when it has none) and sc the live serve config. An entry the user made for
// the app's service shows here once a scan or「暴露」recorded its address;
// the page itself writes nothing.
func (a *AppService) viewApp(ctx context.Context, app App, row store.ManagedExposureInfo, sc *tailscale.ServeConfig) AppRemote {
	kind := appKind(app)
	if kind == "builtin" {
		return AppRemote{State: RemoteSelf}
	}
	if row.AppID != "" {
		r := AppRemote{Managed: true, Port: row.RemotePort, URL: row.URL}
		proxies := sc.ProxiesOnPort(row.RemotePort)
		switch {
		case slices.ContainsFunc(proxies, func(t string) bool { return sameTarget(t, row.Target) }):
			r.State = RemoteExposed
			if !listening(ctx, a.d, row.Target) {
				r.State = RemoteBroken
			}
		case len(proxies) > 0:
			r.State = RemoteChanged
		default:
			r.State = RemoteRemoved
		}
		return r
	}
	if app.RemoteURL != "" {
		return AppRemote{State: RemoteManual, Port: targetPort(app.RemoteURL), URL: app.RemoteURL}
	}
	if kind == "link" {
		if a.d.localLinkOrigin(app) != "" {
			return AppRemote{State: RemoteManualPending}
		}
		return AppRemote{State: RemoteExternal}
	}
	// A published app that was never exposed.
	if app.NoExpose {
		return AppRemote{State: RemoteNoExpose}
	}
	r := AppRemote{State: RemoteAutoPending}
	if p, err := a.pickRemotePort(sc, PublishRequest{Port: app.Port}); err == nil && sc.FunnelAllowed(p) {
		r.State, r.Port = RemoteFunnel, p
	}
	return r
}

// tailnetStateOf puts a look into the page's words.
func tailnetStateOf(l tailnetLook, loc ...i18n.Locale) TailnetState {
	lc := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		lc = loc[0]
	}
	t := TailnetState{State: l.State, HTTPS: len(l.Status.CertDomains) > 0}
	t.DNSName = strings.TrimSuffix(l.Status.Self.DNSName, ".")
	switch l.State {
	case TailnetUnconfigured:
		// Said as what was observed: a Tailscale that runs but is not reached
		// through the socket Hearth knows reads the same as none at all.
		t.Detail = i18n.T(lc, "network.ts.unconfigured")
		t.Fix = operatorFix
	case TailnetDenied:
		t.Detail = i18n.T(lc, "network.ts.denied")
		t.Fix = operatorFix
	case TailnetNotRunning:
		t.Detail = i18n.T(lc, "network.ts.notRunning")
		t.Fix = "tailscale up"
	case TailnetNoHTTPS:
		t.Detail = i18n.T(lc, "network.ts.noHttps")
		t.Fix = i18n.T(lc, "network.ts.noHttpsFix")
	}
	return t
}

// listening dials the address a serve entry forwards to.
func listening(ctx context.Context, d Deps, target string) bool {
	host := targetHost(target)
	if host == "" {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return d.Dial(cctx, host) == nil
}

// dnsOf reads the node name back out of a tailnet address.
func dnsOf(remoteURL string) string {
	u, err := url.Parse(remoteURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
