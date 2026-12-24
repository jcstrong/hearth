package service

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"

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
		Palettes:      paletteInfos(custom, set, s.locale(ctx)),
		Limits: SpecLimits{
			NeutralChromaMax: uikit.MaxNeutralChroma, AccentChromaMax: uikit.MaxAccentChroma,
			ContrastTextMin: 4.5, ContrastUIMin: 3.0,
		},
		Tools: map[string][]string{
			"v1": {"app_list", "app_publish", "app_unpublish", "notify", "ui_spec", "app_context",
				"app_set_appearance", "layout_get", "layout_place", "layout_remove", "layout_restore",
				"layout_add_spacer", "layout_arrange", "layout_copy", "theme_get", "theme_set",
				"palette_upsert", "palette_remove", "change_list", "change_revert",
				"app_add_link", "app_set_meta", "app_expose", "app_notify_key", "app_api_get", "widget_set", "widget_remove", "widget_clear_crop",
				"app_preview_check", "candidates_list", "discover_scan", "candidate_adopt", "doctor", "settings_get", "settings_set",
				"task_open", "task_check", "widget_scaffold", "widget_shoot"},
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
	Note       string `json:"note,omitempty"`     // human-readable notification trigger summary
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
	notify.Note = app.NotifyNote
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
		Widgets: widgetNames,
		// The prompt an entry point copies is the adapt task's short text;
		// the facts stay in the fields above, the briefing carries the rest.
		Prompt:        agentPromptTextLocale(app.ID, app.Name, TaskAdapt, "", s.d.SelfExe, TicketInstanceCode(s.instanceSeed(ctx)), s.locale(ctx)),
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

func orFallback(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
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
