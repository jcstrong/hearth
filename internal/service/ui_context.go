package service

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/version"
)

// SpecVersion is the version of the UI specification agents read.
const SpecVersion = "v1"

// SystemInfo is what the top bar shows.
type SystemInfo struct {
	Hostname    string `json:"hostname"`
	Version     string `json:"version"`
	DisplayName string `json:"display_name"` // ui.display_name, or the hostname when empty
}

// SpecTheme lists the allowed values of the theme parameters.
type SpecTheme struct {
	Card   []string `json:"card"`
	Radius [2]int   `json:"radius"`
	Gap    [2]int   `json:"gap"`
	Mode   []string `json:"mode"`
	Icons  []string `json:"icons"`
	Flow   []string `json:"flow"`
}

// SpecLimits are the palette limits ValidatePalette enforces.
type SpecLimits struct {
	NeutralChromaMax float64 `json:"neutral_chroma_max"`
	AccentChromaMax  float64 `json:"accent_chroma_max"`
	ContrastTextMin  float64 `json:"contrast_text_min"`
	ContrastUIMin    float64 `json:"contrast_ui_min"`
}

// UISpec is the answer of ui_spec: sizes, grids, layout model, theme ranges,
// agent-writable params, palettes, contrast/chroma limits and available tools.
type UISpec struct {
	Version       string                  `json:"version"`
	Sizes         map[string][2]int       `json:"sizes"`
	PhoneDegrade  map[string]string       `json:"phone_degrade"`
	Grids         map[LayoutID]uikit.Grid `json:"grids"`
	LayoutModel   string                  `json:"layout_model"`
	Theme         SpecTheme               `json:"theme"`
	AgentWritable []string                `json:"agent_writable"`
	Palettes      []PaletteInfo           `json:"palettes"`
	Limits        SpecLimits              `json:"limits"`
	Tools         map[string][]string     `json:"tools"`
	Docs          string                  `json:"docs"`
}

// LayoutModel explains how positions are derived and which grid each screen
// packs on. Agents read it together with Grids.
const LayoutModel = "有序列表；位置由装箱推导，不存储。" +
	"各屏幕的网格：桌面横向 12 列 × 6 行分带（桌面纵向 12 列）；" +
	"平板横屏用 desktop-horizontal，竖屏用 desktop-vertical 但按 8 列装箱；" +
	"手机竖屏 phone-vertical 4 列，手机横屏 phone-horizontal 8 列 × 4 行分带。" +
	"同一份布局在不同屏幕上列数不同，给位置时用 index / before / after，不要依赖列数。"

// Spec describes sizes, grids, parameter ranges, palettes and tools.
func (s *UIService) Spec(ctx context.Context) (UISpec, error) {
	_, custom, err := s.customPalettes(ctx, s.d.Store.Reads())
	if err != nil {
		return UISpec{}, err
	}
	set := paletteSet{}
	for _, p := range custom {
		set[p.ID] = p
	}
	sizes := map[string][2]int{}
	for _, sz := range uikit.Sizes() {
		w, h := uikit.Dims(sz, false)
		sizes[string(sz)] = [2]int{w, h}
	}
	grids := map[LayoutID]uikit.Grid{}
	for _, id := range layoutIDs {
		info, _ := layoutInfoOf(id)
		grids[id] = info.Grid
	}
	return UISpec{
		Version:      SpecVersion,
		Sizes:        sizes,
		PhoneDegrade: map[string]string{"xl": "l"},
		Grids:        grids,
		LayoutModel:  LayoutModel,
		Theme: SpecTheme{
			Card:   []string{"raised", "outline", "tonal"},
			Radius: [2]int{uikit.RadiusMin, uikit.RadiusMax},
			Gap:    [2]int{uikit.GapMin, uikit.GapMax},
			Mode:   []string{"light", "dark", "night", "system"},
			Icons:  []string{"color", "mono"},
			Flow:   []string{"horizontal", "vertical"},
		},
		AgentWritable: append([]string(nil), agentWritableParams...),
		Palettes:      paletteInfos(custom, set),
		Limits: SpecLimits{
			NeutralChromaMax: uikit.MaxNeutralChroma, AccentChromaMax: uikit.MaxAccentChroma,
			ContrastTextMin: 4.5, ContrastUIMin: 3.0,
		},
		Tools: map[string][]string{
			"v1": {"app_list", "app_publish", "app_unpublish", "notify", "ui_spec", "app_context",
				"app_set_appearance", "layout_get", "layout_place", "layout_remove", "layout_restore",
				"layout_add_spacer", "layout_arrange", "layout_copy", "theme_get", "theme_set",
				"palette_upsert", "palette_remove", "change_list", "change_revert",
				"app_add_link", "app_set_meta", "app_expose", "app_api_get", "widget_set", "widget_remove", "widget_clear_crop",
				"app_preview_check", "candidates_list", "discover_scan", "candidate_adopt", "doctor", "settings_get", "settings_set",
				"task_open", "task_check", "widget_scaffold"},
		},
		Docs: "hearth agent-docs",
	}, nil
}

