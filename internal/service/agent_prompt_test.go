package service

import (
	"context"
	"fmt"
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
	svc.d.Hostname = func() string { return "box" }
	seedV1App(t, st, store.App{
		ID: "ss-node-manager", HostID: "local", Name: "SS Node Manager", Kind: "link", Owner: "user",
		Source: "manual", Status: "active", URL: "http://192.168.1.10:8333/", CreatedAt: 1, UpdatedAt: 1,
	})
	return svc, st
}

func TestAgentPromptGolden(t *testing.T) {
	svc, _ := goldenPromptSvc(t)
	inst := TicketInstanceCode("box")

	widgetTicket, err := EncodeTicket(Ticket{Task: TaskWidget, Size: uikit.SizeM, Instance: inst, AppID: "ss-node-manager"})
	if err != nil {
		t.Fatal(err)
	}
	widget, err := svc.AgentPrompt(bg, "ss-node-manager", TaskWidget, uikit.SizeM)
	if err != nil {
		t.Fatal(err)
	}
	wantWidget := fmt.Sprintf("【Hearth 任务】%s（为「SS Node Manager」制作 M 尺寸主屏组件）。未接入或需查规范见 `~/.local/share/hearth/docs/agent.md` 或 https://gethearth.pages.dev/docs/agent.md\n\n"+
		"我的需求（可按需填写或删去）：\n"+
		"- 最想一眼看到的 1 条信息：\n"+
		"- 风格偏好或参照（默认只参考信息，如需沿用版式请注明）：\n"+
		"- 数据来源 / 刷新频率：", widgetTicket)
	if widget != wantWidget {
		t.Fatalf("widget prompt mismatch:\n%q\nwant:\n%q", widget, wantWidget)
	}
	if tk, err := ParseTicket(widgetTicket); err != nil || tk.AppID != "ss-node-manager" || tk.Task != TaskWidget || tk.Size != uikit.SizeM {
		t.Fatalf("ParseTicket(%q) = %+v, %v", widgetTicket, tk, err)
	}

	previewTicket, err := EncodeTicket(Ticket{Task: TaskPreview, Instance: inst, AppID: "ss-node-manager"})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := svc.AgentPrompt(bg, "ss-node-manager", TaskPreview, "")
	if err != nil {
		t.Fatal(err)
	}
	wantPreview := fmt.Sprintf("【Hearth 任务】%s（为「SS Node Manager」制作交互预览页）。未接入或需查规范见 `~/.local/share/hearth/docs/agent.md` 或 https://gethearth.pages.dev/docs/agent.md\n\n"+
		"我的需求（可按需填写或删去）：\n"+
		"- 展示内容与只读交互（筛选 / 切换 / 外链）：\n"+
		"- 风格偏好与画幅（竖向 / 横向）：", previewTicket)
	if preview != wantPreview {
		t.Fatalf("preview prompt mismatch:\n%q\nwant:\n%q", preview, wantPreview)
	}

	adaptTicket, err := EncodeTicket(Ticket{Task: TaskAdapt, Instance: inst, AppID: "ss-node-manager"})
	if err != nil {
		t.Fatal(err)
	}
	adapt, err := svc.AgentPrompt(bg, "ss-node-manager", TaskAdapt, "")
	if err != nil {
		t.Fatal(err)
	}
	wantAdapt := fmt.Sprintf("【Hearth 任务】%s（评估或完善「SS Node Manager」）。未接入或需查规范见 `~/.local/share/hearth/docs/agent.md` 或 https://gethearth.pages.dev/docs/agent.md\n\n"+
		"我的需求（可按需填写或删去）：\n"+
		"- 组件 / 交互预览 / 数据来源 / 通知 的要求：\n"+
		"- 最重要的 1 条信息（做组件时填写）：\n"+
		"- 风格偏好或参照（默认只参考信息，如需沿用版式请注明）：", adaptTicket)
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
	if err != nil || !strings.Contains(p, "制作 M 尺寸主屏组件") || !strings.Contains(p, "HT1-WM-") {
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

	iconPrompt, err := svc.AgentPrompt(ctx, "ss-node-manager", TaskIcon, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"HT1-I0-",
		"为「SS Node Manager」制作应用图标",
		"app_id=ss-node-manager",
		"当前图标=默认首字「S」",
		"图标需求（可按需填写或删去）：",
	} {
		if !strings.Contains(iconPrompt, want) {
			t.Fatalf("icon prompt missing %q:\n%s", want, iconPrompt)
		}
	}
}
