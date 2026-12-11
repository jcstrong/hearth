package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/version"
)

// The command lines of the systemctl steps, as the runner is asked for them.
const (
	kProbe   = "systemctl --user show -p Version"
	kShow    = "systemctl --user show hearth.service -p LoadState -p UnitFileState -p ActiveState -p SubState -p MainPID"
	kReload  = "systemctl --user daemon-reload"
	kEnable  = "systemctl --user enable --now hearth.service"
	kRestart = "systemctl --user restart hearth.service"
	kDisable = "systemctl --user disable --now hearth.service"
	kReset   = "systemctl --user reset-failed hearth.service"
	kLinger  = "loginctl show-user you -p Linger"
)

// What systemd prints on a machine as an install leaves it.
const (
	showRunning = "LoadState=loaded\nUnitFileState=enabled\nActiveState=active\nSubState=running\nMainPID=4242\n"
	showFailed  = "LoadState=loaded\nUnitFileState=enabled\nActiveState=failed\nSubState=failed\nMainPID=0\n"
)

// fakeRunner is sysdRunner in a test: it notes every command and answers as
// told, by the command line.
type fakeRunner struct {
	calls []string
	out   map[string]string
	errs  map[string]error
}

func (r *fakeRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	key := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, key)
	return r.out[key], r.errs[key]
}

func TestExecRunner(t *testing.T) {
	ctx := context.Background()
	out, err := execRunner{}.Run(ctx, "sh", "-c", "echo out; echo nothing")
	if err != nil || out != "out\nnothing\n" {
		t.Fatalf("out = %q, err = %v", out, err)
	}
	out, err = execRunner{}.Run(ctx, "sh", "-c", "echo before; echo 'Failed to connect to bus' >&2; exit 3")
	if err == nil || !strings.Contains(err.Error(), "exit status 3") || !strings.Contains(err.Error(), "Failed to connect to bus") || out != "before\n" {
		t.Fatalf("out = %q, err = %v", out, err)
	}
	if _, err := (execRunner{}).Run(ctx, "hearth-no-such-command-xyz"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("a missing command: %v", err)
	}
}

func TestHTTPGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_, _ = w.Write([]byte("hello " + r.URL.Path))
	}))
	defer srv.Close()
	status, body, err := httpGet(context.Background(), srv.URL+"/healthz")
	if err != nil || status != http.StatusOK || string(body) != "hello /healthz" {
		t.Fatalf("status = %d, body = %q, err = %v", status, body, err)
	}
	if status, _, err := httpGet(context.Background(), srv.URL+"/down"); err != nil || status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, err = %v", status, err)
	}
	// A port nobody listens on: refused at once.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + ln.Addr().String() + "/healthz"
	_ = ln.Close()
	if _, _, err := httpGet(context.Background(), closed); err == nil {
		t.Fatal("a server that is not there must not answer")
	}
}

func TestSysdAvailable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		goos      string
		configDir string
		runner    *fakeRunner
		wantCode  string
		wantHint  string
		wantCalls int
	}{
		{
			name: "linux with a user manager", goos: "linux", configDir: "/home/you/.config",
			runner: &fakeRunner{out: map[string]string{kProbe: "Version=249\n"}}, wantCalls: 1,
		},
		{
			name: "another system", goos: "darwin", configDir: "/cfg/you", runner: &fakeRunner{},
			wantCode: "service_unsupported", wantHint: "this machine runs darwin",
		},
		{
			name: "no home", goos: "linux", runner: &fakeRunner{},
			wantCode: "service_no_home", wantHint: "HOME set",
		},
		{
			name: "no systemctl", goos: "linux", configDir: "/home/you/.config",
			runner:   &fakeRunner{errs: map[string]error{kProbe: &exec.Error{Name: "systemctl", Err: exec.ErrNotFound}}},
			wantCode: "service_no_user_manager", wantHint: "Without systemd, run hearth serve directly", wantCalls: 1,
		},
		{
			name: "no user session", goos: "linux", configDir: "/home/you/.config",
			runner:   &fakeRunner{errs: map[string]error{kProbe: errors.New("exit status 1: Failed to connect to bus: No medium found")}},
			wantCode: "service_no_user_manager", wantHint: "XDG_RUNTIME_DIR=/run/user/$(id -u)", wantCalls: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &sysdBackend{run: tc.runner, goos: tc.goos, configDir: tc.configDir}
			err := b.Available(context.Background())
			if tc.wantCode == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var he *herr.Error
				if !errors.As(err, &he) || he.Code != tc.wantCode || !strings.Contains(he.FixHint, tc.wantHint) {
					t.Fatalf("err = %+v, want %s with %q in its hint", err, tc.wantCode, tc.wantHint)
				}
			}
			if len(tc.runner.calls) != tc.wantCalls {
				t.Errorf("commands = %v", tc.runner.calls)
			}
		})
	}
}

