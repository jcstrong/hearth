package service

import (
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

const pageURL = "https://box.tailnet-name.ts.net:8080/weather/now/"

// newEmbedTestSvc is a UI service that knows this machine as "box.lan" and
// gives embed probes a short leash, so a timeout is quick to test.
func newEmbedTestSvc(t *testing.T) (*Services, *store.Store) {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{
		Store:             st,
		DataDir:           t.TempDir(),
		SelfListen:        "0.0.0.0:7700",
		Hostname:          func() string { return "box.lan" },
		Tailnet:           newFakeTailnet("{}"),
		Now:               func() time.Time { return time.Unix(1000, 0) },
		EmbedCheckTimeout: 200 * time.Millisecond,
	})
	return svc, st
}

func seedLink(t *testing.T, st *store.Store, id, name, url string) {
	t.Helper()
	err := st.InsertApp(bg, store.App{
		ID: id, HostID: "local", Name: name, Kind: "link", Source: "discovered",
		Owner: "user", Status: "active", URL: url, CreatedAt: 1, UpdatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
}

// cropRect is a crop inside a 390×844 reference viewport.
func cropRect(x, y, w, h float64) *WidgetCrop {
	return &WidgetCrop{RefWidth: 390, RefHeight: 844, X: x, Y: y, W: w, H: h}
}

func mustUpsert(t *testing.T, svc *Services, appID, name string, sizes []uikit.Size, url string) WriteResult[HomeApp] {
	t.Helper()
	res, err := svc.UI.UpsertWidget(bg, ActorUser, appID, WidgetUpsertRequest{
		Name: name, Source: WidgetSourceEmbed, Sizes: sizes, Refresh: 21600, Embed: &WidgetEmbed{URL: url},
	}, false)
	if err != nil {
		t.Fatalf("upsert %s: %v", name, err)
	}
	return res
}

func mustCrop(t *testing.T, svc *Services, appID, name string, size uikit.Size, c *WidgetCrop) WriteResult[HomeApp] {
	t.Helper()
	res, err := svc.UI.SetWidgetCrop(bg, ActorUser, appID, name, WidgetCropRequest{Size: size, Crop: c}, false)
	if err != nil {
		t.Fatalf("set crop %s %s: %v", name, size, err)
	}
	return res
}

// embedOf returns the embed config of the app's only widget.
func embedOf(t *testing.T, svc *Services, appID, name string) *WidgetEmbed {
	t.Helper()
	h, err := svc.UI.HomeApp(bg, appID)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range h.Widgets {
		if w.Name == name {
			return w.Embed
		}
	}
	t.Fatalf("app %s has no widget %s", appID, name)
	return nil
}

func changeSummaries(t *testing.T, svc *Services) []Change {
	t.Helper()
	cs, err := svc.UI.Changes(bg, ChangeQuery{})
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestSetWidgetCropStoresPerSizeAndReverts(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM, uikit.SizeL}, pageURL)

	mCrop := cropRect(20, 300, 350, 139.5)
	res := mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	if res.Status != StatusApplied || res.ChangeID == "" || len(res.Warnings) != 0 {
		t.Fatalf("first write = %+v", res)
	}
	// The answer already carries the crop, under its size, and no default.
	if e := embedOf(t, svc, "weather", "now"); len(e.Crops) != 1 || e.Crops[uikit.SizeM] != *mCrop || e.Crop != nil {
		t.Fatalf("crops after setting m = %+v", e)
	}
	if e := res.Result.Widgets[0].Embed; len(e.Crops) != 1 || e.Crops[uikit.SizeM] != *mCrop {
		t.Fatalf("answer's crops = %+v", e)
	}
	// The change record says a region was framed, not that a widget was configured.
	cs := changeSummaries(t, svc)
	if len(cs) != 2 || cs[0].Summary != "框选 Weather 的组件 now（M）" || cs[0].Kind != "app" || cs[0].Target != "app:weather" ||
		cs[1].Summary != "配置 Weather 的组件 now（embed）" {
		t.Fatalf("changes = %+v", cs)
	}
	setM := cs[0].ID

	// Another size gets its own crop; the two differ in proportion.
	lCrop := cropRect(0, 120, 390, 390)
	res, err := svc.UI.SetWidgetCrop(bg, AgentActor("assistant"), "weather", "now", WidgetCropRequest{Size: uikit.SizeL, Crop: lCrop}, false)
	if err != nil {
		t.Fatalf("agent set crop l: %v", err)
	}
	cs = changeSummaries(t, svc)
	if len(cs) != 3 || cs[0].Summary != "框选 Weather 的组件 now（L）" || cs[0].Actor != "agent:assistant" {
		t.Fatalf("agent change = %+v", cs)
	}
	setL := cs[0].ID
	e := embedOf(t, svc, "weather", "now")
	if e.Crops[uikit.SizeM] != *mCrop || e.Crops[uikit.SizeL] != *lCrop {
		t.Fatalf("crops after setting l = %+v", e)
	}

	// Writing the same crop again changes nothing and records nothing.
	res = mustCrop(t, svc, "weather", "now", uikit.SizeM, cropRect(20, 300, 350, 139.5))
	if res.ChangeID != "" || !slices.Equal(res.Warnings, []string{noChangeWarning}) {
		t.Fatalf("same crop = %+v", res)
	}
	if cs := changeSummaries(t, svc); len(cs) != 3 {
		t.Fatalf("a no-change write was recorded: %d changes", len(cs))
	}

	// A dry run answers with what would be stored and stores nothing.
	res, err = svc.UI.SetWidgetCrop(bg, ActorUser, "weather", "now", WidgetCropRequest{Size: uikit.SizeM, Crop: cropRect(0, 0, 390, 189)}, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusDryRun || res.ChangeID != "" || res.Result.Widgets[0].Embed.Crops[uikit.SizeM] != *cropRect(0, 0, 390, 189) {
		t.Fatalf("dry run = %+v", res)
	}
	if e := embedOf(t, svc, "weather", "now"); e.Crops[uikit.SizeM] != *mCrop || len(changeSummaries(t, svc)) != 3 {
		t.Fatalf("dry run touched the stored crops: %+v", e)
	}

	// Undoing the later write takes that size's crop and leaves the other.
	if _, err := svc.UI.Revert(bg, ActorUser, setM, false); errCode(err) != "revert_conflict" {
		t.Fatalf("reverting under a later change: %v", err)
	}
	if _, err := svc.UI.Revert(bg, ActorUser, setL, false); err != nil {
		t.Fatalf("revert set l: %v", err)
	}
	if e := embedOf(t, svc, "weather", "now"); len(e.Crops) != 1 || e.Crops[uikit.SizeM] != *mCrop {
		t.Fatalf("crops after reverting l = %+v", e)
	}
	// The revert is a change of its own, so undoing the earlier write now
	// means undoing what came after it too.
	if _, err := svc.UI.Revert(bg, ActorUser, setM, false); errCode(err) != "revert_conflict" {
		t.Fatalf("reverting under later changes: %v", err)
	}
	undo, err := svc.UI.Revert(bg, ActorUser, setM, true)
	if err != nil {
		t.Fatalf("revert set m with what followed: %v", err)
	}
	if undo.Result.Summary != "还原：框选 Weather 的组件 now（M）（含之后 2 项）" {
		t.Fatalf("revert summary = %q", undo.Result.Summary)
	}
	if e := embedOf(t, svc, "weather", "now"); len(e.Crops) != 0 || e.Crop != nil {
		t.Fatalf("crops after reverting m = %+v", e)
	}

	// Clearing is a change of its own, and undoing it brings the crop back.
	mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	res = mustCrop(t, svc, "weather", "now", uikit.SizeM, nil)
	if res.ChangeID == "" {
		t.Fatalf("clearing was not recorded: %+v", res)
	}
	if e := embedOf(t, svc, "weather", "now"); len(e.Crops) != 0 || e.Crop != nil {
		t.Fatalf("crops after clearing = %+v", e)
	}
	cs = changeSummaries(t, svc)
	if cs[0].Summary != "清除 Weather 的组件 now 在 M 上的框选" || cs[0].ID != res.ChangeID {
		t.Fatalf("clear change = %+v", cs[0])
	}
	if _, err := svc.UI.Revert(bg, ActorUser, res.ChangeID, false); err != nil {
		t.Fatalf("revert clear: %v", err)
	}
	if e := embedOf(t, svc, "weather", "now"); *e.CropFor(uikit.SizeM) != *mCrop {
		t.Fatalf("crops after reverting the clear = %+v", e)
	}

	// Clearing a size that has no crop changes nothing.
	if res = mustCrop(t, svc, "weather", "now", uikit.SizeL, nil); res.ChangeID != "" || len(res.Warnings) != 1 {
		t.Fatalf("clearing an uncropped size = %+v", res)
	}
}

// A widget that predates per-size crops has one default crop. Clearing a size
// takes the default out of its way without moving it for the other sizes.
func TestSetWidgetCropClearMovesTheDefaultAside(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	def := cropRect(10, 40, 370, 180)
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL},
		Embed: &WidgetEmbed{URL: pageURL, Crop: def},
	}, false); err != nil {
		t.Fatal(err)
	}
	e := embedOf(t, svc, "weather", "now")
	if *e.CropFor(uikit.SizeM) != *def || *e.CropFor(uikit.SizeL) != *def {
		t.Fatalf("the default should serve both sizes: %+v", e)
	}

	// Setting one size leaves the default for the other.
	mCrop := cropRect(0, 500, 390, 189)
	mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	e = embedOf(t, svc, "weather", "now")
	if *e.CropFor(uikit.SizeM) != *mCrop || *e.CropFor(uikit.SizeL) != *def || e.Crop == nil {
		t.Fatalf("after setting m = %+v", e)
	}

	// Clearing l, which only showed the default, leaves it without a crop;
	// m keeps the crop the user drew.
	res := mustCrop(t, svc, "weather", "now", uikit.SizeL, nil)
	if res.ChangeID == "" {
		t.Fatal("clearing a size that showed the default crop must be a change")
	}
	e = embedOf(t, svc, "weather", "now")
	if e.Crop != nil || len(e.Crops) != 1 || *e.CropFor(uikit.SizeM) != *mCrop || e.CropFor(uikit.SizeL) != nil {
		t.Fatalf("after clearing l = %+v", e)
	}

	// The same with a size that has no crop of its own next to one that
	// inherits: the inherited crop is written out before the default goes.
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL, uikit.SizeXL},
		Embed: &WidgetEmbed{URL: pageURL, Crop: def},
	}, false); err != nil {
		t.Fatal(err)
	}
	mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	mustCrop(t, svc, "weather", "now", uikit.SizeL, nil)
	e = embedOf(t, svc, "weather", "now")
	if e.Crop != nil || len(e.Crops) != 2 || *e.CropFor(uikit.SizeM) != *mCrop || *e.CropFor(uikit.SizeXL) != *def || e.CropFor(uikit.SizeL) != nil {
		t.Fatalf("xl should keep what it showed: %+v", e)
	}
}

