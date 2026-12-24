package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
)

// The systemd user service behind `hearth service`: the unit it writes, how
// an install tells a first install from an upgrade, and what to say about
// linger. Everything here is a function of what Sysd reports; systemctl,
// loginctl and the unit file are reached only through Sysd, which the CLI
// layer supplies and tests fake.

// UnitName is the systemd user unit that runs hearth serve.
const UnitName = "hearth.service"

// ServiceListen is the address the installed service listens on: every
// interface, so that phones and tablets on the LAN reach it. `hearth serve`
// started by hand still binds loopback only (config.DefaultListen); the
// difference is on purpose, as is the warning every install ends with.
const ServiceListen = "0.0.0.0:7700"

// NoLoginWarning ends every install. Hearth has no login, so a server that
// the LAN can reach must never face the public internet.
const NoLoginWarning = "Hearth 没有登录，请只在局域网或 Tailscale 里使用，不要暴露到公网。"

// NoLoginWarningLoc returns the localized no-login warning.
func NoLoginWarningLoc(loc i18n.Locale) string {
	return i18n.T(loc, "sysd.noLoginWarning")
}

// LingerCommand turns linger on for the current user. It can ask for an
// administrator's password — over ssh it as a rule does — so an install tries
// it once without one (Sysd.EnableLinger) and otherwise prints this.
const LingerCommand = "loginctl enable-linger $USER"

// JournalCommand shows the unit's log.
const JournalCommand = "journalctl --user -u hearth"

// How long install waits for the server it started, how often it asks, and
// how long it then waits to see that the unit is still running.
const (
	serviceStartTimeout = 20 * time.Second
	servicePollEvery    = 250 * time.Millisecond
	serviceSettle       = time.Second
)

// UnitSpec is what differs between two installations; the rest of the unit
// is the same for everybody.
type UnitSpec struct {
	Exe     string `json:"exe"`      // absolute path of the hearth binary
	DataDir string `json:"data_dir"` // absolute; hearth.db lives here
	Listen  string `json:"listen"`   // host:port
}

// hardening is the sandbox of the unit, in the order it is written. The
// service writes to its data directory and to a /tmp of its own, and to
// nothing else: the home directory included is read-only. /proc and /sys
// stay readable, and so do the Docker and Tailscale sockets, because a
// read-only mount does not keep a program from connecting to a socket in it.
// The data directory is named here because the unit makes it the one
// writable place, and it has to exist when the unit starts.
func hardening(dataDir string) []string {
	return []string{
		"NoNewPrivileges=yes",
		"PrivateTmp=yes",
		"ProtectSystem=strict",
		"ReadWritePaths=" + dataDir,
	}
}

