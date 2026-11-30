package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestResolveDefaults(t *testing.T) {
	c := Resolve(env(nil), "/home/u")
	if c.Listen != "127.0.0.1:7700" {
		t.Errorf("listen = %q", c.Listen)
	}
	if want := filepath.Join("/home/u", ".local", "share", "hearth"); c.DataDir != want {
		t.Errorf("data dir = %q, want %q", c.DataDir, want)
	}
	if c.LogLevel != "info" {
		t.Errorf("log level = %q", c.LogLevel)
	}
	if got, want := c.DBPath(), filepath.Join(c.DataDir, "hearth.db"); got != want {
		t.Errorf("db path = %q, want %q", got, want)
	}
}

func TestResolveEnvOverrides(t *testing.T) {
	c := Resolve(env(map[string]string{
		"HEARTH_LISTEN":    "127.0.0.1:9000",
		"HEARTH_DATA_DIR":  "/tmp/h",
		"HEARTH_LOG_LEVEL": "debug",
	}), "/home/u")
	if c.Listen != "127.0.0.1:9000" || c.DataDir != "/tmp/h" || c.LogLevel != "debug" {
		t.Fatalf("got %#v", c)
	}
	if c.TailscaleSocket != "" {
		t.Fatalf("without the variable the Linux default applies, got %q", c.TailscaleSocket)
	}
}

// HEARTH_TAILSCALE_SOCKET names another socket for tailscaled's LocalAPI; a
// path that is not absolute is refused, by serve's own checks and on its own.
func TestTailscaleSocket(t *testing.T) {
	c := Resolve(env(map[string]string{EnvTailscaleSocket: "/private/tmp/ts.sock"}), "/home/u")
	if c.TailscaleSocket != "/private/tmp/ts.sock" {
		t.Fatalf("socket = %q", c.TailscaleSocket)
	}
	for _, tc := range []struct {
		socket string
		code   string
	}{
		{"", ""},
		{"/private/tmp/ts.sock", ""},
		{"ts.sock", "invalid_argument"},
		{"./ts.sock", "invalid_argument"},
	} {
		cfg := Config{Listen: "127.0.0.1:7700", LogLevel: "info", TailscaleSocket: tc.socket}
		for name, err := range map[string]error{"ValidateTailscaleSocket": cfg.ValidateTailscaleSocket(), "Validate": cfg.Validate()} {
			var he *herr.Error
			if tc.code == "" {
				if err != nil {
					t.Errorf("%s: %s(%q) = %v, want nothing", tc.socket, name, tc.socket, err)
				}
			} else if !errors.As(err, &he) || he.Code != tc.code || !strings.Contains(he.Message, tc.socket) {
				t.Errorf("%s(%q) = %v, want %s naming the path", name, tc.socket, err, tc.code)
			}
		}
	}
}

func TestValidate(t *testing.T) {
	cases := []struct{ name, listen, level, code string }{
		{"ok v4", "127.0.0.1:7700", "info", ""},
		{"ok v6", "[::1]:7700", "info", ""},
		{"ok localhost", "localhost:7700", "info", ""},
		{"all interfaces", "0.0.0.0:7700", "info", ""},
		{"all interfaces v6", "[::]:7700", "info", ""},
		{"empty host", ":7700", "info", ""},
		{"lan address", "192.168.1.20:7700", "info", ""},
		{"no port", "127.0.0.1", "info", "invalid_listen"},
		{"host name", "mybox:7700", "info", ""},
		{"brackets only", "[]:7700", "info", ""},
		{"bad level", "127.0.0.1:7700", "loud", "invalid_log_level"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Config{Listen: tc.listen, LogLevel: tc.level}.Validate()
			if tc.code == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var he *herr.Error
			if !errors.As(err, &he) || he.Code != tc.code {
				t.Fatalf("err = %v, want code %s", err, tc.code)
			}
		})
	}
}

func TestLoopbackOnly(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:7700", true}, {"127.8.8.8:7700", true}, {"[::1]:7700", true}, {"localhost:7700", true}, {"LOCALHOST:7700", true},
		{"0.0.0.0:7700", false}, {"[::]:7700", false}, {":7700", false}, {"192.168.1.20:7700", false}, {"mybox:7700", false},
		{"[fd00::1]:7700", false}, {"100.100.101.102:7700", false}, {"", false}, {"garbage", false},
	}
	for _, tc := range cases {
		if got := LoopbackOnly(tc.addr); got != tc.want {
			t.Errorf("LoopbackOnly(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

func TestLoopbackHost(t *testing.T) {
	cases := []struct{ addr, want string }{
		{"127.0.0.1:7700", "127.0.0.1"}, {"[::1]:7700", "::1"}, {"localhost:7700", "127.0.0.1"},
		{"0.0.0.0:7700", "127.0.0.1"}, {"[::]:7700", "127.0.0.1"}, {":7700", "127.0.0.1"},
		{"192.168.1.20:7700", "192.168.1.20"}, {"mybox:7700", "mybox"}, {"[fd00::1]:7700", "fd00::1"},
	}
	for _, tc := range cases {
		if got := LoopbackHost(tc.addr); got != tc.want {
			t.Errorf("LoopbackHost(%q) = %q, want %q", tc.addr, got, tc.want)
		}
	}
	if got := HostOf("garbage"); got != "" {
		t.Errorf("HostOf(garbage) = %q, want empty", got)
	}
}
