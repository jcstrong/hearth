package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/version"
)

// ---- service: install, uninstall, status ----
//
// The commands parse flags and print. What an install does is decided in the
// service layer; this file is that layer's Sysd on a real machine. systemctl
// and loginctl go through sysdRunner, so the command lines are tested against
// a fake and no test ever meets a systemd.

// sysdRunner runs one command and returns what it printed. The real one is
// os/exec; tests substitute a fake that answers like systemctl and loginctl.
type sysdRunner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

// execRunner is the real sysdRunner: standard output comes back, and the
// standard error of a failed command is kept for its error.
type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	if err != nil {
		if msg := strings.TrimSpace(errOut.String()); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
	}
	return out.String(), err
}

// sysdBackend is service.Sysd on a real machine: systemctl, loginctl, the
// unit file under the user's configuration directory, and plain HTTP.
type sysdBackend struct {
	run       sysdRunner
	goos      string // runtime.GOOS; a field so that tests can say linux
	configDir string // $XDG_CONFIG_HOME, else ~/.config; "" when there is none
	// user is who to ask loginctl about; "" means $USER, else the current user.
	user string
	get  func(ctx context.Context, rawURL string) (int, []byte, error)
}

// newSysdBackend is the Sysd of the machine hearth runs on.
func newSysdBackend() *sysdBackend {
	return &sysdBackend{run: execRunner{}, goos: runtime.GOOS, configDir: userConfigDir(), get: httpGet}
}

// userConfigDir is where systemd reads a user's units from: it takes
// $XDG_CONFIG_HOME/systemd/user, else ~/.config/systemd/user.
func userConfigDir() string {
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config")
}

// httpGet fetches a URL from this machine. A proxy from the environment is
// ignored on purpose: the server is this machine's own.
func httpGet(ctx context.Context, rawURL string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, nil, err
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, body, err
}

func (b *sysdBackend) Available(ctx context.Context) error {
	if b.goos != "linux" {
		return herr.New("service_unsupported", "hearth service needs systemd user services, which only Linux has",
			"this machine runs "+b.goos+": start Hearth with hearth serve instead")
	}
	if b.configDir == "" {
		return herr.New("service_no_home", "cannot find your home directory: $HOME is not set",
			"run this as the user Hearth will run under, with HOME set")
	}
	_, err := b.run.Run(ctx, "systemctl", "--user", "show", "-p", "Version")
	var notFound *exec.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &notFound):
		return herr.New("service_no_user_manager", "systemctl was not found: this system has no systemd",
			"hearth service is a systemd user service. Without systemd, run hearth serve directly")
	default:
		return herr.Wrap(err, "service_no_user_manager", "the systemd user manager is not reachable from this session",
			"run this as the user Hearth will run under, in a session on the machine itself; over ssh, XDG_RUNTIME_DIR=/run/user/$(id -u) has to be set. In a container there is no systemd user session: run hearth serve directly")
	}
}

func (b *sysdBackend) ReadUnit() (string, string, bool, error) {
	path := filepath.Join(b.configDir, "systemd", "user", service.UnitName)
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, "", false, nil
	}
	if err != nil {
		return path, "", false, err
	}
	return path, string(text), true, nil
}

// sysdArgs are systemctl's arguments for a step systemctl does; ok is false
// for the steps that change a file. What install runs and what a dry run
// prints both come from here.
func sysdArgs(op service.SysdOp) ([]string, bool) {
	switch op {
	case service.SysdReload:
		return []string{"--user", "daemon-reload"}, true
	case service.SysdEnableNow:
		return []string{"--user", "enable", "--now", service.UnitName}, true
	case service.SysdRestart:
		return []string{"--user", "restart", service.UnitName}, true
	case service.SysdDisableNow:
		return []string{"--user", "disable", "--now", service.UnitName}, true
	case service.SysdResetFailed:
		return []string{"--user", "reset-failed", service.UnitName}, true
	}
	return nil, false
}

