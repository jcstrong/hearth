package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/api"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// The harness frames the widget at the logical canvas and keeps the
// measurement in a pre below the fold.
func TestShootHarness(t *testing.T) {
	h := shootHarnessHTML("http://127.0.0.1:7700/w/weather/status?size=m&device=desktop&mode=light", 436, 212)
	for _, want := range []string{
		`<iframe src="http://127.0.0.1:7700/w/weather/status`, `width="436" height="212"`,
		`id="hearth-report"`, `hearth:widget-report`,
	} {
		if !strings.Contains(h, want) {
			t.Fatalf("harness misses %q", want)
		}
	}
}

// A dumped DOM carries HTML-escaped JSON; the parser undoes the escapes.
func TestParseShootReport(t *testing.T) {
	dom := `<html><body style="margin:0"><iframe src="http://127.0.0.1:7700/w/a/b"></iframe>` +
		`<pre id="hearth-report">{"type":"hearth:widget-report","size":"m","device":"desktop",` +
		`"viewport":"436x212","overflow_x":0,"overflow_y":7,"empty":false}</pre></body></html>`
	msg, ok := parseShootReport(dom)
	if !ok {
		t.Fatal("report not parsed")
	}
	if msg.Size != "m" || msg.Device != "desktop" || msg.Viewport != "436x212" ||
		msg.OverflowX != 0 || msg.OverflowY != 7 || msg.Empty {
		t.Fatalf("msg = %+v", msg)
	}
	// No report (the page never loaded), or garbage in the pre: both false.
	if _, ok := parseShootReport("<html><pre id=\"hearth-report\"></pre></html>"); ok {
		t.Fatal("empty report should not parse")
	}
	if _, ok := parseShootReport("<html></html>"); ok {
		t.Fatal("missing pre should not parse")
	}
}

func TestShootChromeFinderFindsARealBrowser(t *testing.T) {
	if p := findShootChrome(); p != "" {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("finder returned %q which does not exist: %v", p, err)
		}
	}
}

// A machine with no browser: PENDING, JSON status pending_browser, exit 0.
func TestShootWithoutBrowserPends(t *testing.T) {
	defer func(prev func() string) { service.ShootChromeFinder = prev }(service.ShootChromeFinder)
	service.ShootChromeFinder = func() string { return "" }
	dir := seedCheckApp(t, "<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class=\"w\">hi</div></body></html>")
	out, err := run(t, "widget", "shoot", "weather", "status", "--size", "m", "--out", filepath.Join(t.TempDir(), "shots"), "--data-dir", dir)
	if err != nil {
		t.Fatalf("pending shoot must exit 0: %v", err)
	}
	if !strings.Contains(out, "PENDING") || !strings.Contains(out, "Chrome") {
		t.Fatalf("output = %q", out)
	}
	out, err = run(t, "widget", "shoot", "weather", "status", "--json", "--out", filepath.Join(t.TempDir(), "shots"), "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"status": "pending_browser"`) && !strings.Contains(out, `"status":"pending_browser"`) {
		t.Fatalf("json = %q", out)
	}
}

// A size the widget does not declare is an error before any browser starts.
func TestShootRejectsUndeclaredSize(t *testing.T) {
	defer func(prev func() string) { service.ShootChromeFinder = prev }(service.ShootChromeFinder)
	service.ShootChromeFinder = func() string { return "" }
	dir := seedCheckApp(t, "<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class=\"w\">hi</div></body></html>")
	_, err := run(t, "widget", "shoot", "weather", "status", "--size", "xl", "--out", filepath.Join(t.TempDir(), "shots"), "--data-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "xl") {
		t.Fatalf("err = %v, want invalid_size naming xl", err)
	}
}

