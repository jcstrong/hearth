package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// previewPage is a server standing in for the page a preview address leads
// to, answering every request with these headers.
func previewPage(t *testing.T, headers map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		_, _ = io.WriteString(w, "<!doctype html><title>page</title>")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A preview address whose page the server saw refuse to be framed is not
// saved: the write is refused and the app keeps what it kept.
func TestSetMetaRefusesPreviewPageThatRefusesFraming(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Console", URL: "http://192.168.1.10:9095/"})
	if err != nil {
		t.Fatal(err)
	}

	deny := previewPage(t, map[string]string{"X-Frame-Options": "DENY"})
	same := previewPage(t, map[string]string{"X-Frame-Options": "sameorigin"})
	none := previewPage(t, map[string]string{"Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'"})
	itself := previewPage(t, map[string]string{"Content-Security-Policy": "frame-ancestors 'self'"})
	recorded, err := svc.UI.Changes(ctx, ChangeQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, url string }{
		{"X-Frame-Options: DENY", deny.URL},
		{"X-Frame-Options: SAMEORIGIN", same.URL},
		{"frame-ancestors 'none'", none.URL},
		{"frame-ancestors 'self'", itself.URL},
	} {
		u := tc.url + "/"
		res, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, false)
		if errCode(err) != EmbedRefused {
			t.Errorf("%s: code = %s, want %s", tc.name, errCode(err), EmbedRefused)
		}
		if res.ChangeID != "" || res.Status != "" {
			t.Errorf("%s: the refused write answered status %q, change %q", tc.name, res.Status, res.ChangeID)
		}
		if fixHint(err) == "" {
			t.Errorf("%s: no fix hint", tc.name)
		}
		if !strings.Contains(err.Error(), tc.url) {
			t.Errorf("%s: the message does not name the page: %v", tc.name, err)
		}
	}

	// A dry run is refused the same way.
	u := deny.URL + "/"
	if _, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, true); errCode(err) != EmbedRefused {
		t.Errorf("dry run: code = %s, want %s", errCode(err), EmbedRefused)
	}

	// The app keeps no preview address, and nothing more was recorded.
	if a, err := st.GetApp(ctx, app.ID); err != nil || a.PreviewURL != "" {
		t.Fatalf("preview address kept = %q (err %v), want none", a.PreviewURL, err)
	}
	if changes, err := svc.UI.Changes(ctx, ChangeQuery{}); err != nil || len(changes) != len(recorded) {
		t.Fatalf("changes = %d (err %v), want the %d there were", len(changes), err, len(recorded))
	}

	// What is wrong with the address itself is still said first, and an app
	// that does not exist is not asked about at all.
	bad := "ftp://" + strings.TrimPrefix(deny.URL, "http://") + "/"
	if _, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &bad}, false); errCode(err) != "invalid_url" {
		t.Errorf("an address that is not http(s): code = %s, want invalid_url", errCode(err))
	}
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "no-such-app", AppMetaPatch{PreviewURL: &u}, false); errCode(err) != "app_not_found" {
		t.Errorf("an unknown app: code = %s, want app_not_found", errCode(err))
	}
}

// Only what the server saw refuse refuses: a page that may be framed, one
// the server cannot reach, and one that goes on to another address are kept.
func TestSetMetaKeepsPreviewPageItDidNotSeeRefuse(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Console", URL: "http://192.168.1.10:9095/"})
	if err != nil {
		t.Fatal(err)
	}

	open := previewPage(t, nil)
	unrelated := previewPage(t, map[string]string{"Content-Security-Policy": "default-src 'self'"})
	away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example/", http.StatusMovedPermanently)
	}))
	t.Cleanup(away.Close)
	closed := previewPage(t, nil)
	closed.Close()

	for _, tc := range []struct{ name, url string }{
		{"a page with no policy", open.URL},
		{"a policy without frame-ancestors", unrelated.URL},
		{"a page that goes on to another address", away.URL},
		{"a page the server cannot reach", closed.URL},
	} {
		u := tc.url + "/"
		res, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, false)
		if err != nil || res.Status != "applied" || res.ChangeID == "" {
			t.Errorf("%s: status %q, change %q, err %v; want applied", tc.name, res.Status, res.ChangeID, err)
			continue
		}
		if a, err := st.GetApp(ctx, app.ID); err != nil || a.PreviewURL != u {
			t.Errorf("%s: preview address kept = %q (err %v), want %q", tc.name, a.PreviewURL, err, u)
		}
	}

	// Clearing the address is not a page to ask.
	empty := ""
	if res, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &empty}, false); err != nil || res.Status != "applied" {
		t.Fatalf("clearing the address: status %q, err %v", res.Status, err)
	}
	// Neither is a page Hearth hosts.
	hosted := "/w/" + app.ID + "/panel"
	if res, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &hosted}, false); err != nil || res.Result.PreviewURL != hosted {
		t.Fatalf("a hosted page: status %q, preview %q, err %v", res.Status, res.Result.PreviewURL, err)
	}
}

// A jump inside the page's own origin is followed, as a browser would go:
// a login page that refuses refuses for the root that leads to it.
func TestSetMetaPreviewFollowsThePageToItsLoginPage(t *testing.T) {
	svc, _ := newEmbedTestSvc(t)
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Photos", URL: "http://192.168.1.10:2283/"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		_, _ = io.WriteString(w, "<!doctype html><title>login</title>")
	}))
	t.Cleanup(srv.Close)

	u := srv.URL + "/"
	if _, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, false); errCode(err) != EmbedRefused {
		t.Fatalf("code = %s, want %s", errCode(err), EmbedRefused)
	}
}

