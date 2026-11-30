package netprobe

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// writeProc fakes /proc/net with one LISTEN socket on port 5199 (0x144F).
func writeProc(t *testing.T, localAddr string) string {
	t.Helper()
	dir := t.TempDir()
	tcp := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: " + localAddr + ":144F 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1 0000000000000000 100 0 0 10 0\n" +
		"   1: 0100007F:1F90 00000000:0000 01 00000000:00000000 00:00000000 00000000  1000        0 1 0000000000000000 100 0 0 10 0\n"
	if err := os.WriteFile(filepath.Join(dir, "tcp"), []byte(tcp), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestScanProcNet(t *testing.T) {
	cases := []struct {
		addr string
		want Binding
	}{
		{"0100007F", Loopback},      // 127.0.0.1
		{"00000000", AllInterfaces}, // 0.0.0.0
	}
	for _, tc := range cases {
		dir := writeProc(t, tc.addr)
		got, found, err := scanProcNet(dir, 5199)
		if err != nil || !found || got != tc.want {
			t.Fatalf("%s: got %v found=%v err=%v", tc.addr, got, found, err)
		}
	}
	dir := writeProc(t, "0100007F")
	if _, found, _ := scanProcNet(dir, 8080); found {
		t.Fatal("port 8080 (0x1F90) is ESTABLISHED, not LISTEN; must not be found")
	}
}

func TestIPv6Wildcard(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tcp"), []byte("hdr\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tcp6 := "hdr\n   0: 00000000000000000000000000000000:144F 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 1 0 100 0 0 10 0\n"
	if err := os.WriteFile(filepath.Join(dir, "tcp6"), []byte(tcp6), 0o600); err != nil {
		t.Fatal(err)
	}
	got, found, err := scanProcNet(dir, 5199)
	if err != nil || !found || got != AllInterfaces {
		t.Fatalf("got %v found=%v err=%v", got, found, err)
	}
}

func TestProbeNotListening(t *testing.T) {
	// grab a free port, then close it so nothing listens there
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	got, err := System{ProcNet: t.TempDir()}.Probe(context.Background(), port)
	if err != nil || got != NotListening {
		t.Fatalf("got %v err=%v", got, err)
	}
}

func TestProbeListeningWithoutProc(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	got, err := System{ProcNet: t.TempDir()}.Probe(context.Background(), port)
	if err != nil || got != Unknown {
		t.Fatalf("got %v err=%v (no /proc should yield Unknown)", got, err)
	}
}
