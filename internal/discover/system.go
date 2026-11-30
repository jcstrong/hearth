package discover

import (
	"net"
	"os"
	"strings"
)

// procRoot is where System looks for the procfs tables.
func (s System) procRoot() string {
	if s.ProcRoot != "" {
		return s.ProcRoot
	}
	return "/proc"
}

// dockerSocketPath resolves the Docker socket path: the struct field, then
// HEARTH_DOCKER_SOCKET, then /var/run/docker.sock.
func (s System) dockerSocketPath() string {
	if s.DockerSocket != "" {
		return s.DockerSocket
	}
	if v := os.Getenv("HEARTH_DOCKER_SOCKET"); v != "" {
		return v
	}
	return "/var/run/docker.sock"
}

// lanSkip prefixes name the interfaces whose addresses are not the machine's
// own LAN address.
var lanSkip = []string{"docker", "br-", "veth", "tailscale", "lo"}

// LANIPv4 returns the first private IPv4 of an interface whose name does not
// start with a virtual prefix; "" when there is none.
func (s System) LANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, ifc := range ifaces {
		skip := false
		for _, p := range lanSkip {
			if strings.HasPrefix(ifc.Name, p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() {
				continue
			}
			return ip4.String()
		}
	}
	return ""
}
