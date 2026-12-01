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
	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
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
	root.PersistentFlags().StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "directory holding hearth.db (env HEARTH_DATA_DIR)")
	root.PersistentFlags().StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "debug, info, warn or error (env HEARTH_LOG_LEVEL)")
	// Every command that looks at Tailscale takes it: serve's reconcile, app expose and unexpose.
	root.PersistentFlags().StringVar(&cfg.TailscaleSocket, "tailscale-socket", cfg.TailscaleSocket,
		"where tailscaled's LocalAPI socket is (default /var/run/tailscale/tailscaled.sock) (env HEARTH_TAILSCALE_SOCKET)")
	root.AddCommand(newVersionCmd(), newServeCmd(&cfg), newAppCmd(&cfg), newAgentDocsCmd(&cfg), newMCPCmd(&cfg), newNotifyCmd(&cfg), newBarkCmd(&cfg), newDNDCmd(&cfg))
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
	var widgetFlags, integrationFlags []string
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
	f.StringVar(&req.ID, "id", "", "stable id [a-z0-9-]; derived from name when omitted")
	f.StringVar(&req.Icon, "icon", "", "emoji or image URL")
	f.StringVar(&req.Description, "description", "", "one-line description")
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
	if p.ReleasesCandidate {
		if _, err := fmt.Fprintln(w, "  release its discovery candidate"); err != nil {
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
		Long: `Run Hearth's MCP server over stdio. Register it in your agent client, e.g.:

  claude mcp add hearth -- hearth mcp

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
	return &cobra.Command{
		Use:   "agent-docs",
		Short: "Print the conventions to paste into AGENTS.md or an agent skill",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			fmt.Fprint(cmd.OutOrStdout(), agentDocsFor(cmd.Context(), *cfg))
			return nil
		},
	}
}

// agentDocsFor fills the docs with what this machine's hearth serve is: the
// addresses it recorded when it started, else the ones this process is
// configured with, and the tailnet address it wrote for itself, if any. A
// data directory that does not exist yet is not created just to print
// documentation.
func agentDocsFor(ctx context.Context, cfg config.Config) string {
	listen, remote := cfg.Listen, ""
	if _, err := os.Stat(cfg.DBPath()); err == nil {
		if st, err := store.Open(ctx, cfg.DataDir); err == nil {
			if v, ok, err := st.GetSetting(ctx, service.SettingServerListen); err == nil && ok && v != "" {
				listen = v
			}
			remote = service.RemoteSelfURL(ctx, st)
			_ = st.Close()
		}
	}
	// The real lookups: the docs name the address devices on the LAN use.
	sys := discover.System{}
	a := service.AddressesOf(listen, sys.LANIPv4, func() string {
		host, _ := os.Hostname()
		return host
	})
	remoteNote := "Hearth is not on the tailnet: Tailscale is not set up on this machine, or this user is not its operator. Everything works on the LAN."
	if remote != "" {
		remoteNote = "Hearth's own remote address, over Tailscale: " + remote
	}
	r := strings.NewReplacer(
		"<hearth>", a.Base(),
		"<hearth-local>", "http://"+a.Host,
		"<hearth-remote-note>", remoteNote,
	)
	return r.Replace(agentDocs)
}

// agentDocs is the agent documentation. <hearth> is the base URL of the
// running hearth serve as printed for scripts, <hearth-local> the one that
// only works from the machine itself, <hearth-remote-note> a sentence about
// the tailnet.
const agentDocs = `## Publishing web apps on this machine (Hearth)

This machine runs Hearth. When you build a web page or small service here:

1. Bind it to 127.0.0.1 only, on a free port (never 0.0.0.0).
2. Run it as a systemd user service so it survives reboots.
3. Publish it once:

       hearth app publish --name "<display name>" --id <slug> --port <port> --agent <your-agent-name> --workdir <code dir>

   Hearth checks the port and gives the app an access port of Hearth's own that
   forwards to it. It prints:
   - lan_url: the HTTP address that works from phones and computers on the same
     network (http://<machine>:8500-8599/, a port of Hearth that forwards to the app)
   - remote_url: the HTTPS address that works from the user's phone over Tailscale.
     It is there only when Tailscale is set up; when it is not, the notes say so
     and the app is on the LAN all the same
   - notify_key: this app's key for sending notifications (shown once; put it in the app's env)
   For a page without a server (HTML, a folder or a .zip), Hearth hosts it for you: hearth app publish --name "<name>" --static <path> [--entry index.html]. Publishing again with the same --id makes a new version (the last 3 are kept).
   --workdir is the app's code directory on this machine (an absolute path; ~ is expanded). An app
   published without one, or an app added later as a link to a service of this machine, gets it
   afterwards: hearth app meta <id> --workdir <dir> (MCP app_set_meta, workdir). For a static app it is
   the directory the page's source is in, not Hearth's copy; for a link it is where the service runs
   from on this machine (its working directory, its compose project directory), never a path inside a
   container. An app whose code is on another machine has none.
4. Tell the user the lan_url, and the remote_url when there is one. Do not run "tailscale serve" yourself.
5. To take the app down: hearth app unpublish <slug> (add --dry-run to see what it would remove)

Publishing does not depend on Tailscale. While hearth serve runs on a machine
with Tailscale, and the user running it is Tailscale's operator (sudo tailscale
set --operator=$USER), it puts Hearth itself and every published app on the
tailnet by itself, within a minute of a change; an app published with
--no-expose is left out. <hearth-remote-note>

## Sending notifications (Hearth)

Never call Bark (api.day.app) directly. Hearth applies quiet hours, keeps the
history and makes a tap open the app. From the app's own code or any script:

    curl -s -X POST <hearth>/api/notify \
      -H "Authorization: Bearer $HEARTH_NOTIFY_KEY" -H "Content-Type: application/json" \
      -d '{"title":"<short title>","body":"<detail>","level":"active"}'

- <hearth> is Hearth's address; from the machine itself <hearth-local> works
  too. Code that runs in the user's browser (a script inside the app's page)
  must use <hearth> exactly as printed: when Hearth listens on the LAN it is
  the LAN address, the only one another device can reach.
