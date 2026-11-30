package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
)

// measurement is one report as a test posts it.
func measurement(size, device string, overflowX, overflowY int, empty bool) WidgetReportIn {
	return WidgetReportIn{
		Size: size, Device: device, Viewport: "1440x900",
		OverflowX: &overflowX, OverflowY: &overflowY, Empty: &empty,
	}
}

// without copies a report with a field left out.
func without(rep WidgetReportIn, field string) WidgetReportIn {
	switch field {
	case "overflow_x":
		rep.OverflowX = nil
	case "overflow_y":
		rep.OverflowY = nil
	case "empty":
		rep.Empty = nil
	}
	return rep
}

// sizesOf is how each declared size of the widget stands, "size:lint/measured".
func sizesOf(chk WidgetCheck) []string {
	out := make([]string, 0, len(chk.Sizes))
	for _, s := range chk.Sizes {
		out = append(out, s.Size+":"+s.Lint+"/"+s.Measured)
	}
	return out
}

// reportsOf is what each report says, "size/device" with how far it ran past
// the card and whether it is stale.
func reportsOf(reps []WidgetReport) []string {
	out := make([]string, 0, len(reps))
	for _, r := range reps {
		s := fmt.Sprintf("%s/%s:%d,%d", r.Size, r.Device, r.OverflowX, r.OverflowY)
		if r.Empty {
			s += ",empty"
		}
		if r.Stale {
			s += ",stale"
		}
		out = append(out, s)
	}
	return out
}