// sysdStepCommand is a step as the user sees it: the command that does it,
// or the file it changes.
func sysdStepCommand(step service.SysdStep) string {
	if args, ok := sysdArgs(step.Op); ok {
		return "systemctl " + strings.Join(args, " ")
	}
	switch step.Op {
	case service.SysdWriteUnit:
		return "write " + step.Path
	case service.SysdDataDir:
		return "mkdir -p " + step.Path
	case service.SysdRemoveUnit:
		return "rm " + step.Path
	}
	return string(step.Op)
}

func (b *sysdBackend) Apply(ctx context.Context, step service.SysdStep) error {
	if args, ok := sysdArgs(step.Op); ok {
		if _, err := b.run.Run(ctx, "systemctl", args...); err != nil {
			// Once the unit file is gone and daemon-reload has run, systemd has
			// already unloaded a unit that was not pinned in a failed state;
			// resetting what is no longer loaded reaches the same end state.
			if step.Op == service.SysdResetFailed {
				if st, uerr := b.Unit(ctx); uerr == nil && !st.Failed() && !st.Loaded {
					return nil
				}
			}
			return fmt.Errorf("%s: %w", sysdStepCommand(step), err)
		}
		return nil
	}
	switch step.Op {
	case service.SysdWriteUnit:
		return writeUnitFile(step.Path, step.Text)
	case service.SysdDataDir:
		return os.MkdirAll(step.Path, 0o700)
	case service.SysdRemoveUnit:
		err := os.Remove(step.Path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return fmt.Errorf("unknown step %q", step.Op)
}

// writeUnitFile puts a unit in place as a whole: written next to the real
// file, then renamed over it, so that systemd never reads half a unit.
func writeUnitFile(path, text string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".hearth-service-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // nothing left once the rename took it
	_, werr := f.WriteString(text)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, 0o644)
	}
	if werr != nil {
		return werr
	}
	return os.Rename(tmp, path)
}

func (b *sysdBackend) Unit(ctx context.Context) (service.UnitState, error) {
	out, err := b.run.Run(ctx, "systemctl", "--user", "show", service.UnitName,
		"-p", "LoadState", "-p", "UnitFileState", "-p", "ActiveState", "-p", "SubState", "-p", "MainPID")
	if err != nil {
		return service.UnitState{}, fmt.Errorf("systemctl --user show %s: %w", service.UnitName, err)
	}
	return service.UnitStateOf(service.ParseProperties(out)), nil
}

func (b *sysdBackend) Linger(ctx context.Context) (bool, error) {
	name := b.userName()
	if name == "" {
		return false, errors.New("cannot tell which user this is: $USER is not set")
	}
	out, err := b.run.Run(ctx, "loginctl", "show-user", name, "-p", "Linger")
	if err != nil {
		return false, fmt.Errorf("loginctl show-user %s: %w", name, err)
	}
	return service.ParseProperties(out)["Linger"] == "yes", nil
}

// EnableLinger turns linger on for this user without stopping for a password:
// where polkit wants one (an ssh session, as a rule) --no-ask-password makes
// loginctl fail at once instead of waiting for an agent that is not there.
func (b *sysdBackend) EnableLinger(ctx context.Context) error {
	name := b.userName()
	if name == "" {
		return errors.New("cannot tell which user this is: $USER is not set")
	}
	if _, err := b.run.Run(ctx, "loginctl", "--no-ask-password", "enable-linger", name); err != nil {
		return fmt.Errorf("loginctl enable-linger %s: %w", name, err)
	}
	return nil
}

// userName is who loginctl is asked about: the user this backend was told to
// name, else $USER, else the current user; "" when it cannot tell.
func (b *sysdBackend) userName() string {
	name := b.user
	if name == "" {
		name = os.Getenv("USER")
	}
	if name == "" {
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
	}
	return name
}

func (b *sysdBackend) Get(ctx context.Context, rawURL string) (int, []byte, error) {
	return b.get(ctx, rawURL)
}

// sysdEnv is what the service commands read about this process and its
// machine. Tests replace all of it, so that no test sees the machine it
// runs on.
type sysdEnv struct {
	exe      func() (string, error)
	tempDirs func() []string
	lanIPv4  func() string
	hostname func() string
}

