package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
)

// Paths and addresses of these tests are /home/you and the documentation
// range 192.0.2.0/24: no test names a real machine.
const (
	testExe      = "/home/you/.local/bin/hearth"
	testDataDir  = "/home/you/.local/share/hearth"
	testUnitPath = "/home/you/.config/systemd/user/hearth.service"
)

var testSelf = ServerVersion{Version: "v0.1.0", Commit: "aaa1111"}

// fakeSysd is Sysd in a test: a unit file, what the user manager says, the
// HTTP answers, and every step it was asked to do.
type fakeSysd struct {
	available  error
	unitPath   string
	unitText   string
	unitExists bool
	unitReads  int
	// unitAt is the state at the n-th reading; past its end, or when nil: state.
	unitAt    map[int]UnitState
	state     UnitState
	unitErr   error
	linger    bool
	lingerErr error
	// lingerAllowed makes EnableLinger turn linger on, as on a desktop
	// session; without it the attempt is counted and refused, as over ssh.
	lingerAllowed bool
	lingerTries   int
	// routes answers HTTP by path with a body; a path not in it gets no answer.
	routes map[string]string
	// silent is how many requests go unanswered first: the server starting up.
	silent int
	gets   int
	urls   []string
	steps  []SysdStep
	// failOn makes the step with this op fail with fail.
	failOn SysdOp
	fail   error
	// stateAfter is what the manager reports once the step with that op ran.
	stateAfter map[SysdOp]UnitState
}

func newFakeSysd() *fakeSysd { return &fakeSysd{unitPath: testUnitPath} }

// serving makes a server answer on the usual port, built as v.
func (f *fakeSysd) serving(v ServerVersion) {
	f.routes = map[string]string{
		"/healthz":     `{"status":"ok"}`,
		"/api/version": fmt.Sprintf(`{"version":%q,"commit":%q,"go":"go1.27"}`, v.Version, v.Commit),
	}
}

// withUnit gives the fake a unit written for spec; what the user manager
// makes of it is left to the test.
func (f *fakeSysd) withUnit(t *testing.T, spec UnitSpec) string {
	t.Helper()
	unit, err := RenderUnit(spec)
	if err != nil {
		t.Fatal(err)
	}
	f.unitText, f.unitExists = unit, true
	return unit
}

// installed is withUnit with a user manager that loaded, enabled and runs it.
func (f *fakeSysd) installed(t *testing.T, spec UnitSpec) {
	t.Helper()
	f.withUnit(t, spec)
	f.state = UnitState{Loaded: true, Enabled: true, Active: "active", Sub: "running", MainPID: 4242}
}

func (f *fakeSysd) Available(context.Context) error { return f.available }

func (f *fakeSysd) ReadUnit() (string, string, bool, error) {
	return f.unitPath, f.unitText, f.unitExists, nil
}

func (f *fakeSysd) Apply(_ context.Context, step SysdStep) error {
	f.steps = append(f.steps, step)
	if step.Op == f.failOn {
		return f.fail
	}
	if s, ok := f.stateAfter[step.Op]; ok {
		f.state = s
	}
	return nil
}

func (f *fakeSysd) Unit(context.Context) (UnitState, error) {
	f.unitReads++
	if s, ok := f.unitAt[f.unitReads]; ok {
		return s, nil
	}
	return f.state, f.unitErr
}

func (f *fakeSysd) Linger(context.Context) (bool, error) { return f.linger, f.lingerErr }

func (f *fakeSysd) EnableLinger(context.Context) error {
	f.lingerTries++
	if !f.lingerAllowed {
		return errors.New("loginctl enable-linger you: Interactive authentication required")
	}
	f.linger = true
	return nil
}

func (f *fakeSysd) Get(_ context.Context, rawURL string) (int, []byte, error) {
	f.gets++
	f.urls = append(f.urls, rawURL)
	if f.gets <= f.silent {
		return 0, nil, errors.New("dial tcp: connection refused")
	}
	u, _ := url.Parse(rawURL)
	body, ok := f.routes[u.Path]
	if !ok {
		return 0, nil, errors.New("dial tcp: connection refused")
	}
	return 200, []byte(body), nil
}

func defaultSpec() UnitSpec {
	return UnitSpec{Exe: testExe, DataDir: testDataDir, Listen: ServiceListen}
}

func installIn() InstallInput {
	return InstallInput{
		Exe: testExe, DataDir: testDataDir, KeepListen: true, KeepDataDir: true, Self: testSelf,
		TempDirs: []string{"/tmp", "/var/tmp"},
		LANIPv4:  func() string { return "192.0.2.10" },
		Hostname: func() string { return "box" },
	}
}

// ops is the order of a plan's steps, by kind.
func ops(steps []SysdStep) []SysdOp {
	out := make([]SysdOp, len(steps))
	for i, s := range steps {
		out[i] = s.Op
	}
	return out
}

func sameOps(got []SysdStep, want ...SysdOp) bool {
	if len(got) != len(want) {
		return false
	}
	for i, op := range want {
		if got[i].Op != op {
			return false
		}
	}
	return true
}

