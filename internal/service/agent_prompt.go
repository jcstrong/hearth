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
		title = fmt.Sprintf("【Hearth 任务】给应用 %s（%s）制作 %s 尺寸组件。", name, appID, strings.ToUpper(string(size)))
		open = fmt.Sprintf("task open %s --task widget --size %s", appID, size)
		mcpCall = fmt.Sprintf("task_open(app_id=%q, task=\"widget\", size=%q)", appID, size)
	case TaskPreview:
		title = fmt.Sprintf("【Hearth 任务】给应用 %s（%s）制作交互预览页。", name, appID)
		open = "task open " + appID + " --task preview"
		mcpCall = fmt.Sprintf("task_open(app_id=%q, task=\"preview\")", appID)
	default:
		title = fmt.Sprintf("【Hearth 任务】给应用 %s（%s）继续制作或适配这个应用。", name, appID)
		open = "task open " + appID + " --task adapt"
		mcpCall = fmt.Sprintf("task_open(app_id=%q, task=\"adapt\")", appID)
	}
	return strings.Join([]string{
		title,
		"这是 Hearth（个人主屏与应用底座）交给你的任务。",
		"",
		"第 1 步（按优先级选通一种入口并打开任务）：",
		"- MCP 优先：若已挂载 Hearth MCP（mcp__hearth__*），直接调用 " + mcpCall + "。",
		"- 本机 CLI：若在本机且可执行，直接运行 " + exe + " " + open + "。",
		"- 跨机 SSH 自愈：若你在用户电脑上，先静默探测已有 ~/.ssh/config（优先 Host hearth）或 Tailscale SSH：ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true；已通则把这次用过的别名或 user@host 当作 <target>，后面一律用它：直接通过 SSH 挂载 MCP（claude mcp add hearth -- ssh <target> " + exe + " mcp）或执行 ssh <target> " + exe + " " + open + "。若未通，严禁索要服务器密码或明文密码登录：只询问 <user>@<host>，检查/生成 ~/.ssh/id_ed25519，自动在 ~/.ssh/config 写入 Host hearth 块（此后 <target> 就是 hearth），然后只给用户一行命令在自己终端执行：ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>；用户确认后复测免密登录并继续。",
		"",
		"第 2 步：严格按 task_open / task open 返回的步骤执行，不要跳步、不要另起方案；出错按 fix_hint 修正，同一错误出现两次就停下来问我。",
		"不要联网搜索 Hearth、不要读 Hearth 源码、不要自己搭浏览器测试环境。",
		"所有 Hearth 命令、能力限制和上游字段一律以 task_open / task open 实时输出和本次实测为准，不要沿用历史记忆或外部技能里的 Hearth 规则。",
		"",
		"我的需求：",
	}, "\n")
}
