package hoststat

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fixture is a copy of the kernel's files with a Collector reading them: a
// clock that advances five seconds a frame, a statfs that answers from
// statfsTable, the hostname box, and a Docker daemon on a unix socket.
type fixture struct {
	t      *testing.T
	root   string
	c      *Collector
	daemon *daemon
	moved  int // how many times the machine was moved on since the first frame
}

// requestLog is what the stand-in daemon was asked for.
type requestLog struct {
	mu   sync.Mutex
	uris []string
}

func (l *requestLog) add(uri string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.uris = append(l.uris, uri)
}

func (l *requestLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.uris...)
}

// daemon is a stand-in for the Docker daemon.
type daemon struct {
	sock  string
	asked *requestLog
}

// serveDocker answers every request with status and body, on a fresh unix
// socket. The socket gets a directory of its own, short enough for the
// kernel's limit on its path.
func serveDocker(t *testing.T, status int, body string) *daemon {
	t.Helper()
	dir, err := os.MkdirTemp("", "hoststat-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	d := &daemon{sock: sock, asked: &requestLog{}}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.asked.add(r.URL.RequestURI())
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return d
}

// writeFiles writes files (slash-separated paths under root) into root.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, fixtureFiles)
	writeFiles(t, root, fixtureProcs)
	for _, d := range fixtureDirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := serveDocker(t, http.StatusOK, dockerListJSON)
	c := NewCollector()
	c.Root = root
	c.DockerSocket = d.sock
	c.page = 4096 // the pages of the fixture, whatever the test machine's are
	c.hostname = func() (string, error) { return "box", nil }
	frames := 0
	c.now = func() time.Time {
		at := frameStart.Add(time.Duration(frames) * DefaultInterval)
		frames++
		return at
	}
	c.statfs = func(path string) (fsStats, error) {
		st, ok := statfsTable[path]
		if !ok {
			return fsStats{}, fmt.Errorf("no statfs fixture for %q", path)
		}
		return st, nil
	}
	return &fixture{t: t, root: root, c: c, daemon: d}
}

// asked lists what the stand-in daemon was asked for so far.
func (fx *fixture) asked() []string {
	return fx.daemon.asked.all()
}

// tick takes the next frame.
func (fx *fixture) tick() *Frame {
	fx.t.Helper()
	return fx.c.step(context.Background())
}

// second writes the files of the second tick: the processors were 60% busy,
// disks and interfaces moved, memory was taken, processes took processor time.
func (fx *fixture) second() {
	fx.t.Helper()
	writeFiles(fx.t, fx.root, fixtureTick2)
	writeFiles(fx.t, fx.root, procTick2)
}

// advance moves the machine on by another five seconds of the same 60% busy
// processors, without any disk or network traffic.
func (fx *fixture) advance() {
	fx.t.Helper()
	fx.moved++
	perCPU := strings.SplitAfter(fixtureFiles["proc/stat"], "\n")
	stat := fmt.Sprintf("cpu  %d 2148 %d %d 3120 0 1988 0 0 0\n", 74224+400*fx.moved, 29650+200*fx.moved, 4838051+400*fx.moved)
	for _, line := range perCPU[1:] {
		stat += line
	}
	writeFiles(fx.t, fx.root, map[string]string{"proc/stat": stat})
}

// later makes the machine look like the second tick and then moves it on once.
func (fx *fixture) later() {
	fx.second()
	fx.advance()
}

// mountOf returns the entry of a mount point in a frame.
func mountOf(f *Frame, mount string) *Disk {
	for i := range f.Disks.Mounts {
		if f.Disks.Mounts[i].Mount == mount {
			return &f.Disks.Mounts[i]
		}
	}
	return nil
}

// containerOf returns the entry of a container name in a frame.
func containerOf(f *Frame, name string) *Container {
	if f.Containers == nil {
		return nil
	}
	for i := range f.Containers.List {
		if f.Containers.List[i].Name == name {
			return &f.Containers.List[i]
		}
	}
	return nil
}

// wantUnavailable fails unless some entry of Unavailable is about item.
func wantUnavailable(t *testing.T, f *Frame, item string) string {
	t.Helper()
	for _, u := range f.Unavailable {
		if reason, ok := strings.CutPrefix(u, item+": "); ok {
			return reason
		}
	}
	t.Fatalf("nothing in unavailable about %q; it holds %q", item, f.Unavailable)
	return ""
}

// wantAvailable fails when Unavailable mentions item.
func wantAvailable(t *testing.T, f *Frame, item string) {
	t.Helper()
	for _, u := range f.Unavailable {
		if strings.HasPrefix(u, item+": ") {
			t.Fatalf("%s is unexpectedly unavailable: %q", item, u)
		}
	}
}
