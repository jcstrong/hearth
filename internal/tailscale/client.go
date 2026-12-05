// Package tailscale talks to tailscaled's LocalAPI over its unix socket using
// only the standard library. It deliberately avoids the tailscale.com client
// module and never parses CLI output.
package tailscale

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

const (
	// DefaultSocket is where tailscaled listens on Linux.
	DefaultSocket = "/var/run/tailscale/tailscaled.sock"
	// localHost must be exactly this value: tailscaled answers 403
	// "invalid localapi request" for any other Host header.
	localHost = "local-tailscaled.sock"
)

// Two reasons LocalAPI cannot be used, told apart because they mean different
// things to the user. Neither is a failure of Hearth: without Tailscale
// everything works on the LAN.
var (
	// ErrNotInstalled is returned when the socket is missing or nobody
	// accepts connections on it: Tailscale is not installed, or not running.
	ErrNotInstalled = errors.New("tailscale is not installed or not running")
	// ErrDenied matches the error tailscaled answers 403 with: the user
	// running Hearth may not do what was asked (only the operator may change
	// the serve configuration).
	ErrDenied = errors.New("tailscale refused: this user is not the operator")
)

// StatusError is returned when LocalAPI answers with a non-200 status, the
// status and the body in its own words.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("localapi: HTTP %d", e.Code)
	}
	return fmt.Sprintf("localapi: HTTP %d: %s", e.Code, e.Body)
}

// Is makes a 403 answer match ErrDenied as well.
func (e *StatusError) Is(target error) bool {
	return target == ErrDenied && e.Code == http.StatusForbidden
}

// StatusOf gives the status and the body LocalAPI answered err with; ok is
// false when it did not answer at all (the socket was unreachable, a timeout).
func StatusOf(err error) (code int, body string, ok bool) {
	var se *StatusError
	if errors.As(err, &se) {
		return se.Code, se.Body, true
	}
	return 0, "", false
}

// Client is a LocalAPI client bound to one unix socket.
type Client struct {
	http *http.Client
	// socket is the daemon's socket, whose owner is the user it runs as.
	socket string
}

// NewClient returns a client for socket; an empty path means DefaultSocket.
func NewClient(socket string) *Client {
	if socket == "" {
		socket = DefaultSocket
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
	}
	return &Client{http: &http.Client{Transport: tr, Timeout: 10 * time.Second}, socket: socket}
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, hdr map[string]string) ([]byte, http.Header, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+localHost+path, rd)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() == nil && isDialError(err) {
			return nil, nil, fmt.Errorf("%w: %w", ErrNotInstalled, err)
		}
		return nil, nil, fmt.Errorf("localapi %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("localapi %s %s: read body: %w", method, path, err)
	}
	// A 403 is a StatusError like any other refusal, and matches ErrDenied.
	if resp.StatusCode != http.StatusOK {
		return nil, resp.Header, &StatusError{Code: resp.StatusCode, Body: string(bytes.TrimSpace(out))}
	}
	return out, resp.Header, nil
}

// isDialError reports whether err is the connection to the socket itself
// failing, as opposed to a request that was cut short or timed out.
func isDialError(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// Status is the subset of /localapi/v0/status Hearth needs.
type Status struct {
	BackendState string   `json:"BackendState"`
	CertDomains  []string `json:"CertDomains"`
	Self         struct {
		DNSName      string   `json:"DNSName"`
		TailscaleIPs []string `json:"TailscaleIPs"`
	} `json:"Self"`
}

// TailscaleIPv4 returns the node's first Tailscale IPv4 address, or "" when none is present.
func (s Status) TailscaleIPv4() string {
	for _, raw := range s.Self.TailscaleIPs {
		if ip := net.ParseIP(raw); ip != nil && ip.To4() != nil {
			return ip.To4().String()
		}
	}
	return ""
}

// Status reads the daemon state.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var st Status
	body, _, err := c.do(ctx, http.MethodGet, "/localapi/v0/status", nil, nil)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(body, &st); err != nil {
		return st, fmt.Errorf("localapi status: decode: %w", err)
	}
	return st, nil
}

// GetServeConfig returns the raw serve config and its ETag. The raw bytes are
// kept as-is so fields Hearth does not know about survive a read-modify-write.
func (c *Client) GetServeConfig(ctx context.Context) (raw []byte, etag string, err error) {
	body, hdr, err := c.do(ctx, http.MethodGet, "/localapi/v0/serve-config", nil, nil)
	if err != nil {
		return nil, "", err
	}
	return body, hdr.Get("Etag"), nil
}

// SetServeConfig replaces the serve config. etag must be the value returned by
// the GetServeConfig the change was based on; a concurrent change makes
// tailscaled answer 412, returned as *StatusError.
func (c *Client) SetServeConfig(ctx context.Context, raw []byte, etag string) error {
	hdr := map[string]string{"Content-Type": "application/json"}
	if etag != "" {
		hdr["If-Match"] = etag
	}
	_, _, err := c.do(ctx, http.MethodPost, "/localapi/v0/serve-config", raw, hdr)
	return err
}

// Prefs is the subset of /localapi/v0/prefs Hearth needs.
type Prefs struct {
	// OperatorUser is the user tailscale was told may operate it without
	// root; "" when there is none.
	OperatorUser string `json:"OperatorUser"`
}

// Prefs reads the daemon's preferences. Like every read, this is allowed to
// any local user, not only the operator.
func (c *Client) Prefs(ctx context.Context) (Prefs, error) {
	var p Prefs
	body, _, err := c.do(ctx, http.MethodGet, "/localapi/v0/prefs", nil, nil)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return p, fmt.Errorf("localapi prefs: decode: %w", err)
	}
	return p, nil
}

// Refused reports whether tailscaled is known to refuse a change from this
// process. On Linux its rule can be read in advance (writeRefused): the
// preferences name the operator, and the owner of its socket is the user it
// runs as. Anywhere else nothing is known until a change is tried, so this
// answers false.
func (c *Client) Refused(ctx context.Context) (bool, error) {
	if runtime.GOOS != "linux" {
		return false, nil
	}
	info, err := os.Stat(c.socket)
	if err != nil {
		return false, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false, nil
	}
	p, err := c.Prefs(ctx)
	if err != nil {
		return false, err
	}
	return writeRefused(uint32(os.Getuid()), st.Uid, p.OperatorUser, uidOfUser), nil
}

// writeRefused is tailscaled's rule on Linux for a change from a process run
// by me: root may, so may the operator by name, and so may the user tailscaled
// itself runs as when that is not root; anyone else may only read. It has no
// local admin group to ask.
func writeRefused(me, daemon uint32, operator string, operatorUID func(string) (uint32, bool)) bool {
	if me == 0 || (daemon != 0 && me == daemon) {
		return false
	}
	if operator == "" {
		return true
	}
	uid, ok := operatorUID(operator)
	return !ok || uid != me
}

// uidOfUser is the uid of a user by name, looked up the way tailscaled looks
// its operator up.
func uidOfUser(name string) (uint32, bool) {
	u, err := user.Lookup(name)
	if err != nil {
		return 0, false
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(uid), true
}
