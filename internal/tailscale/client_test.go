package tailscale

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// startFake serves h on a unix socket and rejects any Host other than the one
// real tailscaled accepts, so the tests catch a wrong Host header.
func startFake(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != localHost {
			http.Error(w, "invalid localapi request", http.StatusForbidden)
			return
		}
		h(w, r)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return NewClient(sock)
}

func TestStatus(t *testing.T) {
	c := startFake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/localapi/v0/status" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"BackendState":"Running","CertDomains":["box.tail1.ts.net"],"Self":{"DNSName":"box.tail1.ts.net.","TailscaleIPs":["fd7a:115c:a1e0::1","100.90.80.9"]}}`))
	})
	st, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.BackendState != "Running" || st.Self.DNSName != "box.tail1.ts.net." || len(st.CertDomains) != 1 {
		t.Fatalf("got %#v", st)
	}
	if got := st.TailscaleIPv4(); got != "100.90.80.9" {
		t.Fatalf("TailscaleIPv4() = %q, want 100.90.80.9", got)
	}
	if got := (Status{}).TailscaleIPv4(); got != "" {
		t.Fatalf("empty Status.TailscaleIPv4() = %q, want empty", got)
	}
}

func TestGetServeConfigReturnsRawAndEtag(t *testing.T) {
	const raw = `{"TCP":{},"Web":{},"Unknown":{"keep":true}}`
	c := startFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Etag", "abc123")
		_, _ = w.Write([]byte(raw))
	})
	got, etag, err := c.GetServeConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != raw || etag != "abc123" {
		t.Fatalf("got %q etag %q", got, etag)
	}
}

func TestSetServeConfigSendsIfMatch(t *testing.T) {
	var method, ifMatch, body string
	c := startFake(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, ifMatch, body = r.Method, r.Header.Get("If-Match"), string(b)
	})
	if err := c.SetServeConfig(context.Background(), []byte(`{"Web":{}}`), "abc123"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || ifMatch != "abc123" || body != `{"Web":{}}` {
		t.Fatalf("method=%s if-match=%q body=%q", method, ifMatch, body)
	}
}

func TestSetServeConfigConflictIsStatusError(t *testing.T) {
	c := startFake(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "etag mismatch", http.StatusPreconditionFailed)
	})
	err := c.SetServeConfig(context.Background(), []byte(`{}`), "stale")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusPreconditionFailed {
		t.Fatalf("err = %v, want *StatusError 412", err)
	}
}

func TestUnreachableSocketReturnsError(t *testing.T) {
	c := NewClient(filepath.Join(t.TempDir(), "missing.sock"))
	if _, err := c.Status(context.Background()); err == nil {
		t.Fatal("want error when the socket does not exist")
	}
}

func TestMissingSocketIsNotInstalled(t *testing.T) {
	c := NewClient(filepath.Join(t.TempDir(), "missing.sock"))
	_, err := c.Status(context.Background())
	if !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err = %v, want ErrNotInstalled", err)
	}
	if errors.Is(err, ErrDenied) {
		t.Fatal("a missing socket is not a permission problem")
	}
}

func TestForbiddenIsDenied(t *testing.T) {
	c := startFake(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "access denied: alice is not the operator", http.StatusForbidden)
	})
	_, err := c.Status(context.Background())
	if !errors.Is(err, ErrDenied) || errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err = %v, want ErrDenied", err)
	}
	err = c.SetServeConfig(context.Background(), []byte(`{}`), "e")
	if !errors.Is(err, ErrDenied) {
		t.Fatalf("SetServeConfig err = %v, want ErrDenied", err)
	}
	// What tailscaled said is kept, for whoever has to tell the two apart.
	code, body, ok := StatusOf(err)
	if !ok || code != http.StatusForbidden || body != "access denied: alice is not the operator" {
		t.Fatalf("StatusOf = %d %q %v", code, body, ok)
	}
}

func TestStatusOfAnUnansweredRequest(t *testing.T) {
	err := NewClient(filepath.Join(t.TempDir(), "missing.sock")).SetServeConfig(context.Background(), []byte(`{}`), "e")
	if code, body, ok := StatusOf(err); ok || code != 0 || body != "" {
		t.Fatalf("StatusOf = %d %q %v, want no answer", code, body, ok)
	}
}

func TestOtherStatusesStayStatusErrors(t *testing.T) {
	c := startFake(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	_, err := c.Status(context.Background())
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusInternalServerError || errors.Is(err, ErrDenied) || errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err = %v, want a plain *StatusError 500", err)
	}
}
