package static

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	dir := writeDir(t, map[string]string{
		"index.html":               "<h1>entry</h1>",
		"hearth/widget/today.html": "TODAY",
		"sub/index.html":           "SUB",
		"style.css":                "body{}",
	})
	h := Handler(dir, "index.html")

	cases := []struct {
		name       string
		method     string
		target     string
		wantStatus int
		wantBody   string
		wantType   string
	}{
		{"root serves the entry", http.MethodGet, "/", 200, "<h1>entry</h1>", "text/html; charset=utf-8"},
		{"widget route appends .html", http.MethodGet, "/hearth/widget/today", 200, "TODAY", "text/html; charset=utf-8"},
		{"directory serves its index", http.MethodGet, "/sub/", 200, "SUB", "text/html; charset=utf-8"},
		{"directory without a slash too", http.MethodGet, "/sub", 200, "SUB", "text/html; charset=utf-8"},
		{"missing file", http.MethodGet, "/missing", 404, "not found", "text/plain; charset=utf-8"},
		{"traversal stays inside", http.MethodGet, "/../../etc/passwd", 404, "not found", "text/plain; charset=utf-8"},
		{"css content type", http.MethodGet, "/style.css", 200, "body{}", "text/css; charset=utf-8"},
		{"post is refused", http.MethodPost, "/", 405, "method not allowed", "text/plain; charset=utf-8"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.target, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if got := strings.TrimSpace(w.Body.String()); got != tc.wantBody {
				t.Fatalf("body = %q, want %q", got, tc.wantBody)
			}
			if got := w.Header().Get("Content-Type"); got != tc.wantType {
				t.Fatalf("content-type = %q, want %q", got, tc.wantType)
			}
			if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Fatalf("nosniff = %q", got)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-cache" {
				t.Fatalf("cache-control = %q", got)
			}
		})
	}

	t.Run("HEAD has no body", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodHead, "/", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.Len() != 0 {
			t.Fatalf("head: code %d, body %q", w.Code, w.Body.String())
		}
	})

	t.Run("symlinks are refused", func(t *testing.T) {
		if err := os.Symlink("/etc/passwd", filepath.Join(dir, "p.html")); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "/p.html", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatalf("status = %d, want 404", w.Code)
		}
	})

	t.Run("custom entry", func(t *testing.T) {
		hh := Handler(dir, "sub/index.html")
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		hh.ServeHTTP(w, r)
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "SUB" {
			t.Fatalf("code %d body %q", w.Code, w.Body.String())
		}
	})

	t.Run("unknown extension is octet-stream", func(t *testing.T) {
		dir := writeDir(t, map[string]string{"index.html": "i", "bin.dat": "x"})
		r := httptest.NewRequest(http.MethodGet, "/bin.dat", nil)
		w := httptest.NewRecorder()
		Handler(dir, "index.html").ServeHTTP(w, r)
		if got := w.Header().Get("Content-Type"); got != "application/octet-stream" {
			t.Fatalf("content-type = %q", got)
		}
	})
}
