package service

import (
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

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

func localBypassProxy(fallback func(*http.Request) (*url.URL, error)) func(*http.Request) (*url.URL, error) {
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

// localBypassTransport clones base's *http.Transport (or http.DefaultTransport)
// and wraps its Proxy function so loopback, RFC1918 private IPs, and .ts.net
// hosts bypass HTTP_PROXY / HTTPS_PROXY. Custom non-*http.Transport round
// trippers (such as test fakes) are returned unchanged.
func localBypassTransport(base *http.Client) http.RoundTripper {
	if base != nil && base.Transport != nil {
		tr, ok := base.Transport.(*http.Transport)
		if !ok {
			return base.Transport
		}
		cloned := tr.Clone()
		cloned.Proxy = localBypassProxy(cloned.Proxy)
		return cloned
	}
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := def.Clone()
		cloned.Proxy = localBypassProxy(cloned.Proxy)
		return cloned
	}
	return &http.Transport{Proxy: localBypassProxy(http.ProxyFromEnvironment)}
}
