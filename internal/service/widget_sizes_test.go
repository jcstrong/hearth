package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// A page Hearth hosts for the preview alone is the one declaration without
// sizes. The home screen reads the sizes of every declaration to find the
// page of a size, and a null there (which is what a nil slice is on the wire)
// blanked the whole board on 2026-11-28. So whoever reads a declaration gets
// its sizes as an empty list: from a write — the service, which the CLI, REST
// and MCP all go through — and from a row a binary from before the rule kept
// as "sizes": null.

// storedWidgets is an app's declarations as they are kept.
func storedWidgets(t *testing.T, ctx context.Context, st *store.Store, appID string) string {
	t.Helper()
	app, err := st.GetApp(ctx, appID)
	if err != nil {
		t.Fatal(err)
	}
	return app.Widgets
}

// wantNoSizeList fails when a declaration's sizes are not an empty list: nil
// in Go, or null in the JSON of the wire or of the row.
func wantNoSizeList(t *testing.T, what string, decl WidgetDecl, raw string) {
	t.Helper()
	if decl.Sizes == nil || len(decl.Sizes) != 0 {
		t.Errorf("%s: sizes = %#v, want an empty list", what, decl.Sizes)
	}
	if strings.Contains(raw, "null") || !strings.Contains(raw, `"sizes":[]`) {
		t.Errorf("%s: sizes on the wire = %s, want \"sizes\":[] and no null", what, raw)
	}
}

func TestWidgetWithoutSizesStaysAnEmptyList(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Tailnet: newFakeTailnet("{}"), DataDir: t.TempDir()})
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Photos", URL: "http://192.168.1.10:2283"}); err != nil {
		t.Fatal(err)
	}
	page := `<!doctype html><html><body><p>Photos preview</p></body></html>`

	// The two ways a write names no sizes: none at all (the CLI) and an empty
	// list (the MCP tool, and REST with "sizes": []).
	for name, sizes := range map[string][]uikit.Size{"no sizes": nil, "an empty list": {}} {
		out, err := svc.UI.UpsertWidget(ctx, ActorUser, "photos", WidgetUpsertRequest{
			Name: "preview", Source: WidgetSourcePage, Sizes: sizes, HTML: page, AsPreview: true,
		}, false)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(out.Result.Widgets) != 1 {
			t.Fatalf("%s: widgets = %+v", name, out.Result.Widgets)
		}
		b, _ := json.Marshal(out.Result.Widgets[0])
		wantNoSizeList(t, "widget set with "+name, out.Result.Widgets[0], string(b))
		wantNoSizeList(t, "stored after widget set with "+name, parseWidgets(storedWidgets(t, ctx, st, "photos"))[0], storedWidgets(t, ctx, st, "photos"))
		// The page is served where the preview loads it from.
		if out.Result.PreviewURL != "/w/photos/preview" {
			t.Fatalf("%s: preview address = %q", name, out.Result.PreviewURL)
		}
	}

	// The whole list replaced at once (PUT /api/apps/{id}/meta), naming no
	// sizes; the page stays the one that was installed.
	installed := parseWidgets(storedWidgets(t, ctx, st, "photos"))[0].Page
	ws := []WidgetDecl{{Name: "preview", Source: WidgetSourcePage, Page: installed}}
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "photos", AppMetaPatch{Widgets: &ws}, false); err != nil {
		t.Fatal(err)
	}
	raw := storedWidgets(t, ctx, st, "photos")
	wantNoSizeList(t, "stored after the list was replaced", parseWidgets(raw)[0], raw)

	// A row a binary from before the rule kept.
	if err := st.InsertApp(ctx, store.App{
		ID: "daily", HostID: "local", Name: "家庭日报", Kind: "link", Source: "cli", Status: "active",
		Widgets: `[{"name":"preview","source":"page","sizes":null,"refresh":300,"page":{"hosting":"hearth","version":1}}]`,
	}); err != nil {
		t.Fatal(err)
	}
	apps, err := svc.UI.HomeApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 {
		t.Fatalf("%d apps, want 2", len(apps))
	}
	for _, app := range apps {
		if len(app.Widgets) != 1 {
			t.Fatalf("%s: widgets = %+v, want the one", app.ID, app.Widgets)
		}
		b, _ := json.Marshal(app)
		wantNoSizeList(t, "app "+app.ID+" as the home screen lists it", app.Widgets[0], string(b))
	}

	// The check of the page: what the lint judged it against is an empty list
	// too, from a record kept now and from one kept before the rule.
	check, err := svc.UI.WidgetCheck(ctx, "photos", "preview")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(check)
	if check.Lint == nil || check.Lint.Sizes == nil || check.Sizes == nil || check.Reports == nil || strings.Contains(string(b), ":null") {
		t.Fatalf("check = %s, want the lint's sizes, the sizes and the reports as lists", b)
	}
	old := fmt.Sprintf(`{"app":"photos","widget":"preview","version":%d,"sizes":null,"checked_at":1,"findings":[]}`, installed.Version)
	if err := st.WithTx(ctx, func(tx *store.Tx) error { return tx.PutSetting(ctx, lintSettingKey("photos", "preview"), old) }); err != nil {
		t.Fatal(err)
	}
	if check, err = svc.UI.WidgetCheck(ctx, "photos", "preview"); err != nil || check.Lint == nil || check.Lint.Sizes == nil {
		t.Fatalf("check of a record from before the rule = %+v, %v", check, err)
	}
}
