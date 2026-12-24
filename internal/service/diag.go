package service

import (
	"context"
	"errors"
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
	"github.com/jcstrong/hearth/internal/i18n"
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
	loc := resolveLocale(ctx, s.d.Store.Reads())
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
	barkTitle := i18n.T(loc, "diag.bark.title")
	switch d, _, okDel, err := s.d.Store.Reads().LatestDelivery(ctx); {
	case err != nil:
		return Diagnostics{}, storeErr(err, "failed to read the latest delivery")
	case len(devs) == 0 && len(subs) == 0:
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "bark",
			Title:   barkTitle,
			Status:  "off",
			Detail:  i18n.T(loc, "diag.bark.off"),
			FixHint: i18n.T(loc, "diag.bark.offHint"),
			Action:  &DiagAction{Kind: "settings", Page: "notify", Label: i18n.T(loc, "diag.goConfigure")},
		})
	case okDel && d.Status == "failed":
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "bark",
			Title:   barkTitle,
			Status:  "warn",
			Detail:  i18n.T(loc, "diag.bark.fail", d.Error),
			FixHint: i18n.T(loc, "diag.bark.failHint"),
			Action:  &DiagAction{Kind: "settings", Page: "notify", Label: i18n.T(loc, "diag.openNotify")},
		})
	case pushFailErr != "":
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "bark",
			Title:   barkTitle,
			Status:  "warn",
			Detail:  i18n.T(loc, "diag.bark.pushFail", pushFailErr),
			FixHint: i18n.T(loc, "diag.bark.pushFailHint"),
			Action:  &DiagAction{Kind: "settings", Page: "notify", Label: i18n.T(loc, "diag.openNotify")},
		})
	default:
		out.Checks = append(out.Checks, ok("bark", barkTitle, i18n.T(loc, "diag.bark.ok", len(subs), len(devs))))
	}

	// 2. Tailscale.
	out.Checks = append(out.Checks, s.tailnetCheck(ctx, loc))

	// 3. Docker.
	cctx, ccancel := checkCtx(ctx)
	cs, derr := s.d.Discover.Containers(cctx)
	ccancel()
	switch {
	case derr == nil:
		out.Checks = append(out.Checks, ok("docker", "Docker", i18n.T(loc, "diag.docker.ok", len(cs))))
	case errors.Is(derr, discover.ErrDockerDenied):
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:      "docker",
			Title:   "Docker",
			Status:  "warn",
			Detail:  i18n.T(loc, "diag.docker.denied"),
			FixHint: i18n.T(loc, "diag.docker.deniedHint"),
			Action:  &DiagAction{Kind: "command", Command: "sudo usermod -aG docker $USER", Label: i18n.T(loc, "diag.copyFix")},
		})
	default: // ErrNoDocker, or the socket is otherwise unusable
		out.Checks = append(out.Checks, off("docker", "Docker", i18n.T(loc, "diag.docker.off")))
	}

	// 4. 端口扫描.
	portsTitle := i18n.T(loc, "diag.ports.title")
	cctx, ccancel = checkCtx(ctx)
	_, lerr := s.d.Discover.Listeners(cctx)
	ccancel()
	if errors.Is(lerr, discover.ErrNoProc) {
		out.Checks = append(out.Checks, off("ports", portsTitle, i18n.T(loc, "diag.ports.linuxOnly")))
	} else if v, has, serr := s.d.Store.Reads().Setting(ctx, settingLastScan); serr != nil {
		return Diagnostics{}, storeErr(serr, "failed to read the scan time")
	} else if ms, perr := strconv.ParseInt(v, 10, 64); !has || perr != nil {
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID: "ports", Title: portsTitle, Status: "ok", Detail: i18n.T(loc, "diag.ports.notScanned"),
			Action: &DiagAction{Kind: "settings", Page: "apps", Label: i18n.T(loc, "diag.openApps")},
		})
	} else if count, _, _, cerr := s.d.Store.Reads().CandidatesStamp(ctx); cerr != nil {
		return Diagnostics{}, storeErr(cerr, "failed to count the candidates")
	} else {
		when := time.UnixMilli(ms).In(s.d.Now().Location()).Format("2006-01-02 15:04")
		out.Checks = append(out.Checks, ok("ports", portsTitle, i18n.T(loc, "diag.ports.ok", when, count)))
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
	staticTitle := i18n.T(loc, "diag.static.title")
	if len(statics) == 0 {
		out.Checks = append(out.Checks, ok("static", staticTitle, i18n.T(loc, "diag.static.none")))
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
			out.Checks = append(out.Checks, ok("static", staticTitle, i18n.T(loc, "diag.static.ok", len(statics))))
		} else {
			out.Checks = append(out.Checks, DiagnosticCheck{
				ID:      "static",
				Title:   staticTitle,
				Status:  "bad",
				Detail:  i18n.T(loc, "diag.static.bad", len(notHosted), strings.Join(firstUpTo(notHosted, 3), i18n.T(loc, "diag.listSep"))),
				FixHint: i18n.T(loc, "diag.static.badHint"),
				Action:  &DiagAction{Kind: "app", AppID: firstStaticID, Label: i18n.T(loc, "diag.viewApp")},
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
	appsTitle := i18n.T(loc, "diag.apps.title")
	if len(down) == 0 {
		out.Checks = append(out.Checks, ok("apps", appsTitle, i18n.T(loc, "diag.apps.ok", len(apps))))
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{
			ID:     "apps",
			Title:  appsTitle,
			Status: "warn",
			Detail: i18n.T(loc, "diag.apps.down", len(down), strings.Join(firstUpTo(down, 3), i18n.T(loc, "diag.listSep"))),
			Action: &DiagAction{Kind: "app", AppID: firstDownID, Label: i18n.T(loc, "diag.viewApp")},
		})
	}

	widgetsCheck, totalWidgets := s.widgetsCheck(ctx, apps, loc)
	out.Checks = append(out.Checks, widgetsCheck)

	// 8. 主机指标：the official apps' data.
	out.Checks = append(out.Checks, s.hostMetricsCheck(ctx, loc))

	// 9 & 10. The systemd user service, and linger.
	out.Checks = append(out.Checks, s.serviceChecks(ctx, loc)...)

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
func (s *DiagService) tailnetCheck(ctx context.Context, loc i18n.Locale) DiagnosticCheck {
	const id, title = "tailscale", "Tailscale"
	cctx, cancel := checkCtx(ctx)
	defer cancel()
	look := s.apps.tailnetLookForUse(cctx)
	c := DiagnosticCheck{ID: id, Title: title, Status: "off", Action: &DiagAction{Kind: "settings", Page: "network", Label: i18n.T(loc, "diag.goConfigure")}}
	switch look.State {
	case TailnetConnected:
		return ok(id, title, i18n.T(loc, "diag.tailscale.ok"))
	case TailnetDenied:
		c.Detail = i18n.T(loc, "diag.tailscale.denied")
		c.FixHint = i18n.T(loc, "diag.tailscale.deniedHint")
	case TailnetNoHTTPS:
		c.Detail = i18n.T(loc, "diag.tailscale.noHttps")
	default: // not installed, or not logged in
		c.Detail = i18n.T(loc, "diag.tailscale.off")
	}
	return c
}

func (s *DiagService) widgetsCheck(ctx context.Context, apps []App, loc i18n.Locale) (DiagnosticCheck, int) {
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
	title := i18n.T(loc, "diag.widgets.title")
	if customTotal == 0 {
		return off("widgets", title, i18n.T(loc, "diag.widgets.none")), total
	}
	if len(badApps) == 0 {
		return ok("widgets", title, i18n.T(loc, "diag.widgets.ok", customTotal)), total
	}
	return DiagnosticCheck{
		ID:      "widgets",
		Title:   title,
		Status:  "warn",
		Detail:  i18n.T(loc, "diag.widgets.warn", strings.Join(firstUpTo(badApps, 3), i18n.T(loc, "diag.listSep")), lintCount, reportFailCount),
		FixHint: i18n.T(loc, "diag.widgets.warnHint"),
		Action:  &DiagAction{Kind: "app", AppID: firstBadID, Label: i18n.T(loc, "diag.viewProblemApp")},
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
	loc := resolveLocale(ctx, s.d.Store.Reads())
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
	rep := wp.Probe(ctx, rawProxy)
	for i := range rep.Routes {
		switch rep.Routes[i].Kind {
		case "direct":
			rep.Routes[i].Label = i18n.T(loc, "push.probe.direct")
		case "env":
			rep.Routes[i].Label = i18n.T(loc, "push.probe.env", rep.Routes[i].Proxy)
		case "configured":
			rep.Routes[i].Label = i18n.T(loc, "push.probe.configured", rep.Routes[i].Proxy)
		case "auto":
			rep.Routes[i].Label = i18n.T(loc, "push.probe.auto", rep.Routes[i].Proxy)
		}
	}
	return rep, nil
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
func (s *DiagService) serviceChecks(ctx context.Context, loc i18n.Locale) []DiagnosticCheck {
	titleService := i18n.T(loc, "diag.systemd.title")
	const titleLinger = "Linger"
	if s.d.Sysd == nil {
		return serviceOffChecks(loc, titleService, titleLinger, i18n.T(loc, "diag.systemd.none"))
	}
	ctx, cancel := checkCtx(ctx)
	defer cancel()
	if err := s.d.Sysd.Available(ctx); err != nil {
		var he *herr.Error
		if errors.As(err, &he) && he.Code == "service_unsupported" {
			return serviceOffChecks(loc, titleService, titleLinger, i18n.T(loc, "diag.systemd.linuxOnly"))
		}
		return serviceOffChecks(loc, titleService, titleLinger, i18n.T(loc, "diag.systemd.noSession"))
	}
	unit, uerr := s.d.Sysd.Unit(ctx)
	_, _, exists, _ := s.d.Sysd.ReadUnit()
	service := DiagnosticCheck{ID: "systemd", Title: titleService, Status: "warn"}
	switch {
	case uerr != nil:
		service.Detail = i18n.T(loc, "diag.systemd.err", uerr.Error())
	case unit.Running():
		service = ok("systemd", titleService, i18n.T(loc, "diag.systemd.running", pidSuffix(unit, loc)))
	case exists && !unit.Loaded:
		service.Detail, service.FixHint = i18n.T(loc, "diag.systemd.notLoaded"), "hearth service install"
	case unit.Failed():
		service.Detail, service.FixHint = i18n.T(loc, "diag.systemd.failed"), JournalCommand
	case unit.Loaded:
		service.Detail, service.FixHint = i18n.T(loc, "diag.systemd.stopped"), "systemctl --user restart hearth"
	default:
		service.Detail, service.FixHint = i18n.T(loc, "diag.systemd.uninstalled"), "hearth service install"
	}
	linger := DiagnosticCheck{ID: "linger", Title: titleLinger, Status: "warn"}
	switch on, err := s.d.Sysd.Linger(ctx); {
	case err != nil:
		linger.Detail, linger.FixHint = i18n.T(loc, "diag.linger.err", err.Error()), LingerCommand
	case on:
		linger = ok("linger", titleLinger, i18n.T(loc, "diag.linger.on"))
	default:
		linger.Detail, linger.FixHint = i18n.T(loc, "diag.linger.off"), LingerCommand
	}
	return []DiagnosticCheck{service, linger}
}

// serviceOffChecks is the pair where there is no systemd user session.
func serviceOffChecks(loc i18n.Locale, titleService, titleLinger, why string) []DiagnosticCheck {
	return []DiagnosticCheck{
		off("systemd", titleService, i18n.T(loc, "diag.service.na", why)),
		off("linger", titleLinger, i18n.T(loc, "diag.service.na", why)),
	}
}

// hostMetricsCheck says whether the machine can be read for the official
// apps. Anywhere but Linux that is not a problem to fix, so the check is off
// there. On Linux the running server's newest frame is looked at; a command
// that looks once takes one frame of its own, whose rates wait for a second
// frame and are not held against it. A machine that is missing something
// it should have is a warning with what is missing; Docker not being there
// is none.
func (s *DiagService) hostMetricsCheck(ctx context.Context, loc i18n.Locale) DiagnosticCheck {
	const id = "hoststat"
	title := i18n.T(loc, "diag.hoststat.title")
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
		return DiagnosticCheck{ID: id, Title: title, Status: "warn", Detail: i18n.T(loc, "diag.hoststat.noData")}
	case !f.Supported:
		return off(id, title, i18n.T(loc, "diag.hoststat.linuxOnly"))
	}
	what := i18n.T(loc, "diag.hoststat.cores", f.CPU.Cores)
	if f.Memory != nil {
		what += i18n.T(loc, "diag.hoststat.mem", f.Memory.Percent)
	}
	if f.Containers != nil {
		what += i18n.T(loc, "diag.hoststat.containers", len(f.Containers.List))
	}
	if missing := f.Missing(); len(missing) > 0 {
		return DiagnosticCheck{ID: id, Title: title, Status: "warn",
			Detail:  i18n.T(loc, "diag.hoststat.missing", len(missing), strings.Join(firstUpTo(missing, 3), i18n.T(loc, "diag.listSep"))),
			FixHint: i18n.T(loc, "diag.hoststat.missingHint", builtin.SystemID)}
	}
	return ok(id, title, what)
}

// pidSuffix is the main process of a running unit, "（PID 4242）".
func pidSuffix(u UnitState, loc i18n.Locale) string {
	if u.MainPID <= 0 {
		return ""
	}
	return i18n.T(loc, "diag.systemd.pid", u.MainPID)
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
