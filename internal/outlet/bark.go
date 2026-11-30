// Package outlet delivers notifications to the outside world: Bark, spoken
// through the standard POST {server}/push JSON API, so the server can be the
// official api.day.app, a self-hosted bark-server or any Bark-compatible relay;
// and Web Push in webpush.go.
package outlet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultServer is the official Bark server.
const DefaultServer = "https://api.day.app"

// Device is one Bark target. Key is a secret and must never be logged.
type Device struct {
	Name   string `json:"name"`
	Key    string `json:"key"`
	Server string `json:"server,omitempty"`
}

// Message is what an outlet sends.
type Message struct {
	Title string
	Body  string
	Level string // passive | active | timeSensitive | critical
	URL   string
	Group string
	// ID is Hearth's notification. Web Push carries it so that a tap can open
	// the bell on that notification; Bark has no use for it.
	ID int64
}

// Outlet sends one message to one device.
type Outlet interface {
	Send(ctx context.Context, d Device, m Message) error
}

// SendError marks whether retrying could help (network trouble, 5xx).
type SendError struct {
	Err       error
	Retryable bool
}

func (e *SendError) Error() string { return e.Err.Error() }
func (e *SendError) Unwrap() error { return e.Err }

// Retryable reports whether err is a *SendError worth retrying.
func Retryable(err error) bool {
	var se *SendError
	return errors.As(err, &se) && se.Retryable
}

// Bark is the Bark outlet. The zero value is ready to use.
type Bark struct {
	// HTTP overrides the client (tests); nil uses a 4s-timeout client.
	HTTP *http.Client
}

// Send posts the message as JSON; the device key travels in the body, never in
// the URL, so it cannot end up in access logs.
func (b *Bark) Send(ctx context.Context, d Device, m Message) error {
	server := d.Server
	if server == "" {
		server = DefaultServer
	}
	payload := map[string]any{"device_key": d.Key, "title": m.Title, "body": m.Body}
	if m.Level != "" {
		payload["level"] = m.Level
	}
	if m.URL != "" {
		payload["url"] = m.URL
	}
	if m.Group != "" {
		payload["group"] = m.Group
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode bark payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(server, "/")+"/push", bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("build bark request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	client := b.HTTP
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return &SendError{Err: errors.New(scrub(err.Error(), d.Key)), Retryable: true}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode == http.StatusOK {
		var r struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &r) == nil && r.Code != 0 && r.Code != http.StatusOK {
			return &SendError{Err: fmt.Errorf("bark server rejected the push: code %d: %s", r.Code, scrub(r.Message, d.Key))}
		}
		return nil
	}
	return &SendError{
		Err:       fmt.Errorf("bark server answered HTTP %d: %s", resp.StatusCode, scrub(strings.TrimSpace(string(data)), d.Key)),
		Retryable: resp.StatusCode >= 500,
	}
}

func scrub(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "***")
}