// The address the app keeps already is not asked again, so that a write
// which passes it along with the orientation does not fail on a page that
// changed its mind since.
func TestSetMetaDoesNotAskAgainAboutTheKeptPreviewAddress(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Notes", URL: "http://192.168.1.10:3000/"})
	if err != nil {
		t.Fatal(err)
	}
	refuses := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuses {
			w.Header().Set("X-Frame-Options", "DENY")
		}
		_, _ = io.WriteString(w, "<!doctype html><title>notes</title>")
	}))
	t.Cleanup(srv.Close)

	u := srv.URL + "/"
	if res, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, false); err != nil || res.Status != "applied" {
		t.Fatalf("the first write: status %q, err %v", res.Status, err)
	}
	refuses = true
	landscape := "landscape"
	res, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u, PreviewOrientation: &landscape}, false)
	if err != nil || res.Status != "applied" || res.Result.PreviewOrientation != "landscape" {
		t.Fatalf("the address passed along with the orientation: status %q, orientation %q, err %v", res.Status, res.Result.PreviewOrientation, err)
	}
	if a, err := st.GetApp(ctx, app.ID); err != nil || a.PreviewOrientation != "landscape" || a.PreviewURL != u {
		t.Fatalf("kept = %q / %q (err %v)", a.PreviewURL, a.PreviewOrientation, err)
	}
	// The orientation alone does not ask either.
	auto := "auto"
	if res, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewOrientation: &auto}, false); err != nil || res.Status != "applied" {
		t.Fatalf("the orientation alone: status %q, err %v", res.Status, err)
	}
}

// A page with a frame-ancestors list of its own admits the page Hearth is
// served at when the asking page says where that is, and no other.
func TestSetMetaPreviewAskedFromThePageThatShowsIt(t *testing.T) {
	svc, _ := newEmbedTestSvc(t)
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Weather", URL: "http://192.168.1.10:8080/"})
	if err != nil {
		t.Fatal(err)
	}
	listed := previewPage(t, map[string]string{"Content-Security-Policy": "frame-ancestors http://192.168.1.20:7700"})
	u := listed.URL + "/"
	here := []string{"http://192.168.1.20:7700", "https://192.168.1.20:7700"}

	// Asked as a dry run from a page the list leaves out.
	for name, framers := range map[string][]string{
		"asked from elsewhere":      {"http://192.168.1.21:7700"},
		"asked from nowhere":        nil,
		"another port of that host": {"http://192.168.1.20:7701"},
	} {
		if _, err := svc.UI.SetMetaAskedFrom(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, true, framers); errCode(err) != EmbedRefused {
			t.Errorf("%s: code = %s, want %s", name, errCode(err), EmbedRefused)
		}
	}
	// Asked from the page it lists.
	if res, err := svc.UI.SetMetaAskedFrom(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, false, here); err != nil || res.Status != "applied" {
		t.Fatalf("asked from the listed page: status %q, err %v; want applied", res.Status, err)
	}
}

// When direct connection to a public site fails (e.g. a daemon without
// HTTPS_PROXY) and a fallback proxy reaches it, the embed check follows
// apex<->www canonical redirects and still refuses an unembeddable page.
func TestSetMetaRefusesPublicPreviewViaFallbackProxy(t *testing.T) {
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "www.linux-do.invalid":
			w.Header().Set("Location", "http://linux-do.invalid/")
			w.WriteHeader(http.StatusMovedPermanently)
		case "linux-do.invalid":
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			_, _ = io.WriteString(w, "<!doctype html><title>linux.do</title>")
		default:
			http.Error(w, "unexpected host "+r.Host, http.StatusBadGateway)
		}
	}))
	t.Cleanup(proxy.Close)

	svc, _ := newEmbedTestSvc(t)
	svc.UI.d.DiscoverProxies = func(context.Context) []string { return []string{proxy.URL} }
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "LinuxDo", URL: "http://linux-do.invalid/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"http://linux-do.invalid/", "http://www.linux-do.invalid/"} {
		u := raw
		if _, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, false); errCode(err) != EmbedRefused {
			t.Errorf("%s: code = %s (err=%v), want %s", raw, errCode(err), err, EmbedRefused)
		}
	}
}

// A LAN HTTPS service with a self-signed certificate is still probed and
// refused when it sends X-Frame-Options: SAMEORIGIN.
func TestSetMetaRefusesSelfSignedLANPreview(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		_, _ = io.WriteString(w, "<!doctype html><title>pve</title>")
	}))
	t.Cleanup(srv.Close)

	svc, _ := newEmbedTestSvc(t)
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "PVE", URL: "http://127.0.0.1:8006/"})
	if err != nil {
		t.Fatal(err)
	}
	u := srv.URL + "/"
	if _, err := svc.UI.SetMeta(ctx, ActorUser, app.ID, AppMetaPatch{PreviewURL: &u}, false); errCode(err) != EmbedRefused {
		t.Fatalf("self-signed LAN TLS: code = %s (err=%v), want %s", errCode(err), err, EmbedRefused)
	}
}