// RenderUnit writes the unit file for spec.
func RenderUnit(s UnitSpec) (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("[Unit]\nDescription=Hearth home screen\n\n[Service]\n")
	fmt.Fprintf(&b, "ExecStart=%s serve\n", s.Exe)
	fmt.Fprintf(&b, "Environment=HEARTH_LISTEN=%s\n", s.Listen)
	fmt.Fprintf(&b, "Environment=HEARTH_DATA_DIR=%s\n", s.DataDir)
	// on-failure: a stop by hand or by systemd stays stopped, a crash does not.
	// Five seconds between tries keep a server that fails at once from
	// filling the log, and from hitting systemd's start limit.
	b.WriteString("Restart=on-failure\nRestartSec=5\n")
	for _, line := range hardening(s.DataDir) {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteString("\n[Install]\nWantedBy=default.target\n")
	return b.String(), nil
}

// Validate checks what the unit file has to carry: paths systemd takes
// literally, and an address a server can listen on.
func (s UnitSpec) Validate() error {
	if !filepath.IsAbs(s.Exe) {
		return herr.New("service_bad_path", "the hearth binary must be named by its absolute path, not "+s.Exe,
			"run hearth from where it is installed")
	}
	if err := unitSafe(s.Exe, "the path of the hearth binary"); err != nil {
		return err
	}
	if !filepath.IsAbs(s.DataDir) {
		return herr.New("invalid_argument", "--data-dir must be an absolute path, not "+s.DataDir,
			"example: --data-dir /home/you/.local/share/hearth")
	}
	if err := unitSafe(s.DataDir, "the data directory"); err != nil {
		return err
	}
	// As for hearth serve: a port without a host means every interface.
	_, port, err := net.SplitHostPort(s.Listen)
	if err != nil {
		return herr.New("invalid_listen", "listen address must look like host:port", "example: --listen 0.0.0.0:7700, or --listen 127.0.0.1:7700 for this machine only")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return herr.New("invalid_listen", "the port of "+s.Listen+" must be a number from 1 to 65535", "example: --listen 0.0.0.0:7700")
	}
	return nil
}

// unitSafe reports whether s can go into a unit file as it is. The quoting
// that would carry these characters changed between systemd versions, so
// they are refused rather than escaped.
func unitSafe(s, what string) error {
	if s == "" {
		return herr.New("invalid_argument", what+" is empty", "")
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("\"'%$\\", r) {
			return herr.New("service_bad_path",
				fmt.Sprintf("%s %s cannot go into a unit file: no spaces, quotes, %% or $ in it", what, s),
				"pass --data-dir <path>, or move the binary, so that the path has none of those")
		}
	}
	return nil
}

// UnitEnv reads the Environment= lines of a unit file, KEY=value. RenderUnit
// writes them unquoted; a whole assignment in quotes is taken as one too.
func UnitEnv(text string) map[string]string {
	env := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Environment=")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		if len(rest) >= 2 && (rest[0] == '"' || rest[0] == '\'') && rest[len(rest)-1] == rest[0] {
			rest = rest[1 : len(rest)-1]
		}
		if k, v, ok := strings.Cut(rest, "="); ok && k != "" {
			env[k] = v
		}
	}
	return env
}

// SpecOf reads back what RenderUnit wrote. A unit that names no executable
// was not written by Hearth.
func SpecOf(text string) (UnitSpec, error) {
	spec := UnitSpec{}
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(line, "ExecStart="); ok {
			spec.Exe, _, _ = strings.Cut(rest, " ")
		}
	}
	if spec.Exe == "" {
		return UnitSpec{}, herr.New("service_unit_unknown", "the installed unit does not say what it starts",
			"hearth service install writes the unit again")
	}
	env := UnitEnv(text)
	spec.Listen = env["HEARTH_LISTEN"]
	spec.DataDir = env["HEARTH_DATA_DIR"]
	if spec.Listen == "" {
		// Without the variable the binary listens where it does by default.
		spec.Listen = config.DefaultListen
	}
	return spec, nil
}

// TempRootOf returns the first of roots that holds path, the root itself
// included; "" when path is nowhere temporary.
func TempRootOf(path string, roots []string) string {
	path = filepath.Clean(path)
	for _, root := range roots {
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return root
		}
	}
	return ""
}

// SysdOp is one kind of step an install or an uninstall is made of.
type SysdOp string

const (
	SysdWriteUnit   SysdOp = "write-unit"      // put the unit text in its file
	SysdDataDir     SysdOp = "create-data-dir" // make sure the data directory exists
	SysdReload      SysdOp = "daemon-reload"   // have the manager read the unit files again
	SysdEnableNow   SysdOp = "enable-now"      // start with the user manager from now on, and now
	SysdRestart     SysdOp = "restart"         // start again, with the binary that is on disk now
	SysdDisableNow  SysdOp = "disable-now"     // stop, and no longer start with the user manager
	SysdRemoveUnit  SysdOp = "remove-unit"     // delete the unit file
	SysdResetFailed SysdOp = "reset-failed"    // let a unit that gave up be started again
)

// SysdStep is one thing an install or an uninstall does, in order.
type SysdStep struct {
	Op SysdOp `json:"op"`
	// Path is the file or directory the step changes, for the steps about one.
	Path string `json:"path,omitempty"`
	// Text is the unit, for SysdWriteUnit.
	Text string `json:"text,omitempty"`
}

// UnitState is what the user manager reports about the unit.
type UnitState struct {
	Loaded  bool   `json:"loaded"`             // it knows the unit file
	Enabled bool   `json:"enabled"`            // it starts the unit with the user manager
	Active  string `json:"active"`             // active | inactive | failed | activating | deactivating
	Sub     string `json:"sub,omitempty"`      // running | dead | auto-restart | …
	MainPID int    `json:"main_pid,omitempty"` // the hearth serve process, while the unit is active
}

