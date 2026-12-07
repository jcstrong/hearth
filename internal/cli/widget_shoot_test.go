package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/api"
	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/hoststat"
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
	return shootStandIn(t, svc, dir)
}

// shootStandIn is the server half of shootTestServer for any service: the
// real API handler over an httptest listener, and the service's loopback
// address pointed at it.
func shootStandIn(t *testing.T, svc *service.Services, dir string) (*service.UIService, string) {
	t.Helper()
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

func writeFakeShootChrome(t *testing.T, reportJSON string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fake-chrome")
	dom := `<html><body><pre id="hearth-report">` + reportJSON + `</pre></body></html>`
	script := "#!/bin/sh\n" +
		"for arg in \"$@\"; do\n" +
		"  case \"$arg\" in\n" +
		"    --screenshot=*) touch \"${arg#--screenshot=}\" ;;\n" +
		"  esac\n" +
		"done\n" +
		"cat <<'EOF'\n" + dom + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestShootChromeFailuresExitCode1(t *testing.T) {
	cases := []struct {
		name   string
		html   string
		report string
	}{
		{
			name:   "overflow",
			html:   `<!doctype html><html><head><style>.w{color:var(--t1)}</style></head><body>ok</body></html>`,
			report: `{"type":"hearth:widget-report","size":"m","device":"desktop","viewport":"436x212","overflow_x":0,"overflow_y":12,"empty":false}`,
		},
		{
			name:   "empty",
			html:   `<!doctype html><html><head><style>.w{color:var(--t1)}</style></head><body>ok</body></html>`,
			report: `{"type":"hearth:widget-report","size":"m","device":"desktop","viewport":"436x212","overflow_x":0,"overflow_y":0,"empty":true}`,
		},
		{
			name:   "runtime_error",
			html:   `<!doctype html><html><head><style>.w{color:var(--t1)}</style></head><body>ok</body></html>`,
			report: `{"type":"hearth:widget-report","size":"m","device":"desktop","viewport":"436x212","overflow_x":0,"overflow_y":0,"empty":false,"runtime_error":"ReferenceError: x is not defined"}`,
		},
		{
			name:   "lint_findings_with_clean_shot",
			html:   `<!doctype html><html><head><style>.w{color:#ff0000}</style></head><body>ok</body></html>`,
			report: `{"type":"hearth:widget-report","size":"m","device":"desktop","viewport":"436x212","overflow_x":0,"overflow_y":0,"empty":false}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func(prev func() string) { service.ShootChromeFinder = prev }(service.ShootChromeFinder)
			fake := writeFakeShootChrome(t, tc.report)
			service.ShootChromeFinder = func() string { return fake }

			dir := seedCheckApp(t, tc.html)
			draft := filepath.Join(t.TempDir(), "draft.html")
			if err := os.WriteFile(draft, []byte(tc.html), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := run(t, "widget", "shoot", "weather", "--file", draft, "--size", "m", "--mode", "light", "--json", "--out", filepath.Join(t.TempDir(), "shots"), "--data-dir", dir)
			var ee exitError
			if !errors.As(err, &ee) || ee.code != 1 {
				t.Fatalf("err = %v, want exitError{code:1}; out=%s", err, out)
			}
			var parsed shootResult
			if uerr := json.Unmarshal([]byte(out), &parsed); uerr != nil {
				t.Fatalf("invalid json: %v\n%s", uerr, out)
			}
			if parsed.Pass {
				t.Fatalf("expected Pass=false: %+v", parsed)
			}
		})
	}
}

func TestShootRealChromeInnerOverflowRuntimeErrorScaffoldsAndBuiltins(t *testing.T) {
	chrome := findShootChrome()
	if chrome == "" {
		t.Skip("no Chrome/Chromium on this machine")
	}

	ui, _ := shootTestServer(t, `<!doctype html><html><head><style>.w{display:flex;flex-direction:column;height:100%;padding:var(--pad);color:var(--t1);font-family:var(--font);min-width:0}</style></head><body><div class="w">ok</div></body></html>`)
	ctx, cancel := context.WithTimeout(context.Background(), shootBudget*2)
	defer cancel()

	// 1. Inner vertical overflow in overflow:hidden container is caught.
	innerOverflowHTML := `<!doctype html><html><head><style>
.w{display:flex;flex-direction:column;height:100%;padding:var(--pad);color:var(--t1)}
.box{height:50px;overflow:hidden;line-height:20px}
</style></head><body><div class="w"><div class="box">line1<br>line2<br>line3<br>line4<br>line5</div></div></body></html>`
	res, err := ui.WidgetShoot(ctx, service.WidgetShootOptions{
		AppID: "weather", Sizes: []string{"m"}, Modes: []string{"light"},
		HTML: innerOverflowHTML, OutDir: filepath.Join(t.TempDir(), "shots"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pass || len(res.Shots) != 1 || res.Shots[0].OverflowY <= 0 {
		t.Fatalf("expected inner overflow_y > 0 and Pass=false, got %+v", res)
	}

	// 2. Guarded containers (data-clip, line-clamp, ellipsis, <=10px bar) are skipped.
	guardedHTML := `<!doctype html><html><head><style>
.w{display:flex;flex-direction:column;gap:4px;height:100%;padding:var(--pad);color:var(--t1)}
.clip{height:20px;overflow:hidden}
.clamp{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;line-height:16px}
.ell{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;height:18px;line-height:18px}
.bar{height:5px;overflow:hidden}
</style></head><body><div class="w">
<div class="clip" data-clip>a<br>b<br>c</div>
<div class="clamp">one two three four five six seven eight nine ten eleven twelve thirteen fourteen</div>
<div class="ell">very long single line text that overflows horizontally</div>
<div class="bar"><b></b></div>
</div></body></html>`
	res, err = ui.WidgetShoot(ctx, service.WidgetShootOptions{
		AppID: "weather", Sizes: []string{"m"}, Modes: []string{"light"},
		HTML: guardedHTML, OutDir: filepath.Join(t.TempDir(), "shots"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pass || len(res.Shots) != 1 || res.Shots[0].OverflowY != 0 {
		t.Fatalf("guarded containers should pass with overflow_y=0, got %+v", res)
	}

	// 3. Uncaught JS runtime error is captured.
	errHTML := `<!doctype html><html><head><style>.w{color:var(--t1)}</style></head><body><div class="w">ok</div><script>nonExistentFunctionCall();</script></body></html>`
	res, err = ui.WidgetShoot(ctx, service.WidgetShootOptions{
		AppID: "weather", Sizes: []string{"m"}, Modes: []string{"light"},
		HTML: errHTML, OutDir: filepath.Join(t.TempDir(), "shots"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pass || len(res.Shots) != 1 || res.Shots[0].RuntimeError == "" {
		t.Fatalf("expected runtime_error to be captured and Pass=false, got %+v", res)
	}

	// 4. All 4 scaffolds pass real Chrome rendering.
	for _, sz := range []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL} {
		sc := service.WidgetScaffold(sz, "weather", "api")
		res, err := ui.WidgetShoot(ctx, service.WidgetShootOptions{
			AppID: "weather", Sizes: []string{string(sz)}, Modes: []string{"light"},
			HTML: sc, OutDir: filepath.Join(t.TempDir(), "shots"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Pass {
			t.Fatalf("scaffold %s failed real Chrome shoot: %+v", sz, res)
		}
	}

	// 5. Builtin cards (system/overview, containers/summary) render with 0 runtime errors and 0 overflow.
	for _, tc := range []struct {
		app, widget string
		sizes       []string
	}{
		{"system", "overview", []string{"s", "m", "l", "xl"}},
		{"containers", "summary", []string{"m", "l"}},
	} {
		fsys, name, ok := builtin.WidgetPage(tc.app, tc.widget)
		if !ok {
			t.Fatalf("builtin widget %s/%s not found", tc.app, tc.widget)
		}
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		res, err := ui.WidgetShoot(ctx, service.WidgetShootOptions{
			Sizes: tc.sizes, Modes: []string{"light"},
			HTML: string(raw), OutDir: filepath.Join(t.TempDir(), "shots"),
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, shot := range res.Shots {
			if !shot.Measured || shot.OverflowX != 0 || shot.OverflowY != 0 || shot.Empty || shot.RuntimeError != "" {
				t.Fatalf("builtin %s/%s (%s) failed real Chrome check: %+v", tc.app, tc.widget, shot.Size, shot)
			}
		}
	}
}

// fullHost is the machine as a collector that has run for a while hands it to
// the official apps: the frame it was given, as often as it is asked.
type fullHost struct{ frame *hoststat.Frame }

func (h *fullHost) Latest() *hoststat.Frame { return h.frame }
func (h *fullHost) Running() bool           { return true }
func (h *fullHost) Run(context.Context)     {}

// fullFrame is a frame in which every block of the two official cards has
// something to lay out: rates, a history long enough for the 5-minute curves,
// five mounts with one nearly full and one of a size the formatting prints
// wide, containers in several states. The values are generic.
func fullFrame(now time.Time) *hoststat.Frame {
	f64 := func(v float64) *float64 { return &v }
	u64 := func(v uint64) *uint64 { return &v }
	usage := func(total, used uint64, pct float64) *hoststat.Usage {
		return &hoststat.Usage{Total: total, Used: used, Free: total - used, Percent: pct}
	}
	const mib, gib = 1 << 20, 1 << 30
	hist := make([]hoststat.Point, 0, 60)
	for i := 0; i < 60; i++ {
		hist = append(hist, hoststat.Point{
			At: now.Add(time.Duration(i-59) * 5 * time.Second), CPU: float64(18 + (i*7)%57), Mem: float64(61 + (i*3)%9),
		})
	}
	container := func(name, state string, current uint64) hoststat.Container {
		return hoststat.Container{
			ID: name, Name: name, Image: "example/" + name + ":1", State: state,
			Memory: &hoststat.ContainerMemory{Current: current, Anon: current / 2, InactiveFile: current / 8, Limit: 2 * gib},
		}
	}
	return &hoststat.Frame{
		At: now, Supported: true, Hostname: "nas",
		CPU:     hoststat.CPU{Cores: 4, Model: "Example CPU E1234 @ 2.40GHz", Percent: f64(37.4)},
		Memory:  usage(16*gib, 11*gib+300*mib, 69.8),
		Load:    &hoststat.Load{Load1: 1.23, Load5: 0.98, Load15: 0.76},
		Uptime:  u64(80*86400 + 11*3600 + 25*60),
		System:  hoststat.System{OS: "Linux 6.8.0", Kernel: "6.8.0-generic", Arch: "x86_64"},
		Docker:  &hoststat.Docker{State: hoststat.DockerOK},
		History: hist,
		Disks: hoststat.Disks{
			Mounts: []hoststat.Disk{
				{Mount: "/", Device: "/dev/sda2", FSType: "ext4", Usage: usage(120*gib, 104*gib, 86.6)},
				{Mount: "/boot/efi", Device: "/dev/sda1", FSType: "vfat", Usage: usage(1*gib, 6*mib, 0.6)},
				{Mount: "/mnt/data", Device: "/dev/sdb1", FSType: "ext4", Usage: usage(3*1024*gib, 2*1024*gib+220*gib, 83.3)},
				{Mount: "/mnt/backup", Device: "/dev/sdc1", FSType: "ext4", Usage: usage(1<<50, 0, 0)},
				{Mount: "/mnt/media", Device: "/dev/sdd1", FSType: "ext4", Usage: usage(4*1024*gib, 3*1024*gib+850*gib, 95)},
			},
			Read: f64(66.13 * mib), Write: f64(90.11 * mib),
		},
		Net:        hoststat.Net{Interfaces: []string{"enp3s0"}, Rx: f64(24.56 * mib), Tx: f64(158 * 1024)},
		Containers: &hoststat.Containers{List: []hoststat.Container{container("web", "running", 620*mib), container("database", "running", 356*mib), container("cache", "running", 232*mib), container("worker", "restarting", 0), container("old-backup-job", "exited", 0)}},
	}
}

// The official cards drawn from a full frame, in real Chrome. On a machine
// without /proc the machine status card shows its「读不到 /proc」page, so the
// check above never lays out the blocks that only data brings in — and both
// of its cards once overflowed only there: the m cells held more than their
// content box, and the end dot of the l curve was placed against the whole
// card and hung 2.5px past its right edge. Skipped where no browser is
// installed.
func TestShootRealChromeBuiltinCardsWithAFullFrame(t *testing.T) {
	chrome := findShootChrome()
	if chrome == "" {
		t.Skip("no Chrome/Chromium on this machine")
	}
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, DataDir: dir, HostMetrics: &fullHost{frame: fullFrame(time.Now())}})
	ui, _ := shootStandIn(t, svc, dir)
	ctx, cancel := context.WithTimeout(context.Background(), shootBudget*4)
	defer cancel()

	for _, tc := range []struct {
		app, widget string
		sizes       []string
	}{
		{"system", "overview", []string{"s", "m", "l", "xl"}},
		{"containers", "summary", []string{"m", "l"}},
	} {
		fsys, name, ok := builtin.WidgetPage(tc.app, tc.widget)
		if !ok {
			t.Fatalf("builtin widget %s/%s not found", tc.app, tc.widget)
		}
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"light", "dark"} {
			res, err := ui.WidgetShoot(ctx, service.WidgetShootOptions{
				Sizes: tc.sizes, Modes: []string{mode},
				HTML: string(raw), OutDir: filepath.Join(t.TempDir(), "shots"),
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Shots) != len(tc.sizes) {
				t.Fatalf("builtin %s/%s (%s): %d shots, want %d", tc.app, tc.widget, mode, len(res.Shots), len(tc.sizes))
			}
			for _, shot := range res.Shots {
				if !shot.Measured || shot.OverflowX != 0 || shot.OverflowY != 0 || shot.Empty || shot.RuntimeError != "" {
					t.Fatalf("builtin %s/%s (%s %s) failed with a full frame: %+v", tc.app, tc.widget, shot.Size, mode, shot)
				}
			}
		}
	}
}

// shortFrame is one frame of a card below the logical canvas: the size it
// lays out for, the frame's pixels and the tier the kit is served for.
type shortFrame struct {
	size string
	w, h int
	tier string
}

// shortFrames are the heights at which the machine status card changes its
// layout between the smallest cell the grid allows and the logical canvas:
// the one-row nano tiers of the m card, the compact m card with disk and
// network on one line each, the compact one with two, and the l card without
// its curve, with a disk row and at the height where a second row once
// squeezed the curve. A home screen reports whatever height its cells give
// the card, so these are the layouts a phone in landscape or a split view
// really gets.
var shortFrames = []shortFrame{
	{"m", 196, 92, "desktop"}, {"m", 228, 108, "desktop"}, {"m", 300, 150, "desktop"},
	{"m", 332, 160, "desktop"}, {"m", 372, 180, "desktop"}, {"m", 388, 188, "desktop"},
	{"m", 276, 132, "phone"}, {"m", 339, 163, "phone"}, {"m", 367, 178, "phone"},
	{"l", 228, 228, "desktop"}, {"l", 276, 276, "desktop"}, {"l", 292, 292, "desktop"},
	{"l", 348, 348, "desktop"}, {"l", 284, 284, "phone"},
}

// The machine status card below the logical canvas, rendered the way
// `hearth widget shoot` renders: the production harness holds the page at the
// frame's size, one headless Chrome opens it with the shoot's flags, and the
// measurement kit.js posts is read back. The cards chose their tiers by
// numbers smaller than what the stylesheet draws, so at these heights content
// was cut off by cells, and the l curve by its own card. Skipped where no
// browser is installed.
func TestShootRealChromeBuiltinCardsAtShortHeights(t *testing.T) {
	chrome := findShootChrome()
	if chrome == "" {
		t.Skip("no Chrome/Chromium on this machine")
	}
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, DataDir: dir, HostMetrics: &fullHost{frame: fullFrame(time.Now())}})
	_, base := shootStandIn(t, svc, dir)
	fsys, name, ok := builtin.WidgetPage("system", "overview")
	if !ok {
		t.Fatal("builtin widget system/overview not found")
	}
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		t.Fatal(err)
	}
	srvURL, shutdown, err := startShootServer(base, raw, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(shutdown)

	// Four browsers at a time, as a shoot of several sizes and modes runs them.
	// Each frame gets the shoot's own budget: on a loaded machine a browser
	// starts slowly, and one deadline for all of them cut the later ones off.
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, f := range shortFrames {
		wg.Add(1)
		go func(f shortFrame) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			ctx, cancel := context.WithTimeout(context.Background(), shootBudget)
			defer cancel()
			msg, err := shootChromeOnce(ctx, chrome, srvURL, f)
			switch {
			case err != nil:
				t.Errorf("system/overview at %dx%d (%s): %v", f.w, f.h, f.tier, err)
			case msg.OverflowX != 0 || msg.OverflowY != 0 || msg.Empty || msg.RuntimeError != "":
				t.Errorf("system/overview at %dx%d (%s) overflows: %+v", f.w, f.h, f.tier, msg)
			}
		}(f)
	}
	wg.Wait()
}

// shootChromeOnce is `hearth widget shoot` for a frame of any size: the draft
// page the shoot server holds, framed at w×h by the harness, opened once by
// headless Chrome, and the measurement kit.js posted read out of the DOM.
func shootChromeOnce(ctx context.Context, chrome, srvURL string, f shortFrame) (service.ShootMsg, error) {
	root := shootTempRoot()
	tmp, err := os.MkdirTemp(root, "hs-")
	if err != nil {
		return service.ShootMsg{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	src := url.QueryEscape("/_draft?size=" + f.size + "&device=" + f.tier + "&mode=light")
	harness := srvURL + "/_harness?src=" + src + "&w=" + strconv.Itoa(f.w) + "&h=" + strconv.Itoa(f.h)
	// The window is never smaller than 600×400. In a window under about 150px
	// high Chrome spends the whole virtual-time budget before the page's data
	// request answers, and the card is measured on its skeleton. The frame
	// keeps its own size whatever the window, so the layout is the same.
	ww, wh := f.w, f.h
	if ww < 600 {
		ww = 600
	}
	if wh < 400 {
		wh = 400
	}
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-first-run", "--hide-scrollbars", "--no-proxy-server",
		"--disable-site-isolation-trials", "--user-data-dir="+filepath.Join(tmp, "p"),
		"--window-size="+strconv.Itoa(ww)+","+strconv.Itoa(wh),
		"--virtual-time-budget=6000", "--dump-dom", harness)
	cmd.Env = shootChromeEnv(root)
	out, err := cmd.Output()
	if err != nil {
		return service.ShootMsg{}, err
	}
	msg, ok := parseShootReport(string(out))
	if !ok {
		return service.ShootMsg{}, fmt.Errorf("no measurement for %s at %dx%d", f.size, f.w, f.h)
	}
	return msg, nil
}

// shootTempRoot is where the shoot keeps Chrome's profile directory: a short
// path, because Chrome's internal sockets do not survive a long TMPDIR.
func shootTempRoot() string {
	if _, err := os.Stat("/tmp"); err == nil {
		return "/tmp"
	}
	return os.TempDir()
}