func TestSysdUnitAndLinger(t *testing.T) {
	r := &fakeRunner{out: map[string]string{kShow: showRunning, kLinger: "UID=1000\nGID=1000\nName=you\nLinger=yes\n"}}
	b := &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config", user: "you"}
	st, err := b.Unit(context.Background())
	if err != nil || st != (service.UnitState{Loaded: true, Enabled: true, Active: "active", Sub: "running", MainPID: 4242}) {
		t.Fatalf("state = %+v, %v", st, err)
	}
	on, err := b.Linger(context.Background())
	if err != nil || !on {
		t.Fatalf("linger = %v, %v", on, err)
	}
	if strings.Join(r.calls, "|") != kShow+"|"+kLinger {
		t.Errorf("commands = %v", r.calls)
	}
	// The unit file is the one systemd reads for this user.
	if path, text, exists, err := b.ReadUnit(); err != nil || exists || text != "" || path != "/home/you/.config/systemd/user/hearth.service" {
		t.Errorf("ReadUnit = %q, %q, %v, %v", path, text, exists, err)
	}

	r = &fakeRunner{out: map[string]string{kShow: showFailed, kLinger: "Linger=no\n"}}
	b = &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config", user: "you"}
	if st, _ := b.Unit(context.Background()); !st.Failed() || !st.Loaded || !st.Enabled || st.Running() {
		t.Errorf("state = %+v", st)
	}
	if on, _ := b.Linger(context.Background()); on {
		t.Error("Linger=no must not read as on")
	}

	// $USER names the user when the backend was not told.
	t.Setenv("USER", "you")
	r = &fakeRunner{out: map[string]string{kLinger: "Linger=yes\n"}}
	b = &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config", user: ""}
	if _, err := b.Linger(context.Background()); err != nil || len(r.calls) != 1 || r.calls[0] != kLinger {
		t.Errorf("err = %v, commands = %v", err, r.calls)
	}

	r = &fakeRunner{errs: map[string]error{kShow: errors.New("exit status 1: boom"), kLinger: errors.New("No such user")}}
	b = &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config", user: "you"}
	if _, err := b.Unit(context.Background()); err == nil || !strings.Contains(err.Error(), "systemctl --user show hearth.service") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
	if _, err := b.Linger(context.Background()); err == nil || !strings.Contains(err.Error(), "loginctl show-user you") {
		t.Errorf("err = %v", err)
	}
}

// Turning linger on asks loginctl for this user and for no password: over ssh
// polkit wants one, and the command has to fail at once rather than wait.
func TestSysdEnableLinger(t *testing.T) {
	kEnableLinger := "loginctl --no-ask-password enable-linger you"
	r := &fakeRunner{}
	b := &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config", user: "you"}
	if err := b.EnableLinger(context.Background()); err != nil || len(r.calls) != 1 || r.calls[0] != kEnableLinger {
		t.Fatalf("err = %v, commands = %v", err, r.calls)
	}
	r = &fakeRunner{errs: map[string]error{kEnableLinger: errors.New("exit status 1: Interactive authentication required")}}
	b = &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config", user: "you"}
	err := b.EnableLinger(context.Background())
	if err == nil || !strings.Contains(err.Error(), "loginctl enable-linger you") || !strings.Contains(err.Error(), "Interactive authentication required") {
		t.Errorf("err = %v", err)
	}
	if len(r.calls) != 1 {
		t.Errorf("commands = %v", r.calls)
	}
}

func TestSysdStepCommand(t *testing.T) {
	for _, tc := range []struct {
		step service.SysdStep
		want string
	}{
		{service.SysdStep{Op: service.SysdReload}, kReload},
		{service.SysdStep{Op: service.SysdEnableNow}, kEnable},
		{service.SysdStep{Op: service.SysdRestart}, kRestart},
		{service.SysdStep{Op: service.SysdDisableNow}, kDisable},
		{service.SysdStep{Op: service.SysdResetFailed}, kReset},
		{service.SysdStep{Op: service.SysdWriteUnit, Path: "/u/hearth.service"}, "write /u/hearth.service"},
		{service.SysdStep{Op: service.SysdDataDir, Path: "/srv/h"}, "mkdir -p /srv/h"},
		{service.SysdStep{Op: service.SysdRemoveUnit, Path: "/u/hearth.service"}, "rm /u/hearth.service"},
		{service.SysdStep{Op: service.SysdOp("nope")}, "nope"},
	} {
		if got := sysdStepCommand(tc.step); got != tc.want {
			t.Errorf("sysdStepCommand(%v) = %q, want %q", tc.step.Op, got, tc.want)
		}
	}
}

