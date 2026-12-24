package service

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// Candidate is one discovered service as the front end sees it.
type Candidate struct {
	ID        string   `json:"id"`
	Source    string   `json:"source"`
	Port      int      `json:"port"`
	AltPorts  []int    `json:"alt_ports,omitempty"` // other ports merged into this candidate
	AltURLs   []string `json:"alt_urls,omitempty"`  // other URLs merged into this candidate
	Bind      string   `json:"bind"`
	Name      string   `json:"name"`
	Title     string   `json:"title,omitempty"`
	Process   string   `json:"process,omitempty"`
	Container string   `json:"container,omitempty"`
	Image     string   `json:"image,omitempty"`
	URL       string   `json:"url,omitempty"`
	LocalURL  string   `json:"local_url"`
	RemoteURL string   `json:"remote_url,omitempty"`
	Icon      IconMeta `json:"icon"`
	AppID     string   `json:"app_id,omitempty"`
	Other     bool     `json:"other,omitempty"`
	FirstSeen int64    `json:"first_seen"`
	LastSeen  int64    `json:"last_seen"`
}

// DiscoveryScanResult is one discovery scan. The Go name differs from the
// wire ScanResult because NotifyService already owns that name in this package.
type DiscoveryScanResult struct {
	ScannedAt  int64       `json:"scanned_at"`
	Candidates []Candidate `json:"candidates"`
}

// DiscoveryService scans the machine for web services and manages candidates.
// One scan runs per process: concurrent callers wait for it and
// share its result.
type DiscoveryService struct {
	d Deps

	mu       sync.Mutex
	inflight *scanCall

	// sig is the listening-port set the last scan saw and scannedAt when it
	// ran (ms); the scheduler compares a cheap fresh read against them.
	// Both are only touched under mu.
	sig       string
	scannedAt int64
}

// scanCall carries one running scan's outcome to the callers that joined it.
type scanCall struct {
	done chan struct{}
	res  DiscoveryScanResult
	err  error
}

func newDiscoveryService(d Deps) *DiscoveryService { return &DiscoveryService{d: d} }

// Scan probes the machine and returns the candidate list (POST /api/discovery/scan).
// The whole scan is capped at 20 seconds.
func (s *DiscoveryService) Scan(ctx context.Context) (DiscoveryScanResult, error) {
	s.mu.Lock()
	if s.inflight != nil {
		c := s.inflight
		s.mu.Unlock()
		select {
		case <-c.done:
			return c.res, c.err
		case <-ctx.Done():
			return DiscoveryScanResult{}, ctx.Err()
		}
	}
	c := &scanCall{done: make(chan struct{})}
	s.inflight = c
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inflight = nil
		s.mu.Unlock()
		close(c.done)
	}()
	c.res, c.err = s.scanOnce(ctx)
	return c.res, c.err
}

// scanOnce runs one full discovery scan across listeners, Docker, Tailscale and HTTP probes.
func (s *DiscoveryService) scanOnce(ctx context.Context) (DiscoveryScanResult, error) {
	sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	src := s.d.Discover

	listeners, err := src.Listeners(sctx)
	if err != nil {
		if errors.Is(err, discover.ErrNoProc) {
			// Not a Linux box, or /proc unreadable: leave the table alone and
			// return the current list (待确认 #5).
			now := s.d.Now().UnixMilli()
			cands, err := s.Candidates(ctx)
			if err != nil {
				return DiscoveryScanResult{}, err
			}
			return DiscoveryScanResult{ScannedAt: now, Candidates: cands}, nil
		}
		return DiscoveryScanResult{}, herr.Wrap(err, "scan_failed", "could not read the listening ports", "")
	}
	procs := map[uint64]discover.Proc{}
	if m, err := src.Processes(sctx); err == nil {
		procs = m
	}
	containers := []discover.Container{}
	if cs, err := src.Containers(sctx); err == nil {
		containers = cs
	}

	// Tailnet, best effort: the DNS name / IP for direct access, the serve
	// entries for tailscale serve URLs.
	dnsName := ""
	tailscaleIP := ""
	if st, err := s.d.Tailnet.Status(sctx); err == nil {
		dnsName = st.Self.DNSName
		tailscaleIP = st.TailscaleIPv4()
	}
	remote := map[int]string{}
	var serve []byte // the config as read; nil when it could not be read
	var serveCfg *tailscale.ServeConfig
	if raw, _, err := s.d.Tailnet.GetServeConfig(sctx); err == nil {
		serve = raw
		if sc, err := tailscale.ParseServeConfig(raw); err == nil {
			serveCfg = sc
			remote = servedLocalPorts(sc, s.d.isLocalHost, nil)
		}
	}
	lanIPv4 := src.LANIPv4()

	selfPorts := selfPortSet(s.d.SelfListen, discover.SelfPorts(listeners, procs, s.d.SelfExe))

	// Probe every port that survives the exclusions, 8 at a time.
	targets := map[int]probeTarget{}
	for _, l := range listeners {
		if portExcluded(selfPorts, s.d.StaticPorts, s.d.proxyPorts(), l.Port) {
			continue
		}
		if serveCfg != nil && serveCfg.HasPort(l.Port) && l.Bind == discover.BindIP && isTailscaleCGNAT(l.IP) {
			// A tailscale serve frontend listener on the tailnet IP is a proxy
			// entry, not a standalone service. If a loopback service shares the
			// same port, probe only loopback; otherwise skip the port.
			if !l.OnLoopback() {
				continue
			}
			targets[l.Port] = probeTarget{bind: discover.BindLoopback, loopback: true, forceViaLoop: true}
			continue
		}
		targets[l.Port] = probeTarget{bind: l.Bind, ip: l.IP, loopback: l.OnLoopback()}
	}
	for _, c := range containers {
		for _, p := range c.Ports {
			if _, ok := targets[p.Public]; ok {
				continue
			}
			if portExcluded(selfPorts, s.d.StaticPorts, s.d.proxyPorts(), p.Public) {
				continue
			}
			targets[p.Public] = probeTarget{bind: p.Bind, ip: p.IP}
		}
	}
	probes := map[int]discover.Probe{}
	viaLoop := map[int]bool{}
	viaServe := map[int]bool{}
	probeAll(sctx, src, targets, remote, probes, viaLoop, viaServe)

	// A serve entry that does not answer gives its port the direct tailnet
	// address instead; entryJudge says which entries can be told from here.
	fallback := map[int]string{}
	if serveCfg != nil {
		hearth, err := serveRecordedPorts(sctx, s.d.Store)
		if err != nil {
			slog.Warn("discovery: the tailnet entries Hearth keeps were not read", "err", err.Error())
		} else {
			judge := newEntryJudge(listeners, tailscaleIP)
			judged := []entryTarget{}
			for port, entry := range servedLocalPorts(serveCfg, s.d.isLocalHost, hearth) {
				own, ok := probes[port]
				if !ok {
					continue
				}
				if tg, ok := judge.target(port, entry, viaLoop[port], own); ok {
					judged = append(judged, tg)
				}
			}
			fallback = entryFallback(sctx, src, judged)
			for port := range fallback {
				delete(remote, port)
			}
		}
	}

	apps, err := s.d.Store.ListApps(sctx)
	if err != nil {
		return DiscoveryScanResult{}, storeErr(err, "failed to list apps")
	}
	now := s.d.Now().UnixMilli()
	rows := buildCandidates(scanInput{
		listeners: listeners, processes: procs, containers: containers,
		probes: probes, viaLoop: viaLoop, viaServe: viaServe, remote: remote, dnsName: dnsName, tailscaleIP: tailscaleIP, lanIPv4: lanIPv4,
		apps: apps, scanAt: now, selfPorts: selfPorts, staticPorts: s.d.StaticPorts, proxyPorts: s.d.proxyPorts(),
		locale: resolveLocale(ctx, s.d.Store.Reads()),
	})
	if err := s.d.Store.UpsertCandidates(ctx, now, rows); err != nil {
		return DiscoveryScanResult{}, storeErr(err, "failed to save the candidates")
	}
	s.syncAppAltURLs(ctx, apps, rows, s.d.Now().Unix())
	s.followServeEntries(ctx, apps, rows, serve, dnsName, fallback, s.d.Now().Unix())
	if err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		return tx.PutSetting(ctx, settingLastScan, strconv.FormatInt(now, 10))
	}); err != nil {
		return DiscoveryScanResult{}, storeErr(err, "failed to record the scan time")
	}
	s.mu.Lock()
	s.sig, s.scannedAt = portSignature(listeners, selfPorts, s.d.StaticPorts, s.d.proxyPorts()), now
	s.mu.Unlock()
	s.purgeStale(ctx, now)
	cands, err := s.Candidates(ctx)
	if err != nil {
		return DiscoveryScanResult{}, err
	}
	return DiscoveryScanResult{ScannedAt: now, Candidates: cands}, nil
}

