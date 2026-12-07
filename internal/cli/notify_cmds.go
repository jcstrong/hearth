package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
)

func newNotifyCmd(cfg *config.Config) *cobra.Command {
	cmd := &cobra.Command{Use: "notify", Short: "Send notifications and read their history"}
	cmd.AddCommand(newNotifySendCmd(cfg), newNotifyListCmd(cfg))
	return cmd
}

func newNotifySendCmd(cfg *config.Config) *cobra.Command {
	var appID string
	var req service.NotifyRequest
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "send",
		Short: "Send a notification on behalf of an app",
		Long: `Send a notification through Hearth. Quiet hours, history and the click-through
link (the app's tailnet address) are handled for you; never call Bark directly.`,
		Example: `  hearth notify send --app jingjingzheng --title "进京证明天到期" --body "请续办" --level timeSensitive`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			req.Ingress = "cli"
			res, err := sendNotifyViaServeOrDirect(cmd.Context(), svc, appID, req)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			w := cmd.OutOrStdout()
			switch {
			case res.Deduplicated:
				fmt.Fprintf(w, "deduplicated #%d (already sent within window)\n", res.ID)
				return nil
			case res.NoOutlet:
				fmt.Fprintf(w, "recorded #%d level=%s (no push device configured)\n", res.ID, res.Level)
				return nil
			}
			fmt.Fprintf(w, "sent #%d level=%s", res.ID, res.Level)
			if res.DNDApplied {
				fmt.Fprintf(w, " (quiet hours lowered it from %s)", res.RequestedLevel)
			}
			fmt.Fprintln(w)
			for _, d := range res.Deliveries {
				fmt.Fprintf(w, "  %s: %s\n", d.Device, d.Status)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&appID, "app", "", "id of the app sending (required)")
	f.StringVar(&req.Title, "title", "", "notification title")
	f.StringVar(&req.Body, "body", "", "notification body")
	f.StringVar(&req.Level, "level", "", "passive, active (default), timeSensitive or critical")
	f.StringVar(&req.URL, "url", "", "link opened on tap (default: the app's tailnet address; relative paths like /?renew=1 are supported)")
	f.StringVar(&req.Group, "group", "", "grouping label (default: the app id)")
	f.StringVar(&req.DedupeKey, "dedupe-key", "", "optional idempotency key to avoid duplicate alerts within the window")
	f.IntVar(&req.DedupeWindow, "dedupe-window", 0, "dedupe window in seconds (default 86400)")
	f.BoolVar(&asJSON, "json", false, "output JSON")
	_ = cmd.MarkFlagRequired("app")
	return cmd
}

var localNotifyClient = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &http.Transport{Proxy: nil},
}

// sendNotifyViaServeOrDirect prefers forwarding to the running hearth serve
// process over loopback when the app has a notify key, so rate limits and the
// Web Push proxy cache are shared in-process. Falls back to direct SendForApp
// if hearth serve is not reachable or the app has no notify key.
func sendNotifyViaServeOrDirect(ctx context.Context, svc *service.Services, appID string, req service.NotifyRequest) (*service.NotifyResult, error) {
	app, err := svc.Apps.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	if app.NotifyKey != "" {
		base := svc.UI.LoopbackBase(ctx)
		if body, merr := json.Marshal(req); merr == nil {
			httpReq, rerr := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/notify", bytes.NewReader(body))
			if rerr == nil {
				httpReq.Header.Set("Authorization", "Bearer "+app.NotifyKey)
				httpReq.Header.Set("Content-Type", "application/json")
				if resp, derr := localNotifyClient.Do(httpReq); derr == nil {
					defer func() { _ = resp.Body.Close() }()
					raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
					if resp.StatusCode == http.StatusOK {
						var res service.NotifyResult
						if json.Unmarshal(raw, &res) == nil {
							return &res, nil
						}
					}
					var errWrap struct {
						Error *herr.Error `json:"error"`
					}
					if json.Unmarshal(raw, &errWrap) == nil && errWrap.Error != nil && errWrap.Error.Code != "" {
						return nil, errWrap.Error
					}
				}
			}
		}
	}
	return svc.Notify.SendForApp(ctx, appID, req)
}