// SystemInfo returns the host name, the Hearth version and the display name.
func (s *UIService) SystemInfo(ctx context.Context) (SystemInfo, error) {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	name := ""
	if v, ok, err := s.d.Store.Reads().Setting(ctx, settingDisplayName); err != nil {
		return SystemInfo{}, storeErr(err, "failed to read the display name")
	} else if ok {
		name = strings.TrimSpace(v)
	}
	if name == "" {
		name = host
	}
	return SystemInfo{Hostname: host, Version: version.Version, DisplayName: name}, nil
}

// AppPosition is one block of an app in one layout. An app can sit several
// times in the same layout: each instance gets its own row with
// its key; a hidden app gets a single keyless row.
type AppPosition struct {
	Layout LayoutID `json:"layout_id"`
	Key    string   `json:"key,omitempty"`
	Hidden bool     `json:"hidden"`
	Index  int      `json:"index"` // 0-based; -1 when hidden
	Size   string   `json:"size,omitempty"`
}

// AppContextNotify shows the notify key fingerprint, an active mute and how
// the app posts a notification. The key itself never leaves the store: the
// example names it through an environment variable.
type AppContextNotify struct {
	KeyHint    string `json:"key_hint,omitempty"` // first 4 characters of the notify key
	MutedUntil *int64 `json:"muted_until,omitempty"`
	Endpoint   string `json:"endpoint,omitempty"` // where the running hearth serve takes notifications
	Example    string `json:"example,omitempty"`  // a ready-to-paste curl
}

// AppExposure is the recorded tailscale serve entry of an app.
type AppExposure struct {
	RemoteURL  string `json:"remote_url"`
	RemotePort int    `json:"remote_port"`
	Managed    bool   `json:"managed"`
}

// AppContext is everything an agent needs to know about one app. It never
// contains the notify key.
type AppContext struct {
	App     HomeApp       `json:"app"`
	Workdir string        `json:"workdir,omitempty"`
	Owner   string        `json:"owner"`
	Layouts []AppPosition `json:"layouts"`
	Widgets []string      `json:"widgets"` // WidgetDecl names, same order as app.widgets
	// WidgetReports is what browsers measured for the app's widgets: for
	// each of them the latest report of every size × device. It is never
	// null, and empty until a browser that showed the widget has reported.
	WidgetReports   []WidgetReport   `json:"widget_reports"`
	Prompt          string           `json:"prompt"`
	CreatedAt       int64            `json:"created_at"`   // ms
	Integrations    []Integration    `json:"integrations"` // never null
	Notify          AppContextNotify `json:"notify"`
	Exposure        *AppExposure     `json:"exposure"` // null when not exposed
	StaticVersion   int              `json:"static_version,omitempty"`
	HealthCheckedAt int64            `json:"health_checked_at,omitempty"` // ms
	// CanExpose says whether「暴露到 tailnet」could run right now.
	CanExpose bool `json:"can_expose"`
	// Preview is the state of the interactive preview: where its page is
	// loaded from, what the space bar shows and how it is framed. It says
	// what is stored; whether the page can be embedded is PreviewCheck's.
	Preview PreviewState `json:"preview"`
}

