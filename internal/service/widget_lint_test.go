package service

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
)

// lintPageWithTrouble is a hosted page with three things wrong, one to a
// line: an external stylesheet, a colour written out, a width past the canvas.
const lintPageWithTrouble = `<!doctype html><html><head><style>
@import url(https://fonts.example.com/css2?family=Inter);
.hero { color: #ff6600; }
</style></head><body><div class="hero" style="width:900px">x</div></body></html>`

// lintPageClean is a hosted page the lint has nothing to say about.
const lintPageClean = `<!doctype html><html><head><style>.hero{color:var(--t1)}</style></head><body><div class="hero">x</div></body></html>`

// lintTroubleCodes is what lintPageWithTrouble is answered with.
var lintTroubleCodes = []string{widgetlint.CodeExternalResource, widgetlint.CodeHardcodedColor, widgetlint.CodeOversizeWidth}

// newLintTestSvc is a widget service with the link app Weather, whose clock
// the test moves.
func newLintTestSvc(t *testing.T) (*Services, *store.Store, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	svc := New(Deps{Store: st, DataDir: dir, SelfListen: "127.0.0.1:7700", Tailnet: newFakeTailnet("{}"),
		Now: func() time.Time { return now }})
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	return svc, st, &now
}

// moreApps seeds one link app for every id, so that a widget has the sizes
// of an app to itself.
func moreApps(t *testing.T, st *store.Store, ids ...string) {
	t.Helper()
	for i, id := range ids {
		seedLink(t, st, id, id, fmt.Sprintf("https://box.tailnet-name.ts.net:%d/", 8081+i))
	}
}

// lintWarningCodes lists the codes of the lint lines among warnings.
func lintWarningCodes(warnings []string) []string {
	var out []string
	for _, w := range warnings {
		if code, ok := strings.CutPrefix(w, "lint "); ok {
			code, _, _ = strings.Cut(code, " ")
			out = append(out, code)
		}
	}
	return out
}

// upsertPage registers a page Hearth hosts, inline, on the app.
func upsertPage(t *testing.T, svc *Services, appID, name string, sizes []uikit.Size, html string, dry bool) WriteResult[HomeApp] {
	t.Helper()
	res, err := svc.UI.UpsertWidget(bg, ActorUser, appID, WidgetUpsertRequest{
		Name: name, Source: WidgetSourcePage, Sizes: sizes, HTML: html,
	}, dry)
	if err != nil {
		t.Fatalf("upsert %s: %v", name, err)
	}
	return res
}

// mustCheck is the widget's check, or the test stops.
func mustCheck(t *testing.T, svc *Services, appID, name string) WidgetCheck {
	t.Helper()
	chk, err := svc.UI.WidgetCheck(bg, appID, name)
	if err != nil {
		t.Fatalf("check %s: %v", name, err)
	}
	return chk
}

