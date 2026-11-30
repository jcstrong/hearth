// Package netprobe answers one question for publish: is something listening on
// this port, and is it bound only to loopback? On Linux it reads /proc/net/tcp;
// elsewhere it can only confirm that a loopback connection succeeds.
package netprobe

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Binding describes how a local TCP port is listened on.
type Binding int

const (
	// NotListening means no listener answered on loopback.
	NotListening Binding = iota
	// Loopback means the listener is bound to 127.0.0.1 / ::1 only (or the
	// platform cannot tell; see Unknown).
	Loopback
	// AllInterfaces means a listener is bound to 0.0.0.0 or [::], which would
	// collide with tailscale serve on the same port and expose it to the LAN.
	AllInterfaces
	// Unknown means a loopback connection worked but the bind address could
	// not be determined (non-Linux).
	Unknown
)

func (b Binding) String() string {
	switch b {
	case NotListening:
		return "not-listening"
	case Loopback:
		return "loopback"
	case AllInterfaces:
		return "all-interfaces"
	default:
		return "unknown"
	}
}

// Prober inspects local ports.
type Prober interface {
	Probe(ctx context.Context, port int) (Binding, error)
}

// System is the real prober.
type System struct {
	// ProcNet overrides the /proc/net directory (tests).
	ProcNet string
}

// Probe dials loopback, then consults /proc/net/tcp{,6} when available.
func (p System) Probe(ctx context.Context, port int) (Binding, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return NotListening, nil
	}
	_ = conn.Close()

	dir := p.ProcNet
	if dir == "" {
		dir = "/proc/net"
	}
	b, found, err := scanProcNet(dir, port)
	if err != nil {
		// /proc missing (macOS) or unreadable: we still know it answers.
		return Unknown, nil
	}
	if !found {
		return Unknown, nil
	}
	return b, nil
}

// scanProcNet reports how port is listened on according to /proc/net/tcp and
// tcp6. found is false when no LISTEN socket on that port appears at all.
func scanProcNet(dir string, port int) (Binding, bool, error) {
	wantHex := fmt.Sprintf("%04X", port)
	found := false
	all := false
	for _, name := range []string{"tcp", "tcp6"} {
		f, err := os.Open(dir + "/" + name)
		if err != nil {
			if name == "tcp" {
				return Unknown, false, err
			}
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Scan() // header
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 4 || fields[3] != "0A" { // 0A = LISTEN
				continue
			}
			addr, hex, ok := strings.Cut(fields[1], ":")
			if !ok || hex != wantHex {
				continue
			}
			found = true
			if isWildcard(addr) {
				all = true
			}
		}
		_ = f.Close()
	}
	if !found {
		return Unknown, false, nil
	}
	if all {
		return AllInterfaces, true, nil
	}
	return Loopback, true, nil
}

// isWildcard matches 0.0.0.0 ("00000000") and :: (32 zeros).
func isWildcard(hexAddr string) bool {
	return strings.Trim(hexAddr, "0") == ""
}
