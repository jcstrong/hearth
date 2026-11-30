package tailscale

import (
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
)

// ServeConfig is a read-modify-write view of tailscaled's serve config. The
// TCP and Web sections are interpreted and may be changed; AllowFunnel and
// Foreground are only read; every other top-level key is kept verbatim so
// Hearth never drops a field it does not understand.
type ServeConfig struct {
	TCP map[string]json.RawMessage `json:"-"`
	Web map[string]WebHost         `json:"-"`

	// keyTCP and keyWeb are the names the two sections had when the config
	// was read (tailscaled has written them in either case): they go back
	// under the same names, so a config never ends up with two of a section.
	keyTCP, keyWeb string
	// funnel holds the ports whose AllowFunnel entry is on. tailscaled
	// publishes those to the whole internet, so Hearth writes nothing on them.
	funnel map[int]bool
	// foregroundTCP and foregroundWeb mirror what `tailscale serve` without
	// --bg set up for as long as its process runs. They belong to that
	// process: read to stay out of its way, never changed.
	foregroundTCP map[string]bool
	foregroundWeb map[string]WebHost

	other map[string]json.RawMessage
}

// WebHost is the per-"host:port" section of the Web map.
type WebHost struct {
	Handlers map[string]Handler `json:"Handlers"`
}

// Handler is one path handler; Hearth only ever writes Proxy.
type Handler struct {
	Proxy string `json:"Proxy,omitempty"`
	Path  string `json:"Path,omitempty"`
	Text  string `json:"Text,omitempty"`
}

// ParseServeConfig decodes the raw JSON returned by GetServeConfig. A section
// that cannot be understood is left as it is rather than failing the whole
// read: the parts Hearth does understand stay correct.
func ParseServeConfig(raw []byte) (*ServeConfig, error) {
	sc := &ServeConfig{
		TCP:   map[string]json.RawMessage{},
		Web:   map[string]WebHost{},
		other: map[string]json.RawMessage{},
	}
	if len(raw) == 0 || string(raw) == "null" {
		return sc, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, fmt.Errorf("serve config: decode: %w", err)
	}
	for k, v := range top {
		switch {
		case strings.EqualFold(k, "TCP"):
			if string(v) == "null" {
				continue
			}
			if err := json.Unmarshal(v, &sc.TCP); err != nil {
				return nil, fmt.Errorf("serve config: TCP: %w", err)
			}
			sc.keyTCP = k
		case strings.EqualFold(k, "Web"):
			if string(v) == "null" {
				continue
			}
			if err := json.Unmarshal(v, &sc.Web); err != nil {
				return nil, fmt.Errorf("serve config: Web: %w", err)
			}
			sc.keyWeb = k
		case strings.EqualFold(k, "AllowFunnel"):
			sc.funnel = parseFunnel(v)
			sc.other[k] = v
		case strings.EqualFold(k, "Foreground"):
			sc.foregroundTCP, sc.foregroundWeb = parseForeground(v)
			sc.other[k] = v
		default:
			sc.other[k] = v
		}
	}
	return sc, nil
}

// parseFunnel reads the top-level AllowFunnel map: "host:port" to whether
// Funnel is on for it. Keys of an unexpected shape are ignored.
func parseFunnel(v json.RawMessage) map[int]bool {
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(v, &entries); err != nil {
		return nil
	}
	out := map[int]bool{}
	for key, val := range entries {
		_, port, err := net.SplitHostPort(key)
		if err != nil {
			continue
		}
		p, err := strconv.Atoi(port)
		if err != nil {
			continue
		}
		var cfg struct {
			AllowFunnel bool
		}
		if json.Unmarshal(val, &cfg) != nil && json.Unmarshal(val, &cfg.AllowFunnel) != nil {
			continue
		}
		if cfg.AllowFunnel {
			out[p] = true
		}
	}
	return out
}

// parseForeground reads the nested serve configs of the foreground runs.
func parseForeground(v json.RawMessage) (map[string]bool, map[string]WebHost) {
	tcp, web := map[string]bool{}, map[string]WebHost{}
	var runs map[string]json.RawMessage
	if err := json.Unmarshal(v, &runs); err != nil {
		return tcp, web
	}
	for _, run := range runs {
		var cfg map[string]json.RawMessage
		if err := json.Unmarshal(run, &cfg); err != nil {
			continue
		}
		for k, sec := range cfg {
			switch {
			case strings.EqualFold(k, "TCP"):
				var ports map[string]json.RawMessage
				if json.Unmarshal(sec, &ports) == nil {
					for p := range ports {
						tcp[p] = true
					}
				}
			case strings.EqualFold(k, "Web"):
				var hosts map[string]WebHost
				if json.Unmarshal(sec, &hosts) == nil {
					for host, wh := range hosts {
						web[host] = wh
					}
				}
			}
		}
	}
	return tcp, web
}

// Marshal encodes the config back to JSON, including untouched sections.
func (sc *ServeConfig) Marshal() ([]byte, error) {
	top := map[string]any{}
	for k, v := range sc.other {
		top[k] = v
	}
	// A section Hearth is the first to write gets the name tailscaled
	// itself uses.
	keyTCP, keyWeb := sc.keyTCP, sc.keyWeb
	if keyTCP == "" {
		keyTCP = "TCP"
	}
	if keyWeb == "" {
		keyWeb = "Web"
	}
	if len(sc.TCP) > 0 {
		top[keyTCP] = sc.TCP
	}
	if len(sc.Web) > 0 {
		top[keyWeb] = sc.Web
	}
	return json.Marshal(top)
}