func newNotifyListCmd(cfg *config.Config) *cobra.Command {
	var appID string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Show recent notifications and whether they were delivered",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			list, err := svc.Notify.List(cmd.Context(), appID, limit)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"notifications": list})
			}
			if len(list) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "no notifications")
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tTIME\tAPP\tLEVEL\tTITLE\tDELIVERY")
			for _, n := range list {
				lvl := n.Level
				if n.DNDApplied {
					lvl += "*"
				}
				var ds []string
				for _, d := range n.Deliveries {
					ds = append(ds, d.Device+":"+d.Status)
				}
				fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", n.ID, time.Unix(n.CreatedAt, 0).Format("01-02 15:04"), n.AppID, lvl, n.Title, strings.Join(ds, ","))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "* lowered to passive by quiet hours")
			return err
		},
	}
	cmd.Flags().StringVar(&appID, "app", "", "only this app")
	cmd.Flags().IntVar(&limit, "limit", 20, "how many to show (max 200)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newBarkCmd(cfg *config.Config) *cobra.Command {
	cmd := &cobra.Command{Use: "bark", Short: "Manage Bark devices and find scripts that bypass Hearth"}
	cmd.AddCommand(newBarkAddCmd(cfg), newBarkListCmd(cfg), newBarkRemoveCmd(cfg), newBarkTestCmd(cfg), newBarkScanCmd(cfg))
	return cmd
}

func newBarkAddCmd(cfg *config.Config) *cobra.Command {
	var name, key, server string
	var keyStdin, asJSON bool
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add or replace a Bark device",
		Long: `Add a Bark device. The key is the part after api.day.app/ in the URL shown by
the Bark app. Prefer --key-stdin so the key stays out of shell history and the
process list. Hearth stores it in its data directory and only ever shows the
first four characters afterwards.`,
		Example: `  echo -n "$BARK_KEY" | hearth bark add --name iphone --key-stdin
  echo -n "$BARK_KEY" | hearth bark add --name iphone --key-stdin --server http://192.168.1.20:8080`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if keyStdin {
				line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
				if err != nil && err != io.EOF {
					return herr.Wrap(err, "invalid_argument", "could not read the key from stdin", "")
				}
				key = strings.TrimSpace(line)
			}
			if key == "" {
				return herr.New("invalid_argument", "no key given", "pipe it in: echo -n <key> | hearth bark add --name iphone --key-stdin")
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			di, err := svc.Notify.AddDevice(cmd.Context(), name, key, server)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), di)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "added %s (%s, key %s***)\nrun `hearth bark test` to check it\n", di.Name, di.Server, di.KeyHint)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "device name, e.g. iphone (required)")
	f.StringVar(&key, "key", "", "Bark device key (visible in the process list; prefer --key-stdin)")
	f.BoolVar(&keyStdin, "key-stdin", false, "read the key from stdin")
	f.StringVar(&server, "server", "", "Bark server URL (default https://api.day.app; a self-hosted bark-server or bark-hub also works)")
	f.BoolVar(&asJSON, "json", false, "output JSON")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func newBarkListCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List Bark devices (keys are never shown)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			devs, err := svc.Notify.ListDevices(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"devices": devs})
			}
			if len(devs) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "no Bark devices")
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tSERVER\tKEY")
			for _, d := range devs {
				fmt.Fprintf(tw, "%s\t%s\t%s***\n", d.Name, d.Server, d.KeyHint)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newBarkRemoveCmd(cfg *config.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a Bark device",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			if err := svc.Notify.RemoveDevice(cmd.Context(), args[0]); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "removed %s\n", args[0])
			return err
		},
	}
}

