package cli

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

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
	"github.com/jcstrong/hearth/internal/widgetproxy"
)

// `hearth widget shoot` renders one widget page in a real Chrome/Chromium on
// this machine: a screenshot per mode plus the overflow numbers kit.js
// measured, which go back through the service as the report a browser would
// have posted, so `task check` sees the measurement. There is no MCP tool:
// the point is a picture on disk, which only the CLI can leave behind.

// shootChromeCandidates is where a Chrome is looked for, PATH first, then
// the macOS application bundle.
var shootChromeCandidates = []string{
	"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
}

// shootChromeFinder is the lookup runShoot uses; a variable so the tests
// can pin or empty it.
var shootChromeFinder = findShootChrome

// findShootChrome returns the path of a Chrome/Chromium on this machine, ""
// when there is none: the caller reports PENDING instead of failing.
func findShootChrome() string {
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

// shootHarnessHTML is the page the headless browser opens: an iframe of the
// logical canvas holding the widget, and a pre below the fold that keeps the
// last measurement the widget's kit.js posted, so --dump-dom carries it out.
func shootHarnessHTML(src string, w, h int) string {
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

// shootMsg is what kit.js measures, as the harness kept it.
type shootMsg struct {
	Type      string `json:"type"`
	Size      string `json:"size"`
	Device    string `json:"device"`
	Viewport  string `json:"viewport"`
	OverflowX int    `json:"overflow_x"`
	OverflowY int    `json:"overflow_y"`
	Empty     bool   `json:"empty"`
}

// shootReportRe cuts the kept measurement out of a dumped DOM. The DOM is
// HTML-serialized, so the JSON inside carries the usual entity escapes.
var shootReportRe = regexp.MustCompile(`(?s)<pre id="hearth-report"[^>]*>(.*?)</pre>`)

// parseShootReport reads the measurement back out of a --dump-dom output;
// false when no report arrived (the page never loaded or never measured).
func parseShootReport(dom string) (shootMsg, bool) {
	m := shootReportRe.FindStringSubmatch(dom)
	if m == nil || m[1] == "" {
		return shootMsg{}, false
	}
	text := m[1]
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'")
	var msg shootMsg
	if err := json.Unmarshal([]byte(r.Replace(text)), &msg); err != nil {
		return shootMsg{}, false
	}
	return msg, true
}

// shootChromeEnv returns os.Environ() with TMPDIR forced to tmpRoot so
// Chrome's internal domain sockets never exceed 108 chars under long agent TMPDIRs.
func shootChromeEnv(tmpRoot string) []string {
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

// runShootChrome runs one headless invocation and returns its stdout (--dump-dom).
func runShootChrome(ctx context.Context, chrome string, args []string) (string, error) {
	c := exec.CommandContext(ctx, chrome, args...)
	c.Env = shootChromeEnv(shortTempRoot())
	var stderr strings.Builder
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("timed out after %s", shootBudget)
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

// shootBudget bounds the whole shoot: every mode renders inside it, and a
// Chrome still running when it is up is killed by the command context.
const shootBudget = 60 * time.Second

// shootShot is one mode's outcome.
type shootShot struct {
	Mode        string `json:"mode"`
	Size        string `json:"size"`
	Measured    bool   `json:"measured"`
	Pass        bool   `json:"pass"`
	OverflowX   int    `json:"overflow_x"`
	OverflowY   int    `json:"overflow_y"`
	Empty       bool   `json:"empty"`
	PNG         string `json:"png"`
	PNGSaved    bool   `json:"png_saved"`
	ReportSaved bool   `json:"report_saved"`
	ElapsedMS   int64  `json:"elapsed_ms"`
	Note        string `json:"note,omitempty"`
}

type shootResult struct {
	Status       string               `json:"status"` // ok | fail | pending_browser
	Browser      string               `json:"browser,omitempty"`
	Shots        []shootShot          `json:"shots"`
	LintFindings []widgetlint.Finding `json:"lint_findings,omitempty"`
	Error        string               `json:"error,omitempty"`
}

type shootOptions struct {
	AppID   string
	Name    string
	Size    string
	Mode    string
	OutDir  string
	File    string
	Preview bool
	WaitMS  int
}

func newWidgetShootCmd(cfg *config.Config) *cobra.Command {
	var size, mode, outDir, filePath string
	var asJSON, preview bool
	var waitMS int
	cmd := &cobra.Command{
		Use:   "shoot <app_id> <name>",
		Short: "Render a widget page in this machine's Chrome: screenshot and measured overflow, stored as the real-browser report",
		Long: `Render one widget page the way a browser on this machine sees it. For
every mode (light, dark or both) a headless Chrome loads the hosted page in
a frame of its logical canvas, kit.js measures overflow and emptiness, the
numbers go back through the service as the widget's report (so hearth task
check sees the measurement), and a screenshot lands in --out.

Pass --file ./draft.html to render and lint a local candidate file without
registering it or creating a change record.

Found no Chrome/Chromium? The command prints PENDING and exits 0: ask the
user to open the home screen once instead. Needs hearth serve running.

  hearth widget shoot weather status-m --size m --mode both
  hearth widget shoot weather status-m --size m --file ./status-m.html`,
		Args: cobra.RangeArgs(0, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if filePath == "" && len(args) != 2 {
				return herr.New("invalid_argument", "requires <app_id> <name> unless --file is set", "pass <app_id> <name> or --file <path>")
			}
			var appID, name string
			if len(args) >= 1 {
				appID = args[0]
			}
			if len(args) >= 2 {
				name = args[1]
			}
			if err := requireDB(*cfg); err != nil {
				return err
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := runShootWith(ctx, ui, shootOptions{
					AppID:   appID,
					Name:    name,
					Size:    size,
					Mode:    mode,
					OutDir:  outDir,
					File:    filePath,
					Preview: preview,
					WaitMS:  waitMS,
				})
				if err != nil {
					return err
				}
				if !asJSON {
					for _, f := range res.LintFindings {
						fmt.Fprintf(cmd.OutOrStdout(), "WARN lint %s @ %s:%d：%s。怎么改：%s\n", f.Code, f.File, f.Line, f.Message, f.FixHint)
					}
					for _, shot := range res.Shots {
						fmt.Fprintln(cmd.OutOrStdout(), shootLine(shot))
					}
				}
				if res.Status == "pending_browser" {
					if asJSON {
						return writeJSON(cmd.OutOrStdout(), res)
					}
					_, perr := fmt.Fprintln(cmd.OutOrStdout(), "PENDING 没有找到 Chrome/Chromium：请用户打开一次主屏")
					return perr
				}
				if asJSON {
					if err := writeJSON(cmd.OutOrStdout(), res); err != nil {
						return err
					}
				}
				if res.Status == "fail" {
					return exitError{code: 1}
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&size, "size", "m", "card size: s, m, l or xl (a preview-only page renders 420x712)")
	cmd.Flags().StringVar(&mode, "mode", "both", "which theme modes to render: light, dark or both")
	cmd.Flags().StringVar(&outDir, "out", "hearth-shots", "directory the screenshots go to")
	cmd.Flags().StringVar(&filePath, "file", "", "render and lint a local HTML file without registering it")
	cmd.Flags().BoolVar(&preview, "preview", false, "with --file: render as a preview page (420x712, scrollbars allowed)")
	cmd.Flags().IntVar(&waitMS, "wait-ms", 6000, "virtual-time budget in ms for page load")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// shootLine is one mode's verdict as printed.
func shootLine(s shootShot) string {
	switch {
	case !s.Measured:
		return "FAIL " + s.Mode + ": " + s.Note + " → " + s.PNG
	case s.Pass:
		return fmt.Sprintf("PASS %s: overflow_x=%d overflow_y=%d empty=%t → %s", s.Mode, s.OverflowX, s.OverflowY, s.Empty, s.PNG)
	default:
		return fmt.Sprintf("WARN %s: overflow_x=%d overflow_y=%d empty=%t → %s", s.Mode, s.OverflowX, s.OverflowY, s.Empty, s.PNG)
	}
}

// runShoot preserves the original 6-argument signature for tests and callers.
func runShoot(ctx context.Context, ui *service.UIService, appID, name, size, mode, outDir string) (*shootResult, error) {
	return runShootWith(ctx, ui, shootOptions{
		AppID:  appID,
		Name:   name,
		Size:   size,
		Mode:   mode,
		OutDir: outDir,
	})
}

// runShootWith does the work of one shoot: find the browser, render every mode
// inside the budget (concurrently), and store measurements when rendering a
// registered widget.
func runShootWith(ctx context.Context, ui *service.UIService, opt shootOptions) (*shootResult, error) {
	res := &shootResult{Status: "ok", Shots: []shootShot{}}
	if opt.WaitMS <= 0 {
		opt.WaitMS = 6000
	}
	if opt.OutDir == "" {
		opt.OutDir = "hearth-shots"
	}
	if opt.Size == "" {
		opt.Size = "m"
	}

	var draftHTML []byte
	var previewOnly bool
	var orient string
	sz := uikit.Size(opt.Size)

	if opt.File != "" {
		raw, err := os.ReadFile(opt.File)
		if err != nil {
			return nil, herr.Wrap(err, "not_found", "cannot read "+opt.File, "pass a readable .html file")
		}
		draftHTML = raw
		previewOnly = opt.Preview
		if opt.AppID != "" {
			if app, err := ui.HomeApp(ctx, opt.AppID); err == nil {
				orient = app.PreviewOrientation
			}
		}
		lintOpt := widgetlint.Options{Preview: previewOnly, PreviewOrientation: orient}
		if !previewOnly {
			if !sz.Valid() || sz == uikit.SizeIcon {
				return nil, herr.New("invalid_size", fmt.Sprintf("size %q is invalid", opt.Size), "use s, m, l or xl")
			}
			lintOpt.Sizes = []uikit.Size{sz}
		}
		res.LintFindings = widgetlint.HTML(filepath.Base(opt.File), draftHTML, lintOpt)
	} else {
		wc, err := ui.WidgetCheck(ctx, opt.AppID, opt.Name)
		if err != nil {
			return nil, err
		}
		previewOnly = len(wc.Sizes) == 0
		declared := map[string]bool{}
		for _, s := range wc.Sizes {
			declared[s.Size] = true
		}
		if !previewOnly && !declared[string(sz)] {
			return nil, herrNewSizeNotDeclared(opt.Size, sizeListKeys(declared))
		}
		if previewOnly {
			if app, aerr := ui.HomeApp(ctx, opt.AppID); aerr == nil {
				orient = app.PreviewOrientation
			}
		}
	}

	w, h := 420, 712
	sizeTag := "preview"
	if previewOnly {
		if orient == "landscape" {
			w, h = 900, 464
		}
	} else {
		w, h = widgetlint.Canvas(sz)
		sizeTag = string(sz)
	}

	var modes []string
	switch opt.Mode {
	case "", "both":
		modes = []string{"light", "dark"}
	case "light":
		modes = []string{"light"}
	case "dark":
		modes = []string{"dark"}
	default:
		return nil, herr.New("invalid_argument", fmt.Sprintf("unknown mode %q", opt.Mode), "use light, dark or both")
	}

	chrome := shootChromeFinder()
	if chrome == "" {
		res.Status = "pending_browser"
		return res, nil
	}
	res.Browser = chrome
	base := ui.LoopbackBase(ctx)
	if err := os.MkdirAll(opt.OutDir, 0o755); err != nil {
		return nil, err
	}

	srvURL, shutdown, err := startShootServer(base, draftHTML, previewOnly)
	if err != nil {
		return nil, err
	}
	defer shutdown()

	ctx, cancel := context.WithTimeout(ctx, shootBudget)
	defer cancel()

	filePrefix := opt.AppID + "-" + opt.Name
	if opt.File != "" && (opt.AppID == "" || opt.Name == "") {
		filePrefix = strings.TrimSuffix(filepath.Base(opt.File), filepath.Ext(opt.File))
	}

	shots := make([]shootShot, len(modes))
	var wg sync.WaitGroup
	for i, m := range modes {
		wg.Add(1)
		go func(idx int, modeName string) {
			defer wg.Done()
			start := time.Now()
			q := "device=desktop&mode=" + modeName
			if !previewOnly {
				q = "size=" + sizeTag + "&" + q
			}
			var pagePath string
			if opt.File != "" {
				pagePath = "/_draft?" + q
			} else {
				pagePath = "/w/" + url.PathEscape(opt.AppID) + "/" + opt.Name + "?" + q
			}
			harnessURL := srvURL + "/_harness?src=" + url.QueryEscape(pagePath) + "&w=" + itoa(w) + "&h=" + itoa(h)
			shot := shootShot{
				Mode: modeName,
				Size: sizeTag,
				PNG:  filepath.Join(opt.OutDir, filePrefix+"-"+sizeTag+"-"+modeName+".png"),
			}
			msg, perr := shootRender(ctx, chrome, harnessURL, w, h, opt.WaitMS, shot.PNG)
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
			shot.Pass = !msg.Empty && msg.OverflowX == 0 && msg.OverflowY == 0
			if opt.File == "" && !previewOnly && msg.Size != "" {
				ox, oy, empty := msg.OverflowX, msg.OverflowY, msg.Empty
				dev := msg.Device
				if dev == "" {
					dev = "desktop"
				}
				n, serr := ui.SaveWidgetReports(ctx, opt.AppID, opt.Name, []service.WidgetReportIn{{
					Size: msg.Size, Device: dev, Viewport: msg.Viewport,
					OverflowX: &ox, OverflowY: &oy, Empty: &empty,
				}})
				shot.ReportSaved = serr == nil && n == 1
				if serr != nil {
					shot.Note = "save report failed: " + serr.Error()
				}
			}
			shots[idx] = shot
		}(i, m)
	}
	wg.Wait()

	for _, shot := range shots {
		if !shot.Measured {
			res.Status = "fail"
		}
		res.Shots = append(res.Shots, shot)
	}
	return res, nil
}

// startShootServer starts a same-origin loopback proxy for headless Chrome:
// /_harness frames the target page, /_draft serves --file candidates, and
// /w/ + /api/ reverse-proxy directly to Hearth's loopback address (no HTTP_PROXY).
func startShootServer(hearthBase string, draftHTML []byte, previewOnly bool) (string, func(), error) {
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
		_, _ = w.Write([]byte(shootHarnessHTML(src, wpx, hpx)))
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

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), func() { _ = srv.Close() }, nil
}

// shootRender runs headless Chrome against the same-origin harness URL and
// extracts the measurement + PNG screenshot.
func shootRender(ctx context.Context, chrome, harnessURL string, w, h, waitMS int, png string) (shootMsg, error) {
	tmp, err := os.MkdirTemp(shortTempRoot(), "hs")
	if err != nil {
		return shootMsg{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	common := []string{
		"--headless=new", "--disable-gpu", "--no-first-run", "--hide-scrollbars",
		"--no-proxy-server",
		"--user-data-dir=" + filepath.Join(tmp, "p"),
		"--window-size=" + itoa(w) + "," + itoa(h),
	}
	budget := "--virtual-time-budget=" + itoa(waitMS)
	args := append(append([]string{}, common...), budget, "--dump-dom", "--screenshot="+png, harnessURL)
	dom, err := runShootChrome(ctx, chrome, args)
	if err != nil {
		return shootMsg{}, err
	}
	if _, serr := os.Stat(png); serr != nil {
		// Chrome dumped the DOM but not the picture: one more run for it.
		args = append(append([]string{}, common...), budget, "--screenshot="+png, harnessURL)
		if _, serr := runShootChrome(ctx, chrome, args); serr != nil {
			return shootMsg{}, serr
		}
	}
	msg, ok := parseShootReport(dom)
	if !ok {
		return shootMsg{}, fmt.Errorf("没有收到测量（hearth serve 在跑吗？%s）", harnessURL)
	}
	return msg, nil
}

// shortTempRoot is where the throwaway Chrome profile goes: a path short
// enough for Chrome's socket paths, which a long TMPDIR breaks.
func shortTempRoot() string {
	if _, err := os.Stat("/tmp"); err == nil {
		return "/tmp"
	}
	return os.TempDir()
}

func itoa(v int) string { return fmt.Sprint(v) }

// herrNewSizeNotDeclared is the error for a size the widget does not declare.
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
