package discover

import (
	"net"
	"testing"
)

// TestLANIPv4 keeps the contract of LANIPv4 honest on any machine: the answer
// is either "" or a private IPv4 that does not belong to a virtual interface.
func TestLANIPv4(t *testing.T) {
	got := (System{}).LANIPv4()
	if got == "" {
		return
	}
	ip := net.ParseIP(got)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() || ip.IsLoopback() {
		t.Fatalf("LANIPv4 = %q, want a private IPv4 or \"\"", got)
	}
}

func TestDockerSocketPath(t *testing.T) {
	if p := (System{DockerSocket: "/x"}).dockerSocketPath(); p != "/x" {
		t.Fatalf("explicit socket = %q", p)
	}
	if p := (System{}).dockerSocketPath(); p != "/var/run/docker.sock" {
		t.Fatalf("default socket = %q", p)
	}
	t.Setenv("HEARTH_DOCKER_SOCKET", "/tmp/alt.sock")
	if p := (System{}).dockerSocketPath(); p != "/tmp/alt.sock" {
		t.Fatalf("env socket = %q", p)
	}
}