// newBarkTestCmd sends a test push to one Bark device, or to every one when
// no device is named.
func newBarkTestCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "test [device]",
		Short: "Send a test push to one Bark device, or to every one (ignores quiet hours, not recorded)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			res := []service.DeliveryResult(nil)
			if len(args) == 1 {
				one, err := svc.Notify.TestDevice(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				res = []service.DeliveryResult{one}
			} else if res, err = svc.Notify.TestDevices(cmd.Context()); err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"deliveries": res})
			}
			failed := false
			for _, r := range res {
				if r.Status == "ok" {
					fmt.Fprintf(cmd.OutOrStdout(), "%s: ok\n", r.Device)
				} else {
					failed = true
					fmt.Fprintf(cmd.OutOrStdout(), "%s: FAILED (%s)\n", r.Device, r.Error)
				}
			}
			if failed {
				return herr.New("delivery_failed", "at least one device did not accept the test push", "check the server URL and key; keys are the part after api.day.app/")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newBarkScanCmd(cfg *config.Config) *cobra.Command {
	var paths []string
	var asJSON, last bool
	cmd := &cobra.Command{
		Use:   "scan",
		Short: "Find scripts that call Bark directly (read-only, secrets redacted)",
		Long: `Search the directories you name for scripts that send Bark pushes without going
through Hearth. Nothing is scanned unless you pass --path. The scan never follows
symlinks and never prints a key: at most its first four characters.

Hearth cannot intercept those calls; it can only list them so you can switch
them to 'hearth notify send' or to the app's notify key.`,
		Example: `  hearth bark scan --path ~/bin --path ~/scripts
  hearth bark scan --last        # show the stored results of earlier scans`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			var res *service.ScanResult
			if last {
				refs, err := svc.Notify.BarkRefs(cmd.Context())
				if err != nil {
					return err
				}
				res = &service.ScanResult{Refs: refs}
			} else {
				home, _ := os.UserHomeDir()
				for i, p := range paths {
					if strings.HasPrefix(p, "~/") && home != "" {
						paths[i] = home + p[1:]
					}
				}
				if res, err = svc.Notify.ScanBark(cmd.Context(), paths); err != nil {
					return err
				}
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			w := cmd.OutOrStdout()
			if len(res.Refs) == 0 {
				fmt.Fprintf(w, "no direct Bark calls found (scanned %d files, skipped %d)\n", res.FilesScanned, res.FilesSkipped)
				return nil
			}
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "LOCATION\tKIND\tKEY\tSNIPPET")
			for _, r := range res.Refs {
				hint := r.KeyHint
				if hint != "" {
					hint += "***"
				}
				fmt.Fprintf(tw, "%s:%d\t%s\t%s\t%s\n", r.File, r.Line, r.Kind, hint, r.Snippet)
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			_, err = fmt.Fprintf(w, "%d call sites (scanned %d files, skipped %d). Status: discovered; Hearth cannot intercept them.\n", len(res.Refs), res.FilesScanned, res.FilesSkipped)
			return err
		},
	}
	cmd.Flags().StringArrayVar(&paths, "path", nil, "directory or file to scan (repeatable; required unless --last)")
	cmd.Flags().BoolVar(&last, "last", false, "show stored results instead of scanning")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newDNDCmd(cfg *config.Config) *cobra.Command {
	cmd := &cobra.Command{Use: "dnd", Short: "Quiet hours: lower every notification to passive and summarise afterwards"}

	var showJSON bool
	show := &cobra.Command{
		Use: "show", Short: "Show the quiet-hours windows", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			d, err := svc.Notify.GetDND(cmd.Context())
			if err != nil {
				return err
			}
			if showJSON {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			return printDND(cmd.OutOrStdout(), d)
		},
	}
	show.Flags().BoolVar(&showJSON, "json", false, "output JSON")

	var start, end string
	var windows []string
	var setJSON bool
	set := &cobra.Command{
		Use:   "set",
		Short: "Set the quiet-hours windows (local time, may wrap midnight) and turn quiet hours on",
		Long: `Set the quiet-hours windows, one to twelve, and turn quiet hours on.
Each --window is HH:MM-HH:MM; a window may run past midnight, and two may
overlap. --start with --end is the older spelling of one window. The list
given replaces the one that was there.`,
		Example: `  hearth dnd set --start 00:30 --end 07:30
  hearth dnd set --window 00:30-07:30 --window 23:00-06:00`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := service.DND{Enabled: true}
			switch {
			case len(windows) > 0 && (start != "" || end != ""):
				return herr.New("invalid_argument", "pass --window, or --start with --end, not both",
					"hearth dnd set --window 00:30-07:30, or hearth dnd set --start 00:30 --end 07:30")
			case len(windows) > 0:
				for _, w := range windows {
					beg, rest, found := strings.Cut(w, "-")
					if !found || strings.Contains(rest, "-") {
						return herr.New("invalid_argument", "--window wants HH:MM-HH:MM, got "+strconv.Quote(w),
							"e.g. --window 00:30-07:30, or --window 23:00-06:00 for one that runs past midnight")
					}
					d.Windows = append(d.Windows, service.DNDWindow{Start: beg, End: rest})
				}
			case start != "" && end != "":
				d.Windows = []service.DNDWindow{{Start: start, End: end}}
			default:
				return herr.New("invalid_argument", "pass at least one --window, or --start with --end",
					"hearth dnd set --window 00:30-07:30, or hearth dnd set --start 00:30 --end 07:30")
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			saved, err := svc.Notify.SetDND(cmd.Context(), d)
			if err != nil {
				return err
			}
			if setJSON {
				return writeJSON(cmd.OutOrStdout(), saved)
			}
			return printDND(cmd.OutOrStdout(), saved)
		},
	}
	set.Flags().StringArrayVar(&windows, "window", nil, "a window HH:MM-HH:MM (local time, may wrap midnight), repeatable")
	set.Flags().StringVar(&start, "start", "", "HH:MM: the start of the one window (the older spelling, with --end)")
	set.Flags().StringVar(&end, "end", "", "HH:MM: the end of the one window (the older spelling, with --start)")
	set.Flags().BoolVar(&setJSON, "json", false, "output JSON")

	toggle := func(use string, on bool) *cobra.Command {
		return &cobra.Command{
			Use: use, Short: "Turn quiet hours " + use, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				svc, st, err := openServices(cmd.Context(), *cfg)
				if err != nil {
					return err
				}
				defer func() { _ = st.Close() }()
				d, err := svc.Notify.GetDND(cmd.Context())
				if err != nil {
					return err
				}
				d.Enabled = on
				if d, err = svc.Notify.SetDND(cmd.Context(), d); err != nil {
					return err
				}
				return printDND(cmd.OutOrStdout(), d)
			},
		}
	}
	cmd.AddCommand(show, set, toggle("on", true), toggle("off", false))
	return cmd
}

// printDND shows the switch and the windows on one line, the way it did when
// there was only one window; what waits for the summary is a second line.
func printDND(w io.Writer, d service.DND) error {
	state := "off"
	if d.Enabled {
		state = "on"
	}
	list := make([]string, 0, len(d.Windows))
	for _, win := range d.Windows {
		list = append(list, win.Start+"–"+win.End)
	}
	if _, err := fmt.Fprintf(w, "quiet hours: %s, %s (machine local time)\n", state, strings.Join(list, " · ")); err != nil {
		return err
	}
	if d.Silenced > 0 {
		_, err := fmt.Fprintf(w, "%d notifications silenced so far; the summary goes out once the window ends\n", d.Silenced)
		return err
	}
	return nil
}
