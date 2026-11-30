package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Home-screen commands. They only parse flags, call UIService and print; every
// write is attributed to "cli", or to "agent:<name>" with --agent.

// uiFlags are shared by the write commands.
type uiFlags struct {
	agent  string
	dryRun bool
	asJSON bool
}

func (f *uiFlags) addRead(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.asJSON, "json", false, "output JSON")
}

func (f *uiFlags) addWrite(cmd *cobra.Command, withDryRun bool) {
	f.addRead(cmd)
	cmd.Flags().StringVar(&f.agent, "agent", "", "record the change as agent:<name> instead of cli")
	if withDryRun {
		cmd.Flags().BoolVar(&f.dryRun, "dry-run", false, "validate and show what would be written (the plan), without writing")
	}
}

func (f *uiFlags) actor() service.Actor {
	if f.agent != "" {
		return service.AgentActor(f.agent)
	}
	return service.ActorCLI
}

// withUI opens the services, runs fn and closes the store.
func withUI(cmd *cobra.Command, cfg *config.Config, fn func(ctx context.Context, ui *service.UIService) error) error {
	svc, st, err := openServices(cmd.Context(), *cfg)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	return fn(cmd.Context(), svc.UI)
}

// newUIRootCmds returns the top-level commands: ui, layout, theme, palette, change.
func newUIRootCmds(cfg *config.Config) []*cobra.Command {
	return []*cobra.Command{newUICmd(cfg), newLayoutCmd(cfg), newThemeCmd(cfg), newPaletteCmd(cfg), newChangeCmd(cfg)}
}

// newUIAppCmds returns the `hearth app` subcommands that belong to the home screen.
func newUIAppCmds(cfg *config.Config) []*cobra.Command {
	return []*cobra.Command{newAppContextCmd(cfg), newAppAppearanceCmd(cfg)}
}

func newUICmd(cfg *config.Config) *cobra.Command {
	ui := &cobra.Command{Use: "ui", Short: "Home screen information"}
	var f uiFlags
	spec := &cobra.Command{
		Use:   "spec",
		Short: "Print sizes, grids, parameter ranges and palettes the home screen accepts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				sp, err := ui.Spec(ctx)
				if err != nil {
					return err
				}
				return writeJSON(cmd.OutOrStdout(), sp) // the spec is structured data; JSON is the readable form
			})
		},
	}
	f.addRead(spec)
	ui.AddCommand(spec)
	return ui
}

func newAppContextCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var prompt bool
	cmd := &cobra.Command{
		Use:   "context <id>",
		Short: "Show an app's home-screen context (positions, prompt for an agent)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				c, err := ui.AppContext(ctx, args[0])
				if err != nil {
					return err
				}
				if prompt {
					_, err = fmt.Fprintln(cmd.OutOrStdout(), strings.TrimRight(c.Prompt, "\n"))
					return err
				}
				if f.asJSON {
					return writeJSON(cmd.OutOrStdout(), c)
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), strings.TrimRight(c.Prompt, "\n"))
				return err
			})
		},
	}
	f.addRead(cmd)
	cmd.Flags().BoolVar(&prompt, "prompt", false, "print only the prompt text")
	return cmd
}

func newAppAppearanceCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var name, icon, dark, mono, glyph string
	cmd := &cobra.Command{
		Use:   "appearance <id>",
		Short: "Change an app's display name or icon on the home screen",
		Long: `Change how an app looks on the home screen. Applies immediately and records a
change that can be reverted. Icons are only stored, never fetched. An empty
value (--icon "") clears that field.`,
		Example: `  hearth app appearance demo --name "演示" --icon https://example.com/logo.svg --agent claude-code`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fl := cmd.Flags()
			var patch service.AppearancePatch
			if fl.Changed("name") {
				patch.Name = &name
			}
			ip := service.IconPatch{}
			touched := false
			for _, e := range []struct {
				flag string
				val  *string
				dst  **string
			}{{"icon", &icon, &ip.Src}, {"icon-dark", &dark, &ip.Dark}, {"icon-mono", &mono, &ip.Mono}, {"glyph", &glyph, &ip.Glyph}} {
				if fl.Changed(e.flag) {
					*e.dst = e.val
					touched = true
				}
			}
			if touched {
				patch.Icon = &ip
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.SetAppearance(ctx, f.actor(), args[0], patch, f.dryRun)
				if err != nil {
					return err
				}
				return printWrite(cmd.OutOrStdout(), res, f.asJSON, func(w io.Writer) {
					fmt.Fprintf(w, "%s: %s\n", res.Result.ID, res.Result.Name)
				})
			})
		},
	}
	f.addWrite(cmd, true)
	fl := cmd.Flags()
	fl.StringVar(&name, "name", "", "display name (1–40 characters)")
	fl.StringVar(&icon, "icon", "", "icon: image URL, data:image/ URI or one emoji")
	fl.StringVar(&dark, "icon-dark", "", "image for dark mode")
	fl.StringVar(&mono, "icon-mono", "", "single-colour image for the mono icon style")
	fl.StringVar(&glyph, "glyph", "", "single character shown when there is no image")
	return cmd
}

// printWrite prints a WriteResult: JSON, or a status line plus detail.
func printWrite[T any](w io.Writer, res service.WriteResult[T], asJSON bool, detail func(io.Writer)) error {
	if asJSON {
		return writeJSON(w, res)
	}
	line := res.Status
	if res.ChangeID != "" {
		line += "  change_id=" + res.ChangeID
	}
	fmt.Fprintln(w, line)
	for _, warn := range res.Warnings {
		fmt.Fprintln(w, "warning: "+warn)
	}
	if detail != nil {
		detail(w)
	}
	return nil
}

// ---- layout ----

func newLayoutCmd(cfg *config.Config) *cobra.Command {
	l := &cobra.Command{Use: "layout", Short: "Read and edit the home screen layouts"}
	l.AddCommand(newLayoutGetCmd(cfg), newLayoutPlaceCmd(cfg), newLayoutRemoveCmd(cfg), newLayoutRestoreCmd(cfg),
		newLayoutSpacerCmd(cfg), newLayoutArrangeCmd(cfg), newLayoutCopyCmd(cfg))
	return l
}

func printLayout(w io.Writer, l service.Layout) {
	fmt.Fprintf(w, "%s  version %d  (%s, %d cols)\n", l.ID, l.Version, l.Flow, l.Grid.Cols)
	pos := map[string]uikit.Placement{}
	for _, p := range l.Placements {
		pos[p.Key] = p
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "#\tKEY\tSIZE\tAT")
	for i, it := range l.Items {
		p := pos[it.Key]
		fmt.Fprintf(tw, "%d\t%s\t%s\t%d,%d\n", i, it.Key, it.Size, p.X, p.Y)
	}
	_ = tw.Flush()
	if len(l.Hidden) > 0 {
		fmt.Fprintf(w, "hidden: %s\n", strings.Join(l.Hidden, ", "))
	}
}

func layoutDetail(res service.WriteResult[service.Layout]) func(io.Writer) {
	return func(w io.Writer) { printLayout(w, res.Result) }
}

func newLayoutGetCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:   "get [layout_id]",
		Short: "Show a layout (default desktop-horizontal)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := service.LayoutDesktopHorizontal
			if len(args) == 1 {
				id = service.LayoutID(args[0])
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				l, err := ui.Layout(ctx, id)
				if err != nil {
					return err
				}
				if f.asJSON {
					return writeJSON(cmd.OutOrStdout(), l)
				}
				printLayout(cmd.OutOrStdout(), l)
				return nil
			})
		},
	}
	f.addRead(cmd)
	return cmd
}

