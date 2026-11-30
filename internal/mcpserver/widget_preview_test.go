package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// connectHosting is a server over a store holding the link app Photos, with
// a data directory so that Hearth can host a page for it.
func connectHosting(t *testing.T) (*mcp.ClientSession, *service.Services, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}, DataDir: t.TempDir()})
	if _, err := svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{
		Name: "Photos", URL: "http://192.168.1.10:2283/",
	}); err != nil {
		t.Fatal(err)
	}
	srv := New(Static(svc))
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, svc, st
}

// callOK makes one tool call and fails the test when the tool reports an error.
func callOK(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	out := text(t, res)
	if res.IsError {
		t.Fatalf("%s failed: %s", name, out)
	}
	return out
}

// has says whether out carries text, as JSON or as the same JSON quoted
// inside a string, which is how the tool's text can hold it.
func has(out, part string) bool {
	return strings.Contains(out, part) || strings.Contains(out, strings.ReplaceAll(part, `"`, `\"`))
}

// TestMCPWidgetSetAsPreviewWithoutSizes: widget_set with as_preview and no
// sizes, as its description says is allowed, registers the page with an empty
// list of sizes — the declaration the home screen reads on every app. The
// tool once had sizes marked required, and refused the call its description
// allowed.
func TestMCPWidgetSetAsPreviewWithoutSizes(t *testing.T) {
	cs, svc, _ := connectHosting(t)
	out := callOK(t, cs, "widget_set", map[string]any{
		"agent": "tester", "app_id": "photos", "name": "preview", "source": "page",
		"html": `<!doctype html><html><body><p>Photos preview</p></body></html>`, "as_preview": true,
	})
	if has(out, `"sizes":null`) {
		t.Fatalf("widget_set answers with a declaration whose sizes are null: %s", out)
	}
	ha, err := svc.UI.HomeApp(context.Background(), "photos")
	if err != nil {
		t.Fatal(err)
	}
	if len(ha.Widgets) != 1 || ha.Widgets[0].Sizes == nil || len(ha.Widgets[0].Sizes) != 0 || ha.PreviewURL != "/w/photos/preview" {
		t.Fatalf("app = widgets %+v, preview address %q; want only preview with an empty list of sizes", ha.Widgets, ha.PreviewURL)
	}

	// The widget list of app_publish, where sizes are left out the same way.
	if ws := widgetDecls([]widgetIn{{Name: "preview", Refresh: 300}}); len(ws) != 1 || ws[0].Sizes == nil || len(ws[0].Sizes) != 0 {
		t.Fatalf("widgetDecls without sizes = %+v, want an empty list of sizes", ws)
	}
}

// TestMCPDryRunCarriesThePlan: dry_run goes the way the write goes, and the
// tool's answer carries the plan — what would be recorded, the
// integrations included. (A key is not an agent's to write, so there is
// none here to echo.)
func TestMCPDryRunCarriesThePlan(t *testing.T) {
	cs, _, st := connectHosting(t)
	ctx := context.Background()

	out := callOK(t, cs, "app_set_meta", map[string]any{
		"agent": "tester", "app_id": "photos", "description": "相册",
		"integrations": []map[string]any{{"name": "photos-api", "url": "http://192.168.1.10:2283/api", "auth_kind": "bearer", "note": "albums"}},
		"dry_run":      true,
	})
	for _, part := range []string{`"status":"dry_run"`, `"plan":{`, `"kind":"app"`, `"target":"app:photos"`, `"integrations":[{"name":"photos-api","url":"http://192.168.1.10:2283/api","note":"albums","auth_kind":"bearer"}`, `"description":"相册"`} {
		if !has(out, part) {
			t.Errorf("the dry run's answer lacks %s: %s", part, out)
		}
	}
	if meta, _ := st.Reads().AppMeta(ctx, "photos"); meta.Description != "" {
		t.Fatalf("the dry run stored the meta: %+v", meta)
	}

	// The write answers without a plan.
	out = callOK(t, cs, "app_set_meta", map[string]any{"agent": "tester", "app_id": "photos", "description": "相册"})
	if !has(out, `"status":"applied"`) || has(out, `"plan":{`) {
		t.Fatalf("the write's answer = %s", out)
	}
}
