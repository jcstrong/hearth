package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// A dry run is the write without the writing: it comes the same way, fails
// the same way, and says what would have been stored.

const DRY_PAGE = `<!doctype html><html><body><p>Photos</p></body></html>`

type dryRunEnv struct {
	ui   *UIService
	st   *store.Store
	data string
	id   string
}

// newDryRunEnv is the link app Photos with one page, today, on m.
func newDryRunEnv(t *testing.T) *dryRunEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	data := t.TempDir()
	svc := New(Deps{Store: st, Tailnet: newFakeTailnet("{}"), DataDir: data})
	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Photos", URL: "http://192.168.1.10:2283"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.UpsertWidget(ctx, ActorUser, app.ID, WidgetUpsertRequest{
		Name: "today", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM}, Refresh: 600, HTML: DRY_PAGE,
	}, false); err != nil {
		t.Fatal(err)
	}
	return &dryRunEnv{ui: svc.UI, st: st, data: data, id: app.ID}
}

// stored is what the app holds now: its declarations, how many changes are
// recorded for it, and how many files its pages have on disk.
func (e *dryRunEnv) stored(t *testing.T) (widgets string, changes, files int) {
	t.Helper()
	ctx := context.Background()
	app, err := e.st.GetApp(ctx, e.id)
	if err != nil {
		t.Fatal(err)
	}
	list, err := e.st.Reads().ListChanges(ctx, 0, "app:"+e.id)
	if err != nil {
		t.Fatal(err)
	}
	_ = filepath.Walk(filepath.Join(e.data, "widgets"), func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			files++
		}
		return nil
	})
	return app.Widgets, len(list), files
}

func txt(s string) *string { return &s }

