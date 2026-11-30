package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// call invokes a tool and returns the raw result.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func structured(t *testing.T, res *mcp.CallToolResult, v any) {
	t.Helper()
	// 清零复用的目标变量：响应里被 omitempty 省略的字段不应残留上次的值。
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Ptr && !rv.IsNil() {
		rv.Elem().Set(reflect.Zero(rv.Elem().Type()))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
}

func wantToolErr(t *testing.T, res *mcp.CallToolResult, code string) {
	t.Helper()
	if !res.IsError {
		t.Fatalf("expected an error %q, got %s", code, text(t, res))
	}
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		FixHint string `json:"fix_hint"`
	}
	if err := json.Unmarshal([]byte(text(t, res)), &e); err != nil || e.Code != code || e.Message == "" {
		t.Fatalf("error = %s (err %v), want code %s", text(t, res), err, code)
	}
}

func publishDemo(t *testing.T, cs *mcp.ClientSession) {
	t.Helper()
	res := call(t, cs, "app_publish", map[string]any{"name": "Demo", "port": 5199, "owner": "openclaw"})
	if res.IsError {
		t.Fatalf("publish: %s", text(t, res))
	}
}

var m3Tools = []string{
	"ui_spec", "app_context", "app_set_appearance", "layout_get", "layout_place", "layout_remove", "layout_restore",
	"layout_add_spacer", "layout_arrange", "layout_copy", "theme_get", "theme_set", "palette_upsert", "palette_remove",
	"change_list", "change_revert",
}

func TestUIToolsAreListed(t *testing.T) {
	cs := connect(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, tl := range res.Tools {
		got[tl.Name] = tl.Description
	}
	for _, name := range m3Tools {
		if got[name] == "" {
			t.Errorf("tool %s missing or has no description", name)
		}
	}
	for _, name := range []string{"layout_place", "theme_set", "change_revert", "app_set_appearance"} {
		if !strings.Contains(got[name], "change_id") || !strings.Contains(got[name], "ui_spec") {
			t.Errorf("%s description must mention change_id and ui_spec", name)
		}
	}
}

func TestWriteToolsRequireAgent(t *testing.T) {
	cs := connect(t)
	publishDemo(t, cs)
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"theme_set", map[string]any{"radius": 16}},
		{"layout_place", map[string]any{"app_id": "demo"}},
		{"layout_remove", map[string]any{"app_id": "demo"}},
		{"layout_restore", map[string]any{"app_id": "demo"}},
		{"layout_add_spacer", map[string]any{"size": "icon"}},
		{"layout_arrange", map[string]any{"mode": "by_name"}},
		{"layout_copy", map[string]any{"from": "desktop-horizontal", "to": "phone-vertical"}},
		{"app_set_appearance", map[string]any{"app_id": "demo", "name": "X"}},
		{"palette_remove", map[string]any{"id": "nothing"}},
		{"change_revert", map[string]any{"change_id": "chg_x"}},
		{"theme_set", map[string]any{"radius": 16, "agent": "Bad Name!"}},
	}
	for _, tc := range cases {
		wantToolErr(t, call(t, cs, tc.tool, tc.args), "agent_required")
	}
	// nothing was written
	res := call(t, cs, "change_list", nil)
	var out struct {
		Changes []json.RawMessage `json:"changes"`
	}
	structured(t, res, &out)
	if len(out.Changes) != 0 {
		t.Fatalf("changes recorded despite rejection: %d", len(out.Changes))
	}
}

func TestReadTools(t *testing.T) {
	cs := connect(t)
	publishDemo(t, cs)

	var spec struct {
		Version string   `json:"version"`
		Agent   []string `json:"agent_writable"`
	}
	res := call(t, cs, "ui_spec", nil)
	if res.IsError {
		t.Fatal(text(t, res))
	}
	structured(t, res, &spec)
	if spec.Version == "" || len(spec.Agent) == 0 {
		t.Fatalf("spec = %s", text(t, res))
	}

	var th struct {
		Params struct {
			Scheme string `json:"scheme"`
		} `json:"params"`
	}
	structured(t, call(t, cs, "theme_get", nil), &th)
	if th.Params.Scheme != "ink" {
		t.Fatalf("theme = %+v", th)
	}

	var l struct {
		ID    string `json:"id"`
		Items []struct {
			Key string `json:"key"`
		} `json:"items"`
	}
	structured(t, call(t, cs, "layout_get", nil), &l)
	if l.ID != "desktop-horizontal" || len(l.Items) != 1 || l.Items[0].Key != "app:demo" {
		t.Fatalf("layout = %+v", l)
	}

	res = call(t, cs, "app_context", map[string]any{"app_id": "demo"})
	if res.IsError || strings.Contains(text(t, res), "notify_key") {
		t.Fatalf("context: %s", text(t, res))
	}
	wantToolErr(t, call(t, cs, "app_context", map[string]any{"app_id": "nope"}), "app_not_found")
	wantToolErr(t, call(t, cs, "layout_get", map[string]any{"layout_id": "sideways"}), "layout_not_found")
}

