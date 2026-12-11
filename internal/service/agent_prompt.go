package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/uikit"
)

const (
	// AgentDocLocalPath is where Hearth syncs the local copy of agent.md.
	AgentDocLocalPath = "~/.local/share/hearth/docs/agent.md"
	// AgentDocSiteURL is the published online URL of agent.md.
	AgentDocSiteURL = "https://gethearth.pages.dev/docs/agent.md"
)

// AgentPrompt renders the compact, ticket-based hand-off text for one task on
// one app. The ticket carries task, size, instance fingerprint and app_id;
// the body gives the user an editable template for their requirements.
func (s *UIService) AgentPrompt(ctx context.Context, appID, task string, size uikit.Size) (string, error) {
	if task == "" {
		task = TaskAdapt
	}
	switch task {
	case TaskWidget, TaskPreview, TaskAdapt, TaskIcon:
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
	r := s.d.Store.Reads()
	app, err := getApp(ctx, r, appID)
	if err != nil {
		return "", err
	}
	inst := TicketInstanceCode(s.instanceSeed(ctx))
	if task == TaskIcon {
		var def IconDef
		if raw, err := r.AppIconDef(ctx, appID); err == nil {
			def, _ = parseIconDef(raw)
		}
		meta, err := s.iconMeta(ctx, app, def)
		if err != nil {
			meta = IconMeta{Type: "glyph", Glyph: glyphFor(app.Name)}
		}
		return iconPromptText(app, iconSummaryForPrompt(def, meta), s.d.SelfExe, inst), nil
	}
	return agentPromptText(app.ID, app.Name, task, size, s.d.SelfExe, inst), nil
}

// iconSummaryForPrompt summarizes an app's current icon in one human-readable
// phrase without exposing any data URI payload.
func iconSummaryForPrompt(def IconDef, meta IconMeta) string {
	var base string
	switch {
	case strings.HasPrefix(def.Src, "lib:"):
		base = "图标库 " + def.Src
	case strings.HasPrefix(def.Src, "builtin:"):
		base = "官方内置 " + def.Src
	case meta.Type == "emoji":
		base = "Emoji " + meta.Emoji
	case strings.HasPrefix(def.Src, "data:image/"):
		base = "已上传自定义图片"
	case def.Src != "":
		base = "图片地址 " + def.Src
	case meta.Type == "builtin":
		base = "官方内置"
	case meta.Type == "image":
		base = "自动探测图片"
	default:
		ch := meta.Glyph.Char
		if ch == "" {
			ch = glyphFor("").Char
		}
		base = fmt.Sprintf("默认首字「%s」", ch)
	}
	var variants []string
	if def.Dark != "" {
		variants = append(variants, "暗色")
	}
	if def.Mono != "" {
		variants = append(variants, "单色")
	}
	if len(variants) > 0 {
		base += "（含" + strings.Join(variants, "/") + "变体）"
	}
	return base
}

func truncatePromptDesc(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes]) + "…"
}

func iconPromptText(app App, iconSummary, exe, inst string) string {
	if exe == "" {
		exe = "hearth"
	}
	ticket, err := EncodeTicket(Ticket{
		Task:     TaskIcon,
		Instance: inst,
		AppID:    app.ID,
	})
	if err != nil {
		ticket = app.ID
	}
	info := fmt.Sprintf("应用信息：app_id=%s ｜ 类型=%s ｜ 当前图标=%s",
		app.ID, taskKindLabel(appKind(app)), iconSummary)
	if desc := truncatePromptDesc(app.Description, 60); desc != "" {
		info += " ｜ 说明=" + desc
	}
	return strings.Join([]string{
		fmt.Sprintf("【Hearth 任务】%s（为「%s」制作应用图标）", ticket, app.Name),
		info,
		fmt.Sprintf("执行：MCP 调用 `task_open(ticket=%q)` 或 CLI 运行 `%s task open %s`（未接入或需查规范见 `%s` 或 %s）。",
			ticket, exe, ticket, AgentDocLocalPath, AgentDocSiteURL),
		"",
		"图标需求（可按需填写或删去）：",
		"- 风格偏好（极简几何 / 品牌徽标 / 扁平微质感 / 线条图标）：",
		"- 主色调或元素联想：",
		"- 暗色与单色适配（默认同步提供暗色/单色变体）：",
	}, "\n")
}

// agentPromptText renders the compact prompt for widget, preview, or adapt.
func agentPromptText(appID, name, task string, size uikit.Size, exe, inst string) string {
	if exe == "" {
		exe = "hearth"
	}
	ticket, err := EncodeTicket(Ticket{
		Task:     task,
		Size:     size,
		Instance: inst,
		AppID:    appID,
	})
	if err != nil {
		// Fall back to direct app_id if encoding somehow fails.
		ticket = appID
	}

	var header string
	var template []string
	switch task {
	case TaskWidget:
		header = fmt.Sprintf("【Hearth 任务】%s（为「%s」制作 %s 尺寸主屏组件）", ticket, name, strings.ToUpper(string(size)))
		template = []string{
			"我的需求（可按需填写或删去）：",
			"- 展示内容：",
			"- 样式偏好：",
			"- 数据来源/刷新频率：",
		}
	case TaskPreview:
		header = fmt.Sprintf("【Hearth 任务】%s（为「%s」制作交互预览页）", ticket, name)
		template = []string{
			"我的需求（可按需填写或删去）：",
			"- 展示与交互功能：",
			"- 排版与画幅（竖向/横向）：",
			"- 参考样式（如复用现有组件）：",
		}
	default:
		header = fmt.Sprintf("【Hearth 任务】%s（评估或完善「%s」）", ticket, name)
		template = []string{
			"我的需求（可按需填写或删去）：",
			"- 目标（组件 / 交互预览 / 数据来源 / 通知）：",
			"- 具体要求：",
		}
	}

	lines := []string{
		header,
		fmt.Sprintf("执行：MCP 调用 `task_open(ticket=%q)` 或 CLI 运行 `%s task open %s`（未接入或需查规范见 `%s` 或 %s）。",
			ticket, exe, ticket, AgentDocLocalPath, AgentDocSiteURL),
		"",
	}
	lines = append(lines, template...)
	return strings.Join(lines, "\n")
}