// TestSaveWidgetReports: what a browser measured is taken for the widget and
// the sizes it has, every report of a request checked before any is written.
func TestSaveWidgetReports(t *testing.T) {
	svc, st, now := newLintTestSvc(t)
	sizes := []uikit.Size{uikit.SizeM, uikit.SizeL}
	upsertPage(t, svc, "weather", "overview", sizes, lintPageWithTrouble, false)
	save := func(appID, name string, reps []WidgetReportIn) error {
		_, err := svc.UI.SaveWidgetReports(bg, appID, name, reps)
		return err
	}
	none := func() int {
		rows, err := st.Reads().ListWidgetReports(bg, "weather")
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}

	// Only a widget that is there takes reports.
	if err := save("nope", "overview", nil); errCode(err) != "app_not_found" {
		t.Errorf("unknown app: %v", err)
	}
	if err := save("weather", "none", nil); errCode(err) != "widget_not_found" {
		t.Errorf("unknown widget: %v", err)
	}

	// A report that is no measurement is refused, and nothing is written.
	many := make([]WidgetReportIn, WidgetReportMax+1)
	for i := range many {
		many[i] = measurement("m", "desktop", 0, 0, false)
	}
	for _, tc := range []struct {
		name  string
		reps  []WidgetReportIn
		code  string
		about string
	}{
		{"too many at once", many, "invalid_argument", "at most 16"},
		{"a size the widget does not have", []WidgetReportIn{measurement("xl", "desktop", 0, 0, false)}, "invalid_size", "m, l"},
		{"icon is no size", []WidgetReportIn{measurement("icon", "desktop", 0, 0, false)}, "invalid_size", ""},
		{"a device that is none", []WidgetReportIn{measurement("m", "watch", 0, 0, false)}, "invalid_device", ""},
		{"a negative overflow", []WidgetReportIn{measurement("m", "desktop", -1, 0, false)}, "invalid_argument", ""},
		{"overflow_x left out", []WidgetReportIn{without(measurement("m", "desktop", 0, 0, false), "overflow_x")}, "invalid_argument", ""},
		{"overflow_y left out", []WidgetReportIn{without(measurement("m", "desktop", 0, 0, false), "overflow_y")}, "invalid_argument", ""},
		{"empty left out", []WidgetReportIn{without(measurement("m", "desktop", 0, 0, false), "empty")}, "invalid_argument", ""},
		{"a viewport of another shape", []WidgetReportIn{func() WidgetReportIn {
			r := measurement("m", "desktop", 0, 0, false)
			r.Viewport = "1440"
			return r
		}()}, "invalid_argument", ""},
		{"a bad one after a good one", []WidgetReportIn{measurement("m", "desktop", 0, 0, false), measurement("s", "desktop", 0, 0, false)}, "invalid_size", "reports[1]:"},
	} {
		err := save("weather", "overview", tc.reps)
		if errCode(err) != tc.code || !strings.Contains(err.Error()+" "+errHint(err), tc.about) {
			t.Errorf("%s: %v, want %s with %q", tc.name, err, tc.code, tc.about)
		}
		if errHint(err) == "" {
			t.Errorf("%s: no fix hint", tc.name)
		}
		if n := none(); n != 0 {
			t.Fatalf("%s: %d rows were written all the same", tc.name, n)
		}
	}

	// Nothing to store is no error.
	if n, err := svc.UI.SaveWidgetReports(bg, "weather", "overview", nil); err != nil || n != 0 {
		t.Errorf("no reports: %d, %v", n, err)
	}

	// Taken: one row for each size and device, the time being the server's.
	n, err := svc.UI.SaveWidgetReports(bg, "weather", "overview", []WidgetReportIn{
		{Size: "m", Device: "desktop", Viewport: "1440x900", OverflowX: intp(0), OverflowY: intp(12), Empty: boolp(false)},
		measurement("l", "phone", 0, 0, false),
		measurement("m", "phone", 0, 0, false),
	})
	if err != nil || n != 3 {
		t.Fatalf("save: %d, %v", n, err)
	}
	chk := mustCheck(t, svc, "weather", "overview")
	want := []string{"m/desktop:0,12", "m/phone:0,0", "l/phone:0,0"}
	if got := reportsOf(chk.Reports); !slices.Equal(got, want) {
		t.Fatalf("reports = %v, want %v", got, want)
	}
	if got := sizesOf(chk); !slices.Equal(got, []string{"m:fail/fail", "l:fail/pass"}) {
		t.Fatalf("sizes = %v", got)
	}
	for _, r := range chk.Reports {
		if r.Widget != "overview" || r.ReportedAt != now.UnixMilli() {
			t.Errorf("report = %+v", r)
		}
	}

	// The same size and device again replaces its report.
	*now = now.Add(time.Minute)
	if n, err := svc.UI.SaveWidgetReports(bg, "weather", "overview", []WidgetReportIn{measurement("m", "desktop", 0, 0, false)}); err != nil || n != 1 {
		t.Fatalf("save again: %d, %v", n, err)
	}
	if got := sizesOf(mustCheck(t, svc, "weather", "overview")); !slices.Equal(got, []string{"m:fail/pass", "l:fail/pass"}) {
		t.Fatalf("sizes after a good report = %v", got)
	}

	// A page drawn blank counts as not passing.
	if _, err := svc.UI.SaveWidgetReports(bg, "weather", "overview", []WidgetReportIn{measurement("l", "phone", 0, 0, true)}); err != nil {
		t.Fatal(err)
	}
	if got := sizesOf(mustCheck(t, svc, "weather", "overview")); !slices.Equal(got, []string{"m:fail/pass", "l:fail/fail"}) {
		t.Fatalf("sizes after a blank page = %v", got)
	}

	// A new version of the page makes every report stale: each was taken of
	// a page that is gone, and none of them says anything about this one.
	*now = now.Add(time.Hour)
	upsertPage(t, svc, "weather", "overview", sizes, lintPageClean, false)
	chk = mustCheck(t, svc, "weather", "overview")
	if got := reportsOf(chk.Reports); !slices.Equal(got, []string{"m/desktop:0,0,stale", "m/phone:0,0,stale", "l/phone:0,0,empty,stale"}) {
		t.Fatalf("reports after a new version = %v", got)
	}
	if got := sizesOf(chk); !slices.Equal(got, []string{"m:pass/stale", "l:pass/stale"}) {
		t.Fatalf("sizes after a new version = %v", got)
	}

	// A fresh report counts again, for its size and device.
	*now = now.Add(time.Minute)
	if _, err := svc.UI.SaveWidgetReports(bg, "weather", "overview", []WidgetReportIn{measurement("m", "desktop", 0, 0, false)}); err != nil {
		t.Fatal(err)
	}
	if got := sizesOf(mustCheck(t, svc, "weather", "overview")); !slices.Equal(got, []string{"m:pass/pass", "l:pass/stale"}) {
		t.Fatalf("sizes after a fresh report = %v", got)
	}

	// A size the widget no longer has is left out.
	upsertPage(t, svc, "weather", "overview", []uikit.Size{uikit.SizeM}, "", false)
	chk = mustCheck(t, svc, "weather", "overview")
	if len(chk.Reports) != 2 || !slices.Equal(sizesOf(chk), []string{"m:pass/pass"}) {
		t.Fatalf("after the size l is gone: %v %v", reportsOf(chk.Reports), sizesOf(chk))
	}
}

func boolp(v bool) *bool { return &v }