func TestSysdApply(t *testing.T) {
	// What a dry run shows is exactly what runs, argument for argument.
	for _, tc := range []struct {
		op   service.SysdOp
		want string
	}{
		{service.SysdReload, kReload}, {service.SysdEnableNow, kEnable}, {service.SysdRestart, kRestart},
		{service.SysdDisableNow, kDisable}, {service.SysdResetFailed, kReset},
	} {
		r := &fakeRunner{}
		b := &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config"}
		step := service.SysdStep{Op: tc.op}
		if err := b.Apply(context.Background(), step); err != nil {
			t.Fatal(err)
		}
		if len(r.calls) != 1 || r.calls[0] != tc.want || sysdStepCommand(step) != tc.want {
			t.Errorf("%v: ran %v, shows %q", tc.op, r.calls, sysdStepCommand(step))
		}
	}

	r := &fakeRunner{errs: map[string]error{kEnable: errors.New("exit status 1: Failed to enable unit: Unit file hearth.service is masked.")}}
	b := &sysdBackend{run: r, goos: "linux", configDir: "/home/you/.config"}
	err := b.Apply(context.Background(), service.SysdStep{Op: service.SysdEnableNow})
	// The error names the command the user can read about, and what it said.
	if err == nil || !strings.HasPrefix(err.Error(), kEnable+": ") || !strings.Contains(err.Error(), "is masked") {
		t.Errorf("err = %v", err)
	}
	if err := b.Apply(context.Background(), service.SysdStep{Op: service.SysdOp("nope")}); err == nil {
		t.Error("an unknown step must not pass silently")
	}

	// Resetting a unit systemd has already unloaded after daemon-reload is a no-op;
	// resetting one that is still failed or when systemd itself is unreachable fails.
	unloadedRunner := &fakeRunner{
		out:  map[string]string{kShow: "LoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\n"},
		errs: map[string]error{kReset: errors.New("exit status 1: Failed to reset failed state of unit hearth.service: Unit hearth.service not loaded.")},
	}
	b = &sysdBackend{run: unloadedRunner, goos: "linux", configDir: "/home/you/.config"}
	if err := b.Apply(context.Background(), service.SysdStep{Op: service.SysdResetFailed}); err != nil {
		t.Errorf("reset-failed on unloaded unit = %v, want nil", err)
	}
	stillFailedRunner := &fakeRunner{
		out:  map[string]string{kShow: "LoadState=loaded\nActiveState=failed\nSubState=failed\nMainPID=0\n"},
		errs: map[string]error{kReset: errors.New("exit status 1: boom")},
	}
	b = &sysdBackend{run: stillFailedRunner, goos: "linux", configDir: "/home/you/.config"}
	if err := b.Apply(context.Background(), service.SysdStep{Op: service.SysdResetFailed}); err == nil {
		t.Error("reset-failed on still-failed unit must return the error")
	}
}

