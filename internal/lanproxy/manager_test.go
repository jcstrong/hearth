package lanproxy

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return p
}

// targetOf is the base address of a test server, the way a lan-proxy target is written.
func targetOf(s *httptest.Server) string {
	return "http://" + strings.TrimPrefix(s.URL, "http://")
}

// await retries until cond holds, for at most two seconds.
func await(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestForwardKeepsHostAndSetsForwardingHeaders(t *testing.T) {
	var seen http.Header
	var seenHost string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, seenHost = r.Header.Clone(), r.Host
		fmt.Fprintf(w, "%s %s", r.Method, r.URL.RequestURI())
	}))
	defer backend.Close()
	port := freePort(t)
	m := NewManager(func(context.Context) ([]Target, error) {
		return []Target{{AppID: "a", Port: port, Target: targetOf(backend)}}, nil
	}, "127.0.0.1:7700", quietLog())
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/some/path?q=1", port), strings.NewReader("body"))
	if err != nil {
		t.Fatal(err)
	}
	// The browser asks for the access port, and tries to smuggle a client address in.
	req.Host = "mybox.local:" + fmt.Sprint(port)
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Real-IP", "203.0.113.9")
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if string(b) != "POST /some/path?q=1" {
		t.Fatalf("body = %q, the path and query must be passed on", b)
	}
	if seenHost != "mybox.local:"+fmt.Sprint(port) {
		t.Errorf("the app saw Host %q, want the address the browser asked for", seenHost)
	}
	if got := seen.Get("X-Forwarded-Host"); got != seenHost {
		t.Errorf("X-Forwarded-Host = %q, want %q", got, seenHost)
	}
	if got := seen.Get("X-Forwarded-Proto"); got != "http" {
		t.Errorf("X-Forwarded-Proto = %q, want http", got)
	}
	if got := seen.Get("X-Forwarded-For"); got != "127.0.0.1" && got != "::1" {
		t.Errorf("X-Forwarded-For = %q, want the client's own loopback address, not the one it sent", got)
	}
	if got := seen.Get("X-Real-Ip"); got != "" {
		t.Errorf("X-Real-IP = %q, want it dropped", got)
	}
}

// TestWebSocketUpgrade passes an upgraded connection through in both
// directions: the 101 answer and the bytes after it.
func TestWebSocketUpgrade(t *testing.T) {
	upgraded := make(chan string, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Host == "" {
			http.Error(w, "not an upgrade", http.StatusBadRequest)
			return
		}
		upgraded <- r.Host
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: %s\r\n\r\n", r.Header.Get("Sec-WebSocket-Key"))
		_ = rw.Flush()
		_, _ = io.Copy(conn, rw)   // whatever the client sent beyond the handshake
		_, _ = io.Copy(conn, conn) // echo
	}))
	defer backend.Close()
	port := freePort(t)
	m := NewManager(func(context.Context) ([]Target, error) {
		return []Target{{AppID: "a", Port: port, Target: targetOf(backend)}}, nil
	}, "127.0.0.1:7700", quietLog())
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}

	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprint(conn, "GET /socket HTTP/1.1\r\nHost: mybox:8500\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want 101 through the proxy", resp.StatusCode)
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != "dGhlIHNhbXBsZSBub25jZQ==" {
		t.Errorf("upgrade headers were not passed back: %v", resp.Header)
	}
	select {
	case host := <-upgraded:
		if host != "mybox:8500" {
			t.Errorf("the app saw Host %q", host)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the app never saw the upgrade")
	}
	fmt.Fprint(conn, "hello over websocket\n")
	line, err := br.ReadString('\n')
	if err != nil || line != "hello over websocket\n" {
		t.Fatalf("echo = %q, %v; the connection after the upgrade must pass through", line, err)
	}
}

// TestStreamFlushesAtOnce checks that the first part of a response reaches
// the client before the app has written the rest, whatever the content type.
func TestStreamFlushesAtOnce(t *testing.T) {
	for _, ct := range []string{"text/event-stream", "application/octet-stream", "text/plain"} {
		t.Run(ct, func(t *testing.T) {
			restWritten := make(chan time.Time, 1)
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", ct)
				if ct == "text/plain" {
					// A known length makes this a plain response for the proxy:
					// only its own flush setting gets the first part out early.
					w.Header().Set("Content-Length", "23")
				}
				rc := http.NewResponseController(w)
				_, _ = io.WriteString(w, "first")
				_ = rc.Flush()
				time.Sleep(700 * time.Millisecond)
				restWritten <- time.Now()
				_, _ = io.WriteString(w, "-part-ok-and-done!")
			}))
			defer backend.Close()
			port := freePort(t)
			m := NewManager(func(context.Context) ([]Target, error) {
				return []Target{{AppID: "a", Port: port, Target: targetOf(backend)}}, nil
			}, "127.0.0.1:7700", quietLog())
			if err := m.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}

			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			fmt.Fprint(conn, "GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
			br := bufio.NewReader(conn)
			resp, err := http.ReadResponse(br, nil)
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("response = %v, %v", resp, err)
			}
			// Raw reads: the framing may cut the body anywhere, so only the
			// arrival time of the first bytes matters, not where they end.
			buf := make([]byte, 256)
			n, err := br.Read(buf)
			firstAt, all := time.Now(), string(buf[:n])
			if err != nil {
				t.Fatalf("first part: %v", err)
			}
			rest, _ := io.ReadAll(br)
			all += string(rest)
			if !strings.Contains(all, "first") || !strings.Contains(all, "-part") {
				t.Fatalf("body = %q", all)
			}
			if !firstAt.Before(<-restWritten) {
				t.Fatal("the first part only arrived with the rest; the proxy must flush as it goes")
			}
		})
	}
}

