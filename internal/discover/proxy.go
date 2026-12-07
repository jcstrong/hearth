package discover

import (
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// tailscaleCGNAT is the address range Tailscale gives its nodes.
var tailscaleCGNAT = netip.MustParsePrefix("100.64.0.0/10")

// shouldBypassProxy reports whether u targets a local, private-LAN, or Tailscale
// address that must never be sent through HTTP_PROXY / HTTPS_PROXY.
func shouldBypassProxy(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		host == "ts.net" || strings.HasSuffix(host, ".ts.net") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsUnspecified() ||
		tailscaleCGNAT.Contains(addr)
}

// LocalBypassProxy wraps fallback so that a request to a local, private-LAN,
// or Tailscale address is never sent through a proxy: those get no proxy,
// whatever the environment says. Every other address is left to fallback
// (http.ProxyFromEnvironment keeps HTTP_PROXY / HTTPS_PROXY for them).
func LocalBypassProxy(fallback func(*http.Request) (*url.URL, error)) func(*http.Request) (*url.URL, error) {
	if fallback == nil {
		fallback = http.ProxyFromEnvironment
	}
	return func(req *http.Request) (*url.URL, error) {
		if req != nil && shouldBypassProxy(req.URL) {
			return nil, nil
		}
		return fallback(req)
	}
}

// probeTransport is what a probe is sent through when its client has no
// transport of its own: the default transport, with every address of this
// machine and its tailnet kept off the proxy environment. A scan only asks
// those; sent through a proxy they would be answered by it, or not at all.
var probeTransport = newProbeTransport()

func newProbeTransport() http.RoundTripper {
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		tr := def.Clone()
		tr.Proxy = LocalBypassProxy(tr.Proxy)
		return tr
	}
	return &http.Transport{Proxy: LocalBypassProxy(http.ProxyFromEnvironment)}
}