func realSysdEnv() sysdEnv {
	return sysdEnv{
		exe: func() (string, error) {
			exe, err := os.Executable()
			if err != nil {
				return "", err
			}
			// Started through a symlink: the unit should name the file.
			if real, err := filepath.EvalSymlinks(exe); err == nil {
				return real, nil
			}
			return exe, nil
		},
		tempDirs: tempDirs,
		lanIPv4:  discover.System{}.LANIPv4,
		hostname: func() string {
			h, _ := os.Hostname()
			return h
		},
	}
}

// tempDirs are the directories a reboot or a cleanup empties: this process's
// temporary directory, the usual places for one, and the user's runtime
// directory, which goes with the login.
func tempDirs() []string {
	var dirs []string
	add := func(d string) {
		if d == "" {
			return
		}
		if real, err := filepath.EvalSymlinks(d); err == nil {
			d = real
		}
		dirs = append(dirs, d)
	}
	add(os.TempDir())
	add(os.Getenv("TMPDIR"))
	add("/tmp")
	add("/var/tmp")
	add(os.Getenv("XDG_RUNTIME_DIR"))
	return dirs
}

// newServiceCmd is `hearth service`: the systemd user service, on Linux.
func newServiceCmd(cfg *config.Config, sysd service.Sysd, env sysdEnv) *cobra.Command {
	cmd := &cobra.Command{Use: "service", Short: "Install hearth serve as a systemd user service (Linux), or ask about it"}
	cmd.AddCommand(
		newServiceInstallCmd(cfg, sysd, env),
		newServiceUninstallCmd(cfg, sysd, env),
		newServiceStatusCmd(cfg, sysd, env),
	)
	return cmd
}

func newServiceInstallCmd(cfg *config.Config, sysd service.Sysd, env sysdEnv) *cobra.Command {
	var listen string
	var dryRun, asJSON bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install hearth serve as a systemd user service, or update an installed one",
		Long: `Install hearth serve as a systemd user service and start it.

The unit is ~/.config/systemd/user/hearth.service. It listens on every
interface (0.0.0.0:7700; --listen changes that), starts with your user
manager and is restarted after a crash. Run it again after replacing the
binary: the unit is rewritten only when it would change, and the service is
restarted whenever it does not run the binary you have.

Hearth has no login: keep it to the LAN or to Tailscale.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in, err := serviceInstallInput(cmd, cfg, env, listen)
			if err != nil {
				return err
			}
			in.DryRun = dryRun
			ctx := cliCtx(cmd)
			loc := cliLocale(cmd)
			rep, err := service.Install(ctx, sysd, in)
			if err != nil {
				return err
			}
			if !dryRun {
				_, _ = service.SyncLocalDocs(rep.Plan.Spec.DataDir)
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), rep)
			}
			return printServiceInstallLoc(cmd.OutOrStdout(), rep, dryRun, loc)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "",
		"address the service listens on, host:port (default 0.0.0.0:7700 on a first install; an installed address is kept)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the unit and the commands, change nothing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// serviceInstallInput is what an install needs from the command line. Flags
// that were not given keep what the installed unit says (service.InstallInput).
func serviceInstallInput(cmd *cobra.Command, cfg *config.Config, env sysdEnv, listen string) (service.InstallInput, error) {
	exe, err := env.exe()
	if err != nil || exe == "" {
		return service.InstallInput{}, herr.Wrap(err, "service_exe_unknown", "cannot find the path of this hearth binary",
			"run hearth by its path, e.g. ./hearth or /home/you/.local/bin/hearth")
	}
	dataDir, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return service.InstallInput{}, herr.Wrap(err, "invalid_argument", "cannot resolve --data-dir "+cfg.DataDir, "pass an absolute path")
	}
	flags := cmd.Flags()
	return service.InstallInput{
		Exe:         exe,
		DataDir:     dataDir,
		Listen:      listen,
		KeepListen:  !flags.Changed("listen"),
		KeepDataDir: !flags.Changed("data-dir"),
		Self:        service.ServerVersion{Version: version.Version, Commit: version.Commit},
		TempDirs:    env.tempDirs(),
		LANIPv4:     env.lanIPv4,
		Hostname:    env.hostname,
	}, nil
}

func newServiceUninstallCmd(cfg *config.Config, sysd service.Sysd, env sysdEnv) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Stop the systemd user service and remove its unit; the data directory stays",
		Long: `Stop the systemd user service, take it out of your user manager and delete
~/.config/systemd/user/hearth.service. The data directory stays: the command
that removes it is printed, and is not run.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dataDir, err := filepath.Abs(cfg.DataDir)
			if err != nil {
				return herr.Wrap(err, "invalid_argument", "cannot resolve --data-dir "+cfg.DataDir, "pass an absolute path")
			}
			rep, err := service.Uninstall(cliCtx(cmd), sysd, dataDir)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), rep)
			}
			return printServiceUninstallLoc(cmd.OutOrStdout(), rep, cliLocale(cmd))
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newServiceStatusCmd(cfg *config.Config, sysd service.Sysd, env sysdEnv) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the systemd user service: unit, version, addresses, data directory, linger",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, err := env.exe()
			if err != nil {
				exe = ""
			}
			dataDir, err := filepath.Abs(cfg.DataDir)
			if err != nil {
				return herr.Wrap(err, "invalid_argument", "cannot resolve --data-dir "+cfg.DataDir, "pass an absolute path")
			}
			ctx := cliCtx(cmd)
			st, err := service.Status(ctx, sysd, service.StatusInput{
				Exe: exe, DataDir: dataDir, Self: service.ServerVersion{Version: version.Version, Commit: version.Commit},
				LANIPv4: env.lanIPv4, Hostname: env.hostname,
			})
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), st)
			}
			return printServiceStatusLoc(cmd.OutOrStdout(), st, cliLocale(cmd))
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// ---- printers ----

