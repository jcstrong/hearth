package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// V1 tool tests (批次计划 S7): the tool list, agent_required on the new write
// tools, app_unpublish's Delete path and the static publish parameters.

// connectV1 is connect (mcpserver_test.go) plus the store, for seeding and
// asserting directly.
func connectV1(t *testing.T) (*mcp.ClientSession, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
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
	return cs, st
}

// wantTools is the ui_spec v1 tool list (S2 第 11 条).
var wantTools = []string{
	"app_list", "app_publish", "app_unpublish", "notify", "ui_spec", "app_context",
	"app_set_appearance", "layout_get", "layout_place", "layout_remove", "layout_restore",
	"layout_add_spacer", "layout_arrange", "layout_copy", "theme_get", "theme_set",
	"palette_upsert", "palette_remove", "change_list", "change_revert",
	"app_add_link", "app_set_meta", "app_expose", "app_notify_key", "app_api_get", "widget_set", "widget_remove", "widget_clear_crop", "app_preview_check",
	"candidates_list", "discover_scan", "candidate_adopt", "doctor", "settings_get", "settings_set",
	"task_open", "task_check", "widget_scaffold", "widget_shoot",
}

func TestMCPToolsList(t *testing.T) {
	cs, _ := connectV1(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(res.Tools))
	for _, tl := range res.Tools {
		got = append(got, tl.Name)
	}
	if len(got) != len(wantTools) {
		t.Fatalf("tools = %d want %d: %v", len(got), len(wantTools), got)
	}
	if strings.Join(slices.Sorted(slices.Values(got)), ",") !=
		strings.Join(slices.Sorted(slices.Values(wantTools)), ",") {
		t.Fatalf("tool names differ:\ngot  %v\nwant %v", got, wantTools)
	}
}

func TestMCPAgentRequired(t *testing.T) {
	cs, _ := connectV1(t)
	args := map[string]map[string]any{
		"app_set_meta":      {"app_id": "x", "description": "x"},
		"app_add_link":      {"name": "x", "url": "http://h/"},
		"app_expose":        {"app_id": "x"},
		"widget_set":        {"app_id": "x", "name": "p", "source": "embed", "sizes": []string{"m"}},
		"widget_remove":     {"app_id": "x", "name": "p"},
		"widget_clear_crop": {"app_id": "x", "name": "p", "size": "m"},
		"candidate_adopt":   {"candidate_id": "x"},
		"settings_set":      {"display_name": "x"},
	}
	for name, a := range args {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: map[string]any(a)})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !res.IsError {
			t.Fatalf("%s without agent must be a tool error", name)
		}
		var e struct {
			Code string `json:"code"`
		}
		if json.Unmarshal([]byte(text(t, res)), &e) != nil || e.Code != "agent_required" {
			t.Fatalf("%s error text = %q", name, text(t, res))
		}
	}
}

func TestMCPUnpublishDelete(t *testing.T) {
	cs, st := connectV1(t)
	ctx := context.Background()
	ms := time.Now().UnixMilli()
	if err := st.UpsertCandidates(ctx, ms, []store.CandidateRow{{
		ID: "port:18789", Source: "port", Port: 18789, Bind: "loopback", Name: "OpenClaw Gateway",
		LocalURL: "http://127.0.0.1:18789/", URL: "https://box.ts.net:18789/", FirstSeen: ms, LastSeen: ms,
	}}); err != nil {
		t.Fatal(err)
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "candidate_adopt", Arguments: map[string]any{
		"agent": "openclaw", "candidate_id": "port:18789",
	}})
	if err != nil || res.IsError {
		t.Fatalf("adopt: err=%v res=%s", err, text(t, res))
	}
	var adopted struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(text(t, res)), &adopted); err != nil || adopted.ID != "openclaw-gateway" {
		t.Fatalf("adopt result = %q (%v)", text(t, res), err)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_unpublish", Arguments: map[string]any{
		"id": "openclaw-gateway",
	}})
	if err != nil || res.IsError {
		t.Fatalf("unpublish: err=%v res=%s", err, text(t, res))
	}

	cand, err := st.Reads().GetCandidate(ctx, "port:18789")
	if err != nil {
		t.Fatal(err)
	}
	// The app sits under 已删除: the candidate stays with it and is not found again.
	if cand.AppID != "openclaw-gateway" {
		t.Fatalf("candidates.app_id = %q, want it kept on the deleted app", cand.AppID)
	}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "candidates_list", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("candidates_list: err=%v res=%s", err, text(t, res))
	}
	if strings.Contains(text(t, res), "port:18789") {
		t.Fatalf("the deleted app's service is found again: %s", text(t, res))
	}
}

