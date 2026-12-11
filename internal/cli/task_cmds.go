package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// exitError ends a command whose verdict is already printed: Execute returns
// its code and prints nothing more.
type exitError struct{ code int }

func (e exitError) Error() string { return "" }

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
	task.AddCommand(newTaskCheckCmd(cfg))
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
		Use:   "open <ticket|app_id>",
		Short: "Brief an agent for one task: the app's live facts, the rules, ready-to-run steps",
		Long: `Print the briefing for one task: pass an HT1-... task ticket (which carries
the task, size, instance fingerprint and app_id), or pass <app_id> with
--task / --size (use --task publish without an app_id for new app publishing).
Read-only: nothing is written and no data directory is created.

  hearth task open HT1-WM-JJ1T-D9N7M-Q2J7
  hearth task open weather --task widget --size m
  hearth task open plex --task preview
  hearth task open --task publish`,
		Args: cobra.RangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireDB(*cfg); err != nil {
				return err
			}
			target := ""
			if len(args) > 0 {
				target = args[0]
			}
			if target == "" && task != service.TaskPublish {
				return herr.New("invalid_argument", "app_id or ticket is required",
					"pass an HT1-... ticket, an app_id, or --task publish")
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.AgentTaskOpen(ctx, target, task, uikit.Size(size), "cli")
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
	cmd.Flags().StringVar(&task, "task", "widget", "which task: widget, preview, adapt, publish or icon")
	cmd.Flags().StringVar(&size, "size", "m", "card size: s, m, l or xl (a preview page frames by orientation instead)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newTaskCheckCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "check <app_id|ticket> <name>",
		Short: "Accept a widget: lint, hosted page, key state and measurements, one PASS/FAIL/PENDING line each",
		Long: `Check what one widget needs to pass: its lint, the hosted page answering
on the loopback, the integration key state and what browsers measured. The
last line is the summary; the exit code is 0 without a FAIL line and 1 with
one. A PASS with only「等待密钥」「等待实测」left is still a finished task:
those two are the user's to supply.

  hearth task check weather status-m`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireDB(*cfg); err != nil {
				return err
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.AgentTaskCheck(ctx, args[0], args[1])
				if err != nil {
					return err
				}
				if asJSON {
					if err := writeJSON(cmd.OutOrStdout(), res); err != nil {
						return err
					}
				} else {
					var out strings.Builder
					for _, line := range res.Lines {
						out.WriteString(line.State + " " + line.Text + "\n")
					}
					out.WriteString(res.Summary + "\n")
					if _, err := fmt.Fprint(cmd.OutOrStdout(), out.String()); err != nil {
						return err
					}
				}
				if res.Fail {
					// The verdict is already printed; the exit code is the message.
					return exitError{code: 1}
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}
