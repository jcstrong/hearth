// Package cli defines the hearth command line. Commands only parse input and
// print output; all logic lives in the service layer.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/api"
	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/icons"
	"github.com/jcstrong/hearth/internal/lanproxy"
	"github.com/jcstrong/hearth/internal/mcpserver"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/static"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
	"github.com/jcstrong/hearth/internal/version"
)

// Execute runs the CLI against the real process streams and returns the exit code.
func Execute() int {
	cmd := NewRootCmd(os.Stdout, os.Stderr)
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		var ex exitError
		if errors.As(err, &ex) {
			return ex.code // the command printed its verdict; the code is the message
		}
		printError(os.Stderr, err)
		return 1
	}
	return 0
}

// NewRootCmd builds the command tree. Flags default to HEARTH_* environment
// values, so precedence is flag > environment > built-in default.
func NewRootCmd(out, errOut io.Writer) *cobra.Command {
	home, _ := os.UserHomeDir()
	cfg := config.Resolve(os.Getenv, home)

	root := &cobra.Command{
		Use:           "hearth",
		Short:         "Hearth: the home screen for your always-on machine",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(out)
	root.SetErr(errOut)
	var lang string
	root.PersistentFlags().StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "directory holding hearth.db (env HEARTH_DATA_DIR)")
	root.PersistentFlags().StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "debug, info, warn or error (env HEARTH_LOG_LEVEL)")
	root.PersistentFlags().StringVar(&lang, "lang", "", "CLI output language: zh-CN or en (env HEARTH_LANG)")
	// Every command that looks at Tailscale takes it: serve's reconcile, app expose and unexpose.
	root.PersistentFlags().StringVar(&cfg.TailscaleSocket, "tailscale-socket", cfg.TailscaleSocket,
		"where tailscaled's LocalAPI socket is (default /var/run/tailscale/tailscaled.sock) (env HEARTH_TAILSCALE_SOCKET)")
	root.AddCommand(newVersionCmd(), newServeCmd(&cfg), newAppCmd(&cfg), newAgentDocsCmd(&cfg), newSkillCmd(&cfg), newMCPCmd(&cfg), newNotifyCmd(&cfg), newBarkCmd(&cfg), newDNDCmd(&cfg))
	root.AddCommand(newTaskCmd(&cfg), newWidgetCmd(&cfg))
	root.AddCommand(newV1RootCmds(&cfg)...)
	root.AddCommand(newServiceCmd(&cfg, newSysdBackend(), realSysdEnv()))
	for _, c := range newUIRootCmds(&cfg) {
		if c.Name() == "layout" {
			replaceLayoutPlace(c, &cfg) // layout place supports --new
		}
		root.AddCommand(c)
	}
	notify := findSubCommand(root, "notify")
	notify.AddCommand(newNotifyRecentCmd(&cfg), newNotifySeenCmd(&cfg))
	return root
}

// findSubCommand returns the direct subcommand with the given name.
func findSubCommand(parent *cobra.Command, name string) *cobra.Command {
	for _, c := range parent.Commands() {
		if c.Name() == name {
			return c
		}
	}
	return parent
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "hearth %s (commit %s, %s)\n", version.Version, version.Commit, version.GoVersion())
		},
	}
}

// openServices opens the store for a one-shot command or MCP session. Unless
// HEARTH_LISTEN was set explicitly, Hearth's own listen address comes from what
// `hearth serve` recorded when it started (or from the installed unit), so that
// self-embed checks and discovery know the running server's port.
func openServices(ctx context.Context, cfg config.Config) (*service.Services, *store.Store, error) {
	return openServicesWith(ctx, cfg, false)
}

