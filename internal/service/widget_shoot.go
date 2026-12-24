package service

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
	"github.com/jcstrong/hearth/internal/widgetproxy"
)

// shootChromeCandidates is where Chrome/Chromium is looked for, PATH first,
// then the macOS application bundle.
var shootChromeCandidates = []string{
	"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
}

// ShootChromeFinder is the lookup WidgetShoot uses; exported so tests can pin or empty it.
var ShootChromeFinder = FindShootChrome

// FindShootChrome returns the path of a Chrome/Chromium on this machine, ""
// when there is none: the caller reports pending_browser instead of failing.
func FindShootChrome() string {
	for _, c := range shootChromeCandidates {
		if strings.ContainsRune(c, '/') {
			if _, err := os.Stat(c); err == nil {
				return c
			}
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

// ShootHarnessHTML is the page the headless browser opens: an iframe of the
// logical canvas holding the widget, and a pre below the fold that keeps the
// last measurement the widget's kit.js posted, so --dump-dom carries it out.
func ShootHarnessHTML(src string, w, h int) string {
	return `<!doctype html><meta charset="utf-8"><body style="margin:0">` +
		fmt.Sprintf(`<iframe src="%s" style="border:0;display:block" width="%d" height="%d"></iframe>`, html.EscapeString(src), w, h) +
		`<pre id="hearth-report" style="position:absolute;top:100%;left:0;margin:0"></pre>` +
		`<script>
var pre = document.getElementById('hearth-report');
window.addEventListener('message', function (e) {
  if (!e.data || e.data.type !== 'hearth:widget-report') return;
  pre.textContent = JSON.stringify(e.data);
});
</script>`
}

// ShootMsg is what kit.js measures, as the harness kept it.
type ShootMsg struct {
	Type         string `json:"type"`
	Size         string `json:"size"`
	Device       string `json:"device"`
	Viewport     string `json:"viewport"`
	OverflowX    int    `json:"overflow_x"`
	OverflowY    int    `json:"overflow_y"`
	Empty        bool   `json:"empty"`
	RuntimeError string `json:"runtime_error,omitempty"`
}

// shootReportRe cuts the kept measurement out of a dumped DOM. The DOM is
// HTML-serialized, so the JSON inside carries the usual entity escapes.
var shootReportRe = regexp.MustCompile(`(?s)<pre id="hearth-report"[^>]*>(.*?)</pre>`)

// ParseShootReport reads the measurement back out of a --dump-dom output;
// false when no report arrived (the page never loaded or never measured).
func ParseShootReport(dom string) (ShootMsg, bool) {
	m := shootReportRe.FindStringSubmatch(dom)
	if m == nil || m[1] == "" {
		return ShootMsg{}, false
	}
	text := m[1]
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'")
	var msg ShootMsg
	if err := json.Unmarshal([]byte(r.Replace(text)), &msg); err != nil {
		return ShootMsg{}, false
	}
	return msg, true
}

// ShootChromeEnv returns os.Environ() with TMPDIR forced to tmpRoot so
// Chrome's internal domain sockets never exceed 108 chars under long agent TMPDIRs.
func ShootChromeEnv(tmpRoot string) []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMPDIR=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "TMPDIR="+tmpRoot)
}

func runShootChrome(ctx context.Context, chrome string, args []string) (string, error) {
	c := exec.CommandContext(ctx, chrome, args...)
	c.Env = ShootChromeEnv(shortTempRoot())
	var stderr strings.Builder
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("timed out after %s", ShootBudget)
		}
		return "", fmt.Errorf("%s: %s", err, firstLine(stderr.String()))
	}
	return string(out), nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// ShootBudget bounds the whole shoot: every mode renders inside it, and a
// Chrome still running when it is up is killed by the command context.
const ShootBudget = 60 * time.Second

// WidgetShootShot is one size × mode rendering outcome.
type WidgetShootShot struct {
	Mode         string `json:"mode"`
	Size         string `json:"size"`
	Measured     bool   `json:"measured"`
	Pass         bool   `json:"pass"`
	OverflowX    int    `json:"overflow_x"`
	OverflowY    int    `json:"overflow_y"`
	Empty        bool   `json:"empty"`
	RuntimeError string `json:"runtime_error,omitempty"`
	PNG          string `json:"png"`
	PNGSaved     bool   `json:"png_saved"`
	ReportSaved  bool   `json:"report_saved"`
	ElapsedMS    int64  `json:"elapsed_ms"`
	Note         string `json:"note,omitempty"`
}