// purgeStale deletes the candidates that went away more than a day ago and
// were never adopted. A failure only reaches the log: the next sweep retries.
func (s *DiscoveryService) purgeStale(ctx context.Context, now int64) {
	n, err := s.d.Store.DeleteStaleCandidates(ctx, now-staleAge.Milliseconds())
	if err != nil {
		slog.Warn("discovery: stale candidates not purged", "err", err.Error())
	} else if n > 0 {
		slog.Info("discovery: stale candidates purged", "count", n)
	}
}

// followServeEntries keeps the tailnet address of an app that has no entry
// of Hearth's in step with the entry the user made for its service: the
// address is recorded when the entry is there, as Adopt does when the entry
// came before the app, and forgotten once it is gone. Only apps running on
// this machine (appLocalPort > 0) are considered, and an existing HTTPS
// remote_url is updated or forgotten only when it belongs to this node's
// tailnet DNS name (so remote hosts or custom proxy domains are left alone).
// Entries Hearth keeps a record of are not the user's (serveRecordedPorts).
// serve is the config as this scan read it; when it could not be read (nil)
// nothing is declared gone, and what is recorded stays. fallback holds, by
// local port, the direct address this scan gives a port whose entry does not
// answer (entryFallback): the app follows it there as it would follow the
// entry's own address. The entry serves the whole service, so an app whose
// page sits under a path (appPagePath) gets it at that path. A failure only
// reaches the log: the next scan tries again.
func (s *DiscoveryService) followServeEntries(ctx context.Context, apps []App, rows []store.CandidateRow, serve []byte, dnsName string, fallback map[int]string, now int64) {
	if serve == nil {
		return
	}
	sc, err := tailscale.ParseServeConfig(serve)
	if err != nil {
		return
	}
	hearth, err := serveRecordedPorts(ctx, s.d.Store)
	if err != nil {
		slog.Warn("discovery: the tailnet entries Hearth keeps were not read", "err", err.Error())
		return
	}
	altPortsByApp := map[string][]int{}
	for _, r := range rows {
		if r.AppID != "" && len(r.AltPorts) > 0 {
			altPortsByApp[r.AppID] = r.AltPorts
		}
	}
	manual := servedLocalPorts(sc, s.d.isLocalHost, hearth)
	for _, a := range apps {
		if appKind(a) == "builtin" {
			continue
		}
		port := s.d.appLocalPort(a)
		if port <= 0 {
			continue
		}
		path := s.d.appPagePath(a)
		servedPort := port
		url := withPath(manual[port], path)
		if fb := fallback[port]; fb != "" {
			url = withPath(fb, path)
		}
		if url == "" {
			for _, ap := range altPortsByApp[a.ID] {
				if fb := fallback[ap]; fb != "" {
					url = withPath(fb, path)
					servedPort = ap
					break
				}
				if m := manual[ap]; m != "" {
					url = withPath(m, path)
					servedPort = ap
					break
				}
			}
		}
		switch {
		case url != "" && url != a.RemoteURL && (a.RemoteURL == "" || isSelfTailnetHTTPS(a.RemoteURL, dnsName)):
		case url == "" && isSelfTailnetHTTPS(a.RemoteURL, dnsName):
		default:
			continue
		}
		changed, err := s.d.Store.FollowServeEntry(ctx, a.ID, url, now)
		if err != nil {
			slog.Warn("discovery: an app's tailnet address could not follow its serve entry", "app", a.ID, "err", err.Error())
			continue
		}
		if changed {
			if isHTTPURL(a.RemoteURL) && isHTTPSURL(url) {
				altURLs := preserveHTTPRemote(a.AltURLs, a.RemoteURL, url)
				if err := s.d.Store.SetAppAltURLs(ctx, a.ID, altURLs, now); err != nil {
					slog.Warn("discovery: failed to preserve previous HTTP remote address", "app", a.ID, "err", err.Error())
				}
			}
			switch {
			case url == "":
				slog.Info("discovery: an app forgets its tailnet address: the entry behind it is gone", "app", a.ID, "was", a.RemoteURL)
			case fallback[servedPort] == url:
				slog.Info("discovery: an app takes the direct tailnet address: the entry behind it does not answer", "app", a.ID, "was", a.RemoteURL, "url", url)
			default:
				slog.Info("discovery: an app takes the tailnet address of an entry the user made", "app", a.ID, "url", url)
			}
		}
	}
}