func openServicesWith(ctx context.Context, cfg config.Config, forServe bool) (*service.Services, *store.Store, error) {
	if err := cfg.ValidateTailscaleSocket(); err != nil {
		return nil, nil, err
	}
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return nil, nil, herr.Wrap(err, "store_open_failed", "cannot open database in "+cfg.DataDir, "check that the directory exists and is writable by the current user")
	}
	sysd := newSysdBackend()
	listen := cfg.Listen
	if !forServe && os.Getenv("HEARTH_LISTEN") == "" {
		if v, ok, err := st.GetSetting(ctx, service.SettingServerListen); err == nil && ok && v != "" {
			listen = v
		} else if _, text, exists, err := sysd.ReadUnit(); err == nil && exists {
			if v := service.UnitEnv(text)["HEARTH_LISTEN"]; v != "" {
				listen = v
			}
		}
	}
	deps := service.Deps{
		Store:      st,
		NotifyBase: "http://" + listen,
		DataDir:    cfg.DataDir, // static packages install under <DataDir>/static
		SelfListen: listen,      // discovery, diagnostics and self-embed checks exclude Hearth's own port
		Tailnet:    tailscale.NewClient(cfg.TailscaleSocket),
	}
	deps.Icons = icons.New(st, cfg.DataDir) // B8 icon pipeline; cache under {data_dir}/icons
	deps.Sysd = sysd                        // the two diagnostics checks about the systemd user service
	deps.Push = &outlet.WebPush{DiscoverProxies: outlet.DiscoverLocalProxies}
	deps.DiscoverProxies = outlet.DiscoverLocalProxies
	return service.New(deps), st, nil
}

func newServeCmd(cfg *config.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the Hearth server",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return runServe(cmd, *cfg) },
	}
	cmd.Flags().StringVar(&cfg.Listen, "listen", cfg.Listen,
		"listen address host:port; 0.0.0.0:7700 also lets the LAN in (has no login: keep it off the public internet) (env HEARTH_LISTEN)")
	return cmd
}

