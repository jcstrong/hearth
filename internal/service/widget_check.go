package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// WidgetReportMax is how many reports one request carries: one page load
// measures the sizes the widget has on a device.
const WidgetReportMax = 16

// widgetDevices are the classes of device a browser says it is, in the order
// reports are listed.
var widgetDevices = []string{"desktop", "tablet", "phone"}

// reportSizes is the order sizes are listed in.
var reportSizes = []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL}

// viewportRe is the shape of a viewport: its width, an x, its height.
var viewportRe = regexp.MustCompile(`^[0-9]{1,5}x[0-9]{1,5}$`)

// WidgetReportIn is one measurement as the browser that showed a widget
// posts it.
type WidgetReportIn struct {
	Size     string `json:"size"`               // s | m | l | xl, one the widget declares
	Device   string `json:"device"`             // desktop | tablet | phone
	Viewport string `json:"viewport,omitempty"` // "<width>x<height>" of the browser's viewport, in px
	// OverflowX and OverflowY are how far the page's content ran past its
	// card, in px; 0 when it did not. Empty says the page drew nothing. The
	// three have to be sent: a measurement that leaves one out is none.
	OverflowX *int  `json:"overflow_x"`
	OverflowY *int  `json:"overflow_y"`
	Empty     *bool `json:"empty"`
}

// WidgetReport is the latest measurement of one widget at one size on one
// class of device. There is one for every size × device a browser reported.
type WidgetReport struct {
	Widget   string `json:"widget"`
	Size     string `json:"size"`
	Device   string `json:"device"`
	Viewport string `json:"viewport"` // "" when the browser sent none
	// OverflowX and OverflowY are in px; the page overflowed when either is
	// above 0.
	OverflowX  int   `json:"overflow_x"`
	OverflowY  int   `json:"overflow_y"`
	Empty      bool  `json:"empty"`       // the page drew nothing
	ReportedAt int64 `json:"reported_at"` // ms
	// Stale says the report is older than the page's current version: it was
	// taken of a page that is gone.
	Stale bool `json:"stale"`
}

// The verdicts of a size in a widget's check.
const (
	checkPass  = "pass"
	checkFail  = "fail"
	checkStale = "stale" // measured, but of a version that is gone
	checkNone  = "none"  // never checked or measured
)

// WidgetSizeCheck is how one size a widget is declared for stands, with the
// lint of its page and with what browsers measured. The settings page shows
// a row per size, so the verdicts are its own.
type WidgetSizeCheck struct {
	Size     string `json:"size"`
	Lint     string `json:"lint"`     // pass | fail | none
	Measured string `json:"measured"` // pass | fail | stale | none
}

// WidgetCheck is what a widget's check says: the lint of the page Hearth
// hosts for it, what browsers measured, and how each size stands.
type WidgetCheck struct {
	Widget  string            `json:"widget"`
	Lint    *WidgetLintRecord `json:"lint"`    // null: never checked, or no page Hearth hosts
	Reports []WidgetReport    `json:"reports"` // never null; each size × device once, the latest
	Sizes   []WidgetSizeCheck `json:"sizes"`   // the declared sizes, in order
}

// SaveWidgetReports stores what a browser measured for one widget. Every
// report is checked before any is written; one replaces the report of its
// size and device. It returns how many were stored.
func (s *UIService) SaveWidgetReports(ctx context.Context, appID, name string, reps []WidgetReportIn) (int, error) {
	if len(reps) > WidgetReportMax {
		return 0, herr.New("invalid_argument", fmt.Sprintf("%d reports in one request, at most %d", len(reps), WidgetReportMax),
			fmt.Sprintf("send what one page load measured, at most %d size × device pairs", WidgetReportMax))
	}
	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return 0, err
	}
	widgets := parseWidgets(app.Widgets)
	var decl *WidgetDecl
	for i := range widgets {
		if widgets[i].Name == name {
			decl = &widgets[i]
		}
	}
	if decl == nil {
		return 0, widgetNotFound(appID, name)
	}
	rows := make([]store.WidgetReportRow, 0, len(reps))
	for i, rep := range reps {
		row, err := widgetReportRow(appID, *decl, rep)
		if err != nil {
			return 0, herr.New(err.Code, fmt.Sprintf("reports[%d]: %s", i, err.Message), err.FixHint)
		}
		rows = append(rows, row)
	}
	now := s.d.Now().UnixMilli()
	for i := range rows {
		rows[i].ReportedAt = now
		if err := s.d.Store.PutWidgetReport(ctx, rows[i]); err != nil {
			return 0, storeErr(err, "failed to store the widget reports")
		}
	}
	return len(rows), nil
}

