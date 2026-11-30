package static

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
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

func getBody(t *testing.T, port int) string {
	t.Helper()
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		return "<err>"
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "<err>"
	}
	return string(b)
}

func TestManager(t *testing.T) {
	port := freePort(t)
	dirA := writeDir(t, map[string]string{"index.html": "A"})
	dirB := writeDir(t, map[string]string{"index.html": "B"})

	var mu sync.Mutex
	sites := []Site{{AppID: "a", Port: port, Dir: dirA, Entry: "index.html"}}
	m := NewManager(func(ctx context.Context) ([]Site, error) {
		mu.Lock()
		defer mu.Unlock()
		return sites, nil
	}, quietLog())

	setSites := func(s []Site) {
		mu.Lock()
		defer mu.Unlock()
		sites = s
	}

	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := getBody(t, port); got != "A" {
		t.Fatalf("body = %q, want A", got)
	}
	if r := m.Running(); r["a"] != port {
		t.Fatalf("running = %v", r)
	}

	// a new directory is swapped in without touching the listener
	setSites([]Site{{AppID: "a", Port: port, Dir: dirB, Entry: "index.html"}})
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := getBody(t, port); got != "B" {
		t.Fatalf("body = %q, want B", got)
	}

	// removing the site closes the listener
	setSites(nil)
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(m.Running()) != 0 {
		t.Fatalf("running = %v, want empty", m.Running())
	}
	if got := getBody(t, port); got != "<err>" {
		t.Fatalf("port must be closed, got %q", got)
	}

	// a busy port is skipped without failing the reconcile
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	setSites([]Site{{AppID: "a", Port: port, Dir: dirA, Entry: "index.html"}})
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile must not fail on a busy port: %v", err)
	}
	if _, ok := m.Running()["a"]; ok {
		t.Fatal("the site must not run while its port is taken")
	}

	// freeing the port lets the next reconcile start it
	_ = ln.Close()
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := getBody(t, port); got != "A" {
		t.Fatalf("body = %q, want A after the port freed up", got)
	}
}

func TestManagerRun(t *testing.T) {
	port := freePort(t)
	dir := writeDir(t, map[string]string{"index.html": "R"})

	var mu sync.Mutex
	sites := []Site{}
	m := NewManager(func(ctx context.Context) ([]Site, error) {
		mu.Lock()
		defer mu.Unlock()
		return sites, nil
	}, quietLog())

	ctx, cancel := context.WithCancel(context.Background())
	kick := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		m.Run(ctx, kick, time.Hour)
		close(done)
	}()

	// a kick picks up a site added after Run started
	mu.Lock()
	sites = []Site{{AppID: "a", Port: port, Dir: dir, Entry: "index.html"}}
	mu.Unlock()
	kick <- struct{}{}

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := m.Running()["a"]; ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("kick did not start the site in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := getBody(t, port); got != "R" {
		t.Fatalf("body = %q, want R", got)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after ctx was cancelled")
	}
	if len(m.Running()) != 0 {
		t.Fatalf("running = %v, want empty after shutdown", m.Running())
	}
}
