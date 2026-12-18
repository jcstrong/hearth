package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// framingOrigin stands for the page that will frame the widget: Hearth as a
// device on the LAN sees it.
const framingOrigin = "http://192.168.1.20:7700"

// targetPage is a server standing in for the page a widget frames.
func targetPage(t *testing.T, fn http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(fn)
	t.Cleanup(srv.Close)
	return srv.URL
}

// checkWant is the part of an EmbedCheckResult a case pins: status 0 means
// null, an empty xfo / fa means null.
type checkWant struct {
	reachable, embeddable bool
	status                int
	xfo, fa, reason       string
}

func wantCheck(t *testing.T, got EmbedCheckResult, err error, url string, w checkWant) {
	t.Helper()
	if err != nil {
		t.Fatalf("embed check: %v", err)
	}
	if got.URL != url || got.CheckedAt == 0 || got.Reachable != w.reachable || got.Embeddable != w.embeddable || got.Reason != w.reason ||
		(got.Status == nil) != (w.status == 0) || (got.Status != nil && *got.Status != w.status) ||
		(got.XFrameOptions == nil) != (w.xfo == "") || (got.XFrameOptions != nil && *got.XFrameOptions != w.xfo) ||
		(got.FrameAncestors == nil) != (w.fa == "") || (got.FrameAncestors != nil && *got.FrameAncestors != w.fa) {
		t.Fatalf("embed check = %+v, want url %s and %+v", got, url, w)
	}
}

// checkTarget points the test app's widget at url and asks about it.
func checkTarget(t *testing.T, svc *Services, url string) (EmbedCheckResult, error) {
	t.Helper()
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM}, url)
	return svc.UI.EmbedCheck(bg, "weather", "now", []string{framingOrigin})
}