// widgetReportRow checks one report against the widget it is for.
func widgetReportRow(appID string, decl WidgetDecl, rep WidgetReportIn) (store.WidgetReportRow, *herr.Error) {
	size := uikit.Size(rep.Size)
	if !size.Valid() || size == uikit.SizeIcon || !declaresSize(decl.Sizes, size) {
		return store.WidgetReportRow{}, herr.New("invalid_size",
			fmt.Sprintf("size %q is not one the widget is declared for", rep.Size),
			"report a size the widget declares: "+sizeList(decl.Sizes))
	}
	if !oneOfName(widgetDevices, rep.Device) {
		return store.WidgetReportRow{}, herr.New("invalid_device",
			fmt.Sprintf("device %q is not one of desktop, tablet, phone", rep.Device),
			"send the class of device the browser is: desktop, tablet or phone")
	}
	if rep.Viewport != "" && !viewportRe.MatchString(rep.Viewport) {
		return store.WidgetReportRow{}, herr.New("invalid_argument",
			fmt.Sprintf("viewport %q is not <width>x<height> in px", rep.Viewport),
			`send the browser's viewport as "<width>x<height>", e.g. "1440x900", or leave it out`)
	}
	if rep.OverflowX == nil || rep.OverflowY == nil {
		return store.WidgetReportRow{}, herr.New("invalid_argument", "overflow_x and overflow_y are missing",
			"send both as pixels, 0 when the page did not run past its card")
	}
	if *rep.OverflowX < 0 || *rep.OverflowY < 0 {
		return store.WidgetReportRow{}, herr.New("invalid_argument", "overflow_x and overflow_y cannot be negative",
			"send how many pixels the content ran past the card, 0 when it did not")
	}
	if rep.Empty == nil {
		return store.WidgetReportRow{}, herr.New("invalid_argument", "empty is missing",
			"send whether the page drew nothing: true or false")
	}
	return store.WidgetReportRow{
		AppID: appID, WidgetName: decl.Name, Size: string(size), Device: rep.Device,
		OverflowX: *rep.OverflowX, OverflowY: *rep.OverflowY, Empty: *rep.Empty, Viewport: rep.Viewport,
	}, nil
}

// WidgetCheck answers a widget's check.
func (s *UIService) WidgetCheck(ctx context.Context, appID, name string) (WidgetCheck, error) {
	r := s.d.Store.Reads()
	app, err := getApp(ctx, r, appID)
	if err != nil {
		return WidgetCheck{}, err
	}
	widgets := parseWidgets(app.Widgets)
	var decl *WidgetDecl
	for i := range widgets {
		if widgets[i].Name == name {
			decl = &widgets[i]
		}
	}
	if decl == nil {
		return WidgetCheck{}, widgetNotFound(appID, name)
	}
	lint, err := widgetLint(ctx, r, appID, *decl)
	if err != nil {
		return WidgetCheck{}, err
	}
	reports, err := s.widgetReports(ctx, r, appID, []WidgetDecl{*decl})
	if err != nil {
		return WidgetCheck{}, err
	}
	sizes := make([]WidgetSizeCheck, 0, len(decl.Sizes))
	for _, sz := range decl.Sizes {
		sizes = append(sizes, WidgetSizeCheck{
			Size: string(sz), Lint: lintVerdict(lint), Measured: measuredVerdict(reports, string(sz)),
		})
	}
	return WidgetCheck{Widget: name, Lint: lint, Reports: reports, Sizes: sizes}, nil
}

// lintVerdict is how the page stands with its lint.
func lintVerdict(lint *WidgetLintRecord) string {
	switch {
	case lint == nil:
		return checkNone
	case len(lint.Findings) > 0:
		return checkFail
	}
	return checkPass
}