func TestMCPPublishStatic(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	data := t.TempDir()
	site := filepath.Join(data, "site")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html><body>v1</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := service.New(service.Deps{
		Store: st, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}, DataDir: t.TempDir(),
	})
	srv := New(Static(svc))
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_publish", Arguments: map[string]any{
		"name": "Agent 日报", "id": "agent-daily", "owner": "openclaw",
		"static_path": site, "no_expose": true,
		"widgets":      []map[string]any{{"name": "today", "sizes": []string{"m", "l"}, "refresh": 0}},
		"integrations": []map[string]any{{"name": "天气 API", "url": "https://api.example.com/v1", "note": "读今日天气"}},
	}})
	if err != nil || res.IsError {
		t.Fatalf("publish: err=%v res=%s", err, text(t, res))
	}
	var pub struct {
		App struct {
			Kind          string `json:"kind"`
			LocalURL      string `json:"local_url"`
			StaticVersion int    `json:"static_version"`
		} `json:"app"`
		NotifyKey string `json:"notify_key"`
	}
	if err := json.Unmarshal([]byte(text(t, res)), &pub); err != nil {
		t.Fatalf("publish result = %q (%v)", text(t, res), err)
	}
	if pub.App.Kind != "static" || pub.App.StaticVersion != 1 || !strings.HasPrefix(pub.App.LocalURL, "http://127.0.0.1:178") {
		t.Fatalf("app = %+v", pub.App)
	}
	if pub.NotifyKey == "" {
		t.Fatal("static publish must hand out a notify key")
	}

	// the declarations landed and the prompt template shows them
	c, err := svc.UI.AppContext(ctx, "agent-daily")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Widgets) != 1 || c.Widgets[0] != "today" {
		t.Fatalf("widgets = %v", c.Widgets)
	}
	if len(c.Integrations) != 1 || c.Integrations[0].Name != "天气 API" || c.Integrations[0].URL != "https://api.example.com/v1" || c.Integrations[0].Note != "读今日天气" {
		t.Fatalf("integrations = %+v", c.Integrations)
	}
}

func TestMCPLayoutPlaceNewInstance(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
	if _, err := svc.Apps.AddLink(ctx, service.AgentActor("openclaw"), service.NewLinkApp{
		Name: "Immich", URL: "http://192.168.1.10:2283/"}); err != nil {
		t.Fatal(err)
	}
	srv := New(Static(svc))
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	// place the app normally (the bare key), then add another instance with
	// new_instance: the second block carries the # suffix (B2 scenario)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "layout_place", Arguments: map[string]any{
		"agent": "openclaw", "app_id": "immich", "size": "s",
	}})
	if err != nil || res.IsError {
		t.Fatalf("place: err=%v res=%s", err, text(t, res))
	}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "layout_place", Arguments: map[string]any{
		"agent": "openclaw", "app_id": "immich", "size": "m", "new_instance": true,
	}})
	if err != nil || res.IsError {
		t.Fatalf("place new_instance: err=%v res=%s", err, text(t, res))
	}
	l, err := svc.UI.Layout(ctx, service.LayoutDesktopHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 2 {
		t.Fatalf("items = %+v", l.Items)
	}
	if l.Items[0].Key != "app:immich" || !strings.HasPrefix(l.Items[1].Key, "app:immich#") {
		t.Fatalf("keys = %+v", l.Items)
	}
}

