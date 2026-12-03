package discover

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// P5 探测用例（M4 批次计划 §3.5）：每个用例起一个 httptest 服务，System.Probe
// 的判定、标题提取、重定向规则都逐条对照。
func TestProbe(t *testing.T) {
	h1Body := `<!doctype html><html><head><title>Jellyfin</title><link rel="icon" href="/favicon.png"></head><body></body></html>`
	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    Probe
	}{
		{
			"H1 html by content type",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(h1Body))
			},
			Probe{HTML: true, Status: 200, Title: "Jellyfin"},
		},
		{
			"H2 html without title",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<html><body>hello</body></html>`))
			},
			Probe{HTML: true, Status: 200},
		},
		{
			"H3 json is not html",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"ok"}`))
			},
			Probe{HTML: false, Status: 200},
		},
		{
			"H4 401 sign-in page",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`<html><head><title>Sign in · Gitea</title></head></html>`))
			},
			Probe{HTML: true, Status: 401, Title: "Sign in · Gitea"},
		},
		{
			"H5 500 is not a candidate",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`<html><head><title>Oops</title></head></html>`))
			},
			Probe{HTML: true, Status: 500, Title: "Oops"},
		},
		{
			"H6 html by body sniffing",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write([]byte("\n  <!DOCTYPE HTML><html><head><title>x</title></head></html>"))
			},
			Probe{HTML: true, Status: 200, Title: "x"},
		},
		{
			"H7 title unescaping and whitespace",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<title>` + "\n  Home &amp; Lab \n" + `</title>`))
			},
			Probe{HTML: true, Status: 200, Title: "Home & Lab"},
		},
		{
			"H8 title truncated to 40 runes",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<title>` + strings.Repeat("字", 60) + `</title>`))
			},
			Probe{HTML: true, Status: 200, Title: strings.Repeat("字", 40)},
		},
		{
			"H9 same-host redirect is followed",
			func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/login" {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = w.Write([]byte(h1Body))
					return
				}
				http.Redirect(w, r, "/login", http.StatusFound)
			},
			Probe{HTML: true, Status: 200, Title: "Jellyfin"},
		},
		{
			"H10 cross-host redirect is not followed",
			func(w http.ResponseWriter, _ *http.Request) {
				// bare 302: no body, so nothing sniffs as HTML
				w.Header().Set("Location", "http://127.0.0.2:1/")
				w.WriteHeader(http.StatusFound)
			},
			Probe{HTML: false, Status: 302},
		},
		{
			"H11 X-Plex-Protocol sets plex hint on 401",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				w.Header().Set("X-Plex-Protocol", "1.0")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`<html><head><title>Unauthorized</title></head></html>`))
			},
			Probe{HTML: true, Status: 401, Hint: "plex"},
		},
		{
			"H12 Cockpit login page sets cockpit hint",
			func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				w.Header().Set("Set-Cookie", "cockpit=deleted; PATH=/; SameSite=strict; Secure; HttpOnly")
				_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><title>Loading...</title><script src="cockpit/static/login.js"></script></head></html>`))
			},
			Probe{HTML: true, Status: 200, Title: "Loading...", Hint: "cockpit"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()
			got, err := System{}.Probe(context.Background(), srv.URL+"/")
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("probe = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestProbeHeaders(t *testing.T) {
	var gotUA, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotAccept = r.Header.Get("User-Agent"), r.Header.Get("Accept")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html/>"))
	}))
	defer srv.Close()
	if _, err := (System{}).Probe(context.Background(), srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(gotUA, "Hearth-Discovery/") {
		t.Fatalf("User-Agent = %q", gotUA)
	}
	if gotAccept != "text/html" {
		t.Fatalf("Accept = %q", gotAccept)
	}
}

func TestIsHTML(t *testing.T) {
	cases := []struct {
		ct   string
		head string
		want bool
	}{
		{"text/html; charset=utf-8", "anything", true},
		{"text/html", "", true},
		{"application/json", `{"ok":1}`, false},
		{"application/octet-stream", "\n  <!DOCTYPE HTML><html>", true},
		{"", "<html>", true},
		{"", "  <HTML lang=\"en\">", true},
		{"", "<header>x</header>", false},
		{"", "", false},
	}
	for _, tc := range cases {
		if got := IsHTML(tc.ct, []byte(tc.head)); got != tc.want {
			t.Errorf("IsHTML(%q, %q) = %v, want %v", tc.ct, tc.head, got, tc.want)
		}
	}
}
func TestParseTitle(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`<html><head><title>Jellyfin</title></head></html>`, "Jellyfin"},
		{`<TITLE id="x">Upper</TITLE>`, "Upper"},
		{"<title>\n  Home &amp; Lab \n</title>", "Home & Lab"},
		{"<title>" + strings.Repeat("字", 60) + "</title>", strings.Repeat("字", 40)},
		{`<html><body>no title</body></html>`, ""},
		{"", ""},
		// stock status pages name the HTTP status, not the service
		{`<title>404 Not Found</title>`, ""},
		{`<title>404</title>`, ""},
		{`<title>401 Unauthorized</title>`, ""},
		{`<title>Unauthorized</title>`, ""},
		{`<title>403 - Forbidden</title>`, ""},
		{`<title>Access Denied</title>`, ""},
		{`<title>Error</title>`, ""},
		{`<title>503 Service Temporarily Unavailable</title>`, ""},
		{`<title>Internal Server Error</title>`, ""},
		{`<title>429 Too Many Requests</title>`, ""},
		{`<title>nginx</title> <title>404 Not Found</title>`, "nginx"}, // only the first title counts
		// a real page behind a 4xx, and a name that merely starts with digits
		{`<title>Sign in · Gitea</title>`, "Sign in · Gitea"},
		{`<title>404dns</title>`, "404dns"},
		{`<title>Index of /</title>`, "Index of /"},
	}
	for _, tc := range cases {
		if got := ParseTitle(tc.in); got != tc.want {
			t.Errorf("ParseTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsUsableTitle(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"Glances", true},
		{"OpenClaw Control", true},
		{"网易云音乐 API Enhanced", true},
		{"", false},
		{"Loading...", false},
		{"Login", false},
		{"首页", false},
		{"404 Not Found", false},
	}
	for _, tc := range cases {
		if got := IsUsableTitle(tc.in); got != tc.want {
			t.Errorf("IsUsableTitle(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