func TestDryRunIsTheWriteWithoutWriting(t *testing.T) {
	ctx := context.Background()
	e := newDryRunEnv(t)
	req := WidgetUpsertRequest{Name: "preview", Source: WidgetSourcePage, AsPreview: true, HTML: DRY_PAGE}

	// The dry run says what it would record, and stores nothing.
	beforeWidgets, beforeChanges, beforeFiles := e.stored(t)
	dry, err := e.ui.UpsertWidget(ctx, ActorUser, e.id, req, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.Status != StatusDryRun || dry.ChangeID != "" {
		t.Fatalf("dry run = %+v", dry)
	}
	if dry.Plan == nil || dry.Plan.NoChange || dry.Plan.Kind != "app" || dry.Plan.Target != "app:"+e.id || !strings.Contains(dry.Plan.Summary, "preview") {
		t.Fatalf("plan = %+v", dry.Plan)
	}
	var after appSnap
	if err := json.Unmarshal(dry.Plan.After, &after); err != nil {
		t.Fatal(err)
	}
	if after.PreviewURL != "/w/"+e.id+"/preview" || len(after.Widgets) != 2 || after.Widgets[1].Name != "preview" || after.Widgets[1].Sizes == nil || len(after.Widgets[1].Sizes) != 0 {
		t.Fatalf("plan.after = %s", dry.Plan.After)
	}
	// The result is the app as the write would leave it, the preview address included.
	if dry.Result.PreviewURL != "/w/"+e.id+"/preview" || len(dry.Result.Widgets) != 2 || dry.Result.Widgets[1].Name != "preview" {
		t.Fatalf("result = %+v", dry.Result)
	}
	if w, c, f := e.stored(t); w != beforeWidgets || c != beforeChanges || f != beforeFiles {
		t.Fatalf("the dry run stored something: declarations %q → %q, changes %d → %d, files %d → %d", beforeWidgets, w, beforeChanges, c, beforeFiles, f)
	}

	// The write itself records exactly what the dry run said it would.
	real, err := e.ui.UpsertWidget(ctx, ActorUser, e.id, req, false)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if real.Status != StatusApplied || real.Plan != nil {
		t.Fatalf("the write = status %q, plan %v; want applied without a plan", real.Status, real.Plan)
	}
	row, err := e.st.Reads().GetChange(ctx, real.ChangeID)
	if err != nil {
		t.Fatal(err)
	}
	if row.After == nil || *row.After != string(dry.Plan.After) || row.Before == nil || *row.Before != string(dry.Plan.Before) || row.Summary != dry.Plan.Summary {
		t.Fatalf("what was recorded is not what the dry run said:\n recorded %s\n plan      %s", describe(row), describe(store.ChangeRow{Before: txt(string(dry.Plan.Before)), After: txt(string(dry.Plan.After)), Summary: dry.Plan.Summary}))
	}
	if !reflect.DeepEqual(real.Result.Widgets, dry.Result.Widgets) || real.Result.PreviewURL != dry.Result.PreviewURL {
		t.Fatalf("the write leaves the app other than the dry run showed:\n dry  %+v\n real %+v", dry.Result.Widgets, real.Result.Widgets)
	}

	// Asked again, the page would be installed once more, as a new version:
	// registering a page is never nothing, even with the same file.
	again, err := e.ui.UpsertWidget(ctx, ActorUser, e.id, req, true)
	var againAfter appSnap
	if err != nil || again.Plan == nil || again.Plan.NoChange || json.Unmarshal(again.Plan.After, &againAfter) != nil || againAfter.Widgets[1].Page == nil || againAfter.Widgets[1].Page.Version != 2 {
		t.Fatalf("a second dry run of the same page: %+v, %v", again.Plan, err)
	}
}

func describe(c store.ChangeRow) string {
	b, a := "<nil>", "<nil>"
	if c.Before != nil {
		b = *c.Before
	}
	if c.After != nil {
		a = *c.After
	}
	return b + " → " + a + " (" + c.Summary + ")"
}

// archiveOf is a widget package as an archive of the files given, each a name and its content.
func archiveOf(t *testing.T, files ...[2]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "widget.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, file := range files {
		w, err := zw.Create(file[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(file[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	return path
}

func TestDryRunRefusesWhatTheWriteRefuses(t *testing.T) {
	ctx := context.Background()
	e := newDryRunEnv(t)
	beforeWidgets, beforeChanges, beforeFiles := e.stored(t)

	tooMany := [][2]string{{"index.html", DRY_PAGE}}
	for i := 0; len(tooMany) <= int(widgetLimits.MaxFiles); i++ {
		tooMany = append(tooMany, [2]string{"part" + strconv.Itoa(i) + ".css", "body{}"})
	}

	type refused struct {
		what string
		req  WidgetUpsertRequest
	}
	cases := []refused{
		{"a name with a space", WidgetUpsertRequest{Name: "Bad Name", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM}, HTML: DRY_PAGE}},
		{"a name over the limit", WidgetUpsertRequest{Name: strings.Repeat("a", 33), Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM}, HTML: DRY_PAGE}},
		{"a size that is no size", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{"2x"}, HTML: DRY_PAGE}},
		{"no sizes where none may be missing", WidgetUpsertRequest{Name: "odd", Source: WidgetSourceTemplate, Template: &WidgetTemplate{Kind: TemplateMetric}}},
		{"a template without its kind", WidgetUpsertRequest{Name: "odd", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeM}}},
		{"a size another widget has", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM}, HTML: DRY_PAGE}},
		{"a refresh out of range", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}, Refresh: 5, HTML: DRY_PAGE}},
		{"no page to host", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}}},
		{"as_preview on a template", WidgetUpsertRequest{Name: "odd", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS}, AsPreview: true, Template: &WidgetTemplate{Kind: TemplateMetric}}},
		// The page itself is installed to be checked, on a dry run as on the write.
		{"an archive without the entry file", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}, StaticPath: archiveOf(t, [2]string{"other.html", DRY_PAGE})}},
		{"an archive with no file at all", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}, StaticPath: archiveOf(t)}},
		{"a file over the limit", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}, StaticPath: archiveOf(t, [2]string{"index.html", strings.Repeat("x", int(widgetLimits.MaxFileBytes)+1)})}},
		{"more files than a package may have", WidgetUpsertRequest{Name: "odd", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}, StaticPath: archiveOf(t, tooMany...)}},
	}
	for _, c := range cases {
		_, dryErr := e.ui.UpsertWidget(ctx, ActorUser, e.id, c.req, true)
		_, realErr := e.ui.UpsertWidget(ctx, ActorUser, e.id, c.req, false)
		if dryErr == nil || realErr == nil {
			t.Errorf("%s: dry run err = %v, write err = %v; want both refused", c.what, dryErr, realErr)
			continue
		}
		d, r := herr.From(dryErr), herr.From(realErr)
		if d.Code != r.Code || d.Message != r.Message {
			t.Errorf("%s: the dry run says %v, the write says %v", c.what, dryErr, realErr)
		}
	}
	if w, c, f := e.stored(t); w != beforeWidgets || c != beforeChanges || f != beforeFiles {
		t.Fatalf("a refused dry run stored something: declarations %q → %q, changes %d → %d, files %d → %d", beforeWidgets, w, beforeChanges, c, beforeFiles, f)
	}
	// What the dry runs installed to check the packages left nothing behind.
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "hearth-widget-dry-run-*")); len(left) != 0 {
		t.Fatalf("a dry run left its directory behind: %v", left)
	}
}