// TestUpsertWidgetLintsHostedPage: a page Hearth hosts is checked when it is
// installed. What the lint finds is a warning, is kept for the settings
// page, and a dry run says the same without keeping anything.
func TestUpsertWidgetLintsHostedPage(t *testing.T) {
	svc, st, now := newLintTestSvc(t)
	sizes := []uikit.Size{uikit.SizeM}

	res := upsertPage(t, svc, "weather", "overview", sizes, lintPageWithTrouble, false)
	if got := lintWarningCodes(res.Warnings); !slices.Equal(got, lintTroubleCodes) {
		t.Fatalf("lint warnings = %v, want %v:\n%s", got, lintTroubleCodes, strings.Join(res.Warnings, "\n"))
	}
	if len(res.Warnings) != 3 {
		t.Fatalf("warnings = %q", res.Warnings)
	}
	for i, w := range res.Warnings {
		for _, part := range []string{"lint ", " @ index.html:" + string(rune('0'+i+2)) + "：", "。怎么改："} {
			if !strings.Contains(w, part) {
				t.Errorf("warning %q lacks %q", w, part)
			}
		}
	}

	// Kept under its own key, for the version that was just installed.
	raw, ok, err := st.GetSetting(bg, lintSettingKey("weather", "overview"))
	if err != nil || !ok {
		t.Fatalf("lint setting = %q, %v, %v", raw, ok, err)
	}
	var kept WidgetLintRecord
	if err := json.Unmarshal([]byte(raw), &kept); err != nil {
		t.Fatalf("the kept lint is no record: %v", err)
	}
	if kept.App != "weather" || kept.Widget != "overview" || kept.Version != 1 || kept.CheckedAt != now.UnixMilli() ||
		!slices.Equal(kept.Sizes, sizes) || len(kept.Findings) != 3 {
		t.Fatalf("kept lint = %+v", kept)
	}
	for i, code := range lintTroubleCodes {
		f := kept.Findings[i]
		if f.Code != code || f.File != "index.html" || f.Line != i+2 || f.Message == "" || f.FixHint == "" {
			t.Errorf("finding %d = %+v", i, f)
		}
	}
	chk := mustCheck(t, svc, "weather", "overview")
	if chk.Widget != "overview" || chk.Lint == nil || chk.Lint.Version != 1 || chk.Reports == nil || len(chk.Reports) != 0 {
		t.Fatalf("check = %+v", chk)
	}
	if want := []WidgetSizeCheck{{Size: "m", Lint: checkFail, Measured: checkNone}}; !slices.Equal(chk.Sizes, want) {
		t.Fatalf("sizes = %+v, want %+v", chk.Sizes, want)
	}

	// A dry run says what it would find, and changes nothing.
	*now = now.Add(time.Minute)
	dry := upsertPage(t, svc, "weather", "overview", sizes, lintPageWithTrouble, true)
	if dry.Status != StatusDryRun || !slices.Equal(lintWarningCodes(dry.Warnings), lintTroubleCodes) {
		t.Fatalf("dry run = %s %q", dry.Status, dry.Warnings)
	}
	if chk := mustCheck(t, svc, "weather", "overview"); chk.Lint == nil || chk.Lint.Version != 1 || chk.Lint.CheckedAt != now.UnixMilli()-60000 {
		t.Fatalf("a dry run must not touch the kept lint: %+v", chk.Lint)
	}
	if versions(t, st, "overview") != 1 {
		t.Fatalf("a dry run must install nothing: %d versions", versions(t, st, "overview"))
	}
	moreApps(t, st, "photos")
	ghost := upsertPage(t, svc, "photos", "ghost", sizes, lintPageWithTrouble, true)
	if len(lintWarningCodes(ghost.Warnings)) != 3 {
		t.Fatalf("a dry run on a new widget = %q", ghost.Warnings)
	}
	if _, err := svc.UI.WidgetCheck(bg, "photos", "ghost"); errCode(err) != "widget_not_found" {
		t.Fatalf("a dry run must not create the widget: %v", err)
	}

	// Changing sizes alone installs no page: the lint of the installed one
	// stays, and says nothing new.
	*now = now.Add(time.Minute)
	res = upsertPage(t, svc, "weather", "overview", []uikit.Size{uikit.SizeM, uikit.SizeL}, "", false)
	if len(res.Warnings) != 0 {
		t.Fatalf("a write that installs nothing must not warn: %q", res.Warnings)
	}
	chk = mustCheck(t, svc, "weather", "overview")
	if chk.Lint == nil || chk.Lint.Version != 1 || len(chk.Lint.Findings) != 3 {
		t.Fatalf("the lint of the installed version is gone: %+v", chk.Lint)
	}
	if want := []WidgetSizeCheck{{Size: "m", Lint: checkFail, Measured: checkNone}, {Size: "l", Lint: checkFail, Measured: checkNone}}; !slices.Equal(chk.Sizes, want) {
		t.Fatalf("sizes = %+v, want %+v", chk.Sizes, want)
	}

	// A clean page replaces it, without a word.
	*now = now.Add(time.Minute)
	res = upsertPage(t, svc, "weather", "overview", []uikit.Size{uikit.SizeM, uikit.SizeL}, lintPageClean, false)
	if len(res.Warnings) != 0 {
		t.Fatalf("a clean page must not warn: %q", res.Warnings)
	}
	chk = mustCheck(t, svc, "weather", "overview")
	if chk.Lint == nil || chk.Lint.Version != 2 || chk.Lint.Findings == nil || len(chk.Lint.Findings) != 0 {
		t.Fatalf("the clean page's lint = %+v", chk.Lint)
	}
	if want := []WidgetSizeCheck{{Size: "m", Lint: checkPass, Measured: checkNone}, {Size: "l", Lint: checkPass, Measured: checkNone}}; !slices.Equal(chk.Sizes, want) {
		t.Fatalf("sizes = %+v, want %+v", chk.Sizes, want)
	}

	// Only a page Hearth hosts is checked.
	moreApps(t, st, "nas", "climate")
	for _, tc := range []struct {
		app  string
		name string
		req  WidgetUpsertRequest
	}{
		{"nas", "template", WidgetUpsertRequest{Name: "now", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS},
			Template: &WidgetTemplate{Kind: TemplateMetric, DataURL: "http://127.0.0.1:7799/api"}}},
		{"climate", "embed", WidgetUpsertRequest{Name: "region", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeS},
			Embed: &WidgetEmbed{URL: "https://box.tailnet-name.ts.net:8080/now/"}}},
	} {
		res, err := svc.UI.UpsertWidget(bg, ActorUser, tc.app, tc.req, false)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(lintWarningCodes(res.Warnings)) != 0 {
			t.Errorf("%s: lint warnings = %q", tc.name, res.Warnings)
		}
		chk := mustCheck(t, svc, tc.app, tc.req.Name)
		want := []WidgetSizeCheck{{Size: "s", Lint: checkNone, Measured: checkNone}}
		if chk.Lint != nil || !slices.Equal(chk.Sizes, want) {
			t.Errorf("%s: check = %+v", tc.name, chk)
		}
	}

	// Nor is a page the app serves itself: Hearth has no file of it.
	if err := st.InsertApp(bg, store.App{
		ID: "notes", HostID: "local", Name: "Notes", Kind: "service", Owner: "user", Source: "cli", Status: "active",
		Port: 7799, LocalURL: "http://127.0.0.1:7799/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.UI.UpsertWidget(bg, ActorUser, "notes", WidgetUpsertRequest{
		Name: "self", Source: WidgetSourcePage, Hosting: WidgetHostingApp, Sizes: []uikit.Size{uikit.SizeS},
	}, false)
	if err != nil {
		t.Fatalf("an app-hosted page: %v", err)
	}
	chk = mustCheck(t, svc, "notes", "self")
	if len(lintWarningCodes(res.Warnings)) != 0 || chk.Lint != nil {
		t.Errorf("an app-hosted page: warnings %q, check %+v", res.Warnings, chk)
	}
}