func TestSysdUnitFileSteps(t *testing.T) {
	home := t.TempDir()
	b := &sysdBackend{run: &fakeRunner{}, goos: "linux", configDir: filepath.Join(home, ".config")}
	unitPath := filepath.Join(home, ".config", "systemd", "user", "hearth.service")
	ctx := context.Background()

	// Nothing is there yet.
	if _, _, exists, _ := b.ReadUnit(); exists {
		t.Fatal("a fresh machine has no unit")
	}
	if err := b.Apply(ctx, service.SysdStep{Op: service.SysdDataDir, Path: filepath.Join(home, ".local", "share", "hearth")}); err != nil {
		t.Fatal(err)
	}
	// The data directory is the user's alone.
	if info, err := os.Stat(filepath.Join(home, ".local", "share", "hearth")); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("data dir: %v, %v", info, err)
	}
	if err := b.Apply(ctx, service.SysdStep{Op: service.SysdWriteUnit, Path: unitPath, Text: "[Unit]\nDescription=one\n"}); err != nil {
		t.Fatal(err)
	}
	path, text, exists, err := b.ReadUnit()
	if err != nil || !exists || path != unitPath || text != "[Unit]\nDescription=one\n" {
		t.Fatalf("unit = %q, %q, %v, %v", path, text, exists, err)
	}
	if info, err := os.Stat(unitPath); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("unit mode: %v, %v", info, err)
	}
	// Writing again replaces the whole file and leaves no temporary one behind.
	if err := b.Apply(ctx, service.SysdStep{Op: service.SysdWriteUnit, Path: unitPath, Text: "[Unit]\nDescription=two, a longer text\n"}); err != nil {
		t.Fatal(err)
	}
	if _, text, _, _ := b.ReadUnit(); text != "[Unit]\nDescription=two, a longer text\n" {
		t.Errorf("unit = %q", text)
	}
	entries, _ := os.ReadDir(filepath.Dir(unitPath))
	if len(entries) != 1 || entries[0].Name() != "hearth.service" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the unit directory holds %v", names)
	}
	if err := b.Apply(ctx, service.SysdStep{Op: service.SysdRemoveUnit, Path: unitPath}); err != nil {
		t.Fatal(err)
	}
	if _, _, exists, _ := b.ReadUnit(); exists {
		t.Error("the unit is still there")
	}
	// Removing what is not there is not an error: the end state is the one asked for.
	if err := b.Apply(ctx, service.SysdStep{Op: service.SysdRemoveUnit, Path: unitPath}); err != nil {
		t.Errorf("removing twice: %v", err)
	}
	if _, _, _, err := b.ReadUnit(); !errors.Is(err, fs.ErrNotExist) && err != nil {
		t.Errorf("err = %v", err)
	}
	// A file where the data directory should be cannot be made.
	if err := os.WriteFile(filepath.Join(home, "afile"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Apply(ctx, service.SysdStep{Op: service.SysdDataDir, Path: filepath.Join(home, "afile", "hearth")}); err == nil {
		t.Error("mkdir under a file must fail")
	}
}

// fakeSysd is service.Sysd as a Linux machine with systemd: it keeps a unit
// file and a unit state, answers HTTP once a server runs under the unit, and
// notes every step.
type fakeSysd struct {
	unitPath   string
	unitText   string
	unitExists bool
	state      service.UnitState
	linger     bool
	lingerErr  error
	// lingerAllowed makes EnableLinger turn linger on, as on a desktop
	// session; without it the attempt is counted and refused, as over ssh.
	lingerAllowed bool
	lingerTries   int
	version       service.ServerVersion // the build of the server under the unit
	serving       bool
	available     error
	steps         []service.SysdStep
	gets          int
}

func (f *fakeSysd) Available(context.Context) error { return f.available }

func (f *fakeSysd) ReadUnit() (string, string, bool, error) {
	return f.unitPath, f.unitText, f.unitExists, nil
}

func (f *fakeSysd) Apply(_ context.Context, step service.SysdStep) error {
	f.steps = append(f.steps, step)
	switch step.Op {
	case service.SysdWriteUnit:
		f.unitText, f.unitExists = step.Text, true
	case service.SysdEnableNow, service.SysdRestart:
		// Whatever was on disk is what runs now.
		f.state = service.UnitState{Loaded: true, Enabled: true, Active: "active", Sub: "running", MainPID: 4242}
		f.serving, f.version = true, sampleSelf
	case service.SysdRemoveUnit:
		f.unitText, f.unitExists = "", false
	case service.SysdDisableNow:
		f.state = service.UnitState{Loaded: true, Active: "inactive", Sub: "dead"}
		f.serving = false
	case service.SysdReload:
		if !f.unitExists {
			// With no file left, the manager forgets the unit.
			f.state = service.UnitState{}
		}
	}
	return nil
}

func (f *fakeSysd) Unit(context.Context) (service.UnitState, error) { return f.state, nil }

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
	if !f.serving {
		return 0, nil, errors.New("dial tcp 127.0.0.1:7700: connect: connection refused")
	}
	if strings.HasSuffix(rawURL, "/healthz") {
		return http.StatusOK, []byte(`{"status":"ok"}`), nil
	}
	body, _ := json.Marshal(map[string]string{"version": f.version.Version, "commit": f.version.Commit, "go": "go1.27.2"})
	return http.StatusOK, body, nil
}

const (
	sampleExe      = "/home/you/.local/bin/hearth"
	sampleDataDir  = "/home/you/.local/share/hearth"
	sampleUnitPath = "/home/you/.config/systemd/user/hearth.service"
)