// Running reports whether hearth serve is up under the unit right now.
func (u UnitState) Running() bool { return u.Active == "active" }

// Failed reports whether the unit gave up: it will not try again by itself.
func (u UnitState) Failed() bool { return u.Active == "failed" }

// Describe is the state in systemctl's words, e.g. "active (running, PID 4242)".
func (u UnitState) Describe() string {
	s := u.Active
	if s == "" {
		s = "unknown"
	}
	if u.Sub == "" && u.MainPID == 0 {
		return s
	}
	s += " (" + u.Sub
	if u.MainPID > 0 {
		if u.Sub != "" {
			s += ", "
		}
		s += "PID " + strconv.Itoa(u.MainPID)
	}
	return s + ")"
}

// ParseProperties reads the KEY=value lines that `systemctl show` and
// `loginctl show-user` print. A property named twice keeps its last value.
func ParseProperties(out string) map[string]string {
	props := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "="); ok && k != "" {
			props[k] = v
		}
	}
	return props
}

// UnitStateOf turns those properties into a UnitState; a property systemd
// did not print is empty.
func UnitStateOf(props map[string]string) UnitState {
	pid, _ := strconv.Atoi(props["MainPID"])
	return UnitState{
		Loaded:  props["LoadState"] == "loaded",
		Enabled: strings.HasPrefix(props["UnitFileState"], "enabled"),
		Active:  props["ActiveState"],
		Sub:     props["SubState"],
		MainPID: pid,
	}
}

// ServerVersion is what GET /api/version answers: of the server that runs,
// or of the binary at hand.
type ServerVersion struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Same reports whether both are the same build.
func (v ServerVersion) Same(o ServerVersion) bool {
	return v.Version == o.Version && v.Commit == o.Commit
}

// String is the version, with the commit when it says more than the version does.
func (v ServerVersion) String() string {
	if v.Commit == "" || v.Commit == "none" || strings.Contains(v.Version, v.Commit) {
		return v.Version
	}
	return v.Version + " (" + v.Commit + ")"
}

// Sysd is the systemd user manager, loginctl and this machine's HTTP, as the
// service commands and the diagnostics need them. The CLI layer supplies the
// real one, tests a fake that notes every step.
type Sysd interface {
	// Available reports why the user manager cannot be used from here (not
	// Linux, no user session), nil when it can.
	Available(ctx context.Context) error
	// ReadUnit returns the unit file's path and text; exists is false, and
	// text empty, when there is none.
	ReadUnit() (path, text string, exists bool, err error)
	// Apply performs one step of a plan.
	Apply(ctx context.Context, step SysdStep) error
	// Unit is the user manager's view of the unit.
	Unit(ctx context.Context) (UnitState, error)
	// Linger reports whether this user's services keep running, and start at
	// boot, while nobody is logged in.
	Linger(ctx context.Context) (on bool, err error)
	// EnableLinger turns linger on for the current user as far as the system
	// allows without an administrator's password. Where it asks for one (an
	// ssh session, as a rule) the call fails and nothing changes.
	EnableLinger(ctx context.Context) error
	// Get fetches a URL from this machine, proxy settings ignored, and
	// returns the status and the body.
	Get(ctx context.Context, rawURL string) (status int, body []byte, err error)
}

// serverBase is where this machine reaches a server that listens on addr.
func serverBase(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		port = "7700"
	}
	return "http://" + net.JoinHostPort(config.LoopbackHost(addr), port)
}

// serverVersion asks the server on listen. Any failure means that no server
// is answering there; it is a fact, not an error of the caller.
func serverVersion(ctx context.Context, sysd Sysd, listen string) (ServerVersion, error) {
	base := serverBase(listen)
	status, _, err := sysd.Get(ctx, base+"/healthz")
	if err != nil {
		return ServerVersion{}, err
	}
	if status != http.StatusOK {
		return ServerVersion{}, fmt.Errorf("GET /healthz answered HTTP %d", status)
	}
	status, body, err := sysd.Get(ctx, base+"/api/version")
	if err != nil {
		return ServerVersion{}, err
	}
	if status != http.StatusOK {
		return ServerVersion{}, fmt.Errorf("GET /api/version answered HTTP %d", status)
	}
	var v ServerVersion
	if err := json.Unmarshal(body, &v); err != nil || v.Version == "" {
		return ServerVersion{}, fmt.Errorf("GET /api/version did not answer a version")
	}
	return v, nil
}

