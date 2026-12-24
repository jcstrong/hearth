package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/service"
)

// Thin CLI wrapper around service.UIService.WidgetShoot.

const shootBudget = service.ShootBudget

type shootShot = service.WidgetShootShot
type shootResult = service.WidgetShootResult

var (
	shootHarnessHTML = service.ShootHarnessHTML
	parseShootReport = service.ParseShootReport
	findShootChrome  = service.FindShootChrome
	shootChromeEnv   = service.ShootChromeEnv
	startShootServer = service.StartShootServer
)

type shootOptions struct {
	AppID   string
	Name    string
	Size    string
	Mode    string
	OutDir  string
	File    string
	Preview bool
	WaitMS  int
}

func newWidgetShootCmd(cfg *config.Config) *cobra.Command {
	var size, mode, outDir, filePath string
	var asJSON, preview bool
	var waitMS int
	cmd := &cobra.Command{
		Use:   "shoot <app_id> <name>",
		Short: "Render a widget page in this machine's Chrome: screenshot and measured overflow, stored as the real-browser report",
		Long: `Render one widget page the way a browser on this machine sees it. For
every mode (light, dark or both) a headless Chrome loads the hosted page in
a frame of its logical canvas, kit.js measures overflow and emptiness, the
numbers go back through the service as the widget's report (so hearth task
check sees the measurement), and a screenshot lands in --out.

Pass --file ./draft.html to render and lint a local candidate file without
registering it or creating a change record.

Found no Chrome/Chromium? The command prints PENDING and exits 0: ask the
user to open the home screen once instead. Needs hearth serve running.

  hearth widget shoot weather status-m --size m --mode both
  hearth widget shoot weather status-m --size m --file ./status-m.html`,
		Args: cobra.RangeArgs(0, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if filePath == "" && len(args) != 2 {
				return herr.New("invalid_argument", "requires <app_id> <name> unless --file is set", "pass <app_id> <name> or --file <path>")
			}
			var appID, name string
			if len(args) >= 1 {
				appID = args[0]
			}
			if len(args) >= 2 {
				name = args[1]
			}
			if err := requireDB(*cfg); err != nil {
				return err
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := runShootWith(ctx, ui, shootOptions{
					AppID:   appID,
					Name:    name,
					Size:    size,
					Mode:    mode,
					OutDir:  outDir,
					File:    filePath,
					Preview: preview,
					WaitMS:  waitMS,
				})
				if err != nil {
					return err
				}
				loc := cliLocale(cmd)
				if !asJSON {
					for _, f := range res.LintFindings {
						fmt.Fprintln(cmd.OutOrStdout(), i18n.T(loc, "cli.shoot.warnLint", f.Code, f.File, f.Line, f.Message, f.FixHint))
					}
					for _, shot := range res.Shots {
						fmt.Fprintln(cmd.OutOrStdout(), shootLine(shot))
					}
				}
				if res.Status == "pending_browser" {
					if asJSON {
						return writeJSON(cmd.OutOrStdout(), res)
					}
					_, perr := fmt.Fprintln(cmd.OutOrStdout(), i18n.T(loc, "cli.shoot.pendingChrome"))
					return perr
				}
				if asJSON {
					if err := writeJSON(cmd.OutOrStdout(), res); err != nil {
						return err
					}
				}
				if res.Status == "fail" || !res.Pass {
					return exitError{code: 1}
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&size, "size", "m", "card size: s, m, l or xl (a preview-only page renders 420x712)")
	cmd.Flags().StringVar(&mode, "mode", "both", "which theme modes to render: light, dark or both")
	cmd.Flags().StringVar(&outDir, "out", "hearth-shots", "directory the screenshots go to")
	cmd.Flags().StringVar(&filePath, "file", "", "render and lint a local HTML file without registering it")
	cmd.Flags().BoolVar(&preview, "preview", false, "with --file: render as a preview page (420x712, scrollbars allowed)")
	cmd.Flags().IntVar(&waitMS, "wait-ms", 6000, "virtual-time budget in ms for page load")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func shootLine(s shootShot) string {
	switch {
	case !s.Measured:
		return "FAIL " + s.Mode + ": " + s.Note + " → " + s.PNG
	case s.Pass:
		return fmt.Sprintf("PASS %s: overflow_x=%d overflow_y=%d empty=%t → %s", s.Mode, s.OverflowX, s.OverflowY, s.Empty, s.PNG)
	case s.RuntimeError != "":
		return fmt.Sprintf("FAIL %s: overflow_x=%d overflow_y=%d empty=%t runtime_error=%q → %s", s.Mode, s.OverflowX, s.OverflowY, s.Empty, s.RuntimeError, s.PNG)
	default:
		return fmt.Sprintf("FAIL %s: overflow_x=%d overflow_y=%d empty=%t → %s", s.Mode, s.OverflowX, s.OverflowY, s.Empty, s.PNG)
	}
}

func runShoot(ctx context.Context, ui *service.UIService, appID, name, size, mode, outDir string) (*shootResult, error) {
	return runShootWith(ctx, ui, shootOptions{
		AppID:  appID,
		Name:   name,
		Size:   size,
		Mode:   mode,
		OutDir: outDir,
	})
}

func runShootWith(ctx context.Context, ui *service.UIService, opt shootOptions) (*shootResult, error) {
	if opt.OutDir == "" {
		opt.OutDir = "hearth-shots"
	}
	if opt.Size == "" {
		opt.Size = "m"
	}
	return ui.WidgetShoot(ctx, service.WidgetShootOptions{
		AppID:   opt.AppID,
		Name:    opt.Name,
		Size:    opt.Size,
		Mode:    opt.Mode,
		OutDir:  opt.OutDir,
		File:    opt.File,
		Preview: opt.Preview,
		WaitMS:  opt.WaitMS,
	})
}
