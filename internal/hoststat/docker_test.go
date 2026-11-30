package hoststat

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// staleSocket leaves a socket file behind that nothing listens on any more —
// what a daemon leaves when it is killed. (Closing a listener normally takes
// its file along.)
func staleSocket(t *testing.T, path string) string {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	return path
}

func TestDockerContainers(t *testing.T) {
	ctx := context.Background()
	// ① A live daemon answers with every container, by name.
	d := serveDocker(t, 200, dockerListJSON)
	list, err := dockerContainers(ctx, d.sock)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range list {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "cache,db,web,worker" {
		t.Fatalf("containers %q", names)
	}
	web := list[2]
	if web.ID != idWeb || web.Image != "nginx:1.27" || web.State != "running" || web.Status != "Up 3 days" || web.Memory != nil {
		t.Fatalf("web is %+v", web)
	}
	if uris := d.asked.all(); len(uris) != 1 || uris[0] != "/containers/json?all=1" {
		t.Fatalf("the daemon was asked for %q", uris)
	}

	// ② There is no Docker on this machine: no socket anywhere.
	_, err = dockerContainers(ctx, filepath.Join(filepath.Dir(d.sock), "nowhere.sock"))
	if !errors.Is(err, errNoDocker) {
		t.Fatalf("a missing socket: %v", err)
	}

	// ③ A socket is there but nothing listens on it any more.
	stale := filepath.Join(filepath.Dir(d.sock), "stale.sock")
	if _, err := dockerContainers(ctx, staleSocket(t, stale)); !errors.Is(err, errDockerDown) {
		t.Fatalf("a socket nobody answers on: %v", err)
	}

	// ④ The daemon refuses: the user is not in the docker group.
	denied := serveDocker(t, 403, `{"message":"permission denied"}`)
	if _, err = dockerContainers(ctx, denied.sock); !errors.Is(err, errDockerDenied) {
		t.Fatalf("HTTP 403: %v", err)
	}

	// ⑤ Any other status is an error with the number in it.
	broken := serveDocker(t, 500, "")
	if _, err = dockerContainers(ctx, broken.sock); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("HTTP 500: %v", err)
	}

	// ⑥ An answer that is not a list.
	odd := serveDocker(t, 200, `{"message":"oops"}`)
	if _, err = dockerContainers(ctx, odd.sock); err == nil {
		t.Fatal("an answer that is not a list: no error")
	}

	// ⑦ A closed socket file: no permission to use it (root reads through).
	locked := staleSocket(t, filepath.Join(filepath.Dir(d.sock), "locked.sock"))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
	_, err = dockerContainers(ctx, locked)
	if os.Geteuid() != 0 && !errors.Is(err, errDockerDenied) {
		t.Fatalf("an unreadable socket: %v", err)
	}

	// ⑧ A daemon that has nothing to show.
	empty := serveDocker(t, 200, "[]\n")
	if list, err = dockerContainers(ctx, empty.sock); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("no containers: %v, %v", list, err)
	}
}

func TestParseDockerList(t *testing.T) {
	// The first of Names is the container's own name, without the slash.
	list, err := parseDockerList([]byte(dockerListJSON))
	if err != nil {
		t.Fatal(err)
	}
	if list[2].Name != "web" || list[0].Name != "cache" || list[0].State != "exited" || list[0].Status != "Exited (0) 2 hours ago" {
		t.Fatalf("list: %+v", list)
	}
	one, err := parseDockerList([]byte(`[{"Names":["/only"],"State":"created"}]`))
	if err != nil || len(one) != 1 || one[0].Name != "only" || one[0].ID != "" || one[0].Image != "" || one[0].State != "created" {
		t.Fatalf("a container with the bare minimum: %+v, %v", one, err)
	}
	if none, err := parseDockerList([]byte(`[{"Names":[]}]`)); err != nil || len(none) != 1 || none[0].Name != "" {
		t.Fatalf("a container without a name: %+v, %v", none, err)
	}
	for _, bad := range []string{"", "null", "{}", "[", "[1]", `["x"]`} {
		if _, err := parseDockerList([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestDockerSocketPath(t *testing.T) {
	c := NewCollector()
	if p := (&Collector{DockerSocket: "/x"}).dockerSocketPath(); p != "/x" {
		t.Fatalf("explicit socket = %q", p)
	}
	// The default is where Docker's own packages put the socket.
	if DefaultDockerSocket != "/var/run/docker.sock" || c.dockerSocketPath() != DefaultDockerSocket {
		t.Fatalf("default socket = %q", c.dockerSocketPath())
	}
	t.Setenv("HEARTH_DOCKER_SOCKET", "/tmp/alt.sock")
	if p := c.dockerSocketPath(); p != "/tmp/alt.sock" {
		t.Fatalf("socket from the environment = %q", p)
	}
	if p := (&Collector{DockerSocket: "/x"}).dockerSocketPath(); p != "/x" {
		t.Fatalf("the explicit socket lost against the environment: %q", p)
	}
}