// InstallKind says why an install does what it does.
type InstallKind string

const (
	InstallFirst   InstallKind = "first"   // no unit yet: write it, enable and start it
	InstallChanged InstallKind = "changed" // the unit would differ: write it and restart
	InstallRestart InstallKind = "restart" // the unit is current, the running server is not: restart
	InstallStart   InstallKind = "start"   // the unit is current, but nothing runs under it: start it
	InstallCurrent InstallKind = "current" // the current server is running: nothing to do
)

// InstallPlan is what an install does, worked out before anything changes.
type InstallPlan struct {
	Kind     InstallKind `json:"kind"`
	Spec     UnitSpec    `json:"spec"`
	Unit     string      `json:"unit"` // the unit as this install writes it
	UnitPath string      `json:"unit_path"`
	Steps    []SysdStep  `json:"steps"`
	// State is the unit as the install found it.
	State UnitState `json:"state"`
	// RunningBefore is the server that answered before the install, if any.
	RunningBefore *ServerVersion `json:"running_before,omitempty"`
}

// InstallInput is what an install needs to know. Exe, DataDir and Self come
// from the binary at hand, so that an upgrade installs what was run.
type InstallInput struct {
	Exe     string
	DataDir string
	// Listen is the address to listen on; empty means the default. KeepListen
	// and KeepDataDir say that the flags were not given: the installed unit's
	// address and directory are then kept, so that a bare `hearth service
	// install` does not undo an earlier --listen 127.0.0.1:7700.
	Listen      string
	KeepListen  bool
	KeepDataDir bool
	Self        ServerVersion
	TempDirs    []string // directories a reboot or a cleanup empties
	DryRun      bool
	LANIPv4     func() string
	Hostname    func() string
}

// PlanInstall works out what `hearth service install` would do right now,
// changing nothing.
func PlanInstall(ctx context.Context, sysd Sysd, in InstallInput) (InstallPlan, error) {
	if err := sysd.Available(ctx); err != nil {
		return InstallPlan{}, err
	}
	if root := TempRootOf(in.Exe, in.TempDirs); root != "" {
		// The unit would name a file that the next reboot or cleanup may take
		// away; moving the user's binary is not Hearth's to do.
		return InstallPlan{}, herr.New("service_binary_in_tmp",
			"refusing to install "+in.Exe+": it is under the temporary directory "+root,
			"move the binary somewhere permanent first, e.g. mkdir -p ~/.local/bin && mv '"+in.Exe+"' ~/.local/bin/hearth, then run hearth service install again")
	}
	path, existing, exists, err := sysd.ReadUnit()
	if err != nil {
		return InstallPlan{}, herr.Wrap(err, "service_unit_unreadable", "cannot read "+path,
			"check that the directory belongs to you and is readable")
	}
	spec := UnitSpec{Exe: in.Exe, DataDir: in.DataDir, Listen: in.Listen}
	if exists {
		env := UnitEnv(existing)
		if in.KeepListen && env["HEARTH_LISTEN"] != "" {
			spec.Listen = env["HEARTH_LISTEN"]
		}
		if in.KeepDataDir && env["HEARTH_DATA_DIR"] != "" {
			spec.DataDir = env["HEARTH_DATA_DIR"]
		}
	}
	if spec.Listen == "" {
		spec.Listen = ServiceListen
	}
	unit, err := RenderUnit(spec)
	if err != nil {
		return InstallPlan{}, err
	}
	state, err := sysd.Unit(ctx)
	if err != nil {
		return InstallPlan{}, herr.Wrap(err, "service_state_unknown", "cannot ask systemd about "+UnitName, "")
	}
	p := InstallPlan{Spec: spec, Unit: unit, UnitPath: path, Steps: []SysdStep{}, State: state}
	// Before anything starts: the unit makes the data directory its one
	// writable place, and it has to exist when the unit does; and a unit
	// that gave up refuses to start until it is reset.
	prepare := func() []SysdStep {
		steps := []SysdStep{{Op: SysdDataDir, Path: spec.DataDir}}
		if state.Failed() {
			steps = append(steps, SysdStep{Op: SysdResetFailed})
		}
		return steps
	}
	switch {
	case !exists:
		p.Kind = InstallFirst
		p.Steps = append(prepare(), SysdStep{Op: SysdWriteUnit, Path: path, Text: unit}, SysdStep{Op: SysdReload}, SysdStep{Op: SysdEnableNow})
	case unit != existing:
		p.Kind = InstallChanged
		p.Steps = append(prepare(), SysdStep{Op: SysdWriteUnit, Path: path, Text: unit}, SysdStep{Op: SysdReload}, SysdStep{Op: SysdRestart})
	case !state.Running():
		p.Kind = InstallStart
		p.Steps = append(prepare(), SysdStep{Op: SysdEnableNow})
	default:
		// The unit is what this install would write. Whether the server
		// under it is this binary is a second question: replacing the binary
		// in place leaves the unit as it was, and the old server running.
		running, rerr := serverVersion(ctx, sysd, spec.Listen)
		if rerr == nil {
			p.RunningBefore = &running
		}
		if rerr == nil && running.Same(in.Self) {
			p.Kind = InstallCurrent
		} else {
			p.Kind = InstallRestart
			p.Steps = []SysdStep{{Op: SysdRestart}}
		}
	}
	return p, nil
}