// versions counts the installed versions of a widget.
func versions(t *testing.T, st *store.Store, name string) int {
	t.Helper()
	rows, err := st.Reads().WidgetVersions(bg, "weather", name)
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

// TestUpsertWidgetLintsManyFindings: the warnings spell out the first
// findings and say how many more there are; the kept lint has them all.
func TestUpsertWidgetLintsManyFindings(t *testing.T) {
	svc, _, _ := newLintTestSvc(t)
	page := "<style>"
	for i := 0; i < lintWarningMax+10; i++ {
		page += ".a{color:#fff}"
	}
	page += "</style>"
	res := upsertPage(t, svc, "weather", "overview", []uikit.Size{uikit.SizeM}, page, false)
	if len(res.Warnings) != lintWarningMax+1 || len(lintWarningCodes(res.Warnings)) != lintWarningMax ||
		!strings.Contains(res.Warnings[lintWarningMax], "另有 10 条") {
		t.Fatalf("warnings = %d lines, the last %q", len(res.Warnings), res.Warnings[len(res.Warnings)-1])
	}
	if chk := mustCheck(t, svc, "weather", "overview"); chk.Lint == nil || len(chk.Lint.Findings) != lintWarningMax+10 {
		t.Fatalf("kept findings = %d", len(chk.Lint.Findings))
	}
}

// write puts a file of a widget package on disk.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// zipOf makes a zip archive of the files, by name.
func zipOf(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{zw.Close(), f.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestUpsertWidgetLintsPackage: a page that comes as files is checked the
// same way, from a directory, from one file or from a zip, and its own
// stylesheets with it. A finding names the file it is in.
func TestUpsertWidgetLintsPackage(t *testing.T) {
	svc, st, _ := newLintTestSvc(t)
	moreApps(t, st, "nas", "climate", "notes", "photos")
	sizes := []uikit.Size{uikit.SizeS}
	entry := `<html><head><link rel="stylesheet" href="css/app.css"></head><body></body></html>`
	css := ".a{height:900px}\n"
	height := []string{widgetlint.CodeOversizeHeight}
	upsert := func(app, name, src, entryName string, dry bool) WriteResult[HomeApp] {
		t.Helper()
		res, err := svc.UI.UpsertWidget(bg, ActorUser, app, WidgetUpsertRequest{
			Name: name, Source: WidgetSourcePage, Sizes: sizes, StaticPath: src, Entry: entryName,
		}, dry)
		if err != nil {
			t.Fatalf("%s (dry %v): %v", name, dry, err)
		}
		if len(res.Warnings) != len(lintWarningCodes(res.Warnings)) {
			t.Errorf("%s: warnings that are not lint: %q", name, res.Warnings)
		}
		return res
	}
	kept := func(app, name string) WidgetLintRecord {
		chk := mustCheck(t, svc, app, name)
		if chk.Lint == nil {
			t.Fatalf("%s: no lint kept", name)
		}
		return *chk.Lint
	}

	// A directory: the entry links a stylesheet of the package, where the finding is.
	dir := filepath.Join(t.TempDir(), "site")
	write(t, filepath.Join(dir, "index.html"), entry)
	write(t, filepath.Join(dir, "css", "app.css"), css)
	for _, dry := range []bool{true, false} {
		if got := lintWarningCodes(upsert("weather", "dir", dir, "", dry).Warnings); !slices.Equal(got, height) {
			t.Errorf("directory (dry %v): lint warnings = %v, want %v", dry, got, height)
		}
	}
	if f := kept("weather", "dir").Findings; len(f) != 1 || f[0].File != "css/app.css" || f[0].Line != 1 {
		t.Errorf("directory: findings = %+v", f)
	}

	// An entry with a name of its own.
	cardDir := filepath.Join(t.TempDir(), "card")
	write(t, filepath.Join(cardDir, "card.htm"), lintPageWithTrouble)
	if got := lintWarningCodes(upsert("nas", "card", cardDir, "card.htm", false).Warnings); !slices.Equal(got, lintTroubleCodes) {
		t.Errorf("entry card.htm: lint warnings = %v", got)
	}
	if f := kept("nas", "card").Findings; f[1].File != "card.htm" || f[1].Line != 3 {
		t.Errorf("entry card.htm: findings = %+v", f)
	}

	// One file is hosted as index.html, and is named so.
	file := filepath.Join(t.TempDir(), "page.html")
	write(t, file, lintPageWithTrouble)
	if got := lintWarningCodes(upsert("climate", "file", file, "", false).Warnings); !slices.Equal(got, lintTroubleCodes) {
		t.Errorf("one file: lint warnings = %v", got)
	}
	if f := kept("climate", "file").Findings; f[0].File != "index.html" || f[0].Line != 2 {
		t.Errorf("one file: findings = %+v", f)
	}

	// A zip is read where it is, on a dry run too. The folder it was made
	// from is no part of the names.
	archive := filepath.Join(t.TempDir(), "pkg.zip")
	zipOf(t, archive, map[string]string{"pkg/index.html": entry, "pkg/css/app.css": css})
	for _, dry := range []bool{true, false} {
		if got := lintWarningCodes(upsert("notes", "zip", archive, "", dry).Warnings); !slices.Equal(got, height) {
			t.Errorf("zip (dry %v): lint warnings = %v, want %v", dry, got, height)
		}
	}
	if f := kept("notes", "zip").Findings; len(f) != 1 || f[0].File != "css/app.css" {
		t.Errorf("zip: findings = %+v", f)
	}

	// An entry that is no HTML page is not looked at: there is no page to
	// check, and so no lint.
	plain := filepath.Join(t.TempDir(), "plain")
	write(t, filepath.Join(plain, "index.html"), entry)
	write(t, filepath.Join(plain, "data.txt"), "#fff\n")
	if res := upsert("photos", "text", plain, "data.txt", false); len(res.Warnings) != 0 {
		t.Errorf("an entry that is no HTML page: warnings %q", res.Warnings)
	}
	if chk := mustCheck(t, svc, "photos", "text"); chk.Lint != nil || !slices.Equal(chk.Sizes, []WidgetSizeCheck{{Size: "s", Lint: checkNone, Measured: checkNone}}) {
		t.Errorf("an entry that is no HTML page: check = %+v", chk)
	}
}

// TestTemplatePagesPassLint: every page the templates render, and their
// stylesheet, is held to what a hosted page is. The lint must have nothing
// to say about them, not even against the smallest canvas there is: their
// layout leans on flex and cuts nothing off that a fixed size causes.
func TestTemplatePagesPassLint(t *testing.T) {
	smallest := widgetlint.Options{Sizes: []uikit.Size{uikit.SizeS}}
	for _, kind := range []string{TemplateMetric, TemplateList, TemplateStatus} {
		for _, size := range []string{"s", "m", "l", "xl"} {
			for _, phone := range []bool{false, true} {
				if size == "xl" && phone {
					continue
				}
				loading := card(kind, size, phone, `{}`)
				loading.State, loading.Reload = templateStateLoading, widgetDataRetryPage
				empty := card(kind, size, phone, `{}`)
				failed := card(kind, size, phone, `{}`)
				failed.State, failed.Empty = templateStateFailed, fetchErrorText("http 503")
				stale := card(kind, size, phone, sample(kind))
				stale.State = templateStateStale
				stale.layout()
				pages := []struct {
					state string
					view  templateView
				}{
					{"data", card(kind, size, phone, sample(kind))},
					{"loading", loading}, {"empty", empty}, {"failed", failed}, {"stale", stale},
				}
				for _, p := range pages {
					for _, opt := range []widgetlint.Options{smallest, {Sizes: []uikit.Size{uikit.Size(size)}}} {
						if got := widgetlint.HTML("index.html", renderTemplate(p.view), opt); len(got) != 0 {
							t.Errorf("%s %s %s %s (%v): findings = %+v", kind, size, deviceName(phone), p.state, opt.Sizes, got)
						}
					}
				}
			}
		}
	}
	for _, phone := range []bool{false, true} {
		if got := widgetlint.CSS("template.css", []byte(templateCSS(phone)), smallest); len(got) != 0 {
			t.Errorf("template stylesheet (phone %v): findings = %+v", phone, got)
		}
	}
	// The golden pages on disk are these pages.
	files, err := filepath.Glob(filepath.Join("testdata", "template", "golden", "*.html"))
	if err != nil || len(files) == 0 {
		t.Fatalf("golden pages: %d, %v", len(files), err)
	}
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := widgetlint.HTML("index.html", raw, smallest); len(got) != 0 {
			t.Errorf("%s: findings = %+v", name, got)
		}
	}
}

// TestPageFilesRead: before a page is installed its files are read from
// wherever they are, the inline page, a directory, one file or a zip, one
// file of the package at a time and by its name from the root.
func TestPageFilesRead(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "site", "index.html"), "entry")
	write(t, filepath.Join(dir, "site", "css", "app.css"), "css")
	one := filepath.Join(dir, "one.html")
	write(t, one, "one")
	if err := os.WriteFile(filepath.Join(dir, "big.html"), make([]byte, widgetLimits.MaxFileBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "pkg.zip")
	zipOf(t, archive, map[string]string{"pkg/index.html": "zentry", "pkg/a.css": "zcss"})
	flat := filepath.Join(dir, "flat.zip")
	zipOf(t, flat, map[string]string{"index.html": "fentry"})

	for _, tc := range []struct {
		name       string
		src, html  string
		read, want string
		ok         bool
	}{
		{"the inline page", "", "<p>x</p>", "index.html", "<p>x</p>", true},
		{"the inline page is the whole package", "", "<p>x</p>", "a.css", "", false},
		{"a directory", filepath.Join(dir, "site"), "", "css/app.css", "css", true},
		{"a directory, the entry", filepath.Join(dir, "site"), "", "index.html", "entry", true},
		{"a directory, no way up", filepath.Join(dir, "site"), "", "../one.html", "", false},
		{"one file is hosted as index.html", one, "", "index.html", "one", true},
		{"one file over the limit", filepath.Join(dir, "big.html"), "", "index.html", "", false},
		{"a zip made from a folder", archive, "", "index.html", "zentry", true},
		{"a zip made from a folder, another file", archive, "", "a.css", "zcss", true},
		{"a zip of the files themselves", flat, "", "index.html", "fentry", true},
		{"not there", filepath.Join(dir, "nope"), "", "index.html", "", false},
	} {
		files := pageFilesOf(tc.src, tc.html)
		got, ok := files.read(tc.read)
		if ok != tc.ok || string(got) != tc.want {
			t.Errorf("%s: read %q = %q, %v; want %q, %v", tc.name, tc.read, got, ok, tc.want, tc.ok)
		}
	}
}

func TestAsPreviewSkipsScrollbarLint(t *testing.T) {
	svc, _, _ := newLintTestSvc(t)
	res, err := svc.UI.UpsertWidget(bg, AgentActor("openclaw"), "weather", WidgetUpsertRequest{
		Name:      "preview",
		Source:    WidgetSourcePage,
		AsPreview: true,
		HTML:      `<!doctype html><html><head><style>.scroller{overflow-y:auto}</style></head><body><div class="scroller">ok</div></body></html>`,
	}, false)
	if err != nil {
		t.Fatalf("upsert preview: %v", err)
	}
	for _, w := range res.Warnings {
		if strings.HasPrefix(w, "lint ") {
			t.Fatalf("unexpected lint warning on preview page: %q", w)
		}
	}
}