// layoutWriteCmd builds a layout write command around a function that fills the op.
func layoutWriteCmd(cfg *config.Config, use, short string, args cobra.PositionalArgs,
	setup func(cmd *cobra.Command), build func(cmd *cobra.Command, args []string) (service.LayoutOp, error)) *cobra.Command {
	var f uiFlags
	layout := string(service.LayoutDesktopHorizontal)
	cmd := &cobra.Command{
		Use: use, Short: short, Args: args,
		RunE: func(cmd *cobra.Command, args []string) error {
			op, err := build(cmd, args)
			if err != nil {
				return err
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.LayoutOp(ctx, f.actor(), service.LayoutID(layout), op, f.dryRun)
				if err != nil {
					return err
				}
				return printWrite(cmd.OutOrStdout(), res, f.asJSON, layoutDetail(res))
			})
		},
	}
	f.addWrite(cmd, true)
	cmd.Flags().StringVar(&layout, "layout", layout, "desktop-horizontal, desktop-vertical, phone-vertical or phone-horizontal")
	if setup != nil {
		setup(cmd)
	}
	return cmd
}

func newLayoutPlaceCmd(cfg *config.Config) *cobra.Command {
	var size, before, after, at string
	var index int
	return layoutWriteCmd(cfg, "place <app_id>", "Add an app to a layout or move it (position: --index | --before | --after | --at)", cobra.ExactArgs(1),
		func(cmd *cobra.Command) {
			f := cmd.Flags()
			f.StringVar(&size, "size", "", "icon, s, m, l or xl")
			f.IntVar(&index, "index", 0, "0-based position in the list without this app")
			f.StringVar(&before, "before", "", "place before this app id or item key")
			f.StringVar(&after, "after", "", "place after this app id or item key")
			f.StringVar(&at, "at", "", "grid cell x,y to drop onto")
		},
		func(cmd *cobra.Command, args []string) (service.LayoutOp, error) {
			op := service.LayoutOp{Op: "place", AppID: args[0], Size: uikit.Size(size), Before: before, After: after}
			if cmd.Flags().Changed("index") {
				op.Index = &index
			}
			if at != "" {
				xs, ys, ok := strings.Cut(at, ",")
				x, errX := strconv.Atoi(strings.TrimSpace(xs))
				y, errY := strconv.Atoi(strings.TrimSpace(ys))
				if !ok || errX != nil || errY != nil {
					return op, herr.New("invalid_position", "--at is not x,y", "example: --at 4,2")
				}
				op.At = &[2]int{x, y}
			}
			return op, nil
		})
}

func newLayoutRemoveCmd(cfg *config.Config) *cobra.Command {
	return layoutWriteCmd(cfg, "remove <app_id|key>", "Hide an app from a layout (spacers are deleted)", cobra.ExactArgs(1), nil,
		func(_ *cobra.Command, args []string) (service.LayoutOp, error) {
			if strings.Contains(args[0], ":") {
				return service.LayoutOp{Op: "remove", Key: args[0]}, nil
			}
			return service.LayoutOp{Op: "remove", AppID: args[0]}, nil
		})
}

func newLayoutRestoreCmd(cfg *config.Config) *cobra.Command {
	var index int
	return layoutWriteCmd(cfg, "restore <app_id>", "Bring a hidden app back", cobra.ExactArgs(1),
		func(cmd *cobra.Command) { cmd.Flags().IntVar(&index, "index", 0, "0-based position") },
		func(cmd *cobra.Command, args []string) (service.LayoutOp, error) {
			op := service.LayoutOp{Op: "restore", AppID: args[0]}
			if cmd.Flags().Changed("index") {
				op.Index = &index
			}
			return op, nil
		})
}

func newLayoutSpacerCmd(cfg *config.Config) *cobra.Command {
	var size string
	var index int
	return layoutWriteCmd(cfg, "spacer", "Insert an empty block (icon or s)", cobra.NoArgs,
		func(cmd *cobra.Command) {
			cmd.Flags().StringVar(&size, "size", "icon", "icon or s")
			cmd.Flags().IntVar(&index, "index", 0, "0-based position (default: end)")
		},
		func(cmd *cobra.Command, _ []string) (service.LayoutOp, error) {
			op := service.LayoutOp{Op: "add_spacer", Size: uikit.Size(size)}
			if cmd.Flags().Changed("index") {
				op.Index = &index
			}
			return op, nil
		})
}

func newLayoutArrangeCmd(cfg *config.Config) *cobra.Command {
	return layoutWriteCmd(cfg, "arrange <widgets_first|by_name>", "Reorder a layout", cobra.ExactArgs(1), nil,
		func(_ *cobra.Command, args []string) (service.LayoutOp, error) {
			return service.LayoutOp{Op: "arrange", Mode: args[0]}, nil
		})
}

func newLayoutCopyCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:   "copy <from> <to>",
		Short: "Copy one layout's order onto another (xl becomes l on the phone)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				op := service.LayoutOp{Op: "copy_from", From: service.LayoutID(args[0])}
				res, err := ui.LayoutOp(ctx, f.actor(), service.LayoutID(args[1]), op, f.dryRun)
				if err != nil {
					return err
				}
				return printWrite(cmd.OutOrStdout(), res, f.asJSON, layoutDetail(res))
			})
		},
	}
	f.addWrite(cmd, true)
	return cmd
}

// ---- theme ----

func newThemeCmd(cfg *config.Config) *cobra.Command {
	t := &cobra.Command{Use: "theme", Short: "Read and change the home screen theme"}
	t.AddCommand(newThemeGetCmd(cfg), newThemeSetCmd(cfg))
	return t
}

func printThemeParams(w io.Writer, th service.Theme) {
	p := th.Params
	fmt.Fprintf(w, "version %d\nscheme=%s neutral=%s card=%s radius=%d gap=%d icons=%s mode=%s flow=%s\n",
		th.Version, p.Scheme, p.Neutral, p.Card, p.Radius, p.Gap, p.Icons, p.Mode, p.Flow)
}

func newThemeGetCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Show the theme parameters (with --json also the generated tokens and palettes)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				th, err := ui.Theme(ctx)
				if err != nil {
					return err
				}
				if f.asJSON {
					return writeJSON(cmd.OutOrStdout(), th)
				}
				printThemeParams(cmd.OutOrStdout(), th)
				return nil
			})
		},
	}
	f.addRead(cmd)
	return cmd
}

func newThemeSetCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var scheme, neutral, card, icons, mode, flow string
	var radius, gap int
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Change theme parameters; applies immediately and can be reverted",
		Long: `Change theme parameters. Ranges: radius 8–32, gap 8–24; run "hearth ui spec"
for the rest. Agents (--agent) may change scheme, neutral, card, radius, gap and
mode only; icons and flow are for the user.`,
		Example: `  hearth theme set --scheme celadon --card outline --agent claude-code`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			fl := cmd.Flags()
			var p service.ThemePatch
			for _, e := range []struct {
				flag string
				val  *string
				dst  **string
			}{{"scheme", &scheme, &p.Scheme}, {"neutral", &neutral, &p.Neutral}, {"card", &card, &p.Card},
				{"icons", &icons, &p.Icons}, {"mode", &mode, &p.Mode}, {"flow", &flow, &p.Flow}} {
				if fl.Changed(e.flag) {
					*e.dst = e.val
				}
			}
			if fl.Changed("radius") {
				p.Radius = &radius
			}
			if fl.Changed("gap") {
				p.Gap = &gap
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.SetTheme(ctx, f.actor(), p, f.dryRun)
				if err != nil {
					return err
				}
				return printWrite(cmd.OutOrStdout(), res, f.asJSON, func(w io.Writer) { printThemeParams(w, res.Result) })
			})
		},
	}
	f.addWrite(cmd, true)
	fl := cmd.Flags()
	fl.StringVar(&scheme, "scheme", "", "palette id of the accent colour (ink, celadon, ...)")
	fl.StringVar(&neutral, "neutral", "", `neutral palette id, or "auto"`)
	fl.StringVar(&card, "card", "", "raised, outline or tonal")
	fl.IntVar(&radius, "radius", 0, "corner radius, 8–32")
	fl.IntVar(&gap, "gap", 0, "gap between blocks, 8–24")
	fl.StringVar(&icons, "icons", "", "color or mono (user only)")
	fl.StringVar(&mode, "mode", "", "light, dark, night or system")
	fl.StringVar(&flow, "flow", "", "horizontal or vertical (user only)")
	return cmd
}

// ---- palette ----

