// Package config resolves runtime settings: defaults, then HEARTH_* environment
// variables. Command-line flags are applied by the caller on top of the result.
package config

import (
	"log/slog"
	"net"
	"path/filepath"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
)

const (
	DefaultListen   = "127.0.0.1:7700"
	DefaultLogLevel = "info"
	// EnvTailscaleSocket says where tailscaled's LocalAPI socket is on a
	// machine that has it somewhere else than the Linux default.
	EnvTailscaleSocket = "HEARTH_TAILSCALE_SOCKET"
)

// Config holds the M0 settings.
type Config struct {
	Listen   string
	DataDir  string
	LogLevel string
	// TailscaleSocket is where tailscaled's LocalAPI listens; "" means the
	// default of Linux, where Hearth is installed as a service.
	TailscaleSocket string
}

// Resolve applies defaults and then HEARTH_LISTEN, HEARTH_DATA_DIR,
// HEARTH_LOG_LEVEL and HEARTH_TAILSCALE_SOCKET.
func Resolve(getenv func(string) string, home string) Config {
	if home == "" {
		home = "."
	}
	c := Config{
		Listen:   DefaultListen,
		DataDir:  filepath.Join(home, ".local", "share", "hearth"),
		LogLevel: DefaultLogLevel,
	}
	if v := getenv("HEARTH_LISTEN"); v != "" {
		c.Listen = v
	}
	if v := getenv("HEARTH_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if v := getenv("HEARTH_LOG_LEVEL"); v != "" {
		c.LogLevel = v
	}
	if v := getenv(EnvTailscaleSocket); v != "" {
		c.TailscaleSocket = v
	}
	return c
}

// DBPath is the SQLite file inside the data directory.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "hearth.db") }

// ValidateTailscaleSocket refuses a socket path that is not absolute: it
// would be looked up from the working directory, and the failure would read
// as Tailscale not being installed.
func (c Config) ValidateTailscaleSocket() error {
	if c.TailscaleSocket != "" && !filepath.IsAbs(c.TailscaleSocket) {
		return herr.New("invalid_argument", "the tailscale socket must be an absolute path, got "+c.TailscaleSocket,
			"pass --tailscale-socket /path/to/tailscaled.sock, or set "+EnvTailscaleSocket)
	}
	return nil
}

// SlogLevel maps the textual level to slog; unknown values fall back to info.
func (c Config) SlogLevel() slog.Level {
	switch strings.ToLower(c.LogLevel) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Validate rejects unknown log levels and a listen address that is not host:port.
// A non-loopback address is accepted: Hearth has no authentication, so the
// caller warns about it (LoopbackOnly), but does not second-guess the user.
func (c Config) Validate() error {
	switch strings.ToLower(c.LogLevel) {
	case "debug", "info", "warn", "error":
	default:
		return herr.New("invalid_log_level", "unknown log level "+c.LogLevel, "use one of: debug, info, warn, error")
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return herr.Wrap(err, "invalid_listen", "listen address must look like host:port", "example: 127.0.0.1:7700")
	}
	return c.ValidateTailscaleSocket()
}

// LoopbackOnly reports whether only this machine can reach a server on addr
// (host:port). False for every other address, the unspecified ones included:
// such a server is reachable from the LAN and, with no authentication, must
// never be exposed to the public internet.
func LoopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && isLoopback(host)
}

// HostOf returns the host part of a host:port address, "" when addr is
// malformed or names no host (":7700", every interface).
func HostOf(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return host
}

// LoopbackHost is the address this machine's own server is reached at when it
// listens on addr: the given host unless it names no single one (0.0.0.0, [::],
// ":port", localhost), in which case 127.0.0.1 works. A server bound to one
// network card is not reachable through 127.0.0.1, hence its own address.
func LoopbackHost(addr string) string {
	host := HostOf(addr)
	ip := net.ParseIP(host)
	switch {
	case host == "", strings.EqualFold(host, "localhost"), ip != nil && ip.IsUnspecified():
		return "127.0.0.1"
	}
	return host
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