// isSelfTailnetHTTPS reports whether raw is an HTTPS URL pointing at this
// node's own tailnet DNS name. Empty dnsName returns false so a transient
// status lookup failure never causes existing addresses to be cleared.
func isSelfTailnetHTTPS(raw, dnsName string) bool {
	dnsName = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(dnsName)), ".")
	if dnsName == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return false
	}
	return strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), dnsName)
}

// portSignature sums up the listening ports discovery reports on, so a cheap
// read of the tables can tell whether anything moved since the last scan.
func portSignature(ls []discover.Listen, selfPorts map[int]bool, static, proxy [2]int) string {
	parts := make([]string, 0, len(ls))
	for _, l := range ls {
		if portExcluded(selfPorts, static, proxy, l.Port) {
			continue
		}
		parts = append(parts, strconv.Itoa(l.Port)+":"+string(l.Bind))
	}
	return strings.Join(parts, " ")
}

// probeTarget is the address class a port is probed at.
type probeTarget struct {
	bind         discover.Bind
	ip           string
	loopback     bool // a socket also listens on 127.0.0.1 / ::1 for this port
	forceViaLoop bool // tailscale serve holds the tailnet IP on this port; only loopback is probed
}

// loopbackHost is where the fallback probe of a port goes.
const loopbackHost = "127.0.0.1"

// probeAll probes every target with 8 concurrent requests. A port is probed
// at the address it is bound to; when that does not answer with a web page
// and the port also has a loopback socket, it is probed again on 127.0.0.1
// (tailscale serve holds the same port on the tailnet address in front of a
// loopback service). If the port still does not answer with a web page locally
// but has an HTTPS tailscale serve entry, it probes that serve URL as well so
// serve-only proxy ports can be matched to their service. Ports that answered
// HTTP (200..499) land in out: those with HTML become normal candidates and
// non-HTML ones land under「发现 · 未采纳」. viaLoop marks those that answered
// through the loopback fallback; viaServe marks those that only answered as a
// web page through their tailscale serve entry.
func probeAll(ctx context.Context, src discover.Source, targets map[int]probeTarget, remote map[int]string, out map[int]discover.Probe, viaLoop, viaServe map[int]bool) {
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, 8)
	)
	for port, tg := range targets {
		wg.Add(1)
		go func(port int, tg probeTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			host := loopbackHost
			if tg.bind == discover.BindIP && tg.ip != "" {
				host = tg.ip
			}
			asked := host
			p, err := src.Probe(ctx, "http://"+hostPort(asked, port)+"/")
			if !answersAsPage(p, err) && tg.loopback && host != loopbackHost {
				lp, lerr := src.Probe(ctx, "http://"+hostPort(loopbackHost, port)+"/")
				if answersAsPage(lp, lerr) || (!answersAsHTTP(p, err) && answersAsHTTP(lp, lerr)) {
					asked = loopbackHost
					p, err = lp, lerr
				}
			}
			servedOnly := false
			if !answersAsPage(p, err) {
				if serveURL := remote[port]; isHTTPSURL(serveURL) {
					if sp, serr := src.Probe(ctx, serveURL); answersAsPage(sp, serr) {
						p, err = sp, serr
						servedOnly = true
					}
				}
			}
			if !answersAsHTTP(p, err) {
				return
			}
			mu.Lock()
			out[port] = p
			if asked != host || tg.forceViaLoop {
				viaLoop[port] = true // answered through the loopback fallback
			}
			if servedOnly && viaServe != nil {
				viaServe[port] = true
			}
			mu.Unlock()
		}(port, tg)
	}
	wg.Wait()
}

// withPath gives address the page at path in place of whatever path it has;
// the root leaves it as it is.
func withPath(address, path string) string {
	if address == "" || path == "" || path == "/" {
		return address
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return address
	}
	u.Path, u.RawPath = path, ""
	return u.String()
}

// appPagePath is the path of the page an app opens on its own service, "/"
// when its local address has none: a service whose local address points to a
// sub-path (e.g. a mihomo controller's dashboard under /ui/) keeps that path
// in every address built for it.
func (d Deps) appPagePath(a App) string {
	u, err := url.Parse(a.LocalURL)
	if err != nil || !strings.HasPrefix(u.Path, "/") {
		return "/"
	}
	return u.Path
}

// answersAsPage reports whether a probe result answered with a web page:
// HTML with a 2xx, 3xx or 4xx status.
func answersAsPage(p discover.Probe, err error) bool {
	return err == nil && p.HTML && p.Status >= 200 && p.Status <= 499
}

// answersAsHTTP reports whether a probe result answered HTTP (2xx, 3xx or 4xx),
// regardless of whether the root returned HTML. Non-HTML live HTTP services
// become candidates under「发现 · 未采纳」instead of being dropped.
func answersAsHTTP(p discover.Probe, err error) bool {
	return err == nil && p.Status >= 200 && p.Status <= 499
}

// remoteFromServe maps local port → tailnet address from the tailscale serve
// config: a "/" proxy to a port of this machine, in the background config or
// set up by a foreground `tailscale serve`, gives that port the entry's own
// address. isLocal says whether a proxy target's host is this machine.
// Read-only.
func remoteFromServe(raw []byte, isLocal func(string) bool) map[int]string {
	sc, err := tailscale.ParseServeConfig(raw)
	if err != nil {
		return map[int]string{}
	}
	return servedLocalPorts(sc, isLocal, nil)
}

