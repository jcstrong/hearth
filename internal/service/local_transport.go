package service

import (
	"net/http"

	"github.com/jcstrong/hearth/internal/discover"
)

// localBypassTransport clones base's *http.Transport (or http.DefaultTransport)
// and wraps its Proxy function so loopback, RFC1918 private IPs, and .ts.net
// hosts bypass HTTP_PROXY / HTTPS_PROXY (discover.LocalBypassProxy, which the
// port probes use too). Custom non-*http.Transport round trippers (such as
// test fakes) are returned unchanged.
func localBypassTransport(base *http.Client) http.RoundTripper {
	if base != nil && base.Transport != nil {
		tr, ok := base.Transport.(*http.Transport)
		if !ok {
			return base.Transport
		}
		cloned := tr.Clone()
		cloned.Proxy = discover.LocalBypassProxy(cloned.Proxy)
		return cloned
	}
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := def.Clone()
		cloned.Proxy = discover.LocalBypassProxy(cloned.Proxy)
		return cloned
	}
	return &http.Transport{Proxy: discover.LocalBypassProxy(http.ProxyFromEnvironment)}
}