func TestBindFollowsListen(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer backend.Close()
	port := freePort(t)
	dial := func(host string) error {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprint(port)), 300*time.Millisecond)
		if err == nil {
			_ = c.Close()
		}
		return err
	}

	// Loopback only, v4: the proxies are v4 loopback only.
	m := NewManager(func(context.Context) ([]Target, error) {
		return []Target{{AppID: "a", Port: port, Target: targetOf(backend)}}, nil
	}, "127.0.0.1:7700", quietLog())
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := dial("127.0.0.1"); err != nil {
		t.Fatalf("127.0.0.1 must answer: %v", err)
	}
	if err := dial("::1"); err == nil {
		t.Fatal("::1 must not answer while Hearth listens on 127.0.0.1")
	}

	// Every interface: the whole machine can reach it (Go serves a wildcard
	// v4 listener through a dual-stack socket, so v6 loopback answers too).
	all := NewManager(func(context.Context) ([]Target, error) {
		return []Target{{AppID: "a", Port: port, Target: targetOf(backend)}}, nil
	}, "0.0.0.0:7700", quietLog())
	m.closeAll()
	if err := all.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := dial("127.0.0.1"); err != nil {
		t.Fatalf("127.0.0.1 must answer: %v", err)
	}
	if err := dial("::1"); err != nil {
		t.Fatalf("::1 must answer too: %v", err)
	}

	// One specific address: only that one.
	one := NewManager(func(context.Context) ([]Target, error) {
		return []Target{{AppID: "a", Port: port, Target: targetOf(backend)}}, nil
	}, "[::1]:7700", quietLog())
	all.closeAll()
	if err := one.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := dial("::1"); err != nil {
		t.Fatalf("::1 must answer: %v", err)
	}
	if err := dial("127.0.0.1"); err == nil {
		t.Fatal("127.0.0.1 must not answer a listener bound to [::1]")
	}
}

func TestManager(t *testing.T) {
	port := freePort(t)
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "A") }))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "B") }))
	defer b.Close()

	var mu sync.Mutex
	targets := []Target{{AppID: "a", Port: port, Target: targetOf(a)}}
	m := NewManager(func(context.Context) ([]Target, error) {
		mu.Lock()
		defer mu.Unlock()
		return targets, nil
	}, "127.0.0.1:7700", quietLog())
	set := func(ts ...Target) {
		mu.Lock()
		defer mu.Unlock()
		targets = ts
	}
	client := &http.Client{Timeout: 2 * time.Second}
	body := func(p int) string {
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", p))
		if err != nil {
			return "<err>"
		}
		defer resp.Body.Close()
		s, _ := io.ReadAll(resp.Body)
		return string(s)
	}

	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	await(t, "the first listener", func() bool { return body(port) == "A" })
	if r := m.Running(); r["a"] != port {
		t.Fatalf("running = %v", r)
	}

	// a new target on the same port replaces the forwarder
	set(Target{AppID: "a", Port: port, Target: targetOf(b)})
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	await(t, "the retargeted listener", func() bool { return body(port) == "B" })

	// a new port moves the listener
	port2 := freePort(t)
	set(Target{AppID: "a", Port: port2, Target: targetOf(b)})
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	await(t, "the moved listener", func() bool { return body(port2) == "B" })
	if body(port) != "<err>" {
		t.Fatalf("the old port must be closed, got %q", body(port))
	}

	// a target that is gone takes its listener with it
	set()
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(m.Running()) != 0 || body(port2) != "<err>" {
		t.Fatalf("running = %v; the listener must be closed", m.Running())
	}

	// an app that is down answers 502 instead of hanging
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadTarget := targetOf(dead)
	dead.Close()
	set(Target{AppID: "d", Port: port, Target: deadTarget})
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 for an app that is down", resp.StatusCode)
	}

	// a target that cannot be parsed is skipped without failing the reconcile
	set(Target{AppID: "bad", Port: port, Target: "::not a url"}, Target{AppID: "zero", Port: 0, Target: deadTarget})
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile must not fail on a bad target: %v", err)
	}
	if _, ok := m.Running()["bad"]; ok {
		t.Fatal("a target without a usable address must not run")
	}
	if _, ok := m.Running()["zero"]; ok {
		t.Fatal("a target without a port must not run")
	}

	// a busy port is skipped, then taken once it is free
	set(Target{AppID: "busy", Port: port2, Target: targetOf(a)})
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port2))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile must not fail on a busy port: %v", err)
	}
	if _, ok := m.Running()["busy"]; ok {
		t.Fatal("the app must not run while its port is taken")
	}
	_ = ln.Close()
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	await(t, "the listener after its port freed up", func() bool { return body(port2) == "A" })
}

func TestManagerRun(t *testing.T) {
	port := freePort(t)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "R") }))
	defer backend.Close()

	var mu sync.Mutex
	var targets []Target
	m := NewManager(func(context.Context) ([]Target, error) {
		mu.Lock()
		defer mu.Unlock()
		return targets, nil
	}, "127.0.0.1:7700", quietLog())

	ctx, cancel := context.WithCancel(context.Background())
	kick := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		m.Run(ctx, kick, time.Hour)
		close(done)
	}()

	mu.Lock()
	targets = []Target{{AppID: "a", Port: port, Target: targetOf(backend)}}
	mu.Unlock()
	kick <- struct{}{}
	await(t, "the kicked listener", func() bool {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
		if err != nil {
			return false
		}
		_ = c.Close()
		return true
	})

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after ctx was cancelled")
	}
	if len(m.Running()) != 0 {
		t.Fatalf("running = %v, want empty after shutdown", m.Running())
	}
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond); err == nil {
		_ = c.Close()
		t.Fatal("the listener must be closed after shutdown")
	}
}
