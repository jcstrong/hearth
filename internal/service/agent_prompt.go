package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/i18n"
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
	loc := s.locale(ctx)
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
		return iconPromptTextLocale(app, iconSummaryForPromptLocale(def, meta, loc), s.d.SelfExe, inst, loc), nil
	}
	return agentPromptTextLocale(app.ID, app.Name, task, size, s.d.SelfExe, inst, loc), nil
}

// iconSummaryForPrompt summarizes an app's current icon in one human-readable
// phrase without exposing any data URI payload.
func iconSummaryForPrompt(def IconDef, meta IconMeta) string {
	return iconSummaryForPromptLocale(def, meta, i18n.DefaultLocale)
}

func iconSummaryForPromptLocale(def IconDef, meta IconMeta, loc i18n.Locale) string {
	if loc == i18n.LocaleEN {
		var base string
		switch {
		case strings.HasPrefix(def.Src, "lib:"):
			base = "Icon library " + def.Src
		case strings.HasPrefix(def.Src, "builtin:"):
			base = "Built-in " + def.Src
		case meta.Type == "emoji":
			base = "Emoji " + meta.Emoji
		case strings.HasPrefix(def.Src, "data:image/"):
			base = "Uploaded custom image"
		case def.Src != "":
			base = "Image URL " + def.Src
		case meta.Type == "builtin":
			base = "Built-in"
		case meta.Type == "image":
			base = "Auto-detected image"
		default:
			ch := meta.Glyph.Char
			if ch == "" {
				ch = glyphFor("").Char
			}
			base = fmt.Sprintf("Default glyph %q", ch)
		}
		var variants []string
		if def.Dark != "" {
			variants = append(variants, "dark")
		}
		if def.Mono != "" {
			variants = append(variants, "mono")
		}
		if len(variants) > 0 {
			base += " (with " + strings.Join(variants, "/") + " variant)"
		}
		return base
	}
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

func iconPromptText(app App, iconSummary, exe string, inst string) string {
	return iconPromptTextLocale(app, iconSummary, exe, inst, i18n.DefaultLocale)
}

func iconPromptTextLocale(app App, iconSummary, _ string, inst string, loc i18n.Locale) string {
	ticket, err := EncodeTicket(Ticket{
		Task:     TaskIcon,
		Instance: inst,
		AppID:    app.ID,
	})
	if err != nil {
		ticket = app.ID
	}
	if loc == i18n.LocaleEN {
		info := fmt.Sprintf("App info: app_id=%s | Kind=%s | Current icon=%s",
			app.ID, taskKindLabelLocale(appKind(app), loc), iconSummary)
		if desc := truncatePromptDesc(app.Description, 60); desc != "" {
			info += " | Description=" + desc
		}
		return strings.Join([]string{
			fmt.Sprintf("[Hearth Task] %s (Create an app icon for %q). Guide: `%s` or %s",
				ticket, app.Name, AgentDocLocalPath, AgentDocSiteURL),
			info,
			"",
			"Icon preferences (edit or remove lines as needed):",
			"- Style (minimal geometric / brand emblem / flat micro-texture / line icon):",
			"- Primary colors or visual motifs:",
			"- Dark & mono adaptation (provide dark/mono variants by default):",
		}, "\n")
	}
	info := fmt.Sprintf("应用信息：app_id=%s ｜ 类型=%s ｜ 当前图标=%s",
		app.ID, taskKindLabel(appKind(app)), iconSummary)
	if desc := truncatePromptDesc(app.Description, 60); desc != "" {
		info += " ｜ 说明=" + desc
	}
	return strings.Join([]string{
		fmt.Sprintf("【Hearth 任务】%s（为「%s」制作应用图标）。未接入或需查规范见 `%s` 或 %s",
			ticket, app.Name, AgentDocLocalPath, AgentDocSiteURL),
		info,
		"",
		"图标需求（可按需填写或删去）：",
		"- 风格偏好（极简几何 / 品牌徽标 / 扁平微质感 / 线条图标）：",
		"- 主色调或元素联想：",
		"- 暗色与单色适配（默认同步提供暗色/单色变体）：",
	}, "\n")
}

// agentPromptText renders the compact prompt for widget, preview, or adapt.
func agentPromptText(appID, name, task string, size uikit.Size, exe string, inst string) string {
	return agentPromptTextLocale(appID, name, task, size, exe, inst, i18n.DefaultLocale)
}

func agentPromptTextLocale(appID, name, task string, size uikit.Size, _ string, inst string, loc i18n.Locale) string {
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
	if loc == i18n.LocaleEN {
		switch task {
		case TaskWidget:
			header = fmt.Sprintf("[Hearth Task] %s (Create %s widget for %q). Guide: `%s` or %s",
				ticket, strings.ToUpper(string(size)), name, AgentDocLocalPath, AgentDocSiteURL)
			template = []string{
				"Requirements (edit or remove lines as needed):",
				"- Key info to see at a glance:",
				"- Style preference or reference (info only by default; note if layout should match):",
				"- Data source / refresh interval:",
			}
		case TaskPreview:
			header = fmt.Sprintf("[Hearth Task] %s (Create interactive preview page for %q). Guide: `%s` or %s",
				ticket, name, AgentDocLocalPath, AgentDocSiteURL)
			template = []string{
				"Requirements (edit or remove lines as needed):",
				"- Content & read-only interactions (filters / toggles / external links):",
				"- Style & orientation (portrait / landscape):",
			}
		default:
			header = fmt.Sprintf("[Hearth Task] %s (Review or enhance %q). Guide: `%s` or %s",
				ticket, name, AgentDocLocalPath, AgentDocSiteURL)
			template = []string{
				"Requirements (edit or remove lines as needed):",
				"- Widgets / interactive preview / data sources / notifications:",
				"- Key info to show (for widgets):",
				"- Style preference or reference (info only by default; note if layout should match):",
			}
		}
	} else {
		switch task {
		case TaskWidget:
			header = fmt.Sprintf("【Hearth 任务】%s（为「%s」制作 %s 尺寸主屏组件）。未接入或需查规范见 `%s` 或 %s",
				ticket, name, strings.ToUpper(string(size)), AgentDocLocalPath, AgentDocSiteURL)
			template = []string{
				"我的需求（可按需填写或删去）：",
				"- 最想一眼看到的 1 条信息：",
				"- 风格偏好或参照（默认只参考信息，如需沿用版式请注明）：",
				"- 数据来源 / 刷新频率：",
			}
		case TaskPreview:
			header = fmt.Sprintf("【Hearth 任务】%s（为「%s」制作交互预览页）。未接入或需查规范见 `%s` 或 %s",
				ticket, name, AgentDocLocalPath, AgentDocSiteURL)
			template = []string{
				"我的需求（可按需填写或删去）：",
				"- 展示内容与只读交互（筛选 / 切换 / 外链）：",
				"- 风格偏好与画幅（竖向 / 横向）：",
			}
		default:
			header = fmt.Sprintf("【Hearth 任务】%s（评估或完善「%s」）。未接入或需查规范见 `%s` 或 %s",
				ticket, name, AgentDocLocalPath, AgentDocSiteURL)
			template = []string{
				"我的需求（可按需填写或删去）：",
				"- 组件 / 交互预览 / 数据来源 / 通知 的要求：",
				"- 最重要的 1 条信息（做组件时填写）：",
				"- 风格偏好或参照（默认只参考信息，如需沿用版式请注明）：",
			}
		}
	}

	lines := []string{
		header,
		"",
	}
	lines = append(lines, template...)
	return strings.Join(lines, "\n")
}
