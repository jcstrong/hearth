package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestQuickLinkClassifyLAN(t *testing.T) {
	cases := []struct {
		raw   string
		isLAN bool
	}{
		{"http://127.0.0.1:8080/", true},
		{"http://localhost:3000/ui", true},
		{"http://[::1]:9000/", true},
		{"http://192.168.31.162:17700/", true},
		{"http://10.0.0.5:8080/", true},
		{"http://172.16.0.1:8080/", true},
		{"http://172.31.255.254/", true},
		{"http://169.254.1.10/", true},
		{"http://nas.local:5000/", true},
		{"http://router.lan/", true},
		{"http://box.home:8096/", true},
		{"http://app.internal/", true},
		{"http://nas:8080/", true},
		// Tailscale and public addresses must be classified as remote.
		{"https://macmini.tail1234.ts.net/", false},
		{"http://100.64.0.1:8080/", false},
		{"http://100.124.60.66:8080/", false},
		{"http://100.127.255.254:8080/", false},
		{"http://172.32.0.1/", false},
		{"https://github.com/jcstrong/hearth", false},
		{"https://notion.so", false},
		{"http://8.8.8.8/", false},
	}
	for _, tc := range cases {
		if got := IsLANURL(tc.raw, nil); got != tc.isLAN {
			t.Errorf("IsLANURL(%q) = %v, want %v", tc.raw, got, tc.isLAN)
		}
	}
}

func TestQuickLinkNormalizeURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"192.168.1.10:8080", "http://192.168.1.10:8080"},
		{"localhost:3000/ui", "http://localhost:3000/ui"},
		{"nas.local:5000", "http://nas.local:5000"},
		{"github.com/jcstrong/hearth", "https://github.com/jcstrong/hearth"},
		{"macmini.tail123.ts.net:8443", "https://macmini.tail123.ts.net:8443"},
		{"https://example.com/", "https://example.com/"},
	}
	for _, tc := range cases {
		got, err := NormalizeLinkURL(tc.in, nil)
		if err != nil {
			t.Errorf("NormalizeLinkURL(%q) unexpected err: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeLinkURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if _, err := NormalizeLinkURL("ftp://example.com/", nil); errCode(err) != "invalid_url" {
		t.Errorf("ftp scheme errCode = %q, want invalid_url", errCode(err))
	}
	if _, err := NormalizeLinkURL("   ", nil); errCode(err) != "invalid_url" {
		t.Errorf("empty url errCode = %q, want invalid_url", errCode(err))
	}
}

// minimal 1x1 PNG bytes for favicon sniffing in tests
var testPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
}

func TestQuickAddLinkExtractsTitleAndFavicon(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><head>
			<title>Immich - Self-hosted Photo &amp; Video Management</title>
			<link rel="icon" sizes="32x32" href="/small.png">
			<link rel="apple-touch-icon" sizes="180x180" href="/apple.png">
		</head><body></body></html>`))
	})
	mux.HandleFunc("/apple.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	})
	mux.HandleFunc("/small.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	svc, st := newV1Svc(t)
	ctx := context.Background()

	app, err := svc.Apps.QuickAddLink(ctx, ActorUser, QuickLinkRequest{URL: ts.URL + "/"}, nil)
	if err != nil {
		t.Fatalf("QuickAddLink: %v", err)
	}
	if app.Name != "Immich" {
		t.Errorf("Name = %q, want Immich", app.Name)
	}
	if app.LocalURL != ts.URL+"/" {
		t.Errorf("LocalURL = %q, want %q", app.LocalURL, ts.URL+"/")
	}
	if app.RemoteURL != "" {
		t.Errorf("RemoteURL = %q, want empty for LAN URL", app.RemoteURL)
	}
	rawDef, err := st.Reads().AppIconDefAny(ctx, app.ID)
	if err != nil {
		t.Fatalf("AppIconDefAny: %v", err)
	}
	var def IconDef
	if err := json.Unmarshal([]byte(rawDef), &def); err != nil {
		t.Fatalf("unmarshal icon def: %v", err)
	}
	if def.Src != ts.URL+"/apple.png" {
		t.Errorf("icon src = %q, want %q", def.Src, ts.URL+"/apple.png")
	}

	// Duplicate URL is rejected cleanly.
	if _, err := svc.Apps.QuickAddLink(ctx, ActorUser, QuickLinkRequest{URL: ts.URL + "/"}, nil); errCode(err) != "app_already_exists_for_url" {
		t.Errorf("duplicate errCode = %q, want app_already_exists_for_url", errCode(err))
	}
}

func TestQuickAddLinkRemoteClassificationAndFallback(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>GitHub · Build software</title></head></html>`))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	tsURL, _ := url.Parse(ts.URL)

	// Route remote https://github.example.com to our local test server.
	origFn := quickLinkHTTPClientFn
	t.Cleanup(func() { quickLinkHTTPClientFn = origFn })
	quickLinkHTTPClientFn = func(_ bool) *http.Client {
		return &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = tsURL.Scheme
				cloned.URL.Host = tsURL.Host
				resp, err := ts.Client().Transport.RoundTrip(cloned)
				if err == nil && resp != nil {
					resp.Request = req
				}
				return resp, err
			}),
		}
	}

	svc, st := newV1Svc(t)
	ctx := context.Background()

	app, err := svc.Apps.QuickAddLink(ctx, ActorUser, QuickLinkRequest{URL: "github.example.com"}, nil)
	if err != nil {
		t.Fatalf("QuickAddLink remote: %v", err)
	}
	if app.Name != "GitHub" {
		t.Errorf("Name = %q, want GitHub", app.Name)
	}
	if app.RemoteURL != "https://github.example.com" {
		t.Errorf("RemoteURL = %q, want https://github.example.com", app.RemoteURL)
	}
	if app.LocalURL != "" {
		t.Errorf("LocalURL = %q, want empty for remote URL", app.LocalURL)
	}
	rawDef, err := st.Reads().AppIconDefAny(ctx, app.ID)
	if err != nil {
		t.Fatalf("AppIconDefAny: %v", err)
	}
	if !strings.Contains(rawDef, "https://github.example.com/favicon.ico") {
		t.Errorf("icon def = %q, want favicon.ico URL", rawDef)
	}
}