func runServe(cmd *cobra.Command, cfg config.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: cfg.SlogLevel()}))

	svc, st, err := openServicesWith(ctx, cfg, true)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	// The official apps are part of the binary: the store holds them from the
	// first start on. A store that cannot take them is a problem to hear
	// about, not one to stop the server for.
	if err := svc.Apps.EnsureBuiltinApps(ctx); err != nil {
		logger.Error("the official apps could not be registered", "err", err.Error())
	}
	// The machine is read every five seconds for their data endpoints; the
	// first frame is taken now, so it is there by the time anyone asks.
	go svc.HostMetrics.Run(ctx)

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return herr.Wrap(err, "listen_failed", "cannot listen on "+cfg.Listen, "is another hearth already running? try --listen 127.0.0.1:7701")
	}
	// Record where this machine reaches the server. Publish hints and the
	// agent docs read it back, so a serve started with another --listen is
	// still described correctly by every later command.
	if err := st.SetSetting(ctx, service.SettingServerListen, ln.Addr().String()); err != nil {
		return herr.Wrap(err, "store_error", "could not record the listen address "+ln.Addr().String(), "check that the data directory is writable")
	}
	if id, ok, err := st.GetSetting(ctx, service.SettingInstanceID); err == nil && (!ok || strings.TrimSpace(id) == "") {
		if err := st.SetSetting(ctx, service.SettingInstanceID, service.NewInstanceID()); err != nil {
			logger.Warn("could not record instance id", "err", err)
		}
	}
	if _, err := service.SyncLocalDocs(cfg.DataDir); err != nil {
		logger.Warn("could not sync local agent docs", "err", err)
	}
	if !config.LoopbackOnly(ln.Addr().String()) {
		// Worth saying every time: Hearth has no login, and from here on
		// every access port is as open as this one.
		logger.Warn("listening beyond loopback: Hearth is reachable from the LAN, keep it off the public internet",
			"addr", ln.Addr().String())
	}
	// The watcher turns writes made by other processes (hearth mcp, the CLI)
	// into SSE events for open home screens.
	bus := service.NewEventBus()
	go func() {
		if err := service.NewWatcher(st, bus, 0).Run(ctx); err != nil {
			logger.Warn("ui watcher stopped", "err", err)
		}
	}()
	// The snapshotter keeps an automatic snapshot of the home screen once it
	// has stopped changing, for every write the watcher announces.
	go func() {
		if err := service.NewSnapshotter(svc.UI, 0, 0).Run(ctx); err != nil {
			logger.Warn("snapshotter stopped", "err", err)
		}
	}()
	// The puller keeps the data of template widgets cached: each is fetched
	// at once and again after every refresh period of its own.
	go func() {
		if err := service.NewWidgetDataPuller(svc.UI, 0).Run(ctx); err != nil {
			logger.Warn("widget data puller stopped", "err", err)
		}
	}()
	// Web Push deliveries that no push service took are tried again here,
	// every 30 seconds, so that a restart carries on where the last one stopped.
	go func() {
		if err := service.NewPushRetry(svc.Notify, 0).Run(ctx, bus); err != nil {
			logger.Warn("push retry stopped", "err", err)
		}
	}()
	// Background loops: static hosting and the LAN access ports reconcile
	// on apps.changed and every 5s; health checks start after 15s and run
	// every minute; discovery scans once after 10s and then every 6 hours,
	// and sooner when the listening ports change; the tailnet entries are
	// reconciled 3s after start, on apps.changed and every minute. The data of
	// template widgets is fetched at once, on apps.changed, when a card asks,
	// and every 15s for whatever its refresh period made due.
	kick, lanKick, netKick := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	go func() {
		for ev := range bus.Subscribe(ctx) {
			if ev.Type != service.EventAppsChanged {
				continue
			}
			// One loop reads each channel, so each gets its own; a pending
			// kick is enough, every loop re-reads everything.
			for _, c := range []chan struct{}{kick, lanKick, netKick} {
				select {
				case c <- struct{}{}:
				default:
				}
			}
			// A widget declared or changed since is fetched for without
			// waiting for the puller's next look.
			svc.UI.RequestWidgetData("", "")
		}
	}()
	go static.NewManager(svc.Apps.StaticSites, logger).Run(ctx, kick, 5*time.Second)
	go lanproxy.NewManager(svc.Apps.LanTargets, ln.Addr().String(), logger).Run(ctx, lanKick, 5*time.Second)
	go svc.NewHealthChecker(15*time.Second, time.Minute).Run(ctx)
	go svc.Discovery.RunScheduler(ctx, 10*time.Second, 6*time.Hour, time.Minute)
	go svc.NewReconciler(3*time.Second, time.Minute).Run(ctx, netKick)
	srv := &http.Server{
		Handler:           api.NewHandlerWith(svc, logger, api.Options{Events: bus}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	// Once quiet hours end, summarise what they silenced.
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				sent, err := svc.Notify.RunDigest(ctx)
				if err != nil {
					logger.Warn("quiet-hours summary failed", "err", err)
				} else if sent {
					logger.Info("quiet-hours summary sent")
				}
			}
		}
	}()
	logger.Info("hearth started", "addr", ln.Addr().String(), "data_dir", cfg.DataDir, "version", version.Version)

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return herr.Wrap(err, "serve_failed", "http server stopped unexpectedly", "re-run with --log-level debug")
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return herr.Wrap(err, "shutdown_failed", "graceful shutdown timed out", "")
	}
	return nil
}

func newAppCmd(cfg *config.Config) *cobra.Command {
	app := &cobra.Command{Use: "app", Short: "Manage apps"}
	app.AddCommand(newAppListCmd(cfg), newAppPublishCmd(cfg), newAppUnpublishCmd(cfg))
	app.AddCommand(newV1AppCmds(cfg)...)
	app.AddCommand(newUIAppCmds(cfg)...)
	return app
}

func newAppListCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List apps",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			apps, err := svc.Apps.List(cmd.Context())
			if err != nil {
				return err
			}
			return printApps(cmd.OutOrStdout(), apps, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newAppPublishCmd(cfg *config.Config) *cobra.Command {
	var req service.PublishRequest
	var asJSON bool
	var agent string
	var widgetFlags, integrationFlags, integrationKeyFlags, integrationKeyEnvFlags []string
	cmd := &cobra.Command{
		Use:   "publish",
		Short: "Register a local web app: reachable on the LAN, and on the tailnet when Tailscale is set up",
		Long: `Register a web app that listens on 127.0.0.1:<port>. Hearth gives it an access
port of its own (8500-8599) that forwards to the app and prints the LAN URL
plus a notify key. With Tailscale set up it also adds a tailscale serve entry
and prints the tailnet URL; without Tailscale the app is on the LAN all the same.

The app MUST bind 127.0.0.1 (not 0.0.0.0). Run this once after the app is up.

A page without a server (an .html file, a folder or a .zip) is hosted by
Hearth itself: pass --static <path> instead of --port.`,
		Example: `  hearth app publish --name "进京证管家" --id jingjingzheng --port 5111 --agent openclaw
  hearth app publish --name demo --port 5199 --dry-run
  hearth app publish --name "家庭日报" --id daily --static ./site --widget today:m,l`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if agent != "" {
				if err := service.ValidateActor(service.AgentActor(agent)); err != nil {
					return err
				}
				if req.Owner != "" && req.Owner != agent {
					return herr.New("invalid_argument", "--agent and --owner name different creators",
						"pass only one of them; --owner is the older spelling of --agent")
				}
				req.Owner = agent
			}
			if req.StaticPath == "" && req.Port == 0 {
				return herr.New("invalid_argument", "--port is required unless --static is given",
					"pass --port <local port>, or --static <path> for a page Hearth hosts for you")
			}
			ws, err := parseWidgetFlags(widgetFlags)
			if err != nil {
				return err
			}
			req.Widgets = ws
			igs, err := parseIntegrationFlags(integrationFlags)
			if err != nil {
				return err
			}
			igs, err = applyIntegrationKeyFlags(igs, integrationKeyFlags, integrationKeyEnvFlags)
			if err != nil {
				return err
			}
			req.Integrations = igs
			if req.StaticPath != "" {
				// the service layer only accepts absolute paths
				abs, aerr := filepath.Abs(req.StaticPath)
				if aerr != nil {
					return herr.Wrap(aerr, "static_path_invalid", "cannot resolve "+req.StaticPath, "pass a directory, an .html file or a .zip")
				}
				req.StaticPath = abs
			}
			workdir, werr := resolveWorkdir(req.Workdir)
			if werr != nil {
				return werr
			}
			req.Workdir = workdir
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			req.Source = "cli"
			res, err := svc.Apps.Publish(cmd.Context(), req)
			if err != nil {
				return err
			}
			return printPublish(cmd.OutOrStdout(), res, asJSON)
		},
	}
	f := cmd.Flags()
	f.StringVar(&req.Name, "name", "", "display name (required)")
	f.IntVar(&req.Port, "port", 0, "local port the app listens on, bound to 127.0.0.1 (required unless --static)")
	f.StringVar(&req.StaticPath, "static", "", "host this page (directory, .html file or .zip) instead of registering a port")
	f.StringVar(&req.Entry, "entry", "", "static app entry file (default index.html)")
	f.StringArrayVar(&widgetFlags, "widget", nil, "size page declaration <name>:<s,m,l,xl>[:<refresh>], repeatable")
	f.StringArrayVar(&integrationFlags, "integration", nil, integrationFlagHelp)
	f.StringArrayVar(&integrationKeyFlags, "integration-key", nil, "integration API secret as <name>=<secret>, repeatable (write-only)")
	f.StringArrayVar(&integrationKeyEnvFlags, "integration-key-env", nil, "integration API secret from env var as <name>=<ENV_VAR>, repeatable (write-only)")
	f.StringVar(&req.ID, "id", "", "stable id [a-z0-9-]; derived from name when omitted")
	f.StringVar(&req.Icon, "icon", "", "emoji or image URL")
	f.StringVar(&req.Description, "description", "", "one-line description")
	f.StringVar(&req.NotifyNote, "notify-note", "", "human-readable summary of when this app sends notifications (<=120 chars)")
	f.StringVar(&req.ServiceUnit, "service-unit", "", "systemd unit name on this host (e.g. video-dl.service)")
	f.StringVar(&req.Workdir, "workdir", "", "directory holding the app's code on this machine (a relative path is taken from the current directory)")
	f.StringVar(&agent, "agent", "", "who created it: your agent name [a-z0-9._-], recorded as the owner")
	f.StringVar(&req.Owner, "owner", "", "same as --agent, any text; kept for older scripts")
	f.IntVar(&req.RemotePort, "remote-port", 0, "force the tailnet port (default: same as --port, else 8443-8499; never 8500-8599, those are Hearth's LAN access ports)")
	f.BoolVar(&req.NoExpose, "no-expose", false, "never put this app on the tailnet (it stays reachable on the LAN)")
	f.BoolVar(&req.DryRun, "dry-run", false, "validate and show the plan without changing anything")
	f.BoolVar(&asJSON, "json", false, "output JSON")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

// resolveWorkdir is --workdir as the service takes it on `app publish` and
// `app meta`: Hearth stores an absolute path, and the CLI knows where the
// user is, so a relative path is taken from the current directory as --static
// is. ~ is the service's to expand.
func resolveWorkdir(v string) (string, error) {
	if v == "" || filepath.IsAbs(v) || strings.HasPrefix(v, "~") {
		return v, nil
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return "", herr.Wrap(err, "invalid_workdir", "cannot resolve "+v, "pass the directory's absolute path")
	}
	return abs, nil
}

func newAppUnpublishCmd(cfg *config.Config) *cobra.Command {
	var keep, asJSON, dryRun bool
	var agent string
	cmd := &cobra.Command{
		Use:   "unpublish <id>",
		Short: "Remove an app and the tailscale serve entry Hearth created for it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if agent != "" {
				// Accepted so the same --agent works on every write command;
				// a removal leaves no change record to attribute.
				if err := service.ValidateActor(service.AgentActor(agent)); err != nil {
					return err
				}
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			if dryRun {
				plan, err := svc.Apps.PlanUnpublish(cmd.Context(), args[0], keep)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd.OutOrStdout(), plan)
				}
				return printUnpublishPlan(cmd.OutOrStdout(), plan)
			}
			var app service.App
			if keep {
				// M1 behaviour: delete the record, leave tailscale serve alone.
				p, err := svc.Apps.Unpublish(cmd.Context(), args[0], true)
				if err != nil {
					return err
				}
				app = *p
			} else {
				// Applies to every kind, removes Hearth's serve entries and
				// clears the candidate link.
				if app, err = svc.Apps.Delete(cmd.Context(), args[0]); err != nil {
					return err
				}
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"app": app})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "unpublished %s (%s)\n", app.ID, app.Name)
			return err
		},
	}
	cmd.Flags().BoolVar(&keep, "keep-serve", false, "leave the tailscale serve entry in place")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be removed without changing anything")
	cmd.Flags().StringVar(&agent, "agent", "", "who is removing it; accepted so --agent works on every write command")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// printUnpublishPlan shows what an unpublish would do, in the order the real
