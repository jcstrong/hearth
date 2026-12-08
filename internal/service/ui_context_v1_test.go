package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

func seedV1App(t *testing.T, st *store.Store, a store.App) {
	t.Helper()
	if err := st.InsertApp(bg, a); err != nil {
		t.Fatal(err)
	}
}

func TestAppContextPositionsMulti(t *testing.T) {
	svc, st := newUITest(t)
	seedV1App(t, st, store.App{ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service", Owner: "o", Source: "mcp", Status: "active", CreatedAt: 1, UpdatedAt: 1})
	seedV1App(t, st, store.App{ID: "other", HostID: "local", Name: "Other", Kind: "service", Owner: "o", Source: "cli", Status: "active", CreatedAt: 2, UpdatedAt: 2})
	mustSave(t, svc, LayoutDesktopHorizontal, []uikit.Item{
		appItem("jjz", uikit.SizeM), appItem("other", uikit.SizeIcon), instItem("jjz", "k3m9q2x7", uikit.SizeIcon),
	}, nil)
	mustSave(t, svc, LayoutDesktopVertical, []uikit.Item{appItem("other", uikit.SizeIcon)}, []string{"jjz"})
	mustSave(t, svc, LayoutPhoneVertical, []uikit.Item{appItem("jjz", uikit.SizeIcon), appItem("other", uikit.SizeIcon)}, nil)

	ctx, err := svc.AppContext(bg, "jjz")
	if err != nil {
		t.Fatal(err)
	}
	want := []AppPosition{
		{Layout: LayoutDesktopHorizontal, Key: "app:jjz", Index: 0, Size: "m"},
		{Layout: LayoutDesktopHorizontal, Key: "app:jjz#k3m9q2x7", Index: 2, Size: "icon"},
		{Layout: LayoutDesktopVertical, Hidden: true, Index: -1},
		{Layout: LayoutPhoneVertical, Key: "app:jjz", Index: 0, Size: "icon"},
		// phone-horizontal was never saved: it follows the horizontal desktop order.
		{Layout: LayoutPhoneHorizontal, Key: "app:jjz", Index: 0, Size: "m"},
		{Layout: LayoutPhoneHorizontal, Key: "app:jjz#k3m9q2x7", Index: 2, Size: "icon"},
	}
	if len(ctx.Layouts) != len(want) {
		t.Fatalf("layouts = %+v", ctx.Layouts)
	}
	for i, p := range ctx.Layouts {
		if p != want[i] {
			t.Fatalf("position %d = %+v, want %+v", i, p, want[i])
		}
	}
}

func TestAppContextFields(t *testing.T) {
	svc, st := newUITest(t)
	// Seed through PublishTx so a real exposure row exists.
	app := store.App{
		ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service", Owner: "openclaw", Source: "mcp",
		Status: "active", LocalURL: "http://127.0.0.1:5111", NotifyKey: "k7f2examplekeyexamplekeyexample",
		Widgets:      `[{"name":"status","sizes":["s","m"],"refresh":600}]`,
		Integrations: `[{"name":"高德地图 API","url":"https://restapi.amap.com/v3","note":"查路线"}]`,
		Health:       "up", CreatedAt: 1762400000, UpdatedAt: 1762400000,
	}
	exp := store.Exposure{ID: "exp1", AppID: "jjz", Kind: store.KindTailscaleServe, RemotePort: 5111,
		Target: "http://127.0.0.1:5111", URL: "https://box.tailnet-name.ts.net:5111/", Managed: true}
	if err := st.PublishTx(bg, app, &exp); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAppMute(bg, "jjz", 253402300799000, 9); err != nil {
		t.Fatal(err)
	}

	ctx, err := svc.AppContext(bg, "jjz")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Notify.KeyHint != "k7f2" {
		t.Fatalf("key hint = %q", ctx.Notify.KeyHint)
	}
	if ctx.Notify.MutedUntil == nil || *ctx.Notify.MutedUntil != 253402300799000 {
		t.Fatalf("muted_until = %+v", ctx.Notify.MutedUntil)
	}
	if ctx.CreatedAt != 1762400000000 || ctx.CreatedAt < 1e12 {
		t.Fatalf("created_at = %d", ctx.CreatedAt)
	}
	if ctx.Exposure == nil || ctx.Exposure.RemoteURL != exp.URL || ctx.Exposure.RemotePort != 5111 || !ctx.Exposure.Managed {
		t.Fatalf("exposure = %+v", ctx.Exposure)
	}
	if ctx.CanExpose {
		t.Fatal("can_expose must be false until S6")
	}
	if ctx.Integrations == nil || len(ctx.Integrations) != 1 {
		t.Fatalf("integrations = %+v", ctx.Integrations)
	}
	if !sameStrings(ctx.Widgets, []string{"status"}) {
		t.Fatalf("widgets = %v", ctx.Widgets)
	}
	if ctx.StaticVersion != 0 || ctx.HealthCheckedAt != 0 {
		t.Fatalf("service app must not carry static_version / health_checked_at: %+v", ctx)
	}

	// A static app exposes its version and check time.
	seedV1App(t, st, store.App{
		ID: "daily", HostID: "local", Name: "家庭日报", Kind: "static", Owner: "o", Source: "cli", Status: "active",
		StaticVersion: 3, HealthCheckedAt: 1763200000000, CreatedAt: 3, UpdatedAt: 3,
	})
	ctx, err = svc.AppContext(bg, "daily")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.StaticVersion != 3 || ctx.HealthCheckedAt != 1763200000000 {
		t.Fatalf("static fields = %+v", ctx)
	}
}

func TestPromptGolden(t *testing.T) {
	svc, st := newUITest(t)
	svc.d.SelfExe = "/usr/local/bin/hearth"
	seedV1App(t, st, store.App{
		ID: "jjz", HostID: "local", Name: "进京证管家", Description: "证件到期提醒", Kind: "service",
		Owner: "openclaw", Source: "mcp", Status: "active", LocalURL: "http://127.0.0.1:5111",
		RemoteURL: "https://box.tailnet-name.ts.net:5111/", Workdir: "/home/user/apps/jjz", Health: "up",
		Widgets:      `[{"name":"status","sizes":["s","m"],"refresh":600}]`,
		Integrations: `[{"name":"高德地图 API","url":"https://restapi.amap.com/v3","note":"查路线"}]`,
		NotifyKey:    "k7f2examplekeyexamplekeyexample", CreatedAt: 1, UpdatedAt: 1,
	})
	seedV1App(t, st, store.App{ID: "other", HostID: "local", Name: "Other", Kind: "service", Owner: "o", Source: "cli", Status: "active", CreatedAt: 2, UpdatedAt: 2})
	mustSave(t, svc, LayoutDesktopHorizontal, []uikit.Item{
		appItem("jjz", uikit.SizeM), appItem("other", uikit.SizeIcon), instItem("jjz", "k3m9q2x7", uikit.SizeIcon),
	}, nil)
	mustSave(t, svc, LayoutPhoneVertical, []uikit.Item{appItem("jjz", uikit.SizeIcon), appItem("other", uikit.SizeIcon)}, nil)

	ctx, err := svc.AppContext(bg, "jjz")
	if err != nil {
		t.Fatal(err)
	}
	// The prompt is the adapt task's short text: everything else an agent
	// needs arrives when it runs the command on step 1.
	want := "【Hearth 任务】给应用 进京证管家（jjz）继续制作或适配这个应用。\n" +
		"这是 Hearth（个人主屏与应用底座）交给你的任务。\n" +
		"\n" +
		"第 1 步（按优先级选通一种入口并打开任务）：\n" +
		"- MCP 优先：若已挂载 Hearth MCP（mcp__hearth__*），直接调用 task_open(app_id=\"jjz\", task=\"adapt\")。\n" +
		"- 本机 CLI：若在本机且可执行，直接运行 /usr/local/bin/hearth task open jjz --task adapt。\n" +
		"- 跨机 SSH 自愈：若你在用户电脑上，先静默探测已有 ~/.ssh/config（优先 Host hearth）或 Tailscale SSH：ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true；已通则把这次用过的别名或 user@host 当作 <target>，后面一律用它：直接通过 SSH 挂载 MCP（claude mcp add hearth -- ssh <target> /usr/local/bin/hearth mcp）或执行 ssh <target> /usr/local/bin/hearth task open jjz --task adapt。若未通，严禁索要服务器密码或明文密码登录：只询问 <user>@<host>，检查/生成 ~/.ssh/id_ed25519，自动在 ~/.ssh/config 写入 Host hearth 块（此后 <target> 就是 hearth），然后只给用户一行命令在自己终端执行：ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>；用户确认后复测免密登录并继续。\n" +
		"\n" +
		"第 2 步：严格按 task_open / task open 返回的步骤执行，不要跳步、不要另起方案；出错按 fix_hint 修正，同一错误出现两次就停下来问我。\n" +
		"不要联网搜索 Hearth、不要读 Hearth 源码、不要自己搭浏览器测试环境。\n" +
		"所有 Hearth 命令、能力限制和上游字段一律以 task_open / task open 实时输出和本次实测为准，不要沿用历史记忆或外部技能里的 Hearth 规则。\n" +
		"\n" +
		"我的需求："
	if ctx.Prompt != want {
		t.Fatalf("prompt mismatch:\n%q\nwant:\n%q", ctx.Prompt, want)
	}
}

// TestAppContextNotifyBase: the notify example follows the address the
// running hearth serve wrote down, and only falls back to this process's own
// configuration when serve never started against this data directory.
func TestAppContextNotifyBase(t *testing.T) {
	svc, st := newUITest(t)
	seedV1App(t, st, store.App{
		ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service", Owner: "o", Source: "cli",
		Status: "active", NotifyKey: "k7f2examplekeyexamplekeyexample", CreatedAt: 1, UpdatedAt: 1,
	})
	ctx, err := svc.AppContext(bg, "jjz")
	if err != nil {
		t.Fatal(err)
	}
	// No serve has written its address yet: the configured one is used.
	if ctx.Notify.Endpoint != "http://127.0.0.1:7700/api/notify" || ctx.Notify.Example != notifyExample("http://127.0.0.1:7700") {
		t.Fatalf("notify = %+v", ctx.Notify)
	}

	// serve started on another port: every example follows it.
	if err := st.SetSetting(bg, SettingServerListen, "127.0.0.1:7799"); err != nil {
		t.Fatal(err)
	}
	ctx, err = svc.AppContext(bg, "jjz")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Notify.Endpoint != "http://127.0.0.1:7799/api/notify" ||
		!strings.Contains(ctx.Notify.Example, "POST http://127.0.0.1:7799/api/notify") {
		t.Fatalf("notify = %+v", ctx.Notify)
	}
	if strings.Contains(ctx.Notify.Example, ctx.Notify.KeyHint+"example") {
		t.Fatal("the notify example must name the key through a variable only")
	}

	// An app without a key (links, discovered services) gets no example.
	seedV1App(t, st, store.App{ID: "link", HostID: "local", Name: "Link", Kind: "link", Owner: "o", Source: "manual", Status: "active", CreatedAt: 2, UpdatedAt: 2})
	ctx, err = svc.AppContext(bg, "link")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Notify != (AppContextNotify{}) {
		t.Fatalf("an app without a notify key must not be told how to use one: %+v", ctx.Notify)
	}
}

// TestAdoptKeepsSource (N1): adopting a candidate copies what the service
// was onto the app, where HomeApp and app_context show it.
func TestAdoptKeepsSource(t *testing.T) {
	var now int64 = 1763100000000
	svc, st := newDiscSvc(t, &fakeSource{}, newFakeTailnet(""), nil, &now)
	rows := []store.CandidateRow{
		{ID: "docker:immich_server:2283", Source: "docker", Port: 2283, Bind: "all", Name: "Immich",
			Container: "immich_server", Image: "ghcr.io/immich-app/immich-server:release", IconSlug: "immich",
			AltPorts: []int{2284}, LocalURL: "http://127.0.0.1:2283/"},
		{ID: "port:18789", Source: "port", Port: 18789, Bind: "loopback", Name: "node", Process: "node",
			LocalURL: "http://127.0.0.1:18789/"},
	}
	if err := st.UpsertCandidates(bg, now, rows); err != nil {
		t.Fatal(err)
	}

	app, err := svc.Discovery.Adopt(bg, ActorUser, "docker:immich_server:2283")
	if err != nil {
		t.Fatal(err)
	}
	if app.Container != "immich_server" || app.Image != "ghcr.io/immich-app/immich-server:release" || app.IconSlug != "immich" || app.Process != "" {
		t.Fatalf("adopted app = %+v", app)
	}
	home, err := svc.UI.HomeApp(bg, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if home.Container != "immich_server" || home.Image != "ghcr.io/immich-app/immich-server:release" || home.IconSlug != "immich" {
		t.Fatalf("HomeApp = %+v", home)
	}
	if raw, _ := json.Marshal(home); !strings.Contains(string(raw), `"container":"immich_server"`) || strings.Contains(string(raw), `"process"`) {
		t.Fatalf("HomeApp JSON = %s", raw)
	}
	cx, err := svc.UI.AppContext(bg, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cx.App.Container != "immich_server" || cx.App.Image != "ghcr.io/immich-app/immich-server:release" {
		t.Fatalf("AppContext = %+v", cx.App)
	}

	// A port candidate keeps its process.
	app, err = svc.Discovery.Adopt(bg, ActorUser, "port:18789")
	if err != nil {
		t.Fatal(err)
	}
	cx, err = svc.UI.AppContext(bg, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cx.App.Process != "node" || cx.App.Container != "" {
		t.Fatalf("AppContext = %+v", cx.App)
	}

	// The source outlives the candidate: purge it, the app still knows.
	if n, err := st.DeleteStaleCandidates(bg, now+staleAge.Milliseconds()); err != nil || n != 0 {
		t.Fatalf("an adopted candidate is never purged: %d %v", n, err)
	}
	homes, err := svc.UI.HomeApps(bg)
	if err != nil {
		t.Fatal(err)
	}
	var kept int
	for _, h := range homes {
		if h.Container != "" || h.Process != "" {
			kept++
		}
	}
	if kept != 2 {
		t.Fatalf("apps that still show their source = %d, want 2: %+v", kept, homes)
	}
}

// TestAppContextLinkFacts: a link app's facts ride the context's fields; the
// prompt it copies is the same short adapt text as every app's.
func TestAppContextLinkFacts(t *testing.T) {
	svc, st := newUITest(t)
	seedV1App(t, st, store.App{
		ID: "immich", HostID: "local", Name: "Immich", Kind: "link", Source: "manual", Owner: "user",
		Status: "active", URL: "http://192.168.1.10:8096/", CreatedAt: 1, UpdatedAt: 1,
	})
	ctx, err := svc.AppContext(bg, "immich")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.App.Kind != "link" || ctx.App.URL != "http://192.168.1.10:8096/" ||
		ctx.Workdir != "" || len(ctx.Widgets) != 0 || len(ctx.Integrations) != 0 {
		t.Fatalf("context = %+v", ctx)
	}
	if !strings.HasPrefix(ctx.Prompt, "【Hearth 任务】给应用 Immich（immich）继续制作或适配这个应用。") ||
		strings.Contains(ctx.Prompt, "--task widget") {
		t.Fatalf("prompt = %q", ctx.Prompt)
	}
}

// TestAppContextIntegrationFields: the three shapes of a registered API come
// back on the context's integrations; how a briefing spells them out is
// pinned by the task-open goldens.
func TestAppContextIntegrationFields(t *testing.T) {
	svc, st := newUITest(t)
	tests := []struct {
		id           string
		integrations string
		want         Integration
	}{
		{"appurl", `[{"name":"A","url":"http://h/"}]`, Integration{Name: "A", URL: "http://h/"}},
		{"appnote", `[{"name":"A","note":"查路线"}]`, Integration{Name: "A", Note: "查路线"}},
		{"appname", `[{"name":"A"}]`, Integration{Name: "A"}},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			seedV1App(t, st, store.App{
				ID: tc.id, HostID: "local", Name: tc.id, Kind: "service", Owner: "o", Source: "cli", Status: "active",
				Integrations: tc.integrations, CreatedAt: 1, UpdatedAt: 1,
			})
			ctx, err := svc.AppContext(bg, tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if len(ctx.Integrations) != 1 || ctx.Integrations[0] != tc.want {
				t.Fatalf("integrations = %+v, want %+v", ctx.Integrations, tc.want)
			}
		})
	}
}

func TestPromptNoKey(t *testing.T) {
	svc, st := newUITest(t)
	key := "k7f2examplekeyexamplekeyexample"
	seedV1App(t, st, store.App{
		ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service", Owner: "o", Source: "mcp",
		Status: "active", NotifyKey: key, CreatedAt: 1, UpdatedAt: 1,
	})
	ctx, err := svc.AppContext(bg, "jjz")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ctx.Prompt, key[:8]) {
		t.Fatalf("prompt leaks the notify key:\n%s", ctx.Prompt)
	}
}

func TestSystemInfoDisplayName(t *testing.T) {
	svc, st := newUITest(t)
	info, err := svc.SystemInfo(bg)
	if err != nil {
		t.Fatal(err)
	}
	if info.DisplayName != info.Hostname || info.DisplayName == "" {
		t.Fatalf("default display name = %q (hostname %q)", info.DisplayName, info.Hostname)
	}
	if err := st.WithTx(bg, func(tx *store.Tx) error {
		return tx.PutSetting(bg, settingDisplayName, "家里的服务器")
	}); err != nil {
		t.Fatal(err)
	}
	info, err = svc.SystemInfo(bg)
	if err != nil || info.DisplayName != "家里的服务器" {
		t.Fatalf("display name = %q, %v", info.DisplayName, err)
	}
	// Whitespace is trimmed; an empty value falls back to the hostname.
	if err := st.WithTx(bg, func(tx *store.Tx) error {
		return tx.PutSetting(bg, settingDisplayName, "  ")
	}); err != nil {
		t.Fatal(err)
	}
	info, err = svc.SystemInfo(bg)
	if err != nil || info.DisplayName != info.Hostname {
		t.Fatalf("blank display name = %q, %v", info.DisplayName, err)
	}
}

func TestSpecV1(t *testing.T) {
	svc, _ := newUITest(t)
	spec, err := svc.Spec(bg)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"app_list", "app_publish", "app_unpublish", "notify", "ui_spec", "app_context",
		"app_set_appearance", "layout_get", "layout_place", "layout_remove", "layout_restore",
		"layout_add_spacer", "layout_arrange", "layout_copy", "theme_get", "theme_set",
		"palette_upsert", "palette_remove", "change_list", "change_revert",
		"app_add_link", "app_set_meta", "app_expose", "app_notify_key", "app_api_get", "widget_set", "widget_remove", "widget_clear_crop",
		"app_preview_check", "candidates_list", "discover_scan", "candidate_adopt", "doctor", "settings_get", "settings_set",
		"task_open", "task_check", "widget_scaffold", "widget_shoot",
	}
	if spec.Version != "v1" || !sameStrings(spec.Tools["v1"], want) || len(spec.Tools) != 1 {
		t.Fatalf("spec version/tools = %q / %+v", spec.Version, spec.Tools)
	}
}