// AppContext returns the app, its place in each layout and the prompt text.
func (s *UIService) AppContext(ctx context.Context, appID string) (AppContext, error) {
	r := s.d.Store.Reads()
	app, err := getApp(ctx, r, appID)
	if err != nil {
		return AppContext{}, err
	}
	raw, err := r.AppIconDef(ctx, appID)
	if err != nil {
		return AppContext{}, storeErr(err, "failed to read icon definition")
	}
	def, err := parseIconDef(raw)
	if err != nil {
		return AppContext{}, err
	}
	home, err := s.homeApp(ctx, app, def)
	if err != nil {
		return AppContext{}, err
	}
	apps, err := r.ListApps(ctx)
	if err != nil {
		return AppContext{}, storeErr(err, "failed to list apps")
	}
	positions := make([]AppPosition, 0, len(layoutIDs))
	for _, id := range layoutIDs {
		l, err := s.effective(ctx, r, id, apps)
		if err != nil {
			return AppContext{}, err
		}
		rows := []AppPosition{}
		for i, it := range l.Items {
			if it.Kind == uikit.KindApp && it.AppID == appID {
				rows = append(rows, AppPosition{Layout: id, Key: it.Key, Index: i, Size: string(it.Size)})
			}
		}
		if len(rows) == 0 {
			rows = append(rows, AppPosition{Layout: id, Hidden: true, Index: -1})
		}
		positions = append(positions, rows...)
	}
	params, err := s.themeParams(ctx, r)
	if err != nil {
		return AppContext{}, err
	}
	widgetNames := make([]string, 0, len(home.Widgets))
	for _, w := range home.Widgets {
		widgetNames = append(widgetNames, w.Name)
	}
	reports, err := s.widgetReports(ctx, r, appID, parseWidgets(app.Widgets))
	if err != nil {
		return AppContext{}, storeErr(err, "failed to read the widget reports")
	}
	var notify AppContextNotify
	if n := app.NotifyKey; n != "" {
		notify.KeyHint = n[:min(4, len(n))]
		base := s.d.notifyBase(ctx)
		notify.Endpoint, notify.Example = base+"/api/notify", notifyExample(base)
	}
	if app.MutedUntil > s.d.Now().UnixMilli() {
		until := app.MutedUntil
		notify.MutedUntil = &until
	}
	var exposure *AppExposure
	// Only a tailnet entry counts as the exposure; the LAN access port is on
	// the app itself (app.lan_port).
	list, err := s.d.Store.ListExposuresOf(ctx, appID, store.KindTailscaleServe)
	if err != nil {
		return AppContext{}, storeErr(err, "failed to list exposures")
	}
	if len(list) > 0 {
		e := list[0]
		exposure = &AppExposure{RemoteURL: e.URL, RemotePort: e.RemotePort, Managed: e.Managed}
	}
	var staticVersion int
	if appKind(app) == "static" && app.StaticVersion > 0 {
		staticVersion = app.StaticVersion
	}
	integrations := parseIntegrations(app.Integrations)
	secrets, err := r.IntegrationSecrets(ctx, appID)
	if err != nil {
		return AppContext{}, storeErr(err, "failed to read integration secrets")
	}
	for i := range integrations {
		integrations[i].Key = ""
		integrations[i].ClearKey = false
		if sec := secrets[integrations[i].Name]; sec != "" {
			integrations[i].KeyHint = hintOfSecret(sec)
		}
	}
	return AppContext{
		App: home, Workdir: app.Workdir, Owner: app.Owner, Layouts: positions,
		Widgets: widgetNames, Prompt: appPromptWith(app, positions, params.Flow, notify, s.lanAddress(ctx, home.LanPort), reports, integrations, s.d.Now()),
		WidgetReports: reports,
		CreatedAt:     app.CreatedAt * 1000, Integrations: integrations,
		Notify: notify, Exposure: exposure,
		StaticVersion: staticVersion, HealthCheckedAt: app.HealthCheckedAt,
		CanExpose: exposable(ctx, s.d, app) == nil,
		Preview:   previewStateOf(app),
	}, nil
}

