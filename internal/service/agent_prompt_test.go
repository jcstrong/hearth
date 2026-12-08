package service

import (
	"context"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// The prompt an entry point copies is pinned word for word: it is the whole
// hand-off to the agent, and every change to it is one a user can see.

func goldenPromptSvc(t *testing.T) (*UIService, *store.Store) {
	t.Helper()
	svc, st := newUITest(t)
	svc.d.SelfExe = "/usr/local/bin/hearth"
	seedV1App(t, st, store.App{
		ID: "ss-node-manager", HostID: "local", Name: "SS Node Manager", Kind: "link", Owner: "user",
		Source: "manual", Status: "active", URL: "http://192.168.1.10:8333/", CreatedAt: 1, UpdatedAt: 1,
	})
	return svc, st
}

func TestAgentPromptGolden(t *testing.T) {
	svc, _ := goldenPromptSvc(t)

	widget, err := svc.AgentPrompt(bg, "ss-node-manager", TaskWidget, uikit.SizeM)
	if err != nil {
		t.Fatal(err)
	}
	wantWidget := "【Hearth 任务】给应用 SS Node Manager（ss-node-manager）制作 M 尺寸组件。\n" +
		"这是 Hearth（个人主屏与应用底座）交给你的任务。\n" +
		"\n" +
		"第 1 步（按优先级选通一种入口并打开任务）：\n" +
		"- MCP 优先：若已挂载 Hearth MCP（mcp__hearth__*），直接调用 task_open(app_id=\"ss-node-manager\", task=\"widget\", size=\"m\")。\n" +
		"- 本机 CLI：若在本机且可执行，直接运行 /usr/local/bin/hearth task open ss-node-manager --task widget --size m。\n" +
		"- 跨机 SSH 自愈：若你在用户电脑上，先静默探测已有 ~/.ssh/config（优先 Host hearth）或 Tailscale SSH：ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true；已通则把这次用过的别名或 user@host 当作 <target>，后面一律用它：直接通过 SSH 挂载 MCP（claude mcp add hearth -- ssh <target> /usr/local/bin/hearth mcp）或执行 ssh <target> /usr/local/bin/hearth task open ss-node-manager --task widget --size m。若未通，严禁索要服务器密码或明文密码登录：只询问 <user>@<host>，检查/生成 ~/.ssh/id_ed25519，自动在 ~/.ssh/config 写入 Host hearth 块（此后 <target> 就是 hearth），然后只给用户一行命令在自己终端执行：ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>；用户确认后复测免密登录并继续。\n" +
		"\n" +
		"第 2 步：严格按 task_open / task open 返回的步骤执行，不要跳步、不要另起方案；出错按 fix_hint 修正，同一错误出现两次就停下来问我。\n" +
		"不要联网搜索 Hearth、不要读 Hearth 源码、不要自己搭浏览器测试环境。\n" +
		"所有 Hearth 命令、能力限制和上游字段一律以 task_open / task open 实时输出和本次实测为准，不要沿用历史记忆或外部技能里的 Hearth 规则。\n" +
		"\n" +
		"我的需求："
	if widget != wantWidget {
		t.Fatalf("widget prompt mismatch:\n%q\nwant:\n%q", widget, wantWidget)
	}

	preview, err := svc.AgentPrompt(bg, "ss-node-manager", TaskPreview, "")
	if err != nil {
		t.Fatal(err)
	}
	wantPreview := strings.Replace(wantWidget,
		"制作 M 尺寸组件。", "制作交互预览页。", 1)
	wantPreview = strings.ReplaceAll(wantPreview,
		`task_open(app_id="ss-node-manager", task="widget", size="m")`, `task_open(app_id="ss-node-manager", task="preview")`)
	wantPreview = strings.ReplaceAll(wantPreview,
		"task open ss-node-manager --task widget --size m", "task open ss-node-manager --task preview")
	if preview != wantPreview {
		t.Fatalf("preview prompt mismatch:\n%q\nwant:\n%q", preview, wantPreview)
	}

	adapt, err := svc.AgentPrompt(bg, "ss-node-manager", TaskAdapt, "")
	if err != nil {
		t.Fatal(err)
	}
	wantAdapt := strings.Replace(wantWidget,
		"制作 M 尺寸组件。", "继续制作或适配这个应用。", 1)
	wantAdapt = strings.ReplaceAll(wantAdapt,
		`task_open(app_id="ss-node-manager", task="widget", size="m")`, `task_open(app_id="ss-node-manager", task="adapt")`)
	wantAdapt = strings.ReplaceAll(wantAdapt,
		"task open ss-node-manager --task widget --size m", "task open ss-node-manager --task adapt")
	if adapt != wantAdapt {
		t.Fatalf("adapt prompt mismatch:\n%q\nwant:\n%q", adapt, wantAdapt)
	}
}

func TestAgentPromptDefaultsAndErrors(t *testing.T) {
	svc, _ := goldenPromptSvc(t)
	ctx := context.Background()

	// An empty task is the adapt one (what AppContext.prompt carries), a
	// widget prompt without a size is m.
	if _, err := svc.AgentPrompt(ctx, "ss-node-manager", "", ""); err != nil {
		t.Fatal(err)
	}
	p, err := svc.AgentPrompt(ctx, "ss-node-manager", TaskWidget, "")
	if err != nil || !strings.Contains(p, "--size m") {
		t.Fatalf("default size = %q, %v", p, err)
	}
	if _, err := svc.AgentPrompt(ctx, "ss-node-manager", "other", ""); errCode(err) != "invalid_argument" {
		t.Fatalf("unknown task: %v", err)
	}
	if _, err := svc.AgentPrompt(ctx, "ss-node-manager", TaskWidget, "xxl"); errCode(err) != "invalid_size" {
		t.Fatalf("unknown size: %v", err)
	}
	if _, err := svc.AgentPrompt(ctx, "nope", TaskAdapt, ""); errCode(err) != "app_not_found" {
		t.Fatalf("unknown app: %v", err)
	}
}
