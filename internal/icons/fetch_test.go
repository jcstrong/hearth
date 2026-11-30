package icons

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSniffKind(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		ok   bool
	}{
		{"png", "\x89PNG\r\n\x1a\nrest", "png", true},
		{"jpeg", "\xff\xd8\xffexif", "jpeg", true},
		{"gif87a", "GIF87a01", "gif", true},
		{"gif89a", "GIF89a01", "gif", true},
		{"webp", "RIFF____WEBPVP8", "webp", true},
		{"ico", "\x00\x00\x01\x00\x02\x00", "ico", true},
		{"svg", "<svg xmlns=\"…\"></svg>", "svg", true},
		{"svg-xml-decl", "<?xml version=\"1.0\"?><svg/>", "svg", true},
		{"svg-ws", "  \n\t<svg/>", "svg", true},
		{"svg-bom", "\xef\xbb\xbf<svg/>", "svg", true},
		{"xml-without-svg", "<?xml version=\"1.0\"?><rss/>", "", false},
		{"html", "<!DOCTYPE html><html>", "", false},
		{"text", "plain bytes", "", false},
		{"empty", "", "", false},
	}
	for _, c := range cases {
		kind, ok := sniffKind([]byte(c.in))
		if ok != c.ok || (ok && kind != c.want) {
			t.Errorf("%s: sniffKind = %q,%v want %q,%v", c.name, kind, ok, c.want, c.ok)
		}
	}
}

func TestFetchRejectsNonImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("this is actually text"))
	}))
	defer srv.Close()
	r := testResolver(t)
	if _, err := r.fetch(context.Background(), srv.URL, fetchTimeout); err == nil {
		t.Fatal("text body must not pass as an icon")
	}
}

func TestFetchRejectsOversize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		body := append(append([]byte{}, pngMagic...), make([]byte, maxIconBytes)...)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	r := testResolver(t)
	if _, err := r.fetch(context.Background(), srv.URL, fetchTimeout); err == nil {
		t.Fatal("body over 512 KB must be rejected")
	}
}

func TestFetchRedirectLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/a":
			http.Redirect(w, req, "/b", http.StatusFound)
		case "/b":
			http.Redirect(w, req, "/c", http.StatusFound)
		case "/c":
			http.Redirect(w, req, "/d", http.StatusFound)
		default:
			_, _ = w.Write(pngBytes("end"))
		}
	}))
	defer srv.Close()
	r := testResolver(t)
	// two redirects (a → b → end) are allowed
	if _, err := r.fetch(context.Background(), srv.URL+"/b", fetchTimeout); err != nil {
		t.Fatalf("two redirects should pass: %v", err)
	}
	// three are not
	if _, err := r.fetch(context.Background(), srv.URL+"/a", fetchTimeout); err == nil {
		t.Fatal("three redirects must fail")
	}
}

func TestFetchRejectsNonHTTP(t *testing.T) {
	r := testResolver(t)
	for _, ref := range []string{"ftp://example.com/x.png", "file:///etc/passwd", "not a url"} {
		if _, err := r.fetch(context.Background(), ref, time.Second); err == nil {
			t.Errorf("%q must be rejected", ref)
		}
	}
}

func TestFetchTextStaysOnLoopback(t *testing.T) {
	external := "https://cdn.example.com/manifest.json"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/redirect-out":
			http.Redirect(w, req, external, http.StatusFound)
		default:
			_, _ = w.Write([]byte("hi"))
		}
	}))
	defer srv.Close()
	r := testResolver(t)
	if _, ok := r.fetchText(context.Background(), external, time.Second); ok {
		t.Fatal("external URL must not be fetched as text")
	}
	if _, ok := r.fetchText(context.Background(), srv.URL+"/redirect-out", time.Second); ok {
		t.Fatal("redirect leaving 127.0.0.1 must not be followed")
	}
	if body, ok := r.fetchText(context.Background(), srv.URL+"/", time.Second); !ok || !strings.Contains(body, "hi") {
		t.Fatalf("loopback fetch failed: %q %v", body, ok)
	}
}

func TestDecodeDataURI(t *testing.T) {
	b, err := decodeDataURI("data:image/png;base64," + "aGVsbG8=")
	if err != nil || string(b) != "hello" {
		t.Fatalf("base64: %q %v", b, err)
	}
	b, err = decodeDataURI("data:image/svg+xml,%3Csvg%2F%3E")
	if err != nil || string(b) != "<svg/>" {
		t.Fatalf("percent-encoded: %q %v", b, err)
	}
	if _, err := decodeDataURI("data:image/png"); err == nil {
		t.Fatal("malformed URI must fail")
	}
}