// TestMCPXiaomusicWidgetNoFakeApp replays the M4 xiaomusic scenario: an agent
// with app-58090 context attaches a widget directly to app-58090 in <= 3 tool
// calls with 0 new apps created, and any attempt to publish/add a duplicate
// app is deterministically rejected.
func TestMCPXiaomusicWidgetNoFakeApp(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InsertApp(ctx, store.App{
		ID: "app-58090", HostID: "local", Name: "小爱音箱操控面板", Kind: "link", Source: "discovered",
		Owner: "user", Status: "active", Port: 58090,
		LocalURL: "http://127.0.0.1:58090/", RemoteURL: "https://ubuntu.tail.ts.net:58090/",
		URL: "https://ubuntu.tail.ts.net:58090/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	svc := service.New(service.Deps{
		Store: st, DataDir: dir, Tailnet: &memTailnet{raw: "{}"},
		Prober: prober{58090: netprobe.Loopback},
	})
	srv := New(Static(svc))
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	// Call 1: app_context copies out the short adapt prompt, so the agent is
	// sent to task open; the anti-fake-app rule itself lives in the server
	// instructions (TestServerInstructions) and the duplicate checks below.
	ctxRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_context", Arguments: map[string]any{"app_id": "app-58090"}})
	if err != nil || ctxRes.IsError {
		t.Fatalf("app_context: err=%v res=%s", err, text(t, ctxRes))
	}
	ctxText := text(t, ctxRes)
	if !strings.Contains(ctxText, "HT1-A0-") || !strings.Contains(ctxText, "~/.local/share/hearth/docs/agent.md") {
		t.Fatalf("app_context prompt is not the task hand-off: %s", ctxText)
	}

	// Deterministic interception: trying to add a duplicate link or publish on 58090 fails with app-58090 hint.
	dupLink, _ := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_add_link", Arguments: map[string]any{
		"agent": "openclaw", "name": "xiao-widget", "url": "https://ubuntu.tail.ts.net:58090/static/default/index.html",
	}})
	if !dupLink.IsError || !strings.Contains(text(t, dupLink), "app_already_exists_for_url") || !strings.Contains(text(t, dupLink), "app-58090") {
		t.Fatalf("duplicate link must be rejected: %s", text(t, dupLink))
	}
	dupPub, _ := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_publish", Arguments: map[string]any{
		"name": "xiao-widget", "port": 58090, "no_expose": true,
	}})
	if !dupPub.IsError || !strings.Contains(text(t, dupPub), "app_already_exists_for_port") || !strings.Contains(text(t, dupPub), "app-58090") {
		t.Fatalf("duplicate publish must be rejected: %s", text(t, dupPub))
	}

	// Call 2 (total happy-path calls = 2 <= 3): attach embed widget directly to app-58090 and resize tile to m.
	setRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "widget_set", Arguments: map[string]any{
		"agent": "openclaw", "app_id": "app-58090", "name": "player",
		"source": "embed", "sizes": []string{"m"}, "refresh": 86400,
		"url": "https://ubuntu.tail.ts.net:58090/static/default/index.html", "place_size": "m",
	}})
	if err != nil || setRes.IsError {
		t.Fatalf("widget_set: err=%v res=%s", err, text(t, setRes))
	}

	// Assert: 0 new apps created; widget attached on original app-58090; layout placed at m; change recorded as agent:openclaw.
	apps, err := svc.Apps.List(ctx)
	if err != nil || len(apps) != 1 || apps[0].ID != "app-58090" {
		t.Fatalf("apps = %+v, want only app-58090 (0 new apps)", apps)
	}
	ha, err := svc.UI.HomeApp(ctx, "app-58090")
	if err != nil || len(ha.Widgets) != 1 || ha.Widgets[0].Name != "player" || ha.Widgets[0].Source != "embed" {
		t.Fatalf("home app widgets = %+v, err=%v", ha.Widgets, err)
	}
	lay, err := svc.UI.Layout(ctx, service.LayoutDesktopHorizontal)
	if err != nil || len(lay.Items) != 1 || lay.Items[0].Size != uikit.SizeM {
		t.Fatalf("layout = %+v, err=%v", lay.Items, err)
	}
	changes, err := svc.UI.Changes(ctx, service.ChangeQuery{Limit: 5})
	if err != nil || len(changes) < 2 || changes[0].Actor != "agent:openclaw" {
		t.Fatalf("changes = %+v, err=%v", changes, err)
	}

	// Also verify Hearth-hosted page widget and widget_remove on app-58090.
	pageRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "widget_set", Arguments: map[string]any{
		"agent": "openclaw", "app_id": "app-58090", "name": "panel",
		"source": "page", "sizes": []string{"l"}, "html": "<div class=\"w\">ok</div>",
	}})
	if err != nil || pageRes.IsError {
		t.Fatalf("widget_set page: err=%v res=%s", err, text(t, pageRes))
	}
	var pageOut struct {
		PreviewURL string `json:"preview_url"`
	}
	if err := json.Unmarshal([]byte(text(t, pageRes)), &pageOut); err != nil || !strings.HasSuffix(pageOut.PreviewURL, "/w/app-58090/panel?size=l&device=desktop&mode=light") {
		t.Fatalf("widget_set page preview_url = %q (err=%v, raw=%s)", pageOut.PreviewURL, err, text(t, pageRes))
	}
	rmRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "widget_remove", Arguments: map[string]any{
		"agent": "openclaw", "app_id": "app-58090", "name": "panel",
	}})
	if err != nil || rmRes.IsError {
		t.Fatalf("widget_remove: err=%v res=%s", err, text(t, rmRes))
	}
}