// InstallReport is the outcome of an install: what it planned, and once it
// ran, what the service looks like now.
type InstallReport struct {
	Plan      InstallPlan    `json:"plan"`
	State     UnitState      `json:"state"`
	Running   *ServerVersion `json:"running,omitempty"` // the server that answered
	Self      ServerVersion  `json:"binary"`
	Addresses Addresses      `json:"addresses"`
	// Linger is nil when systemd could not say.
	Linger    *bool  `json:"linger,omitempty"`
	LingerErr string `json:"linger_error,omitempty"`
	// LingerTurnedOn is true when this install turned linger on: it was off,
	// and the system let Hearth turn it on without a password.
	LingerTurnedOn bool     `json:"linger_turned_on,omitempty"`
	Warnings       []string `json:"warnings,omitempty"`
}

// lingerTryTimeout bounds the attempt to turn linger on: a command that waits
// for a password nobody will type must not hold the install.
const lingerTryTimeout = 10 * time.Second

// Install makes hearth serve a systemd user service, or brings an installed
// one up to date: see PlanInstall for which. A dry run stops at the plan.
func Install(ctx context.Context, sysd Sysd, in InstallInput) (InstallReport, error) {
	plan, err := PlanInstall(ctx, sysd, in)
	if err != nil {
		return InstallReport{}, err
	}
	rep := InstallReport{Plan: plan, Self: in.Self, Addresses: AddressesOf(plan.Spec.Listen, in.LANIPv4, in.Hostname)}
	if in.DryRun || plan.Kind == InstallCurrent {
		// Nothing to start, so nothing to wait for: the plan found the server
		// running this very binary.
		rep.Running, rep.State = plan.RunningBefore, plan.State
		rep.Linger, rep.LingerErr = lingerOf(ctx, sysd)
		return rep, nil
	}
	for _, step := range plan.Steps {
		if err := sysd.Apply(ctx, step); err != nil {
			return rep, herr.Wrap(err, "service_step_failed", "installing "+UnitName+" did not get through",
				"the step that failed is in cause; for a systemctl step "+JournalCommand+" says why. Fix it and run hearth service install again")
		}
	}
	running, err := WaitReady(ctx, sysd, plan.Spec.Listen)
	if err != nil {
		return rep, err
	}
	state, err := sysd.Unit(ctx)
	if err != nil {
		return rep, herr.Wrap(err, "service_state_unknown", "cannot ask systemd about "+UnitName, "")
	}
	if !state.Running() {
		return rep, herr.New("service_not_running",
			"something answers on "+serverBase(plan.Spec.Listen)+", but "+UnitName+" is "+state.Describe(),
			"a hearth serve started outside systemd may own the port: stop it and run hearth service install again; "+JournalCommand+" shows the unit's own log")
	}
	rep.Running, rep.State = &running, state
	if !running.Same(in.Self) {
		rep.Warnings = append(rep.Warnings, i18n.T(i18n.Resolve(ctx, ""), "sysd.warn.runningDiff", running.String(), in.Self.String()))
	}
	rep.Linger, rep.LingerErr = lingerOf(ctx, sysd)
	rep.LingerTurnedOn = turnLingerOn(ctx, sysd, &rep)
	return rep, nil
}

