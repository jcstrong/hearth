package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// `hearth widget`: helpers around one widget page. scaffold prints a
// starting page that passes every lint check; shoot renders it for real.

func newWidgetCmd(cfg *config.Config) *cobra.Command {
	widget := &cobra.Command{
		Use:   "widget",
		Short: "Widget page helpers: scaffold a starting page, shoot a real rendering",
	}
	widget.AddCommand(newWidgetScaffoldCmd(cfg), newWidgetShootCmd(cfg))
	return widget
}

func newWidgetScaffoldCmd(cfg *config.Config) *cobra.Command {
	var size, task, orientation, appID, integration string
	cmd := &cobra.Command{
		Use:   "scaffold [--task widget|preview] [--size <s|m|l|xl>] [--orientation portrait|landscape] [--app <app_id>] [--integration <name>]",
		Short: "Print a starting page that passes every lint check of the size or preview",
		Long: `Print a layout-free widget or preview starting page to stdout: platform
plumbing only — data through the read-only proxy, a「待配置」state for a
missing key, and an empty <main> container. Hearth sets no layout; design the
structure inside <main> to fit the app's real data (task open lists the kit
tokens and optional primitives). Redirect into a file, build the page, and
register it with hearth app widget set. With --app the proxy path is filled in
(the first registered integration, or the one --integration names); without it
the placeholders <app_id> and <integration> stay, and a comment says where to
look them up.

  hearth widget scaffold --size m --app weather > status-m.html
  hearth widget scaffold --task preview --app plex > preview.html`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if task == "" {
				task = service.TaskWidget
			}
			switch task {
			case service.TaskWidget:
				sz := uikit.Size(size)
				if appID == "" {
					_, err := fmt.Fprint(cmd.OutOrStdout(), service.WidgetScaffold(sz, "", ""))
					return err
				}
				if err := requireDB(*cfg); err != nil {
					return err
				}
				return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
					page, err := ui.AgentScaffold(ctx, sz, appID, integration)
					if err != nil {
						return err
					}
					_, err = fmt.Fprint(cmd.OutOrStdout(), page)
					return err
				})
			case service.TaskPreview:
				if appID == "" {
					_, err := fmt.Fprint(cmd.OutOrStdout(), service.PreviewScaffold(orientation, "", ""))
					return err
				}
				if err := requireDB(*cfg); err != nil {
					return err
				}
				return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
					page, err := ui.AgentPreviewScaffold(ctx, orientation, appID, integration)
					if err != nil {
						return err
					}
					_, err = fmt.Fprint(cmd.OutOrStdout(), page)
					return err
				})
			default:
				return herr.New("invalid_argument", fmt.Sprintf("unknown scaffold task %q", task), "use widget or preview")
			}
		},
	}
	cmd.Flags().StringVar(&task, "task", "widget", "target kind: widget or preview")
	cmd.Flags().StringVar(&size, "size", "m", "card size: s, m, l or xl (for --task widget)")
	cmd.Flags().StringVar(&orientation, "orientation", "", "preview orientation: portrait or landscape (for --task preview)")
	cmd.Flags().StringVar(&appID, "app", "", "fill the proxy path for this app (its first integration, unless --integration names one)")
	cmd.Flags().StringVar(&integration, "integration", "", "which registered integration to fill in")
	return cmd
}
