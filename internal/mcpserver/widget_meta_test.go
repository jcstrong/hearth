package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// framedCrop is a region as a user frames one: a rectangle of a phone-sized page.
var framedCrop = service.WidgetCrop{RefWidth: 390, RefHeight: 844, X: 20, Y: 300, W: 350, H: 139.5}

// connectFramed is a server over a store holding the link app Weather, with
// the page region player framed on m and l and a template widget beside it.
func connectFramed(t *testing.T) (*mcp.ClientSession, *service.Services) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
	if _, err := svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{
		Name: "Weather", URL: "https://box.tailnet-name.ts.net:8080/",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.UpsertWidget(ctx, service.ActorUser, "weather", service.WidgetUpsertRequest{
		Name: "player", Source: service.WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL},
		Embed: &service.WidgetEmbed{URL: "https://box.tailnet-name.ts.net:8080/player/"},
	}, false); err != nil {
		t.Fatal(err)
	}
	for _, sz := range []uikit.Size{uikit.SizeM, uikit.SizeL} {
		if _, err := svc.UI.SetWidgetCrop(ctx, service.ActorUser, "weather", "player",
			service.WidgetCropRequest{Size: sz, Crop: &framedCrop}, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.UI.UpsertWidget(ctx, service.ActorUser, "weather", service.WidgetUpsertRequest{
		Name: "now", Source: service.WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS},
		Template: &service.WidgetTemplate{Kind: service.TemplateMetric},
	}, false); err != nil {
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
	return cs, svc
}

// framedSizes lists, in order, the sizes of the player region that have a
// region as stored.
func framedSizes(t *testing.T, svc *service.Services) []string {
	t.Helper()
	ha, err := svc.UI.HomeApp(context.Background(), "weather")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ha.Widgets {
		if w.Name != "player" || w.Embed == nil {
			continue
		}
		var out []string
		for _, sz := range []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL} {
			if w.Embed.CropFor(sz) != nil {
				out = append(out, string(sz))
			}
		}
		return out
	}
	t.Fatal("the player region is gone")
	return nil
}

