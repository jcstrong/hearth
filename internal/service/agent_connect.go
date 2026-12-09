package service

import (
	"context"
	"fmt"
	"strings"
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
	return BuildAgentConnect(host, displayName, exe, lanURL, remoteURL), nil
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
	return BuildAgentConnect(host, host, exe, lanURL, "")
}

// BuildAgentConnect constructs AgentConnectInfo from resolved host metadata.
func BuildAgentConnect(hostname, displayName, exe, lanURL, remoteURL string) AgentConnectInfo {
	if hostname == "" {
		hostname = "unknown"
	}
	if displayName == "" {
		displayName = hostname
	}
	if exe == "" {
		exe = "hearth"
	}
	mcpLocal := fmt.Sprintf("claude mcp add hearth -- %s mcp", exe)
	mcpSSH := fmt.Sprintf("claude mcp add hearth -- ssh hearth %s mcp", exe)
	skillCmd := fmt.Sprintf("%s skill", exe)

	var hostLines []string
	hostLines = append(hostLines, fmt.Sprintf("- 宿主机：%s（%s）", displayName, hostname))
	if lanURL != "" {
		hostLines = append(hostLines, "- 局域网地址："+lanURL)
	}
	if remoteURL != "" {
		hostLines = append(hostLines, "- 远程 HTTPS 地址（Tailscale）："+remoteURL)
	}
	hostLines = append(hostLines, "- Hearth 二进制路径："+exe)
	hostBlock := strings.Join(hostLines, "\n")

	sshSelfHeal := strings.Join([]string{
		"1. 确认本机或已挂载通道：若已存在 `mcp__hearth__*` 工具，或你就在这台宿主机本机运行（可执行 `" + exe + "`），直接跳至第 4 步。",
		"2. 跨机静默探测：若你在我的个人电脑上，先探测已有 `~/.ssh/config`（优先 `Host hearth`）或 Tailscale SSH：`ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true`。接通后将该别名或 `user@host` 作为 `<target>`，直接执行第 4 步。",
		"3. 免密自愈（**严禁在对话中索要服务器密码或明文密码登录**）：",
		"   - 若未知目标地址，仅向我询问 `<user>@<host>`；",
		"   - 检查 `~/.ssh/id_ed25519.pub`，缺失则执行 `ssh-keygen -t ed25519 -N \"\" -f ~/.ssh/id_ed25519`；",
		"   - 在 `~/.ssh/config` 追加 `Host hearth` 配置块（`HostName`、`User`、`IdentityFile ~/.ssh/id_ed25519`，此后 `<target>` 即为 `hearth`）；",
		"   - 只给我唯一一行命令在本地终端执行：`ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>`；",
		"   - 等我确认后，复测 `ssh -o BatchMode=yes hearth true`。",
		"4. 挂载 MCP、持久化 Skill 并自检：",
		"   - 宿主机本机：`" + mcpLocal + "`",
		"   - 跨机 SSH：`claude mcp add hearth -- ssh <target> " + exe + " mcp`",
		"   - 若当前 Agent 支持用户级 Skills 目录（如 `~/.claude/skills/hearth/SKILL.md`、`~/.codex/skills/hearth/SKILL.md` 等），顺手将 `" + exe + " skill`（跨机用 `ssh <target> " + exe + " skill`）输出保存为 `SKILL.md`，确保后续新会话也能自动触发。",
		"   完成后调用一次 `app_list`（或 `" + exe + " app list`）确认接入就绪并向我汇报。",
	}, "\n")

	connectPrompt := strings.Join([]string{
		"【Hearth 接入】连接我的个人主屏与应用运行底座",
		"",
		"请连接到我的 Hearth，后续我让你开发个人微应用、小工具、到期提醒或巡检看板时（即使未提及 Hearth），先主动建议托管到这台主机的 Hearth 并放到主页，经我同意后完成登记与卡片落位。",
		"",
		"宿主机信息：",
		hostBlock,
		"",
		"接入与自检步骤：",
		sshSelfHeal,
	}, "\n")

	publishPrompt := strings.Join([]string{
		"【Hearth 任务】构建并发布一个自建网页应用",
		"",
		"宿主机信息：",
		hostBlock,
		"",
		"一、选通接入通道",
		sshSelfHeal,
		"",
		"二、构建与发布规范",
		"- 协作要求：先简短确认需求和方案再动手，不要联网搜 Hearth 或翻 Hearth 源码。",
		"- 托管方式：静态站点在宿主机生成目录后调用 `app_publish`（`static_path` 须为宿主机绝对路径）或 `" + exe + " app publish --static <宿主机目录> --name \"<名称>\" --agent <agent名>`；带后端服务仅监听 `127.0.0.1:<port>`，配置宿主机 systemd 常驻后调用 `app_publish` 或 `" + exe + " app publish --port <port> --name \"<名称>\" --agent <agent名>` 发布。",
		"- 完整建档：发布时一并填齐 `description`、`workdir`（宿主机绝对路径）、`service_unit`（若有 systemd 单元）、`icon` 及 `integrations`（支持 `api` / `cli` / `local` 三类数据来源）。",
		"- 预览地址：`preview_url` 统一填本机 `local_url`（`http://127.0.0.1:<port>/`），禁止写死 `lan_url` 或 `remote_url`（Hearth 会按局域网 HTTP 与 Tailscale HTTPS 自动重写）；若启用 `--no-expose`，改用 `widget_set --as-preview` 制作同源预览页。",
		"- 伴生卡片：顺手为新应用配一张主屏组件（优先用 `source=template` 的 `metric` / `list` / `status`；需定制排版时严格走 `task_open → widget_scaffold → widget_set → widget_shoot → task_check` 闭环）。",
		"- 通知与有状态提醒：若应用涉及**到期续期、阈值告警或慢任务**，主动用具体默认方案询问一次是否接入 Hearth 通知（纯计算/静态工具免问）；严禁用浏览器 `localStorage` 存跨端提醒状态，统一做成本机 `127.0.0.1` 轻量守护服务（共享本地状态文件 + `/api/hearth/summary` + 同进程定时检查），严禁在客户端电脑建定时任务；发信优先用宿主机 `hearth notify send --app <id> --dedupe-key <key>`，传入相对 `url`（如 `/?renew=1`），并在 `notify_note` 写明触发规则。",
		"",
		"我想做的应用：",
	}, "\n")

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