// sampleSelf is the build of the binary under test, whatever it was built as.
var sampleSelf = service.ServerVersion{Version: version.Version, Commit: version.Commit}

// sampleEnv is the process and the machine of the command tests: paths and
// addresses that name no real machine.
func sampleEnv() sysdEnv {
	return sysdEnv{
		exe:      func() (string, error) { return sampleExe, nil },
		tempDirs: func() []string { return []string{"/tmp", "/var/tmp"} },
		lanIPv4:  func() string { return "192.0.2.10" },
		hostname: func() string { return "box" },
	}
}

// sampleSpec is what a first install writes on that machine.
func sampleSpec() service.UnitSpec {
	return service.UnitSpec{Exe: sampleExe, DataDir: sampleDataDir, Listen: service.ServiceListen}
}

// installedSysd is that machine after a first install.
func installedSysd(t *testing.T) *fakeSysd {
	t.Helper()
	f := &fakeSysd{unitPath: sampleUnitPath, version: sampleSelf}
	f.unitText, _ = service.RenderUnit(sampleSpec())
	f.unitExists, f.serving = true, true
	f.state = service.UnitState{Loaded: true, Enabled: true, Active: "active", Sub: "running", MainPID: 4242}
	return f
}

// runService runs `hearth service …` against sysd and returns stdout.
func runService(t *testing.T, sysd service.Sysd, env sysdEnv, args ...string) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cfg := &config.Config{DataDir: sampleDataDir}
	// Under a root that carries the persistent flags, as in the real tree.
	root := &cobra.Command{Use: "hearth", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "directory holding hearth.db")
	root.AddCommand(newServiceCmd(cfg, sysd, env))
	cmd := root
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"service"}, args...))
	err := cmd.ExecuteContext(context.Background())
	if errOut.Len() > 0 {
		t.Errorf("stderr: %s", errOut.String())
	}
	return out.String(), err
}

func TestServiceRefusesOutsideLinux(t *testing.T) {
	r := &fakeRunner{}
	b := &sysdBackend{run: r, goos: "darwin", configDir: "/cfg/you"}
	for _, args := range [][]string{
		{"install", "--dry-run"}, {"install"}, {"uninstall"}, {"status"},
	} {
		_, err := runService(t, b, sampleEnv(), args...)
		if errCode(err) != "service_unsupported" {
			t.Errorf("%v: err = %v", args, err)
		}
	}
	if len(r.calls) != 0 {
		t.Errorf("nothing may be run on a system without systemd: %v", r.calls)
	}
}

func TestServiceRefusesATemporaryBinary(t *testing.T) {
	f := &fakeSysd{unitPath: sampleUnitPath}
	env := sampleEnv()
	env.exe = func() (string, error) { return "/var/tmp/dl/hearth", nil }
	_, err := runService(t, f, env, "install")
	var he *herr.Error
	if !errors.As(err, &he) || he.Code != "service_binary_in_tmp" || !strings.Contains(he.Message, "/var/tmp") ||
		!strings.Contains(he.FixHint, "mv '/var/tmp/dl/hearth' ~/.local/bin/hearth") {
		t.Fatalf("err = %v", err)
	}
	if len(f.steps) != 0 {
		t.Errorf("steps = %v", f.steps)
	}
}