func TestSetWidgetCropRejects(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM}, pageURL)
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "panel", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeL}, HTML: "<!doctype html><html><body><div class=\"w\">x</div></body></html>",
	}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "summary", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS}, Template: &WidgetTemplate{Kind: "metric"},
	}, false); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		req  WidgetCropRequest
		want string
		hint string
	}{
		{"no size", WidgetCropRequest{}, "invalid_size", "s, m, l, xl"},
		{"icon is not a size a widget covers", WidgetCropRequest{Size: uikit.SizeIcon}, "invalid_size", ""},
		{"unknown size", WidgetCropRequest{Size: "xxl", Crop: cropRect(0, 0, 100, 100)}, "invalid_size", ""},
		{"crop out of the viewport", WidgetCropRequest{Size: uikit.SizeM, Crop: cropRect(300, 800, 390, 189)}, "invalid_widget", "x+w"},
		{"crop too small", WidgetCropRequest{Size: uikit.SizeM, Crop: cropRect(0, 0, 10, 10)}, "invalid_widget", ""},
		{"size the widget does not cover", WidgetCropRequest{Size: uikit.SizeXL, Crop: cropRect(0, 0, 100, 100)}, "invalid_size", "frame one of: m"},
	}
	for _, tc := range cases {
		_, err := svc.UI.SetWidgetCrop(bg, ActorUser, "weather", "now", tc.req, false)
		if errCode(err) != tc.want || (tc.hint != "" && !strings.Contains(fixHint(err), tc.hint)) {
			t.Errorf("%s: err = %v (code %s), want %s with hint containing %q", tc.name, err, errCode(err), tc.want, tc.hint)
		}
	}

	for _, tc := range []struct {
		name, widget string
		want         string
	}{
		{"a page widget", "panel", "invalid_widget"},
		{"a template widget", "summary", "invalid_widget"},
		{"no such widget", "nope", "widget_not_found"},
	} {
		_, err := svc.UI.SetWidgetCrop(bg, ActorUser, "weather", tc.widget, WidgetCropRequest{Size: uikit.SizeM, Crop: cropRect(0, 0, 100, 100)}, false)
		if errCode(err) != tc.want {
			t.Errorf("%s: err = %v, want %s", tc.name, err, tc.want)
		}
		if tc.want == "invalid_widget" && !strings.Contains(fixHint(err), "source=embed") {
			t.Errorf("%s: hint = %q, want it to say how to fix it", tc.name, fixHint(err))
		}
	}
	if _, err := svc.UI.SetWidgetCrop(bg, ActorUser, "no-app", "now", WidgetCropRequest{Size: uikit.SizeM, Crop: cropRect(0, 0, 100, 100)}, false); errCode(err) != "app_not_found" {
		t.Errorf("unknown app: %v", err)
	}
	if _, err := svc.UI.SetWidgetCrop(bg, Actor("not valid!"), "weather", "now", WidgetCropRequest{Size: uikit.SizeM, Crop: cropRect(0, 0, 100, 100)}, false); errCode(err) != "invalid_actor" {
		t.Errorf("bad actor: %v", err)
	}
	// None of it left a trace.
	if cs := changeSummaries(t, svc); len(cs) != 3 {
		t.Fatalf("rejected writes were recorded: %d changes", len(cs))
	}
}