func TestRenderUnit(t *testing.T) {
	got, err := RenderUnit(defaultSpec())
	if err != nil {
		t.Fatal(err)
	}
	want := `[Unit]
Description=Hearth home screen

[Service]
ExecStart=/home/you/.local/bin/hearth serve
Environment=HEARTH_LISTEN=0.0.0.0:7700
Environment=HEARTH_DATA_DIR=/home/you/.local/share/hearth
Restart=on-failure
RestartSec=5
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ReadWritePaths=/home/you/.local/share/hearth

[Install]
WantedBy=default.target
`
	if got != want {
		t.Fatalf("unit =\n%s\nwant\n%s", got, want)
	}
	// The sandbox is the unit's, not the data directory's: another directory
	// changes one line and no other.
	other, err := RenderUnit(UnitSpec{Exe: "/opt/hearth/bin/hearth", DataDir: "/srv/hearth", Listen: "127.0.0.1:7701"})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range hardening("/srv/hearth") {
		if !strings.Contains(other, line+"\n") {
			t.Errorf("another data directory lost %q:\n%s", line, other)
		}
	}
	if !strings.Contains(other, "ReadWritePaths=/srv/hearth\n") {
		t.Errorf("the writable directory is not the data directory:\n%s", other)
	}
}

func TestUnitSpecValidate(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec UnitSpec
		code string
	}{
		{"relative binary", UnitSpec{Exe: "hearth", DataDir: testDataDir, Listen: ServiceListen}, "service_bad_path"},
		{"binary with a space", UnitSpec{Exe: "/home/you/my bin/hearth", DataDir: testDataDir, Listen: ServiceListen}, "service_bad_path"},
		{"binary with a quote", UnitSpec{Exe: `/home/you/bob's/hearth`, DataDir: testDataDir, Listen: ServiceListen}, "service_bad_path"},
		{"binary with %", UnitSpec{Exe: "/home/you/100%/hearth", DataDir: testDataDir, Listen: ServiceListen}, "service_bad_path"},
		{"binary with $", UnitSpec{Exe: "/home/you/$HOME/hearth", DataDir: testDataDir, Listen: ServiceListen}, "service_bad_path"},
		{"relative data dir", UnitSpec{Exe: testExe, DataDir: "data", Listen: ServiceListen}, "invalid_argument"},
		{"data dir with a newline", UnitSpec{Exe: testExe, DataDir: "/srv/hearth\nx", Listen: ServiceListen}, "service_bad_path"},
		{"no port", UnitSpec{Exe: testExe, DataDir: testDataDir, Listen: "0.0.0.0"}, "invalid_listen"},
		{"port zero", UnitSpec{Exe: testExe, DataDir: testDataDir, Listen: "0.0.0.0:0"}, "invalid_listen"},
		{"port too large", UnitSpec{Exe: testExe, DataDir: testDataDir, Listen: "0.0.0.0:77000"}, "invalid_listen"},
		{"named port", UnitSpec{Exe: testExe, DataDir: testDataDir, Listen: "0.0.0.0:http"}, "invalid_listen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := errCode(tc.spec.Validate()); got != tc.code {
				t.Errorf("code = %q, want %q", got, tc.code)
			}
			if _, err := RenderUnit(tc.spec); err == nil {
				t.Error("RenderUnit wrote a unit for a spec that does not validate")
			}
		})
	}
	// Every shape an install may be asked for.
	for _, listen := range []string{ServiceListen, "127.0.0.1:7700", "192.0.2.10:7701", "[::]:7700", ":7700"} {
		spec := defaultSpec()
		spec.Listen = listen
		if err := spec.Validate(); err != nil {
			t.Errorf("%s: %v", listen, err)
		}
	}
	if err := (UnitSpec{Exe: testExe, DataDir: "/srv/héarth", Listen: ServiceListen}).Validate(); err != nil {
		t.Errorf("a path outside ASCII is fine: %v", err)
	}
}

func TestUnitEnvAndSpecOf(t *testing.T) {
	unit, err := RenderUnit(defaultSpec())
	if err != nil {
		t.Fatal(err)
	}
	env := UnitEnv(unit)
	if env["HEARTH_LISTEN"] != "0.0.0.0:7700" || env["HEARTH_DATA_DIR"] != testDataDir || len(env) != 2 {
		t.Errorf("env = %v", env)
	}
	spec, err := SpecOf(unit)
	if err != nil || spec != defaultSpec() {
		t.Fatalf("SpecOf = %+v, %v", spec, err)
	}
	// What systemd prints back is not what was written; only the lines are.
	handwritten := "# a unit kept by hand\n[Unit]\nDescription=x\n[Service]\nEnvironment=\"HEARTH_LISTEN=127.0.0.1:7700\"\nExecStart=/opt/hearth serve --log-level debug\n"
	env = UnitEnv(handwritten)
	if env["HEARTH_LISTEN"] != "127.0.0.1:7700" || len(env) != 1 {
		t.Errorf("env = %v", env)
	}
	spec, err = SpecOf(handwritten)
	// Without the variable the binary listens where it does by default.
	if err != nil || spec != (UnitSpec{Exe: "/opt/hearth", Listen: "127.0.0.1:7700"}) {
		t.Errorf("SpecOf = %+v, %v", spec, err)
	}
	if _, err := SpecOf("[Service]\nEnvironment=HEARTH_LISTEN=0.0.0.0:7700\n"); errCode(err) != "service_unit_unknown" {
		t.Errorf("a unit without ExecStart: %v", err)
	}
}

