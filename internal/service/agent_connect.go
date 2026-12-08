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
		"1. 优先确认是否已挂载 Hearth MCP（`mcp__hearth__*` 工具存在）或就在这台宿主机本机运行（可执行 `" + exe + "`）。",
		"2. 若你在我的个人电脑（非宿主机）上，先静默探测已有 `~/.ssh/config`（优先 `Host hearth` 别名）或 Tailscale SSH：`ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true`。已通则把这次用过的别名或 `user@host` 当作 `<target>`，直接执行第 4 步，不要打扰我。",
		"3. 若 SSH 尚未免密打通，**严格红线：严禁在对话中索要服务器密码或执行明文密码登录**：",
		"   - 若还不知道目标地址，只向我询问 `<user>@<host>`；",
		"   - 检查 `~/.ssh/id_ed25519.pub`，没有就运行 `ssh-keygen -t ed25519 -N \"\" -f ~/.ssh/id_ed25519`；",
		"   - 在 `~/.ssh/config` 自动追加 `Host hearth` 块（`HostName`、`User`、`IdentityFile ~/.ssh/id_ed25519`；此后 `<target>` 就是 `hearth`）；",
		"   - 只给我唯一一行命令让我在自己终端敲一次：`ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>`；",
		"   - 等我回复「好了」后，自动复测 `ssh -o BatchMode=yes hearth true`。",
		"4. 连接打通后，优先把 Hearth 挂成 MCP 方便后续对话直接调用：",
		"   - 本机：`" + mcpLocal + "`",
		"   - 跨机 SSH：`claude mcp add hearth -- ssh <target> " + exe + " mcp`",
		"   完成后调用一次 `app_list`（或 `" + exe + " app list`）确认接入成功并向我汇报。",
	}, "\n")

	connectPrompt := strings.Join([]string{
		"请帮我把你连接到我的 Hearth（个人主屏与应用底座），以后我让你做个人网页、小工具或仪表盘时，都直接托管到这台 Hearth 上。",
		"",
		hostBlock,
		"",
		"请按以下顺序自动完成接入与自检：",
		sshSelfHeal,
	}, "\n")

	publishPrompt := strings.Join([]string{
		"【Hearth 任务】在我的 Hearth 上构建并发布一个自建应用（支持把零散 API、本机 CLI/脚本或想法做成网页应用与主屏卡片）。",
		"",
		hostBlock,
		"",
		"接入方式（先选通一种）：",
		sshSelfHeal,
		"",
		"构建与发布规范：",
		"- 静态站点用 `app_publish`（`static_path`）或 `" + exe + " app publish --static <dir> --name \"<Name>\"`；带后端的服务只监听 `127.0.0.1:<port>` 并用 `app_publish` / `hearth app publish --port <port>` 发布。",
		"- 完整建档：发布或完善应用时，一并填齐 `description`、`workdir`、`service_unit`（若有 systemd 单元）、`icon` 及全部 `integrations`（支持 `api` / `cli` / `local` 三类数据来源，便于后续在 Hearth 中直接查看成分并跨会话维护）。",
		"- 预览地址 `preview_url` 统一填 `local_url`（`http://127.0.0.1:<port>/`），禁止写死 `lan_url` 或 `remote_url`（Hearth 会按局域网 HTTP / Tailscale HTTPS 自动重写）；若使用 `--no-expose`，改用 `widget_set --as-preview` 制作同源预览页。",
		"- 顺手给新应用配一个伴生主屏组件（优先 `source=template` 的 `metric`/`list`/`status`，需要自定义视觉时走 `task_open → widget_scaffold → widget_set → widget_shoot → task_check`）。",
		"- 通知直觉与有状态提醒范式：若应用带**有效期/续期、阈值巡检或慢任务**，主动用具体默认方案提议一次是否接入 Hearth 通知（纯计算/静态工具勿打扰）；严禁用浏览器 `localStorage` 存跨端提醒状态，统一做成本宿主机 `127.0.0.1` 轻量单文件服务（共享本地状态文件 + `/api/hearth/summary` + 同进程 Ticker），严禁在客户端电脑建定时任务；发信优先走宿主机 `hearth notify send --app <id> --dedupe-key <key>`，传相对 `url`（如 `/?renew=1`），并在 `notify_note` 写清触发规则。",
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
