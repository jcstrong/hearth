package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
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

// runShootChrome runs one headless invocation and returns its stdout (--dump-dom).
func runShootChrome(ctx context.Context, chrome string, args []string) (string, error) {
	c := exec.CommandContext(ctx, chrome, args...)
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
	Mode      string `json:"mode"`
	Size      string `json:"size"`
	Measured  bool   `json:"measured"`
	Pass      bool   `json:"pass"`
	OverflowX int    `json:"overflow_x"`
	OverflowY int    `json:"overflow_y"`
	Empty     bool   `json:"empty"`
	PNG       string `json:"png"`
	Saved     bool   `json:"saved"`
	Note      string `json:"note,omitempty"`
}

type shootResult struct {
	Status  string      `json:"status"` // ok | fail | pending_browser
	Browser string      `json:"browser,omitempty"`
	Shots   []shootShot `json:"shots"`
	Error   string      `json:"error,omitempty"`
}

func newWidgetShootCmd(cfg *config.Config) *cobra.Command {
	var size, mode, outDir string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "shoot <app_id> <name>",
		Short: "Render a widget page in this machine's Chrome: screenshot and measured overflow, stored as the real-browser report",
		Long: `Render one widget page the way a browser on this machine sees it. For
every mode (light, dark or both) a headless Chrome loads the hosted page in
a frame of its logical canvas, kit.js measures overflow and emptiness, the
numbers go back through the service as the widget's report (so hearth task
check sees the measurement), and a screenshot lands in --out.

Found no Chrome/Chromium? The command prints PENDING and exits 0: ask the
user to open the home screen once instead. Needs hearth serve running.

  hearth widget shoot weather status-m --size m --mode both`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireDB(*cfg); err != nil {
				return err
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := runShoot(ctx, ui, args[0], args[1], size, mode, outDir)
				if err != nil {
					return err
				}
				if !asJSON {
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

// runShoot does the work of one shoot: find the browser, render every mode
// inside the budget, store the measurements. The error return is for
// command-level failures (no app, no widget); a mode that could not be
// measured is a FAIL shot, not an error.
func runShoot(ctx context.Context, ui *service.UIService, appID, name, size, mode, outDir string) (*shootResult, error) {
	res := &shootResult{Status: "ok", Shots: []shootShot{}}
	wc, err := ui.WidgetCheck(ctx, appID, name)
	if err != nil {
		return nil, err
	}
	previewOnly := len(wc.Sizes) == 0
	sz := uikit.Size(size)
	declared := map[string]bool{}
	for _, s := range wc.Sizes {
		declared[s.Size] = true
	}
	if !previewOnly && !declared[string(sz)] {
		return nil, herrNewSizeNotDeclared(size, sizeListKeys(declared))
	}
	w, h := 420, 712
	sizeTag := "preview"
	if previewOnly {
		if app, aerr := ui.HomeApp(ctx, appID); aerr == nil && app.PreviewOrientation == "landscape" {
			w, h = 900, 464
		}
	} else {
		w, h = widgetlint.Canvas(sz)
		sizeTag = string(sz)
	}
	var modes []string
	switch mode {
	case "", "both":
		modes = []string{"light", "dark"}
	case "light":
		modes = []string{"light"}
	case "dark":
		modes = []string{"dark"}
	default:
		return nil, herr.New("invalid_argument", fmt.Sprintf("unknown mode %q", mode), "use light, dark or both")
	}
	chrome := shootChromeFinder()
	if chrome == "" {
		res.Status = "pending_browser"
		return res, nil
	}
	res.Browser = chrome
	base := ui.LoopbackBase(ctx)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, shootBudget)
	defer cancel()
	for _, m := range modes {
		q := "device=desktop&mode=" + m
		if !previewOnly {
			q = "size=" + sizeTag + "&" + q
		}
		pageURL := base + "/w/" + url.PathEscape(appID) + "/" + name + "?" + q
		shot := shootShot{Mode: m, Size: sizeTag, PNG: filepath.Join(outDir, appID+"-"+name+"-"+sizeTag+"-"+m+".png")}
		msg, perr := shootRender(ctx, chrome, pageURL, w, h, shot.PNG)
		if perr != nil {
			shot.Note = perr.Error()
			res.Status = "fail"
			res.Shots = append(res.Shots, shot)
			continue
		}
		shot.Measured = true
		shot.OverflowX, shot.OverflowY, shot.Empty = msg.OverflowX, msg.OverflowY, msg.Empty
		shot.Pass = !msg.Empty && msg.OverflowX == 0 && msg.OverflowY == 0
		if !previewOnly && msg.Size != "" {
			ox, oy, empty := msg.OverflowX, msg.OverflowY, msg.Empty
			dev := msg.Device
			if dev == "" {
				dev = "desktop"
			}
			n, serr := ui.SaveWidgetReports(ctx, appID, name, []service.WidgetReportIn{{
				Size: msg.Size, Device: dev, Viewport: msg.Viewport,
				OverflowX: &ox, OverflowY: &oy, Empty: &empty,
			}})
			shot.Saved = serr == nil && n == 1
			if serr != nil {
				shot.Note = "save report failed: " + serr.Error()
			}
		}
		res.Shots = append(res.Shots, shot)
	}
	return res, nil
}

// shootRender runs the two headless invocations one mode needs: the harness
// with --dump-dom (and --screenshot with it, when Chrome takes both), and,
// when the screenshot is missing, one more with only --screenshot.
func shootRender(ctx context.Context, chrome, pageURL string, w, h int, png string) (shootMsg, error) {
	tmp, err := os.MkdirTemp(shortTempRoot(), "hs")
	if err != nil {
		return shootMsg{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	// The harness goes to a file: a data: URL parent ran but its script
	// never received the iframe's message, while the same page from a
	// file:// URL does, with and without the virtual-time budget.
	harness := filepath.Join(tmp, "h.html")
	if err := os.WriteFile(harness, []byte(shootHarnessHTML(pageURL, w, h)), 0o644); err != nil {
		return shootMsg{}, err
	}
	target := "file://" + harness
	common := []string{
		"--headless=new", "--disable-gpu", "--no-first-run", "--hide-scrollbars",
		"--user-data-dir=" + filepath.Join(tmp, "p"),
		"--window-size=" + itoa(w) + "," + itoa(h),
	}
	budget := "--virtual-time-budget=15000"
	args := append(append([]string{}, common...), budget, "--dump-dom", "--screenshot="+png, target)
	dom, err := runShootChrome(ctx, chrome, args)
	if err != nil {
		return shootMsg{}, err
	}
	if _, serr := os.Stat(png); serr != nil {
		// Chrome dumped the DOM but not the picture: one more run for it.
		args = append(append([]string{}, common...), budget, "--screenshot="+png, target)
		if _, serr := runShootChrome(ctx, chrome, args); serr != nil {
			return shootMsg{}, serr
		}
	}
	msg, ok := parseShootReport(dom)
	if !ok {
		return shootMsg{}, fmt.Errorf("没有收到测量（hearth serve 在跑吗？%s）", pageURL)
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
