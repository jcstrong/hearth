package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

func TestDNDKeepsSeveralWindows(t *testing.T) {
	dir := t.TempDir()
	// The older spelling still works, as one window that replaces the list.
	if out, err := run(t, "dnd", "set", "--start", "23:00", "--end", "06:15", "--data-dir", dir); err != nil || !strings.Contains(out, "on, 23:00–06:15") {
		t.Fatalf("set one window = %q err=%v", out, err)
	}
	if out, err := run(t, "dnd", "set", "--window", "00:30-07:30", "--window", "23:00-06:00", "--data-dir", dir); err != nil || !strings.Contains(out, "on, 00:30–07:30 · 23:00–06:00") {
		t.Fatalf("set two windows = %q err=%v", out, err)
	}
	if out, err := run(t, "dnd", "show", "--data-dir", dir); err != nil || out != "quiet hours: on, 00:30–07:30 · 23:00–06:00 (machine local time)\n" {
		t.Fatalf("show = %q err=%v", out, err)
	}
	out, err := run(t, "dnd", "show", "--json", "--data-dir", dir)
	var d service.DND
	if err != nil || json.Unmarshal([]byte(out), &d) != nil || !d.Enabled || len(d.Windows) != 2 ||
		d.Windows[0] != (service.DNDWindow{Start: "00:30", End: "07:30"}) || d.Windows[1] != (service.DNDWindow{Start: "23:00", End: "06:00"}) || d.Silenced != 0 {
		t.Fatalf("show --json = %q err=%v", out, err)
	}
	if out, err = run(t, "dnd", "off", "--data-dir", dir); err != nil || out != "quiet hours: off, 00:30–07:30 · 23:00–06:00 (machine local time)\n" {
		t.Fatalf("off = %q err=%v", out, err)
	}
	// The times are stored in one spelling, whatever was typed.
	if out, err = run(t, "dnd", "set", "--window", "7:30-8:00", "--data-dir", dir); err != nil || !strings.Contains(out, "on, 07:30–08:00") {
		t.Fatalf("set a time spelled shortly = %q err=%v", out, err)
	}
	for _, tc := range []struct {
		name string
		args []string
		code string
	}{
		{"two the same", []string{"set", "--window", "23:00-06:00", "--window", "23:00-06:00"}, "invalid_argument"},
		{"not HH:MM-HH:MM", []string{"set", "--window", "9:30"}, "invalid_argument"},
		{"both spellings", []string{"set", "--window", "00:30-07:30", "--start", "01:00", "--end", "02:00"}, "invalid_argument"},
		{"nothing", []string{"set"}, "invalid_argument"},
		{"a time that is not HH:MM", []string{"set", "--window", "00:30-25:00"}, "invalid_argument"},
	} {
		if _, err := run(t, append([]string{"dnd"}, append(tc.args, "--data-dir", dir)...)...); errCode(err) != tc.code {
			t.Errorf("%s: err = %v, want %s", tc.name, err, tc.code)
		}
	}
	// What waits for the summary is a second line.
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := st.InsertNotification(context.Background(), store.Notification{
			Title: "x", RequestedLevel: "active", Level: "passive", DNDApplied: true, Ingress: "api", CreatedAt: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()
	if out, err := run(t, "dnd", "show", "--data-dir", dir); err != nil ||
		out != "quiet hours: on, 07:30–08:00 (machine local time)\n2 notifications silenced so far; the summary goes out once the window ends\n" {
		t.Fatalf("show with two silenced = %q err=%v", out, err)
	}
}

func TestBarkTestNamesOneDevice(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "bark", "test", "watch", "--data-dir", dir); errCode(err) != "not_found" {
		t.Fatalf("a device there is not: err = %v, want not_found", err)
	}
	if _, err := run(t, "bark", "test", "watch", "phone", "--data-dir", dir); err == nil {
		t.Fatal("two devices were accepted")
	}
}

func TestAppUnexposeRefusesWhatIsNotThere(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "unexpose", "nope", "--data-dir", dir); errCode(err) != "app_not_found" {
		t.Fatalf("err = %v, want app_not_found", err)
	}
}

// fakeLocalAPI is a tailscaled on a unix socket of its own: it answers the
// status and keeps a serve config. It gives back the socket's path.
func fakeLocalAPI(t *testing.T) string {
	t.Helper()
	// Short, as a unix socket's path has to be: the test's own directory is too long.
	dir, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	serve := "{}"
	etag := 1
	ln, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/localapi/v0/status":
			_, _ = w.Write([]byte(`{"BackendState":"Running","CertDomains":["box.tailnet-name.ts.net"],"Self":{"DNSName":"box.tailnet-name.ts.net."}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/localapi/v0/serve-config":
			w.Header().Set("Etag", fmt.Sprint(etag))
			_, _ = w.Write([]byte(serve))
		case r.Method == http.MethodPost && r.URL.Path == "/localapi/v0/serve-config" && r.Header.Get("If-Match") == fmt.Sprint(etag):
			body := make([]byte, r.ContentLength)
			if _, err := r.Body.Read(body); err != nil && err.Error() != "EOF" {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			serve, etag = string(body), etag+1
			w.WriteHeader(http.StatusOK)
		default:
			http.Error(w, "not the local api", http.StatusForbidden)
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return filepath.Join(dir, "s.sock")
}

// --tailscale-socket, or HEARTH_TAILSCALE_SOCKET, points every command at a
// tailscaled that listens somewhere else than the default.
func TestTailscaleSocketFlagPointsHearthAtAnotherSocket(t *testing.T) {
	socket := fakeLocalAPI(t)
	dir := t.TempDir()
	// A link to a service of this machine, which is what can be exposed.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	if _, err := run(t, "app", "add", "--name", "demo", "--url", fmt.Sprintf("http://127.0.0.1:%d/", port), "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("exposed demo  https://box.tailnet-name.ts.net:%d/\n", port)
	if out, err := run(t, "app", "expose", "demo", "--tailscale-socket", socket, "--data-dir", dir); err != nil || out != want {
		t.Fatalf("expose through the flag = %q err=%v, want %q", out, err, want)
	}
	if out, err := run(t, "app", "unexpose", "demo", "--tailscale-socket", socket, "--data-dir", dir); err != nil || out != "unexposed demo (demo)\n" {
		t.Fatalf("unexpose through the flag = %q err=%v", out, err)
	}
	// The environment says the same thing.
	t.Setenv("HEARTH_TAILSCALE_SOCKET", socket)
	if out, err := run(t, "app", "expose", "demo", "--data-dir", dir); err != nil || out != want {
		t.Fatalf("expose through the environment = %q err=%v", out, err)
	}
	// A path that is not absolute is refused before anything is opened.
	_, err = run(t, "app", "expose", "demo", "--tailscale-socket", "relative.sock", "--data-dir", dir)
	if errCode(err) != "invalid_argument" || !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("a relative socket path: err = %v, want invalid_argument about the absolute path", err)
	}
	// The flag wins over the environment.
	t.Setenv("HEARTH_TAILSCALE_SOCKET", "/nowhere/tailscaled.sock")
	if out, err := run(t, "app", "expose", "demo", "--tailscale-socket", socket, "--data-dir", dir); err != nil || out != want {
		t.Fatalf("the flag does not win over the environment: %q err=%v", out, err)
	}
}