// servedLocalPorts maps local port → tailnet address for every serve entry
// that proxies to a port of this machine (proxiedLocalPort says which). An
// entry on a tailnet port in hearth is left out: Hearth keeps a record of it,
// so it is not one the user made (serveRecordedPorts). Among several entries
// left for one local port the one on the lowest tailnet port wins, so the
// answer does not depend on the order of the config's maps.
func servedLocalPorts(sc *tailscale.ServeConfig, isLocal func(string) bool, hearth map[int]bool) map[int]string {
	out := map[int]string{}
	type entry struct {
		host   string
		rport  int
		target string
	}
	proxies := sc.Proxies()
	entries := make([]entry, 0, len(proxies))
	for key, target := range proxies {
		host, portStr, err := net.SplitHostPort(key)
		if err != nil {
			continue
		}
		rport, err := strconv.Atoi(portStr)
		if err != nil || hearth[rport] {
			continue
		}
		entries = append(entries, entry{host: host, rport: rport, target: target})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].rport != entries[j].rport {
			return entries[i].rport < entries[j].rport
		}
		return entries[i].host < entries[j].host
	})
	for _, e := range entries {
		if lp := proxiedLocalPort(e.target, isLocal); lp > 0 && out[lp] == "" {
			out[lp] = tailscale.URL(e.host, e.rport)
		}
	}
	return out
}

// proxiedLocalPort is the port on this machine a serve proxy target forwards
// to, 0 when it is not one. The target may name the machine any way it can:
// 127.0.0.1, localhost, ::1, the address of one of its network cards, its own
// name; older tailscale versions wrote it without the scheme. An https
// target, one with a path or a query of its own (that entry serves part of a
// service, not the service) and one on another machine are not.
func proxiedLocalPort(target string, isLocal func(string) bool) int {
	t := strings.TrimSpace(target)
	if t == "" {
		return 0
	}
	if !strings.Contains(t, "://") {
		t = "http://" + t
	}
	u, err := url.Parse(t)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return 0
	}
	if !isLocal(u.Hostname()) {
		return 0
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	lp, err := strconv.Atoi(port)
	if err != nil || lp < 1 || lp > 65535 {
		return 0
	}
	return lp
}

// skipPorts are the well-known non-web ports discovery never reports.
var skipPorts = map[int]bool{
	22: true, 25: true, 53: true, 111: true, 139: true, 445: true, 631: true,
	2049: true, 3306: true, 5432: true, 6379: true, 11211: true, 27017: true,
}

func selfPortOf(listen string) int {
	_, p, err := net.SplitHostPort(listen)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		return 0
	}
	return n
}

// selfPortSet adds the configured SelfListen port to the ports the running
// binary listens on. Both mark "Hearth itself" for scans that run in another
// process than serve (M4 TS2 FAIL1): the config is the doctor/scan process's
// own, the exe match finds the serve instance wherever it listens.
func selfPortSet(listen string, ports map[int]bool) map[int]bool {
	if p := selfPortOf(listen); p > 0 {
		if ports == nil {
			ports = map[int]bool{}
		}
		ports[p] = true
	}
	return ports
}

// portExcluded reports whether discovery leaves a port alone: Hearth's own,
// a static hosting port, a LAN access port (the last two are Hearth
// listening too), or one of the well-known non-web ports. Leaving the access
// ports out also keeps them from looking like a change in the listening
// ports: each one that came up would otherwise set off another scan.
func portExcluded(selfPorts map[int]bool, static, proxy [2]int, p int) bool {
	if selfPorts[p] {
		return true
	}
	if inRange(p, static) || inRange(p, proxy) {
		return true
	}
	return skipPorts[p]
}

// hostPort formats host:port with brackets for IPv6 literals.
func hostPort(host string, port int) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + strconv.Itoa(port)
	}
	return host + ":" + strconv.Itoa(port)
}

// scanInput is everything one scan observed; buildCandidates turns it into
// candidate rows so the assembly rules stay testable without a machine.
type scanInput struct {
	listeners   []discover.Listen        // merged v4/v6
	processes   map[uint64]discover.Proc // inode → process
	containers  []discover.Container
	probes      map[int]discover.Probe // raw probe results
	viaLoop     map[int]bool           // ports that answered on 127.0.0.1, not on the bound address
	locale      i18n.Locale
	viaServe    map[int]bool   // ports that only answered as a page through their tailscale serve entry
	remote      map[int]string // local port → tailnet URL
	dnsName     string         // "" when Tailscale is unreachable
	tailscaleIP string         // node's Tailscale IPv4 when connected
	lanIPv4     string         // node's LAN IPv4
	apps        []App          // non-deleted apps
	scanAt      int64          // ms
	selfPorts   map[int]bool   // config port ∪ exe-matched ports
	staticPorts [2]int
	proxyPorts  [2]int // LAN access ports; zero means none (tests that predate them)
}

// draft is the candidate of one answering port, before ports of the same
// service are folded together.
type draft struct {
	row      store.CandidateRow
	proc     discover.Proc // the process holding the port; empty behind a container
	slug     string        // fingerprint icon slug; "" when the service is not one of the known ones
	viaServe bool          // answered as a page only through its tailscale serve entry
}