- HEARTH_NOTIFY_KEY is the notify_key printed by "hearth app publish".
- level: passive, active (default), timeSensitive, critical. Do not implement
  your own quiet hours; Hearth lowers everything to passive at night.
- The tap-through link defaults to the app's tailnet address, or to its LAN
  address when it has none; pass "url" to override.
- From a shell without the key: hearth notify send --app <slug> --title "..." --body "..."
- Migration only: code that already talks to a Bark server can keep its format: set the server to <hearth>/bark and use the notify_key as the device key.

## Decorating the home screen (Hearth)

Every published app is an icon on the user's Hearth home screen. You can change
how it looks and where it sits. Use the MCP tools or the same-named CLI commands
(add --json for machine-readable output, --dry-run to preview):

- ui_spec                  hearth ui spec                       sizes, grids, parameter ranges, palettes. Read this first.
- app_list                 hearth app list [--json]             the apps, with their widgets
- app_context              hearth app context <id> [--prompt]   an app's widgets, where it sits in each layout, its prompt
- app_set_appearance       hearth app appearance <id> --name --icon --icon-dark --icon-mono --glyph
- layout_get               hearth layout get [layout_id]
- layout_place             hearth layout place <id> [--size s] [--index N | --before X | --after X | --at x,y]
- layout_remove / _restore hearth layout remove <id|key> / restore <id>
- layout_add_spacer        hearth layout spacer --size icon|s
- layout_arrange           hearth layout arrange widgets_first|by_name
- layout_copy              hearth layout copy <from> <to>
- theme_get / theme_set    hearth theme get / set --scheme --neutral --card --radius --gap --mode
- palette_upsert / _remove hearth palette upsert -f p.json / remove <id>
- change_list / _revert    hearth change list / revert <change_id> [--cascade]
- app_set_meta             hearth app meta <id> --name --description --workdir --integration '<name>|<url>|<note>|<auth_kind>|<auth_name>' --preview-url <url|""> [--preview-orientation auto|portrait|landscape] [--preview-from <origin>]   (no widgets; the integration's last two parts are optional: auth_kind none|bearer|header|query, auth_name for header|query, the key is entered in Hearth Settings; the preview flags set the interactive preview, see "The interactive preview")
- app_add_link             hearth app add --name <n> --url <u>
- app_expose               hearth app expose <id>
- widget_set / _remove     hearth app widget set <id> <name> --source embed|template|page --sizes s,m [--refresh 300] [--file ./w.html] [--hosting hearth|app] [--place-size m] [--as-preview] --agent <name> [--dry-run] [--json] / rm <id> <name>
- widget_clear_crop        hearth app widget clear-crop <id> <name> --size s|m|l|xl
- app_preview_check        hearth app preview-check <id> [--from <origin>] [--json]   whether the page the interactive preview loads can be embedded
- candidates_list / discover_scan / candidate_adopt   hearth discover list / scan / adopt <candidate-id>
- doctor                   hearth doctor
- settings_get / settings_set   hearth settings get / set --display-name <n> --favicon <ref>

Rules:
- NEVER create a new app (via app_publish or app_add_link) just to attach a widget to an
  existing or discovered app: duplicate ports/URLs are rejected. Use widget_set directly
  on the existing app_id (works for every app kind, including link and discovered apps).
- A layout is an ordered list; positions are derived by packing, not stored. Place
  things with index / before / after, never by counting columns. Layouts:
  desktop-horizontal (default), desktop-vertical, phone-vertical, phone-horizontal.
  Sizes: icon, s, m, l, xl (xl becomes l on a phone layout).
- The same layout is packed on different grids on different screens: a tablet
  held upright shows desktop-vertical on 8 columns (a desktop shows 12), and
  phone-horizontal is 8 columns by 4 rows. "hearth ui spec" grids and layout_model
  say which; do not assume 12 columns.
- Parameter ranges come from "hearth ui spec" (radius 8–32, gap 8–24, ...). You may
  change scheme, neutral, card, radius, gap and mode (light, dark, night or system;
  night is a pure black canvas the user picks by hand, so set it only when asked);
  icons and flow are the user's.
- Writes take effect immediately and are recorded; tell the user the change_id so
  they can undo it (hearth change revert <change_id>). Every write identifies you:
  MCP write tools take an "agent" argument and CLI write commands take --agent, both
  your name, [a-z0-9._-]. On app_publish it becomes the app's owner (--owner is the
  older spelling of the same flag).