func TestDryRunOfTheMetaEchoesTheIntegrations(t *testing.T) {
	ctx := context.Background()
	e := newDryRunEnv(t)
	const secret = "a-secret-nobody-may-see"
	patch := AppMetaPatch{
		Description:  txt("相册"),
		PreviewURL:   txt("/w/" + e.id + "/today"),
		Integrations: &[]Integration{{Name: "photos-api", URL: "http://192.168.1.10:2283/api", AuthKind: "bearer", Key: secret}},
	}
	before, _ := e.st.Reads().AppMeta(ctx, e.id)
	dry, err := e.ui.SetMeta(ctx, ActorUser, e.id, patch, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.Plan == nil || dry.Plan.Kind != "app" || dry.Plan.Target != "app:"+e.id {
		t.Fatalf("plan = %+v", dry.Plan)
	}
	if strings.Contains(string(dry.Plan.After)+string(dry.Plan.Before), secret) {
		t.Fatalf("the plan carries the secret: %s", dry.Plan.After)
	}
	var after appSnap
	if err := json.Unmarshal(dry.Plan.After, &after); err != nil {
		t.Fatal(err)
	}
	want := Integration{Name: "photos-api", URL: "http://192.168.1.10:2283/api", AuthKind: "bearer", KeyHint: hintOfSecret(secret)}
	if after.Description != "相册" || after.PreviewURL != "/w/"+e.id+"/today" || !reflect.DeepEqual(after.Integrations, []Integration{want}) {
		t.Fatalf("plan.after = %s\nwant integrations %+v", dry.Plan.After, want)
	}
	if meta, _ := e.st.Reads().AppMeta(ctx, e.id); !reflect.DeepEqual(meta, before) {
		t.Fatalf("the dry run stored the meta:\n before %+v\n after  %+v", before, meta)
	}
	// The write stores what the plan said; the secret is nowhere but in its own table.
	real, err := e.ui.SetMeta(ctx, ActorUser, e.id, patch, false)
	if err != nil {
		t.Fatal(err)
	}
	cx, err := e.ui.AppContext(ctx, e.id)
	if err != nil || !reflect.DeepEqual(cx.Integrations, after.Integrations) || cx.App.Description != "相册" || cx.App.PreviewURL != after.PreviewURL {
		t.Fatalf("what the write stored differs from the plan:\n stored %+v %q %q (%v)\n plan   %+v %q %q", cx.Integrations, cx.App.Description, cx.App.PreviewURL, err, after.Integrations, after.Description, after.PreviewURL)
	}
	row, err := e.st.Reads().GetChange(ctx, real.ChangeID)
	if err != nil || row.After == nil || *row.After != string(dry.Plan.After) {
		t.Fatalf("the record differs from the plan: %s vs %s (%v)", describe(row), dry.Plan.After, err)
	}
	if secrets, _ := e.st.Reads().IntegrationSecrets(ctx, e.id); secrets["photos-api"] != secret {
		t.Fatalf("the secret was not stored as given: %v", secrets)
	}
}

func TestEveryDryRunCarriesItsPlan(t *testing.T) {
	ctx := context.Background()
	e := newDryRunEnv(t)
	// What each write would change; the theme's gap is put back after, so the other tests' look is not disturbed.
	cases := []struct {
		what string
		run  func() (*WritePlan, string, error)
	}{
		{"a widget", func() (*WritePlan, string, error) {
			r, err := e.ui.UpsertWidget(ctx, ActorUser, e.id, WidgetUpsertRequest{Name: "wide", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeL}, HTML: DRY_PAGE}, true)
			return r.Plan, r.Status, err
		}},
		{"a widget removed", func() (*WritePlan, string, error) {
			r, err := e.ui.RemoveWidget(ctx, ActorUser, e.id, "today", true)
			return r.Plan, r.Status, err
		}},
		{"the app's meta", func() (*WritePlan, string, error) {
			r, err := e.ui.SetMeta(ctx, ActorUser, e.id, AppMetaPatch{Description: txt("相册")}, true)
			return r.Plan, r.Status, err
		}},
		{"the appearance", func() (*WritePlan, string, error) {
			r, err := e.ui.SetAppearance(ctx, ActorUser, e.id, AppearancePatch{Name: txt("Photos app")}, true)
			return r.Plan, r.Status, err
		}},
		{"a layout op", func() (*WritePlan, string, error) {
			r, err := e.ui.LayoutOp(ctx, ActorUser, LayoutDesktopHorizontal, LayoutOp{Op: "place", AppID: e.id, Size: uikit.SizeIcon}, true)
			return r.Plan, r.Status, err
		}},
		{"the theme", func() (*WritePlan, string, error) {
			r, err := e.ui.SetTheme(ctx, ActorUser, ThemePatch{Gap: gapOf(18)}, true)
			return r.Plan, r.Status, err
		}},
		{"the settings", func() (*WritePlan, string, error) {
			r, err := e.ui.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: txt("书房")}, true)
			return r.Plan, r.Status, err
		}},
	}
	for _, c := range cases {
		p, status, err := c.run()
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
			continue
		}
		if status != StatusDryRun || p == nil || p.Kind == "" || p.Target == "" || p.Summary == "" || len(p.After) == 0 {
			t.Errorf("%s: status %q, plan = %+v", c.what, status, p)
		}
	}
	// Nothing of it was stored.
	if app, _ := e.st.GetApp(ctx, e.id); !strings.Contains(app.Widgets, `"today"`) || strings.Contains(app.Widgets, `"wide"`) || app.Name != "Photos" {
		t.Fatalf("a dry run stored something: %+v", app)
	}
}

func gapOf(n int) *int { return &n }