// measuredVerdict is how one size stands with what browsers measured: pass
// when none of its current reports overflows or is empty, fail when one
// does, stale when every report is of a version that is gone, and none when
// there is no report.
func measuredVerdict(reports []WidgetReport, size string) string {
	any, current, failed := false, false, false
	for _, rep := range reports {
		if rep.Size != size {
			continue
		}
		any = true
		if rep.Stale {
			continue
		}
		current = true
		failed = failed || rep.OverflowX > 0 || rep.OverflowY > 0 || rep.Empty
	}
	switch {
	case !any:
		return checkNone
	case !current:
		return checkStale
	case failed:
		return checkFail
	}
	return checkPass
}

// widgetReports lists what browsers measured for an app's widgets: the
// latest report of every size × device, the widgets in the order the app
// declares them and, inside each, by size then by device. A report older
// than the current version of its page stays in the list, marked stale.
// Reports of a widget or a size that is gone are left out.
func (s *UIService) widgetReports(ctx context.Context, r store.Reads, appID string, decls []WidgetDecl) ([]WidgetReport, error) {
	rows, err := r.ListWidgetReports(ctx, appID)
	if err != nil {
		return nil, storeErr(err, "failed to read the widget reports")
	}
	declared := make(map[string]WidgetDecl, len(decls))
	for _, w := range decls {
		declared[w.Name] = w
	}
	installed := map[string]int64{} // when each page's current version was installed
	out := []WidgetReport{}
	for _, row := range rows {
		w, ok := declared[row.WidgetName]
		if !ok || !declaresSize(w.Sizes, uikit.Size(row.Size)) {
			continue
		}
		at, known := installed[row.WidgetName]
		if !known {
			at = pageInstalledAt(ctx, r, appID, w)
			installed[row.WidgetName] = at
		}
		out = append(out, WidgetReport{
			Widget: row.WidgetName, Size: row.Size, Device: row.Device, Viewport: row.Viewport,
			OverflowX: row.OverflowX, OverflowY: row.OverflowY, Empty: row.Empty,
			ReportedAt: row.ReportedAt, Stale: at > 0 && row.ReportedAt < at,
		})
	}
	declaredAt := make(map[string]int, len(decls))
	for i, w := range decls {
		declaredAt[w.Name] = i
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Widget != b.Widget {
			return declaredAt[a.Widget] < declaredAt[b.Widget]
		}
		if a.Size != b.Size {
			return sizeIndex(a.Size) < sizeIndex(b.Size)
		}
		return deviceIndex(a.Device) < deviceIndex(b.Device)
	})
	return out, nil
}

// pageInstalledAt is when the current version of a hosted page was
// installed, 0 when that is not known: the widget is no page Hearth hosts,
// or the row of its version is gone.
func pageInstalledAt(ctx context.Context, r store.Reads, appID string, w WidgetDecl) int64 {
	if w.EffectiveSource() != WidgetSourcePage || w.EffectiveHosting() != WidgetHostingHearth || w.Page == nil || w.Page.Version <= 0 {
		return 0
	}
	rows, err := r.WidgetVersions(ctx, appID, w.Name)
	if err != nil {
		return 0
	}
	for _, row := range rows {
		if row.Version == w.Page.Version {
			return row.CreatedAt
		}
	}
	return 0
}

func sizeIndex(size string) int {
	for i, sz := range reportSizes {
		if string(sz) == size {
			return i
		}
	}
	return len(reportSizes)
}

func deviceIndex(device string) int {
	for i, d := range widgetDevices {
		if d == device {
			return i
		}
	}
	return len(widgetDevices)
}

// declaresSize says whether sizes has sz.
func declaresSize(sizes []uikit.Size, sz uikit.Size) bool {
	for _, s := range sizes {
		if s == sz {
			return true
		}
	}
	return false
}

// sizeList names sizes the way a hint can list them.
func sizeList(sizes []uikit.Size) string {
	names := make([]string, 0, len(sizes))
	for _, sz := range sizes {
		names = append(names, string(sz))
	}
	return strings.Join(names, ", ")
}

func oneOfName(list []string, name string) bool {
	for _, s := range list {
		if s == name {
			return true
		}
	}
	return false
}