// WaitReady waits until the server on listen answers /healthz, and it is the
// unit's own: running now, and the same process a moment later. It gives up
// early once the unit is in a state it will not leave by itself.
func WaitReady(ctx context.Context, sysd Sysd, listen string) (ServerVersion, error) {
	deadline := time.Now().Add(serviceStartTimeout)
	var (
		version  ServerVersion
		answered bool
		gaveUp   error
	)
loop:
	for {
		if !answered {
			if v, err := serverVersion(ctx, sysd, listen); err == nil {
				answered, version = true, v
			}
		}
		state, serr := sysd.Unit(ctx)
		switch {
		case serr != nil:
			// Nothing is known about the unit; the deadline decides.
		case state.Running() && answered:
			// It has to be the unit's own server a moment later too: one that
			// starts and exits again leaves the port to whatever else is
			// listening on it.
			pid := state.MainPID
			if pause(ctx, serviceSettle) != nil {
				break loop
			}
			if again, err := sysd.Unit(ctx); err == nil && again.Running() && (pid == 0 || again.MainPID == pid) {
				return version, nil
			}
			return ServerVersion{}, herr.New("service_not_healthy", UnitName+" starts and stops again",
				"most often another process owns the port; "+JournalCommand+" says why it stops")
		case answered && (state.Active == "inactive" || state.Sub == "auto-restart" || state.Failed()):
			// Something answers, and the unit is stopped, restarting over and
			// over, or has given up: it is not the server that did, and it
			// will not become it by itself.
			gaveUp = herr.New("service_not_running",
				"something answers on "+serverBase(listen)+", but "+UnitName+" is "+state.Describe(),
				"a hearth serve started outside systemd may own the port: stop it and run hearth service install again; "+JournalCommand+" shows the unit's own log")
			break loop
		case state.Failed():
			// A unit that gave up does not try again.
			break loop
		}
		if !time.Now().Before(deadline) || pause(ctx, servicePollEvery) != nil {
			break
		}
	}
	if gaveUp != nil {
		return ServerVersion{}, gaveUp
	}
	state, _ := sysd.Unit(context.WithoutCancel(ctx))
	notHealthy := herr.New("service_not_healthy",
		fmt.Sprintf("no server answered on %s/healthz; %s is %s", serverBase(listen), UnitName, state.Describe()),
		JournalCommand+" shows why it does not start; fix the cause and run hearth service install again")
	if err := ctx.Err(); err != nil {
		// Cut short, before there was time to tell.
		return ServerVersion{}, herr.Wrap(err, notHealthy.Code, notHealthy.Message, notHealthy.FixHint)
	}
	return ServerVersion{}, notHealthy
}

// pause waits for d, or until ctx is done.
func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// LingerNote says what linger means on this machine, and how to turn it on.
// queryErr is why systemd could not say, "" when it could.
func LingerNote(on bool, queryErr string) string {
	return LingerNoteLoc(i18n.DefaultLocale, on, queryErr)
}

// LingerNoteLoc returns the localized linger explanation.
func LingerNoteLoc(loc i18n.Locale, on bool, queryErr string) string {
	switch {
	case queryErr != "":
		return i18n.T(loc, "sysd.linger.err", queryErr, LingerCommand)
	case on:
		return i18n.T(loc, "sysd.linger.on")
	}
	return i18n.T(loc, "sysd.linger.off", LingerCommand)
}

// lingerOf asks about linger; not being able to is not worth failing over.
func lingerOf(ctx context.Context, sysd Sysd) (*bool, string) {
	on, err := sysd.Linger(ctx)
	if err != nil {
		return nil, err.Error()
	}
	return &on, ""
}

