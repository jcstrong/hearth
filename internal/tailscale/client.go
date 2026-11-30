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
	return &Client{http: &http.Client{Transport: tr, Timeout: 10 * time.Second}}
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