// buildCandidates assembles the candidate rows of one scan.
func buildCandidates(in scanInput) []store.CandidateRow {
	type portInfo struct {
		bind   discover.Bind
		ip     string
		inodes []uint64
		cont   *discover.Container
	}
	ports := map[int]*portInfo{}
	order := []int{}
	get := func(p int) *portInfo {
		if pi, ok := ports[p]; ok {
			return pi
		}
		pi := &portInfo{}
		ports[p] = pi
		order = append(order, p)
		return pi
	}
	for i := range in.listeners {
		l := in.listeners[i]
		if portExcluded(in.selfPorts, in.staticPorts, in.proxyPorts, l.Port) {
			continue
		}
		pi := get(l.Port)
		pi.bind, pi.ip, pi.inodes = l.Bind, l.IP, l.Inodes
	}
	for ci := range in.containers {
		c := in.containers[ci]
		for _, p := range c.Ports {
			if portExcluded(in.selfPorts, in.staticPorts, in.proxyPorts, p.Public) {
				continue
			}
			pi := get(p.Public)
			if len(pi.inodes) == 0 && pi.cont == nil && pi.bind == "" {
				// no /proc listener (userland-proxy off): the container's
				// published address decides (待确认 #6)
				pi.bind, pi.ip = p.Bind, p.IP
			}
			pi.cont = &c
		}
	}
	sort.Ints(order) // Docker lists a container's ports in no particular order

	drafts := []draft{}
	for _, p := range order {
		pi := ports[p]
		pr, ok := in.probes[p]
		if !ok || !answersAsHTTP(pr, nil) {
			continue // only live HTTP ports become candidates
		}
		// A page that answered through the loopback fallback belongs to the
		// service behind 127.0.0.1, whatever else holds the bound address.
		bind, ip := pi.bind, pi.ip
		if in.viaLoop[p] {
			bind, ip = discover.BindLoopback, ""
		}
		d := draft{
			row: store.CandidateRow{
				Port: p, Bind: string(bind), BindIP: ip,
				Title: pr.Title, FirstSeen: in.scanAt, LastSeen: in.scanAt,
				NonHTML: !pr.HTML,
			},
			viaServe: in.viaServe[p],
		}
		row := &d.row
		if pi.cont != nil {
			row.Source = "docker"
			row.Container = pi.cont.Name
			row.Image = pi.cont.Image
		} else {
			row.Source = "port"
			for _, ino := range pi.inodes {
				if name := in.processes[ino].Name; name != "" {
					d.proc = in.processes[ino]
					row.Process = name
					break
				}
			}
		}
		fpName := ""
		if m, hit := discover.Fingerprint(row.Image, row.Container, pr.Title); hit {
			fpName, d.slug = m.Name, m.Slug
		} else if pr.Hint != "" {
			if m, hit := discover.Fingerprint("", "", pr.Hint); hit {
				fpName, d.slug = m.Name, m.Slug
			}
		}
		switch {
		case fpName != "":
			row.Name = fpName
		case row.Container != "":
			row.Name = row.Container
		case pr.Status >= 200 && pr.Status < 400 && discover.IsUsableTitle(pr.Title):
			row.Name = pr.Title
		case row.Process != "":
			row.Name = row.Process
		default:
			loc := in.locale
			if loc == "" {
				loc = i18n.DefaultLocale
			}
			row.Name = i18n.T(loc, "discovery.portName", p)
			// Unnamed "端口 N" services also default into「发现 · 未采纳」.
			row.NonHTML = true
		}
		row.IconSlug = d.slug

		localHost := loopbackHost
		switch bind {
		case discover.BindAll:
			if in.lanIPv4 != "" {
				localHost = in.lanIPv4
			}
		case discover.BindIP:
			if ip != "" {
				localHost = ip
			}
		}
		// The page's path belongs to every address of the service.
		path := pagePath(pr.Path)
		row.LocalURL = "http://" + hostPort(localHost, p) + path
		row.RemoteURL = withPath(in.remote[p], path)
		// With no entry behind it, the service's own tailnet address is the
		// remote one.
		if direct := directTailnet(bind, ip, false, in.tailscaleIP, p, path); row.RemoteURL == "" && direct != "" {
			row.RemoteURL = direct
		}
		switch bind {
		case discover.BindAll:
			switch {
			case in.lanIPv4 != "":
				row.URL = row.LocalURL
			case row.RemoteURL != "":
				row.URL = row.RemoteURL
			default:
				if host := strings.TrimSuffix(in.dnsName, "."); host != "" {
					row.URL = "http://" + hostPort(host, p) + path
				} else {
					row.URL = row.LocalURL
				}
			}
		case discover.BindIP:
			row.URL = row.LocalURL
		default:
			if row.RemoteURL != "" {
				row.URL = row.RemoteURL
			}
		}
		// loopback-only services keep url empty unless exposed via tailscale serve:
		// they are not reachable from outside the machine.
		row.AppID = matchApp(in.apps, p)
		drafts = append(drafts, d)
	}
	return mergeCandidates(drafts)
}

// mergeCandidates folds the ports of one service into a single candidate:
// every port a container publishes belongs to that container, and ports held
// by the same process running a fingerprinted service belong to that service.
// drafts arrive by ascending port; the lowest port is the candidate's own and
// the others are listed in alt_ports. Nothing merges on a bare process name:
// two "python3" processes are not one service.
func mergeCandidates(ds []draft) []store.CandidateRow {
	type group struct {
		primary int      // index in ds of the candidate that stands for the service
		alts    []int    // ports folded into it so far, ascending
		altURLs []string // addresses from folded candidates
	}
	candidateID := func(row *store.CandidateRow) string {
		if row.Source == "docker" {
			return "docker:" + row.Container + ":" + strconv.Itoa(row.Port)
		}
		return "port:" + strconv.Itoa(row.Port)
	}
	groups := map[string]*group{}
	folded := make([]bool, len(ds)) // folded into an earlier candidate
	for i := range ds {
		d := &ds[i]
		d.row.ID = candidateID(&d.row)
		key := ""
		switch {
		case d.row.Source == "docker" && d.row.Container != "":
			key = "docker:" + d.row.Container
		case d.slug != "" && d.proc.Name != "":
			key = "proc:" + d.slug + "\x00" + d.proc.Name + "\x00" + d.proc.Exe
		case d.row.Source == "port" && d.slug != "" && d.proc.Name == "":
			// When /proc/<pid>/fd is unreadable (e.g. service runs as root/plex),
			// fold multiple ports of the same fingerprinted service (such as Plex 32400/32401).
			key = "slug:" + d.slug
		}
		if key == "" {
			continue
		}
		g, ok := groups[key]
		if !ok {
			groups[key] = &group{primary: i}
			continue
		}
		head := &ds[g.primary].row
		if head.NonHTML && !d.row.NonHTML && !d.viaServe {
			// Prefer an HTML port as the primary candidate for the service.
			folded[g.primary] = true
			g.alts = append(g.alts, head.Port)
			sort.Ints(g.alts)
			g.altURLs = mergeAltURLs(g.altURLs, candidateRowURLs(*head)...)
			promoteRemoteURL(&d.row, head, &g.altURLs)
			d.row.AltPorts = append([]int(nil), g.alts...)
			d.row.AltURLs = filterAltURLs(g.altURLs, d.row.URL, d.row.LocalURL, d.row.RemoteURL)
			if d.row.AppID == "" {
				d.row.AppID = head.AppID
			}
			g.primary = i
			continue
		}
		folded[i] = true
		g.alts = append(g.alts, d.row.Port)
		sort.Ints(g.alts)
		g.altURLs = mergeAltURLs(g.altURLs, candidateRowURLs(d.row)...)
		promoteRemoteURL(head, &d.row, &g.altURLs)
		head.AltPorts = append([]int(nil), g.alts...)
		head.AltURLs = filterAltURLs(g.altURLs, head.URL, head.LocalURL, head.RemoteURL)
		if head.AppID == "" {
			head.AppID = d.row.AppID
		}
	}
	// Pass 2: fold a serve-only proxy port (e.g. a dedicated Tailscale Serve
	// listener whose local port returns 403/non-HTML) into the lowest-port
	// primary service with the same fingerprint or usable page title, even when
	// /proc/<pid>/fd is unreadable across user namespaces.
	for i := range ds {
		if folded[i] || !ds[i].viaServe || ds[i].row.Source != "port" || ds[i].row.NonHTML {
			continue
		}
		for j := range ds {
			if j == i || folded[j] || ds[j].viaServe || ds[j].row.Source != "port" || ds[j].row.NonHTML {
				continue
			}
			matched := ds[i].slug != "" && ds[i].slug == ds[j].slug
			if !matched && discover.IsUsableTitle(ds[i].row.Title) &&
				strings.EqualFold(strings.TrimSpace(ds[i].row.Title), strings.TrimSpace(ds[j].row.Title)) {
				matched = true
			}
			if !matched {
				continue
			}
			folded[i] = true
			head := &ds[j].row
			if !slices.Contains(head.AltPorts, ds[i].row.Port) {
				head.AltPorts = append(head.AltPorts, ds[i].row.Port)
				sort.Ints(head.AltPorts)
			}
			alts := mergeAltURLs(head.AltURLs, candidateRowURLs(ds[i].row)...)
			promoteRemoteURL(head, &ds[i].row, &alts)
			head.AltURLs = filterAltURLs(alts, head.URL, head.LocalURL, head.RemoteURL)
			if head.AppID == "" {
				head.AppID = ds[i].row.AppID
			}
			break
		}
	}
	out := make([]store.CandidateRow, 0, len(ds))
	for i := range ds {
		if !folded[i] {
			out = append(out, ds[i].row)
		}
	}
	return out
}