func TestTempRootOf(t *testing.T) {
	roots := []string{"/tmp", "/var/tmp", "/run/user/1000"}
	for _, tc := range []struct {
		path, want string
	}{
		{"/tmp/hearth", "/tmp"},
		{"/tmp/x/y/hearth", "/tmp"},
		{"/tmp", "/tmp"},
		{"/tmp/hearth/", "/tmp"},
		{"/run/user/1000/dl/hearth", "/run/user/1000"},
		{"/home/you/.local/bin/hearth", ""},
		{"/tmpx/hearth", ""},
		{"/var/tmpdir/hearth", ""},
	} {
		if got := TempRootOf(tc.path, roots); got != tc.want {
			t.Errorf("TempRootOf(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
	if TempRootOf("/tmp/hearth", nil) != "" || TempRootOf("/tmp/hearth", []string{""}) != "" {
		t.Error("no roots means nothing is temporary")
	}
}

// What `systemctl --user show hearth.service -p …` prints, in the cases an
// install tells apart.
const (
	showRunning    = "LoadState=loaded\nUnitFileState=enabled\nActiveState=active\nSubState=running\nMainPID=4242\n"
	showStopped    = "LoadState=loaded\nUnitFileState=disabled\nActiveState=inactive\nSubState=dead\nMainPID=0\n"
	showFailed     = "LoadState=loaded\nUnitFileState=enabled\nActiveState=failed\nSubState=failed\nMainPID=0\n"
	showRestarting = "LoadState=loaded\nUnitFileState=enabled\nActiveState=activating\nSubState=auto-restart\nMainPID=0\n"
	showMissing    = "LoadState=not-found\nUnitFileState=\nActiveState=inactive\nSubState=dead\nMainPID=0\n"
)

func TestUnitStateOf(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  string
		want UnitState
	}{
		{"running", showRunning, UnitState{Loaded: true, Enabled: true, Active: "active", Sub: "running", MainPID: 4242}},
		{"stopped", showStopped, UnitState{Loaded: true, Active: "inactive", Sub: "dead"}},
		{"failed", showFailed, UnitState{Loaded: true, Enabled: true, Active: "failed", Sub: "failed"}},
		{"restarting", showRestarting, UnitState{Loaded: true, Enabled: true, Active: "activating", Sub: "auto-restart"}},
		{"missing", showMissing, UnitState{Active: "inactive", Sub: "dead"}},
		{"nothing", "", UnitState{}},
		{"enabled for this boot only", "LoadState=loaded\nUnitFileState=enabled-runtime\nActiveState=active\n", UnitState{Loaded: true, Enabled: true, Active: "active"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := UnitStateOf(ParseProperties(tc.out)); got != tc.want {
				t.Errorf("UnitStateOf = %+v, want %+v", got, tc.want)
			}
		})
	}
	// The properties come in systemd's order, not in the order asked for.
	p := ParseProperties("Version=249\nLinger=no\nFrameType=\n=nowhere\nno equal sign\n")
	if p["Version"] != "249" || p["Linger"] != "no" || p["FrameType"] != "" || len(p) != 3 {
		t.Errorf("ParseProperties = %v", p)
	}
}

func TestUnitStateDescribe(t *testing.T) {
	for _, tc := range []struct {
		state UnitState
		want  string
	}{
		{UnitState{Active: "active", Sub: "running", MainPID: 4242}, "active (running, PID 4242)"},
		{UnitState{Active: "active", MainPID: 7}, "active (PID 7)"},
		{UnitState{Active: "inactive", Sub: "dead"}, "inactive (dead)"},
		{UnitState{Active: "failed"}, "failed"},
		{UnitState{}, "unknown"},
	} {
		if got := tc.state.Describe(); got != tc.want {
			t.Errorf("Describe = %q, want %q", got, tc.want)
		}
	}
	if !(UnitState{Active: "active"}).Running() || (UnitState{Active: "activating"}).Running() {
		t.Error("only active is running")
	}
	if !(UnitState{Active: "failed"}).Failed() || (UnitState{Active: "inactive"}).Failed() {
		t.Error("only failed has given up")
	}
}

func TestServerVersion(t *testing.T) {
	for _, tc := range []struct {
		v    ServerVersion
		want string
	}{
		{ServerVersion{Version: "v0.1.0", Commit: "aaa1111"}, "v0.1.0 (aaa1111)"},
		{ServerVersion{Version: "v0.1.0", Commit: "none"}, "v0.1.0"},
		{ServerVersion{Version: "ffa0bd6", Commit: "ffa0bd6"}, "ffa0bd6"},
		{ServerVersion{Version: "v0.1.0-3-gabc1234-dirty", Commit: "abc1234"}, "v0.1.0-3-gabc1234-dirty"},
	} {
		if got := tc.v.String(); got != tc.want {
			t.Errorf("String = %q, want %q", got, tc.want)
		}
	}
	if !testSelf.Same(ServerVersion{Version: "v0.1.0", Commit: "aaa1111"}) || testSelf.Same(ServerVersion{Version: "v0.1.0", Commit: "bbb2222"}) {
		t.Error("Same compares the version and the commit")
	}
}

func TestLingerNote(t *testing.T) {
	for _, tc := range []struct {
		on    bool
		err   string
		has   []string
		lacks []string
	}{
		{on: true, has: []string{"已开启"}, lacks: []string{LingerCommand}},
		{has: []string{"没有开启", "退出登录后（包括 SSH 会话结束）服务很快就会停止", "开机也不会自动启动", LingerCommand}},
		{err: "loginctl: boom", has: []string{"查不到", "loginctl: boom", LingerCommand}},
	} {
		note := LingerNote(tc.on, tc.err)
		for _, s := range tc.has {
			if !strings.Contains(note, s) {
				t.Errorf("%q lacks %q", note, s)
			}
		}
		for _, s := range tc.lacks {
			if strings.Contains(note, s) {
				t.Errorf("%q must not have %q", note, s)
			}
		}
	}
}

func TestPlanInstall(t *testing.T) {
	narrow := defaultSpec()
	narrow.Listen, narrow.DataDir = "127.0.0.1:7700", "/srv/hearth"
	for _, tc := range []struct {
		name     string
		setUp    func(t *testing.T, f *fakeSysd)
		change   func(in *InstallInput)
		wantKind InstallKind
		wantOps  []SysdOp
		wantCode string
		wantSpec *UnitSpec
	}{
		{
			name: "first install", wantKind: InstallFirst,
			wantOps: []SysdOp{SysdDataDir, SysdWriteUnit, SysdReload, SysdEnableNow},
		},
		{
			name:     "first install over a unit that gave up",
			setUp:    func(_ *testing.T, f *fakeSysd) { f.state = UnitStateOf(ParseProperties(showFailed)) },
			wantKind: InstallFirst,
			wantOps:  []SysdOp{SysdDataDir, SysdResetFailed, SysdWriteUnit, SysdReload, SysdEnableNow},
		},
		{
			name:     "a flag widens the installed address",
			setUp:    func(t *testing.T, f *fakeSysd) { f.installed(t, narrow) },
			change:   func(in *InstallInput) { in.Listen, in.KeepListen = ServiceListen, false },
			wantKind: InstallChanged,
			wantOps:  []SysdOp{SysdDataDir, SysdWriteUnit, SysdReload, SysdRestart},
			wantSpec: &UnitSpec{Exe: testExe, DataDir: "/srv/hearth", Listen: ServiceListen},
		},
		{
			name:     "a bare install keeps the installed address and directory",
			setUp:    func(t *testing.T, f *fakeSysd) { f.installed(t, narrow); f.serving(testSelf) },
			wantKind: InstallCurrent, wantSpec: &narrow,
		},
		{
			name: "the binary was replaced in place",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.installed(t, defaultSpec())
				f.serving(ServerVersion{Version: "v0.0.9", Commit: "0009999"})
			},
			wantKind: InstallRestart, wantOps: []SysdOp{SysdRestart},
		},
		{
			name: "installed, but stopped",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.withUnit(t, defaultSpec())
				f.state = UnitStateOf(ParseProperties(showStopped))
			},
			wantKind: InstallStart,
			wantOps:  []SysdOp{SysdDataDir, SysdEnableNow},
		},
		{
			name: "installed, but it gave up",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.withUnit(t, defaultSpec())
				f.state = UnitStateOf(ParseProperties(showFailed))
			},
			wantKind: InstallStart,
			wantOps:  []SysdOp{SysdDataDir, SysdResetFailed, SysdEnableNow},
		},
		{
			name:     "nothing answers under a running unit",
			setUp:    func(t *testing.T, f *fakeSysd) { f.installed(t, defaultSpec()) },
			wantKind: InstallRestart, wantOps: []SysdOp{SysdRestart},
		},
		{
			name:     "binary in a temporary directory",
			change:   func(in *InstallInput) { in.Exe = "/var/tmp/dl/hearth" },
			wantCode: "service_binary_in_tmp",
		},
		{
			name: "not linux",
			setUp: func(_ *testing.T, f *fakeSysd) {
				f.available = herr.New("service_unsupported", "hearth service needs systemd user services, which only Linux has", "start hearth serve instead")
			},
			wantCode: "service_unsupported",
		},
		{
			name: "bad --listen", change: func(in *InstallInput) { in.Listen, in.KeepListen = "0.0.0.0", false },
			wantCode: "invalid_listen",
		},
		{
			name: "data directory with a space", change: func(in *InstallInput) { in.DataDir, in.KeepDataDir = "/home/you/my data", false },
			wantCode: "service_bad_path",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSysd()
			if tc.setUp != nil {
				tc.setUp(t, f)
			}
			in := installIn()
			if tc.change != nil {
				tc.change(&in)
			}
			p, err := PlanInstall(bg, f, in)
			if tc.wantCode != "" {
				if errCode(err) != tc.wantCode {
					t.Fatalf("err = %v, want %s", err, tc.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.Kind != tc.wantKind {
				t.Errorf("kind = %s, want %s", p.Kind, tc.wantKind)
			}
			if !sameOps(p.Steps, tc.wantOps...) {
				t.Errorf("steps = %v, want %v", ops(p.Steps), tc.wantOps)
			}
			if p.UnitPath != testUnitPath {
				t.Errorf("unit path = %q", p.UnitPath)
			}
			if want, _ := RenderUnit(p.Spec); p.Unit != want {
				t.Errorf("the plan's unit is not the one for its spec:\n%s", p.Unit)
			}
			for _, s := range p.Steps {
				switch s.Op {
				case SysdWriteUnit:
					if s.Path != testUnitPath || s.Text != p.Unit {
						t.Errorf("write step = %+v", s)
					}
				case SysdDataDir:
					if s.Path != p.Spec.DataDir {
						t.Errorf("data dir step = %+v", s)
					}
				}
			}
			if tc.wantSpec != nil && p.Spec != *tc.wantSpec {
				t.Errorf("spec = %+v, want %+v", p.Spec, *tc.wantSpec)
			}
			if len(f.steps) != 0 {
				t.Errorf("planning changed something: %v", ops(f.steps))
			}
		})
	}

	t.Run("the version seen before a restart is kept", func(t *testing.T) {
		f := newFakeSysd()
		f.installed(t, defaultSpec())
		old := ServerVersion{Version: "v0.0.9", Commit: "0009999"}
		f.serving(old)
		p, err := PlanInstall(bg, f, installIn())
		if err != nil || p.RunningBefore == nil || !p.RunningBefore.Same(old) {
			t.Fatalf("plan = %+v, %v", p, err)
		}
	})
}

func TestInstallFirstRun(t *testing.T) {
	f := newFakeSysd()
	f.serving(testSelf)
	f.silent = 2                                                                                  // the server takes two polls to come up
	f.stateAfter = map[SysdOp]UnitState{SysdEnableNow: UnitStateOf(ParseProperties(showRunning))} // and the unit is up by then
	rep, err := Install(bg, f, installIn())
	if err != nil {
		t.Fatal(err)
	}
	if !sameOps(f.steps, SysdDataDir, SysdWriteUnit, SysdReload, SysdEnableNow) {
		t.Errorf("steps = %v", ops(f.steps))
	}
	if rep.Plan.Kind != InstallFirst || rep.Running == nil || !rep.Running.Same(testSelf) {
		t.Errorf("report = %+v", rep)
	}
	if rep.State.MainPID != 4242 || !rep.State.Enabled {
		t.Errorf("state = %+v", rep.State)
	}
	if rep.Linger == nil || *rep.Linger || rep.LingerErr != "" {
		t.Errorf("linger = %v %q", rep.Linger, rep.LingerErr)
	}
	// Linger was off, so the install tried to turn it on; the system refused,
	// which is not the install's failure.
	if f.lingerTries != 1 || rep.LingerTurnedOn {
		t.Errorf("linger tries = %d, turned on = %v", f.lingerTries, rep.LingerTurnedOn)
	}
	// The LAN address comes first, this machine's own last.
	if a := rep.Addresses; !a.LanReachable || len(a.LanAddresses) != 2 || a.LanAddresses[0] != "http://192.0.2.10:7700/" || a.Host != "127.0.0.1:7700" {
		t.Errorf("addresses = %+v", a)
	}
	if len(rep.Warnings) != 0 {
		t.Errorf("warnings = %v", rep.Warnings)
	}
}

// An install on a machine where linger is off tries to turn it on once, so
// that the service does not end with the login it was installed from. Where
// the system asks for a password the install still ends well and its note
// says what to run; where linger is on, or nothing is installed, nothing is
// tried.
func TestInstallTurnsLingerOn(t *testing.T) {
	firstInstall := func(t *testing.T) *fakeSysd {
		t.Helper()
		f := newFakeSysd()
		f.serving(testSelf)
		f.stateAfter = map[SysdOp]UnitState{SysdEnableNow: UnitStateOf(ParseProperties(showRunning))}
		return f
	}
	t.Run("the system lets it", func(t *testing.T) {
		f := firstInstall(t)
		f.lingerAllowed = true
		rep, err := Install(bg, f, installIn())
		if err != nil {
			t.Fatal(err)
		}
		if f.lingerTries != 1 || rep.Linger == nil || !*rep.Linger || rep.LingerErr != "" || !rep.LingerTurnedOn {
			t.Fatalf("tries = %d, linger = %v %q, turned on = %v", f.lingerTries, rep.Linger, rep.LingerErr, rep.LingerTurnedOn)
		}
	})
	t.Run("the system asks for a password", func(t *testing.T) {
		f := firstInstall(t)
		rep, err := Install(bg, f, installIn())
		if err != nil {
			t.Fatal(err)
		}
		if f.lingerTries != 1 || rep.Linger == nil || *rep.Linger || rep.LingerErr != "" || rep.LingerTurnedOn {
			t.Fatalf("tries = %d, linger = %v %q, turned on = %v", f.lingerTries, rep.Linger, rep.LingerErr, rep.LingerTurnedOn)
		}
	})
	t.Run("already on", func(t *testing.T) {
		f := firstInstall(t)
		f.linger = true
		rep, err := Install(bg, f, installIn())
		if err != nil {
			t.Fatal(err)
		}
		if f.lingerTries != 0 || rep.Linger == nil || !*rep.Linger || rep.LingerTurnedOn {
			t.Fatalf("tries = %d, linger = %v, turned on = %v", f.lingerTries, rep.Linger, rep.LingerTurnedOn)
		}
	})
	t.Run("systemd could not say", func(t *testing.T) {
		f := firstInstall(t)
		f.lingerErr = errors.New("loginctl: boom")
		rep, err := Install(bg, f, installIn())
		if err != nil {
			t.Fatal(err)
		}
		if f.lingerTries != 0 || rep.Linger != nil || rep.LingerErr != "loginctl: boom" || rep.LingerTurnedOn {
			t.Fatalf("tries = %d, linger = %v %q, turned on = %v", f.lingerTries, rep.Linger, rep.LingerErr, rep.LingerTurnedOn)
		}
	})
	t.Run("a dry run", func(t *testing.T) {
		f := firstInstall(t)
		in := installIn()
		in.DryRun = true
		if _, err := Install(bg, f, in); err != nil {
			t.Fatal(err)
		}
		if f.lingerTries != 0 {
			t.Fatalf("a dry run tried %d times", f.lingerTries)
		}
	})
	t.Run("the install does not get through", func(t *testing.T) {
		f := firstInstall(t)
		f.failOn, f.fail = SysdEnableNow, errors.New("systemctl --user enable --now hearth.service: exit status 1: masked")
		if _, err := Install(bg, f, installIn()); err == nil {
			t.Fatal("the failing step did not fail the install")
		}
		if f.lingerTries != 0 {
			t.Fatalf("tried %d times after a failed install", f.lingerTries)
		}
	})
	t.Run("nothing to install", func(t *testing.T) {
		f := newFakeSysd()
		f.installed(t, defaultSpec())
		f.serving(testSelf)
		rep, err := Install(bg, f, installIn())
		if err != nil || rep.Plan.Kind != InstallCurrent {
			t.Fatalf("kind = %s, %v", rep.Plan.Kind, err)
		}
		if f.lingerTries != 0 || rep.LingerTurnedOn {
			t.Fatalf("tries = %d, turned on = %v", f.lingerTries, rep.LingerTurnedOn)
		}
	})
}

func TestInstallReportsWhatIsOff(t *testing.T) {
	t.Run("a server of another build answers", func(t *testing.T) {
		f := newFakeSysd()
		f.serving(ServerVersion{Version: "v0.0.9", Commit: "0009999"})
		f.stateAfter = map[SysdOp]UnitState{SysdEnableNow: UnitStateOf(ParseProperties(showRunning))}
		rep, err := Install(bg, f, installIn())
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0], "v0.0.9 (0009999)") || !strings.Contains(rep.Warnings[0], testSelf.String()) {
			t.Errorf("warnings = %v", rep.Warnings)
		}
	})
	t.Run("a step fails", func(t *testing.T) {
		f := newFakeSysd()
		f.failOn, f.fail = SysdEnableNow, errors.New("systemctl --user enable --now hearth.service: exit status 1: Unit hearth.service has a bad unit file or is otherwise masked.")
		_, err := Install(bg, f, installIn())
		if errCode(err) != "service_step_failed" || !strings.Contains(err.Error(), "bad unit file") {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(fixHint(err), JournalCommand) {
			t.Errorf("fix_hint = %q", fixHint(err))
		}
		if f.gets != 0 {
			t.Errorf("a failed step must not go on to the self-check (%d requests)", f.gets)
		}
	})
	t.Run("the unit gave up", func(t *testing.T) {
		f := newFakeSysd()
		f.state = UnitStateOf(ParseProperties(showFailed))
		start := time.Now()
		_, err := Install(bg, f, installIn())
		if errCode(err) != "service_not_healthy" || !strings.Contains(err.Error(), "hearth.service is failed") {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(fixHint(err), JournalCommand) || time.Since(start) > 2*time.Second {
			t.Errorf("fix_hint = %q, took %s", fixHint(err), time.Since(start))
		}
	})
	for _, tc := range []struct {
		name, show string
	}{
		{"another hearth serve owns the port", showStopped},
		{"the unit keeps restarting", showRestarting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSysd()
			f.serving(testSelf)
			f.state = UnitStateOf(ParseProperties(tc.show))
			start := time.Now()
			_, err := Install(bg, f, installIn())
			if errCode(err) != "service_not_running" || !strings.Contains(err.Error(), "http://127.0.0.1:7700") {
				t.Fatalf("err = %v", err)
			}
			if !strings.Contains(fixHint(err), "started outside systemd") || time.Since(start) > 2*time.Second {
				t.Errorf("fix_hint = %q, took %s", fixHint(err), time.Since(start))
			}
		})
	}
	t.Run("nothing comes up", func(t *testing.T) {
		f := newFakeSysd()
		f.state = UnitStateOf(ParseProperties(showRestarting))
		ctx, cancel := context.WithTimeout(bg, 300*time.Millisecond)
		defer cancel()
		_, err := Install(ctx, f, installIn())
		if errCode(err) != "service_not_healthy" || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("it starts and stops again", func(t *testing.T) {
		f := newFakeSysd()
		f.serving(testSelf)
		// Readings of the unit, in order: the plan's, WaitReady's, and the one after the pause.
		f.unitAt = map[int]UnitState{
			1: UnitStateOf(ParseProperties(showRunning)),
			2: UnitStateOf(ParseProperties(showRunning)),
			3: {Loaded: true, Enabled: true, Active: "active", Sub: "running", MainPID: 4243},
		}
		f.state = UnitState{Loaded: true, Enabled: true, Active: "active", Sub: "running", MainPID: 4243}
		_, err := Install(bg, f, installIn())
		if errCode(err) != "service_not_healthy" || !strings.Contains(err.Error(), "starts and stops again") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a dry run changes nothing", func(t *testing.T) {
		f := newFakeSysd()
		in := installIn()
		in.DryRun = true
		rep, err := Install(bg, f, in)
		if err != nil {
			t.Fatal(err)
		}
		if len(f.steps) != 0 || f.gets != 0 || rep.Running != nil || rep.Linger == nil {
			t.Errorf("steps = %v, requests = %d, report = %+v", ops(f.steps), f.gets, rep)
		}
		if rep.Plan.Kind != InstallFirst || rep.Addresses.Host == "" {
			t.Errorf("the dry run must still say what it would do: %+v", rep.Plan)
		}
	})
}

func TestUninstall(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		f := newFakeSysd()
		rep, err := Uninstall(bg, f, testDataDir)
		if err != nil || rep.Installed || len(rep.Steps) != 0 || len(f.steps) != 0 {
			t.Fatalf("report = %+v, %v, steps = %v", rep, err, ops(f.steps))
		}
	})
	t.Run("installed", func(t *testing.T) {
		f := newFakeSysd()
		narrow := defaultSpec()
		narrow.DataDir = "/srv/hearth"
		f.installed(t, narrow)
		rep, err := Uninstall(bg, f, testDataDir)
		if err != nil {
			t.Fatal(err)
		}
		if !rep.Installed || rep.Spec == nil || rep.Spec.DataDir != "/srv/hearth" {
			t.Errorf("report = %+v", rep)
		}
		// The directory the unit named is the one left alone.
		if rep.DataDir != "/srv/hearth" {
			t.Errorf("data dir = %q", rep.DataDir)
		}
		if !sameOps(f.steps, SysdDisableNow, SysdRemoveUnit, SysdReload) || f.steps[1].Path != testUnitPath {
			t.Errorf("steps = %+v", f.steps)
		}
	})
	t.Run("installed and failed", func(t *testing.T) {
		f := newFakeSysd()
		f.installed(t, defaultSpec())
		f.state = UnitStateOf(ParseProperties(showFailed))
		rep, err := Uninstall(bg, f, testDataDir)
		if err != nil || !rep.Installed || !sameOps(f.steps, SysdDisableNow, SysdRemoveUnit, SysdReload, SysdResetFailed) {
			t.Fatalf("report = %+v, %v, steps = %v", rep, err, ops(f.steps))
		}
	})
	t.Run("the file is gone, the unit is not", func(t *testing.T) {
		f := newFakeSysd()
		f.state = UnitStateOf(ParseProperties(showRunning))
		rep, err := Uninstall(bg, f, testDataDir)
		if err != nil || rep.Installed || !sameOps(f.steps, SysdDisableNow, SysdRemoveUnit, SysdReload) {
			t.Fatalf("report = %+v, %v, steps = %v", rep, err, ops(f.steps))
		}
	})
	t.Run("a step fails", func(t *testing.T) {
		f := newFakeSysd()
		f.installed(t, defaultSpec())
		f.failOn, f.fail = SysdDisableNow, errors.New("systemctl --user disable --now hearth.service: boom")
		_, err := Uninstall(bg, f, testDataDir)
		if errCode(err) != "service_step_failed" || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("err = %v", err)
		}
		// The unit file is still there: the steps after the failed one did not run.
		if !sameOps(f.steps, SysdDisableNow) {
			t.Errorf("steps = %v", ops(f.steps))
		}
	})
	t.Run("not linux", func(t *testing.T) {
		f := newFakeSysd()
		f.available = errors.New("nope")
		if _, err := Uninstall(bg, f, testDataDir); err == nil {
			t.Fatal("must refuse where there is no systemd user session")
		}
	})
}