// run does it.
func printUnpublishPlan(w io.Writer, p *service.UnpublishPlan) error {
	if _, err := fmt.Fprintf(w, "dry run: nothing was changed\nwould remove %s (%s, %s)\n", p.App.ID, p.App.Name, p.Kind); err != nil {
		return err
	}
	for _, e := range p.ServeEntries {
		if _, err := fmt.Fprintf(w, "  tailnet serve entry %s (port %d -> %s)\n", e.URL, e.RemotePort, e.Target); err != nil {
			return err
		}
	}
	if p.KeepServe {
		if _, err := fmt.Fprintln(w, "  keep the tailscale serve entries"); err != nil {
			return err
		}
	}
	if p.ListedAsDeleted {
		if _, err := fmt.Fprintf(w, "  leave it under %s (its discovery candidate stays with it)\n", i18n.T(i18n.DefaultLocale, "cli.unpublish.deleted")); err != nil {
			return err
		}
	}
	if p.DeletesWidgets {
		if _, err := fmt.Fprintln(w, "  delete its widgets"); err != nil {
			return err
		}
	}
	for _, warn := range p.Warnings {
		if _, err := fmt.Fprintln(w, "warning: the real run would stop with "+warn); err != nil {
			return err
		}
	}
	return nil
}

func newMCPCmd(cfg *config.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server over stdio (for agent clients)",
		Long: `Run Hearth's MCP server over stdio. Register it as a stdio MCP server in your
agent client (name: hearth, command: hearth, args: ["mcp"]).

Stdout carries the protocol; logs go to stderr. The server exits when stdin
closes, so a bare one-shot pipe (printf … | hearth mcp) can close stdin before
the response is written; keep it open instead, e.g.
(printf '%s\n' '<request>'; sleep 3) | hearth mcp.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			// Open the database on the first tool call, not at startup, so the
			// MCP handshake is independent of disk speed and migrations.
			var (
				once sync.Once
				svc  *service.Services
				st   *store.Store
				oerr error
			)
			defer func() {
				if st != nil {
					_ = st.Close()
				}
			}()
			return mcpserver.Run(ctx, func(c context.Context) (*service.Services, error) {
				once.Do(func() { svc, st, oerr = openServices(c, *cfg) })
				return svc, oerr
			})
		},
	}
}

func newAgentDocsCmd(cfg *config.Config) *cobra.Command {
	var topic string
	var syncLocal bool
	cmd := &cobra.Command{
		Use:   "agent-docs [--topic <topic>] [--sync]",
		Short: "Print the conventions to paste into AGENTS.md or an agent skill, whole or one topic",
		Long: `Print the agent conventions. Without --topic the whole document comes out;
with --topic one section: publish, notify, layout, widgets, checks, preview,
official, tasks or integrations. An unknown topic returns an error listing valid topics.
With --sync, write the embedded agent.md reference to <data-dir>/docs/agent.md.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if syncLocal {
				path, err := service.SyncLocalDocs(cfg.DataDir)
				if err != nil {
					return herr.Wrap(err, "sync_failed", "cannot sync local agent docs", "check that --data-dir is writable")
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
				return err
			}
			out, err := agentDocsFor(cmd.Context(), *cfg, topic)
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), out)
			return nil
		},
	}
	cmd.Flags().StringVar(&topic, "topic", "", "one section: publish, notify, layout, widgets, checks, preview, official, tasks or integrations")
	cmd.Flags().BoolVar(&syncLocal, "sync", false, "write the embedded agent.md reference to <data-dir>/docs/agent.md")
	return cmd
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// appLine is one app of `app list --json`: the record plus the declarations
// the record hides on the wire, so what was registered can be read back.
type appLine struct {
	service.App
	Widgets      []string              `json:"widgets"`      // "<name>:<sizes>[:<refresh>]", the --widget syntax
	Integrations []service.Integration `json:"integrations"` // APIs the app reads; never keys
}

