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
	wantWidget := "【Hearth 任务】为应用「SS Node Manager」（ss-node-manager）制作 M 尺寸主屏组件\n" +
		"\n" +
		"请按以下步骤在我的 Hearth（个人主屏与应用运行底座）上执行任务：\n" +
		"\n" +
		"1. 选通入口并打开任务单（按优先级三选一）：\n" +
		"   - 已挂载 MCP（存在 `mcp__hearth__*` 工具）：直接调用 `task_open(app_id=\"ss-node-manager\", task=\"widget\", size=\"m\")`。\n" +
		"   - 宿主机本机 CLI：直接运行 `/usr/local/bin/hearth task open ss-node-manager --task widget --size m`。\n" +
		"   - 跨机 SSH：先静默探测已有 `~/.ssh/config`（优先 `Host hearth`）或 Tailscale SSH：`ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true`。接通后将该别名或 `user@host` 作为 `<target>`，挂载跨机 MCP（`claude mcp add hearth -- ssh <target> /usr/local/bin/hearth mcp`）或执行 `ssh <target> /usr/local/bin/hearth task open ss-node-manager --task widget --size m`。若未免密接通，严禁在对话中索要服务器密码：仅询问 `<user>@<host>`，按需生成 `~/.ssh/id_ed25519` 并在 `~/.ssh/config` 追加 `Host hearth` 块（此后 `<target>` 即为 `hearth`），只给我一行 `ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>` 在本地终端执行，确认后复测继续。\n" +
		"\n" +
		"2. 严格遵循任务单闭环交付：\n" +
		"   - 按 `task_open` / `task open` 返回的实时应用事实、数据通道规则与步骤顺序执行，不要跳步或另起方案。\n" +
		"   - 报错按 `fix_hint` 修正，同一错误重复两次即停下询问我。\n" +
		"   - 不要联网搜索 Hearth、不要翻读 Hearth 源码、不要自行搭建浏览器测试环境；所有命令与字段一律以本次实时输出为准。\n" +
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
		"制作 M 尺寸主屏组件", "制作交互预览页", 1)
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
		"制作 M 尺寸主屏组件", "评估或完善组件与预览", 1)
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