func TestServiceInstallDryRun(t *testing.T) {
	t.Run("first install", func(t *testing.T) {
		f := &fakeSysd{unitPath: sampleUnitPath}
		out, err := runService(t, f, sampleEnv(), "install", "--dry-run")
		if err != nil {
			t.Fatal(err)
		}
		if len(f.steps) != 0 || f.gets != 0 {
			t.Fatalf("a dry run changed something: %v, %d requests", f.steps, f.gets)
		}
		unit, _ := service.RenderUnit(sampleSpec())
		want := "dry run: nothing was changed\n" +
			"首装：将写入单元，设为开机启动并启动\n单元文件：" + sampleUnitPath + "\n\n" + unit + "\n" +
			"将执行：\n  mkdir -p " + sampleDataDir + "\n  write " + sampleUnitPath + "\n  " + kReload + "\n  " + kEnable + "\n" +
			"之后等 http://127.0.0.1:7700/healthz 应答，并核对 /api/version（本机二进制 " + sampleSelf.String() + "）。\n" +
			"访问地址：http://192.0.2.10:7700/（局域网）  http://box:7700/（主机名）  http://127.0.0.1:7700/（本机）\n" +
			"注意：" + service.LingerNote(false, "") + "\n" +
			"注意：" + service.NoLoginWarning + "\n"
		if out != want {
			t.Errorf("dry run =\n%s\nwant\n%s", out, want)
		}
	})
	t.Run("current, linger on", func(t *testing.T) {
		f := installedSysd(t)
		f.linger = true
		out, err := runService(t, f, sampleEnv(), "install", "--dry-run")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"已经是最新的：单元内容没有变，运行的就是当前二进制，不需要重启\n", "将执行：无\n", service.NoLoginWarning} {
			if !strings.Contains(out, want) {
				t.Errorf("dry run lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "linger") || strings.Contains(out, "将执行：\n") {
			t.Errorf("nothing to do, and nothing about linger:\n%s", out)
		}
	})
	t.Run("as JSON", func(t *testing.T) {
		f := &fakeSysd{unitPath: sampleUnitPath}
		out, err := runService(t, f, sampleEnv(), "install", "--dry-run", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var rep service.InstallReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil || rep.Plan.Kind != service.InstallFirst ||
			len(rep.Plan.Steps) != 4 || rep.Addresses.Host != "127.0.0.1:7700" || rep.Linger == nil || *rep.Linger {
			t.Fatalf("json = %s (%v)", out, err)
		}
	})
}

// An installed unit that listens on loopback only and keeps its data
// elsewhere: what a later install does to it depends on the flags alone.
func TestServiceInstallKeepsWhatWasInstalled(t *testing.T) {
	spec := service.UnitSpec{Exe: sampleExe, DataDir: "/srv/hearth", Listen: "127.0.0.1:7700"}
	for _, tc := range []struct {
		name  string
		args  []string
		has   string
		lacks string
	}{
		{name: "a bare install keeps both", has: "将执行：无", lacks: "将执行：\n"},
		{name: "the same --data-dir again", args: []string{"--data-dir", "/srv/hearth"}, has: "将执行：无", lacks: "将执行：\n"},
		{name: "another data directory is a change", args: []string{"--data-dir", "/srv/elsewhere"}, has: "Environment=HEARTH_DATA_DIR=/srv/elsewhere\nRestart=on-failure", lacks: "已经是最新的"},
		{name: "the address widens only when asked", args: []string{"--listen", "0.0.0.0:7700"}, has: "Environment=HEARTH_LISTEN=0.0.0.0:7700\n", lacks: "将执行：无"},
		{name: "--listen can keep it narrow", args: []string{"--listen", "127.0.0.1:7700"}, has: "将执行：无", lacks: "将执行：\n"},
		{name: "a bad address", args: []string{"--listen", "0.0.0.0"}, lacks: "将执行："},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installedSysd(t)
			f.unitText, f.linger = mustRender(t, spec), true
			out, err := runService(t, f, sampleEnv(), append([]string{"install", "--dry-run"}, tc.args...)...)
			if tc.name == "a bad address" {
				if errCode(err) != "invalid_listen" {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, tc.has) || strings.Contains(out, tc.lacks) {
				t.Errorf("dry run lacks %q or has %q:\n%s", tc.has, tc.lacks, out)
			}
		})
	}
}

func mustRender(t *testing.T, spec service.UnitSpec) string {
	t.Helper()
	unit, err := service.RenderUnit(spec)
	if err != nil {
		t.Fatal(err)
	}
	return unit
}

func TestServiceInstallTurnsLingerOn(t *testing.T) {
	// The system lets it happen: the report says so, and the note about a
	// command to run is not printed.
	f := &fakeSysd{unitPath: sampleUnitPath, version: sampleSelf, lingerAllowed: true}
	out, err := runService(t, f, sampleEnv(), "install", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var rep service.InstallReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil || rep.Linger == nil || !*rep.Linger || !rep.LingerTurnedOn || rep.LingerErr != "" {
		t.Fatalf("json = %s (%v)", out, err)
	}
	if f.lingerTries != 1 {
		t.Errorf("EnableLinger asked %d times, want 1", f.lingerTries)
	}
	f = &fakeSysd{unitPath: sampleUnitPath, version: sampleSelf, lingerAllowed: true}
	out, err = runService(t, f, sampleEnv(), "install")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"linger 这次安装已开启：没有登录时服务照常运行，开机也会启动。\n", "注意：" + service.NoLoginWarning + "\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("install lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "没有开启") {
		t.Errorf("linger is on now: nothing about turning it on:\n%s", out)
	}

	// Refused (ssh, no password given): the install still ends well, and the
	// note says what to run.
	f = &fakeSysd{unitPath: sampleUnitPath, version: sampleSelf}
	out, err = runService(t, f, sampleEnv(), "install")
	if err != nil {
		t.Fatal(err)
	}
	if f.lingerTries != 1 || !strings.Contains(out, "注意："+service.LingerNote(false, "")+"\n") || strings.Contains(out, "这次安装已开启") {
		t.Errorf("refused: tries = %d, out =\n%s", f.lingerTries, out)
	}

	// Already on, or only a dry run: nothing is tried.
	f = installedSysd(t)
	f.linger = true
	f.version = service.ServerVersion{Version: "v0.0.1", Commit: "0000001"}
	if _, err := runService(t, f, sampleEnv(), "install"); err != nil {
		t.Fatal(err)
	}
	if f.lingerTries != 0 {
		t.Errorf("linger is on, EnableLinger asked %d times", f.lingerTries)
	}
	f = &fakeSysd{unitPath: sampleUnitPath, version: sampleSelf}
	if _, err := runService(t, f, sampleEnv(), "install", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if f.lingerTries != 0 {
		t.Errorf("a dry run tried to turn linger on (%d times)", f.lingerTries)
	}
}

func TestServiceInstallRuns(t *testing.T) {
	f := &fakeSysd{unitPath: sampleUnitPath, version: sampleSelf}
	out, err := runService(t, f, sampleEnv(), "install")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first install:\n%s", out)
	ops := make([]string, len(f.steps))
	for i, s := range f.steps {
		ops[i] = sysdStepCommand(s)
	}
	wantOps := []string{"mkdir -p " + sampleDataDir, "write " + sampleUnitPath, kReload, kEnable}
	if strings.Join(ops, "|") != strings.Join(wantOps, "|") {
		t.Errorf("steps = %v", ops)
	}
	want := "首装完成：已写入单元，设为开机启动并启动（PID 4242，版本 " + sampleSelf.String() + "）\n" +
		"  访问地址:    http://192.0.2.10:7700/（局域网）  http://box:7700/（主机名）  http://127.0.0.1:7700/（本机）\n" +
		"  数据目录:    " + sampleDataDir + "\n" +
		"  看日志:      journalctl --user -u hearth -f\n" +
		"  停止:        systemctl --user stop hearth\n" +
		"  重新启动:    systemctl --user restart hearth\n" +
		"  卸载:        hearth service uninstall\n" +
		"  接入 Agent:  运行 hearth skill，或在网页「设置 › 通用」一键复制接入指令\n" +
		"  Agent 文档:  " + service.LocalAgentDocPath(sampleDataDir) + "\n" +
		"注意：" + service.LingerNote(false, "") + "\n" +
		"注意：" + service.NoLoginWarning + "\n"
	if out != want {
		t.Errorf("install =\n%s\nwant\n%s", out, want)
	}

	// Run again, same binary: nothing is written, nothing restarts.
	f.linger = true
	out, err = runService(t, f, sampleEnv(), "install")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("installed again, current:\n%s", out)
	if len(f.steps) != 4 || !strings.HasPrefix(out, "已经是最新的：单元内容没有变，运行的就是当前二进制，没有重启（PID 4242，版本 "+sampleSelf.String()+"）\n") {
		t.Errorf("steps = %d, out =\n%s", len(f.steps), out)
	}
	if strings.Contains(out, "linger") {
		t.Errorf("linger is on: nothing to say about it:\n%s", out)
	}

	// The binary on disk is newer than the one running: a restart, nothing else.
	f.version = service.ServerVersion{Version: "v0.0.1", Commit: "0000001"}
	out, err = runService(t, f, sampleEnv(), "install")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("newer binary on disk:\n%s", out)
	if len(f.steps) != 5 || f.steps[4].Op != service.SysdRestart ||
		!strings.HasPrefix(out, "已重启：单元内容没有变，但原先运行的不是当前二进制（PID 4242，版本 "+sampleSelf.String()+"）\n") {
		t.Errorf("steps = %v, out =\n%s", f.steps, out)
	}

	// As JSON.
	out, err = runService(t, f, sampleEnv(), "install", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var rep service.InstallReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil || rep.Plan.Kind != service.InstallCurrent ||
		rep.Running == nil || !rep.Running.Same(sampleSelf) || rep.Linger == nil || !*rep.Linger || !rep.State.Running() {
		t.Fatalf("json = %s (%v)", out, err)
	}
}

func TestServiceStatus(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		f := &fakeSysd{unitPath: sampleUnitPath}
		out, err := runService(t, f, sampleEnv(), "status")
		if err != nil || out != "hearth.service 没有安装。安装：hearth service install\n" {
			t.Fatalf("out = %q, err = %v", out, err)
		}
		if f.gets != 0 {
			t.Errorf("nothing to ask a server that was never installed: %d requests", f.gets)
		}
	})
	t.Run("installed, linger off", func(t *testing.T) {
		f := installedSysd(t)
		out, err := runService(t, f, sampleEnv(), "status")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("status:\n%s", out)
		want := "hearth.service：已安装，运行中（PID 4242），开机启动已启用\n" +
			"  单元文件:  " + sampleUnitPath + "\n" +
			"  版本:      运行中 " + sampleSelf.String() + "；本机二进制 " + sampleSelf.String() + "\n" +
			"  监听:      0.0.0.0:7700\n" +
			"  访问地址:  http://192.0.2.10:7700/（局域网）  http://box:7700/（主机名）  http://127.0.0.1:7700/（本机）\n" +
			"  数据目录:  " + sampleDataDir + "\n" +
			"  /healthz:  正常\n" +
			"  linger:    未开启\n" +
			"  - " + service.LingerNote(false, "") + "\n"
		if out != want {
			t.Errorf("status =\n%s\nwant\n%s", out, want)
		}
	})
	t.Run("stopped, and a newer binary on disk", func(t *testing.T) {
		f := installedSysd(t)
		f.state = service.UnitState{Loaded: true, Enabled: true, Active: "inactive", Sub: "dead"}
		f.serving, f.linger = false, true
		out, err := runService(t, f, sampleEnv(), "status")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("status, stopped:\n%s", out)
		for _, want := range []string{
			"hearth.service：已安装，但没有在运行，开机启动已启用\n",
			"  版本:      没有在运行；本机二进制 " + sampleSelf.String() + "\n",
			"  /healthz:  连不上\n",
			"  linger:    已开启\n",
			"  - 已安装，但没有在运行。启动：systemctl --user start hearth\n",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("status lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "linger 没有") {
			t.Errorf("linger is on:\n%s", out)
		}
	})
	t.Run("as JSON", func(t *testing.T) {
		f := installedSysd(t)
		out, err := runService(t, f, sampleEnv(), "status", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var st service.ServiceStatus
		if err := json.Unmarshal([]byte(out), &st); err != nil || !st.Installed || st.Health != "ok" || st.Spec == nil ||
			st.Spec.Listen != "0.0.0.0:7700" || st.Running == nil || st.Addresses == nil || st.Linger == nil || *st.Linger {
			t.Fatalf("json = %s (%v)", out, err)
		}
	})
}

func TestServiceUninstall(t *testing.T) {
	t.Run("nothing installed", func(t *testing.T) {
		f := &fakeSysd{unitPath: sampleUnitPath}
		out, err := runService(t, f, sampleEnv(), "uninstall")
		if err != nil || out != "hearth.service 没有安装，没有改动。\n" || len(f.steps) != 0 {
			t.Fatalf("out = %q, err = %v, steps = %v", out, err, f.steps)
		}
	})
	t.Run("installed", func(t *testing.T) {
		f := installedSysd(t)
		out, err := runService(t, f, sampleEnv(), "uninstall")
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("uninstall:\n%s", out)
		want := "已卸载 hearth.service：服务已停止，单元文件已删除。\n" +
			"数据目录保留：" + sampleDataDir + "\n" +
			"要连数据一起删除：rm -rf " + sampleDataDir + "\n"
		if out != want {
			t.Errorf("uninstall =\n%s\nwant\n%s", out, want)
		}
		ops := make([]string, len(f.steps))
		for i, s := range f.steps {
			ops[i] = sysdStepCommand(s)
		}
		if strings.Join(ops, "|") != strings.Join([]string{kDisable, "rm " + sampleUnitPath, kReload}, "|") {
			t.Errorf("steps = %v", ops)
		}
		// Afterwards it is as if it never was, and the data directory was never touched.
		if out, err = runService(t, f, sampleEnv(), "status"); err != nil || out != "hearth.service 没有安装。安装：hearth service install\n" {
			t.Errorf("status after uninstall = %q, %v", out, err)
		}
		if out, err = runService(t, f, sampleEnv(), "uninstall"); err != nil || out != "hearth.service 没有安装，没有改动。\n" || len(f.steps) != 3 {
			t.Errorf("uninstall twice = %q, %v, steps = %v", out, err, f.steps)
		}
	})
}