func TestEmbedCheckReadsTheFramingHeaders(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	page := func(headers map[string]string, status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept"), "text/html") || r.Header.Get("User-Agent") != "hearth-embed-check" {
				t.Errorf("probe request: %s %s accept %q ua %q", r.Method, r.URL, r.Header.Get("Accept"), r.Header.Get("User-Agent"))
			}
			for k, v := range headers {
				w.Header().Set(k, v)
			}
			w.WriteHeader(status)
		}
	}
	cases := []struct {
		name    string
		headers map[string]string
		status  int
		want    checkWant
	}{
		{"no framing headers", nil, 200, checkWant{reachable: true, embeddable: true, status: 200, reason: EmbedCheckOK}},
		{"X-Frame-Options DENY", map[string]string{"X-Frame-Options": "DENY"}, 200,
			checkWant{reachable: true, status: 200, xfo: "DENY", reason: EmbedCheckXFrameOptions}},
		{"X-Frame-Options deny, any case", map[string]string{"X-Frame-Options": "deny"}, 200,
			checkWant{reachable: true, status: 200, xfo: "deny", reason: EmbedCheckXFrameOptions}},
		{"X-Frame-Options SAMEORIGIN", map[string]string{"X-Frame-Options": "SAMEORIGIN"}, 200,
			checkWant{reachable: true, status: 200, xfo: "SAMEORIGIN", reason: EmbedCheckXFrameOptions}},
		{"frame-ancestors 'none'", map[string]string{"Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'"}, 200,
			checkWant{reachable: true, status: 200, fa: "'none'", reason: EmbedCheckFrameAncestors}},
		{"frame-ancestors 'self'", map[string]string{"Content-Security-Policy": "frame-ancestors 'self'"}, 200,
			checkWant{reachable: true, status: 200, fa: "'self'", reason: EmbedCheckFrameAncestors}},
		{"frame-ancestors naming another site", map[string]string{"Content-Security-Policy": "frame-ancestors https://portal.example.com"}, 200,
			checkWant{reachable: true, status: 200, fa: "https://portal.example.com", reason: EmbedCheckFrameAncestors}},
		{"frame-ancestors naming the framing page", map[string]string{"Content-Security-Policy": "frame-ancestors 'self' " + framingOrigin}, 200,
			checkWant{reachable: true, embeddable: true, status: 200, fa: "'self' " + framingOrigin, reason: EmbedCheckOK}},
		{"frame-ancestors wildcard", map[string]string{"Content-Security-Policy": "frame-ancestors *"}, 200,
			checkWant{reachable: true, embeddable: true, status: 200, fa: "*", reason: EmbedCheckOK}},
		{"both, X-Frame-Options named first", map[string]string{"X-Frame-Options": "DENY", "Content-Security-Policy": "frame-ancestors 'none'"}, 200,
			checkWant{reachable: true, status: 200, xfo: "DENY", fa: "'none'", reason: EmbedCheckXFrameOptions}},
		{"a report-only policy enforces nothing", map[string]string{"Content-Security-Policy-Report-Only": "frame-ancestors 'none'"}, 200,
			checkWant{reachable: true, embeddable: true, status: 200, reason: EmbedCheckOK}},
		{"ALLOW-FROM is not read by browsers and not here", map[string]string{"X-Frame-Options": "ALLOW-FROM https://portal.example.com"}, 200,
			checkWant{reachable: true, embeddable: true, status: 200, xfo: "ALLOW-FROM https://portal.example.com", reason: EmbedCheckOK}},
		{"an answer that refuses still shows its headers", map[string]string{"X-Frame-Options": "SAMEORIGIN"}, 401,
			checkWant{reachable: true, status: 401, xfo: "SAMEORIGIN", reason: EmbedCheckXFrameOptions}},
		{"a login page that names nobody", nil, 403,
			checkWant{reachable: true, embeddable: true, status: 403, reason: EmbedCheckOK}},
	}
	for _, tc := range cases {
		url := targetPage(t, page(tc.headers, tc.status))
		got, err := checkTarget(t, svc, url+"/")
		wantCheck(t, got, err, url+"/", tc.want)
	}

	// SAMEORIGIN lets the page's own origin frame it, as 'self' does.
	url := targetPage(t, page(map[string]string{"X-Frame-Options": "SAMEORIGIN", "Content-Security-Policy": "frame-ancestors 'self'"}, 200))
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM}, url+"/")
	got, err := svc.UI.EmbedCheck(bg, "weather", "now", []string{url, "https://elsewhere.test"})
	wantCheck(t, got, err, url+"/", checkWant{reachable: true, embeddable: true, status: 200, xfo: "SAMEORIGIN", fa: "'self'", reason: EmbedCheckOK})

	// With no framing origin known, only a source not tied to one named host
	// surely admits the framing page.
	for _, tc := range []struct {
		csp  string
		want checkWant
	}{
		{"frame-ancestors 'none'", checkWant{reachable: true, status: 200, fa: "'none'", reason: EmbedCheckFrameAncestors}},
		{"frame-ancestors 'self'", checkWant{reachable: true, status: 200, fa: "'self'", reason: EmbedCheckFrameAncestors}},
		{"frame-ancestors 'self' https://portal.example.com", checkWant{reachable: true, status: 200, fa: "'self' https://portal.example.com", reason: EmbedCheckFrameAncestors}},
		{"frame-ancestors *", checkWant{reachable: true, embeddable: true, status: 200, fa: "*", reason: EmbedCheckOK}},
		{"frame-ancestors http:", checkWant{reachable: true, embeddable: true, status: 200, fa: "http:", reason: EmbedCheckOK}},
		{"frame-ancestors *.tailnet-name.ts.net", checkWant{reachable: true, embeddable: true, status: 200, fa: "*.tailnet-name.ts.net", reason: EmbedCheckOK}},
	} {
		url := targetPage(t, page(map[string]string{"Content-Security-Policy": tc.csp}, 200))
		mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM}, url+"/")
		got, err := svc.UI.EmbedCheck(bg, "weather", "now", nil)
		wantCheck(t, got, err, url+"/", tc.want)
	}
}

