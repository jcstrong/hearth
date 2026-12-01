package service

import (
	"context"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/lanproxy"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
)

// DefaultProxyPorts is the pool of LAN access ports when Deps.ProxyPorts is
// not set. Nothing else of Hearth lives in it: the tailnet pool is 8443–8499,
// static hosting 17800–17899.
var DefaultProxyPorts = [2]int{8500, 8599}

const lanPortsHint = "unpublish an app you no longer use (hearth app unpublish <id>)"

// LAN access. An app Hearth publishes is bound to loopback, which a phone
// cannot reach. So every app that runs on this machine also gets a port of
// Hearth's own, as far open as Hearth itself, that forwards to the app. The
// ports are recorded as kind "lan-proxy" in the exposures table so they stay
// the same across restarts.

// isLocalHost reports whether host names this machine: a loopback address,
// the address of one of its network cards, or its own name.
func (d Deps) isLocalHost(host string) bool {
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() {
			return true
		}
		for _, a := range d.localAddresses() {
			if ip.Equal(a) {
				return true
			}
		}
		return false
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if name == "localhost" {
		return true
	}
	for _, n := range d.localNames() {
		if name == n {
			return true
		}
	}
	return false
}

// localAddresses lists the addresses of every network card, Tailscale and
// container bridges included: a service bound to any of them runs here.
func (d Deps) localAddresses() []net.IP {
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	out := make([]net.IP, 0, len(ifaces))
	for _, a := range ifaces {
		if ipnet, ok := a.(*net.IPNet); ok {
			out = append(out, ipnet.IP)
		}
	}
	return out
}

// localNames lists this machine's own names in lower case: its host name and,
// when it is qualified, the short form too ("box" for "box.lan").
func (d Deps) localNames() []string {
	host := strings.ToLower(strings.TrimSuffix(d.hostname(), "."))
	if host == "" {
		return nil
	}
	names := []string{host}
	if short, _, found := strings.Cut(host, "."); found {
		names = append(names, short)
	}
	return names
}

// localOrigin is where raw lives on this machine, as an origin without a path
// ("http://192.168.1.10:8096"), when raw is an http address of this machine.
// Only http: a service with a certificate of its own is not something Hearth
// can forward to.
func (d Deps) localOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" || u.User != nil {
		return "", false
	}
	if !d.isLocalHost(u.Hostname()) {
		return "", false
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	return "http://" + net.JoinHostPort(u.Hostname(), port), true
}

// isHearthPort reports whether port is one Hearth itself answers on: its own
// listen port, a static hosting port or an access port. Forwarding to one of
// those from an access port would only loop.
func (d Deps) isHearthPort(port int) bool {
	if port == selfPortOf(d.SelfListen) {
		return true
	}
	return inRange(port, d.StaticPorts) || inRange(port, d.proxyPorts())
}

func inRange(port int, r [2]int) bool {
	return r[0] != 0 && port >= r[0] && port <= r[1]
}

func (d Deps) proxyPorts() [2]int {
	if d.ProxyPorts == [2]int{} {
		return DefaultProxyPorts
	}
	return d.ProxyPorts
}

// isLoopbackOrigin reports whether raw's host is a loopback address.
func isLoopbackOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// localLinkOrigin returns the origin on this machine a link app points to,
// or "" when the link points elsewhere or at a Hearth port.
func (d Deps) localLinkOrigin(a App) string {
	if origin, ok := d.linkOrigin(a.LocalURL); ok {
		return origin
	}
	// Links older than the local-address rule kept only their address. One
	// that names this machine is the same thing as a recorded local one.
	if a.LocalURL == "" {
		if origin, ok := d.linkOrigin(a.URL); ok {
			return origin
		}
	}
	return ""
}

// lanTarget is the address an app's access port forwards to, "" for apps with
// nothing on this machine to forward to (official apps, links elsewhere, or
// links already reachable directly on a non-loopback LAN/Tailscale IP).
func (d Deps) lanTarget(a App) string {
	switch appKind(a) {
	case "service", "static":
		if origin, ok := d.localOrigin(a.LocalURL); ok {
			return origin
		}
		if a.Port > 0 {
			return "http://127.0.0.1:" + strconv.Itoa(a.Port)
		}
	case "link":
		if origin := d.localLinkOrigin(a); origin != "" && isLoopbackOrigin(origin) {
			return origin
		}
	}
	return ""
}

// linkOrigin is localOrigin for a link's address, refusing Hearth's own ports.
func (d Deps) linkOrigin(raw string) (string, bool) {
	origin, ok := d.localOrigin(raw)
	if !ok {
		return "", false
	}
	u, _ := url.Parse(origin)
	if p := selfPortOf(u.Host); p == 0 || d.isHearthPort(p) {
		return "", false
	}
	return origin, true
}

// linkLocalURL is the local_url a link carries for its address: an http
// address of this machine, "" for any other. ok is false for a discovered
// link, whose url may be the tailnet address: it keeps what the candidate
// gave it.
func (d Deps) linkLocalURL(a App) (localURL string, ok bool) {
	if a.Source == "discovered" {
		return "", false
	}
	if origin, found := d.linkOrigin(a.URL); found {
		return origin + "/", true
	}
	return "", true
}

