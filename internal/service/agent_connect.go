package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/jcstrong/hearth/internal/i18n"
)

// AgentConnectInfo is the server-rendered connection payload returned by
// GET /api/agent/connect and reused by `hearth skill`.
type AgentConnectInfo struct {
	Hostname        string `json:"hostname"`
	DisplayName     string `json:"display_name"`
	Exe             string `json:"exe"`
	LanURL          string `json:"lan_url,omitempty"`
	RemoteURL       string `json:"remote_url,omitempty"`
	MCPCommandLocal string `json:"mcp_command_local"`
	MCPCommandSSH   string `json:"mcp_command_ssh"`
	SkillCommand    string `json:"skill_command"`
	ConnectPrompt   string `json:"connect_prompt"`
	PublishPrompt   string `json:"publish_prompt"`
}

// AgentConnect resolves host facts and renders the connect/publish prompts
// and MCP commands for this Hearth instance.
func (s *UIService) AgentConnect(ctx context.Context) (AgentConnectInfo, error) {
	host := strings.TrimSpace(s.d.hostname())
	if host == "" {
		host = "unknown"
	}
	displayName := host
	if info, err := s.SystemInfo(ctx); err == nil {
		if info.Hostname != "" {
			host = info.Hostname
		}
		if info.DisplayName != "" {
			displayName = info.DisplayName
		}
	}
	exe := strings.TrimSpace(s.d.SelfExe)
	if exe == "" {
		exe = "hearth"
	}
	a := s.d.addresses(ctx)
	lanURL := strings.TrimRight(a.Base(), "/") + "/"
	var remoteURL string
	if s.d.Store != nil {
		remoteURL = RemoteSelfURL(ctx, s.d.Store)
	}
	inst := TicketInstanceCode(s.instanceSeed(ctx))
	return BuildAgentConnectWithInstanceLocale(host, displayName, exe, lanURL, remoteURL, inst, s.locale(ctx)), nil
}

// AgentConnectOffline renders AgentConnectInfo without opening a database,
// used by `hearth skill` when no hearth.db exists yet.
func AgentConnectOffline(listen, exe string, lanIPv4, hostname func() string) AgentConnectInfo {
	host := ""
	if hostname != nil {
		host = strings.TrimSpace(hostname())
	}
	if host == "" {
		host = "unknown"
	}
	exe = strings.TrimSpace(exe)
	if exe == "" {
		exe = "hearth"
	}
	a := AddressesOf(listen, lanIPv4, hostname)
	lanURL := strings.TrimRight(a.Base(), "/") + "/"
	return BuildAgentConnectWithInstance(host, host, exe, lanURL, "", TicketInstanceCode(host))
}

// BuildAgentConnect constructs AgentConnectInfo from resolved host metadata,
// deriving the instance code from hostname.
func BuildAgentConnect(hostname, displayName, exe, lanURL, remoteURL string) AgentConnectInfo {
	return BuildAgentConnectWithInstance(hostname, displayName, exe, lanURL, remoteURL, TicketInstanceCode(hostname))
}

// BuildAgentConnectWithInstance constructs AgentConnectInfo using an explicit
// 4-character Crockford Base32 instance code (default locale).
func BuildAgentConnectWithInstance(hostname, displayName, exe, lanURL, remoteURL, inst string) AgentConnectInfo {
	return BuildAgentConnectWithInstanceLocale(hostname, displayName, exe, lanURL, remoteURL, inst, i18n.DefaultLocale)
}