// addressList is how to reach Hearth: the LAN address first, this machine's
// own last, each with what it is for.
func addressList(a service.Addresses, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	var parts []string
	if a.LanReachable {
		for i, u := range a.LanAddresses {
			what := i18n.T(l, "cli.service.lan")
			if i == 1 {
				what = i18n.T(l, "cli.service.hostname")
			}
			if l == i18n.LocaleEN {
				parts = append(parts, u+" ("+what+")")
			} else {
				parts = append(parts, u+"（"+what+"）")
			}
		}
	}
	own := "http://" + a.Host + "/"
	if a.LanReachable {
		if l == i18n.LocaleEN {
			parts = append(parts, own+" ("+i18n.T(l, "cli.service.local")+")")
		} else {
			parts = append(parts, own+"（"+i18n.T(l, "cli.service.local")+"）")
		}
	} else {
		if l == i18n.LocaleEN {
			parts = append(parts, own+" ("+i18n.T(l, "cli.service.loopbackOnly")+")")
		} else {
			parts = append(parts, own+"（"+i18n.T(l, "cli.service.loopbackOnly")+"）")
		}
	}
	return strings.Join(parts, "  ")
}

// installTitle is the first line of an install's report: what was done, or
// what a dry run would do.
func installTitle(k service.InstallKind, dryRun bool, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	if dryRun {
		switch k {
		case service.InstallFirst:
			return i18n.T(l, "cli.service.dryFirst")
		case service.InstallChanged:
			return i18n.T(l, "cli.service.dryChanged")
		case service.InstallRestart:
			return i18n.T(l, "cli.service.dryRestart")
		case service.InstallStart:
			return i18n.T(l, "cli.service.dryStart")
		}
		return i18n.T(l, "cli.service.dryUpToDate")
	}
	switch k {
	case service.InstallFirst:
		return i18n.T(l, "cli.service.first")
	case service.InstallChanged:
		return i18n.T(l, "cli.service.changed")
	case service.InstallRestart:
		return i18n.T(l, "cli.service.restart")
	case service.InstallStart:
		return i18n.T(l, "cli.service.start")
	}
	return i18n.T(l, "cli.service.upToDate")
}