func TestEmbedCheckRedirects(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")

	// A redirect inside the origin is where a browser would go too: followed.
	start := targetPage(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			w.Header().Set("Location", "/login")
			w.WriteHeader(http.StatusFound)
		default:
			w.Header().Set("X-Frame-Options", "DENY")
		}
	})
	got, err := checkTarget(t, svc, start+"/start")
	wantCheck(t, got, err, start+"/start", checkWant{reachable: true, status: 200, xfo: "DENY", reason: EmbedCheckXFrameOptions})

	// Away from the origin: not followed, and the other server is never asked.
	var asked atomic.Int32
	elsewhere := targetPage(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("X-Frame-Options", "DENY")
	})
	opener := targetPage(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", elsewhere+"/landing")
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	got, err = checkTarget(t, svc, opener+"/")
	wantCheck(t, got, err, opener+"/", checkWant{reason: EmbedCheckUnreachable})
	if asked.Load() != 0 {
		t.Fatalf("the probe followed a redirect to another origin (%d requests)", asked.Load())
	}

	// A redirect loop inside the origin gives up the same way.
	loop := targetPage(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/next", http.StatusFound)
	})
	got, err = checkTarget(t, svc, loop+"/")
	wantCheck(t, got, err, loop+"/", checkWant{reason: EmbedCheckUnreachable})
}

func TestEmbedCheckUnreachableAndInvalid(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")

	// Nothing listens there any more.
	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL + "/"
	gone.Close()
	got, err := checkTarget(t, svc, url)
	wantCheck(t, got, err, url, checkWant{reason: EmbedCheckUnreachable})

	// A page that never answers: the probe gives up at EmbedCheckTimeout.
	slow := targetPage(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	start := time.Now()
	got, err = checkTarget(t, svc, slow+"/")
	wantCheck(t, got, err, slow+"/", checkWant{reason: EmbedCheckUnreachable})
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("the probe waited %s for an answer", took)
	}

	// A stored address that is not an http(s) page is refused without a request.
	for i, bad := range []string{"ftp://192.168.1.20/", "not a url", "http://", "/relative", "http://user:pass@192.168.1.20/"} {
		id := "bad-" + strconv.Itoa(i)
		if err := st.InsertApp(bg, store.App{
			ID: id, HostID: "local", Name: "坏地址", Kind: "link", Owner: "user", Source: "discovered", Status: "active",
			Widgets:   `[{"name":"now","source":"embed","sizes":["m"],"refresh":0,"embed":{"url":` + strconv.Quote(bad) + `}}]`,
			CreatedAt: 1, UpdatedAt: 1,
		}); err != nil {
			t.Fatal(err)
		}
		got, err := svc.UI.EmbedCheck(bg, id, "now", []string{framingOrigin})
		wantCheck(t, got, err, bad, checkWant{reason: EmbedCheckInvalidURL})
	}

	// The widget has to exist and to be an embed widget.
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM}, pageURL)
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "panel", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeL}, HTML: "<!doctype html><html><body><div class=\"w\">x</div></body></html>",
	}, false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		app, widget, want string
	}{
		{"weather", "nope", "widget_not_found"},
		{"weather", "panel", "invalid_widget"},
		{"no-app", "now", "app_not_found"},
	} {
		if got, err := svc.UI.EmbedCheck(bg, tc.app, tc.widget, nil); errCode(err) != tc.want {
			t.Errorf("check %s/%s: %v, want %s", tc.app, tc.widget, err, tc.want)
		} else if err == nil {
			t.Errorf("check %s/%s answered %+v", tc.app, tc.widget, got)
		}
	}
}