// A declaration updated for the same page keeps the crops drawn on it; a new
// page does not, and the write says so.
func TestUpsertWidgetKeepsCropsForTheSameURL(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM, uikit.SizeL}, pageURL)
	mCrop, lCrop := cropRect(20, 300, 350, 139.5), cropRect(0, 120, 390, 390)
	mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	mustCrop(t, svc, "weather", "now", uikit.SizeL, lCrop)

	// Sizes and refresh change; the request carries no crops.
	res, err := svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL, uikit.SizeXL}, Refresh: 3600, Embed: &WidgetEmbed{URL: pageURL},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	e := res.Result.Widgets[0].Embed
	if e.Crops[uikit.SizeM] != *mCrop || e.Crops[uikit.SizeL] != *lCrop || len(res.Warnings) != 0 {
		t.Fatalf("crops after updating sizes = %+v, warnings %v", e, res.Warnings)
	}

	// The legacy default crop is kept the same way.
	def := cropRect(0, 0, 390, 844)
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "legacy", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeS}, Embed: &WidgetEmbed{URL: pageURL, Crop: def},
	}, false); err != nil {
		t.Fatal(err)
	}
	res, err = svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "legacy", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeS}, Refresh: 60, Embed: &WidgetEmbed{URL: pageURL},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if e := res.Result.Widgets[1].Embed; e.Crop == nil || *e.Crop != *def {
		t.Fatalf("default crop after update = %+v", e)
	}

	// A crops map that is sent replaces the stored one, an empty one included.
	res, err = svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL, uikit.SizeXL},
		Embed: &WidgetEmbed{URL: pageURL, Crops: map[uikit.Size]WidgetCrop{}},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if e := res.Result.Widgets[0].Embed; len(e.Crops) != 0 {
		t.Fatalf("an empty crops map must clear the crops: %+v", e)
	}

	// A widget that has no crops and changes its url gets no warning.
	seedLink(t, st, "nas", "NAS", "https://box.tailnet-name.ts.net:8096/")
	mustUpsert(t, svc, "nas", "fresh", []uikit.Size{uikit.SizeS}, "https://example.test/a/")
	res, err = svc.UI.UpsertWidget(bg, ActorUser, "nas", WidgetUpsertRequest{
		Name: "fresh", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeS}, Embed: &WidgetEmbed{URL: "https://example.test/b/"},
	}, false)
	if err != nil || len(res.Warnings) != 0 {
		t.Fatalf("url change without crops: %+v, %v", res.Warnings, err)
	}

	// A new page under drawn crops drops them and says so, applied or dry.
	mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	other := "https://box.tailnet-name.ts.net:8080/weather/hourly/"
	for _, dry := range []bool{true, false} {
		res, err = svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
			Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL, uikit.SizeXL},
			Embed: &WidgetEmbed{URL: other},
		}, dry)
		if err != nil {
			t.Fatalf("url change (dry %v): %v", dry, err)
		}
		want := StatusApplied
		if dry {
			want = StatusDryRun
		}
		if res.Status != want || !slices.Equal(res.Warnings, []string{embedURLChangedWarning}) || len(res.Result.Widgets[0].Embed.Crops) != 0 {
			t.Fatalf("url change under crops (dry %v) = %+v", dry, res)
		}
		if dry {
			if e := embedOf(t, svc, "weather", "now"); e.Crops[uikit.SizeM] != *mCrop {
				t.Fatalf("dry run dropped the stored crops: %+v", e)
			}
		}
	}
	if e := embedOf(t, svc, "weather", "now"); e.URL != other || len(e.Crops) != 0 {
		t.Fatalf("crops after the url change = %+v", e)
	}

	// A crop sent along with a new page is stored. The warning is about what
	// was drawn before: it comes when the old declaration had a crop, a default
	// one included, and not when it had none.
	res, err = svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM},
		Embed: &WidgetEmbed{URL: pageURL, Crop: def},
	}, false)
	if err != nil || len(res.Warnings) != 0 {
		t.Fatalf("url change with a new crop, nothing drawn before = %+v, %v", res, err)
	}
	if e := embedOf(t, svc, "weather", "now"); e.URL != pageURL || e.Crop == nil || *e.Crop != *def || len(e.Crops) != 0 {
		t.Fatalf("after url change with a new crop = %+v", e)
	}
	res, err = svc.UI.UpsertWidget(bg, ActorUser, "weather", WidgetUpsertRequest{
		Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM},
		Embed: &WidgetEmbed{URL: other, Crop: def},
	}, false)
	if err != nil || !slices.Equal(res.Warnings, []string{embedURLChangedWarning}) {
		t.Fatalf("url change under a default crop = %+v, %v", res, err)
	}
}