// errHint is the fix hint of an error, "" when it has none or is none.
func errHint(err error) string { return herr.From(err).FixHint }

// TestAppContextWidgetReports: what browsers measured is in app_context, as
// a list and in the prompt, with the one thing to know about where it comes
// from.
func TestAppContextWidgetReports(t *testing.T) {
	svc, st, now := newLintTestSvc(t)
	context := func(appID string) AppContext {
		t.Helper()
		cx, err := svc.UI.AppContext(bg, appID)
		if err != nil {
			t.Fatal(err)
		}
		return cx
	}

	// An app without a widget has the list, empty, and the prompt says
	// nothing about measurements.
	cx := context("weather")
	if cx.WidgetReports == nil || len(cx.WidgetReports) != 0 || strings.Contains(cx.Prompt, "实测反馈") {
		t.Fatalf("no widget: %v\n%s", cx.WidgetReports, cx.Prompt)
	}
	raw, _ := json.Marshal(cx)
	if !strings.Contains(string(raw), `"widget_reports":[]`) || strings.Contains(string(raw), `"widget_reports":null`) {
		t.Fatalf("widget_reports on the wire: %s", raw)
	}

	// A widget Hearth serves: nothing is measured until somebody looks at
	// it, and the prompt says so.
	upsertPage(t, svc, "weather", "overview", []uikit.Size{uikit.SizeM, uikit.SizeL}, lintPageClean, false)
	cx = context("weather")
	note := "- 实测反馈: 暂无。" + reportsNote
	if !strings.Contains("\n"+cx.Prompt+"\n", "\n"+note+"\n") {
		t.Fatalf("prompt lacks %q:\n%s", note, cx.Prompt)
	}

	// Measured: the prompt lists the reports after the sizes they are of.
	if _, err := svc.UI.SaveWidgetReports(bg, "weather", "overview", []WidgetReportIn{
		{Size: "m", Device: "desktop", Viewport: "1440x900", OverflowX: intp(0), OverflowY: intp(12), Empty: boolp(false)},
		{Size: "l", Device: "tablet", Viewport: "820x1180", OverflowX: intp(4), OverflowY: intp(0), Empty: boolp(false)},
		measurement("m", "phone", 0, 0, false),
	}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(3 * time.Minute)
	cx = context("weather")
	line := "- 实测反馈: overview（m · 桌面）纵向溢出 12px，3分钟前；overview（m · 手机）无溢出，3分钟前；" +
		"overview（l · 平板）横向溢出 4px，3分钟前。" + reportsNote
	if !strings.Contains("\n"+cx.Prompt+"\n", "\n"+line+"\n") {
		t.Fatalf("prompt lacks %q:\n%s", line, cx.Prompt)
	}
	if i, j := strings.Index(cx.Prompt, "- 显示尺寸:"), strings.Index(cx.Prompt, "- 实测反馈:"); i < 0 || j < i {
		t.Fatalf("the reports should follow the sizes:\n%s", cx.Prompt)
	}
	if len(cx.WidgetReports) != 3 {
		t.Fatalf("widget_reports = %+v", cx.WidgetReports)
	}

	// With a second widget the reports go by the widget's place in the
	// declaration, then by size, then by device.
	upsertPage(t, svc, "weather", "today", []uikit.Size{uikit.SizeS}, lintPageClean, false)
	if _, err := svc.UI.SaveWidgetReports(bg, "weather", "today", []WidgetReportIn{
		measurement("s", "desktop", 0, 0, false), measurement("s", "phone", 0, 0, false),
	}); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, r := range context("weather").WidgetReports {
		order = append(order, r.Widget+"/"+r.Size+"/"+r.Device)
	}
	if want := []string{"overview/m/desktop", "overview/m/phone", "overview/l/tablet", "today/s/desktop", "today/s/phone"}; !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}

	// An embed widget frames a page of the app's own, which nothing
	// measures: an app with nothing else gets no line.
	seedLink(t, st, "nas", "NAS", "https://box.tailnet-name.ts.net:8081/")
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "nas", WidgetUpsertRequest{
		Name: "region", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeS},
		Embed: &WidgetEmbed{URL: "https://box.tailnet-name.ts.net:8081/files/"},
	}, false); err != nil {
		t.Fatal(err)
	}
	cx = context("nas")
	if cx.WidgetReports == nil || len(cx.WidgetReports) != 0 || strings.Contains(cx.Prompt, "实测反馈") {
		t.Fatalf("only an embed widget: %v\n%s", cx.WidgetReports, cx.Prompt)
	}
}