func TestFrameAncestorsSourceMatching(t *testing.T) {
	self := origin{scheme: "https", host: "app.example.com", port: "8443"}
	hearth := origin{scheme: "http", host: "192.168.1.20", port: "7700"}
	at := func(scheme, host, port string) origin { return origin{scheme: scheme, host: host, port: port} }
	cases := []struct {
		list   string
		framer origin
		want   bool
	}{
		{"", hearth, false},
		{"'none'", hearth, false},
		{"*", hearth, true},
		{"'self'", hearth, false},
		{"'self'", self, true},
		{"'self' http://192.168.1.20:7700", hearth, true},
		{"'self' http://192.168.1.20:7700", self, true},
		{"'self' https://portal.example.com", hearth, false},
		{"'unsafe-inline' 'sha256-abc='", hearth, false},
		{"https:", hearth, false},
		{"http:", hearth, true},
		{"http:", at("https", "192.168.1.20", "7700"), true},
		// A source without a scheme goes by the framed page's own scheme, and
		// without a port by the framing page's default port.
		{"192.168.1.20", hearth, false},
		{"192.168.1.20", at("https", "192.168.1.20", "7700"), false},
		{"192.168.1.20", at("https", "192.168.1.20", "443"), true},
		{"http://192.168.1.20:7700", hearth, true},
		{"HTTP://192.168.1.20:7700", hearth, true},
		{"http://192.168.1.20", at("http", "192.168.1.20", "80"), true},
		{"http://192.168.1.20", hearth, false},
		{"http://192.168.1.20:*", hearth, true},
		{"http://*:7700", hearth, true},
		{"*://192.168.1.20:7700", at("https", "192.168.1.20", "7700"), true},
		{"https://box.tailnet-name.ts.net:8443", at("https", "box.tailnet-name.ts.net", "8443"), true},
		{"https://box.tailnet-name.ts.net:8443", at("http", "box.tailnet-name.ts.net", "8443"), false},
		{"https://box.tailnet-name.ts.net:8443/and/a/path", at("https", "box.tailnet-name.ts.net", "8443"), true},
		{"*.tailnet-name.ts.net", at("https", "box.tailnet-name.ts.net", "8443"), false},
		{"*.tailnet-name.ts.net:8443", at("https", "box.tailnet-name.ts.net", "8443"), true},
		{"*.tailnet-name.ts.net", at("https", "tailnet-name.ts.net", "443"), true},
		{"*.tailnet-name.ts.net", at("https", "a.b.tailnet-name.ts.net", "443"), true},
		{"*.tailnet-name.ts.net", at("https", "other-name.ts.net", "443"), false},
		{"*.tailnet-name.ts.net", at("http", "192.168.1.20", "7700"), false},
		{"http://[::1]:7700", at("http", "::1", "7700"), true},
		{"http://[::1]:7700", at("http", "::2", "7700"), false},
	}
	for _, tc := range cases {
		if got := sourceListAllows(tc.list, tc.framer, self); got != tc.want {
			t.Errorf("source %q for %s://%s:%s = %v, want %v", tc.list, tc.framer.scheme, tc.framer.host, tc.framer.port, got, tc.want)
		}
	}
	// Every policy that names frame-ancestors has to admit the page.
	if frameAncestorsBlocks(nil, []origin{hearth}, self) || frameAncestorsBlocks([]string{"*"}, []origin{hearth}, self) ||
		frameAncestorsBlocks([]string{"http:", "http://192.168.1.20:7700"}, []origin{hearth}, self) {
		t.Error("lists that each admit the framing page must not block")
	}
	if !frameAncestorsBlocks([]string{"*", "'none'"}, []origin{hearth}, self) ||
		!frameAncestorsBlocks([]string{"https://elsewhere.test", "http:"}, []origin{hearth}, self) {
		t.Error("one refusing policy among several must block")
	}
	// Several framing origins: one of them being admitted is enough.
	if frameAncestorsBlocks([]string{"https://portal.example.com"}, []origin{hearth, {scheme: "https", host: "portal.example.com", port: "443"}}, self) {
		t.Error("a list naming one of the framing origins admits it")
	}
	// Parsing: several headers, several policies in one, the first duplicate counts.
	got := frameAncestorLists([]string{
		"default-src 'self'; frame-ancestors 'self', script-src 'self'; frame-ancestors https://a.test",
		"frame-ancestors 'none'; frame-ancestors *; report-uri /csp",
		"frame-ancestors; default-src 'self'",
		"",
	})
	if strings.Join(got, "|") != "'self'|https://a.test|'none'" {
		t.Errorf("frame-ancestors lists = %q", got)
	}
}