// printFields prints "label:  value" lines whose values start in one column.
// A CJK character is two columns wide in a terminal.
func printFields(w io.Writer, lines []struct{ label, value string }) error {
	width := 0
	for _, l := range lines {
		if n := columns(l.label); n > width {
			width = n
		}
	}
	for _, l := range lines {
		if _, err := fmt.Fprintf(w, "  %s:%s  %s\n", l.label, strings.Repeat(" ", width-columns(l.label)), l.value); err != nil {
			return err
		}
	}
	return nil
}

// columns is the width of s in a terminal: two for the East Asian characters
// that are printed double-wide, one for everything else.
func columns(s string) int {
	n := 0
	for _, r := range s {
		n++
		switch {
		case r >= 0x1100 && r <= 0x115F, r == 0x2329, r == 0x232A,
			r >= 0x2E80 && r <= 0xA4CF && r != 0x303F, // CJK, Kana, Hangul; 0x303F is narrow
			r >= 0xAC00 && r <= 0xD7A3, r >= 0xF900 && r <= 0xFAFF,
			r >= 0xFE30 && r <= 0xFE6F, r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6,
			r >= 0x20000 && r <= 0x3FFFD:
			n++
		}
	}
	return n
}

func printServiceInstall(w io.Writer, rep service.InstallReport, dryRun bool) error {
	return printServiceInstallLoc(w, rep, dryRun, i18n.DefaultLocale)
}

func printServiceInstallLoc(w io.Writer, rep service.InstallReport, dryRun bool, loc i18n.Locale) error {
	p := rep.Plan
	lingerOff := rep.Linger == nil || !*rep.Linger
	notePrefix := i18n.T(loc, "cli.service.notePrefix")
	if dryRun {
		if _, err := fmt.Fprintln(w, "dry run: nothing was changed"); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "%s\n%s\n\n%s\n", installTitle(p.Kind, true, loc), i18n.T(loc, "cli.service.unitFile", p.UnitPath), p.Unit); err != nil {
			return err
		}
		if len(p.Steps) == 0 {
			if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.stepsNone")); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.stepsHeader")); err != nil {
				return err
			}
			for _, step := range p.Steps {
				if _, err := fmt.Fprintf(w, "  %s\n", sysdStepCommand(step)); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.waitReady", rep.Addresses.Host, rep.Self)); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.accessAddr", addressList(rep.Addresses, loc))); err != nil {
			return err
		}
		if lingerOff {
			if _, err := fmt.Fprintln(w, notePrefix+service.LingerNoteLoc(loc, false, rep.LingerErr)); err != nil {
				return err
			}
		}
		_, err := fmt.Fprintln(w, notePrefix+service.NoLoginWarningLoc(loc))
		return err
	}
	pid := i18n.T(loc, "cli.service.running")
	if rep.State.MainPID > 0 {
		pid = fmt.Sprintf("PID %d", rep.State.MainPID)
	}
	if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.installHead", installTitle(p.Kind, false, loc), pid, rep.Running)); err != nil {
		return err
	}
	if err := printFields(w, []struct{ label, value string }{
		{i18n.T(loc, "cli.service.lbl.access"), addressList(rep.Addresses, loc)},
		{i18n.T(loc, "cli.service.lbl.dataDir"), p.Spec.DataDir},
		{i18n.T(loc, "cli.service.lbl.logs"), service.JournalCommand + " -f"},
		{i18n.T(loc, "cli.service.lbl.stop"), "systemctl --user stop hearth"},
		{i18n.T(loc, "cli.service.lbl.restart"), "systemctl --user restart hearth"},
		{i18n.T(loc, "cli.service.lbl.uninstall"), "hearth service uninstall"},
		{i18n.T(loc, "cli.service.lbl.agent"), i18n.T(loc, "cli.service.lbl.agentVal")},
		{i18n.T(loc, "cli.service.lbl.agentDocs"), service.LocalAgentDocPath(p.Spec.DataDir)},
	}); err != nil {
		return err
	}
	for _, warn := range rep.Warnings {
		if _, err := fmt.Fprintln(w, notePrefix+warn); err != nil {
			return err
		}
	}
	if rep.LingerTurnedOn {
		if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.lingerTurnedOn")); err != nil {
			return err
		}
	}
	if lingerOff {
		if _, err := fmt.Fprintln(w, notePrefix+service.LingerNoteLoc(loc, false, rep.LingerErr)); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w, notePrefix+service.NoLoginWarningLoc(loc))
	return err
}

