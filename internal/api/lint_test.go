package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

const lintRules = "lint.rules.json"

// lintPage is a page Hearth hosts with two things wrong, one to a line.
const lintPage = `<!doctype html><html><head><style>
.hero { color: #ff6600; }
</style></head><body>
<div class="hero" style="width:900px">x</div></body></html>`

// newLintEnv is a V1 environment with one link app, Weather. It returns the
// environment and the app id.
func newLintEnv(t *testing.T) (*v1Env, string) {
	t.Helper()
	env := newV1Env(t)
	app, err := env.svc.Apps.AddLink(context.Background(), service.ActorUser, service.NewLinkApp{
		Name: "Weather", URL: "https://box.tailnet-name.ts.net:8080/",
	})
	if err != nil {
		t.Fatal(err)
	}
	return env, app.ID
}

// send makes a request with headers of its own; a body goes out as JSON
// unless the headers say otherwise.
func send(t *testing.T, method, url, body string, headers map[string]string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, b
}

// putWidgetJSON registers a widget with a body built as JSON.
func putWidgetJSON(t *testing.T, method, url string, body map[string]any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return send(t, method, url, string(raw), nil)
}

// TestWidgetLintRoute: registering a page Hearth hosts answers with one
// warning line per lint finding, a dry run the same; the widget's check has
// the lint, and nothing measured yet.
func TestWidgetLintRoute(t *testing.T) {
	env, id := newLintEnv(t)
	base := env.srv.URL
	widget := base + "/api/apps/" + id + "/widgets/overview"
	page := map[string]any{"source": "page", "sizes": []string{"m", "l"}, "html": lintPage}

	code, body := putWidgetJSON(t, http.MethodPut, widget, page)
	if code != http.StatusOK {
		t.Fatalf("put widget: %d %s", code, body)
	}
	checkShape(t, "write_result.home_app.json", body)
	var res service.WriteResult[service.HomeApp]
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"lint hardcoded_color @ index.html:2：`.hero` 的 `color` 写死了颜色 `#ff6600`。怎么改：",
		"lint oversize_width @ index.html:4：`<div class=\"hero\">` 的 `width` 是 900px，超过了 l 卡片的画布宽度 436px。怎么改：",
	}
	if len(res.Warnings) != len(want) {
		t.Fatalf("warnings = %q", res.Warnings)
	}
	for i, w := range want {
		if !strings.HasPrefix(res.Warnings[i], w) {
			t.Errorf("warning %d = %q, want it to start with %q", i, res.Warnings[i], w)
		}
	}

	// The check has the lint, and says nothing was measured.
	code, body = get(t, widget+"/check")
	if code != http.StatusOK {
		t.Fatalf("check: %d %s", code, body)
	}
	checkShapeWith(t, "widget_check.json", lintRules, body)
	var chk service.WidgetCheck
	if err := json.Unmarshal(body, &chk); err != nil {
		t.Fatal(err)
	}
	if chk.Widget != "overview" || chk.Lint == nil || chk.Lint.Version != 1 || chk.Lint.App != id ||
		len(chk.Lint.Findings) != 2 || chk.Lint.Findings[0].Code != "hardcoded_color" || chk.Lint.Findings[0].Line != 2 ||
		chk.Lint.Findings[0].FixHint == "" || len(chk.Lint.Sizes) != 2 || chk.Lint.Sizes[0] != "m" || chk.Lint.Sizes[1] != "l" {
		t.Fatalf("check = %+v", chk)
	}
	if want := []service.WidgetSizeCheck{{Size: "m", Lint: "fail", Measured: "none"}, {Size: "l", Lint: "fail", Measured: "none"}}; !slices.Equal(chk.Sizes, want) {
		t.Fatalf("sizes = %+v, want %+v", chk.Sizes, want)
	}
	if chk.Reports == nil || len(chk.Reports) != 0 {
		t.Fatalf("reports = %+v", chk.Reports)
	}

	// A dry run answers the same lines, and keeps nothing.
	page["dry_run"] = true
	code, body = putWidgetJSON(t, http.MethodPut, widget, page)
	var dry service.WriteResult[service.HomeApp]
	if err := json.Unmarshal(body, &dry); err != nil || code != http.StatusOK || dry.Status != service.StatusDryRun || len(dry.Warnings) != 2 {
		t.Fatalf("dry run: %d %s (%v)", code, body, err)
	}
	_, body = get(t, widget+"/check")
	if err := json.Unmarshal(body, &chk); err != nil || chk.Lint == nil || chk.Lint.Version != 1 || len(chk.Lint.Findings) != 2 {
		t.Fatalf("a dry run must not touch the kept lint: %s (%v)", body, err)
	}

	// A clean page replaces it without a warning.
	code, body = putWidgetJSON(t, http.MethodPut, widget, map[string]any{
		"source": "page", "sizes": []string{"m", "l"}, "html": `<!doctype html><div class="w">x</div>`,
	})
	var clean service.WriteResult[service.HomeApp]
	if err := json.Unmarshal(body, &clean); err != nil || code != http.StatusOK || len(clean.Warnings) != 0 {
		t.Fatalf("a clean page: %d %s (%v)", code, body, err)
	}
	code, body = get(t, widget+"/check")
	if err := json.Unmarshal(body, &chk); err != nil || chk.Lint == nil || chk.Lint.Version != 2 || chk.Lint.Findings == nil || len(chk.Lint.Findings) != 0 ||
		!slices.Equal(chk.Sizes, []service.WidgetSizeCheck{{Size: "m", Lint: "pass", Measured: "none"}, {Size: "l", Lint: "pass", Measured: "none"}}) {
		t.Fatalf("the clean page's check: %d %s (%v)", code, body, err)
	}

	// What is not there is not found; a write is not found on a route that
	// only reads, as on every other.
	for _, tc := range []struct{ url, code string }{
		{base + "/api/apps/nope/widgets/overview/check", "app_not_found"},
		{base + "/api/apps/" + id + "/widgets/none/check", "widget_not_found"},
	} {
		if code, body := get(t, tc.url); code != http.StatusNotFound || !strings.Contains(string(body), `"code":"`+tc.code+`"`) {
			t.Errorf("GET %s = %d %s", tc.url, code, body)
		}
	}
	if code, _ := send(t, http.MethodPost, widget+"/check", `[]`, nil); code != http.StatusNotFound {
		t.Errorf("POST …/check = %d, want 404", code)
	}
}

