package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/i18n"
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
			loc := cliLocale(cmd)
			ctx := cliCtx(cmd)
			var info service.AgentConnectInfo
			if _, err := os.Stat(cfg.DBPath()); err == nil {
				svc, st, err := openServices(ctx, *cfg)
				if err != nil {
					return err
				}
				defer func() { _ = st.Close() }()
				info, err = svc.UI.AgentConnect(ctx)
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
			if loc == i18n.LocaleEN {
				b.WriteString(strings.TrimRight(skills.HearthSkillMDEn, "\n"))
			} else {
				b.WriteString(strings.TrimRight(skills.HearthSkillMD, "\n"))
			}
			b.WriteString("\n\n" + i18n.T(loc, "cli.skill.hostHeader") + "\n")
			b.WriteString(i18n.T(loc, "cli.skill.hostLine", info.DisplayName, info.Hostname) + "\n")
			if info.LanURL != "" {
				b.WriteString(i18n.T(loc, "cli.skill.lanLine", info.LanURL) + "\n")
			}
			if info.RemoteURL != "" {
				b.WriteString(i18n.T(loc, "cli.skill.remoteLine", info.RemoteURL) + "\n")
			}
			b.WriteString(i18n.T(loc, "cli.skill.exeLine", info.Exe) + "\n")
			b.WriteString(i18n.T(loc, "cli.skill.mcpLocalLine", info.MCPCommandLocal) + "\n")
			b.WriteString(i18n.T(loc, "cli.skill.mcpSSHLine", info.MCPCommandSSH) + "\n")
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
