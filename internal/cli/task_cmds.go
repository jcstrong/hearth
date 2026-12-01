package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Agent task commands: `hearth task open` briefs one widget/preview/adapt
// task, `hearth task check` accepts the result. Both are reads: no write
// transaction, and a data directory without a database stays unopened —
// opening the store would create one, and the briefing would silently be the
// facts of an empty database instead of an error.

func newTaskCmd(cfg *config.Config) *cobra.Command {
	task := &cobra.Command{
		Use:   "task",
		Short: "Agent task entry: open briefs a task, check accepts the result",
	}
	task.AddCommand(newTaskOpenCmd(cfg))
	return task
}

// requireDB refuses to run against a data directory that holds no hearth.db.
func requireDB(cfg config.Config) error {
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		return herr.New("not_found", "no hearth data in "+cfg.DataDir,
			"pass the --data-dir the running hearth serve uses")
	}
	return nil
}

func newTaskOpenCmd(cfg *config.Config) *cobra.Command {
	var task, size string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "open <app_id>",
		Short: "Brief an agent for one task: the app's live facts, the rules, ready-to-run steps",
		Long: `Print the briefing for one widget task on one app: what the app looks
like right now (components, integrations and their key state, preview), the
data-channel rules, and the steps of this task as commands that can be pasted
and run. Read-only: nothing is written and no data directory is created.

  hearth task open weather --task widget --size m
  hearth task open plex --task preview`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireDB(*cfg); err != nil {
				return err
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.AgentTaskOpen(ctx, args[0], task, uikit.Size(size), "cli")
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd.OutOrStdout(), res)
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), res.Text)
				return err
			})
		},
	}
	cmd.Flags().StringVar(&task, "task", "widget", "which task: widget, preview or adapt")
	cmd.Flags().StringVar(&size, "size", "m", "card size: s, m, l or xl (a preview page frames by orientation instead)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}