// widgetSummaries renders an app's widget declarations in the --widget flag
// syntax ("today:m,l:600"), so what is printed can be pasted back into a
// command.
func widgetSummaries(raw string) []string {
	out := []string{}
	var ws []service.WidgetDecl
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &ws); err != nil {
			return out
		}
	}
	for _, w := range ws {
		sizes := make([]string, 0, len(w.Sizes))
		for _, sz := range w.Sizes {
			sizes = append(sizes, string(sz))
		}
		s := w.Name + ":" + strings.Join(sizes, ",")
		if w.Refresh != 0 {
			s += ":" + strconv.Itoa(w.Refresh)
		}
		out = append(out, s)
	}
	return out
}

// integrationsOf decodes an app's stored integration list; none stored and
// corrupted text both give an empty list.
func integrationsOf(raw string) []service.Integration {
	out := []service.Integration{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func printApps(w io.Writer, apps []service.App, asJSON bool) error {
	if asJSON {
		lines := make([]appLine, 0, len(apps))
		for _, a := range apps {
			lines = append(lines, appLine{App: a, Widgets: widgetSummaries(a.Widgets), Integrations: integrationsOf(a.Integrations)})
		}
		return writeJSON(w, map[string]any{"apps": lines})
	}
	if len(apps) == 0 {
		_, err := fmt.Fprintln(w, "no apps")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tOWNER\tURL\tWIDGETS")
	for _, a := range apps {
		url := a.RemoteURL
		if url == "" {
			url = a.LocalURL
		}
		widgets := strings.Join(widgetSummaries(a.Widgets), " ")
		if widgets == "" {
			widgets = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", a.ID, a.Name, a.Owner, url, widgets)
	}
	return tw.Flush()
}

// publishView is `app publish --json`: the result plus the widgets and
// integrations that were registered, which the app record itself hides.
type publishView struct {
	*service.PublishResult
	Widgets      []string              `json:"widgets"`
	Integrations []service.Integration `json:"integrations"`
}

func printPublish(w io.Writer, res *service.PublishResult, asJSON bool) error {
	widgets, igs := widgetSummaries(res.App.Widgets), integrationsOf(res.App.Integrations)
	if asJSON {
		return writeJSON(w, publishView{res, widgets, igs})
	}
	if res.DryRun {
		fmt.Fprintln(w, "dry run: nothing was changed")
	} else {
		fmt.Fprintf(w, "published %s (%s)\n", res.App.ID, res.App.Name)
	}
	fmt.Fprintf(w, "local_url:  %s\n", res.App.LocalURL)
	if res.LanURL != "" {
		fmt.Fprintf(w, "lan_url:    %s\n", res.LanURL)
	}
	if res.App.RemoteURL != "" {
		fmt.Fprintf(w, "remote_url: %s\n", res.App.RemoteURL)
	}
	if res.Plan != "" {
		fmt.Fprintf(w, "plan:       %s\n", res.Plan)
	}
	if len(widgets) > 0 {
		fmt.Fprintf(w, "widgets:    %s\n", strings.Join(widgets, " "))
	}
	for _, x := range igs {
		line := "integration: " + x.Name
		if x.URL != "" {
			line += "  " + x.URL
		}
		if x.Note != "" {
			line += "  — " + x.Note
		}
		line += integrationAuthNote(x)
		fmt.Fprintln(w, line)
	}
	if res.NotifyKey != "" {
		fmt.Fprintf(w, "notify_key: %s\n", res.NotifyKey)
	}
	if len(res.Notes) > 0 {
		fmt.Fprintf(w, "note:       %s\n", strings.Join(res.Notes, "; "))
	}
	return nil
}

func printError(w io.Writer, err error) {
	var he *herr.Error
	if !errors.As(err, &he) {
		fmt.Fprintf(w, "error: %v\n", err)
		return
	}
	fmt.Fprintf(w, "error [%s]: %s\n", he.Code, he.Message)
	if he.Err != nil {
		fmt.Fprintf(w, "cause: %v\n", he.Err)
	}
	if he.FixHint != "" {
		fmt.Fprintf(w, "hint: %s\n", he.FixHint)
	}
}