// lanExposure is the access port row of an app.
func lanExposure(appID string, port int, target string, now int64) *store.Exposure {
	// url repeats the target: the address a device uses depends on which name
	// it reaches this machine by, which only that device knows.
	return &store.Exposure{
		ID: "lan:" + strconv.Itoa(port), AppID: appID, Kind: store.KindLanProxy,
		RemotePort: port, Target: target, URL: target, Managed: true, CreatedAt: now,
	}
}

// newLanExposure picks the access port of an app that is being created, next
// to the rows its creation writes.
func (d Deps) newLanExposure(ctx context.Context, appID, target string, now int64, rows []store.Exposure) (*store.Exposure, error) {
	taken := make(map[int]bool, len(rows))
	for _, r := range rows {
		taken[r.RemotePort] = true
	}
	port, err := d.pickLanPort(ctx, taken)
	if err != nil {
		return nil, err
	}
	return lanExposure(appID, port, target, now), nil
}

// remoteTarget is the address an app's tailscale serve entry forwards to:
// where the app lives on this machine, which for a link is not always
// loopback.
func (d Deps) remoteTarget(a App) string {
	if appKind(a) == "link" {
		if t := d.localLinkOrigin(a); t != "" {
			return t
		}
	}
	if t := d.lanTarget(a); t != "" {
		return t
	}
	return "http://127.0.0.1:" + strconv.Itoa(a.Port)
}

// appLocalPort is the port an app's service answers on, on this machine: a
// published app's own port, or the one in a link's local address. 0 when the
// app has nothing on this machine (links elsewhere).
func (d Deps) appLocalPort(a App) int {
	if appKind(a) == "link" {
		return targetPort(d.localLinkOrigin(a))
	}
	return a.Port
}

// pickLanPort returns the lowest access port that no app holds and nothing
// listens on. taken is read on the pool's single connection, so it is passed
// in instead of looked up again.
func (d Deps) pickLanPort(ctx context.Context, taken map[int]bool) (int, error) {
	pool := d.proxyPorts()
	for p := pool[0]; p <= pool[1]; p++ {
		if taken[p] {
			continue
		}
		b, err := d.Prober.Probe(ctx, p)
		if err != nil {
			return 0, herr.Wrap(err, "probe_failed", "could not inspect access port "+strconv.Itoa(p), "")
		}
		if b == netprobe.NotListening {
			return p, nil
		}
	}
	return 0, herr.New("lan_ports_exhausted",
		"access ports "+strconv.Itoa(pool[0])+"–"+strconv.Itoa(pool[1])+" are all taken", lanPortsHint)
}

// lanState is what the access ports look like after ensureLan.
type lanState struct {
	targets []store.Exposure // the live rows whose app still has something to forward to, lowest port first
}

// ensureLan gives every app that runs on this machine, and has no access port
// yet, the lowest free one. It also keeps the rows in step with their apps: a
// link whose address changed is forwarded to the new one, and an app with
// nothing left to forward to loses its port. Apps created through Publish,
// AddLink and Adopt get their port as they are created; this is for apps that
// predate the ports, and for edits made since.
func (d Deps) ensureLan(ctx context.Context) (*lanState, error) {
	apps, err := d.Store.ListApps(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to list apps")
	}
	rows, err := d.Store.LiveLanProxies(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to list access ports")
	}
	live := make(map[string]bool, len(apps))
	for _, a := range apps {
		live[a.ID] = true
	}
	byApp := make(map[string]store.Exposure, len(rows))
	taken := make(map[int]bool, len(rows))
	for _, r := range rows {
		if !live[r.AppID] {
			// An app is gone and its port did not go with it: freed here, so
			// one such row never keeps a port of the pool closed.
			if err := d.Store.DeleteLanProxy(ctx, r.AppID); err != nil {
				return nil, storeErr(err, "failed to drop an access port")
			}
			continue
		}
		byApp[r.AppID] = r
		taken[r.RemotePort] = true
	}
	stamp := d.Now().Unix()
	for _, a := range apps {
		row, has := byApp[a.ID]
		target := d.lanTarget(a)
		switch {
		case target == "":
			if has {
				if err := d.Store.DeleteLanProxy(ctx, a.ID); err != nil {
					return nil, storeErr(err, "failed to drop an access port")
				}
				delete(byApp, a.ID)
			}
			continue
		case !has:
			port, err := d.pickLanPort(ctx, taken)
			if err != nil {
				return nil, err
			}
			row = *lanExposure(a.ID, port, target, stamp)
			if err := d.Store.InsertExposure(ctx, row); err != nil {
				return nil, storeErr(err, "failed to save the access port")
			}
			taken[port], byApp[a.ID] = true, row
			// A link that only kept its address now records where it lives on
			// this machine, so that「暴露」works for it like for a new one.
			if appKind(a) == "link" && a.LocalURL == "" {
				if err := d.Store.SetAppLocalURL(ctx, a.ID, target+"/", stamp); err != nil {
					return nil, storeErr(err, "failed to record the local address")
				}
			}
		case row.Target != target:
			if err := d.Store.SetLanProxyTarget(ctx, a.ID, target); err != nil {
				return nil, storeErr(err, "failed to move an access port")
			}
			row.Target = target
			byApp[a.ID] = row
		}
	}
	out := make([]store.Exposure, 0, len(byApp))
	for _, r := range byApp {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RemotePort < out[j].RemotePort })
	return &lanState{targets: out}, nil
}

