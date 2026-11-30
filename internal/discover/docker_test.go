package discover

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// P4 GET /containers/json（M4 批次计划 §3.5）。
const p4Containers = `[
 {"Id":"a1","Names":["/jellyfin"],"Image":"jellyfin/jellyfin:latest","State":"running","Ports":[{"IP":"0.0.0.0","PrivatePort":8096,"PublicPort":8096,"Type":"tcp"},{"IP":"::","PrivatePort":8096,"PublicPort":8096,"Type":"tcp"},{"PrivatePort":1900,"Type":"udp"}],"Labels":{}},
 {"Id":"b2","Names":["/immich_server"],"Image":"ghcr.io/immich-app/immich-server:release","State":"running","Ports":[{"IP":"0.0.0.0","PrivatePort":2283,"PublicPort":2283,"Type":"tcp"}],"Labels":{"com.docker.compose.project":"immich"}},
 {"Id":"c3","Names":["/redis"],"Image":"redis:7","State":"running","Ports":[{"PrivatePort":6379,"Type":"tcp"}],"Labels":{}},
 {"Id":"d4","Names":["/admin"],"Image":"adminer:latest","State":"running","Ports":[{"IP":"127.0.0.1","PrivatePort":8080,"PublicPort":8081,"Type":"tcp"}],"Labels":{}},
 {"Id":"e5","Names":["/old"],"Image":"nginx:latest","State":"exited","Ports":[],"Labels":{}}
]`

func TestParseContainers(t *testing.T) {
	got, err := ParseContainers([]byte(p4Containers))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 { // `old` exited
		t.Fatalf("containers = %+v", got)
	}
	want := []struct {
		name  string
		image string
		ports []ContainerPort
	}{
		{"jellyfin", "jellyfin/jellyfin:latest", []ContainerPort{{Public: 8096, Bind: BindAll}}},
		{"immich_server", "ghcr.io/immich-app/immich-server:release", []ContainerPort{{Public: 2283, Bind: BindAll}}},
		{"redis", "redis:7", []ContainerPort{}},
		{"admin", "adminer:latest", []ContainerPort{{Public: 8081, Bind: BindLoopback, IP: "127.0.0.1"}}},
	}
	for i, w := range want {
		if got[i].Name != w.name || got[i].Image != w.image || len(got[i].Ports) != len(w.ports) {
			t.Fatalf("container %d = %+v, want %s/%s %v", i, got[i], w.name, w.image, w.ports)
		}
		for j := range w.ports {
			if got[i].Ports[j] != w.ports[j] {
				t.Errorf("%s port %d = %+v, want %+v", w.name, j, got[i].Ports[j], w.ports[j])
			}
		}
	}
}

func serveUnix(t *testing.T, path string, h http.Handler) *http.Server {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func TestContainersSocket(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	sock := filepath.Join(dir, "d.sock")
	serveUnix(t, sock, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(p4Containers))
	}))

	// ① a live socket answers with the running containers
	got, err := System{DockerSocket: sock}.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].Name != "jellyfin" {
		t.Fatalf("containers = %+v", got)
	}

	// ② a missing socket is ErrNoDocker
	if _, err := (System{DockerSocket: filepath.Join(dir, "nope.sock")}).Containers(ctx); err != ErrNoDocker {
		t.Fatalf("err = %v, want ErrNoDocker", err)
	}

	// ③ an unreadable socket is ErrDockerDenied (root reads through it)
	locked := filepath.Join(dir, "locked.sock")
	serveUnix(t, locked, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(p4Containers))
	}))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
	if os.Geteuid() == 0 {
		t.Skip("running as root: the mode-000 socket is still readable")
	}
	if _, err := (System{DockerSocket: locked}).Containers(ctx); err != ErrDockerDenied {
		t.Fatalf("err = %v, want ErrDockerDenied", err)
	}
}