func promoteRemoteURL(head, foldedRow *store.CandidateRow, altURLs *[]string) {
	if foldedRow.RemoteURL == "" {
		return
	}
	if head.RemoteURL == "" || (isHTTPURL(head.RemoteURL) && isHTTPSURL(foldedRow.RemoteURL)) {
		if head.RemoteURL != "" && altURLs != nil {
			*altURLs = mergeAltURLs(*altURLs, head.RemoteURL)
		}
		head.RemoteURL = foldedRow.RemoteURL
		if head.URL == "" {
			head.URL = head.RemoteURL
		}
	}
}

func (s *DiscoveryService) syncAppAltURLs(ctx context.Context, apps []App, rows []store.CandidateRow, now int64) {
	byID := make(map[string]App, len(apps))
	for _, a := range apps {
		byID[a.ID] = a
	}
	for _, row := range rows {
		if row.AppID == "" || len(row.AltURLs) == 0 {
			continue
		}
		a, ok := byID[row.AppID]
		if !ok {
			continue
		}
		next := filterAltURLs(mergeAltURLs(a.AltURLs, row.AltURLs...), a.URL, a.LocalURL, a.RemoteURL)
		if slices.Equal(next, a.AltURLs) {
			continue
		}
		if err := s.d.Store.SetAppAltURLs(ctx, a.ID, next, now); err != nil {
			slog.Warn("discovery: failed to sync alt urls", "app", a.ID, "err", err.Error())
		}
	}
}

// isTailscaleCGNAT reports whether ip is an IPv4 address in 100.64.0.0/10.
func isTailscaleCGNAT(raw string) bool {
	ip := net.ParseIP(raw)
	if ip == nil {
		return false
	}
	v4 := ip.To4()
	return v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
}

// directTailnet is the address a service on port is reached at over the
// tailnet with no serve entry, "" when there is none: the service must
// listen on every interface (and the node's Tailscale address be known) or
// on that address itself, and answer there, not only through loopback. path
// is the service's page path.
func directTailnet(bind discover.Bind, ip string, viaLoop bool, tailscaleIP string, port int, path string) string {
	if viaLoop {
		return ""
	}
	switch bind {
	case discover.BindAll:
		if tailscaleIP == "" {
			return ""
		}
		return "http://" + hostPort(tailscaleIP, port) + pagePath(path)
	case discover.BindIP:
		if !isTailscaleCGNAT(ip) {
			return ""
		}
		return "http://" + hostPort(ip, port) + pagePath(path)
	}
	return ""
}

// pagePath is path as it goes into an address: "/" when empty, as every
// probe of a port's root reports it.
func pagePath(path string) string {
	if path == "" {
		return "/"
	}
	return path
}

// entryTarget is one serve entry to judge: its address, the service's
// tailnet address without it, and what the service answered itself. Both
// addresses are those of the service's page, the path own answered at.
type entryTarget struct {
	port   int
	url    string         // the entry's address
	direct string         // the service's tailnet address without the entry
	own    discover.Probe // what the service answered itself
}

// entryJudge tells which serve entries can be judged from this machine. One
// on a port another service holds on every interface cannot: tailscaled's
// listener does not come up there (the service's own port number, as a
// rule), so a request from this machine reaches the service without passing
// the entry while one from the tailnet goes through it, and what a probe
// here sees says nothing about the entry.
type entryJudge struct {
	held        map[int]bool // tailnet ports a service holds on every interface
	last        map[int]discover.Listen
	tailscaleIP string
}

// newEntryJudge reads the listeners as buildCandidates does: for a port the
// last one decides.
func newEntryJudge(listeners []discover.Listen, tailscaleIP string) entryJudge {
	j := entryJudge{held: map[int]bool{}, last: map[int]discover.Listen{}, tailscaleIP: tailscaleIP}
	for _, l := range listeners {
		if l.Bind == discover.BindAll {
			j.held[l.Port] = true
		}
		j.last[l.Port] = l
	}
	return j
}