func printServiceUninstall(w io.Writer, rep service.UninstallReport) error {
	return printServiceUninstallLoc(w, rep, i18n.DefaultLocale)
}

func printServiceUninstallLoc(w io.Writer, rep service.UninstallReport, loc i18n.Locale) error {
	if len(rep.Steps) == 0 {
		_, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.uninstallNone"))
		return err
	}
	if rep.Installed {
		if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.uninstallDone")); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.uninstallOrphan")); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.uninstallDataKeep", rep.DataDir, rep.DataDir)); err != nil {
		return err
	}
	return nil
}

func printServiceStatus(w io.Writer, st service.ServiceStatus) error {
	return printServiceStatusLoc(w, st, i18n.DefaultLocale)
}

func printServiceStatusLoc(w io.Writer, st service.ServiceStatus, loc i18n.Locale) error {
	if !st.Installed {
		for _, n := range st.Notes {
			if _, err := fmt.Fprintln(w, n); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := fmt.Fprintln(w, i18n.T(loc, "cli.service.statusHead", unitSummary(st.State, loc))); err != nil {
		return err
	}
	version := i18n.T(loc, "cli.service.verStopped", st.Binary.String())
	if st.Running != nil {
		version = i18n.T(loc, "cli.service.verRunning", st.Running.String(), st.Binary.String())
	}
	linger := i18n.T(loc, "cli.service.lingerUnknown")
	switch {
	case st.Linger == nil:
	case *st.Linger:
		linger = i18n.T(loc, "cli.service.lingerOn")
	default:
		linger = i18n.T(loc, "cli.service.lingerOff")
	}
	if err := printFields(w, []struct{ label, value string }{
		{i18n.T(loc, "cli.service.lbl.unit"), st.UnitPath},
		{i18n.T(loc, "cli.service.lbl.version"), version},
		{i18n.T(loc, "cli.service.lbl.listen"), st.Spec.Listen},
		{i18n.T(loc, "cli.service.lbl.access"), addressList(*st.Addresses, loc)},
		{i18n.T(loc, "cli.service.lbl.dataDir"), st.DataDir},
		{"/healthz", healthWord(st.Health, loc)},
		{"linger", linger},
	}); err != nil {
		return err
	}
	for _, n := range st.Notes {
		if _, err := fmt.Fprintf(w, "  - %s\n", n); err != nil {
			return err
		}
	}
	return nil
}

// unitSummary is the unit's state in a line, from what matters to the user:
// installed, running, started with the user manager.
func unitSummary(u service.UnitState, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	switch {
	case !u.Loaded:
		return i18n.T(l, "cli.service.unitNotLoaded")
	case u.Running():
		s := i18n.T(l, "cli.service.unitRunning")
		if u.MainPID > 0 {
			s += i18n.T(l, "cli.service.unitPID", u.MainPID)
		}
		return s + bootWord(u, l)
	case u.Failed():
		return i18n.T(l, "cli.service.unitFailed") + bootWord(u, l)
	}
	return i18n.T(l, "cli.service.unitStopped") + bootWord(u, l)
}

func bootWord(u service.UnitState, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	if u.Enabled {
		return i18n.T(l, "cli.service.bootOn")
	}
	return i18n.T(l, "cli.service.bootOff")
}

func healthWord(h string, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	switch h {
	case "ok":
		return i18n.T(l, "cli.service.healthOk")
	case "unreachable":
		return i18n.T(l, "cli.service.healthUnreachable")
	}
	return strings.ToUpper(h)
}