// BuildAgentConnectWithInstanceLocale constructs AgentConnectInfo using an explicit
// 4-character Crockford Base32 instance code and locale.
func BuildAgentConnectWithInstanceLocale(hostname, displayName, exe, lanURL, remoteURL, inst string, loc i18n.Locale) AgentConnectInfo {
	if hostname == "" {
		hostname = "unknown"
	}
	if displayName == "" {
		displayName = hostname
	}
	if exe == "" {
		exe = "hearth"
	}
	inst = normalizeCrockford(inst)
	if !isValidCrockford4(inst) {
		inst = TicketInstanceCode(hostname)
	}
	mcpLocal := fmt.Sprintf("%s mcp", exe)
	mcpSSH := fmt.Sprintf("ssh hearth %s mcp", exe)
	skillCmd := fmt.Sprintf("%s skill", exe)

	ticket, err := EncodeTicket(Ticket{Task: TaskPublish, Instance: inst})
	if err != nil {
		ticket = "publish"
	}

	var connectPrompt, publishPrompt string
	if loc == i18n.LocaleEN {
		addrLine := "- Host URL: " + lanURL
		if remoteURL != "" {
			addrLine += " | Remote: " + remoteURL
		}
		connectPrompt = strings.Join([]string{
			fmt.Sprintf("[Hearth Connect] Connect to my Hearth (%s / %s)", displayName, hostname),
			addrLine,
			"- Binary path: " + exe,
			fmt.Sprintf("- Guide: local `%s` or %s", AgentDocLocalPath, AgentDocSiteURL),
			"",
			"Follow the guide above to set up passwordless access (use SSH key self-healing across hosts; never ask for passwords), attach Hearth MCP, and persist the Skill. Once ready, call `app_list` to confirm.",
		}, "\n")

		hostSummary := fmt.Sprintf("Host: %s (%s) | URL: %s", displayName, hostname, lanURL)
		if remoteURL != "" {
			hostSummary += " | Remote: " + remoteURL
		}
		publishPrompt = strings.Join([]string{
			fmt.Sprintf("[Hearth Task] %s (Create and publish a web app). Guide: `%s` or %s", ticket, AgentDocLocalPath, AgentDocSiteURL),
			hostSummary,
			"",
			"App requirements (edit or remove lines as needed):",
			"- Name & purpose:",
			"- Core features:",
			"- Style & home widgets (S/M/L/XL cards if needed):",
			"- Data source (API / CLI / local file, or leave blank):",
			"- Mobile notifications (trigger conditions, or leave blank):",
		}, "\n")
	} else {
		addrLine := "- 宿主机地址：" + lanURL
		if remoteURL != "" {
			addrLine += " ｜ 远程：" + remoteURL
		}
		connectPrompt = strings.Join([]string{
			fmt.Sprintf("【Hearth 接入】连接我的 Hearth（%s / %s）", displayName, hostname),
			addrLine,
			"- 二进制路径：" + exe,
			fmt.Sprintf("- 接入规范：本地 `%s` 或 %s", AgentDocLocalPath, AgentDocSiteURL),
			"",
			"请按上述文档完成免密连接（跨机走 SSH 免密自愈，严禁索要密码）、挂载 Hearth MCP 并持久化 Skill，完成后调用 `app_list` 向我确认就绪。",
		}, "\n")

		hostSummary := fmt.Sprintf("宿主机：%s（%s）｜ 地址：%s", displayName, hostname, lanURL)
		if remoteURL != "" {
			hostSummary += " ｜ 远程：" + remoteURL
		}
		publishPrompt = strings.Join([]string{
			fmt.Sprintf("【Hearth 任务】%s（新建并发布网页应用）。未接入或需查规范见 `%s` 或 %s", ticket, AgentDocLocalPath, AgentDocSiteURL),
			hostSummary,
			"",
			"我想做的应用（可按需填写或删去）：",
			"- 名称与用途：",
			"- 核心功能：",
			"- 界面样式与主屏卡片（风格、是否要 S/M/L/XL 卡片）：",
			"- 数据来源（API / CLI / 本地文件，无则留空）：",
			"- 是否需要手机提醒（触发条件，不需要可留空）：",
		}, "\n")
	}

	return AgentConnectInfo{
		Hostname:        hostname,
		DisplayName:     displayName,
		Exe:             exe,
		LanURL:          lanURL,
		RemoteURL:       remoteURL,
		MCPCommandLocal: mcpLocal,
		MCPCommandSSH:   mcpSSH,
		SkillCommand:    skillCmd,
		ConnectPrompt:   connectPrompt,
		PublishPrompt:   publishPrompt,
	}
}