// target is the entry at address for the service on port, ok false when the
// entry cannot be judged from here or the service has no direct tailnet
// address to fall back to.
func (j entryJudge) target(port int, address string, viaLoop bool, own discover.Probe) (entryTarget, bool) {
	u, err := url.Parse(address)
	if err != nil {
		return entryTarget{}, false
	}
	rport := 443
	if p := u.Port(); p != "" {
		if rport, err = strconv.Atoi(p); err != nil {
			return entryTarget{}, false
		}
	}
	l, ok := j.last[port]
	if !ok || rport == port || j.held[rport] {
		return entryTarget{}, false
	}
	direct := directTailnet(l.Bind, l.IP, viaLoop, j.tailscaleIP, port, own.Path)
	if direct == "" {
		return entryTarget{}, false
	}
	return entryTarget{port: port, url: withPath(address, own.Path), direct: direct, own: own}, true
}

// entryFallback probes the entries, 8 at a time, and returns by local port
// the direct address of each whose entry does not answer its service
// (entryAnswers). Nothing is returned for an entry that could not be told:
// its address stays. Read-only, best effort: a probe that fails says so in
// the log, nothing more.
func entryFallback(ctx context.Context, src discover.Source, targets []entryTarget) map[int]string {
	out := map[int]string{}
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, 8)
	)
	for _, tg := range targets {
		wg.Add(1)
		go func(tg entryTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			p, err := src.Probe(ctx, tg.url)
			if entryAnswers(p, err, tg.own) {
				return
			}
			mu.Lock()
			out[tg.port] = tg.direct
			mu.Unlock()
			detail := fmt.Sprint(err)
			if err == nil {
				detail = "HTTP " + strconv.Itoa(p.Status)
			}
			slog.Info("discovery: a serve entry does not answer like its service, the direct tailnet address is used instead",
				"port", tg.port, "entry", tg.url, "answer", detail)
		}(tg)
	}
	wg.Wait()
	return out
}

// entryAnswers says whether what came back through a serve entry shows that
// the address works: what the service answers itself counts, and so do 401
// and 403, a login being the service's business. An error the service does
// not give itself, any 5xx, a refused connection or a failed TLS handshake
// do not: a browser would not show the page either. A probe that could not
// tell (a timeout, a name that does not resolve here, a reset) is not held
// against the entry.
func entryAnswers(p discover.Probe, err error, own discover.Probe) bool {
	if err != nil {
		return !entryDead(err)
	}
	switch {
	case p.Status >= 500:
		return false
	case p.Status >= 400 && p.Status != 401 && p.Status != 403:
		return own.Status >= 400 && own.Status < 500 && own.Status != 401 && own.Status != 403
	}
	return true
}

// entryDead reports whether a failed probe shows the address not working:
// nothing listens there, or the TLS handshake failed.
func entryDead(err error) bool {
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	var verify *tls.CertificateVerificationError
	var header tls.RecordHeaderError
	var alert tls.AlertError
	return errors.As(err, &verify) || errors.As(err, &header) || errors.As(err, &alert)
}

// entryAddress is the tailnet address the serve entry at address gives the
// service on port: the entry's own, or the service's direct one when the
// entry does not answer like the service and the service can be reached
// directly. It asks what a scan has at hand, so Expose judges an entry as
// the next scan will. Whatever cannot be read leaves the entry's address.
// path is the service's page path, kept in both addresses.
func (d Deps) entryAddress(ctx context.Context, port int, address, path string) string {
	page := pagePath(path)
	address = withPath(address, page)
	if d.Discover == nil {
		return address
	}
	listeners, err := d.Discover.Listeners(ctx)
	if err != nil {
		return address
	}
	tailscaleIP := ""
	if st, err := d.Tailnet.Status(ctx); err == nil {
		tailscaleIP = st.TailscaleIPv4()
	}
	judge := newEntryJudge(listeners, tailscaleIP)
	l, ok := judge.last[port]
	if !ok {
		return address
	}
	// What the service answers itself, asked where a scan asks it.
	host := loopbackHost
	if l.Bind == discover.BindIP && l.IP != "" {
		host = l.IP
	}
	own, err := d.Discover.Probe(ctx, "http://"+hostPort(host, port)+page)
	if err != nil {
		return address
	}
	own.Path = page
	tg, ok := judge.target(port, address, false, own)
	if !ok {
		return address
	}
	if direct := entryFallback(ctx, d.Discover, []entryTarget{tg})[port]; direct != "" {
		return direct
	}
	return address
}

// matchApp links a candidate to an existing app: a service app on the same
// port, or any app whose local_url (or port) targets port.
func matchApp(apps []App, port int) string {
	for _, a := range apps {
		if appKind(a) == "service" && a.Port == port {
			return a.ID
		}
		if a.Port == port && a.Port > 0 {
			return a.ID
		}
		if u, err := url.Parse(a.LocalURL); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			if p, err := strconv.Atoi(u.Port()); err == nil && p == port {
				return a.ID
			}
		}
	}
	return ""
}

// candidateApp is the pseudo app the icon resolver resolves candidates against:
// a stable cache id, the candidate's name and local url,
// and lib:<slug> as the icon for fingerprinted services.
func candidateApp(r store.CandidateRow) App {
	var b strings.Builder
	for _, c := range r.ID {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	a := App{ID: "cand-" + b.String(), Name: r.Name, LocalURL: r.LocalURL, Port: r.Port}
	if r.IconSlug != "" {
		a.Icon = "lib:" + r.IconSlug
	}
	return a
}

// candidateIconPath encodes a candidate id for its icon URL path. Everything
// outside the unreserved set is percent-encoded (url.PathEscape keeps ":",
// the fixture expects "docker%3Ajellyfin%3A8096").
func candidateIconPath(id string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xF])
		}
	}
	return b.String()
}

func (s *DiscoveryService) candidateView(ctx context.Context, r store.CandidateRow) (Candidate, error) {
	c := Candidate{
		ID: r.ID, Source: r.Source, Port: r.Port, AltPorts: r.AltPorts, AltURLs: r.AltURLs, Bind: r.Bind, Name: r.Name,
		Title: r.Title, Process: r.Process, Container: r.Container, Image: r.Image,
		URL: r.URL, LocalURL: r.LocalURL, RemoteURL: r.RemoteURL, AppID: r.AppID,
		Other:     r.Visibility == "other" || (r.Visibility == "" && r.NonHTML),
		FirstSeen: r.FirstSeen, LastSeen: r.LastSeen,
	}
	meta, err := s.d.Icons.Meta(ctx, candidateApp(r))
	if err != nil {
		return Candidate{}, herr.Wrap(err, "icon_error", "failed to resolve the icon of candidate "+r.ID, "")
	}
	// Images the pipeline resolved through /api/apps/... are served from
	// the candidate's own endpoint instead.
	if strings.HasPrefix(meta.Src, "/api/apps/") {
		meta.Src = "/api/candidates/" + candidateIconPath(r.ID) + "/icon"
	}
	c.Icon = meta
	return c, nil
}

