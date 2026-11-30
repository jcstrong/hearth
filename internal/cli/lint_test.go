package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lintPage is a page Hearth hosts with two things wrong, one to a line.
const lintPage = `<!doctype html><html><head><style>
.hero { color: #ff6600; }
</style></head><body>
<div class="hero" style="width:900px">x</div></body></html>`

// TestCLIWidgetSetLintWarnings: the command prints the lint of a page it
// hosts as warnings, in the JSON answer too and on a dry run; the app's
// context says what browsers measured, or that nothing has yet.
func TestCLIWidgetSetLintWarnings(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "add", "--name", "Weather", "--url", "https://box.tailnet-name.ts.net:8080/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(t.TempDir(), "index.html")
	if err := os.WriteFile(page, []byte(lintPage), 0o644); err != nil {
		t.Fatal(err)
	}
	set := []string{"app", "widget", "set", "weather", "overview", "--source", "page", "--sizes", "m", "--file", page, "--agent", "helper", "--data-dir", dir}

	out, err := run(t, set...)
	if err != nil {
		t.Fatalf("widget set: %v\n%s", err, out)
	}
	for _, want := range []string{
		"applied chg_",
		"\nwarning: lint hardcoded_color @ index.html:2：`.hero` 的 `color` 写死了颜色 `#ff6600`。怎么改：",
		"\nwarning: lint oversize_width @ index.html:4：`<div class=\"hero\">` 的 `width` 是 900px，超过了 m 卡片的画布宽度 436px。",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("widget set lacks %q:\n%s", want, out)
		}
	}

	// With --json the same lines are the warnings of the answer.
	if out, err = run(t, append(set, "--json")...); err != nil || !strings.Contains(out, `"lint hardcoded_color @ index.html:2：`) {
		t.Errorf("widget set --json: %v\n%s", err, out)
	}

	// A dry run prints them too, and installs nothing.
	if out, err = run(t, append(set, "--dry-run")...); err != nil || !strings.HasPrefix(out, "dry run: ") || !strings.Contains(out, "warning: lint oversize_width") {
		t.Errorf("widget set --dry-run: %v\n%s", err, out)
	}

	// The app's context has the list of what browsers measured, empty until
	// one reports, and the prompt says so.
	if out, err = run(t, "app", "context", "weather", "--json", "--data-dir", dir); err != nil || !strings.Contains(out, `"widget_reports": []`) {
		t.Errorf("app context --json: %v\n%s", err, out)
	}
	note := "- 实测反馈: 暂无。实测反馈来自用户打开过主屏或预览的浏览器，没有打开过就没有"
	if out, err = run(t, "app", "context", "weather", "--prompt", "--data-dir", dir); err != nil || !strings.Contains(out, note) {
		t.Errorf("app context --prompt: %v\n%s", err, out)
	}
}