// shootTestServer stands in for `hearth serve`: the real API handler over an
// httptest listener, so the widget page and kit.js are really served.
func shootTestServer(t *testing.T, html string) (*service.UIService, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InsertApp(context.Background(), store.App{
		ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
		Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	svc := service.New(service.Deps{Store: st, DataDir: dir})
	if _, err := svc.UI.UpsertWidget(context.Background(), service.AgentActor("openclaw"), "weather", service.WidgetUpsertRequest{
		Name: "status", Source: "page", Sizes: []uikit.Size{uikit.SizeM}, Refresh: 60, HTML: html,
	}, false); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.NewHandlerWith(svc, nil, api.Options{}))
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	// Point the service's addresses at the stand-in server.
	st2, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	if err := st2.SetSetting(context.Background(), service.SettingServerListen, "127.0.0.1:"+port); err != nil {
		t.Fatal(err)
	}
	return svc.UI, "http://127.0.0.1:" + port
}

// The real thing: render through the actual Chrome on this machine against
// the real handler. Skipped where no browser is installed; the measurements
// land as the widget's report either way.
func TestShootEndToEnd(t *testing.T) {
	chrome := findShootChrome()
	if chrome == "" {
		t.Skip("no Chrome/Chromium on this machine")
	}
	ui, _ := shootTestServer(t, "<!doctype html><html><head><style>.w{display:flex;flex-direction:column;height:100%;padding:var(--pad);color:var(--t1);font-family:var(--font);min-width:0}</style></head><body><div class=\"w\">天气 <b>18°</b></div></body></html>")
	outDir := filepath.Join(t.TempDir(), "shots")
	ctx, cancel := context.WithTimeout(context.Background(), shootBudget+30*time.Second)
	defer cancel()
	res, err := runShoot(ctx, ui, "weather", "status", "m", "light", outDir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "ok" || len(res.Shots) != 1 {
		t.Fatalf("res = %+v", res)
	}
	shot := res.Shots[0]
	if !shot.Measured {
		t.Fatalf("no measurement: %+v", shot)
	}
	if shot.OverflowX != 0 || shot.OverflowY != 0 || shot.Empty {
		t.Logf("overflow measured: %+v (the page may be fine but the browser disagrees)", shot)
	}
	if !shot.PNGSaved {
		t.Fatalf("PNGSaved = false, want true: %+v", shot)
	}
	if shot.ReportSaved {
		// The report must now satisfy task check's measurement line.
		wc, err := ui.WidgetCheck(ctx, "weather", "status")
		if err != nil {
			t.Fatal(err)
		}
		if len(wc.Sizes) != 1 || wc.Sizes[0].Measured != "pass" && wc.Sizes[0].Measured != "fail" {
			t.Fatalf("sizes after shoot = %+v", wc.Sizes)
		}
	}
	// The picture exists and is not empty.
	info, err := os.Stat(shot.PNG)
	if err != nil {
		t.Fatalf("screenshot missing: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("screenshot is empty")
	}
}

func TestShootRejectsInvalidMode(t *testing.T) {
	defer func(prev func() string) { service.ShootChromeFinder = prev }(service.ShootChromeFinder)
	service.ShootChromeFinder = func() string { return "" }
	dir := seedCheckApp(t, "<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class=\"w\">hi</div></body></html>")
	_, err := run(t, "widget", "shoot", "weather", "status", "--size", "m", "--mode", "sepia", "--out", filepath.Join(t.TempDir(), "shots"), "--data-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "sepia") {
		t.Fatalf("err = %v, want invalid_argument naming sepia", err)
	}
}

func TestShootHarnessEscapesSrc(t *testing.T) {
	h := shootHarnessHTML(`http://127.0.0.1:7700/w/a/b?x=">&`, 436, 212)
	if strings.Contains(h, `src="http://127.0.0.1:7700/w/a/b?x=">`) {
		t.Fatalf("unescaped src in harness:\n%s", h)
	}
	if !strings.Contains(h, `&#34;&gt;&amp;`) {
		t.Fatalf("expected HTML-escaped src in harness:\n%s", h)
	}
}

func TestShootJSONIsPureJSON(t *testing.T) {
	chrome := findShootChrome()
	if chrome == "" {
		t.Skip("no Chrome/Chromium on this machine")
	}
	dir := seedCheckApp(t, "<!doctype html><html><head><style>.w{display:flex;flex-direction:column;height:100%;padding:var(--pad);color:var(--t1);font-family:var(--font);min-width:0}</style></head><body><div class=\"w\">hi</div></body></html>")
	out, _ := run(t, "widget", "shoot", "weather", "status", "--size", "m", "--mode", "light", "--json", "--out", filepath.Join(t.TempDir(), "shots"), "--data-dir", dir)
	var parsed shootResult
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("--json output is not valid JSON (%v):\n%s", err, out)
	}
}

func TestShootChromeEnvOverridesTMPDIR(t *testing.T) {
	t.Setenv("TMPDIR", "/very/long/agent/workspace/tmp/dir")
	t.Setenv("HEARTH_KEEP_ENV", "yes")
	env := shootChromeEnv("/tmp")
	tmpdirCount := 0
	kept := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMPDIR=") {
			tmpdirCount++
			if kv != "TMPDIR=/tmp" {
				t.Fatalf("TMPDIR = %q, want TMPDIR=/tmp", kv)
			}
		}
		if kv == "HEARTH_KEEP_ENV=yes" {
			kept = true
		}
	}
	if tmpdirCount != 1 || !kept {
		t.Fatalf("tmpdirCount=%d kept=%v", tmpdirCount, kept)
	}
}

func TestShootServerDraftAndProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxied:" + r.URL.Path))
	}))
	defer upstream.Close()

	draft := []byte("<!doctype html><html><head></head><body>draft</body></html>")
	srvURL, shutdown, err := startShootServer(upstream.URL, draft, true)
	if err != nil {
		t.Fatal(err)
	}
	defer shutdown()

	// /_draft injects kit and uses previewSandboxCSP when previewOnly=true.
	resp, err := http.Get(srvURL + "/_draft?mode=dark&device=desktop")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "allow-popups-to-escape-sandbox") {
		t.Fatalf("preview draft CSP = %q", got)
	}
	if !strings.Contains(string(body), "/w/_kit/kit.css?mode=dark") {
		t.Fatalf("kit.css not injected: %s", body)
	}

	// /api/ reverse-proxies to Hearth upstream.
	resp2, err := http.Get(srvURL + "/api/apps/plex/integrations/p/proxy/identity")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if string(b2) != "proxied:/api/apps/plex/integrations/p/proxy/identity" {
		t.Fatalf("proxied body = %q", b2)
	}
}

func TestShootFileLintsCandidateWithoutRegistering(t *testing.T) {
	defer func(prev func() string) { service.ShootChromeFinder = prev }(service.ShootChromeFinder)
	service.ShootChromeFinder = func() string { return "" }
	dir := seedCheckApp(t, "<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class=\"w\">hi</div></body></html>")
	draft := filepath.Join(t.TempDir(), "draft.html")
	if err := os.WriteFile(draft, []byte(`<!doctype html><html><head><style>.a{color:#ff0000}</style></head><body>hi</body></html>`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "widget", "shoot", "weather", "--file", draft, "--size", "m", "--json", "--out", filepath.Join(t.TempDir(), "shots"), "--data-dir", dir)
	if err != nil {
		t.Fatalf("shoot --file failed: %v", err)
	}
	var parsed shootResult
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if parsed.Status != "pending_browser" || len(parsed.LintFindings) != 1 || parsed.LintFindings[0].Code != "hardcoded_color" {
		t.Fatalf("parsed = %+v", parsed)
	}
}