- Do not retry in a loop. Errors carry code, message and fix_hint: change the
  input as the hint says, or stop and ask the user.

## Size pages on the home screen (Hearth)

Any app (service, link, discovered third-party service, static, builtin) can carry widgets
for the sizes S, M, L and XL. Register or update one with widget_set (CLI: hearth app
widget set <app_id> <name> ...), take one away with widget_remove (hearth app widget rm
<app_id> <name>), and read an app back with app_context. Pass --place-size / place_size to
resize the tile on the home screen in the same call. Widgets are no longer declared through
app_set_meta or "hearth app meta": neither takes them any more, and a call that passes
widgets fails.

Rules for every declaration:
- name matches [a-z0-9][a-z0-9-]{0,31}. sizes are s, m, l, xl; each size belongs to at most
  one widget of an app, and an app has at most 8 widgets.
- refresh is in seconds: 0 (never reload) or 60–86400; a day is 86400.
- A call replaces the whole declaration: send source, sizes, refresh and the fields of that
  source again, everything it should keep. Hearth keeps two things by itself: the regions a
  user framed on an embed page (while embed.url stays the same), and the installed page of a
  Hearth-hosted widget when a call sends neither html nor static_path.

Three sources exist. Template or page is your choice by what the user needs; a region of an
existing page is for a page that already shows what they want.