// lanAddress is how an app is opened from the LAN: host and access port
// ("box:8501"), "" when it has none. The host is the one Hearth hands to the
// LAN, the same the notification examples use.
func (s *UIService) lanAddress(ctx context.Context, port int) string {
	if port <= 0 {
		return ""
	}
	host, _, err := net.SplitHostPort(strings.TrimPrefix(s.d.notifyBase(ctx), "http://"))
	if err != nil {
		return ""
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// sourceLine says where a discovered app came from; "" for every other app.
func sourceLine(app store.App) string {
	switch {
	case app.Container != "":
		return "- 来源: Docker 容器 " + app.Container + "（镜像 " + orFallback(app.Image, "未知") + "）"
	case app.Process != "":
		return "- 来源: 本机端口 " + strconv.Itoa(app.Port) + "，进程 " + app.Process
	}
	return ""
}

// remoteFallback is what the prompt says about the tailnet when an app has
// no tailnet address.
func remoteFallback(app store.App) string {
	if app.NoExpose {
		return "不暴露（发布时指定）"
	}
	return "未暴露"
}

func orFallback(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// appPrompt renders the agent context prompt. It is shared by app_context
// and the context-menu "copy prompt" action, and never contains a key. lan is
// the app's address from the LAN (host:port), "" when it has none. reports
// are what browsers measured for the app's widgets, now the moment they are
// described at.
func appPrompt(app store.App, positions []AppPosition, flow string, notify AppContextNotify, lan string, reports []WidgetReport, now time.Time) string {
	return appPromptWith(app, positions, flow, notify, lan, reports, parseIntegrations(app.Integrations), now)
}

func appPromptWith(app store.App, positions []AppPosition, flow string, notify AppContextNotify, lan string, reports []WidgetReport, integrations []Integration, now time.Time) string {
	health := "未知"
	switch app.Health {
	case "up":
		health = "运行中"
	case "down":
		health = "已停止"
	}
	widgets := parseWidgets(app.Widgets)
	widgetLines := make([]string, 0, len(widgets))
	// served says that Hearth serves a page for one of the widgets, which a
	// browser can measure. An embed widget frames a page of the app's own,
	// which nothing measures: for an app with nothing else there is no line.
	served := false
	for _, w := range widgets {
		served = served || w.EffectiveSource() != WidgetSourceEmbed
		sizes := make([]string, 0, len(w.Sizes))
		for _, sz := range w.Sizes {
			sizes = append(sizes, string(sz))
		}
		line := w.Name + "（" + strings.Join(sizes, "、")
		// An embed widget the user has framed says which sizes show a region.
		if cropped := croppedSizes(w); len(cropped) > 0 {
			names := make([]string, 0, len(cropped))
			for _, sz := range cropped {
				names = append(names, string(sz))
			}
			line += "；已框选 " + strings.Join(names, "、")
		}
		widgetLines = append(widgetLines, line+"）")
	}
	sizeLine := "只有图标"
	if len(widgetLines) > 0 {
		sizeLine = strings.Join(widgetLines, "；")
	}
	integrationSection := "- 集成的 API: 无"
	if len(integrations) > 0 {
		lines := make([]string, 0, len(integrations))
		for _, x := range integrations {
			var line string
			switch {
			case x.URL == "" && x.Note == "":
				line = "  - " + x.Name
			case x.URL == "":
				line = "  - " + x.Name + " — " + x.Note
			case x.Note == "":
				line = "  - " + x.Name + "：" + x.URL
			default:
				line = "  - " + x.Name + "：" + x.URL + " — " + x.Note
			}
			if x.URL != "" && (x.AuthKind != "" || x.KeyHint != "") {
				proxyPrefix := "/api/apps/" + url.PathEscape(app.ID) + "/integrations/" + url.PathEscape(x.Name) + "/proxy/"
				custody := "由 Hearth 代理转发"
				if x.KeyHint != "" {
					custody = "密钥已由 Hearth 代持（" + x.KeyHint + "）"
				}
				line += "（" + custody + "；组件/预览页免密调用 GET " + proxyPrefix + "<path>，探查接口用 app_api_get）"
			}
			lines = append(lines, line)
		}
		integrationSection = "- 集成的 API:\n" + strings.Join(lines, "\n")
	}
	desktop, desktopLabel := LayoutDesktopHorizontal, "桌面横向"
	if flow == "vertical" {
		desktop, desktopLabel = LayoutDesktopVertical, "桌面纵向"
	}
	// where describes every instance of one layout: the first
	// carries the layout name, hidden apps are one word, phones name only sizes.
	where := func(id LayoutID, label string, phone bool) string {
		var ps []AppPosition
		for _, p := range positions {
			if p.Layout == id {
				ps = append(ps, p)
			}
		}
		if len(ps) == 1 && ps[0].Hidden {
			return label + "已隐藏"
		}
		parts := make([]string, 0, len(ps))
		for i, p := range ps {
			var s string
			if phone {
				s = fmt.Sprintf("第 %d 个（%s）", p.Index+1, p.Size)
			} else {
				w, h := uikit.Dims(uikit.Size(p.Size), false)
				s = fmt.Sprintf("第 %d 个（%s %d×%d）", p.Index+1, p.Size, w, h)
			}
			if i == 0 {
				s = label + s
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, "、")
	}
	kind := appKind(app)
	guidance := "先运行 `hearth agent-docs` 阅读约定；修改外观或位置前调用 MCP 工具 `ui_spec`。给本应用登记或更新组件请直接调用 MCP 工具 `widget_set`（或 CLI `hearth app widget set " + app.ID + " ...`），严禁为挂组件新建假 App；接入外部数据后用 `app_set_meta` 登记集成的 API。写入会直接生效并留下记录，请确保 lint 警告清零且预览地址返回 HTTP 200，完成后把 change_id 和预览地址告诉用户。"
	if kind == "link" || app.Source == "discovered" {
		guidance = "这是一个已有/第三方应用，不会自行提供 `/hearth/widget/<name>`，严禁为挂组件新建假 App！先运行 `hearth agent-docs` 阅读约定；给本应用做组件请直接调用 MCP 工具 `widget_set`（或 CLI `hearth app widget set " + app.ID + " ...`）：展示已有网页区域用 `source=embed`，结构化模板用 `source=template`，自定义组件页用 `source=page`（由 Hearth 托管，无需新建 App）。模板或自由页由你根据用户需求决定。写入会直接生效并留下记录，请确保 lint 警告清零且预览地址返回 HTTP 200，完成后把 change_id 和预览地址告诉用户。"
	}
	if kind == "builtin" {
		guidance = "这是 Hearth 的官方应用，只读：不能删除、不暴露、没有访问端口，卡片和页面里不能有启动、停止一类的操作。它自带的组件由 Hearth 自己提供，不能替换或删除；要另挂组件请用另一个名字，放在空着的尺寸上（MCP 工具 `widget_set`）。数据只从 GET /apps/" + app.ID + "/api/metrics 读，页面上只当文字显示。"
	}
	lines := []string{
		"Hearth 应用上下文（由 Hearth 生成，可直接交给 agent）",
		"- app_id: " + app.ID,
		"- 名称: " + app.Name,
		"- 类型: " + kindLabel(kind),
		"- 说明: " + orFallback(app.Description, "无"),
		"- 打开地址: " + orFallback(app.URL, "无"),
		"- 本地地址: " + orFallback(app.LocalURL, "无"),
	}
	if lan != "" {
		// The address to give the user for their phone: the app's own
		// address only answers on this machine.
		lines = append(lines, "- 局域网访问: http://"+lan+"/（手机和同一网络里的设备打开这个；应用自己的地址只在本机可用）")
	}
	lines = append(lines,
		"- 远程地址: "+orFallback(app.RemoteURL, remoteFallback(app)),
		"- 代码目录: "+orFallback(app.Workdir, "未登记"),
		"- 归属: "+app.Owner,
		"- 主屏位置: "+where(desktop, desktopLabel, false)+"；"+where(LayoutPhoneVertical, "手机", true)+"；"+where(LayoutPhoneHorizontal, "手机横屏", true),
		"- 显示尺寸: "+sizeLine,
		previewLine(previewStateOf(app), app.ID),
	)
	if served {
		lines = append(lines, reportsLine(reports, now))
	}
	lines = append(lines, integrationSection, "- 健康: "+health)
	if src := sourceLine(app); src != "" {
		lines = append(lines, src)
	}
	if kind == "builtin" {
		lines = append(lines, "- 官方应用: 只读，不能删除、不暴露、没有访问端口；数据端点 GET /apps/"+app.ID+"/api/metrics（只读，不需要 key），全页 /apps/"+app.ID+"/")
	}
	if notify.Endpoint != "" {
		lines = append(lines, `- 发通知: POST `+notify.Endpoint+
			`，Header "Authorization: Bearer $HEARTH_NOTIFY_KEY" 与 "Content-Type: application/json"，`+
			`正文如 {"title":"标题","body":"内容","level":"active"}；不要自己实现静音或免打扰`)
	}
	lines = append(lines, guidance)
	return strings.Join(lines, "\n")
}

// reportsNote is the one thing to know about what browsers measured: an agent
// cannot measure a page itself, and nothing is measured until somebody looks
// at the widget.
const reportsNote = "实测反馈来自用户打开过主屏或预览的浏览器，没有打开过就没有"

// reportsMost is how many reports the prompt spells out; the rest is where
// the reports always are, in widget_reports.
const reportsMost = 20

// reportsLine is what the prompt says about what browsers measured, report
// by report.
func reportsLine(reports []WidgetReport, now time.Time) string {
	if len(reports) == 0 {
		return "- 实测反馈: 暂无。" + reportsNote
	}
	shown := reports[:min(len(reports), reportsMost)]
	parts := make([]string, 0, len(shown))
	for _, rep := range shown {
		parts = append(parts, reportText(rep, now))
	}
	line := "- 实测反馈: " + strings.Join(parts, "；")
	if rest := len(reports) - len(shown); rest > 0 {
		line += fmt.Sprintf("；另有 %d 条，见 widget_reports", rest)
	}
	return line + "。" + reportsNote
}

// reportText is one report in a few words: the widget, its size and the
// device, how the page stands, and how long ago that was.
func reportText(rep WidgetReport, now time.Time) string {
	var over []string
	if rep.OverflowX > 0 {
		over = append(over, fmt.Sprintf("横向溢出 %dpx", rep.OverflowX))
	}
	if rep.OverflowY > 0 {
		over = append(over, fmt.Sprintf("纵向溢出 %dpx", rep.OverflowY))
	}
	state := "无溢出"
	switch {
	case rep.Empty:
		state = "页面空白"
	case len(over) > 0:
		state = strings.Join(over, "、")
	}
	text := rep.Widget + "（" + rep.Size + " · " + deviceNameOf(rep.Device) + "）" + state + "，" + relativeTime(now, time.UnixMilli(rep.ReportedAt))
	if rep.Stale {
		text += "（早于当前版本，要重新打开主屏才有新的）"
	}
	return text
}

// deviceNameOf is a class of device as the prompt writes it; one it does not
// know is written as it came.
func deviceNameOf(device string) string {
	switch device {
	case "desktop":
		return "桌面"
	case "tablet":
		return "平板"
	case "phone":
		return "手机"
	}
	return device
}