// Candidates lists the live candidates, ordered by name (GET /api/candidates).
func (s *DiscoveryService) Candidates(ctx context.Context) ([]Candidate, error) {
	rows, err := s.d.Store.Reads().ListCandidates(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to list candidates")
	}
	out := make([]Candidate, 0, len(rows))
	for _, r := range rows {
		c, err := s.candidateView(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// RestoreCandidate moves a candidate from「发现 · 未采纳」into「发现 · 端口」or「发现 · Docker」.
func (s *DiscoveryService) RestoreCandidate(ctx context.Context, id string) (Candidate, error) {
	return s.setCandidateVisibility(ctx, id, "normal")
}

func (s *DiscoveryService) setCandidateVisibility(ctx context.Context, id, visibility string) (Candidate, error) {
	if err := s.d.Store.SetCandidateVisibility(ctx, id, visibility); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Candidate{}, candidateNotFound(id)
		}
		return Candidate{}, storeErr(err, "failed to update candidate visibility")
	}
	row, err := s.d.Store.Reads().GetCandidate(ctx, id)
	if err != nil {
		return Candidate{}, storeErr(err, "failed to read the candidate")
	}
	return s.candidateView(ctx, row)
}

// Adopt turns a candidate into a link app, with an access port. The app is
// managed=0 and never touches tailscale serve: a tailnet address comes only
// from an explicit Expose, or from an entry the user made before.
func (s *DiscoveryService) Adopt(ctx context.Context, a Actor, id string) (App, error) {
	if err := a.validate(); err != nil {
		return App{}, err
	}
	row, err := s.d.Store.Reads().GetCandidate(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return App{}, candidateNotFound(id)
	}
	if err != nil {
		return App{}, storeErr(err, "failed to read the candidate")
	}
	if row.Gone {
		return App{}, candidateNotFound(id)
	}
	if row.AppID != "" {
		if _, err := s.d.Store.GetApp(ctx, row.AppID); err == nil {
			return App{}, herr.New("candidate_adopted", "candidate "+id+" is already an app",
				`already added as app "`+row.AppID+`"`)
		}
		// The app was deleted: the service is under「已删除」, and adopting it
		// again brings that app back as it was.
		if _, err := s.d.Store.Reads().GetDeletedApp(ctx, row.AppID); err == nil {
			return restoreApp(ctx, s.d, row.AppID)
		}
	}
	now := s.d.Now().Unix()
	app := appFromCandidate(row, string(a), now)
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		aid, err := newAppID(ctx, tx.Reads, row.Name, "app-"+strconv.Itoa(row.Port))
		if err != nil {
			return err
		}
		app.ID = aid
		if err := tx.InsertApp(ctx, app); err != nil {
			return storeErr(err, "failed to save the app")
		}
		if err := saveCandidateIcon(ctx, tx, aid, row, now); err != nil {
			return err
		}
		if err := tx.SetCandidateApp(ctx, id, aid); err != nil {
			return storeErr(err, "failed to link the candidate")
		}
		// Its access port, so that phones reach the service through Hearth
		// like any other app of this machine.
		return s.d.giveAccessPort(ctx, tx, aid, app, now)
	})
	if err != nil {
		return App{}, err
	}
	return app, nil
}

func candidateNotFound(id string) error {
	return herr.New("candidate_not_found", "no candidate with id "+id,
		"call candidates_list (or hearth discover list)")
}

// Icon returns the icon image of a candidate (GET /api/candidates/{id}/icon).
func (s *DiscoveryService) Icon(ctx context.Context, id string) (IconFile, error) {
	row, err := s.d.Store.Reads().GetCandidate(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return IconFile{}, candidateNotFound(id)
	}
	if err != nil {
		return IconFile{}, storeErr(err, "failed to read the candidate")
	}
	return s.d.Icons.File(ctx, candidateApp(row), "")
}

// Scheduler cadence. A full scan probes every port, so between the scheduled
// ones the listening ports are only compared; a scan it triggers may not
// repeat more often than rescanMinGap, however much the ports flap.
const (
	rescanMinGap = time.Minute
	staleAge     = 24 * time.Hour
)

// RunScheduler scans once after first and then every. Between those it reads
// the listening ports every check and scans again when they changed since
// the last scan, at most once per rescanMinGap; each pass also purges the
// candidates that went away more than a day ago. check <= 0 turns the
// periodic read off. Errors only reach the log.
func (s *DiscoveryService) RunScheduler(ctx context.Context, first, every, check time.Duration) {
	t := time.NewTimer(first)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return
	case <-t.C:
	}
	s.scanQuietly(ctx)

	periodic := time.NewTimer(every)
	defer periodic.Stop()
	var ticks <-chan time.Time
	if check > 0 {
		tk := time.NewTicker(check)
		defer tk.Stop()
		ticks = tk.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			s.sweep(ctx)
		case <-periodic.C:
			s.scanQuietly(ctx)
			periodic.Reset(every)
		}
	}
}

func (s *DiscoveryService) scanQuietly(ctx context.Context) {
	if _, err := s.Scan(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("discovery: scan failed", "err", err.Error())
	}
}

// sweep compares the listening ports with what the last scan saw and scans
// again when they differ; it then purges the stale candidates. It reads the
// proc tables only, so it is cheap enough to run every minute.
func (s *DiscoveryService) sweep(ctx context.Context) {
	listeners, err := s.d.Discover.Listeners(ctx)
	if err != nil {
		return // no proc tables here, or they cannot be read right now
	}
	sig := portSignature(listeners, selfPortSet(s.d.SelfListen, nil), s.d.StaticPorts, s.d.proxyPorts())
	now := s.d.Now().UnixMilli()
	s.mu.Lock()
	moved := sig != s.sig && now-s.scannedAt >= rescanMinGap.Milliseconds()
	s.mu.Unlock()
	if moved {
		s.scanQuietly(ctx)
	}
	s.purgeStale(ctx, now)
}
