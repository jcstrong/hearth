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
)

// lintPage is a page Hearth hosts with three things wrong, one to a line.
const lintPage = `<!doctype html><html><head><style>
@import url(https://fonts.example.com/css2?family=Inter);
.hero { color: #ff6600; }
</style></head><body><div class="hero" style="width:900px">x</div></body></html>`

// lintWarningLines is what widget_set says about lintPage: the start of one
// line per finding, in the order the page is read.
var lintWarningLines = []string{
	"lint external_resource @ index.html:2：`@import` 从外部引入了样式表 https://fonts.example.com/css2",
	"lint hardcoded_color @ index.html:3：`.hero` 的 `color` 写死了颜色 `#ff6600`",
	"lint oversize_width @ index.html:4：`<div class=\"hero\">` 的 `width` 是 900px，超过了 l 卡片的画布宽度 436px",
}

// connectLint is a server over a store in a data directory, with the link
// app Weather: a page Hearth hosts needs somewhere to be put.
func connectLint(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InsertApp(ctx, store.App{
		ID: "weather", HostID: "local", Name: "Weather", Kind: "link", Source: "manual",
		Owner: "user", Status: "active", URL: "https://box.tailnet-name.ts.net:8080/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	svc := service.New(service.Deps{Store: st, DataDir: dir, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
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
	return cs
}

// TestMCPWidgetSetReturnsLintWarnings: over MCP, a page Hearth hosts comes
// back with its lint in the warnings, a dry run too, and the tool says so.
func TestMCPWidgetSetReturnsLintWarnings(t *testing.T) {
	ctx := context.Background()
	cs := connectLint(t)
	set := func(extra map[string]any) *mcp.CallToolResult {
		t.Helper()
		args := map[string]any{
			"agent": "helper", "app_id": "weather", "name": "overview", "source": "page",
			"sizes": []string{"m", "l"}, "html": lintPage,
		}
		for k, v := range extra {
			args[k] = v
		}
		return call(t, cs, "widget_set", args)
	}

	// A page with findings is registered all the same, and each finding is
	// a line of the warnings that says where and how to fix it.
	var out service.WriteResult[service.HomeApp]
	if err := json.Unmarshal([]byte(text(t, set(nil))), &out); err != nil {
		t.Fatal(err)
	}
	if out.ChangeID == "" || len(out.Warnings) != len(lintWarningLines) {
		t.Fatalf("widget_set: %s %q", out.Status, out.Warnings)
	}
	for i, want := range lintWarningLines {
		if !strings.HasPrefix(out.Warnings[i], want) || !strings.Contains(out.Warnings[i], "怎么改：") {
			t.Errorf("warning %d = %q, want it to start with %q", i, out.Warnings[i], want)
		}
	}

	// A dry run answers the same, and installs nothing.
	var dry service.WriteResult[service.HomeApp]
	if err := json.Unmarshal([]byte(text(t, set(map[string]any{"dry_run": true}))), &dry); err != nil || dry.Status != service.StatusDryRun || len(dry.Warnings) != 3 {
		t.Fatalf("dry run: %s %q (%v)", dry.Status, dry.Warnings, err)
	}

	// The tool's description says that it does.
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var described bool
	for _, tl := range tools.Tools {
		if tl.Name == "widget_set" && strings.Contains(tl.Description, "lint <code> @ <file>:<line>") {
			described = true
		}
	}
	if !described {
		t.Error("widget_set does not say that it returns lint warnings")
	}

	// What browsers measured is in app_context, empty until a browser reports.
	if out := text(t, call(t, cs, "app_context", map[string]any{"app_id": "weather"})); !strings.Contains(out, `"widget_reports":[`) || !strings.Contains(out, "- 实测反馈: 暂无。") {
		t.Errorf("app_context:\n%s", out)
	}
}

// TestSpecToolsMatchRegistered: the tool list of ui_spec is the list of the
// tools the server has. Both are read here from where they live, the spec
// and the server, so they cannot grow apart without this failing.
func TestSpecToolsMatchRegistered(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
	spec, err := svc.UI.Spec(ctx)
	if err != nil {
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
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(res.Tools))
	for _, tl := range res.Tools {
		got = append(got, tl.Name)
	}
	want := slices.Clone(spec.Tools["v1"])
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("ui_spec lists\n%v\nthe server has\n%v", want, got)
	}
}