// turnLingerOn turns linger on for the user when it is off, and reports
// whether it is on now because of that. Without linger the user manager, and
// hearth with it, ends with the last login — the whole session of an install
// made over ssh. The system may ask for an administrator's password, which
// this command cannot give: a refusal is not a failure of the install, the
// note at its end then says what to run. rep is brought up to date.
func turnLingerOn(ctx context.Context, sysd Sysd, rep *InstallReport) bool {
	if rep.Linger == nil || *rep.Linger {
		return false
	}
	try, cancel := context.WithTimeout(ctx, lingerTryTimeout)
	defer cancel()
	if err := sysd.EnableLinger(try); err != nil {
		return false
	}
	on, queryErr := lingerOf(ctx, sysd)
	rep.LingerErr = queryErr
	if queryErr != "" {
		return false
	}
	rep.Linger = on
	return on != nil && *on
}

// UninstallReport is the outcome of an uninstall.
type UninstallReport struct {
	// Installed was true when there was a unit file to remove.
	Installed bool       `json:"installed"`
	UnitPath  string     `json:"unit_path,omitempty"`
	Spec      *UnitSpec  `json:"spec,omitempty"` // what the removed unit said
	State     UnitState  `json:"state"`          // before the uninstall
	Steps     []SysdStep `json:"steps"`
	// DataDir is the directory the uninstall left alone.
	DataDir string `json:"data_dir"`
}

// Uninstall stops the service, takes it out of the user manager and deletes
// the unit file. The data directory stays: it is the user's, and deleting it
// is not something an uninstall should do on its own.
func Uninstall(ctx context.Context, sysd Sysd, dataDir string) (UninstallReport, error) {
	if err := sysd.Available(ctx); err != nil {
		return UninstallReport{}, err
	}
	path, text, exists, err := sysd.ReadUnit()
	if err != nil {
		return UninstallReport{}, herr.Wrap(err, "service_unit_unreadable", "cannot read "+path,
			"check that the directory belongs to you and is readable")
	}
	rep := UninstallReport{Installed: exists, UnitPath: path, Steps: []SysdStep{}, DataDir: dataDir}
	if exists {
		if spec, err := SpecOf(text); err == nil && spec.DataDir != "" {
			rep.Spec, rep.DataDir = &spec, spec.DataDir
		}
	}
	state, err := sysd.Unit(ctx)
	if err != nil {
		return rep, herr.Wrap(err, "service_state_unknown", "cannot ask systemd about "+UnitName, "")
	}
	rep.State = state
	// A unit file that was deleted by hand can still be loaded, and running.
	if !exists && !state.Loaded {
		return rep, nil
	}
	rep.Steps = append(rep.Steps,
		SysdStep{Op: SysdDisableNow},
		SysdStep{Op: SysdRemoveUnit, Path: path},
		SysdStep{Op: SysdReload},
	)
	if state.Failed() {
		rep.Steps = append(rep.Steps, SysdStep{Op: SysdResetFailed})
	}
	for _, step := range rep.Steps {
		if err := sysd.Apply(ctx, step); err != nil {
			return rep, herr.Wrap(err, "service_step_failed", "uninstalling "+UnitName+" did not get through",
				"the step that failed is in cause; fix it and run hearth service uninstall again")
		}
	}
	return rep, nil
}

// ServiceStatus is everything `hearth service status` has to say.
type ServiceStatus struct {
	Installed bool      `json:"installed"`
	UnitPath  string    `json:"unit_path,omitempty"`
	Spec      *UnitSpec `json:"spec,omitempty"` // what the installed unit says
	State     UnitState `json:"state"`
	// Health is ok, unreachable, or the status /healthz answered with.
	Health    string         `json:"health"`
	Running   *ServerVersion `json:"running,omitempty"` // nil when no server answered
	Binary    ServerVersion  `json:"binary"`
	Addresses *Addresses     `json:"addresses,omitempty"`
	// Linger is nil when systemd could not say.
	Linger    *bool  `json:"linger,omitempty"`
	LingerErr string `json:"linger_error,omitempty"`
	// DataDir is where the data is, or would be.
	DataDir string `json:"data_dir"`
	// Notes is what deserves attention, in the order to deal with it.
	Notes []string `json:"notes,omitempty"`
}

