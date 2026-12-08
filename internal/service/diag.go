package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/hoststat"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/version"
)

// DiagAction describes a direct UI navigation or copyable fix command for a check.
type DiagAction struct {
	Kind    string `json:"kind"` // settings | app | command
	Page    string `json:"page,omitempty"`
	AppID   string `json:"app_id,omitempty"`
	Command string `json:"command,omitempty"`
	Label   string `json:"label"`
}

// DiagRuntime holds runtime, storage, and push-proxy overview metrics for
// the diagnostics page and redacted diagnostic reports.
type DiagRuntime struct {
	Version     string `json:"version"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Listen      string `json:"listen,omitempty"`
	DBBytes     int64  `json:"db_bytes,omitempty"`
	AppCount    int    `json:"app_count"`
	WidgetCount int    `json:"widget_count"`
	PushCount   int    `json:"push_count"`
	BarkCount   int    `json:"bark_count"`
	PushProxy   string `json:"push_proxy,omitempty"`
	HealedProxy string `json:"healed_proxy,omitempty"`
}

// HealthProbeItem is the immediate re-probe outcome of one app.
type HealthProbeItem struct {
	AppID  string `json:"app_id"`
	Name   string `json:"name"`
	Health string `json:"health"` // up | down | unknown
	Probed bool   `json:"probed"`
}

// HealthProbeReport is returned by POST /api/diagnostics/health-probe.
type HealthProbeReport struct {
	CheckedAt int64             `json:"checked_at"`
	Probed    int               `json:"probed"`
	Up        int               `json:"up"`
	Down      int               `json:"down"`
	Items     []HealthProbeItem `json:"items"`
}

// DiagnosticCheck is one item of a diagnostics run.
type DiagnosticCheck struct {
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Status  string      `json:"status"` // ok | warn | bad | off
	Detail  string      `json:"detail"`
	FixHint string      `json:"fix_hint,omitempty"`
	Action  *DiagAction `json:"action,omitempty"`
}

// Diagnostics is the whole check round.
type Diagnostics struct {
	CheckedAt int64             `json:"checked_at"`
	Summary   string            `json:"summary"` // ok | warn | bad
	Checks    []DiagnosticCheck `json:"checks"`
	Runtime   *DiagRuntime      `json:"runtime,omitempty"`
}

// DiagService runs the machine diagnostics. It reads the services' state
// through the one AppService everything else uses, so what it says about
// Tailscale is what the network settings page says.
type DiagService struct {
	d    Deps
	apps *AppService
}

func newDiagService(d Deps, apps *AppService) *DiagService {
	return &DiagService{d: d, apps: apps}
}

// goConfigure is the button of a row that is merely not set up: it opens the
// settings page that says how.
const goConfigure = "去配置"

// One check may spend at most 2 seconds; the whole round at most 5.
const (
	diagCheckTimeout = 2 * time.Second
	diagRoundTimeout = 5 * time.Second
)

// Run executes the ten diagnostic checks in order. Tailscale is the second,
// to be seen and not to count: a machine without it is the normal case, and
// one where Hearth may read its serve config but not change it works on the
// LAN all the same, so its row is never a warning. The network settings page
// says how to see about it.
func (s *DiagService) Run(ctx context.Context) (Diagnostics, error) {
	ctx, cancel := context.WithTimeout(ctx, diagRoundTimeout)
	defer cancel()
	out := Diagnostics{CheckedAt: s.d.Now().UnixMilli(), Checks: []DiagnosticCheck{}}

	// 1. 通知出口：Web Push 订阅或 Bark 设备，有一种就算配置好了.
	notify := newNotifyService(s.d)
	devs, err := notify.ListDevices(ctx)
	if err != nil {
		return Diagnostics{}, err
	}
	subs, err := notify.subscriptions(ctx)
	if err != nil {
		return Diagnostics{}, err
	}
	var pushFailErr string
	for _, sub := range subs {
		if sub.LastError != "" {
			pushFailErr = sub.LastError
			break
		}
	}
	switch d, _, okDel, err := s.d.Store.Reads().LatestDelivery(ctx); {
	case err != nil:
		return Diagnostics{}, storeErr(err, "failed to read the latest delivery")
	case len(devs) == 0 && len(subs) == 0:
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "bark",
			Title:   "通知出口",
			Status:  "off",
			Detail:  "还没有设备接收推送：没有 Web Push 订阅，也没有 Bark 设备",
			FixHint: "在 设置 › 通知 打开 Web Push（仅 HTTPS），或添加 Bark 设备",
			Action:  &DiagAction{Kind: "settings", Page: "notify", Label: goConfigure},
		})
	case okDel && d.Status == "failed":
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "bark",
			Title:   "通知出口",
			Status:  "warn",
			Detail:  "最近一次投递失败：" + d.Error,
			FixHint: "在 设置 › 通知 给对应设备发送测试",
			Action:  &DiagAction{Kind: "settings", Page: "notify", Label: "打开通知设置"},
		})
	case pushFailErr != "":
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "bark",
			Title:   "通知出口",
			Status:  "warn",
			Detail:  "推送订阅最近投递失败：" + pushFailErr,
			FixHint: "可在下方主动探测推送网络，或在 设置 › 通知 发送测试",
			Action:  &DiagAction{Kind: "settings", Page: "notify", Label: "打开通知设置"},
		})
	default:
		out.Checks = append(out.Checks, ok("bark", "通知出口", fmt.Sprintf("%d 个推送订阅、%d 台 Bark 设备", len(subs), len(devs))))
	}

	// 2. Tailscale.
	out.Checks = append(out.Checks, s.tailnetCheck(ctx))

	// 3. Docker.
	cctx, ccancel := checkCtx(ctx)
	cs, derr := s.d.Discover.Containers(cctx)
	ccancel()
	switch {
	case derr == nil:
		out.Checks = append(out.Checks, ok("docker", "Docker", fmt.Sprintf("%d 个运行中的容器", len(cs))))
	case errors.Is(derr, discover.ErrDockerDenied):
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "docker",
			Title:   "Docker",
			Status:  "warn",
			Detail:  "没有读取 docker.sock 的权限",
			FixHint: "sudo usermod -aG docker $USER，重新登录后重启 hearth",
			Action:  &DiagAction{Kind: "command", Command: "sudo usermod -aG docker $USER", Label: "复制修复命令"},
		})
	default: // ErrNoDocker, or the socket is otherwise unusable
		out.Checks = append(out.Checks, off("docker", "Docker", "未发现 Docker"))
	}

	// 4. 端口扫描.
	cctx, ccancel = checkCtx(ctx)
	_, lerr := s.d.Discover.Listeners(cctx)
	ccancel()
	if errors.Is(lerr, discover.ErrNoProc) {
		out.Checks = append(out.Checks, off("ports", "端口扫描", "仅支持 Linux"))
	} else if v, has, serr := s.d.Store.Reads().Setting(ctx, settingLastScan); serr != nil {
		return Diagnostics{}, storeErr(serr, "failed to read the scan time")
	} else if ms, perr := strconv.ParseInt(v, 10, 64); !has || perr != nil {
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID: "ports", Title: "端口扫描", Status: "ok", Detail: "尚未扫描",
			Action: &DiagAction{Kind: "settings", Page: "apps", Label: "前往应用管理"},
		})
	} else if count, _, _, cerr := s.d.Store.Reads().CandidatesStamp(ctx); cerr != nil {
		return Diagnostics{}, storeErr(cerr, "failed to count the candidates")
	} else {
		when := time.UnixMilli(ms).In(s.d.Now().Location()).Format("2006-01-02 15:04")
		out.Checks = append(out.Checks, ok("ports", "端口扫描", fmt.Sprintf("上次扫描 %s，%d 个候选", when, count)))
	}

	// 5, 6 & 7. 静态页面托管, 应用健康 and 组件与预览 share the app list.
	apps, err := s.d.Store.ListApps(ctx)
	if err != nil {
		return Diagnostics{}, storeErr(err, "failed to list apps")
	}
	statics := []App{}
	for _, a := range apps {
		if appKind(a) == "static" {
			statics = append(statics, a)
		}
	}
	if len(statics) == 0 {
		out.Checks = append(out.Checks, ok("static", "静态页面托管", "没有静态页面"))
	} else {
		cctx, ccancel := checkCtx(ctx)
		var notHosted []string
		var firstStaticID string
		for _, a := range statics {
			if a.Port <= 0 || s.d.Dial(cctx, "127.0.0.1:"+strconv.Itoa(a.Port)) != nil {
				if firstStaticID == "" {
					firstStaticID = a.ID
				}
				notHosted = append(notHosted, a.Name)
			}
		}
		ccancel()
		if len(notHosted) == 0 {
			out.Checks = append(out.Checks, ok("static", "静态页面托管", fmt.Sprintf("%d 个静态页面", len(statics))))
		} else {
			out.Checks = append(out.Checks, DiagnosticCheck{
				ID:      "static",
				Title:   "静态页面托管",
				Status:  "bad",
				Detail:  fmt.Sprintf("%d 个没有在托管：%s", len(notHosted), strings.Join(firstUpTo(notHosted, 3), "、")),
				FixHint: "确认 hearth serve 正在运行，静态页面由它托管",
				Action:  &DiagAction{Kind: "app", AppID: firstStaticID, Label: "查看应用"},
			})
		}
	}
	var down []string
	var firstDownID string
	for _, a := range apps {
		if a.Health == "down" {
			if firstDownID == "" {
				firstDownID = a.ID
			}
			down = append(down, a.Name)
		}
	}
	if len(down) == 0 {
		out.Checks = append(out.Checks, ok("apps", "应用健康", fmt.Sprintf("%d 个应用", len(apps))))
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:     "apps",
			Title:  "应用健康",
			Status: "warn",
			Detail: fmt.Sprintf("%d 个已停止：%s", len(down), strings.Join(firstUpTo(down, 3), "、")),
			Action: &DiagAction{Kind: "app", AppID: firstDownID, Label: "查看应用"},
		})
	}

	widgetsCheck, totalWidgets := s.widgetsCheck(ctx, apps)
	out.Checks = append(out.Checks, widgetsCheck)

	// 8. 主机指标：the official apps' data.
	out.Checks = append(out.Checks, s.hostMetricsCheck(ctx))

	// 9 & 10. The systemd user service, and linger.
	out.Checks = append(out.Checks, s.serviceChecks(ctx)...)

	out.Summary = "ok"
	for _, c := range out.Checks {
		if c.Status == "bad" {
			out.Summary = "bad"
			break
		}
		if c.Status == "warn" {
			out.Summary = "warn"
		}
	}
	out.Runtime = s.runtimeSummary(ctx, len(apps), totalWidgets, len(subs), len(devs))
	return out, nil
}

// tailnetCheck is the row about Tailscale, right under the outlets. It is
// never a warning: a machine without Tailscale is the normal case, and one
// where Hearth may read its serve config but not change it works on the LAN
// all the same. Each of those is「未启用」with where to see about it; only a
// Tailscale Hearth may change is「正常」. The look is the network page's, so
// the two never disagree.
func (s *DiagService) tailnetCheck(ctx context.Context) DiagnosticCheck {
	const id, title = "tailscale", "Tailscale"
	cctx, cancel := checkCtx(ctx)
	defer cancel()
	look := s.apps.tailnetLookForUse(cctx)
	c := DiagnosticCheck{ID: id, Title: title, Status: "off", Action: &DiagAction{Kind: "settings", Page: "network", Label: goConfigure}}
	switch look.State {
	case TailnetConnected:
		return ok(id, title, "已连接，Hearth 可以修改 serve 配置")
	case TailnetDenied:
		c.Detail = "已连接，但 Hearth 没有 Tailscale 权限：不能暴露应用，也不能改用 https"
		c.FixHint = "在 设置 › 网络与远程访问 把运行 Hearth 的用户设为 operator"
	case TailnetNoHTTPS:
		c.Detail = "已连接，但没有开启 HTTPS 证书"
	default: // not installed, or not logged in
		c.Detail = "远程访问、预览 等功能可能需要Tailscale推荐安装"
	}
	return c
}

func (s *DiagService) widgetsCheck(ctx context.Context, apps []App) (DiagnosticCheck, int) {
	r := s.d.Store.Reads()
	uiSvc := newUIService(s.d)
	total := 0
	customTotal := 0
	var badApps []string
	var firstBadID string
	lintCount := 0
	reportFailCount := 0
	for _, a := range apps {
		decls := parseWidgets(a.Widgets)
		total += len(decls)
		var custom []WidgetDecl
		for _, w := range decls {
			if w.EffectiveHosting() == WidgetHostingBuiltin {
				continue
			}
			custom = append(custom, w)
		}
		customTotal += len(custom)
		if len(custom) == 0 {
			continue
		}
		appBad := false
		for _, w := range custom {
			if lint, err := widgetLint(ctx, r, a.ID, w); err == nil && lint != nil && len(lint.Findings) > 0 {
				lintCount += len(lint.Findings)
				appBad = true
			}
		}
		if reps, err := uiSvc.widgetReports(ctx, r, a.ID, custom); err == nil {
			for _, rep := range reps {
				if !rep.Stale && (rep.OverflowX > 0 || rep.OverflowY > 0 || rep.Empty) {
					reportFailCount++
					appBad = true
				}
			}
		}
		if appBad {
			if firstBadID == "" {
				firstBadID = a.ID
			}
			badApps = append(badApps, a.Name)
		}
	}
	if customTotal == 0 {
		return off("widgets", "组件与预览", "还没有声明自定义组件"), total
	}
	if len(badApps) == 0 {
		return ok("widgets", "组件与预览", fmt.Sprintf("%d 个组件正常", customTotal)), total
	}
	return DiagnosticCheck{
		ID:      "widgets",
		Title:   "组件与预览",
		Status:  "warn",
		Detail:  fmt.Sprintf("%s 有组件问题（规范 %d 条、实测异常 %d 条）", strings.Join(firstUpTo(badApps, 3), "、"), lintCount, reportFailCount),
		FixHint: "在对应应用页查看检查报告或复制上下文让 agent 修复",
		Action:  &DiagAction{Kind: "app", AppID: firstBadID, Label: "查看问题应用"},
	}, total
}

func (s *DiagService) runtimeSummary(ctx context.Context, apps, widgets, pushes, barks int) *DiagRuntime {
	rt := &DiagRuntime{
		Version:     version.Version,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		Listen:      s.d.SelfListen,
		AppCount:    apps,
		WidgetCount: widgets,
		PushCount:   pushes,
		BarkCount:   barks,
	}
	if s.d.DataDir != "" {
		if info, err := os.Stat(filepath.Join(s.d.DataDir, "hearth.db")); err == nil {
			rt.DBBytes = info.Size()
		}
	}
	if rawProxy, ok, err := s.d.Store.Reads().Setting(ctx, settingPushProxy); err == nil && ok && rawProxy != "" {
		rt.PushProxy = maskProxy(rawProxy)
	}
	if wp, ok := s.d.Push.(*outlet.WebPush); ok {
		if hp := wp.HealedProxy(); hp != "" {
			rt.HealedProxy = maskProxy(hp)
		}
	}
	return rt
}

// ProbePush actively tests TLS/HTTP connectivity from Hearth to Web Push endpoints
// over direct connection, environment proxy, configured proxy, and local proxies.
func (s *DiagService) ProbePush(ctx context.Context) (outlet.PushProbeReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	rawProxy, _, err := s.d.Store.Reads().Setting(ctx, settingPushProxy)
	if err != nil {
		return outlet.PushProbeReport{}, storeErr(err, "failed to read push proxy setting")
	}
	wp, ok := s.d.Push.(*outlet.WebPush)
	if !ok || wp == nil {
		wp = &outlet.WebPush{DiscoverProxies: outlet.DiscoverLocalProxies}
	}
	return wp.Probe(ctx, rawProxy), nil
}

// ProbeHealth immediately probes all active apps without waiting for the
// background ticker and records the updated health state.
func (s *DiagService) ProbeHealth(ctx context.Context) (HealthProbeReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	apps, err := s.d.Store.ListApps(ctx)
	if err != nil {
		return HealthProbeReport{}, storeErr(err, "failed to list apps")
	}
	now := s.d.Now()
	rep := HealthProbeReport{
		CheckedAt: now.UnixMilli(),
		Items:     make([]HealthProbeItem, 0, len(apps)),
	}
	for _, sa := range apps {
		pctx, pcancel := context.WithTimeout(ctx, 2*time.Second)
		up, probed := probeApp(pctx, s.d, sa)
		pcancel()
		if !probed {
			rep.Items = append(rep.Items, HealthProbeItem{
				AppID:  sa.ID,
				Name:   sa.Name,
				Health: sa.Health,
				Probed: false,
			})
			continue
		}
		rep.Probed++
		next := "down"
		if up {
			next = "up"
			rep.Up++
		} else {
			rep.Down++
		}
		stored := sa.Health
		if stored == "" {
			stored = "unknown"
		}
		if err := s.d.Store.SetAppHealth(ctx, sa.ID, next, now.UnixMilli(), next != stored, now.Unix()); err != nil && err != store.ErrNotFound {
			return HealthProbeReport{}, storeErr(err, "failed to save probed health")
		}
		rep.Items = append(rep.Items, HealthProbeItem{
			AppID:  sa.ID,
			Name:   sa.Name,
			Health: next,
			Probed: true,
		})
	}
	return rep, nil
}

// serviceChecks are the two about the systemd user service: whether hearth
// serve runs under it, and whether it outlives the last login (linger).
// Where there is none to ask (another operating system, a container) both
// are off: not a problem, and nothing to fix. The pair shares one check's
// time, as the checks before it each take one.
func (s *DiagService) serviceChecks(ctx context.Context) []DiagnosticCheck {
	const titleService, titleLinger = "systemd 用户服务", "Linger"
	if s.d.Sysd == nil {
		return serviceOffChecks(titleService, titleLinger, "这里没有")
	}
	ctx, cancel := checkCtx(ctx)
	defer cancel()
	if err := s.d.Sysd.Available(ctx); err != nil {
		var he *herr.Error
		if errors.As(err, &he) && he.Code == "service_unsupported" {
			return serviceOffChecks(titleService, titleLinger, "仅支持 Linux")
		}
		return serviceOffChecks(titleService, titleLinger, "没有可用的 systemd 用户会话")
	}
	unit, uerr := s.d.Sysd.Unit(ctx)
	_, _, exists, _ := s.d.Sysd.ReadUnit()
	service := DiagnosticCheck{ID: "systemd", Title: titleService, Status: "warn"}
	switch {
	case uerr != nil:
		service.Detail = "读不到服务状态：" + uerr.Error()
	case unit.Running():
		service = ok("systemd", titleService, "运行中"+pidSuffix(unit))
	case exists && !unit.Loaded:
		service.Detail, service.FixHint = "单元文件在，但 systemd 还没有读到它", "hearth service install"
	case unit.Failed():
		service.Detail, service.FixHint = "已安装，但启动失败", JournalCommand
	case unit.Loaded:
		service.Detail, service.FixHint = "已安装，但没有在运行", "systemctl --user restart hearth"
	default:
		service.Detail, service.FixHint = "没有安装为 systemd 用户服务", "hearth service install"
	}
	linger := DiagnosticCheck{ID: "linger", Title: titleLinger, Status: "warn"}
	switch on, err := s.d.Sysd.Linger(ctx); {
	case err != nil:
		linger.Detail, linger.FixHint = "读不到 linger 是否开启："+err.Error(), LingerCommand
	case on:
		linger = ok("linger", titleLinger, "已开启：没有登录时服务照常运行，开机也会启动")
	default:
		linger.Detail, linger.FixHint = "没有开启：退出登录后（包括 SSH 会话结束）服务很快就会停止，开机也不会自动启动", LingerCommand
	}
	return []DiagnosticCheck{service, linger}
}

// serviceOffChecks is the pair where there is no systemd user session.
func serviceOffChecks(titleService, titleLinger, why string) []DiagnosticCheck {
	return []DiagnosticCheck{
		off("systemd", titleService, "不适用："+why),
		off("linger", titleLinger, "不适用："+why),
	}
}

// hostMetricsCheck says whether the machine can be read for the official
// apps. Anywhere but Linux that is not a problem to fix, so the check is off
// there. On Linux the running server's newest frame is looked at; a command
// that looks once takes one frame of its own, whose rates wait for a second
// frame and are not held against it. A machine that is missing something
// it should have is a warning with what is missing; Docker not being there
// is none.
func (s *DiagService) hostMetricsCheck(ctx context.Context) DiagnosticCheck {
	const id, title = "hoststat", "主机指标"
	var f *hoststat.Frame
	if src := s.d.HostMetrics; src != nil && src.Running() {
		f = src.Latest()
	} else {
		cctx, ccancel := checkCtx(ctx)
		f = hoststat.Sample(cctx)
		ccancel()
	}
	switch {
	case f == nil:
		return DiagnosticCheck{ID: id, Title: title, Status: "warn", Detail: "还没有读到这一台机器的数据"}
	case !f.Supported:
		return off(id, title, "仅支持 Linux")
	}
	what := fmt.Sprintf("%d 核", f.CPU.Cores)
	if f.Memory != nil {
		what += fmt.Sprintf(" · 内存 %.0f%%", f.Memory.Percent)
	}
	if f.Containers != nil {
		what += fmt.Sprintf(" · %d 个容器", len(f.Containers.List))
	}
	if missing := f.Missing(); len(missing) > 0 {
		return DiagnosticCheck{ID: id, Title: title, Status: "warn",
			Detail:  fmt.Sprintf("%d 项读不到：%s", len(missing), strings.Join(firstUpTo(missing, 3), "、")),
			FixHint: "GET /apps/" + builtin.SystemID + "/api/metrics 的 unavailable 里写着每一项的原因"}
	}
	return ok(id, title, what)
}

// pidSuffix is the main process of a running unit, "（PID 4242）".
func pidSuffix(u UnitState) string {
	if u.MainPID <= 0 {
		return ""
	}
	return fmt.Sprintf("（PID %d）", u.MainPID)
}

func ok(id, title, detail string) DiagnosticCheck {
	return DiagnosticCheck{ID: id, Title: title, Status: "ok", Detail: detail}
}

func off(id, title, detail string) DiagnosticCheck {
	return DiagnosticCheck{ID: id, Title: title, Status: "off", Detail: detail}
}

// checkCtx bounds a single diagnostic check to diagCheckTimeout.
func checkCtx(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, diagCheckTimeout)
}

func firstUpTo(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	return xs[:n]
}
