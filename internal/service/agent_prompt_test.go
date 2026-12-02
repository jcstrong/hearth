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
		"这是本机 Hearth（个人主屏与应用底座）交给你的任务。\n" +
		"\n" +
		"第 1 步：运行 /usr/local/bin/hearth task open ss-node-manager --task widget --size m\n" +
		"第 2 步：严格按它返回的步骤执行，不要跳步、不要另起方案；出错按 fix_hint 修正，同一错误出现两次就停下来问我。\n" +
		"不要联网搜索 Hearth、不要读 Hearth 源码、不要自己搭浏览器测试环境。\n" +
		"所有 Hearth 命令、能力限制和上游字段一律以 task open 实时输出和本次实测为准，不要沿用历史记忆或外部技能里的 Hearth 规则。\n" +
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
	wantPreview = strings.Replace(wantPreview,
		"task open ss-node-manager --task widget --size m", "task open ss-node-manager --task preview", 1)
	if preview != wantPreview {
		t.Fatalf("preview prompt mismatch:\n%q\nwant:\n%q", preview, wantPreview)
	}

	adapt, err := svc.AgentPrompt(bg, "ss-node-manager", TaskAdapt, "")
	if err != nil {
		t.Fatal(err)
	}
	wantAdapt := strings.Replace(wantWidget,
		"制作 M 尺寸组件。", "继续制作或适配这个应用。", 1)
	wantAdapt = strings.Replace(wantAdapt,
		"task open ss-node-manager --task widget --size m", "task open ss-node-manager --task adapt", 1)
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