func TestXFrameOptionsBlocks(t *testing.T) {
	self := origin{scheme: "http", host: "app.test", port: "8096"}
	other := origin{scheme: "http", host: "192.168.1.20", port: "7700"}
	h := func(values ...string) http.Header {
		hd := http.Header{}
		for _, v := range values {
			hd.Add("X-Frame-Options", v)
		}
		return hd
	}
	cases := []struct {
		name  string
		h     http.Header
		self  bool
		block bool
	}{
		{"no header", http.Header{}, false, false},
		{"DENY", h("DENY"), true, true},
		{"deny in lower case", h("deny"), false, true},
		{"SAMEORIGIN from elsewhere", h("SAMEORIGIN"), false, true},
		{"SAMEORIGIN from the page's own origin", h("SAMEORIGIN"), true, false},
		{"ALLOW-FROM", h("ALLOW-FROM http://192.168.1.20:7700"), false, false},
		{"ALLOWALL", h("ALLOWALL"), false, false},
		{"empty", h(""), false, false},
		{"two values on one line", h("ALLOWALL, DENY"), true, true},
		{"two headers", h("ALLOWALL", "SAMEORIGIN"), true, false},
	}
	for _, tc := range cases {
		framers := []origin{other}
		if tc.self {
			framers = append(framers, self)
		}
		if got := xfoBlocks(tc.h, framers, self); got != tc.block {
			t.Errorf("%s: blocks = %v, want %v", tc.name, got, tc.block)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"http://a.test/x?y=1", "http://a.test:80/y", true},
		{"http://a.test/", "https://a.test/", false},
		{"http://a.test/", "http://b.test/", false},
		{"http://a.test/", "http://a.test:81/", false},
		{"https://a.test:443/", "https://a.test/", true},
		{"http://A.test/", "http://a.test/", true},
		{"/relative", "http://a.test/", false},
	}
	for _, tc := range cases {
		a, err := url.Parse(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := url.Parse(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := sameOrigin(a, b); got != tc.want {
			t.Errorf("sameOrigin(%s, %s) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSameHostStandardRedirect(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"http://linux.do/", "https://linux.do/", true},
		{"http://linux.do:80/t/1", "https://linux.do:443/t/1", true},
		{"https://www.linux.do/", "https://linux.do/", true},
		{"https://linux.do/", "https://www.linux.do/", true},
		{"http://www.linux.do/", "https://linux.do/", true},
		{"https://linux.do/", "http://linux.do/", false},
		{"http://127.0.0.1:8080/", "http://127.0.0.1:9090/", false},
		{"http://linux.do:8080/", "https://linux.do/", false},
		{"https://linux.do/", "https://elsewhere.example/", false},
		{"http://localhost/", "http://www.localhost/", false},
	}
	for _, tc := range cases {
		a, err := url.Parse(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := url.Parse(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := sameHostStandardRedirect(a, b); got != tc.want {
			t.Errorf("sameHostStandardRedirect(%s, %s) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestEmbedCheckAllowsBuiltinOwnPage(t *testing.T) {
	svc, _ := newEmbedTestSvc(t)
	if err := svc.Apps.EnsureBuiltinApps(bg); err != nil {
		t.Fatal(err)
	}
	url := "http://127.0.0.1:7700/apps/containers/"
	mustUpsert(t, svc, "containers", "region-s", []uikit.Size{uikit.SizeS}, url)
	got, err := svc.UI.EmbedCheck(bg, "containers", "region-s", []string{framingOrigin})
	wantCheck(t, got, err, url, checkWant{reachable: true, embeddable: true, status: 200, reason: EmbedCheckOK})
}