1. source=embed (a region of an existing web page). You register the address (url) and the
   sizes. The region is not yours to set:
   - The user frames it in Hearth: in the interactive preview (the bar's「为主屏卡片框选区域」)
     or on the app's page in Settings (「框选已有页面区域」, or「重新框选」on a size that has one).
     There is one region per size.
   - The first frame on a size that has no widget yet makes Hearth register one named
     region-<size> (region-m-2 when that name is taken); every later frame only changes it.
   - A size shows its region on the home card once it has one. A size without one shows the
     enlarged icon, like a size without a widget.
   - The home card shows only the framed region. A click anywhere on the card, the 16px strip
     below the region included, opens the app; nothing inside the region takes a click. The
     strip says when the page last loaded, and the page reloads every refresh seconds while
     the card is on screen.
   - A page that forbids embedding (X-Frame-Options or frame-ancestors), an HTTP page on an
     HTTPS home screen, or a page that has not loaded 15 seconds after it was asked for
     shows a notice instead of the page, with a way to open the app. When a widget declaration
     includes embed.remote_url (HTTPS) and Hearth is opened over HTTPS, Hearth loads
     embed.remote_url instead to avoid mixed-content blocking. Make a template or a page
     widget when the user wants such a page on the home screen.
   - Never pass or guess a region. To take a framed one away, for instance when a size shows
     the wrong part of the page: widget_clear_crop (hearth app widget clear-crop <app_id>
     <name> --size <size>). That size shows the enlarged icon until the user frames it again.
   - Changing sizes or refresh keeps the regions. Another url drops them, and leaving url
     out drops them too unless the app's own address is the same one; the warning
     「嵌入地址变了，已有的框选不再保留」says so.
   - preview_only: true keeps a page region off the home screen; it is for the preview only.
   - An address that points at Hearth itself is rejected (embed_self_forbidden).
   - Which sizes are framed is in app_context: on the prompt's「显示尺寸」line a widget ends
     with「已框选 s、m」, and app.widgets[].embed.crops holds the regions.
2. source=template (a card Hearth renders, no HTML of yours): choose template_kind
   (metric | list | status) and data_url, a JSON API.
   - hearth serve fetches data_url when it starts and then every refresh seconds (refresh 0:
     only at start). The fetch comes from the machine Hearth runs on, so the address may be
     127.0.0.1. It must be http(s), answer JSON of at most 256 KiB and carry no key or token;
     redirects are not followed. A failed fetch is tried again after 15 seconds, doubling up
     to 5 minutes, never later than the refresh period.
   - What the card shows while data is missing:
       no data url                     「暂无数据」; a line says the template has no data interface
       not fetched, or expired and due  a skeleton; the page reloads after 12 seconds
       first fetch failed              「暂时取不到数据」and the reason; reloads after 60 seconds
       old data, failing since expiry  the old data stays; the header says「更新失败 · <time>」
       data lacks what the kind needs  「暂无数据」and what is missing
     A missing or wrongly typed field is left out, never an error; unknown fields are ignored.
   - The card is served at /w/<app_id>/<name>?size=&device=&mode= like any page widget. On
     desktop and tablet, an xl card uses the widescreen xl layout (two columns for metric,
     two columns for list, left bar and right column for status); only on phone is xl drawn
     with the l layout.
   - Data shape. Fields may be added, never renamed or removed.
       metric {"label":"…","value":"12","unit":"天","caption":"…","progress":0.8}
         value is required (a string or a number); progress is a share from 0 to 1.
         Optional besides: badge {"text","state"} (a chip beside the number), stats
         [{"label","value","unit"}] (up to two smaller numbers on M, four on L) and note.
       list   {"items":[{"title":"…","meta":"…","image":"https://…"}]}
         items is required; image shows on L only and must be an absolute http(s) address.
         An item also takes tag (a small label) and state.
       status {"title":"…","states":[{"label":"…","state":"ok|warn|bad"}]}
         states is required. An item with value and max is drawn as a bar; it also takes unit
         and detail (a note on its row).
       Every kind takes title (the app's name is shown otherwise), note (a line at the bottom)
       and the states ok, warn and bad.
     A list shows as many items as the card holds and counts the rest.
3. source=page (your own HTML page), hosted one of two ways:
   - hosting=hearth, the default for html and static_path: pass inline html, or static_path
     (an .html file, a directory or a .zip), and Hearth hosts it under the existing app. The
     last 3 versions are kept.
   - hosting=app: the app's own service serves /hearth/widget/<name>. Service and static
     apps only; a link app cannot.
   Either way Hearth shows the page at /w/<app_id>/<name>?size=&device=&mode=, in a sandboxed
   iframe (sandbox="allow-scripts", no same-origin access).
   - Non-interactive on home screen: home card iframes have outer pointer-events: none, so
     clicking anywhere on the card opens the app and buttons/links/forms inside the card
     NEVER receive click events. Home widgets are display-only; for interactive pages,
     register a preview page with as_preview: true (--as-preview).
   - Multi-file packages: GET /w/{app_id}/{name}/{path...} serves regular files inside the
     active version directory (blocking path traversal), and Hearth injects
     <base href="/w/{app_id}/{name}/"> into hosted HTML entries automatically. Local
     stylesheets, scripts, fonts and images in a multi-file directory or .zip package can be
     referenced directly by relative paths (served from /w/{app_id}/{name}/<path> for the
     current version).
   - Hearth injects /w/_kit/kit.css: the theme's colour tokens as CSS variables (--t1, --t2
     and --t3 for text, --accent, --ok / --warn / --bad for states, --card-2 / --line-2 /
     --track for surfaces and lines, --scrim / --plate over images), --font, --pad and --hero,
     and the classes .w .wh .mini .meta .hero .capn .foot .bar .stats .spark .list .row .x .m
     .ai .chip .cnt .cells. html and body fill the frame and are set to overflow: hidden.
     Kit class quick reference (no need to inspect kit.css):
       .w              full-height flex column container with padding: var(--pad)
       .wh             header row (flex centered, 12px, --t2); put right-aligned subtext in .meta (--t3)
       .hero           large primary metric (font-size: var(--hero)); put unit in <small>
       .capn           caption line below hero (--t2)
       .bar + <b>      progress bar track and accent fill
       .list + .row    compact list rows; right-aligned row value in .m
       .foot           bottom footer (margin-top: auto, sticks to bottom)
       .chip / .stats  status badge chip and secondary stat grid
   - mode is light, dark or night (the theme's system setting, resolved) and device is
     desktop, tablet or phone. The page loads again whenever either changes and every refresh
     seconds while it is on screen; it is not loaded while it is off screen.
   - The canvas and scaling. source=page widgets (both Hearth-hosted and app-hosted) are laid
     out on a fixed logical canvas: s 212x212, m 436x212, l 436x436, xl 884x436 (and 436x436
     when xl degrades to l on a phone). Hearth's static check also judges a page against this
     logical canvas, taking the largest size the widget declares. The home screen and preview
     frame scale the iframe uniformly in a single layer by k = max(cardWidth / canvasWidth,
     cardHeight / canvasHeight) (transform: scale(k), transform-origin: 0 0), filling the card
     and clipping any slight excess on the right or bottom edge. Lay the page out to fill the
     logical canvas responsively (width: 100% or flex, and flex: 1; min-height: 0 for height)
     rather than fixed pixel dimensions, and keep key text padded with var(--pad) away from
     the bottom-right edge.

Dry runs
Every write takes a dry run (CLI --dry-run, MCP dry_run, REST "dry_run": true) and goes the
same way as the write: the same checks, on the same inputs, a Hearth-hosted page installed
and taken away again. What would stop the write stops the dry run with the same error. The
answer carries plan: the change it would record — kind, target, summary, no_change, and the
target before and after. plan.after is every field the write would store, the integrations
(with their key_hint, never a key) and the preview address included; the result alone does
not carry all of it. Read plan.after to see exactly what you are about to write. With the
CLI, plan is in the --json output.

Checks on a page Hearth hosts
When a Hearth-hosted page (html or static_path) is installed, on a dry run too, Hearth reads
it and warns. A warning never blocks: the page is registered all the same, and each finding
is one line of the result's warnings:
  lint <code> @ <file>:<line>：<message>。怎么改：<fix_hint>
message and fix_hint are Chinese, written for whoever made the page: do what fix_hint says
and register the page again. A clean page adds no line; at most 50 lines come back and a
last line says how many more there are.
- hardcoded_color   a colour written out: #fff, #ff6600, rgb(), rgba(), hsl(), oklch(), in a
                    stylesheet, a style attribute, a custom property or an SVG colour
                    attribute. Not reported: anything inside var(), named colours like white,
                    transparent, currentColor, or color-mix(in oklch, var(--accent) 18%, transparent).
                    Use var(--card-2), var(--line-2) or color-mix() for translucent tints.
- oversize_width    width or min-width is a fixed px value past the canvas width.
- oversize_height   height or min-height is a fixed px value past the canvas height.
- scrollbar         overflow, overflow-x or overflow-y is auto or scroll: a card does not
                    scroll.
- external_font     a font file loaded from another origin (@font-face src, link as="font").
- external_resource a stylesheet, script or file loaded from another origin: @import, a link
                    href, a script src, url() in CSS. //host/… counts as another origin.
- idle_animation    an animation with infinite, or animation-iteration-count: infinite.
What fix_hint asks for: colours from the kit's tokens (the list is above), the width
following the card, the height given to flex or content cut, no external-origin files (use
the kit's font stack, inline styles/scripts, or relative paths to files in the package), and
an animation played a finite number of times. For external_font and external_resource, local
stylesheets, scripts, fonts and images in a multi-file directory or .zip package can be
placed next to the entry page and referenced by relative paths (served from
/w/{app_id}/{name}/<path> for the active version), or kept inline.
Templates, page regions and pages the app hosts itself are not checked. A call that only
changes sizes or refresh sends no page, so it does not check again.

What browsers measure
Hearth automatically injects /w/_kit/kit.js into HTML responses under /w/ (Hearth-hosted
pages, app-hosted pages, and structured templates); embed page regions are neither injected
nor measured. When the page finishes loading and whenever its size changes, the script
measures scrollWidth - clientWidth (overflow_x) and scrollHeight - clientHeight (overflow_y)
on documentElement / body as well as whether the page is blank (empty), and sends them to
the host frame via postMessage (type: "hearth:widget-report"). After verifying the origin,
the host attaches the rendered size, three-tier device (desktop / tablet / phone) and outer
viewport dimensions, and posts to POST /api/apps/{id}/widgets/{name}/reports (reported
immediately on first load, then throttled to at most once per minute per widget on later
changes). Results appear in app_context under widget_reports (the latest report per size and
device) and on the prompt's「实测反馈」line. While the line says「暂无」, ask the user to
look at the home screen or preview and read app_context again; a report marked stale is of a
page version that is gone.

Completion checklist (for page and template widgets)
1. widget_set returns status: "applied" with zero lint warnings (if any appear, follow fix_hint and re-submit).
2. Verify the preview_url returned by widget_set responds HTTP 200 (e.g. curl -sf "<preview_url>"); if using an integration proxy, verify it is reachable too.
3. Confirm the page adapts responsively to its logical canvas (s 212x212 / m 436x212 / l 436x436 / xl 884x436) with zero overflow.
4. Reply to the user with the change_id (for rollback), widget name and preview_url.

## The interactive preview (Hearth)

Space on an app's block opens its interactive preview, and Settings › 应用 has a
「预览」section for it. What it loads is the app's preview address (app.preview_url).
You can read it, look at whether its page can be embedded, and set it.

- Read: app_context.preview (hearth app context <id> --json) and the prompt's
  「预览」line. preview.source says where the page comes from:
      default   no address. Nothing is framed: the space bar shows the app card, or
                the page of the app's largest widget that is not a page region
                (preview.shows card | widget). preview.hosted_pages lists the pages
                hosted for the preview alone that are not the preview address.
      external  an http(s) address outside Hearth, preview.url.
      hosted    a page Hearth hosts for the app, /w/<app_id>/<name> (preview.widget;
                preview.missing is true when that page is no longer registered).
  preview.orientation is auto | portrait | landscape.
  Two fields are called preview_url: widget_set's result carries the address of the
  page it just installed, to verify with curl; the app's preview address is
  app.preview_url, app_context.preview.
- Can it be embedded? Only a look at the page says: app_preview_check (hearth app
  preview-check <id> [--from <origin>] [--json]) asks the page for its response
  headers, as the embed check of a page region does. With no preview address it looks
  at the app's own page, which is what decides between pointing the preview at it
  and hosting a page. reason is ok | x_frame_options | frame_ancestors | unreachable
  | invalid_url | missing | no_address; unreachable is no verdict (the page was not
  reached from this machine, or went on to another address). A page whose
  frame-ancestors names hosts admits the preview only from one of them: pass where
  the home screen is opened with from (http://<host>:<port>, repeatable; settings_get
  says where it is served). An HTTP address never shows on an HTTPS-opened home
  screen, the browser blocks it: use HTTPS.
- Set: app_set_meta preview_url and preview_orientation (hearth app meta <id>
  --preview-url <url> --preview-orientation auto|portrait|landscape); preview_url ""
  puts the default preview back. A page the server saw refuse to be framed is not
  kept (preview_not_embeddable, with a fix_hint). A page whose frame-ancestors names
  hosts is kept only when asked from one of them: pass the origin the home screen is
  opened at with preview_from (hearth app meta --preview-from <origin>, repeatable),
  as app_preview_check takes from; the settings page knows its own address. widget_set
  with as_preview registers a hosted page and points the preview at it in one call.

## Official apps (Hearth)

Hearth ships two apps of its own, of kind builtin: system (机器状态, the state of this
machine) and containers (容器, its Docker containers). Both are read-only: they cannot be
deleted, exposed on the tailnet or given an access port, and their cards show nothing to
start or stop a container with.
- Their own size pages ship inside Hearth (hosting=builtin) and cannot be replaced or
  removed; another widget may be attached next to them with widget_set, under its own
  name and in a size they leave free.
- Their data is read from GET /apps/<id>/api/metrics: read-only, no key, a fresh answer
  every time. A card may read it too: the answer is allowed from any origin. The values
  are this machine's; a page shows them as text and never as markup.
- Each opens in its own full page at /apps/<id>/, of Hearth's own origin.
- On a machine that is not Linux both say metrics_unsupported: that is the machine, not
  a fault to fix.

## Integrations (Hearth)

When an app reads data from another service (Plex, Immich, etc.), declare it via
app_set_meta (auth_kind: none|bearer|header|query, auth_name for header|query, e.g. X-Api-Key or t)
or hearth app meta <id> --integration '<name>|<url>|<what it reads>|<auth_kind>|<auth_name>'
(the last two parts are optional, e.g. '...|header|X-Plex-Token' or '...|bearer';
hearth app publish takes the same flag), or let the user configure the URL, auth mode and API key in
Hearth Settings › 应用详情 › 集成的 API.
- Secrets entered in Hearth Settings are held on the server only (masked as key_hint);
  no tool takes the key, so never embed API keys into HTML or URLs.
- To inspect response schemas while building a widget or interactive preview, call MCP tool
  app_api_get (or hearth app api <app_id> <name> <path>).
- Proxy routes & sandbox CORS: GET /api/apps/<app_id>/integrations/<name>/proxy and
  GET /api/apps/<app_id>/integrations/<name>/proxy/<path> (read-only GET/HEAD/OPTIONS, query
  params forwarded; URL-encode <name> if needed). The proxy allows both same-origin and
  sandboxed iframe Origin: null (returning Access-Control-Allow-Origin: null), so inside any
  Hearth-hosted widget or preview HTML page (/w/<app_id>/<name>), call
  GET /api/apps/<app_id>/integrations/<name>/proxy/<path> directly via fetch() with no
  credentials or custom auth headers; Hearth injects the stored secret server-side.
- To host a custom interactive preview page for an app that cannot be embedded directly due to
  login walls, register a Hearth-hosted source=page widget (e.g. name="preview") with
  as_preview: true (sizes may be empty for preview-only pages), which serves it at
  /w/<app_id>/<name> and sets app.preview_url automatically.

Add --json to any command for machine-readable output. Errors include a
fix_hint field telling you what to change.
`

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