func newPaletteCmd(cfg *config.Config) *cobra.Command {
	p := &cobra.Command{Use: "palette", Short: "Manage custom palettes"}
	p.AddCommand(newPaletteUpsertCmd(cfg), newPaletteRemoveCmd(cfg))
	return p
}

func newPaletteUpsertCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var file string
	cmd := &cobra.Command{
		Use:   "upsert -f <file.json>",
		Short: "Create or update a custom palette from a JSON file (- for stdin)",
		Long: `The file holds {"id","name","kind":"scheme|neutral","neutral":{"hue","chroma"},
"accent":{"hue","chroma","chroma_dark","light_l","dark_l"}}. "accent" is only for
schemes. Colours are validated for range, sRGB gamut and contrast; errors carry a fix_hint.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var r io.Reader = cmd.InOrStdin()
			if file != "-" {
				fh, err := os.Open(file)
				if err != nil {
					return herr.Wrap(err, "invalid_argument", "cannot open "+file, "pass -f with a readable JSON file, or - for stdin")
				}
				defer fh.Close()
				r = fh
			}
			var p uikit.Palette
			dec := json.NewDecoder(io.LimitReader(r, 64<<10))
			if err := dec.Decode(&p); err != nil {
				return herr.Wrap(err, "invalid_argument", "palette file is not valid JSON", "see `hearth palette upsert --help` for the shape")
			}
			p.Builtin = false
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.UpsertPalette(ctx, f.actor(), p, f.dryRun)
				if err != nil {
					return err
				}
				return printWrite(cmd.OutOrStdout(), res, f.asJSON, func(w io.Writer) {
					fmt.Fprintf(w, "%s (%s)\n", res.Result.ID, res.Result.Name)
				})
			})
		},
	}
	f.addWrite(cmd, true)
	cmd.Flags().StringVarP(&file, "file", "f", "", "palette JSON file, or - for stdin (required)")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func newPaletteRemoveCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:   "remove <id>",
		Short: "Delete a custom palette that no theme uses",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.RemovePalette(ctx, f.actor(), args[0])
				if err != nil {
					return err
				}
				return printWrite(cmd.OutOrStdout(), res, f.asJSON, nil)
			})
		},
	}
	f.addWrite(cmd, false)
	return cmd
}

// ---- change ----

func newChangeCmd(cfg *config.Config) *cobra.Command {
	c := &cobra.Command{Use: "change", Short: "Home screen change log"}
	c.AddCommand(newChangeListCmd(cfg), newChangeRevertCmd(cfg))
	return c
}

func newChangeListCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var limit int
	var target string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List recent changes, newest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				list, err := ui.Changes(ctx, service.ChangeQuery{Limit: limit, Target: target})
				if err != nil {
					return err
				}
				if f.asJSON {
					return writeJSON(cmd.OutOrStdout(), map[string]any{"changes": list})
				}
				if len(list) == 0 {
					_, err := fmt.Fprintln(cmd.OutOrStdout(), "no changes")
					return err
				}
				tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "ID\tACTOR\tTARGET\tSUMMARY")
				for _, c := range list {
					sum := c.Summary
					if c.RevertedBy != "" {
						sum += " (reverted)"
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.ID, c.Actor, c.Target, sum)
				}
				return tw.Flush()
			})
		},
	}
	f.addRead(cmd)
	cmd.Flags().IntVar(&limit, "limit", 0, "how many to show (default 50, max 500)")
	cmd.Flags().StringVar(&target, "target", "", "only this target: layout:<id>, theme, palette:<id> or app:<id>")
	return cmd
}

func newChangeRevertCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var cascade bool
	cmd := &cobra.Command{
		Use:   "revert <change_id>",
		Short: "Undo a change; reverting the revert redoes it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				res, err := ui.Revert(ctx, f.actor(), args[0], cascade)
				if err != nil {
					return err
				}
				return printWrite(cmd.OutOrStdout(), res, f.asJSON, func(w io.Writer) {
					fmt.Fprintf(w, "%s %s\n", res.Result.ID, res.Result.Summary)
				})
			})
		},
	}
	f.addWrite(cmd, false)
	cmd.Flags().BoolVar(&cascade, "cascade", false, "also undo the later changes to the same target")
	return cmd
}