func TestServiceStatus(t *testing.T) {
	statusIn := func() StatusInput {
		return StatusInput{Exe: testExe, DataDir: testDataDir, Self: testSelf,
			LANIPv4: func() string { return "192.0.2.10" }, Hostname: func() string { return "box" }}
	}
	t.Run("not installed", func(t *testing.T) {
		f := newFakeSysd()
		st, err := Status(bg, f, statusIn())
		if err != nil {
			t.Fatal(err)
		}
		if st.Installed || st.Health != "unreachable" || st.Running != nil || st.DataDir != testDataDir {
			t.Errorf("status = %+v", st)
		}
		if len(st.Notes) != 1 || !strings.Contains(st.Notes[0], "hearth service install") {
			t.Errorf("notes = %v", st.Notes)
		}
	})
	t.Run("the file is gone, the unit is not", func(t *testing.T) {
		f := newFakeSysd()
		f.state = UnitStateOf(ParseProperties(showRunning))
		st, err := Status(bg, f, statusIn())
		if err != nil || st.Installed || len(st.Notes) != 1 || !strings.Contains(st.Notes[0], "hearth service uninstall") {
			t.Fatalf("status = %+v, %v", st, err)
		}
	})
	for _, tc := range []struct {
		name     string
		setUp    func(t *testing.T, f *fakeSysd)
		wantNote []string
		lacks    []string
	}{
		{
			name:  "as an install leaves it",
			setUp: func(t *testing.T, f *fakeSysd) { f.installed(t, defaultSpec()); f.serving(testSelf); f.linger = true },
		},
		{
			name: "newer binary on disk",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.installed(t, defaultSpec())
				f.serving(ServerVersion{Version: "v0.0.9", Commit: "0009999"})
				f.linger = true
			},
			wantNote: []string{"v0.0.9 (0009999)", "hearth service install 会重启到新版本"},
			lacks:    []string{"单元里的二进制是"},
		},
		{
			name: "the unit starts another copy of hearth",
			setUp: func(t *testing.T, f *fakeSysd) {
				other := defaultSpec()
				other.Exe = "/opt/hearth/bin/hearth"
				f.installed(t, other)
				f.serving(testSelf)
				f.linger = true
			},
			wantNote: []string{"单元里的二进制是 /opt/hearth/bin/hearth，本次运行的 hearth 在 " + testExe},
		},
		{
			name: "failed",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.withUnit(t, defaultSpec())
				f.state = UnitStateOf(ParseProperties(showFailed))
				f.linger = true
			},
			wantNote: []string{"启动失败", JournalCommand},
		},
		{
			name:     "written, never read by systemd",
			setUp:    func(t *testing.T, f *fakeSysd) { f.withUnit(t, defaultSpec()); f.linger = true },
			wantNote: []string{"还没有读到"},
		},
		{
			name: "stopped",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.withUnit(t, defaultSpec())
				f.state = UnitStateOf(ParseProperties(showStopped))
				f.linger = true
			},
			wantNote: []string{"没有在运行", "systemctl --user start hearth", "开机启动没有启用"},
		},
		{
			name:     "running, but nothing answers",
			setUp:    func(t *testing.T, f *fakeSysd) { f.installed(t, defaultSpec()); f.linger = true },
			wantNote: []string{"连不上"},
		},
		{
			name:     "linger off",
			setUp:    func(t *testing.T, f *fakeSysd) { f.installed(t, defaultSpec()); f.serving(testSelf) },
			wantNote: []string{LingerCommand},
		},
		{
			name: "linger unknown",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.installed(t, defaultSpec())
				f.serving(testSelf)
				f.lingerErr = errors.New("loginctl: nope")
			},
			wantNote: []string{"查不到", "loginctl: nope"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSysd()
			tc.setUp(t, f)
			st, err := Status(bg, f, statusIn())
			if err != nil {
				t.Fatal(err)
			}
			if !st.Installed || st.Spec == nil || st.Addresses == nil || st.UnitPath != testUnitPath || !st.Binary.Same(testSelf) {
				t.Fatalf("status = %+v", st)
			}
			notes := strings.Join(st.Notes, "\n")
			if len(tc.wantNote) == 0 && len(st.Notes) != 0 {
				t.Errorf("nothing is off, notes = %v", st.Notes)
			}
			for _, s := range tc.wantNote {
				if !strings.Contains(notes, s) {
					t.Errorf("notes lack %q: %v", s, st.Notes)
				}
			}
			for _, s := range tc.lacks {
				if strings.Contains(notes, s) {
					t.Errorf("notes must not say %q: %v", s, st.Notes)
				}
			}
		})
	}
	t.Run("health, and asked where the server listens", func(t *testing.T) {
		// Bound to one network card, the server is not on loopback.
		spec := defaultSpec()
		spec.Listen = "192.0.2.10:7700"
		f := newFakeSysd()
		f.installed(t, spec)
		f.serving(testSelf)
		f.linger = true
		st, err := Status(bg, f, statusIn())
		if err != nil || st.Health != "ok" || st.Running == nil || len(st.Notes) != 0 {
			t.Fatalf("status = %+v, %v", st, err)
		}
		for _, u := range f.urls {
			if !strings.HasPrefix(u, "http://192.0.2.10:7700/") {
				t.Errorf("asked %s", u)
			}
		}
	})
	t.Run("not linux", func(t *testing.T) {
		f := newFakeSysd()
		f.available = errors.New("nope")
		if _, err := Status(bg, f, statusIn()); err == nil {
			t.Fatal("must refuse where there is no systemd user session")
		}
	})
}
