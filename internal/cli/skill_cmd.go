package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/skills"
)

func newSkillCmd(cfg *config.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "skill",
		Short: "Print the Hearth Agent Skill (SKILL.md) with current host info",
		Long: `Print the canonical Hearth Agent Skill (SKILL.md) to stdout and append
the current host's connection details (hostname, LAN/Tailscale URL, binary
path, and MCP commands) so you can paste or pipe it to an AI coding agent.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var info service.AgentConnectInfo
			if _, err := os.Stat(cfg.DBPath()); err == nil {
				svc, st, err := openServices(cmd.Context(), *cfg)
				if err != nil {
					return err
				}
				defer func() { _ = st.Close() }()
				info, err = svc.UI.AgentConnect(cmd.Context())
				if err != nil {
					return err
				}
			} else {
				exe := resolveSelfExe()
				info = service.AgentConnectOffline(cfg.Listen, exe, discover.System{}.LANIPv4, func() string {
					h, _ := os.Hostname()
					return h
				})
			}

			var b strings.Builder
			b.WriteString(strings.TrimRight(skills.HearthSkillMD, "\n"))
			b.WriteString("\n\n## 当前宿主机信息\n")
			b.WriteString("- 宿主机：" + info.DisplayName + "（" + info.Hostname + "）\n")
			if info.LanURL != "" {
				b.WriteString("- 局域网地址：" + info.LanURL + "\n")
			}
			if info.RemoteURL != "" {
				b.WriteString("- 远程 HTTPS 地址（Tailscale）：" + info.RemoteURL + "\n")
			}
			b.WriteString("- Hearth 二进制路径：" + info.Exe + "\n")
			b.WriteString("- 本机 MCP 启动命令（stdio，名称 `hearth`）：`" + info.MCPCommandLocal + "`\n")
			b.WriteString("- 跨机 SSH MCP 启动命令（stdio，名称 `hearth`；`~/.ssh/config` 里的别名是 `hearth` 时照用，别名不同就把它换成探测通的那个）：`" + info.MCPCommandSSH + "`\n")
			_, err := fmt.Fprint(cmd.OutOrStdout(), b.String())
			return err
		},
	}
}

func resolveSelfExe() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "hearth"
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil && real != "" {
		return real
	}
	return exe
}