// LanTargets lists what the access ports forward to, lowest port first: what
// the lanproxy manager keeps listeners in step with.
func (s *AppService) LanTargets(ctx context.Context) ([]lanproxy.Target, error) {
	st, err := s.d.ensureLan(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]lanproxy.Target, 0, len(st.targets))
	for _, r := range st.targets {
		out = append(out, lanproxy.Target{AppID: r.AppID, Port: r.RemotePort, Target: r.Target})
	}
	return out, nil
}

// appLanURL is where a tap on one of an app's notifications opens it from
// the LAN ("http://192.168.1.10:8501/", the page at path when it is not the
// service's root): "" when the app has no access port, or Hearth is not
// reachable from the LAN.
func (d Deps) appLanURL(ctx context.Context, appID, path string) string {
	port, err := d.Store.LanPort(ctx, appID)
	if err != nil || port == 0 || !d.addresses(ctx).LanReachable {
		return ""
	}
	return withPath(d.lanURL(ctx, port), path)
}

// Addresses says how Hearth is reached.
type Addresses struct {
	// Listen is the address serve was started with, "0.0.0.0:7700" included.
	Listen string `json:"listen"`
	// Host is host:port for this machine's own scripts; a wildcard listen is
	// narrowed to loopback, because 0.0.0.0 is not an address to call.
	Host string `json:"host"`
	// LanReachable is false while Hearth listens on loopback only.
	LanReachable bool `json:"lan_reachable"`
	// LanAddresses are full addresses for devices on the LAN, best first:
	// the one Hearth is bound to, or else the machine's LAN address and
	// then its name. While loopback-only these are what it would have.
	LanAddresses []string `json:"lan_addresses"`
}

// Base is where an app's scripts post notifications: the LAN address when
// Hearth can be reached from there, else the one for this machine.
func (a Addresses) Base() string {
	if a.LanReachable && len(a.LanAddresses) > 0 {
		return strings.TrimRight(a.LanAddresses[0], "/")
	}
	return "http://" + a.Host
}

// AddressesOf works Addresses out from a listen address. lanIPv4 is the
// machine's address on its LAN ("" when it has none) and hostname its name;
// either may be nil where it cannot be looked up.
func AddressesOf(listen string, lanIPv4, hostname func() string) Addresses {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		host, port = "127.0.0.1", "7700"
	}
	a := Addresses{Listen: net.JoinHostPort(host, port), LanAddresses: []string{}}
	a.Host = net.JoinHostPort(config.LoopbackHost(listen), port)
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) && !config.LoopbackOnly(listen) {
		// Bound to one address of this machine: that is the only one to hand out.
		a.LanReachable = true
		a.LanAddresses = append(a.LanAddresses, "http://"+a.Listen+"/")
		return a
	}
	a.LanReachable = !config.LoopbackOnly(listen)
	if lanIPv4 != nil {
		if ip := lanIPv4(); ip != "" {
			a.LanAddresses = append(a.LanAddresses, "http://"+net.JoinHostPort(ip, port)+"/")
		}
	}
	if hostname != nil {
		if name := hostname(); name != "" {
			a.LanAddresses = append(a.LanAddresses, "http://"+net.JoinHostPort(name, port)+"/")
		}
	}
	return a
}

// Reach is AddressesOf for the listen address hearth serve recorded when it
// started, else the configured one. Exported for the agent docs.
func Reach(ctx context.Context, st *store.Store, configured string, lanIPv4, hostname func() string) Addresses {
	return AddressesOf(strings.TrimPrefix(NotifyBase(ctx, st, configured), "http://"), lanIPv4, hostname)
}

// addresses is Addresses for the serve this process knows about: the address
// the running one recorded when it started, else the configured one.
func (d Deps) addresses(ctx context.Context) Addresses {
	return Reach(ctx, d.Store, d.NotifyBase, d.lanIPv4, d.hostname)
}

// selfListen is the address Hearth's server listens on: the one `hearth serve`
// recorded when it started, else the configured one.
func (d Deps) selfListen(ctx context.Context) string {
	if d.Store != nil {
		if listen, ok, err := d.Store.GetSetting(ctx, SettingServerListen); err == nil && ok && listen != "" {
			return listen
		}
	}
	return d.SelfListen
}

func (d Deps) lanIPv4() string {
	if d.LANIPv4 != nil {
		return d.LANIPv4()
	}
	if d.Discover != nil {
		return d.Discover.LANIPv4()
	}
	return ""
}

func (d Deps) hostname() string {
	if d.Hostname != nil {
		return d.Hostname()
	}
	host, _ := os.Hostname()
	return host
}