func TestMCPAppAddLinkAndSetMetaIntegrations(t *testing.T) {
	cs, st := connectV1(t)
	ctx := context.Background()

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_add_link", Arguments: map[string]any{
		"agent":               "openclaw",
		"name":                "Immich",
		"local_url":           "http://192.168.1.10:2283/",
		"remote_url":          "https://immich.example.ts.net/",
		"preview_url":         "http://192.168.1.10:2283/",
		"preview_orientation": "portrait",
		"integrations": []map[string]any{
			{"name": "immich-api", "url": "http://192.168.1.10:2283/api", "auth_kind": "header", "auth_name": "x-api-key", "key": "immich-secret-1234"},
		},
	}})
	if err != nil || res.IsError {
		t.Fatalf("app_add_link: err=%v res=%s", err, text(t, res))
	}
	raw := text(t, res)
	if strings.Contains(raw, "immich-secret-1234") {
		t.Fatalf("raw secret leaked in MCP app_add_link response: %s", raw)
	}
	var added service.HomeApp
	if err := json.Unmarshal([]byte(raw), &added); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if added.LocalURL != "http://192.168.1.10:2283/" || added.RemoteURL != "https://immich.example.ts.net/" || added.PreviewOrientation != "portrait" {
		t.Fatalf("added = %+v", added)
	}

	// Update local_url, remote_url, and rotate integration key via app_set_meta.
	res2, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_set_meta", Arguments: map[string]any{
		"agent":      "openclaw",
		"app_id":     added.ID,
		"local_url":  "http://192.168.1.12:2283/",
		"remote_url": "https://immich2.example.ts.net/",
		"integrations": []map[string]any{
			{"name": "immich-api", "url": "http://192.168.1.12:2283/api", "auth_kind": "header", "auth_name": "x-api-key", "key": "immich-secret-5678"},
		},
	}})
	if err != nil || res2.IsError {
		t.Fatalf("app_set_meta: err=%v res=%s", err, text(t, res2))
	}
	if strings.Contains(text(t, res2), "immich-secret-5678") {
		t.Fatalf("raw secret leaked in MCP app_set_meta response: %s", text(t, res2))
	}
	secs, err := st.Reads().IntegrationSecrets(ctx, added.ID)
	if err != nil || secs["immich-api"] != "immich-secret-5678" {
		t.Fatalf("stored secret = %+v err=%v", secs, err)
	}

	// Agent cannot drop an integration that has a saved key.
	res3, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_set_meta", Arguments: map[string]any{
		"agent":        "openclaw",
		"app_id":       added.ID,
		"integrations": []map[string]any{},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res3.IsError || !strings.Contains(text(t, res3), "param_not_agent_writable") {
		t.Fatalf("expected param_not_agent_writable, got: %s", text(t, res3))
	}
}
