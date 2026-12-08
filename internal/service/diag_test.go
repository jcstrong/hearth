package service

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/hoststat"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// fakeHost is a source of the machine's frames for the diagnostics: whatever
// frame it is given, and whether a collector is said to be running.
type fakeHost struct {
	frame   *hoststat.Frame
	running bool
}

func (h *fakeHost) Latest() *hoststat.Frame { return h.frame }
func (h *fakeHost) Running() bool           { return h.running }
func (h *fakeHost) Run(context.Context)     {}

// okFrame is a frame of a machine where everything could be read.
func okFrame() *hoststat.Frame {
	busy := 60.0
	return &hoststat.Frame{
		At: time.Unix(4000, 0), Supported: true, Hostname: "box",
		CPU:        hoststat.CPU{Cores: 4, Percent: &busy},
		Memory:     &hoststat.Usage{Total: 8 << 30, Used: 4 << 30, Free: 4 << 30, Percent: 50},
		Docker:     &hoststat.Docker{State: hoststat.DockerOK},
		Containers: &hoststat.Containers{List: []hoststat.Container{{Name: "weather", State: "running"}, {Name: "nas", State: "exited"}}},
	}
}

// diagSource is a discover.Source with switchable failures.
type diagSource struct {
	listeners  []discover.Listen
	listenErr  error
	containers []discover.Container
	contErr    error
	procs      map[uint64]discover.Proc
	// probeFn answers the probes when set; without it a probe gives an empty result.
	probeFn func(ctx context.Context, rawURL string) (discover.Probe, error)
}

func (s *diagSource) Listeners(context.Context) ([]discover.Listen, error) {
	return s.listeners, s.listenErr
}
func (s *diagSource) Processes(context.Context) (map[uint64]discover.Proc, error) {
	return s.procs, nil
}
func (s *diagSource) Containers(context.Context) ([]discover.Container, error) {
	return s.containers, s.contErr
}
func (s *diagSource) Probe(ctx context.Context, rawURL string) (discover.Probe, error) {
	if s.probeFn != nil {
		return s.probeFn(ctx, rawURL)
	}
	return discover.Probe{}, nil
}
func (s *diagSource) LANIPv4() string { return "" }

type diagEnv struct {
	svc  *Services
	st   *store.Store
	tn   *diagTailnet
	src  *diagSource
	dial mapDialer
	now  time.Time
	// sysd is the systemd user manager the services ask; nil, as on a
	// machine without one, until withSysd.
	sysd Sysd
	// host is what the diagnostics learn of the machine: a running collector
	// with a complete frame, until a test says otherwise.
	host *fakeHost
}

func newDiagEnv(t *testing.T) *diagEnv {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tn := &diagTailnet{fakeTailnet: *newFakeTailnet(diagServe), certs: []string{"box.tailnet-name.ts.net"}}
	tn.dns = "box.tailnet-name.ts.net."
	e := &diagEnv{
		st: st, tn: tn, src: &diagSource{}, dial: mapDialer{},
		now: time.Unix(4000, 0), host: &fakeHost{frame: okFrame(), running: true},
	}
	e.svc = New(e.deps())
	return e
}

// deps are what the services of this environment run on.
func (e *diagEnv) deps() Deps {
	return Deps{
		Store: e.st, Tailnet: e.tn, Prober: fakeProber{},
		Now:      func() time.Time { return e.now },
		Discover: e.src, Dial: e.dial.dial, SelfListen: "127.0.0.1:7700", SelfExe: discSelfExe,
		Sysd: e.sysd, HostMetrics: e.host,
	}
}

// withSysd rebuilds the services on top of the systemd user manager f.
func (e *diagEnv) withSysd(f *fakeSysd) {
	e.sysd = f
	e.svc = New(e.deps())
}