// WidgetShootResult is the structured result returned by WidgetShoot.
type WidgetShootResult struct {
	Status       string               `json:"status"` // ok | fail | pending_browser
	Pass         bool                 `json:"pass"`
	Browser      string               `json:"browser,omitempty"`
	Shots        []WidgetShootShot    `json:"shots"`
	LintFindings []widgetlint.Finding `json:"lint_findings,omitempty"`
	Error        string               `json:"error,omitempty"`
}

// WidgetShootOptions configures a headless Chrome widget measurement & screenshot run.
type WidgetShootOptions struct {
	AppID   string
	Name    string
	Size    string
	Sizes   []string
	Mode    string
	Modes   []string
	OutDir  string
	File    string
	HTML    string
	Preview bool
	WaitMS  int
}

// WidgetShoot renders a registered widget or a local/inline HTML draft in
// headless Chrome, collects kit.js overflow measurements, saves PNG screenshots,
// and persists measurements for registered card widgets.
func (s *UIService) WidgetShoot(ctx context.Context, opt WidgetShootOptions) (*WidgetShootResult, error) {
	res := &WidgetShootResult{Status: "ok", Shots: []WidgetShootShot{}}
	if opt.WaitMS <= 0 {
		opt.WaitMS = 6000
	}
	if opt.OutDir == "" {
		if s.d.DataDir != "" {
			opt.OutDir = filepath.Join(s.d.DataDir, "shots")
		} else {
			opt.OutDir = "hearth-shots"
		}
	}
	if opt.File != "" && opt.HTML != "" {
		return nil, herr.New("invalid_argument", "cannot pass both file and html", "pass either file or html, not both")
	}

	isDraft := opt.File != "" || opt.HTML != ""
	if !isDraft && (opt.AppID == "" || opt.Name == "") {
		return nil, herr.New("invalid_argument", "requires app_id and name unless file or html is set", "pass app_id and name, or file / html")
	}

	var rawSizes []string
	if len(opt.Sizes) > 0 {
		rawSizes = append(rawSizes, opt.Sizes...)
	} else if opt.Size != "" {
		rawSizes = []string{opt.Size}
	}

	var draftHTML []byte
	var previewOnly bool
	var orient string
	var targetSizes []uikit.Size

	if isDraft {
		var filename string
		if opt.File != "" {
			raw, err := os.ReadFile(opt.File)
			if err != nil {
				return nil, herr.Wrap(err, "not_found", "cannot read "+opt.File, "pass a readable .html file")
			}
			draftHTML = raw
			filename = filepath.Base(opt.File)
		} else {
			draftHTML = []byte(opt.HTML)
			filename = "index.html"
		}
		previewOnly = opt.Preview
		if opt.AppID != "" {
			if app, err := s.HomeApp(ctx, opt.AppID); err == nil {
				orient = app.PreviewOrientation
			}
		}
		lintOpt := widgetlint.Options{Preview: previewOnly, PreviewOrientation: orient}
		if !previewOnly {
			if len(rawSizes) == 0 {
				rawSizes = []string{"m"}
			}
			for _, rs := range rawSizes {
				sz := uikit.Size(rs)
				if !sz.Valid() || sz == uikit.SizeIcon {
					return nil, herr.New("invalid_size", fmt.Sprintf("size %q is invalid", rs), "use s, m, l or xl")
				}
				targetSizes = append(targetSizes, sz)
			}
			lintOpt.Sizes = targetSizes
		}
		res.LintFindings = widgetlint.HTML(filename, draftHTML, lintOpt)
	} else {
		wc, err := s.WidgetCheck(ctx, opt.AppID, opt.Name)
		if err != nil {
			return nil, err
		}
		if wc.Lint != nil && len(wc.Lint.Findings) > 0 {
			res.LintFindings = append(res.LintFindings, wc.Lint.Findings...)
		}
		previewOnly = len(wc.Sizes) == 0
		declared := map[string]bool{}
		for _, s := range wc.Sizes {
			declared[s.Size] = true
		}
		if previewOnly {
			if app, aerr := s.HomeApp(ctx, opt.AppID); aerr == nil {
				orient = app.PreviewOrientation
			}
		} else {
			if len(rawSizes) == 0 {
				for _, ds := range wc.Sizes {
					targetSizes = append(targetSizes, uikit.Size(ds.Size))
				}
			} else {
				for _, rs := range rawSizes {
					sz := uikit.Size(rs)
					if !sz.Valid() || sz == uikit.SizeIcon {
						return nil, herr.New("invalid_size", fmt.Sprintf("size %q is invalid", rs), "use s, m, l or xl")
					}
					if !declared[string(sz)] {
						return nil, herrNewSizeNotDeclared(rs, sizeListKeys(declared))
					}
					targetSizes = append(targetSizes, sz)
				}
			}
		}
	}

	modes, err := resolveShootModes(opt.Mode, opt.Modes)
	if err != nil {
		return nil, err
	}

	chrome := ShootChromeFinder()
	if chrome == "" {
		res.Status = "pending_browser"
		res.Pass = false
		return res, nil
	}
	res.Browser = chrome
	base := s.LoopbackBase(ctx)
	if err := os.MkdirAll(opt.OutDir, 0o755); err != nil {
		return nil, err
	}

	srvURL, shutdown, err := StartShootServer(base, draftHTML, previewOnly)
	if err != nil {
		return nil, err
	}
	defer shutdown()

	ctx, cancel := context.WithTimeout(ctx, ShootBudget)
	defer cancel()

	filePrefix := opt.AppID + "-" + opt.Name
	if isDraft && (opt.AppID == "" || opt.Name == "") {
		if opt.File != "" {
			filePrefix = strings.TrimSuffix(filepath.Base(opt.File), filepath.Ext(opt.File))
		} else {
			filePrefix = "draft"
		}
	}

	type shootJob struct {
		sizeTag string
		w, h    int
		mode    string
	}
	var jobs []shootJob
	if previewOnly {
		w, h := 420, 712
		if orient == "landscape" {
			w, h = 1160, 720
		}
		for _, m := range modes {
			jobs = append(jobs, shootJob{sizeTag: "preview", w: w, h: h, mode: m})
		}
	} else {
		for _, sz := range targetSizes {
			w, h := widgetlint.Canvas(sz)
			for _, m := range modes {
				jobs = append(jobs, shootJob{sizeTag: string(sz), w: w, h: h, mode: m})
			}
		}
	}

	shots := make([]WidgetShootShot, len(jobs))
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Add(1)
		go func(idx int, j shootJob) {
			defer wg.Done()
			start := time.Now()
			q := "device=desktop&mode=" + j.mode
			if !previewOnly {
				q = "size=" + j.sizeTag + "&" + q
			}
			var pagePath string
			if isDraft {
				pagePath = "/_draft?" + q
			} else {
				pagePath = "/w/" + url.PathEscape(opt.AppID) + "/" + opt.Name + "?" + q
			}
			harnessURL := srvURL + "/_harness?src=" + url.QueryEscape(pagePath) + "&w=" + shootItoa(j.w) + "&h=" + shootItoa(j.h)
			shot := WidgetShootShot{
				Mode: j.mode,
				Size: j.sizeTag,
				PNG:  filepath.Join(opt.OutDir, filePrefix+"-"+j.sizeTag+"-"+j.mode+".png"),
			}
			msg, perr := shootRender(ctx, chrome, harnessURL, j.w, j.h, opt.WaitMS, shot.PNG)
			shot.ElapsedMS = time.Since(start).Milliseconds()
			if _, serr := os.Stat(shot.PNG); serr == nil {
				shot.PNGSaved = true
			}
			if perr != nil {
				shot.Note = perr.Error()
				shots[idx] = shot
				return
			}
			shot.Measured = true
			shot.OverflowX, shot.OverflowY, shot.Empty = msg.OverflowX, msg.OverflowY, msg.Empty
			shot.RuntimeError = msg.RuntimeError
			shot.Pass = !msg.Empty && msg.OverflowX == 0 && msg.OverflowY == 0 && msg.RuntimeError == ""
			if !isDraft && !previewOnly && msg.Size != "" {
				ox, oy, empty := msg.OverflowX, msg.OverflowY, msg.Empty
				dev := msg.Device
				if dev == "" {
					dev = "desktop"
				}
				n, serr := s.SaveWidgetReports(ctx, opt.AppID, opt.Name, []WidgetReportIn{{
					Size: msg.Size, Device: dev, Viewport: msg.Viewport,
					OverflowX: &ox, OverflowY: &oy, Empty: &empty,
				}})
				shot.ReportSaved = serr == nil && n == 1
				if serr != nil {
					shot.Note = "save report failed: " + serr.Error()
				}
			}
			shots[idx] = shot
		}(i, job)
	}
	wg.Wait()

	allPassed := len(shots) > 0
	for _, shot := range shots {
		if !shot.Measured {
			res.Status = "fail"
			allPassed = false
		} else if !shot.Pass {
			allPassed = false
		}
		res.Shots = append(res.Shots, shot)
	}
	res.Pass = res.Status == "ok" && len(res.LintFindings) == 0 && allPassed
	return res, nil
}