// TestMCPSetMetaTakesNoWidgets: a widget is registered by widget_set alone.
// app_set_meta no longer has the argument, and a call that passes it, as a
// client with older instructions would, fails instead of reporting a write
// that registered nothing. The SDK refuses an argument the input schema does
// not have, so the refusal is the schema's.
func TestMCPSetMetaTakesNoWidgets(t *testing.T) {
	ctx := context.Background()
	cs, svc := connectFramed(t)

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var described bool
	for _, tl := range tools.Tools {
		if tl.Name != "app_set_meta" {
			continue
		}
		described = true
		raw, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"widgets"`) {
			t.Errorf("app_set_meta still takes widgets in its schema: %s", raw)
		}
		if !strings.Contains(string(raw), `"additionalProperties":false`) {
			t.Errorf("app_set_meta's schema lets an argument it does not list through: %s", raw)
		}
		for _, want := range []string{"does not register widgets", "a call with a widgets argument fails", "widget_set", "widget_remove"} {
			if !strings.Contains(tl.Description, want) {
				t.Errorf("app_set_meta description lacks %q: %s", want, tl.Description)
			}
		}
	}
	if !described {
		t.Fatal("app_set_meta is not listed")
	}

	before, err := svc.UI.Changes(ctx, service.ChangeQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	res := call(t, cs, "app_set_meta", map[string]any{
		"agent": "helper", "app_id": "weather",
		"widgets": []map[string]any{{"name": "today", "sizes": []string{"m"}}},
	})
	if !res.IsError || !strings.Contains(text(t, res), "widgets") {
		t.Fatalf("a call with widgets must fail and name the argument: %s", text(t, res))
	}
	// Nothing was written, by the rejected argument or by the rest of the call.
	c, err := svc.UI.AppContext(ctx, "weather")
	if err != nil || len(c.Widgets) != 2 || c.App.Name != "Weather" {
		t.Fatalf("after the rejected call: widgets = %v, name = %q, err = %v", c.Widgets, c.App.Name, err)
	}
	if after, err := svc.UI.Changes(ctx, service.ChangeQuery{Limit: 10}); err != nil || len(after) != len(before) {
		t.Fatalf("changes = %d before, %d after the rejected call, err = %v", len(before), len(after), err)
	}

	// What app_set_meta is for still works.
	if res := call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "weather", "description": "forecast"}); res.IsError {
		t.Fatalf("app_set_meta: %s", text(t, res))
	}

	// The way to add a widget is widget_set (xl is the size still free).
	if res := call(t, cs, "widget_set", map[string]any{
		"agent": "helper", "app_id": "weather", "name": "today", "source": "template",
		"sizes": []string{"xl"}, "template_kind": "metric",
	}); res.IsError {
		t.Fatalf("widget_set: %s", text(t, res))
	}
	c, err = svc.UI.AppContext(ctx, "weather")
	if err != nil || !slices.Equal(c.Widgets, []string{"player", "now", "today"}) {
		t.Fatalf("widgets = %v, err = %v", c.Widgets, err)
	}
}

// TestMCPWidgetClearCrop: an agent cannot frame a region but can take one
// away, one size at a time; it is a change like any other, and a dry run
// says what it would do without doing it.
func TestMCPWidgetClearCrop(t *testing.T) {
	ctx := context.Background()
	cs, svc := connectFramed(t)
	clear := func(extra map[string]any) *mcp.CallToolResult {
		t.Helper()
		args := map[string]any{"agent": "helper", "app_id": "weather", "name": "player", "size": "m"}
		for k, v := range extra {
			args[k] = v
		}
		return call(t, cs, "widget_clear_crop", args)
	}

	// The tool says what it is for.
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var described bool
	for _, tl := range tools.Tools {
		if tl.Name == "widget_clear_crop" {
			described = strings.Contains(tl.Description, "cannot frame or set a region") &&
				strings.Contains(tl.Description, "change_id")
		}
	}
	if !described {
		t.Error("widget_clear_crop does not say that an agent can only clear a region, nor name change_id")
	}

	// A dry run shows the size without its region and writes nothing.
	var dry service.WriteResult[service.HomeApp]
	json.Unmarshal([]byte(text(t, clear(map[string]any{"dry_run": true}))), &dry)
	if dry.Status != service.StatusDryRun || dry.ChangeID != "" || len(dry.Warnings) != 0 {
		t.Fatalf("dry run = %s %q %s", dry.Status, dry.Warnings, dry.ChangeID)
	}
	if e := widgetEmbed(t, dry.Result, "player"); e == nil || e.CropFor(uikit.SizeM) != nil || e.CropFor(uikit.SizeL) == nil {
		t.Fatalf("dry run result = %+v", e)
	}
	if got := framedSizes(t, svc); !slices.Equal(got, []string{"m", "l"}) {
		t.Fatalf("a dry run changed the stored regions: %v", got)
	}

	// The real one takes m's region away and leaves l's.
	var out service.WriteResult[service.HomeApp]
	if res := clear(nil); res.IsError {
		t.Fatalf("widget_clear_crop: %s", text(t, res))
	} else if err := json.Unmarshal([]byte(text(t, res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Status != service.StatusApplied || out.ChangeID == "" || len(out.Warnings) != 0 {
		t.Fatalf("result = %s %q %s", out.Status, out.Warnings, out.ChangeID)
	}
	if got := framedSizes(t, svc); !slices.Equal(got, []string{"l"}) {
		t.Fatalf("stored regions = %v, want l alone", got)
	}
	// The declaration itself is untouched: same name, sizes and address.
	if e := widgetEmbed(t, out.Result, "player"); e == nil || e.URL != "https://box.tailnet-name.ts.net:8080/player/" {
		t.Fatalf("player after the clear = %+v", e)
	}
	for _, w := range out.Result.Widgets {
		if w.Name == "player" && !slices.Equal(w.Sizes, []uikit.Size{uikit.SizeM, uikit.SizeL}) {
			t.Fatalf("sizes = %v", w.Sizes)
		}
	}
	changes, err := svc.UI.Changes(ctx, service.ChangeQuery{Limit: 3})
	if err != nil || len(changes) == 0 || changes[0].ID != out.ChangeID ||
		changes[0].Summary != "清除 Weather 的组件 player 在 M 上的框选" || changes[0].Actor != "agent:helper" {
		t.Fatalf("changes = %+v, err = %v", changes, err)
	}
	// The app now names l alone as framed.
	c, err := svc.UI.AppContext(ctx, "weather")
	if err != nil {
		t.Fatal(err)
	}
	var player *service.WidgetDecl
	for i := range c.App.Widgets {
		if c.App.Widgets[i].Name == "player" {
			player = &c.App.Widgets[i]
		}
	}
	if player == nil || player.Embed == nil || player.Embed.CropFor("l") == nil || player.Embed.CropFor("m") != nil {
		t.Fatalf("player embed = %+v", player.Embed)
	}

	// Clearing a size that has no region changes nothing, and says so.
	var again service.WriteResult[service.HomeApp]
	if res := clear(nil); res.IsError {
		t.Fatalf("second clear: %s", text(t, res))
	} else if err := json.Unmarshal([]byte(text(t, res)), &again); err != nil {
		t.Fatal(err)
	}
	if again.ChangeID != "" || !slices.Equal(again.Warnings, []string{"没有变化，未记录变更"}) {
		t.Fatalf("second clear = %q %s", again.Warnings, again.ChangeID)
	}

	// What is refused, each with its code.
	wantToolErr(t, clear(map[string]any{"size": "xl"}), "invalid_size") // not a size of the widget
	wantToolErr(t, clear(map[string]any{"size": "big"}), "invalid_size")
	wantToolErr(t, clear(map[string]any{"name": "now", "size": "s"}), "invalid_widget") // a template, no region
	wantToolErr(t, clear(map[string]any{"name": "gone", "size": "m"}), "widget_not_found")
	wantToolErr(t, clear(map[string]any{"app_id": "nas", "size": "m"}), "app_not_found")
}

// TestMCPDescriptionsAreEachTheirOwn: a tool's description says what that
// tool does. settings_get and settings_set used to share one sentence, and
// widget_set's still spoke of a cropping preview as if the agent drew it.
func TestMCPDescriptionsAreEachTheirOwn(t *testing.T) {
	cs, _ := connectFramed(t)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, tl := range tools.Tools {
		got[tl.Name] = tl.Description
	}
	for name, d := range got {
		for _, other := range wantTools {
			if other != name && d == got[other] && d != "" {
				t.Errorf("%s and %s have the same description", name, other)
			}
		}
	}
	for _, tc := range []struct{ tool, has, lacks string }{
		{"settings_get", "Read the home screen's settings", "Read / change"},
		{"settings_get", "Read-only.", ""},
		{"settings_set", "Change the home screen's display name", "Read / change"},
		{"settings_set", "favicon", ""},
		{"widget_set", "you register the address and the sizes, the user frames the region in Hearth", "user crops region in preview"},
		{"widget_set", "A call replaces the whole declaration", ""},
		{"widget_set", "another address drops the regions the user framed", ""},
		{"widget_set", "lint <code> @ <file>:<line>", ""},
		{"widget_set", "widget_clear_crop", ""},
		{"app_context", "widget_reports", ""},
	} {
		if !strings.Contains(got[tc.tool], tc.has) {
			t.Errorf("%s description lacks %q: %s", tc.tool, tc.has, got[tc.tool])
		}
		if tc.lacks != "" && strings.Contains(got[tc.tool], tc.lacks) {
			t.Errorf("%s description still says %q: %s", tc.tool, tc.lacks, got[tc.tool])
		}
	}
}

// widgetEmbed returns the embed of the named widget, nil when there is none.
func widgetEmbed(t *testing.T, app service.HomeApp, name string) *service.WidgetEmbed {
	t.Helper()
	for _, w := range app.Widgets {
		if w.Name == name {
			return w.Embed
		}
	}
	return nil
}