func TestWriteAndRevertOverMCP(t *testing.T) {
	cs := connect(t)
	publishDemo(t, cs)

	var wr struct {
		Status   string `json:"status"`
		ChangeID string `json:"change_id"`
		Result   struct {
			Params struct {
				Radius int `json:"radius"`
			} `json:"params"`
		} `json:"result"`
	}
	res := call(t, cs, "theme_set", map[string]any{"agent": "claude-code", "radius": 20})
	if res.IsError {
		t.Fatal(text(t, res))
	}
	structured(t, res, &wr)
	if wr.Status != "applied" || wr.ChangeID == "" || wr.Result.Params.Radius != 20 {
		t.Fatalf("theme_set = %s", text(t, res))
	}

	// dry run writes nothing
	res = call(t, cs, "theme_set", map[string]any{"agent": "claude-code", "radius": 24, "dry_run": true})
	structured(t, res, &wr)
	if wr.Status != "dry_run" || wr.ChangeID != "" {
		t.Fatalf("dry run = %s", text(t, res))
	}

	var list struct {
		Changes []struct {
			ID    string `json:"id"`
			Actor string `json:"actor"`
		} `json:"changes"`
	}
	structured(t, call(t, cs, "change_list", nil), &list)
	if len(list.Changes) != 1 || list.Changes[0].Actor != "agent:claude-code" {
		t.Fatalf("changes = %+v", list)
	}

	id := list.Changes[0].ID
	res = call(t, cs, "change_revert", map[string]any{"agent": "claude-code", "change_id": id})
	if res.IsError {
		t.Fatal(text(t, res))
	}
	wantToolErr(t, call(t, cs, "change_revert", map[string]any{"agent": "claude-code", "change_id": id}), "already_reverted")
}

func TestUIToolErrorsAreStructured(t *testing.T) {
	cs := connect(t)
	publishDemo(t, cs)
	wantToolErr(t, call(t, cs, "theme_set", map[string]any{"agent": "x", "radius": 99}), "theme_out_of_range")
	wantToolErr(t, call(t, cs, "theme_set", map[string]any{"agent": "x", "icons": "mono"}), "param_not_agent_writable")
	wantToolErr(t, call(t, cs, "theme_set", map[string]any{"agent": "x", "flow": "vertical"}), "param_not_agent_writable")
	wantToolErr(t, call(t, cs, "layout_place", map[string]any{"agent": "x", "app_id": "demo", "size": "huge"}), "invalid_size")
	wantToolErr(t, call(t, cs, "layout_place", map[string]any{"agent": "x", "app_id": "demo", "at": []int{1}}), "invalid_position")
	wantToolErr(t, call(t, cs, "layout_place", map[string]any{"agent": "x", "app_id": "ghost"}), "app_not_found")
	wantToolErr(t, call(t, cs, "palette_upsert", map[string]any{
		"agent": "x", "id": "ink", "kind": "scheme", "name": "n", "neutral": map[string]any{"hue": 0, "chroma": 0},
		"accent": map[string]any{"hue": 200, "chroma": 0.07, "light_l": 0.47, "dark_l": 0.82},
	}), "palette_builtin")
}

func TestLayoutAndPaletteWritesOverMCP(t *testing.T) {
	cs := connect(t)
	publishDemo(t, cs)

	res := call(t, cs, "layout_place", map[string]any{"agent": "claude-code", "app_id": "demo", "size": "m"})
	if res.IsError {
		t.Fatal(text(t, res))
	}
	var lw struct {
		ChangeID string `json:"change_id"`
		Result   struct {
			Items []struct {
				Size string `json:"size"`
			} `json:"items"`
		} `json:"result"`
	}
	structured(t, res, &lw)
	if lw.ChangeID == "" || lw.Result.Items[0].Size != "m" {
		t.Fatalf("place = %s", text(t, res))
	}
	for _, step := range []struct {
		tool string
		args map[string]any
	}{
		{"layout_add_spacer", map[string]any{"size": "s"}},
		{"layout_arrange", map[string]any{"mode": "widgets_first"}},
		{"layout_remove", map[string]any{"app_id": "demo"}},
		{"layout_restore", map[string]any{"app_id": "demo"}},
		{"layout_copy", map[string]any{"from": "desktop-horizontal", "to": "phone-vertical"}},
		{"app_set_appearance", map[string]any{"app_id": "demo", "name": "演示"}},
		{"palette_upsert", map[string]any{
			"id": "haiyan", "kind": "scheme", "name": "海盐", "neutral": map[string]any{"hue": 200, "chroma": 0.005},
			"accent": map[string]any{"hue": 200, "chroma": 0.07, "light_l": 0.47, "dark_l": 0.82},
		}},
		{"palette_remove", map[string]any{"id": "haiyan"}},
	} {
		step.args["agent"] = "claude-code"
		if r := call(t, cs, step.tool, step.args); r.IsError {
			t.Fatalf("%s: %s", step.tool, text(t, r))
		}
	}
}