func TestQuickAddLinkExtractsIconFrom403ChallengePage(t *testing.T) {
	const svgDataURI = "data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHdpZHRoPSIxMjgiIGhlaWdodD0iMTI4Ij48Y2lyY2xlIGN4PSI2NCIgY3k9IjY0IiByPSI1MCIvPjwvc3ZnPg=="
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<html><head><title>Just a moment...</title><link rel="icon" href="` + svgDataURI + `"/></head><body>challenge</body></html>`))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	tsURL, _ := url.Parse(ts.URL)

	origFn := quickLinkHTTPClientFn
	t.Cleanup(func() { quickLinkHTTPClientFn = origFn })
	quickLinkHTTPClientFn = func(_ bool) *http.Client {
		return &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = tsURL.Scheme
				cloned.URL.Host = tsURL.Host
				resp, err := ts.Client().Transport.RoundTrip(cloned)
				if err == nil && resp != nil {
					resp.Request = req
				}
				return resp, err
			}),
		}
	}

	svc, st := newV1Svc(t)
	ctx := context.Background()
	app, err := svc.Apps.QuickAddLink(ctx, ActorUser, QuickLinkRequest{URL: "https://linux.do/"}, nil)
	if err != nil {
		t.Fatalf("QuickAddLink 403 challenge: %v", err)
	}
	if app.Name == "Just a moment..." || app.Name == "" {
		t.Errorf("Name = %q, must ignore 403 challenge title", app.Name)
	}
	rawDef, err := st.Reads().AppIconDefAny(ctx, app.ID)
	if err != nil {
		t.Fatalf("AppIconDefAny: %v", err)
	}
	var def IconDef
	if err := json.Unmarshal([]byte(rawDef), &def); err != nil {
		t.Fatalf("unmarshal icon def %q: %v", rawDef, err)
	}
	if def.Src != svgDataURI {
		t.Errorf("icon.src = %q, want embedded SVG data URI", def.Src)
	}
}

func TestQuickAddLinkFallsBackToPublicFaviconService(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<html><head><title>Just a moment...</title></head></html>`))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/public-favicon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	tsURL, _ := url.Parse(ts.URL)

	origClient := quickLinkHTTPClientFn
	origPub := quickLinkPublicFaviconsFn
	t.Cleanup(func() {
		quickLinkHTTPClientFn = origClient
		quickLinkPublicFaviconsFn = origPub
	})
	quickLinkHTTPClientFn = func(_ bool) *http.Client {
		return &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = tsURL.Scheme
				cloned.URL.Host = tsURL.Host
				resp, err := ts.Client().Transport.RoundTrip(cloned)
				if err == nil && resp != nil {
					resp.Request = req
				}
				return resp, err
			}),
		}
	}
	wantFallback := "https://favicons.cdn.example/public-favicon.png"
	quickLinkPublicFaviconsFn = func(host string) []string {
		if host != "cf-site.do" {
			t.Errorf("public favicon host = %q, want cf-site.do", host)
		}
		return []string{wantFallback}
	}

	svc, st := newV1Svc(t)
	ctx := context.Background()
	app, err := svc.Apps.QuickAddLink(ctx, ActorUser, QuickLinkRequest{URL: "https://cf-site.do/"}, nil)
	if err != nil {
		t.Fatalf("QuickAddLink public fallback: %v", err)
	}
	rawDef, err := st.Reads().AppIconDefAny(ctx, app.ID)
	if err != nil {
		t.Fatalf("AppIconDefAny: %v", err)
	}
	if !strings.Contains(rawDef, wantFallback) {
		t.Errorf("icon def = %q, want %q", rawDef, wantFallback)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
