// Package discover reads what web services run on this machine: listening
// ports from /proc, the process names behind them, Docker containers and a
// lightweight HTTP probe. The Source interface lets tests substitute all of it.
//
// System is the real implementation; the pure functions (ParseProcNet,
// MergeListens, ParseContainers, IsHTML, ParseTitle, Fingerprint) carry the
// rules that matter and are covered by fixtures (M4 批次计划 §3.5).
package discover

import (
	"context"
	"errors"
	"net/http"
)

// Bind says which interfaces a port listens on.
type Bind string

// Bind values.
const (
	BindLoopback Bind = "loopback"
	BindAll      Bind = "all"
	BindIP       Bind = "ip"
)

// Listen is one listening port. IPv4 addresses are dotted, IPv6 uses
// netip.Addr.String().
type Listen struct {
	Port   int
	Bind   Bind
	IP     string // only when Bind == BindIP
	Inodes []uint64
	// Loopback says a socket also listens on 127.0.0.1 / ::1 for this port. It
	// survives a merge into a wider Bind: tailscale serve binds the same port
	// on the tailnet address, and without this mark the service behind the
	// loopback socket would never be probed.
	Loopback bool
}

// OnLoopback reports whether some socket of this port listens on the loopback
// address, whether or not the port is also bound wider.
func (l Listen) OnLoopback() bool { return l.Bind == BindLoopback || l.Loopback }

// Proc is the process behind a listening socket: Name is comm (at most 15
// chars), Exe is the /proc/<pid>/exe link target with any " (deleted)" suffix
// stripped. Exe is the precise identity used to recognize Hearth itself.
type Proc struct {
	Name string
	Exe  string
}

// SelfPorts returns the ports whose listener belongs to a process running the
// selfExe binary. Discovery and diagnostics use it to keep Hearth off its own
// candidate list and to recognize serve entries pointing at itself, no matter
// which process (cli, mcp, serve) does the looking.
func SelfPorts(ls []Listen, procs map[uint64]Proc, selfExe string) map[int]bool {
	out := map[int]bool{}
	if selfExe == "" {
		return out
	}
	for _, l := range ls {
		for _, ino := range l.Inodes {
			if p, ok := procs[ino]; ok && p.Exe == selfExe {
				out[l.Port] = true
				break
			}
		}
	}
	return out
}

// ContainerPort is one published port of a Docker container.
type ContainerPort struct {
	Public int
	Bind   Bind
	IP     string
}

// Container is a running Docker container. Name has no leading "/".
type Container struct {
	Name  string
	Image string
	Ports []ContainerPort
}

// Probe is the outcome of an HTTP probe against a port.
type Probe struct {
	HTML   bool
	Status int
	Title  string
	Hint   string
	// Path is the path that answered with the page, "/" or "" for the port's
	// root. A scan sets it when the page was found under one of SubPaths; the
	// path then belongs to every address the service is given.
	Path string
}

// Errors of a Source.
var (
	ErrNoProc       = errors.New("discover: /proc/net/tcp is not readable")
	ErrNoDocker     = errors.New("discover: docker socket not found")
	ErrDockerDenied = errors.New("discover: permission denied on docker socket")
	ErrUnavailable  = errors.New("discover: not implemented")
)

// Source is the machine introspection the discovery service needs.
type Source interface {
	// Listeners returns listening TCP ports, v4/v6 already merged; ErrNoProc
	// when /proc is not readable.
	Listeners(ctx context.Context) ([]Listen, error)
	// Processes maps socket inode → the process holding it open.
	Processes(ctx context.Context) (map[uint64]Proc, error)
	// Containers returns running containers; ErrNoDocker / ErrDockerDenied.
	Containers(ctx context.Context) ([]Container, error)
	// Probe fetches rawURL and reports whether it looks like a web page.
	Probe(ctx context.Context, rawURL string) (Probe, error)
	// LANIPv4 returns a private IPv4 of a physical interface, "" when none.
	LANIPv4() string
}

// System is the real machine implementation.
type System struct {
	ProcRoot     string       // "" → "/proc"
	DockerSocket string       // "" → HEARTH_DOCKER_SOCKET, else /var/run/docker.sock
	Client       *http.Client // probe client; nil → 2s timeout, redirects handled in Probe
}

// interface guard: System must always satisfy Source.
var _ Source = System{}
