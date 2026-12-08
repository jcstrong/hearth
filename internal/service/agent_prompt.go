package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/jcstrong/hearth/internal/uikit"
)

// The copyable prompt is the whole hand-off between the UI and an agent: a
// few lines that send it to `hearth task open` and tell it to follow the
// steps that come back. The text is rendered here only — the web page, the
// mock and the REST answer copy it and never build one.

// AgentPrompt renders the text an entry point copies for one task on one
// app. task is widget, preview or adapt; size only matters to widget and
// defaults to m. The facts live in the task briefing, not here: the prompt
// carries nothing but the name, the id and how to start.
func (s *UIService) AgentPrompt(ctx context.Context, appID, task string, size uikit.Size) (string, error) {
	if task == "" {
		task = TaskAdapt
	}
	switch task {
	case TaskWidget, TaskPreview, TaskAdapt:
	default:
		return "", herrNewInvalidTask(task)
	}
	if task == TaskWidget {
		if size == "" || size == uikit.SizeIcon {
			size = uikit.SizeM
		}
		if !size.Valid() {
			return "", herrNewInvalidSize(size)
		}
	}
	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return "", err
	}
	return agentPromptText(app.ID, app.Name, task, size, s.d.SelfExe), nil
}

// agentPromptText fills the one template. exe is the absolute path of this
// hearth binary, written out verbatim so step 1 runs without the agent
// having to find hearth on its PATH.
func agentPromptText(appID, name, task string, size uikit.Size, exe string) string {
	var title, open, mcpCall string
	switch task {
	case TaskWidget:
		title = fmt.Sprintf("【Hearth 任务】为应用「%s」（%s）制作 %s 尺寸主屏组件", name, appID, strings.ToUpper(string(size)))
		open = fmt.Sprintf("task open %s --task widget --size %s", appID, size)
		mcpCall = fmt.Sprintf("task_open(app_id=%q, task=\"widget\", size=%q)", appID, size)
	case TaskPreview:
		title = fmt.Sprintf("【Hearth 任务】为应用「%s」（%s）制作交互预览页", name, appID)
		open = "task open " + appID + " --task preview"
		mcpCall = fmt.Sprintf("task_open(app_id=%q, task=\"preview\")", appID)
	default:
		title = fmt.Sprintf("【Hearth 任务】为应用「%s」（%s）评估或完善组件与预览", name, appID)
		open = "task open " + appID + " --task adapt"
		mcpCall = fmt.Sprintf("task_open(app_id=%q, task=\"adapt\")", appID)
	}
	return strings.Join([]string{
		title,
		"",
		"请按以下步骤在我的 Hearth（个人主屏与应用运行底座）上执行任务：",
		"",
		"1. 选通入口并打开任务单（按优先级三选一）：",
		"   - 已挂载 MCP（存在 `mcp__hearth__*` 工具）：直接调用 `" + mcpCall + "`。",
		"   - 宿主机本机 CLI：直接运行 `" + exe + " " + open + "`。",
		"   - 跨机 SSH：先静默探测已有 `~/.ssh/config`（优先 `Host hearth`）或 Tailscale SSH：`ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true`。接通后将该别名或 `user@host` 作为 `<target>`，挂载跨机 MCP（`claude mcp add hearth -- ssh <target> " + exe + " mcp`）或执行 `ssh <target> " + exe + " " + open + "`。若未免密接通，严禁在对话中索要服务器密码：仅询问 `<user>@<host>`，按需生成 `~/.ssh/id_ed25519` 并在 `~/.ssh/config` 追加 `Host hearth` 块（此后 `<target>` 即为 `hearth`），只给我一行 `ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>` 在本地终端执行，确认后复测继续。",
		"",
		"2. 严格遵循任务单闭环交付：",
		"   - 按 `task_open` / `task open` 返回的实时应用事实、数据通道规则与步骤顺序执行，不要跳步或另起方案。",
		"   - 报错按 `fix_hint` 修正，同一错误重复两次即停下询问我。",
		"   - 不要联网搜索 Hearth、不要翻读 Hearth 源码、不要自行搭建浏览器测试环境；所有命令与字段一律以本次实时输出为准。",
		"",
		"我的需求：",
	}, "\n")
}