func (e *diagEnv) run(t *testing.T) Diagnostics {
	t.Helper()
	d, err := e.svc.Diag.Run(bg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func byID(d Diagnostics, id string) DiagnosticCheck {
	for _, c := range d.Checks {
		if c.ID == id {
			return c
		}
	}
	return DiagnosticCheck{}
}

// seedExposure stores a live managed exposure (and its app) for port.
func (e *diagEnv) seedExposure(t *testing.T, id, name string, port int, health string) *store.Exposure {
	t.Helper()
	app := store.App{ID: id, HostID: "local", Name: name, Kind: "service", Owner: "t", Source: "cli",
		Status: "active", LocalURL: "http://127.0.0.1:" + strconv.Itoa(port), Port: port, Health: health, CreatedAt: 1, UpdatedAt: 1}
	exp := &store.Exposure{ID: "ts:" + strconv.Itoa(port), AppID: id, Kind: store.KindTailscaleServe,
		RemotePort: port, Target: "http://127.0.0.1:" + strconv.Itoa(port),
		URL: "https://box.tailnet-name.ts.net:" + strconv.Itoa(port) + "/", Managed: true, CreatedAt: 1}
	if err := e.st.PublishTx(bg, app, exp); err != nil {
		t.Fatal(err)
	}
	return exp
}

func (e *diagEnv) seedCandidates(t *testing.T, names ...string) {
	t.Helper()
	rows := make([]store.CandidateRow, 0, len(names))
	for i, n := range names {
		rows = append(rows, store.CandidateRow{
			ID: "port:" + strconv.Itoa(18000+i), Source: "port", Port: 18000 + i, Bind: "loopback",
			Name: n, LocalURL: "http://127.0.0.1:18000/", FirstSeen: 1, LastSeen: 1,
		})
	}
	if err := e.st.UpsertCandidates(bg, 1, rows); err != nil {
		t.Fatal(err)
	}
}

// diagServe is the serve config of this environment's tailscaled: Hearth on
// 443, two apps served.
const diagServe = `{"TCP":{"443":{"HTTPS":true},"5111":{"HTTPS":true},"18789":{"HTTPS":true}},
 "Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7700"}}},
        "box.tailnet-name.ts.net:5111":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:5111"}}},
        "box.tailnet-name.ts.net:18789":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:18789/"}}}},
 "Foreground":{}}`

// diagTailnet is fakeTailnet with controllable CertDomains.
type diagTailnet struct {
	fakeTailnet
	certs []string
}

func (d *diagTailnet) Status(ctx context.Context) (tailscale.Status, error) {
	st, err := d.fakeTailnet.Status(ctx)
	if err == nil && d.certs != nil {
		st.CertDomains = d.certs
	}
	return st, err
}

// The ten checks, in order. Tailscale is the second and never more than「未启用」,
// so neither doctor nor the health point reports a machine without it, or
// without the permission to use it, as broken. The last two need a systemd
// user manager, which this environment does not have unless a test adds one:
// they are off.
var diagWantIDs = []string{"bark", "tailscale", "docker", "ports", "static", "apps", "widgets", "hoststat", "systemd", "linger"}

func TestDiagAllOK(t *testing.T) {
	e := newDiagEnv(t)
	e.dial["127.0.0.1:17800"] = true
	if err := e.st.InsertApp(bg, store.App{ID: "site", HostID: "local", Name: "家庭日报", Kind: "static",
		Owner: "t", Source: "cli", Status: "active", Port: 17800, Health: "up", CreatedAt: 2, UpdatedAt: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Notify.AddDevice(bg, "iphone", "DEVICEKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	e.src.containers = []discover.Container{{Name: "jellyfin"}, {Name: "redis"}}
	e.src.listeners = []discover.Listen{{Port: 5111, Bind: discover.BindLoopback}}
	e.seedCandidates(t, "A", "B", "C")
	if err := e.st.SetSetting(bg, settingLastScan, strconv.FormatInt(e.now.UnixMilli(), 10)); err != nil {
		t.Fatal(err)
	}

	d := e.run(t)
	if d.Summary != "ok" {
		t.Fatalf("summary = %s", d.Summary)
	}
	if len(d.Checks) != len(diagWantIDs) {
		t.Fatalf("%d checks, want %d", len(d.Checks), len(diagWantIDs))
	}
	for i, id := range diagWantIDs {
		if d.Checks[i].ID != id {
			t.Fatalf("check %d = %s, want %s", i, d.Checks[i].ID, id)
		}
		want := "ok"
		if id == "systemd" || id == "linger" || id == "widgets" {
			// Not applicable here, and that is no blemish: the summary stays ok.
			want = "off"
			if (id == "systemd" || id == "linger") && d.Checks[i].Detail != "不适用：这里没有" {
				t.Errorf("%s = %+v", id, d.Checks[i])
			}
		}
		if d.Checks[i].Status != want {
			t.Errorf("%s status = %s (%s), want %s", id, d.Checks[i].Status, d.Checks[i].Detail, want)
		}
	}
	if got := byID(d, "docker").Detail; got != "2 个运行中的容器" {
		t.Errorf("docker detail = %q", got)
	}
	if got := byID(d, "static").Detail; got != "1 个静态页面" {
		t.Errorf("static detail = %q", got)
	}
	if got := byID(d, "apps").Detail; got != "1 个应用" {
		t.Errorf("apps detail = %q", got)
	}
	if got := byID(d, "hoststat"); got.Status != "ok" || got.Detail != "4 核 · 内存 50% · 2 个容器" {
		t.Errorf("hoststat = %+v, want 4 cores, half the memory and both containers", got)
	}
	if got := byID(d, "tailscale"); got.Status != "ok" || got.Detail != "已连接，Hearth 可以修改 serve 配置" || got.FixHint != "" || got.Action != nil {
		t.Errorf("tailscale = %+v, want the one Tailscale row that is fine, with nothing to do", got)
	}
}

// TestDiagHostMetrics: the host metrics check follows the machine. Not being
// Linux is off, not a blemish; a machine that is missing something it should
// have is a warning naming it; the rates that only wait for a second frame
// and a machine without Docker are not missing anything.
func TestDiagHostMetrics(t *testing.T) {
	t.Run("not Linux is off", func(t *testing.T) {
		e := newDiagEnv(t)
		e.host.frame = &hoststat.Frame{Supported: false, Reason: "needs Linux: host metrics are read from /proc (this machine runs darwin)"}
		// With every other check fine, only this one could spoil the summary.
		if _, err := e.svc.Notify.AddDevice(bg, "phone", "EXAMPLEKEY000000", ""); err != nil {
			t.Fatal(err)
		}
		d := e.run(t)
		c := byID(d, "hoststat")
		if c.Status != "off" || c.Detail != "仅支持 Linux" || c.FixHint != "" {
			t.Errorf("hoststat = %+v", c)
		}
		if d.Summary != "ok" {
			t.Errorf("a machine that is not Linux made the summary %s", d.Summary)
		}
	})
	t.Run("missing items are a warning", func(t *testing.T) {
		e := newDiagEnv(t)
		e.host.frame = okFrame()
		e.host.frame.Unavailable = []string{
			"cpu.model: read /proc/cpuinfo: permission denied",
			"processes.top: needs two frames",
			"containers: the Docker socket was not found",
		}
		e.host.frame.Containers, e.host.frame.Docker = nil, &hoststat.Docker{State: hoststat.DockerMissing}
		c := byID(e.run(t), "hoststat")
		if c.Status != "warn" || c.Detail != "1 项读不到：cpu.model: read /proc/cpuinfo: permission denied" || c.FixHint == "" {
			t.Errorf("hoststat = %+v", c)
		}
	})
	t.Run("no frame yet", func(t *testing.T) {
		e := newDiagEnv(t)
		e.host.frame = nil
		d := e.run(t)
		if c := byID(d, "hoststat"); c.Status != "warn" || d.Summary != "warn" {
			t.Errorf("hoststat = %+v, summary %s", c, d.Summary)
		}
	})
	t.Run("a command takes a frame of its own", func(t *testing.T) {
		if runtime.GOOS == "linux" {
			t.Skip("on Linux the frame is the real machine's, whatever it has")
		}
		e := newDiagEnv(t)
		e.host.running = false
		if c := byID(e.run(t), "hoststat"); c.Status != "off" || c.Detail != "仅支持 Linux" {
			t.Errorf("hoststat = %+v", c)
		}
	})
}

func TestDiagScenarios(t *testing.T) {
	t.Run("tailscale is seen, not counted", func(t *testing.T) {
		// Unreachable, stopped, without HTTPS, or without the permission to
		// change anything: each says so as「未启用」under the outlets and
		// points at the network settings page, and none of it reaches the
		// summary, so neither doctor nor the health point reports such a
		// machine as broken.
		const (
			notInstalled = "远程访问、预览 等功能可能需要Tailscale推荐安装"
			noPermission = "已连接，但 Hearth 没有 Tailscale 权限：不能暴露应用，也不能改用 https"
			operatorHint = "在 设置 › 网络与远程访问 把运行 Hearth 的用户设为 operator"
		)
		for _, tc := range []struct {
			name   string
			set    func(tn *diagTailnet)
			detail string
			hint   string
		}{
			{"down", func(tn *diagTailnet) { tn.down = true }, notInstalled, ""},
			{"stopped", func(tn *diagTailnet) { tn.state = "Stopped" }, notInstalled, ""},
			{"no https", func(tn *diagTailnet) { tn.certs = []string{} }, "已连接，但没有开启 HTTPS 证书", ""},
			{"reads refused", func(tn *diagTailnet) { tn.denied = true }, noPermission, operatorHint},
			{"no permission", func(tn *diagTailnet) { tn.knownRefused = true }, noPermission, operatorHint},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e := newDiagEnv(t)
				tc.set(e.tn)
				// With every other check fine, only Tailscale could spoil the summary.
				if _, err := e.svc.Notify.AddDevice(bg, "iphone", "DEVICEKEY123456", ""); err != nil {
					t.Fatal(err)
				}
				d := e.run(t)
				if d.Summary != "ok" || len(d.Checks) != len(diagWantIDs) {
					t.Errorf("summary = %s, checks = %+v", d.Summary, d.Checks)
				}
				c := byID(d, "tailscale")
				if c.Status != "off" || c.Detail != tc.detail || c.FixHint != tc.hint {
					t.Errorf("tailscale = %+v, want off, %q and the hint %q", c, tc.detail, tc.hint)
				}
				if c.Action == nil || c.Action.Kind != "settings" || c.Action.Page != "network" || c.Action.Label != "去配置" {
					t.Errorf("action = %+v, want the network settings page behind「去配置」", c.Action)
				}
			})
		}
	})
	t.Run("no outlet at all", func(t *testing.T) {
		e := newDiagEnv(t)
		d := e.run(t)
		c := byID(d, "bark")
		if c.Status != "off" || c.Detail != "还没有设备接收推送：没有 Web Push 订阅，也没有 Bark 设备" {
			t.Errorf("bark = %+v", c)
		}
		if c.FixHint != "在 设置 › 通知 打开 Web Push（仅 HTTPS），或添加 Bark 设备" {
			t.Errorf("fix_hint = %q", c.FixHint)
		}
		if c.Action == nil || c.Action.Page != "notify" || c.Action.Label != "去配置" {
			t.Errorf("action = %+v, want notify settings navigation behind「去配置」", c.Action)
		}
		if d.Summary != "ok" {
			t.Errorf("summary with no outlet = %s, want ok", d.Summary)
		}
	})
	t.Run("only a Web Push subscription is an outlet", func(t *testing.T) {
		e := newDiagEnv(t)
		if _, _, err := e.svc.Notify.SavePush(bg, PushSaveRequest{Endpoint: "https://web.push.apple.com/abc-1234", Keys: validKeys(t), Name: "Safari · iOS"}); err != nil {
			t.Fatal(err)
		}
		c := byID(e.run(t), "bark")
		if c.Status != "ok" || c.Detail != "1 个推送订阅、0 台 Bark 设备" {
			t.Errorf("bark = %+v", c)
		}
	})
	t.Run("last delivery failed", func(t *testing.T) {
		e := newDiagEnv(t)
		if _, err := e.svc.Notify.AddDevice(bg, "iphone", "DEVICEKEY123456", ""); err != nil {
			t.Fatal(err)
		}
		n := store.Notification{Title: "t", Body: "b", RequestedLevel: "active", Level: "active", CreatedAt: 1,
			Deliveries: []store.Delivery{{Outlet: "bark", Device: "iphone", Status: "failed", Error: "bark: HTTP 500"}}}
		if _, err := e.st.InsertNotification(bg, n); err != nil {
			t.Fatal(err)
		}
		c := byID(e.run(t), "bark")
		if c.Status != "warn" || c.Detail != "最近一次投递失败：bark: HTTP 500" {
			t.Errorf("bark = %+v", c)
		}
	})
	t.Run("docker off and denied", func(t *testing.T) {
		e := newDiagEnv(t)
		e.src.contErr = discover.ErrNoDocker
		c := byID(e.run(t), "docker")
		if c.Status != "off" || c.Detail != "未发现 Docker" {
			t.Errorf("docker = %+v", c)
		}
		e.src.contErr = discover.ErrDockerDenied
		c = byID(e.run(t), "docker")
		if c.Status != "warn" || c.Detail != "没有读取 docker.sock 的权限" {
			t.Errorf("docker = %+v", c)
		}
		if c.FixHint != "sudo usermod -aG docker $USER，重新登录后重启 hearth" {
			t.Errorf("fix_hint = %q", c.FixHint)
		}
	})
	t.Run("no proc", func(t *testing.T) {
		e := newDiagEnv(t)
		e.src.listenErr = discover.ErrNoProc
		c := byID(e.run(t), "ports")
		if c.Status != "off" || c.Detail != "仅支持 Linux" {
			t.Errorf("ports = %+v", c)
		}
	})
	t.Run("last scan in utc", func(t *testing.T) {
		e := newDiagEnv(t)
		e.now = time.Date(2026, 11, 16, 9, 30, 0, 0, time.UTC)
		e.src.listeners = []discover.Listen{{Port: 5111, Bind: discover.BindLoopback}}
		e.seedCandidates(t, "A", "B", "C")
		if err := e.st.SetSetting(bg, settingLastScan, strconv.FormatInt(e.now.UnixMilli(), 10)); err != nil {
			t.Fatal(err)
		}
		c := byID(e.run(t), "ports")
		if c.Status != "ok" || c.Detail != "上次扫描 2026-11-16 09:30，3 个候选" {
			t.Errorf("ports = %+v", c)
		}
	})
	t.Run("static not hosted", func(t *testing.T) {
		e := newDiagEnv(t)
		if err := e.st.InsertApp(bg, store.App{ID: "site", HostID: "local", Name: "家庭日报", Kind: "static",
			Owner: "t", Source: "cli", Status: "active", Port: 17800, CreatedAt: 1, UpdatedAt: 1}); err != nil {
			t.Fatal(err)
		}
		c := byID(e.run(t), "static")
		if c.Status != "bad" || c.Detail != "1 个没有在托管：家庭日报" {
			t.Errorf("static = %+v", c)
		}
		if c.FixHint != "确认 hearth serve 正在运行，静态页面由它托管" {
			t.Errorf("fix_hint = %q", c.FixHint)
		}
	})
	t.Run("app down", func(t *testing.T) {
		e := newDiagEnv(t)
		if err := e.st.InsertApp(bg, store.App{ID: "demo", HostID: "local", Name: "Demo", Kind: "service",
			Owner: "t", Source: "cli", Status: "active", Port: 5111, Health: "down", CreatedAt: 1, UpdatedAt: 1}); err != nil {
			t.Fatal(err)
		}
		c := byID(e.run(t), "apps")
		if c.Status != "warn" || c.Detail != "1 个已停止：Demo" {
			t.Errorf("apps = %+v", c)
		}
	})
}

// sysdOff is the pair where there is no systemd user session to ask.
func sysdOff(why string) []DiagnosticCheck {
	return []DiagnosticCheck{
		{ID: "systemd", Title: "systemd 用户服务", Status: "off", Detail: "不适用：" + why},
		{ID: "linger", Title: "Linger", Status: "off", Detail: "不适用：" + why},
	}
}

func TestDiagServiceChecks(t *testing.T) {
	// installed is a machine as an install with linger on leaves it.
	installed := func(t *testing.T, f *fakeSysd) { f.installed(t, defaultSpec()); f.linger = true }
	for _, tc := range []struct {
		name      string
		setUp     func(t *testing.T, f *fakeSysd)
		available error
		want      []DiagnosticCheck
		summary   string
	}{
		{
			name: "not linux",
			available: herr.New("service_unsupported", "hearth service needs systemd user services, which only Linux has",
				"this machine runs darwin: start Hearth with hearth serve instead"),
			want: sysdOff("仅支持 Linux"), summary: "ok",
		},
		{
			name:      "no user session, as in a container",
			available: errors.New("systemctl --user show -p Version: exit status 1: Failed to connect to bus: No medium found"),
			want:      sysdOff("没有可用的 systemd 用户会话"), summary: "ok",
		},
		{
			name:  "installed, running, linger on",
			setUp: installed,
			want: []DiagnosticCheck{
				ok("systemd", "systemd 用户服务", "运行中（PID 4242）"),
				ok("linger", "Linger", "已开启：没有登录时服务照常运行，开机也会启动"),
			},
			summary: "ok",
		},
		{
			name:  "installed, running, linger off",
			setUp: func(t *testing.T, f *fakeSysd) { installed(t, f); f.linger = false },
			want: []DiagnosticCheck{
				ok("systemd", "systemd 用户服务", "运行中（PID 4242）"),
				{ID: "linger", Title: "Linger", Status: "warn", Detail: "没有开启：退出登录后（包括 SSH 会话结束）服务很快就会停止，开机也不会自动启动", FixHint: LingerCommand},
			},
			summary: "warn",
		},
		{
			name:  "running without a pid to show",
			setUp: func(t *testing.T, f *fakeSysd) { installed(t, f); f.linger = true; f.state.MainPID = 0 },
			want: []DiagnosticCheck{
				ok("systemd", "systemd 用户服务", "运行中"),
				ok("linger", "Linger", "已开启：没有登录时服务照常运行，开机也会启动"),
			},
			summary: "ok",
		},
		{
			name: "not installed",
			want: []DiagnosticCheck{
				{ID: "systemd", Title: "systemd 用户服务", Status: "warn", Detail: "没有安装为 systemd 用户服务", FixHint: "hearth service install"},
				{ID: "linger", Title: "Linger", Status: "warn", Detail: "没有开启：退出登录后（包括 SSH 会话结束）服务很快就会停止，开机也不会自动启动", FixHint: LingerCommand},
			},
			summary: "warn",
		},
		{
			name:  "written, never read by systemd",
			setUp: func(t *testing.T, f *fakeSysd) { f.withUnit(t, defaultSpec()); f.linger = true },
			want: []DiagnosticCheck{
				{ID: "systemd", Title: "systemd 用户服务", Status: "warn", Detail: "单元文件在，但 systemd 还没有读到它", FixHint: "hearth service install"},
				ok("linger", "Linger", "已开启：没有登录时服务照常运行，开机也会启动"),
			},
			summary: "warn",
		},
		{
			name: "failed",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.withUnit(t, defaultSpec())
				f.state = UnitStateOf(ParseProperties(showFailed))
				f.linger = true
			},
			want: []DiagnosticCheck{
				{ID: "systemd", Title: "systemd 用户服务", Status: "warn", Detail: "已安装，但启动失败", FixHint: JournalCommand},
				ok("linger", "Linger", "已开启：没有登录时服务照常运行，开机也会启动"),
			},
			summary: "warn",
		},
		{
			name: "stopped",
			setUp: func(t *testing.T, f *fakeSysd) {
				f.withUnit(t, defaultSpec())
				f.state = UnitStateOf(ParseProperties(showStopped))
				f.linger = true
			},
			want: []DiagnosticCheck{
				{ID: "systemd", Title: "systemd 用户服务", Status: "warn", Detail: "已安装，但没有在运行", FixHint: "systemctl --user restart hearth"},
				ok("linger", "Linger", "已开启：没有登录时服务照常运行，开机也会启动"),
			},
			summary: "warn",
		},
		{
			name:  "loginctl cannot say",
			setUp: func(t *testing.T, f *fakeSysd) { installed(t, f); f.lingerErr = errors.New("loginctl: boom") },
			want: []DiagnosticCheck{
				ok("systemd", "systemd 用户服务", "运行中（PID 4242）"),
				{ID: "linger", Title: "Linger", Status: "warn", Detail: "读不到 linger 是否开启：loginctl: boom", FixHint: LingerCommand},
			},
			summary: "warn",
		},
		{
			name: "systemctl fails after answering the probe",
			setUp: func(t *testing.T, f *fakeSysd) {
				installed(t, f)
				f.linger = true
				f.unitErr = errors.New("systemctl --user show hearth.service: boom")
			},
			want: []DiagnosticCheck{
				{ID: "systemd", Title: "systemd 用户服务", Status: "warn", Detail: "读不到服务状态：systemctl --user show hearth.service: boom"},
				ok("linger", "Linger", "已开启：没有登录时服务照常运行，开机也会启动"),
			},
			summary: "warn",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newDiagEnv(t)
			// With every other check fine, only these two can move the summary.
			if _, err := e.svc.Notify.AddDevice(bg, "iphone", "DEVICEKEY123456", ""); err != nil {
				t.Fatal(err)
			}
			f := newFakeSysd()
			f.available = tc.available
			if tc.setUp != nil {
				tc.setUp(t, f)
			}
			e.withSysd(f)
			d := e.run(t)
			got := d.Checks[len(d.Checks)-2:]
			if len(d.Checks) != len(diagWantIDs) || got[0].ID != "systemd" || got[1].ID != "linger" {
				t.Fatalf("checks = %+v", d.Checks)
			}
			for i := range tc.want {
				gotCopy := got[i]
				gotCopy.Action = nil
				if gotCopy != tc.want[i] {
					t.Errorf("%s = %+v, want %+v", got[i].ID, got[i], tc.want[i])
				}
			}
			if d.Summary != tc.summary {
				t.Errorf("summary = %s, want %s: %+v", d.Summary, tc.summary, got)
			}
		})
	}
}

// Without anything to ask, as where the CLI wired no Sysd, both are off.
func TestDiagServiceChecksWithoutSysd(t *testing.T) {
	e := newDiagEnv(t)
	if _, err := e.svc.Notify.AddDevice(bg, "iphone", "DEVICEKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	d := e.run(t)
	n := len(d.Checks)
	if d.Summary != "ok" || n != len(diagWantIDs) || d.Checks[n-2] != sysdOff("这里没有")[0] || d.Checks[n-1] != sysdOff("这里没有")[1] {
		t.Fatalf("summary = %s, checks = %+v", d.Summary, d.Checks)
	}
}

func TestDiagWidgetsAndProbes(t *testing.T) {
	e := newDiagEnv(t)
	e.dial["127.0.0.1:5111"] = true

	// Seed an app with a declared hosted widget + overflow report -> widgets check warns.
	if err := e.st.InsertApp(bg, store.App{
		ID: "plex", HostID: "local", Name: "Plex", Kind: "service", Port: 5111,
		Owner: "t", Source: "cli", Status: "active", Health: "down",
		Widgets:   `[{"name":"card","sizes":["m"],"page":{"hosting":"hearth","version":1}}]`,
		CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	ovx, ovy, emp := 18, 0, false
	if _, err := e.svc.UI.SaveWidgetReports(bg, "plex", "card", []WidgetReportIn{{
		Size: "m", Device: "desktop",
		OverflowX: &ovx, OverflowY: &ovy, Empty: &emp, Viewport: "1280x800",
	}}); err != nil {
		t.Fatal(err)
	}

	d := e.run(t)
	wc := byID(d, "widgets")
	if wc.Status != "warn" || wc.Action == nil || wc.Action.Kind != "app" || wc.Action.AppID != "plex" {
		t.Fatalf("widgets check = %+v", wc)
	}
	if d.Runtime == nil || d.Runtime.AppCount != 1 || d.Runtime.WidgetCount != 1 {
		t.Fatalf("runtime = %+v", d.Runtime)
	}

	// ProbeHealth immediately probes active apps and updates health to up.
	hrep, err := e.svc.Diag.ProbeHealth(bg)
	if err != nil {
		t.Fatal(err)
	}
	if hrep.Probed != 1 || hrep.Up != 1 || hrep.Down != 0 {
		t.Fatalf("ProbeHealth = %+v", hrep)
	}
	updated, err := e.st.GetApp(bg, "plex")
	if err != nil || updated.Health != "up" {
		t.Fatalf("updated app health = %q, err = %v", updated.Health, err)
	}
}

func TestDiagWidgetsIgnoresBuiltinReports(t *testing.T) {
	e := newDiagEnv(t)

	if err := e.st.InsertApp(bg, store.App{
		ID: "system", HostID: "local", Name: "机器状态", Kind: "builtin",
		Owner: "hearth", Source: "builtin", Status: "active",
		Widgets:   `[{"name":"overview","sizes":["s","m","l","xl"],"page":{"hosting":"builtin"}}]`,
		CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	ovx, ovy, emp := 0, 0, true
	if _, err := e.svc.UI.SaveWidgetReports(bg, "system", "overview", []WidgetReportIn{{
		Size: "xl", Device: "desktop",
		OverflowX: &ovx, OverflowY: &ovy, Empty: &emp, Viewport: "1280x730",
	}}); err != nil {
		t.Fatal(err)
	}

	d := e.run(t)
	wc := byID(d, "widgets")
	if wc.Status != "off" {
		t.Fatalf("builtin widget should not trigger widgets warning: %+v", wc)
	}
	if d.Runtime == nil || d.Runtime.WidgetCount != 1 {
		t.Fatalf("runtime widget count = %+v, want 1", d.Runtime)
	}
}