func resolveShootModes(mode string, modes []string) ([]string, error) {
	if len(modes) == 0 {
		switch mode {
		case "", "both":
			return []string{"light", "dark"}, nil
		case "light":
			return []string{"light"}, nil
		case "dark":
			return []string{"dark"}, nil
		default:
			return nil, herr.New("invalid_argument", fmt.Sprintf("unknown mode %q", mode), "use light, dark or both")
		}
	}
	seen := map[string]bool{}
	var out []string
	add := func(m string) {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	for _, m := range modes {
		switch m {
		case "both":
			add("light")
			add("dark")
		case "light", "dark":
			add(m)
		default:
			return nil, herr.New("invalid_argument", fmt.Sprintf("unknown mode %q", m), "use light, dark or both")
		}
	}
	return out, nil
}

// StartShootServer starts a same-origin loopback proxy for headless Chrome:
// /_harness frames the target page, /_draft serves draft candidates, and
// /w/ + /api/ reverse-proxy directly to Hearth's loopback address (no HTTP_PROXY).
func StartShootServer(hearthBase string, draftHTML []byte, previewOnly bool) (string, func(), error) {
	target, err := url.Parse(hearthBase)
	if err != nil {
		return "", nil, err
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{Proxy: nil}

	mux := http.NewServeMux()
	mux.HandleFunc("/_harness", func(w http.ResponseWriter, r *http.Request) {
		src := r.URL.Query().Get("src")
		if src == "" {
			src = "/_draft"
		}
		wpx, hpx := 436, 212
		fmt.Sscan(r.URL.Query().Get("w"), &wpx)
		fmt.Sscan(r.URL.Query().Get("h"), &hpx)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(ShootHarnessHTML(src, wpx, hpx)))
	})
	if len(draftHTML) > 0 {
		mux.HandleFunc("/_draft", func(w http.ResponseWriter, r *http.Request) {
			mode := r.URL.Query().Get("mode")
			if mode == "" {
				mode = "light"
			}
			device := r.URL.Query().Get("device")
			if device == "" {
				device = "desktop"
			}
			kitHref := "/w/_kit/kit.css?mode=" + url.QueryEscape(mode) + "&device=" + url.QueryEscape(device) + "&v=0"
			body := widgetproxy.InjectKit(draftHTML, kitHref)
			csp := "sandbox allow-scripts"
			if previewOnly {
				csp = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation"
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", csp)
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(body)
		})
	}
	mux.Handle("/w/", proxy)
	mux.Handle("/api/", proxy)
	mux.Handle("/apps/", proxy)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), func() { _ = srv.Close() }, nil
}

func shootRender(ctx context.Context, chrome, harnessURL string, w, h, waitMS int, png string) (ShootMsg, error) {
	tmp, err := os.MkdirTemp(shortTempRoot(), "hs")
	if err != nil {
		return ShootMsg{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	common := []string{
		"--headless=new", "--disable-gpu", "--no-first-run", "--hide-scrollbars",
		"--no-proxy-server", "--disable-site-isolation-trials",
		"--user-data-dir=" + filepath.Join(tmp, "p"),
		"--window-size=" + shootItoa(w) + "," + shootItoa(h),
	}
	budget := "--virtual-time-budget=" + shootItoa(waitMS)
	args := append(append([]string{}, common...), budget, "--dump-dom", "--screenshot="+png, harnessURL)
	dom, err := runShootChrome(ctx, chrome, args)
	if err != nil {
		return ShootMsg{}, err
	}
	if _, serr := os.Stat(png); serr != nil {
		args = append(append([]string{}, common...), budget, "--screenshot="+png, harnessURL)
		if _, serr := runShootChrome(ctx, chrome, args); serr != nil {
			return ShootMsg{}, serr
		}
	}
	msg, ok := ParseShootReport(dom)
	if !ok {
		return ShootMsg{}, fmt.Errorf("%s", i18n.T(i18n.Resolve(ctx, ""), "widget.shoot.noReport", harnessURL))
	}
	return msg, nil
}

func shortTempRoot() string {
	if _, err := os.Stat("/tmp"); err == nil {
		return "/tmp"
	}
	return os.TempDir()
}

func shootItoa(v int) string { return fmt.Sprint(v) }

func herrNewSizeNotDeclared(size, declared string) error {
	return herr.New("invalid_size", fmt.Sprintf("size %q is not one the widget declares", size),
		"pick one of: "+declared)
}

func sizeListKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return strings.Join(keys, ", ")
}
