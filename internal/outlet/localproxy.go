package outlet

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// commonLocalProxyPorts lists typical local proxy ports in priority order
// (Clash/Mihomo mixed, v2rayN/Xray, V2RayA, Privoxy, generic SOCKS5, Surge).
var commonLocalProxyPorts = []int{
	7890, 7897, 7891, 7892, 7893,
	6152,
	10809, 10808,
	20171, 20172,
	8118, 1080, 1081, 1087,
}

var socksFirstPorts = map[int]bool{
	1080:  true,
	1081:  true,
	10808: true,
}

// DiscoverLocalProxies inspects Linux environment drop-in files and probes
// common loopback proxy ports when TUN is off and no HTTPS_PROXY was inherited
// by the service process. Results are deduplicated in priority order.
func DiscoverLocalProxies(ctx context.Context) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = normalizeProxyURL(raw)
		if raw == "" || seen[raw] {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}

	for _, envURL := range readProxyEnvFiles() {
		add(envURL)
	}

	type probeRes struct {
		idx int
		url string
	}
	ch := make(chan probeRes, len(commonLocalProxyPorts))
	var wg sync.WaitGroup
	for i, port := range commonLocalProxyPorts {
		wg.Add(1)
		go func(idx, p int) {
			defer wg.Done()
			if u := probeLocalProxyPort(ctx, p); u != "" {
				ch <- probeRes{idx: idx, url: u}
			}
		}(i, port)
	}
	wg.Wait()
	close(ch)

	found := make([]probeRes, 0, len(ch))
	for r := range ch {
		found = append(found, r)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].idx < found[j].idx })
	for _, r := range found {
		add(r.url)
	}
	return out
}

func normalizeProxyURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return u.String()
	default:
		return ""
	}
}

func probeLocalProxyPort(ctx context.Context, port int) string {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	d := net.Dialer{Timeout: 150 * time.Millisecond}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return ""
	}
	defer conn.Close()

	if socksFirstPorts[port] {
		_ = conn.SetDeadline(time.Now().Add(100 * time.Millisecond))
		if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err == nil {
			var reply [2]byte
			if n, err := conn.Read(reply[:]); err == nil && n == 2 && reply[0] == 0x05 {
				return fmt.Sprintf("socks5://%s", addr)
			}
		}
	}
	return fmt.Sprintf("http://%s", addr)
}

func readProxyEnvFiles() []string {
	var paths []string
	paths = append(paths, "/etc/environment")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if matches, err := filepath.Glob(filepath.Join(home, ".config", "environment.d", "*.conf")); err == nil {
			sort.Strings(matches)
			paths = append(paths, matches...)
		}
	}
	keys := []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"}
	vals := map[string]string{}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			line = strings.TrimPrefix(line, "export ")
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.Trim(strings.TrimSpace(v), `"'`)
			if v != "" {
				vals[k] = v
			}
		}
		_ = f.Close()
	}
	var out []string
	for _, k := range keys {
		if v := vals[k]; v != "" {
			out = append(out, v)
		}
	}
	return out
}