// SetMeta replaces the whole widget list; declarations that keep their page
// keep their crops.
func TestSetMetaKeepsCropsForTheSameURL(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM}, pageURL)
	mustUpsert(t, svc, "weather", "legacy", []uikit.Size{uikit.SizeL}, pageURL)
	mCrop, def := cropRect(20, 300, 350, 139.5), cropRect(0, 0, 390, 390)
	mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	if _, err := svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{Widgets: &[]WidgetDecl{
		{Name: "legacy", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeL}, Embed: &WidgetEmbed{URL: pageURL, Crop: def}},
		{Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM}, Embed: &WidgetEmbed{URL: pageURL}},
	}}, false); err != nil {
		t.Fatal(err)
	}

	// Same pages, new refresh: both crops stay, and nothing is warned.
	res, err := svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{Widgets: &[]WidgetDecl{
		{Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeXL}, Refresh: 60, Embed: &WidgetEmbed{URL: pageURL}},
		{Name: "legacy", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeL}, Refresh: 60, Embed: &WidgetEmbed{URL: pageURL}},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 || res.Result.Widgets[0].Embed.Crops[uikit.SizeM] != *mCrop || *res.Result.Widgets[1].Embed.Crop != *def {
		t.Fatalf("widgets after replacing the list = %+v, warnings %v", res.Result.Widgets, res.Warnings)
	}

	// An empty crops map sent for a widget clears its crops; the others are untouched.
	res, err = svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{Widgets: &[]WidgetDecl{
		{Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM}, Embed: &WidgetEmbed{URL: pageURL, Crops: map[uikit.Size]WidgetCrop{}}},
		{Name: "legacy", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeL}, Embed: &WidgetEmbed{URL: pageURL}},
	}}, false)
	if err != nil || len(res.Result.Widgets[0].Embed.Crops) != 0 || res.Result.Widgets[1].Embed.Crop == nil {
		t.Fatalf("empty crops map = %+v, %v", res.Result.Widgets, err)
	}

	// A changed page under a crop drops it and says so; the other widget is fine.
	mustCrop(t, svc, "weather", "now", uikit.SizeM, mCrop)
	res, err = svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{Widgets: &[]WidgetDecl{
		{Name: "now", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM}, Embed: &WidgetEmbed{URL: "https://example.test/other/"}},
		{Name: "legacy", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeL}, Embed: &WidgetEmbed{URL: pageURL}},
	}}, false)
	if err != nil || !slices.Equal(res.Warnings, []string{embedURLChangedWarning}) || res.Result.Widgets[0].Embed.Crops != nil {
		t.Fatalf("url change under a crop = %+v, %v", res.Warnings, err)
	}

	// Undoing that write brings the crop back with the old page.
	if _, err := svc.UI.Revert(bg, ActorUser, res.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	if e := embedOf(t, svc, "weather", "now"); e.URL != pageURL || e.Crops[uikit.SizeM] != *mCrop {
		t.Fatalf("crops after reverting the list = %+v", e)
	}
}

