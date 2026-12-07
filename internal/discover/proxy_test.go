package discover

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestShouldBypassProxy(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"http://127.0.0.1:8080/", true},
		{"http://[::1]:8080/", true},
		{"http://localhost:3000/", true},
		{"http://app.localhost:3000/", true},
		{"http://10.0.0.5:8080/", true},
		{"http://172.16.12.3:8080/", true},
		{"http://192.168.1.20:8500/", true},
		{"http://100.90.80.9:8080/", true},
		{"https://box.tail1.ts.net:8443/", true},
		{"https://example.com/poster.jpg", false},
		{"https://8.8.8.8/", false},
		// what a scan asks for: a service bound to a LAN address, a direct
		// Tailscale address, a page under a tailnet name
		{"http://192.168.1.20:9443/", true},
		{"http://100.64.0.1:8006/", true},
		{"https://box.tailnet-name.ts.net:8446/ui/", true},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := shouldBypassProxy(u); got != tc.want {
			t.Errorf("shouldBypassProxy(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// LocalBypassProxy gives no proxy to what is on this machine or its tailnet
// and does not even ask fallback about it; anything else is fallback's.
func TestLocalBypassProxy(t *testing.T) {
	proxy, _ := url.Parse("http://192.0.2.10:8080")
	var asked []string
	bypass := LocalBypassProxy(func(req *http.Request) (*url.URL, error) {
		asked = append(asked, req.URL.Host)
		return proxy, nil
	})
	for _, raw := range []string{"http://127.0.0.1:8006/", "http://192.168.1.20:9443/", "https://box.tailnet-name.ts.net:8443/"} {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		if got, err := bypass(req); got != nil || err != nil {
			t.Errorf("proxy for %s = %v, %v; want none", raw, got, err)
		}
	}
	if len(asked) != 0 {
		t.Errorf("fallback was asked about %q", asked)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://example.com/", nil)
	if got, _ := bypass(req); got != proxy || len(asked) != 1 {
		t.Errorf("proxy for example.com = %v, fallback asked %q; want the proxy", got, asked)
	}
	// Without a fallback the environment decides, still never for these.
	req, _ = http.NewRequest(http.MethodGet, "http://100.64.0.1:8006/", nil)
	if got, err := LocalBypassProxy(nil)(req); got != nil || err != nil {
		t.Errorf("proxy for a Tailscale address = %v, %v; want none", got, err)
	}
}

// envProbePage carries the helper process of TestProbeBypassesProxyEnv the
// address of the page it must find.
const envProbePage = "HEARTH_PROBE_PROXY_TEST_PAGE"

// TestProbeBypassesProxyEnv: nothing a probe asks for reaches the proxy the
// environment names — not a loopback page, a service bound to a LAN address,
// a direct Tailscale address or a page under a tailnet name. The proxy
// variables are read once per process, so the probes run in a helper test
// binary started with them; the proxy here answers anything, so a request that
// reached it is in seen. The helper also makes one request with the plain
// default client to a public address: it must reach the proxy, or the
// variables were not in effect and the test would prove nothing.
func TestProbeBypassesProxyEnv(t *testing.T) {
	if page := os.Getenv(envProbePage); page != "" {
		probeAsHelper(t, page)
		return
	}
	var (
		mu   sync.Mutex
		seen []string
	)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.String())
		mu.Unlock()
		if r.Method == http.MethodConnect {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`<html><head><title>via proxy</title></head></html>`))
	}))
	defer proxy.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>direct</title></head></html>`))
	}))
	defer page.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProbeBypassesProxyEnv$")
	cmd.Env = append(withoutProxyEnv(os.Environ()),
		envProbePage+"="+page.URL, "HTTP_PROXY="+proxy.URL, "HTTPS_PROXY="+proxy.URL)
	out, err := cmd.CombinedOutput()
	mu.Lock()
	defer mu.Unlock()
	if err != nil {
		t.Fatalf("the helper's probes: %v\n%s", err, out)
	}
	const control = "GET http://public.example/"
	if len(seen) != 1 || seen[0] != control {
		t.Fatalf("the proxy was asked for %q; only the control request (%s) may reach it", seen, control)
	}
}

// probeAsHelper is what the helper process does: one request through the
// plain default client, which must reach the proxy, then the probes.
func probeAsHelper(t *testing.T, page string) {
	resp, err := http.Get("http://public.example/")
	if err != nil {
		t.Fatalf("the control request did not reach the proxy: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "via proxy") {
		t.Fatalf("the control request was not answered by the proxy: %d %q", resp.StatusCode, body)
	}
	for _, raw := range []string{
		page + "/",
		"http://192.168.1.250:9443/",            // a service bound to a LAN address
		"http://100.64.0.1:8006/",               // a direct Tailscale address
		"https://box.tailnet-name.ts.net:8443/", // an entry under a tailnet name
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		p, err := (System{}).Probe(ctx, raw)
		cancel()
		if raw != page+"/" {
			continue // nothing answers there; only the proxy's point of view matters
		}
		if err != nil || p != (Probe{HTML: true, Status: 200, Title: "direct"}) {
			t.Fatalf("probe %s = %+v, %v; want the page, fetched directly", raw, p, err)
		}
	}
}

// withoutProxyEnv drops the proxy variables from env, so that the helper
// process sees only the ones the test gives it.
func withoutProxyEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY", envProbePage:
			continue
		}
		out = append(out, kv)
	}
	return out
}
