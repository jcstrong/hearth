package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// seedTaskApp inserts one app an agent could be briefed about.
func seedTaskApp(t *testing.T, st *store.Store) {
	t.Helper()
	if err := st.InsertApp(context.Background(), store.App{
		ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
		Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTaskOpenTool(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedTaskApp(t, st)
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
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "task_open",
		Arguments: map[string]any{"app_id": "weather", "task": "widget", "size": "m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("task_open failed: %s", text(t, res))
	}
	out := text(t, res)
	for _, want := range []string{`"app":"weather"`, `"task":"widget"`, "你走的是 MCP", "数据通道", "执行步骤"} {
		if !strings.Contains(out, want) {
			t.Fatalf("task_open misses %q in %s", want, out)
		}
	}
	// A missing app is the usual structured error, not a crash.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "task_open",
		Arguments: map[string]any{"app_id": "nope"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(text(t, res), "not_found") {
		t.Fatalf("want a not_found tool error, got %s", text(t, res))
	}
}

func TestTaskCheckTool(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedTaskApp(t, st)
	svc := service.New(service.Deps{Store: st, DataDir: t.TempDir(), Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
	if _, err := svc.UI.UpsertWidget(ctx, service.AgentActor("openclaw"), "weather", service.WidgetUpsertRequest{
		Name: "status", Source: "page", Sizes: []uikit.Size{uikit.SizeM}, Refresh: 60,
		HTML: "<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class=\"w\">hi</div></body></html>",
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
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "task_check",
		Arguments: map[string]any{"app_id": "weather", "name": "status"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("task_check failed: %s", text(t, res))
	}
	out := text(t, res)
	// Nothing listens where the service points: the hosted page line is the
	// FAIL the tri-state logic in the service tests pins down; here the tool
	// carries it as structured JSON with the summary at the end.
	for _, want := range []string{`"fail":true`, `"summary":"FAIL"`, `"state":"PASS"`, `"state":"PENDING"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("task_check misses %q in %s", want, out)
		}
	}
}

func TestWidgetScaffoldTool(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedTaskApp(t, st)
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
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "widget_scaffold",
		Arguments: map[string]any{"size": "m", "app_id": "weather"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("widget_scaffold failed: %s", text(t, res))
	}
	out := text(t, res)
	if !strings.Contains(out, "proxy/") {
		t.Fatalf("scaffold misses the proxy path: %.200s", out)
	}
	// An unknown size is the usual structured error.
	res, _ = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "widget_scaffold",
		Arguments: map[string]any{"size": "huge"},
	})
	if !res.IsError || !strings.Contains(text(t, res), "invalid_size") {
		t.Fatalf("want an invalid_size tool error, got %s", text(t, res))
	}

	// task=preview with orientation=landscape returns the landscape preview scaffold.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "widget_scaffold",
		Arguments: map[string]any{"task": "preview", "orientation": "landscape", "app_id": "weather"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || !strings.Contains(text(t, res), "1160×720") {
		t.Fatalf("preview scaffold = %s", text(t, res))
	}
}

func TestWidgetShootTool(t *testing.T) {
	defer func(prev func() string) { service.ShootChromeFinder = prev }(service.ShootChromeFinder)
	service.ShootChromeFinder = func() string { return "" }

	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedTaskApp(t, st)
	svc := service.New(service.Deps{Store: st, DataDir: t.TempDir(), Tailnet: &memTailnet{raw: "{}"}, Prober: prober{}})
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

	// Inline HTML draft with lint finding returns pending_browser + lint_findings + pass:false when no Chrome.
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "widget_shoot",
		Arguments: map[string]any{
			"app_id": "weather",
			"sizes":  []string{"m"},
			"html":   `<!doctype html><html><head><style>.a{color:#ff0000}</style></head><body>hi</body></html>`,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("widget_shoot draft failed: %s", text(t, res))
	}
	out := text(t, res)
	for _, want := range []string{`"status":"pending_browser"`, `"pass":false`, `"code":"hardcoded_color"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("widget_shoot output missing %q: %s", want, out)
		}
	}

	// Missing app/widget returns a structured tool error.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "widget_shoot",
		Arguments: map[string]any{"app_id": "nope", "name": "status"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(text(t, res), "not_found") {
		t.Fatalf("want not_found tool error, got %s", text(t, res))
	}
}

// The initialize response carries the instructions: what Hearth is and the
// order of work, task_open first.
func TestServerInstructions(t *testing.T) {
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
	ins, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// What the client received at initialize: the instructions and the tools.
	init := cs.InitializeResult()
	if init == nil || !strings.Contains(init.Instructions, "task_open") {
		t.Fatalf("initialize instructions lack the task flow: %+v", init)
	}
	for _, want := range []string{"task_open", "task_check", "widget_scaffold", "widget_shoot"} {
		found := false
		for _, tl := range ins.Tools {
			found = found || tl.Name == want
		}
		if !found {
			t.Errorf("tools list lacks %s", want)
		}
	}
	if !strings.Contains(serverInstructions, "task_open") ||
		!strings.Contains(serverInstructions, "即使用户未提及 Hearth") ||
		!strings.Contains(serverInstructions, "主动建议将其托管到 Hearth 并放到 Hearth 主页") ||
		!strings.Contains(serverInstructions, "切勿为挂载组件") ||
		!strings.Contains(serverInstructions, "API 密钥一律只写不读") ||
		!strings.Contains(serverInstructions, "widget_shoot 未找到 Chrome") {
		t.Errorf("instructions lack the ground rules: %.200s", serverInstructions)
	}
	// The old lines contradicted the tools: agents do write keys they already
	// have, and they take the measurement themselves.
	for _, stale := range []string{"Never handle API keys", "never retry those yourself"} {
		if strings.Contains(serverInstructions, stale) {
			t.Errorf("instructions still say %q", stale)
		}
	}
}

func TestTaskOpenTicketAndPublishTool(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	seedTaskApp(t, st)
	svc := service.New(service.Deps{
		Store:    st,
		Tailnet:  &memTailnet{raw: "{}"},
		Prober:   prober{},
		Hostname: func() string { return "box" },
	})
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

	inst := service.TicketInstanceCode("box")
	wt, err := service.EncodeTicket(service.Ticket{Task: service.TaskWidget, Size: uikit.SizeM, Instance: inst, AppID: "weather"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "task_open",
		Arguments: map[string]any{"ticket": wt},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("task_open(ticket) failed: %s", text(t, res))
	}
	if out := text(t, res); !strings.Contains(out, wt) || !strings.Contains(out, `"app":"weather"`) {
		t.Fatalf("task_open(ticket) output = %s", out)
	}

	pt, err := service.EncodeTicket(service.Ticket{Task: service.TaskPublish, Instance: inst})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "task_open",
		Arguments: map[string]any{"ticket": pt},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2.IsError {
		t.Fatalf("task_open(publish ticket) failed: %s", text(t, res2))
	}
	if out := text(t, res2); !strings.Contains(out, `"task":"publish"`) || !strings.Contains(out, "新建并发布网页应用") {
		t.Fatalf("task_open(publish ticket) output = %s", out)
	}
}