// StatusInput is what status needs to know about the binary at hand.
type StatusInput struct {
	Exe     string
	DataDir string // where the data is when the unit does not say
	Self    ServerVersion
	// LANIPv4 returns this machine's address on its LAN, "" when it has
	// none; Hostname its name. Either may be nil.
	LANIPv4  func() string
	Hostname func() string
}

// Status reports the service as it is: the unit, the server, the data
// directory, linger. Not being installed is a fact, not an error.
func Status(ctx context.Context, sysd Sysd, in StatusInput) (ServiceStatus, error) {
	if err := sysd.Available(ctx); err != nil {
		return ServiceStatus{}, err
	}
	path, text, exists, err := sysd.ReadUnit()
	if err != nil {
		return ServiceStatus{}, herr.Wrap(err, "service_unit_unreadable", "cannot read "+path,
			"check that the directory belongs to you and is readable")
	}
	out := ServiceStatus{Installed: exists, UnitPath: path, Binary: in.Self, DataDir: in.DataDir, Health: "unreachable"}
	state, err := sysd.Unit(ctx)
	if err != nil {
		return out, herr.Wrap(err, "service_state_unknown", "cannot ask systemd about "+UnitName, "")
	}
	out.State = state
	out.Linger, out.LingerErr = lingerOf(ctx, sysd)
	loc := i18n.Resolve(ctx, "")
	if !exists {
		if state.Running() {
			out.Notes = []string{i18n.T(loc, "sysd.note.orphanRunning")}
			return out, nil
		}
		out.Notes = []string{i18n.T(loc, "sysd.note.notInstalled")}
		return out, nil
	}
	spec, err := SpecOf(text)
	if err != nil {
		return out, err
	}
	if spec.DataDir == "" {
		// The unit leaves the directory to the binary's default.
		spec.DataDir = in.DataDir
	}
	out.Spec, out.DataDir = &spec, spec.DataDir
	a := AddressesOf(spec.Listen, in.LANIPv4, in.Hostname)
	out.Addresses = &a
	out.Health = healthOf(ctx, sysd, spec.Listen)
	if v, err := serverVersion(ctx, sysd, spec.Listen); err == nil {
		out.Running = &v
	}
	out.Notes = statusNotes(loc, out, in)
	return out, nil
}

// healthOf asks /healthz once: ok, unreachable, or the status it answered with.
func healthOf(ctx context.Context, sysd Sysd, listen string) string {
	status, _, err := sysd.Get(ctx, serverBase(listen)+"/healthz")
	switch {
	case err != nil:
		return "unreachable"
	case status == http.StatusOK:
		return "ok"
	}
	return "http " + strconv.Itoa(status)
}

// statusNotes lists what is off about the service, most pressing first, and
// nothing when everything is as an install leaves it.
func statusNotes(loc i18n.Locale, st ServiceStatus, in StatusInput) []string {
	var notes []string
	spec := *st.Spec
	switch {
	case st.Running == nil && st.State.Running():
		notes = append(notes, i18n.T(loc, "sysd.note.healthUnreachable", serverBase(spec.Listen)))
	case st.Running == nil && st.State.Failed():
		notes = append(notes, i18n.T(loc, "sysd.note.failed", JournalCommand))
	case st.Running == nil && !st.State.Loaded:
		notes = append(notes, i18n.T(loc, "sysd.note.notLoaded"))
	case st.Running == nil:
		notes = append(notes, i18n.T(loc, "sysd.note.stopped"))
	case !st.Running.Same(in.Self) && spec.Exe == in.Exe:
		notes = append(notes, i18n.T(loc, "sysd.note.oldRunning", st.Running.String(), in.Self.String()))
	case !st.Running.Same(in.Self):
		notes = append(notes, i18n.T(loc, "sysd.note.diffExeRunning", st.Running.String(), spec.Exe, in.Exe, in.Self.String()))
	case spec.Exe != in.Exe:
		notes = append(notes, i18n.T(loc, "sysd.note.diffExe", spec.Exe, in.Exe))
	}
	if !st.State.Enabled {
		notes = append(notes, i18n.T(loc, "sysd.note.notEnabled"))
	}
	if st.Linger == nil || !*st.Linger {
		notes = append(notes, LingerNoteLoc(loc, st.Linger != nil && *st.Linger, st.LingerErr))
	}
	return notes
}