// TestWidgetCheckFreshRoute: a widget that was never checked, and never
// measured, answers in the same shape with nothing in it.
func TestWidgetCheckFreshRoute(t *testing.T) {
	env, id := newLintEnv(t)
	widget := env.srv.URL + "/api/apps/" + id + "/widgets/now"
	code, body := putWidgetJSON(t, http.MethodPut, widget, map[string]any{
		"source": "template", "sizes": []string{"s"}, "template": map[string]any{"kind": "metric"},
	})
	if code != http.StatusOK {
		t.Fatalf("put template: %d %s", code, body)
	}
	code, body = get(t, widget+"/check")
	if code != http.StatusOK {
		t.Fatalf("check: %d %s", code, body)
	}
	checkShapeWith(t, "widget_check.fresh.json", lintRules, body)
	if out := string(body); !strings.Contains(out, `"lint":null`) || !strings.Contains(out, `"reports":[]`) ||
		!strings.Contains(out, `{"size":"s","lint":"none","measured":"none"}`) {
		t.Fatalf("a fresh check = %s", out)
	}
}

// TestWidgetReportsRoute: what a browser measured goes in as a list, shows
// in the widget's check and in the app's context, and what is no measurement
// is refused.
func TestWidgetReportsRoute(t *testing.T) {
	env, id := newLintEnv(t)
	base := env.srv.URL
	widget := base + "/api/apps/" + id + "/widgets/overview"
	if code, body := putWidgetJSON(t, http.MethodPut, widget, map[string]any{
		"source": "page", "sizes": []string{"l", "m"}, "html": lintPage,
	}); code != http.StatusOK {
		t.Fatalf("put widget: %d %s", code, body)
	}

	reports := `[{"size":"m","device":"desktop","viewport":"1440x900","overflow_x":0,"overflow_y":12,"empty":false},` +
		`{"size":"l","device":"tablet","viewport":"820x1180","overflow_x":0,"overflow_y":0,"empty":false},` +
		`{"size":"m","device":"phone","viewport":"390x844","overflow_x":0,"overflow_y":0,"empty":false}]`
	code, body := send(t, http.MethodPost, widget+"/reports", reports, nil)
	if code != http.StatusOK {
		t.Fatalf("post reports: %d %s", code, body)
	}
	checkShapeWith(t, "widget_reports.json", lintRules, body)
	if out := string(body); !strings.Contains(out, `"saved":3`) {
		t.Fatalf("post reports = %s", out)
	}

	// Listed by size, then by device; each declared size stands on its own,
	// in the order the widget declares them (l before m here).
	code, body = get(t, widget+"/check")
	if code != http.StatusOK {
		t.Fatalf("check: %d %s", code, body)
	}
	checkShapeWith(t, "widget_check.json", lintRules, body)
	var chk service.WidgetCheck
	if err := json.Unmarshal(body, &chk); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(chk.Reports))
	for _, r := range chk.Reports {
		got = append(got, r.Widget+"/"+r.Size+"/"+r.Device)
	}
	if want := []string{"overview/m/desktop", "overview/m/phone", "overview/l/tablet"}; !slices.Equal(got, want) {
		t.Fatalf("reports = %v, want %v", got, want)
	}
	if r := chk.Reports[0]; r.OverflowX != 0 || r.OverflowY != 12 || r.Empty || r.Stale || r.Viewport != "1440x900" || r.ReportedAt == 0 {
		t.Fatalf("report = %+v", r)
	}
	if want := []service.WidgetSizeCheck{{Size: "l", Lint: "fail", Measured: "pass"}, {Size: "m", Lint: "fail", Measured: "fail"}}; !slices.Equal(chk.Sizes, want) {
		t.Fatalf("sizes = %+v, want %+v", chk.Sizes, want)
	}

	// The app's context carries them, as a list and in the prompt.
	code, body = get(t, base+"/api/apps/"+id+"/context")
	if code != http.StatusOK {
		t.Fatalf("context: %d %s", code, body)
	}
	checkShape(t, "app_context.json", body)
	var cx service.AppContext
	if err := json.Unmarshal(body, &cx); err != nil {
		t.Fatal(err)
	}
	if len(cx.WidgetReports) != 3 || cx.WidgetReports[1].Device != "phone" || cx.WidgetReports[2].Size != "l" {
		t.Fatalf("widget_reports = %+v", cx.WidgetReports)
	}
	for _, want := range []string{
		"- 实测反馈: overview（m · 桌面）纵向溢出 12px，刚刚；overview（m · 手机）无溢出，刚刚；overview（l · 平板）无溢出，刚刚。",
		"实测反馈来自用户打开过主屏或预览的浏览器，没有打开过就没有",
	} {
		if !strings.Contains(cx.Prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, cx.Prompt)
		}
	}
	code, body = get(t, base+"/api/apps/"+id+"/context?format=prompt")
	if code != http.StatusOK || !strings.HasPrefix(string(body), "Hearth 应用上下文") || !strings.Contains(string(body), "- 实测反馈: overview（") {
		t.Fatalf("prompt only: %d %s", code, body)
	}

	// What is no measurement is refused, with nothing written for any of it.
	for _, tc := range []struct{ name, body, code, about string }{
		{"an object", `{"size":"m","device":"desktop","overflow_x":0,"overflow_y":0,"empty":false}`, "invalid_argument", ""},
		{"a size the widget does not have", `[{"size":"s","device":"desktop","overflow_x":0,"overflow_y":0,"empty":false}]`, "invalid_size", "reports[0]:"},
		{"a device that is none", `[{"size":"m","device":"watch","overflow_x":0,"overflow_y":0,"empty":false}]`, "invalid_device", ""},
		{"a measurement that is not whole", `[{"size":"m","device":"desktop","overflow_x":0,"overflow_y":0}]`, "invalid_argument", "empty is missing"},
		{"a negative overflow", `[{"size":"m","device":"desktop","overflow_x":-2,"overflow_y":0,"empty":false}]`, "invalid_argument", ""},
		{"not JSON", `[`, "invalid_argument", ""},
	} {
		code, body := send(t, http.MethodPost, widget+"/reports", tc.body, nil)
		if code != http.StatusBadRequest || !strings.Contains(string(body), `"code":"`+tc.code+`"`) || !strings.Contains(string(body), tc.about) {
			t.Errorf("%s: %d %s", tc.name, code, body)
		}
	}
	for _, tc := range []struct{ url, code string }{
		{base + "/api/apps/nope/widgets/overview/reports", "app_not_found"},
		{base + "/api/apps/" + id + "/widgets/none/reports", "widget_not_found"},
	} {
		if code, body := send(t, http.MethodPost, tc.url, reports, nil); code != http.StatusNotFound || !strings.Contains(string(body), `"code":"`+tc.code+`"`) {
			t.Errorf("POST %s = %d %s", tc.url, code, body)
		}
	}

	// The write guard holds: another origin may not write, and a body that
	// is not JSON is not read.
	if code, body := send(t, http.MethodPost, widget+"/reports", reports, map[string]string{"Origin": "https://other.example"}); code != http.StatusForbidden || !strings.Contains(string(body), "forbidden_origin") {
		t.Errorf("from another origin: %d %s", code, body)
	}
	if code, body := send(t, http.MethodPost, widget+"/reports", "size=m", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); code != http.StatusUnsupportedMediaType {
		t.Errorf("a form body: %d %s", code, body)
	}
	code, body = get(t, widget+"/check")
	if err := json.Unmarshal(body, &chk); err != nil || len(chk.Reports) != 3 {
		t.Fatalf("a refused request wrote something: %d %s (%v)", code, body, err)
	}
}