// Hearth refuses to be embedded under any address that names the machine it
// runs on, and only under its own port.
func TestRejectSelfEmbedOnEveryAddressOfThisMachine(t *testing.T) {
	svc, _ := newEmbedTestSvc(t)
	lan := ""
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
				lan = ipnet.IP.String()
				break
			}
		}
	}
	rejected := []string{
		"http://127.0.0.1:7700/",
		"http://localhost:7700/",
		"http://LOCALHOST.:7700/",
		"http://[::1]:7700/",
		"http://0.0.0.0:7700/",
		"http://box.lan:7700/",
		"http://BOX.LAN.:7700/",
		"http://box:7700/some/page",
		"https://box.lan:7700/",
	}
	if lan != "" {
		rejected = append(rejected, "http://"+net.JoinHostPort(lan, "7700")+"/", "https://"+lan+":7700/")
	}
	for _, u := range rejected {
		if err := svc.UI.rejectSelfEmbed(bg, u); errCode(err) != "embed_self_forbidden" {
			t.Errorf("rejectSelfEmbed(%s) = %v, want embed_self_forbidden", u, err)
		}
	}
	allowed := []string{
		"http://127.0.0.1:8096/",
		"http://box.lan:8501/", // an app's access port
		"http://192.168.1.10:7700/",
		"https://box.tailnet-name.ts.net:7700/",
		"not a url",
		"ftp://box.lan:7700/",
	}
	if lan != "" {
		allowed = append(allowed, "http://"+lan+":8096/")
	}
	for _, u := range allowed {
		if err := svc.UI.rejectSelfEmbed(bg, u); err != nil {
			t.Errorf("rejectSelfEmbed(%s) = %v, want nil", u, err)
		}
	}
	// When `hearth serve` recorded another listen port in the store, one-shot
	// CLI / MCP processes without HEARTH_LISTEN reject the running server's port.
	if err := svc.Apps.d.Store.SetSetting(bg, SettingServerListen, "[::]:17700"); err != nil {
		t.Fatal(err)
	}
	if err := svc.UI.rejectSelfEmbed(bg, "http://127.0.0.1:17700/apps/system/"); errCode(err) != "embed_self_forbidden" {
		t.Errorf("rejectSelfEmbed on recorded port 17700 = %v, want embed_self_forbidden", err)
	}
	// Without a listen port nothing is Hearth's own.
	bare := &UIService{d: Deps{}}
	if err := bare.rejectSelfEmbed(bg, "http://127.0.0.1:7700/"); err != nil {
		t.Errorf("no listen address: %v", err)
	}
}

func TestValidateWidgetCrops(t *testing.T) {
	good := cropRect(0, 0, 390, 189)
	cases := []struct {
		name    string
		crops   map[uikit.Size]WidgetCrop
		want    string
		message string
	}{
		{"a size that has no card", map[uikit.Size]WidgetCrop{"md": *good}, "invalid_widget", `crop for size "md"`},
		{"icon", map[uikit.Size]WidgetCrop{uikit.SizeIcon: *good}, "invalid_widget", `crop for size "icon"`},
		{"a null crop", map[uikit.Size]WidgetCrop{uikit.SizeM: {}}, "invalid_widget", "invalid crop for size m"},
		{"a crop out of range", map[uikit.Size]WidgetCrop{uikit.SizeXL: *cropRect(0, 8200, 390, 189)}, "invalid_widget", "invalid crop for size xl"},
		{"invalid crop fit", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "stretch"}}, "invalid_widget", "invalid crop fit"},
		{"invalid crop fill", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Fill: "blur"}}, "invalid_widget", "invalid crop fill"},
		{"invalid crop edge kind", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Edges: &WidgetCropEdges{N: &WidgetCropEdge{Kind: "radial"}}}}, "invalid_widget", "invalid crop edge n kind"},
		{"invalid crop edge color", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Edges: &WidgetCropEdges{S: &WidgetCropEdge{Kind: "flat", C: "red"}}}}, "invalid_widget", "invalid flat crop edge s"},
		{"invalid crop grad stops", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Edges: &WidgetCropEdges{W: &WidgetCropEdge{Kind: "grad", Stops: []WidgetCropStop{{P: 0, C: "#FFFFFF"}}}}}}, "invalid_widget", "invalid gradient crop edge w stops"},
		{"invalid crop corner color", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Corners: &WidgetCropCorners{NW: "#123"}}}, "invalid_widget", "invalid crop corner nw color"},
		{"invalid crop scheme source", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Schemes: &WidgetCropSchemes{Light: &WidgetCropScheme{Source: "derived"}}}}, "invalid_widget", "invalid crop scheme light source"},
		{"invalid crop scheme edge", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Schemes: &WidgetCropSchemes{Dark: &WidgetCropScheme{Source: "manual", Edges: &WidgetCropEdges{N: &WidgetCropEdge{Kind: "flat", C: "bad"}}}}}}, "invalid_widget", "invalid flat crop edge n"},
		{"invalid crop engine", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Engine: "trident"}}, "invalid_widget", "invalid crop engine"},
		{"invalid crop engine viewport", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Engines: &WidgetCropEngines{Chromium: &WidgetCropRect{RefWidth: 100, RefHeight: 860, X: 0, Y: 0, W: 100, H: 100}}}}, "invalid_widget", "invalid crop for engine chromium"},
		{"invalid crop engine bounds", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Engines: &WidgetCropEngines{WebKit: &WidgetCropRect{RefWidth: 390, RefHeight: 860, X: 300, Y: 0, W: 200, H: 100}}}}, "invalid_widget", "invalid crop for engine webkit"},
		{"invalid crop engine small", map[uikit.Size]WidgetCrop{uikit.SizeM: {RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Engines: &WidgetCropEngines{Gecko: &WidgetCropRect{RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 10, H: 100}}}}, "invalid_widget", "invalid crop for engine gecko"},
	}
	for _, tc := range cases {
		ws := []WidgetDecl{{Name: "w", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM}, Embed: &WidgetEmbed{URL: pageURL, Crops: tc.crops}}}
		err := validateWidgets("link", ws)
		if errCode(err) != tc.want || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: err = %v, want %s saying %s", tc.name, err, tc.want, tc.message)
		}
	}
	// Every size may carry a crop, whether or not the widget declares it.
	ws := []WidgetDecl{{Name: "w", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM},
		Embed: &WidgetEmbed{URL: pageURL, Crop: good, Crops: map[uikit.Size]WidgetCrop{
			uikit.SizeM: *good,
			uikit.SizeXL: {
				RefWidth: 390, RefHeight: 860, X: 0, Y: 0, W: 200, H: 150, Fit: "contain", Fill: "edge",
				Edges: &WidgetCropEdges{
					N: &WidgetCropEdge{Kind: "flat", C: "#1E1B4B"},
					S: &WidgetCropEdge{Kind: "grad", Stops: []WidgetCropStop{{P: 0, C: "#1E1B4B"}, {P: 1, C: "#312E81"}}},
				},
				Corners: &WidgetCropCorners{NW: "#1E1B4B", NE: "#312E81"},
				Schemes: &WidgetCropSchemes{
					Light: &WidgetCropScheme{
						Source:  "auto",
						Edges:   &WidgetCropEdges{N: &WidgetCropEdge{Kind: "flat", C: "#EEEEFF"}},
						Corners: &WidgetCropCorners{NW: "#EEEEFF"},
					},
					Dark: &WidgetCropScheme{
						Source:  "manual",
						Edges:   &WidgetCropEdges{N: &WidgetCropEdge{Kind: "flat", C: "#0F1217"}},
						Corners: &WidgetCropCorners{NW: "#0F1217"},
					},
				},
				Engine: "webkit",
				Engines: &WidgetCropEngines{
					Chromium: &WidgetCropRect{RefWidth: 390, RefHeight: 860, X: 0, Y: 20, W: 200, H: 160},
					Gecko:    &WidgetCropRect{RefWidth: 390, RefHeight: 860, X: 0, Y: 10, W: 200, H: 155},
				},
			},
		}}}}
	if err := validateWidgets("link", ws); err != nil {
		t.Errorf("valid crops: %v", err)
	}
	// crops is omitted when empty and read back when present.
	raw, _ := json.Marshal(WidgetEmbed{URL: pageURL, Crops: map[uikit.Size]WidgetCrop{}})
	if string(raw) != `{"url":"`+pageURL+`"}` {
		t.Errorf("empty crops = %s", raw)
	}
	var back WidgetEmbed
	if err := json.Unmarshal([]byte(`{"url":"https://a.test/","crop":null,"crops":{"m":{"ref_width":390,"ref_height":844,"x":1,"y":2,"w":300,"h":139.5,"fit":"contain","fill":"edge","edges":{"n":{"kind":"flat","c":"#112233"},"e":{"kind":"grad","stops":[{"p":0,"c":"#112233"},{"p":1,"c":"#445566"}]}},"corners":{"nw":"#112233"},"engine":"webkit","engines":{"chromium":{"ref_width":390,"ref_height":900,"x":1,"y":24,"w":300,"h":150}}}}}`), &back); err != nil || len(back.Crops) != 1 || back.Crop != nil || back.Crops[uikit.SizeM].Fit != "contain" || back.Crops[uikit.SizeM].Fill != "edge" || back.Crops[uikit.SizeM].Edges == nil || back.Crops[uikit.SizeM].Edges.N.C != "#112233" || len(back.Crops[uikit.SizeM].Edges.E.Stops) != 2 || back.Crops[uikit.SizeM].Corners.NW != "#112233" || back.Crops[uikit.SizeM].Engine != "webkit" || back.Crops[uikit.SizeM].Engines == nil || back.Crops[uikit.SizeM].Engines.Chromium == nil || back.Crops[uikit.SizeM].Engines.Chromium.Y != 24 || back.Crops[uikit.SizeM].Engines.Chromium.RefHeight != 900 {
		t.Errorf("crops from json = %+v, %v", back, err)
	}
	if c := back.CropFor(uikit.SizeL); c != nil {
		t.Errorf("a size without a crop and no default = %+v", c)
	}
}