// hostKey builds the Web map key tailscaled uses.
func hostKey(dnsName string, port int) string {
	return strings.TrimSuffix(dnsName, ".") + ":" + strconv.Itoa(port)
}

// HasPort reports whether remote port is served already, by anyone: a
// background entry, a foreground one, or a web handler someone left on it.
// Hearth only ever adds to a port that is free.
func (sc *ServeConfig) HasPort(port int) bool {
	key := strconv.Itoa(port)
	if _, ok := sc.TCP[key]; ok || sc.foregroundTCP[key] {
		return true
	}
	for k := range sc.Web {
		if _, p, err := net.SplitHostPort(k); err == nil && p == key {
			return true
		}
	}
	return false
}

// UsedPorts lists every served TCP port, ascending.
func (sc *ServeConfig) UsedPorts() []int {
	out := make([]int, 0, len(sc.TCP))
	for k := range sc.TCP {
		if p, err := strconv.Atoi(k); err == nil {
			out = append(out, p)
		}
	}
	sort.Ints(out)
	return out
}

// ForegroundPorts lists every port a foreground `tailscale serve` holds,
// ascending.
func (sc *ServeConfig) ForegroundPorts() []int {
	out := make([]int, 0, len(sc.foregroundTCP))
	for k := range sc.foregroundTCP {
		if p, err := strconv.Atoi(k); err == nil {
			out = append(out, p)
		}
	}
	sort.Ints(out)
	return out
}

// ProxyTarget returns the "/" proxy target for a remote port, or "" if none.
func (sc *ServeConfig) ProxyTarget(dnsName string, port int) string {
	h, ok := sc.Web[hostKey(dnsName, port)]
	if !ok {
		return ""
	}
	return h.Handlers["/"].Proxy
}

// ProxiesOnPort lists the "/" proxy targets served on port, background and
// foreground alike, whatever host name they were keyed by.
func (sc *ServeConfig) ProxiesOnPort(port int) []string {
	key := strconv.Itoa(port)
	out := []string{}
	for _, web := range []map[string]WebHost{sc.Web, sc.foregroundWeb} {
		keys := make([]string, 0, len(web))
		for k := range web {
			keys = append(keys, k)
		}
		sort.Strings(keys) // a stable answer whatever the map order is
		for _, k := range keys {
			if _, p, err := net.SplitHostPort(k); err == nil && p == key {
				if proxy := web[k].Handlers["/"].Proxy; proxy != "" {
					out = append(out, proxy)
				}
			}
		}
	}
	return out
}

// Proxies lists the "/" proxy target of every web entry, background and
// foreground alike, by the "host:port" it is served at. Where a foreground
// run serves a host and port the background config has too, its handler is
// the one that counts. A target may be "" (a text or file handler).
func (sc *ServeConfig) Proxies() map[string]string {
	out := make(map[string]string, len(sc.Web)+len(sc.foregroundWeb))
	for _, web := range []map[string]WebHost{sc.Web, sc.foregroundWeb} {
		for k, wh := range web {
			if h, ok := wh.Handlers["/"]; ok {
				out[k] = h.Proxy
			}
		}
	}
	return out
}

// FunnelAllowed reports whether Funnel may publish port to the public
// internet. The host part of the entry is not compared: a port open to the
// internet under any name is not one Hearth may put an app without login on.
func (sc *ServeConfig) FunnelAllowed(port int) bool {
	return sc.funnel[port]
}

// AddHTTPSProxy serves https://<dnsName>:<port>/ by proxying to target.
// It refuses to overwrite an existing entry on that port.
func (sc *ServeConfig) AddHTTPSProxy(dnsName string, port int, target string) error {
	if sc.HasPort(port) {
		return fmt.Errorf("remote port %d is already served", port)
	}
	sc.TCP[strconv.Itoa(port)] = json.RawMessage(`{"HTTPS":true}`)
	sc.Web[hostKey(dnsName, port)] = WebHost{Handlers: map[string]Handler{"/": {Proxy: target}}}
	return nil
}

// SetProxy points an existing "/" handler on port at another target. It
// reports false when there is no handler to change.
func (sc *ServeConfig) SetProxy(dnsName string, port int, target string) bool {
	h, ok := sc.Web[hostKey(dnsName, port)]
	if !ok {
		return false
	}
	h.Handlers["/"] = Handler{Proxy: target}
	return true
}

// RemovePort deletes the TCP entry and the Web host for port. It returns false
// if nothing was there.
func (sc *ServeConfig) RemovePort(dnsName string, port int) bool {
	_, hadTCP := sc.TCP[strconv.Itoa(port)]
	_, hadWeb := sc.Web[hostKey(dnsName, port)]
	delete(sc.TCP, strconv.Itoa(port))
	delete(sc.Web, hostKey(dnsName, port))
	return hadTCP || hadWeb
}

// URL is the public address for a served port.
func URL(dnsName string, port int) string {
	host := strings.TrimSuffix(dnsName, ".")
	if port == 443 {
		return "https://" + host + "/"
	}
	return "https://" + host + ":" + strconv.Itoa(port) + "/"
}