func TestSetWidgetCropEngineOverridesAndReverts(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")
	mustUpsert(t, svc, "weather", "now", []uikit.Size{uikit.SizeM}, pageURL)

	// First crop records only source engine with no overrides.
	first := &WidgetCrop{
		RefWidth: 390, RefHeight: 1600, X: 17, Y: 141, W: 353, H: 139,
		Fit: "contain", Fill: "edge",
		Schemes: &WidgetCropSchemes{
			Dark: &WidgetCropScheme{Source: "manual", Edges: &WidgetCropEdges{N: &WidgetCropEdge{Kind: "flat", C: "#131D30"}}},
		},
		Engine: "webkit",
	}
	mustCrop(t, svc, "weather", "now", uikit.SizeM, first)
	got := embedOf(t, svc, "weather", "now").Crops[uikit.SizeM]
	if got.Engine != "webkit" || got.Engines != nil || got.Schemes == nil || got.Schemes.Dark == nil {
		t.Fatalf("first crop = %+v", got)
	}

	// Second save adds a chromium refinement while preserving top-level webkit crop and schemes.
	refined := &WidgetCrop{
		RefWidth: 390, RefHeight: 1600, X: 17, Y: 141, W: 353, H: 139,
		Fit: "contain", Fill: "edge",
		Schemes: first.Schemes,
		Engine:  "webkit",
		Engines: &WidgetCropEngines{
			Chromium: &WidgetCropRect{RefWidth: 390, RefHeight: 1600, X: 17, Y: 152, W: 353, H: 155},
		},
	}
	mustCrop(t, svc, "weather", "now", uikit.SizeM, refined)
	got = embedOf(t, svc, "weather", "now").Crops[uikit.SizeM]
	if got.Y != 141 || got.Engine != "webkit" || got.Engines == nil || got.Engines.Chromium == nil || got.Engines.Chromium.Y != 152 || got.Engines.Chromium.H != 155 || got.Schemes == nil || got.Schemes.Dark.Edges.N.C != "#131D30" {
		t.Fatalf("refined crop = %+v", got)
	}

	// Re-framing to another region clears engine overrides; reverting brings them back.
	reframed := &WidgetCrop{
		RefWidth: 390, RefHeight: 1600, X: 17, Y: 900, W: 353, H: 180,
		Fit: "contain", Fill: "edge",
		Schemes: first.Schemes,
		Engine:  "chromium",
	}
	res := mustCrop(t, svc, "weather", "now", uikit.SizeM, reframed)
	got = embedOf(t, svc, "weather", "now").Crops[uikit.SizeM]
	if got.Y != 900 || got.Engine != "chromium" || got.Engines != nil {
		t.Fatalf("reframed crop = %+v", got)
	}
	if _, err := svc.UI.Revert(bg, ActorUser, res.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	got = embedOf(t, svc, "weather", "now").Crops[uikit.SizeM]
	if got.Y != 141 || got.Engine != "webkit" || got.Engines == nil || got.Engines.Chromium == nil || got.Engines.Chromium.Y != 152 {
		t.Fatalf("reverted crop = %+v", got)
	}
}

// The preview settings go through the meta write and its change record.
func TestSetMetaPreviewFields(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedLink(t, st, "weather", "Weather", "https://box.tailnet-name.ts.net:8080/")

	// An app that never had preview settings already reads as auto, with no
	// preview address: the orientation is always on the wire, so a page can
	// tell that the server knows these settings and show them from the start.
	if h, err := svc.UI.HomeApp(bg, "weather"); err != nil || h.PreviewURL != "" || h.PreviewOrientation != "auto" {
		t.Fatalf("a fresh app's preview = %q / %q, %v", h.PreviewURL, h.PreviewOrientation, err)
	}

	preview, portrait := "http://192.168.1.20:8080/mobile/", "portrait"
	res, err := svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{PreviewURL: &preview, PreviewOrientation: &portrait}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Result.PreviewURL != preview || res.Result.PreviewOrientation != portrait || res.ChangeID == "" {
		t.Fatalf("preview write = %+v", res)
	}
	if h, err := svc.UI.HomeApp(bg, "weather"); err != nil || h.PreviewURL != preview || h.PreviewOrientation != portrait {
		t.Fatalf("home app preview = %q / %q, %v", h.PreviewURL, h.PreviewOrientation, err)
	}
	if cs := changeSummaries(t, svc); len(cs) != 1 || cs[0].Summary != "修改 Weather 的信息" {
		t.Fatalf("changes = %+v", cs)
	}

	// Undoing it goes back to the defaults, in both the record and the app:
	// nothing stored, which reads as auto again.
	if _, err := svc.UI.Revert(bg, ActorUser, res.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	if h, err := svc.UI.HomeApp(bg, "weather"); err != nil || h.PreviewURL != "" || h.PreviewOrientation != "auto" {
		t.Fatalf("after revert = %q / %q, %v", h.PreviewURL, h.PreviewOrientation, err)
	}

	// Each field alone, cleared by "", "auto" being the default spelling of ""
	// and reading as itself on the way out.
	landscape := "landscape"
	res, err = svc.UI.SetMeta(bg, AgentActor("helper"), "weather", AppMetaPatch{PreviewOrientation: &landscape}, false)
	if err != nil || res.Result.PreviewOrientation != "landscape" || res.Result.PreviewURL != "" {
		t.Fatalf("orientation alone = %+v, %v", res, err)
	}
	auto := " auto "
	if res, err = svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{PreviewOrientation: &auto}, false); err != nil || res.Result.PreviewOrientation != "auto" || res.ChangeID == "" {
		t.Fatalf("auto = %+v, %v", res, err)
	}
	empty := ""
	if res, err = svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{PreviewOrientation: &empty}, false); err != nil || res.ChangeID != "" || !slices.Equal(res.Warnings, []string{noChangeWarning}) {
		t.Fatalf("auto over auto = %+v, %v", res, err)
	}
	trimmed := "  http://192.168.1.20:8096/mobile/ "
	res, err = svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{PreviewURL: &trimmed}, true)
	if err != nil || res.Status != StatusDryRun || res.Result.PreviewURL != "http://192.168.1.20:8096/mobile/" {
		t.Fatalf("dry run = %+v, %v", res, err)
	}
	if h, _ := svc.UI.HomeApp(bg, "weather"); h.PreviewURL != "" {
		t.Fatalf("dry run stored the address: %q", h.PreviewURL)
	}

	// A rename in the same write as a preview change is not "renamed to".
	name := "Climate"
	res, err = svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{Name: &name, PreviewURL: &preview}, false)
	if err != nil || res.Result.Name != "Climate" || res.Result.PreviewURL != preview {
		t.Fatalf("rename + preview = %+v, %v", res, err)
	}
	if cs := changeSummaries(t, svc); cs[0].Summary != "修改 Weather 的信息" {
		t.Fatalf("rename with another change = %q", cs[0].Summary)
	}
	res, err = svc.UI.SetMeta(bg, ActorUser, "weather", AppMetaPatch{Name: strp("Weather")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if cs := changeSummaries(t, svc); cs[0].Summary != "把 Climate 改名为 Weather" {
		t.Fatalf("a rename alone = %q", cs[0].Summary)
	}
	// Both kinds of actor may write it; the record says which.
	if cs := changeSummaries(t, svc); !slices.ContainsFunc(cs, func(c Change) bool { return c.Actor == "agent:helper" }) {
		t.Fatalf("the agent's write is not in the log: %+v", cs)
	}

	// What is refused.
	bad := []struct {
		name string
		p    AppMetaPatch
		want string
	}{
		{"a preview address that is not http(s)", AppMetaPatch{PreviewURL: strp("ftp://192.168.1.20/mobile/")}, "invalid_url"},
		{"a relative preview address", AppMetaPatch{PreviewURL: strp("/mobile/")}, "invalid_url"},
		{"a preview address with user info", AppMetaPatch{PreviewURL: strp("http://user:pass@192.168.1.20/")}, "invalid_url"},
		{"an unknown orientation", AppMetaPatch{PreviewOrientation: strp("square")}, "invalid_orientation"},
		{"an empty patch", AppMetaPatch{}, "empty_patch"},
	}
	for _, tc := range bad {
		_, err := svc.UI.SetMeta(bg, ActorUser, "weather", tc.p, false)
		if errCode(err) != tc.want {
			t.Errorf("%s: err = %v, want %s", tc.name, err, tc.want)
		}
		if tc.want == "invalid_url" && !strings.Contains(err.Error(), "preview_url") {
			t.Errorf("%s: the message should name preview_url: %v", tc.name, err)
		}
	}
}

// AgentUser2 is a second user spelling, to show both actor kinds write.
func AgentUser2() Actor { return Actor("agent:helper") }

func TestSetMetaSyncsEmbedWidgetsOnAddressChange(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	err := st.InsertApp(bg, store.App{
		ID:        "panel",
		HostID:    "local",
		Name:      "Panel",
		Kind:      "link",
		Source:    "manual",
		Owner:     "user",
		Status:    "active",
		URL:       "http://192.168.1.10:8080/dash?tab=1",
		LocalURL:  "http://192.168.1.10:8080/",
		RemoteURL: "https://old.example.ts.net/",
		CreatedAt: 1,
		UpdatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	mustUpsert(t, svc, "panel", "region-m", []uikit.Size{uikit.SizeM}, "http://192.168.1.10:8080/dash?tab=1")
	mCrop := cropRect(10, 20, 300, 150)
	mustCrop(t, svc, "panel", "region-m", uikit.SizeM, mCrop)

	// Subpath on the same origin, plus widget-level remote_url, and an unrelated third-party embed.
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "panel", WidgetUpsertRequest{
		Name:    "sub",
		Source:  WidgetSourceEmbed,
		Sizes:   []uikit.Size{uikit.SizeL},
		Refresh: 21600,
		Embed: &WidgetEmbed{
			URL:       "http://192.168.1.10:8080/metrics",
			RemoteURL: "https://old.example.ts.net/metrics",
		},
	}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "panel", WidgetUpsertRequest{
		Name:    "ext",
		Source:  WidgetSourceEmbed,
		Sizes:   []uikit.Size{uikit.SizeS},
		Refresh: 21600,
		Embed:   &WidgetEmbed{URL: "https://status.thirdparty.example/widget"},
	}, false); err != nil {
		t.Fatal(err)
	}

	// Updating local_url and remote_url updates matching embed widgets and preserves crops.
	res, err := svc.UI.SetMeta(bg, ActorUser, "panel", AppMetaPatch{
		LocalURL:  strp("http://192.168.1.25:9090/"),
		RemoteURL: strp("https://new.example.ts.net/"),
	}, false)
	if err != nil {
		t.Fatalf("SetMeta address update: %v", err)
	}
	if got := embedOf(t, svc, "panel", "region-m"); got.URL != "http://192.168.1.25:9090/dash?tab=1" || *got.CropFor(uikit.SizeM) != *mCrop {
		t.Fatalf("region-m after address update = %+v", got)
	}
	if got := embedOf(t, svc, "panel", "sub"); got.URL != "http://192.168.1.25:9090/metrics" || got.RemoteURL != "https://new.example.ts.net/metrics" {
		t.Fatalf("sub after address update = %+v", got)
	}
	if got := embedOf(t, svc, "panel", "ext"); got.URL != "https://status.thirdparty.example/widget" {
		t.Fatalf("third-party embed should stay untouched, got %+v", got)
	}

	// Setting preview_url to a Hearth-hosted /w/... page must NOT overwrite embed.url with /w/...
	if _, err := svc.UI.UpsertWidget(bg, ActorUser, "panel", WidgetUpsertRequest{
		Name:   "pv",
		Source: WidgetSourcePage,
		HTML:   "<!doctype html><html><body>preview</body></html>",
	}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.SetMeta(bg, ActorUser, "panel", AppMetaPatch{
		PreviewURL: strp("/w/panel/pv"),
	}, false); err != nil {
		t.Fatalf("SetMeta hosted preview_url: %v", err)
	}
	if got := embedOf(t, svc, "panel", "region-m"); got.URL != "http://192.168.1.25:9090/dash?tab=1" {
		t.Fatalf("hosted preview_url must not overwrite embed.url, got %+v", got)
	}

	// Reverting the hosted preview_url and then the address update restores the old embed URLs.
	cs := changeSummaries(t, svc)
	if _, err := svc.UI.Revert(bg, ActorUser, cs[0].ID, false); err != nil {
		t.Fatalf("revert preview_url: %v", err)
	}
	if _, err := svc.UI.Revert(bg, ActorUser, res.ChangeID, true); err != nil {
		t.Fatalf("revert address update: %v", err)
	}
	if got := embedOf(t, svc, "panel", "region-m"); got.URL != "http://192.168.1.10:8080/dash?tab=1" {
		t.Fatalf("region-m after revert = %+v", got)
	}
	if got := embedOf(t, svc, "panel", "sub"); got.URL != "http://192.168.1.10:8080/metrics" || got.RemoteURL != "https://old.example.ts.net/metrics" {
		t.Fatalf("sub after revert = %+v", got)
	}
}
