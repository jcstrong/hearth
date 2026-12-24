package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Well-known KV keys stored in the settings table.
const (
	settingDisplayName     = "ui.display_name"
	settingFavicon         = "ui.favicon"
	settingLocale          = "ui.locale"
	settingSettingsVersion = "ui.settings_version"
	settingSeenID          = "notify.seen_id"
	settingLastScan        = "discovery.last_scan_at"
)

// SettingServerListen holds the address `hearth serve` actually listens on,
// written down when it starts. Exported: the serve command writes it.
const SettingServerListen = "server.listen"

// Widget source kinds. Empty source is treated as "page" for legacy records.
const (
	WidgetSourceEmbed    = "embed"
	WidgetSourceTemplate = "template"
	WidgetSourcePage     = "page"

	// WidgetHostingApp and WidgetHostingHearth are where a page widget's
	// file lives: served by the app itself, or hosted by Hearth. The third
	// kind, WidgetHostingBuiltin, is a page that ships inside the Hearth
	// binary: only an official app has one, and it cannot be uploaded.
	WidgetHostingApp     = "app"
	WidgetHostingHearth  = "hearth"
	WidgetHostingBuiltin = "builtin"
)

// WidgetCropStop is one colour stop along a gradient edge band (0 <= p <= 1).
type WidgetCropStop struct {
	P float64 `json:"p"`
	C string  `json:"c"`
}

// WidgetCropEdge is a sampled or picked colour along one side of a free-ratio crop.
type WidgetCropEdge struct {
	Kind  string           `json:"kind"`            // flat | grad
	C     string           `json:"c,omitempty"`     // #RRGGBB when kind="flat"
	Stops []WidgetCropStop `json:"stops,omitempty"` // 2..16 stops when kind="grad"
}

// WidgetCropEdges holds the four side fills around a free-ratio crop.
type WidgetCropEdges struct {
	N *WidgetCropEdge `json:"n,omitempty"`
	S *WidgetCropEdge `json:"s,omitempty"`
	W *WidgetCropEdge `json:"w,omitempty"`
	E *WidgetCropEdge `json:"e,omitempty"`
}

// WidgetCropCorners holds the four corner colours around a free-ratio crop.
type WidgetCropCorners struct {
	NW string `json:"nw,omitempty"`
	NE string `json:"ne,omitempty"`
	SW string `json:"sw,omitempty"`
	SE string `json:"se,omitempty"`
}

// WidgetCropScheme holds the edge and corner colours sampled or picked for one
// system colour scheme (light or dark).
type WidgetCropScheme struct {
	Edges   *WidgetCropEdges   `json:"edges,omitempty"`
	Corners *WidgetCropCorners `json:"corners,omitempty"`
	Source  string             `json:"source,omitempty"` // auto | manual
}

// WidgetCropSchemes stores separate margin edge colour schemes for light and
// dark system appearances.
type WidgetCropSchemes struct {
	Light *WidgetCropScheme `json:"light,omitempty"`
	Dark  *WidgetCropScheme `json:"dark,omitempty"`
}

// WidgetCropRect holds the viewport and rectangle coordinates of a crop.
// Used for per-engine overrides when another browser engine lays out the same
// cross-origin page at a different position.
type WidgetCropRect struct {
	RefWidth  int     `json:"ref_width"`
	RefHeight int     `json:"ref_height"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	W         float64 `json:"w"`
	H         float64 `json:"h"`
}

// WidgetCropEngines stores optional per-browser-engine coordinate overrides
// (chromium, webkit, gecko) so adjusting a cross-origin crop in one engine
// does not displace the others.
type WidgetCropEngines struct {
	Chromium *WidgetCropRect `json:"chromium,omitempty"`
	WebKit   *WidgetCropRect `json:"webkit,omitempty"`
	Gecko    *WidgetCropRect `json:"gecko,omitempty"`
}

// WidgetCrop is a user-selected rectangle on an embedded target page.
type WidgetCrop struct {
	RefWidth  int                `json:"ref_width"`
	RefHeight int                `json:"ref_height"`
	X         float64            `json:"x"`
	Y         float64            `json:"y"`
	W         float64            `json:"w"`
	H         float64            `json:"h"`
	Fit       string             `json:"fit,omitempty"`
	Fill      string             `json:"fill,omitempty"`
	Edges     *WidgetCropEdges   `json:"edges,omitempty"`
	Corners   *WidgetCropCorners `json:"corners,omitempty"`
	Schemes   *WidgetCropSchemes `json:"schemes,omitempty"`
	Engine    string             `json:"engine,omitempty"`
	Engines   *WidgetCropEngines `json:"engines,omitempty"`
}

// WidgetEmbed configures source="embed": an existing web page with optional
// crops, one per size.
type WidgetEmbed struct {
	URL       string `json:"url"`
	RemoteURL string `json:"remote_url,omitempty"`
	// Crop is the default: what every size shows that has no entry in Crops.
	Crop *WidgetCrop `json:"crop,omitempty"`
	// Crops is the region each size shows, keyed s / m / l / xl. A declaration
	// covers several sizes whose cards differ in proportion, so one rectangle
	// cannot serve them all.
	Crops       map[uikit.Size]WidgetCrop `json:"crops,omitempty"`
	PreviewOnly bool                      `json:"preview_only,omitempty"`
}

// CropFor returns the crop a size shows: the one drawn for that size, else
// the default crop, else nil (the whole page).
func (e *WidgetEmbed) CropFor(sz uikit.Size) *WidgetCrop {
	if e == nil {
		return nil
	}
	if c, ok := e.Crops[sz]; ok {
		return &c
	}
	return e.Crop
}

// hasCrops reports whether any size of the declaration has a crop.
func (e *WidgetEmbed) hasCrops() bool {
	return e != nil && (e.Crop != nil || len(e.Crops) > 0)
}

// cropSizes is the order the per-size crops are checked and listed in.
var cropSizes = []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL}

// unknownCropSize returns the first (as text) size of crops that cannot have
// one, "" when every key is s, m, l or xl.
func unknownCropSize(crops map[uikit.Size]WidgetCrop) string {
	var bad []string
	for sz := range crops {
		if !slices.Contains(cropSizes, sz) {
			bad = append(bad, string(sz))
		}
	}
	sort.Strings(bad)
	if len(bad) == 0 {
		return ""
	}
	return bad[0]
}

// WidgetTemplate configures source="template": Hearth-rendered structured card.
type WidgetTemplate struct {
	Kind    string `json:"kind"`               // metric | list | status
	DataURL string `json:"data_url,omitempty"` // optional unauthenticated read-only JSON API
}

// WidgetPage configures source="page": App-served, Hearth-hosted HTML, or a
// page that ships inside the Hearth binary (official apps only).
type WidgetPage struct {
	Hosting string `json:"hosting,omitempty"` // "hearth" | "app" (default) | "builtin"
	Version int    `json:"version,omitempty"` // current version when hosting=="hearth"
	Entry   string `json:"entry,omitempty"`   // entry file, default index.html
}

// WidgetDecl is an app's declaration of one widget covering one or more sizes.
type WidgetDecl struct {
	Name     string          `json:"name"`
	Source   string          `json:"source,omitempty"` // embed | template | page (empty => page)
	Sizes    []uikit.Size    `json:"sizes"`
	Refresh  int             `json:"refresh"`
	Embed    *WidgetEmbed    `json:"embed,omitempty"`
	Template *WidgetTemplate `json:"template,omitempty"`
	Page     *WidgetPage     `json:"page,omitempty"`
}

// EffectiveSource resolves legacy empty source to "page".
func (w WidgetDecl) EffectiveSource() string {
	if w.Source == "" {
		return WidgetSourcePage
	}
	return w.Source
}

// EffectiveHosting resolves legacy empty hosting to "app".
func (w WidgetDecl) EffectiveHosting() string {
	if w.Page != nil && w.Page.Hosting != "" {
		return w.Page.Hosting
	}
	return WidgetHostingApp
}

// Integration kinds. Empty kind is treated as "api" for legacy records.
const (
	IntegrationKindAPI   = "api"
	IntegrationKindCLI   = "cli"
	IntegrationKindLocal = "local"
)

// Integration is a data source an app reads or depends on. For kind="api" (or
// empty), Hearth stores non-secret metadata in apps.integrations and holds any
// user-configured API secret in app_integration_secrets so widgets and previews
// can read through Hearth's same-origin proxy without exposing the secret to
// HTML or agent prompts. For kind="cli" or "local", Target records the host
// command/script or local file/socket path; auth and secrets are disallowed and
// ProxyIntegration rejects them.
type Integration struct {
	Kind     string `json:"kind,omitempty"` // "" / "api" | "cli" | "local"
	Name     string `json:"name"`
	URL      string `json:"url,omitempty"`
	Target   string `json:"target,omitempty"` // command/script for cli, path/unit for local
	Note     string `json:"note,omitempty"`
	AuthKind string `json:"auth_kind,omitempty"` // "" / "none" | "bearer" | "header" | "query"
	AuthName string `json:"auth_name,omitempty"` // header or query param name when auth_kind is header | query
	KeyHint  string `json:"key_hint,omitempty"`  // read-only fingerprint of stored secret
	// Write-only inputs on SetMeta: never stored in apps.integrations or change snapshots.
	Key      string `json:"key,omitempty"`
	ClearKey bool   `json:"clear_key,omitempty"`
}

// EffectiveKind resolves legacy empty kind to "api".
func (x Integration) EffectiveKind() string {
	if x.Kind == "" {
		return IntegrationKindAPI
	}
	return x.Kind
}

// NewLinkApp creates a link app.
type NewLinkApp struct {
	Name               string        `json:"name"`
	URL                string        `json:"url,omitempty"`
	LocalURL           string        `json:"local_url,omitempty"`
	RemoteURL          string        `json:"remote_url,omitempty"`
	Description        string        `json:"description,omitempty"`
	Icon               string        `json:"icon,omitempty"`
	PreviewURL         string        `json:"preview_url,omitempty"`
	PreviewOrientation string        `json:"preview_orientation,omitempty"`
	Integrations       []Integration `json:"integrations,omitempty"`
	ServiceUnit        string        `json:"service_unit,omitempty"`
}

// AppMetaPatch changes an app's metadata. nil keeps a field.
type AppMetaPatch struct {
	Name         *string        `json:"name,omitempty"`
	Description  *string        `json:"description,omitempty"`
	URL          *string        `json:"url,omitempty"`        // links only
	LocalURL     *string        `json:"local_url,omitempty"`  // links / discovered apps
	RemoteURL    *string        `json:"remote_url,omitempty"` // links / discovered apps
	Workdir      *string        `json:"workdir,omitempty"`    // the code directory on this machine; "" clears it (workdir.go)
	Icon         *IconPatch     `json:"icon,omitempty"`
	Widgets      *[]WidgetDecl  `json:"widgets,omitempty"`      // replace all; service & static only
	Integrations *[]Integration `json:"integrations,omitempty"` // replace all
	// Preview settings of the interactive preview: an http(s) address, a page
	// Hearth hosts for the app (/w/<app id>/<name>), or "" (no page: the space
	// bar shows the card or a widget), and auto | portrait | landscape ("" =
	// auto). The settings page types them; the CLI and MCP pass them for an
	// agent, through the same check of the page.
	PreviewURL         *string `json:"preview_url,omitempty"`
	PreviewOrientation *string `json:"preview_orientation,omitempty"`
	NotifyNote         *string `json:"notify_note,omitempty"`
	ServiceUnit        *string `json:"service_unit,omitempty"`
}

const previewOrientations = "auto | portrait | landscape"

// previewAuto is what an unset preview orientation reads as on the wire; it is
// not stored, "" is.
const previewAuto = "auto"

// appKind reads an app's kind with the pre-V1 values folded in (D4): "app" and
// "" both mean service.
func appKind(a App) string {
	if a.Kind == "" || a.Kind == "app" {
		return "service"
	}
	return a.Kind
}

// taskKindLabelLocale returns the localized app kind label for prompts.
func taskKindLabelLocale(kind string, loc i18n.Locale) string {
	if loc == i18n.LocaleEN {
		switch kind {
		case "link":
			return "Link"
		case "static":
			return "Static Site"
		case "builtin":
			return "Built-in"
		}
		return "Local Service"
	}
	return kindLabel(kind)
}

// kindLabel is the Chinese name of a kind shown to users.
func kindLabel(kind string) string {
	switch kind {
	case "link":
		return "链接"
	case "static":
		return "静态页面"
	case "builtin":
		return "官方"
	}
	return "本机服务"
}

// parseWidgets decodes the stored WidgetDecl JSON into declarations the rest
// of Hearth can read without a second thought. The result is never nil, and
// it never panics on what a row holds: a list that is not JSON is an empty
// list, and a declaration that does not decode or is not whole (cleanWidget)
// is dropped, each with a warning, while the others stand. A row is only
// written through the checks of a write, but one that was not — a hand, an
// older binary, a bug — must not be able to stop the app being read.
func parseWidgets(raw string) []WidgetDecl {
	out := []WidgetDecl{}
	if raw == "" {
		return out
	}
	var elems []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &elems); err != nil {
		slog.Warn("stored widgets are corrupted, treating as none", "err", err.Error())
		return out
	}
	for i, el := range elems {
		var w WidgetDecl
		if err := json.Unmarshal(el, &w); err != nil {
			slog.Warn("stored widget is corrupted, dropping it", "index", i, "err", err.Error())
			continue
		}
		kept, ok := cleanWidget(w)
		if !ok {
			slog.Warn("stored widget is not a whole declaration, dropping it", "index", i, "name", w.Name, "source", w.Source, "sizes", w.Sizes)
			continue
		}
		out = append(out, kept)
	}
	return out
}

// cleanWidget is a decoded declaration made fit to be read, or false when it
// is not a whole one. What is kept has to carry what every path that reads
// a declaration relies on: a name a page can be asked for, sizes that are
// sizes (each once), a source Hearth knows, the address of an embed or the
// kind of a template, and — unless it is a page Hearth hosts for the preview
// alone — at least one size. These are the rules a write checks
// (validateWidgets); a declaration that breaks one is dropped when it is
// read, so a later write of the app does not fail on it. The sizes come out
// as a list, never nil (withSizedWidgets).
func cleanWidget(w WidgetDecl) (WidgetDecl, bool) {
	if !widgetNameRe.MatchString(w.Name) {
		return WidgetDecl{}, false
	}
	seen := map[uikit.Size]bool{}
	for _, sz := range w.Sizes {
		if !oneOfName(sizeNames, string(sz)) || seen[sz] {
			return WidgetDecl{}, false
		}
		seen[sz] = true
	}
	switch w.EffectiveSource() {
	case WidgetSourceEmbed:
		if w.Embed == nil || strings.TrimSpace(w.Embed.URL) == "" {
			return WidgetDecl{}, false
		}
	case WidgetSourceTemplate:
		if w.Template == nil || !oneOfName(templateKinds, w.Template.Kind) {
			return WidgetDecl{}, false
		}
	case WidgetSourcePage:
		if !oneOfName(pageHostings, w.EffectiveHosting()) {
			return WidgetDecl{}, false
		}
	default:
		return WidgetDecl{}, false
	}
	if len(w.Sizes) == 0 && !(w.EffectiveSource() == WidgetSourcePage && w.EffectiveHosting() == WidgetHostingHearth) {
		return WidgetDecl{}, false
	}
	return withSizedWidgets([]WidgetDecl{w})[0], true
}

// What a declaration's sizes, a template's kind and a page's hosting may be.
var (
	sizeNames     = []string{string(uikit.SizeS), string(uikit.SizeM), string(uikit.SizeL), string(uikit.SizeXL)}
	templateKinds = []string{TemplateMetric, TemplateList, TemplateStatus}
	pageHostings  = []string{WidgetHostingApp, WidgetHostingHearth, WidgetHostingBuiltin}
)

// withSizedWidgets gives every declaration a list of sizes, never nil. The
// one declaration that has none is a page Hearth hosts for the preview alone
// (widget_set with as_preview and no sizes); a request leaves nil for it,
// and a binary from before this rule kept that as "sizes": null. The home
// screen reads the sizes of every declaration to find the page of a size,
// and a null there took the whole board down, so what is read, stored and
// sent always carries a list. The slice is changed in place: callers pass
// one they decoded or built themselves.
func withSizedWidgets(ws []WidgetDecl) []WidgetDecl {
	for i := range ws {
		if ws[i].Sizes == nil {
			ws[i].Sizes = []uikit.Size{}
		}
	}
	return ws
}

// parseIntegrations is parseWidgets for integrations.
func parseIntegrations(raw string) []Integration {
	out := []Integration{}
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		slog.Warn("stored integrations are corrupted, treating as none", "err", err.Error())
		return []Integration{}
	}
	if out == nil {
		out = []Integration{}
	}
	return out
}

var widgetNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

const widgetHint = `name like "today", source embed|template|page, sizes from s,m,l,xl, refresh 0 or 60–86400`

const builtinHostingHint = "a page that ships with Hearth belongs to an official app; for any other app use hosting app, hosting hearth, source=embed or source=template"

// validateWidgets checks WidgetDecl rules: widgets are decoupled from app kind;
// any app kind may declare embed, template or Hearth-hosted page widgets, while
// app-hosted pages (/hearth/widget/<name>) require a service or static app, and
// a page that ships inside the Hearth binary requires an official app.
func validateWidgets(kind string, ws []WidgetDecl) error {
	if len(ws) > 8 {
		return herr.New("invalid_widget", fmt.Sprintf("%d widget declarations, at most 8 allowed", len(ws)), widgetHint)
	}
	taken := map[uikit.Size]string{}
	for _, w := range ws {
		if !widgetNameRe.MatchString(w.Name) {
			return herr.New("invalid_widget", fmt.Sprintf("widget name %q must match [a-z0-9][a-z0-9-]{0,31}", w.Name), widgetHint)
		}
		if len(w.Sizes) == 0 && !(w.EffectiveSource() == WidgetSourcePage && w.EffectiveHosting() == WidgetHostingHearth) {
			return herr.New("invalid_widget", fmt.Sprintf("widget %q declares no sizes", w.Name), widgetHint)
		}
		seen := map[uikit.Size]bool{}
		for _, sz := range w.Sizes {
			switch sz {
			case uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL:
			default:
				return herr.New("invalid_widget", fmt.Sprintf("widget %q uses size %q; only s, m, l, xl are allowed", w.Name, sz), widgetHint)
			}
			if seen[sz] {
				return herr.New("invalid_widget", fmt.Sprintf("widget %q declares size %s twice", w.Name, sz), widgetHint)
			}
			seen[sz] = true
			if prev, ok := taken[sz]; ok {
				return herr.New("widget_size_taken",
					fmt.Sprintf("size %s is declared by both %q and %q", sz, prev, w.Name),
					fmt.Sprintf("size %s is already declared by %q", sz, prev))
			}
			taken[sz] = w.Name
		}
		if w.Refresh != 0 && (w.Refresh < 60 || w.Refresh > 86400) {
			return herr.New("invalid_widget", fmt.Sprintf("widget %q has refresh %d; use 0 or 60–86400 seconds", w.Name, w.Refresh), widgetHint)
		}
		switch w.EffectiveSource() {
		case WidgetSourceEmbed:
			if w.Embed == nil || strings.TrimSpace(w.Embed.URL) == "" {
				return herr.New("invalid_widget", fmt.Sprintf("embed widget %q requires embed.url", w.Name), "pass embed.url pointing to the target http(s) page")
			}
			if err := validateLinkURL(w.Embed.URL); err != nil {
				return herr.New("invalid_widget", fmt.Sprintf("embed widget %q has invalid url: %s", w.Name, herr.From(err).Message), linkURLHint)
			}
			if w.Embed.RemoteURL != "" {
				if err := validateLinkURL(w.Embed.RemoteURL); err != nil {
					return herr.New("invalid_widget", fmt.Sprintf("embed widget %q has invalid remote_url: %s", w.Name, herr.From(err).Message), linkURLHint)
				}
			}
			if w.Embed.Crop != nil {
				if err := validateCrop(w.Embed.Crop); err != nil {
					return err
				}
			}
			// Per-size crops get the same range checks as the default one, in a
			// fixed order so the first bad one reported does not depend on map order.
			if bad := unknownCropSize(w.Embed.Crops); bad != "" {
				return herr.New("invalid_widget", fmt.Sprintf("embed widget %q has a crop for size %q; only s, m, l, xl are allowed", w.Name, bad), widgetHint)
			}
			for _, sz := range cropSizes {
				c, ok := w.Embed.Crops[sz]
				if !ok {
					continue
				}
				if err := validateCrop(&c); err != nil {
					return herr.New("invalid_widget",
						fmt.Sprintf("embed widget %q has an invalid crop for size %s: %s", w.Name, sz, herr.From(err).Message),
						herr.From(err).FixHint)
				}
			}
		case WidgetSourceTemplate:
			if w.Template == nil {
				return herr.New("invalid_widget", fmt.Sprintf("template widget %q requires template config", w.Name), "pass template.kind: metric, list or status")
			}
			switch w.Template.Kind {
			case "metric", "list", "status":
			default:
				return herr.New("invalid_widget", fmt.Sprintf("template widget %q has unknown kind %q", w.Name, w.Template.Kind), "use template.kind: metric, list or status")
			}
			if w.Template.DataURL != "" {
				// The same address rules as any link, and the standing rule
				// of an integration: Hearth fetches this URL itself, so it
				// must carry no key.
				if err := validateLinkURL(w.Template.DataURL); err != nil {
					return herr.New("invalid_widget", fmt.Sprintf("template widget %q has invalid data_url: %s", w.Name, herr.From(err).Message), linkURLHint+"; "+integrationHint)
				}
			}
		case WidgetSourcePage:
			hosting := w.EffectiveHosting()
			switch hosting {
			case WidgetHostingApp:
				if kind != "service" && kind != "static" {
					return herr.New("app_kind_mismatch",
						fmt.Sprintf("widget %q uses app-hosted /hearth/widget/<name>, which only service and static apps provide", w.Name),
						"use widget_set with source=embed, source=template, or source=page (Hearth-hosted html/static_path) on link apps")
				}
			case WidgetHostingHearth:
				if w.Page == nil || w.Page.Version <= 0 {
					return herr.New("invalid_widget", fmt.Sprintf("hearth-hosted widget %q has no installed version", w.Name), "upload html or static_path via widget_set")
				}
			case WidgetHostingBuiltin:
				if kind != "builtin" {
					return herr.New("invalid_widget",
						fmt.Sprintf("widget %q is declared as a page that ships inside Hearth, which only official apps have", w.Name), builtinHostingHint)
				}
			default:
				return herr.New("invalid_widget", fmt.Sprintf("widget %q has unknown page hosting %q", w.Name, hosting), "use hosting app or hearth")
			}
		default:
			return herr.New("invalid_widget", fmt.Sprintf("widget %q has unknown source %q", w.Name, w.Source), widgetHint)
		}
	}
	return nil
}

func validateCropRect(refWidth, refHeight int, x, y, w, h float64) error {
	if refWidth < 200 || refWidth > 4096 || refHeight < 200 || refHeight > 8192 {
		return herr.New("invalid_widget", "crop ref_width/ref_height out of range", "use ref_width 200–4096 and ref_height 200–8192")
	}
	if x < 0 || y < 0 || w < 20 || h < 20 {
		return herr.New("invalid_widget", "crop rectangle must have x,y >= 0 and w,h >= 20", "draw a larger crop area")
	}
	if x+w > float64(refWidth)+1 || y+h > float64(refHeight)+1 {
		return herr.New("invalid_widget", "crop rectangle exceeds reference viewport", "keep x+w <= ref_width and y+h <= ref_height")
	}
	return nil
}

func validateCrop(c *WidgetCrop) error {
	if err := validateCropRect(c.RefWidth, c.RefHeight, c.X, c.Y, c.W, c.H); err != nil {
		return err
	}
	if c.Fit != "" && c.Fit != "cover" && c.Fit != "contain" {
		return herr.New("invalid_widget", fmt.Sprintf("invalid crop fit %q", c.Fit), "use cover or contain")
	}
	if c.Fill != "" && c.Fill != "edge" && c.Fill != "card" {
		return herr.New("invalid_widget", fmt.Sprintf("invalid crop fill %q", c.Fill), "use edge or card")
	}
	if c.Engine != "" && c.Engine != "chromium" && c.Engine != "webkit" && c.Engine != "gecko" {
		return herr.New("invalid_widget", fmt.Sprintf("invalid crop engine %q", c.Engine), "use chromium, webkit, or gecko")
	}
	if c.Engines != nil {
		for _, pair := range []struct {
			name string
			rect *WidgetCropRect
		}{{"chromium", c.Engines.Chromium}, {"webkit", c.Engines.WebKit}, {"gecko", c.Engines.Gecko}} {
			if pair.rect == nil {
				continue
			}
			if err := validateCropRect(pair.rect.RefWidth, pair.rect.RefHeight, pair.rect.X, pair.rect.Y, pair.rect.W, pair.rect.H); err != nil {
				he := herr.From(err)
				return herr.New("invalid_widget", fmt.Sprintf("invalid crop for engine %s: %s", pair.name, he.Message), he.FixHint)
			}
		}
	}
	if err := validateCropEdgesAndCorners(c.Edges, c.Corners); err != nil {
		return err
	}
	if c.Schemes != nil {
		for _, pair := range []struct {
			mode   string
			scheme *WidgetCropScheme
		}{{"light", c.Schemes.Light}, {"dark", c.Schemes.Dark}} {
			if err := validateCropScheme(pair.mode, pair.scheme); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateCropScheme(mode string, s *WidgetCropScheme) error {
	if s == nil {
		return nil
	}
	if s.Source != "" && s.Source != "auto" && s.Source != "manual" {
		return herr.New("invalid_widget", fmt.Sprintf("invalid crop scheme %s source %q", mode, s.Source), "use auto or manual")
	}
	return validateCropEdgesAndCorners(s.Edges, s.Corners)
}

func validateCropEdgesAndCorners(edges *WidgetCropEdges, corners *WidgetCropCorners) error {
	if edges != nil {
		for _, pair := range []struct {
			name string
			edge *WidgetCropEdge
		}{{"n", edges.N}, {"s", edges.S}, {"w", edges.W}, {"e", edges.E}} {
			if err := validateCropEdge(pair.name, pair.edge); err != nil {
				return err
			}
		}
	}
	if corners != nil {
		for _, pair := range []struct {
			name string
			col  string
		}{{"nw", corners.NW}, {"ne", corners.NE}, {"sw", corners.SW}, {"se", corners.SE}} {
			if pair.col != "" && !validHexColor(pair.col) {
				return herr.New("invalid_widget", fmt.Sprintf("invalid crop corner %s color %q", pair.name, pair.col), "use #RRGGBB hex colors")
			}
		}
	}
	return nil
}

func validateCropEdge(name string, e *WidgetCropEdge) error {
	if e == nil {
		return nil
	}
	switch e.Kind {
	case "flat":
		if !validHexColor(e.C) || len(e.Stops) != 0 {
			return herr.New("invalid_widget", fmt.Sprintf("invalid flat crop edge %s", name), "flat edge needs #RRGGBB color and no stops")
		}
	case "grad":
		if len(e.Stops) < 2 || len(e.Stops) > 16 {
			return herr.New("invalid_widget", fmt.Sprintf("invalid gradient crop edge %s stops", name), "gradient edge needs 2–16 stops")
		}
		for _, s := range e.Stops {
			if !(s.P >= 0 && s.P <= 1) || !validHexColor(s.C) {
				return herr.New("invalid_widget", fmt.Sprintf("invalid gradient stop on crop edge %s", name), "each stop needs 0 <= p <= 1 and #RRGGBB color")
			}
		}
	default:
		return herr.New("invalid_widget", fmt.Sprintf("invalid crop edge %s kind %q", name, e.Kind), "use flat or grad")
	}
	return nil
}

func validHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

const integrationHint = "do not put keys or tokens in the URL; keep them in the API key field or inside the app"

var authNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func hintOfSecret(secret string) string {
	if secret == "" {
		return ""
	}
	r := []rune(secret)
	if len(r) >= 8 {
		return fmt.Sprintf("%s…%s (%d)", string(r[:2]), string(r[len(r)-4:]), len(r))
	}
	if len(r) >= 6 {
		return fmt.Sprintf("%s… (%d)", string(r[:2]), len(r))
	}
	return "••••"
}

// normalizeIntegrations validates and canonicalizes incoming integrations,
// leaving write-only fields (Key, ClearKey) intact on the returned slice for
// SetMeta to resolve before stripping them.
func normalizeIntegrations(xs []Integration) ([]Integration, error) {
	if len(xs) > 10 {
		return nil, herr.New("invalid_integration", fmt.Sprintf("%d integrations, at most 10 allowed", len(xs)), integrationHint)
	}
	seen := make(map[string]bool, len(xs))
	out := make([]Integration, 0, len(xs))
	for _, x := range xs {
		x.Kind = strings.ToLower(strings.TrimSpace(x.Kind))
		if x.Kind == IntegrationKindAPI {
			x.Kind = ""
		}
		x.Name = strings.TrimSpace(x.Name)
		x.URL = strings.TrimSpace(x.URL)
		x.Target = strings.TrimSpace(x.Target)
		x.Note = strings.TrimSpace(x.Note)
		x.AuthKind = strings.TrimSpace(x.AuthKind)
		x.AuthName = strings.TrimSpace(x.AuthName)
		if n := utf8.RuneCountInString(x.Name); n < 1 || n > 40 {
			return nil, herr.New("invalid_integration", fmt.Sprintf("integration name %q must be 1–40 characters", x.Name), integrationHint)
		}
		if strings.ContainsAny(x.Name, "/?#\\") {
			return nil, herr.New("invalid_integration", fmt.Sprintf("integration name %q cannot contain '/', '?', '#' or '\\'", x.Name), integrationHint)
		}
		lk := strings.ToLower(x.Name)
		if seen[lk] {
			return nil, herr.New("invalid_integration", fmt.Sprintf("duplicate integration name %q", x.Name), integrationHint)
		}
		seen[lk] = true
		if utf8.RuneCountInString(x.Note) > 200 {
			return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q note is over 200 characters", x.Name), integrationHint)
		}
		switch x.Kind {
		case "":
			if x.Target != "" {
				return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q (api) cannot set target", x.Name),
					"use url for HTTP API integrations; target is only for cli or local data sources")
			}
			if x.URL != "" {
				u, err := url.Parse(x.URL)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery {
					return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q has an invalid URL", x.Name), integrationHint)
				}
			}
			if x.AuthKind == "none" {
				x.AuthKind = ""
			}
			switch x.AuthKind {
			case "":
				x.AuthName = ""
			case "bearer":
				x.AuthName = ""
			case "header", "query":
				if !authNameRe.MatchString(x.AuthName) {
					return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q requires auth_name matching [A-Za-z0-9_-]{1,64}", x.Name),
						"set auth_name to the header or query parameter name, e.g. X-Plex-Token or x-api-key")
				}
			default:
				return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q has unknown auth_kind %q", x.Name, x.AuthKind),
					"use none, bearer, header or query")
			}
			if len(x.Key) > 2048 {
				return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q key is over 2048 bytes", x.Name), integrationHint)
			}
		case IntegrationKindCLI, IntegrationKindLocal:
			if x.URL != "" {
				return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q (%s) cannot set url", x.Name, x.Kind),
					"put the command or local path in target; use kind=api for HTTP URLs")
			}
			if (x.AuthKind != "" && x.AuthKind != "none") || x.AuthName != "" || strings.TrimSpace(x.Key) != "" || x.ClearKey {
				return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q (%s) cannot carry API auth or secrets", x.Name, x.Kind),
					"cli and local data sources are metadata-only and do not store auth_kind or keys")
			}
			if utf8.RuneCountInString(x.Target) > 500 || strings.ContainsAny(x.Target, "\r\n\x00") {
				return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q has an invalid target", x.Name),
					"keep target on one line and at most 500 characters")
			}
			x.AuthKind = ""
			x.AuthName = ""
			x.Key = ""
			x.ClearKey = false
		default:
			return nil, herr.New("invalid_integration", fmt.Sprintf("integration %q has unknown kind %q", x.Name, x.Kind),
				"use api, cli or local")
		}
		x.KeyHint = ""
		out = append(out, x)
	}
	return out, nil
}

// validateIntegrations checks Integration field limits and URL syntax.
func validateIntegrations(xs []Integration) error {
	_, err := normalizeIntegrations(xs)
	return err
}

const linkURLHint = "use a full http(s) URL like http://192.168.1.10:8096/"

// validateLinkURL accepts an absolute http(s) address without user info.
func validateLinkURL(u string) error {
	if len(u) > 2048 {
		return herr.New("invalid_url", fmt.Sprintf("url is %d characters, over the 2048 limit", len(u)), linkURLHint)
	}
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil {
		return herr.New("invalid_url", fmt.Sprintf("url %q is not an absolute http(s) address", u), linkURLHint)
	}
	return nil
}

// validatePreviewURL accepts an http(s) address, a Hearth-hosted preview widget
// path for this app (/w/<appID>/<name>), or "" (the app's own page).
func validatePreviewURL(appID, v string) error {
	if v == "" {
		return nil
	}
	if strings.HasPrefix(v, "/w/") {
		rest := strings.TrimPrefix(v, "/w/")
		parts := strings.Split(rest, "/")
		if len(parts) == 2 && parts[0] == appID && widgetNameRe.MatchString(parts[1]) {
			return nil
		}
		return herr.New("invalid_url", fmt.Sprintf("preview_url %q is not a hosted widget path for %s", v, appID),
			"use an http(s) URL or /w/"+appID+"/<widget>")
	}
	if err := validateLinkURL(v); err != nil {
		he := herr.From(err)
		return herr.New("invalid_url", "preview_"+he.Message, he.FixHint)
	}
	return nil
}

// randSuffix returns n random characters of [a-z0-9].
func randSuffix(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// newAppID derives a free app id: slugify(name), else the
// fallback, else "link-" + 6 random characters; conflicts get -2, -3, ….
func newAppID(ctx context.Context, r store.Reads, name, fallback string) (string, error) {
	id := slugify(name)
	if id == "" {
		id = fallback
	}
	if id == "" {
		id = "link-" + randSuffix(6)
	}
	for n := 1; ; n++ {
		cand := id
		if n > 1 {
			cand = fmt.Sprintf("%s-%d", id, n)
		}
		// An official app's id is never handed out, whatever the store holds.
		if isBuiltinApp(cand) {
			continue
		}
		taken, err := r.AppIDTaken(ctx, cand)
		if err != nil {
			return "", storeErr(err, "failed to check the app id")
		}
		if !taken {
			return cand, nil
		}
	}
}

// AddLink registers a link app. It only stores; nothing is written to
// tailscale serve. An address that turns out to be this machine's own (its
// loopback, one of its network cards, its name) is remembered as local_url,
// the app's access port forwards to it, and「暴露」becomes possible; a public
// address stays a plain link that opens where it points.
func (s *AppService) AddLink(ctx context.Context, a Actor, req NewLinkApp) (App, error) {
	return s.AddLinkAskedFrom(ctx, a, req, nil)
}

// AddLinkAskedFrom is AddLink with the framing origins of the caller so a
// preview_url whose Content-Security-Policy frame-ancestors names hosts can be
// checked against them.
func (s *AppService) AddLinkAskedFrom(ctx context.Context, a Actor, req NewLinkApp, framers []string) (App, error) {
	if err := a.validate(); err != nil {
		return App{}, err
	}
	req.Name = strings.TrimSpace(req.Name)
	if n := utf8.RuneCountInString(req.Name); n < 1 || n > 40 {
		return App{}, herr.New("invalid_argument", "name must be 1–40 characters", "pass a short display name")
	}
	rawURL := strings.TrimSpace(req.URL)
	localURL := strings.TrimSpace(req.LocalURL)
	remoteURL := strings.TrimSpace(req.RemoteURL)
	if rawURL == "" && localURL == "" && remoteURL == "" {
		return App{}, validateLinkURL("")
	}
	for _, u := range []string{rawURL, localURL, remoteURL} {
		if u != "" {
			if err := validateLinkURL(u); err != nil {
				return App{}, err
			}
		}
	}
	openURL := rawURL
	if openURL == "" {
		switch {
		case localURL != "" && !isLoopbackOrigin(localURL):
			openURL = localURL
		case remoteURL != "":
			openURL = remoteURL
		default:
			openURL = localURL
		}
	}
	if localURL == "" && (rawURL != "" || remoteURL == "") {
		if lu, ok := s.d.linkLocalURL(App{URL: openURL}); ok && lu != "" {
			localURL = lu
		}
	}
	if req.Icon != "" {
		if err := validateIconRef("src", req.Icon, true); err != nil {
			return App{}, err
		}
	}
	checkedURLs := map[string]bool{}
	for _, u := range []string{openURL, localURL, remoteURL} {
		if u == "" || checkedURLs[u] {
			continue
		}
		checkedURLs[u] = true
		if err := s.checkDuplicateURL(ctx, u); err != nil {
			return App{}, err
		}
	}
	previewURL := strings.TrimSpace(req.PreviewURL)
	if previewURL != "" {
		if err := validateLinkURL(previewURL); err != nil {
			he := herr.From(err)
			return App{}, herr.New("invalid_url", "preview_"+he.Message, he.FixHint)
		}
		if err := s.d.probeEmbedRefused(ctx, previewURL, framers); err != nil {
			return App{}, err
		}
	}
	previewOrientation := strings.TrimSpace(req.PreviewOrientation)
	if previewOrientation == previewAuto {
		previewOrientation = ""
	}
	switch previewOrientation {
	case "", "portrait", "landscape":
	default:
		return App{}, herr.New("invalid_orientation",
			fmt.Sprintf("preview_orientation %q is not one of %s", req.PreviewOrientation, previewOrientations),
			"use auto, portrait or landscape, or an empty string for auto")
	}
	var integrationsJSON string
	toPut := map[string]string{}
	if len(req.Integrations) > 0 {
		norm, err := normalizeIntegrations(req.Integrations)
		if err != nil {
			return App{}, err
		}
		if a.IsAgent() {
			for _, x := range norm {
				if x.ClearKey {
					return App{}, herr.New("param_not_agent_writable",
						"agents cannot clear integration keys",
						"omit clear_key when creating or updating integrations")
				}
			}
		}
		sanitized := make([]Integration, 0, len(norm))
		for _, x := range norm {
			if x.AuthKind != "" && strings.TrimSpace(x.Key) != "" {
				sec := strings.TrimSpace(x.Key)
				toPut[x.Name] = sec
				x.KeyHint = hintOfSecret(sec)
			}
			x.Key = ""
			x.ClearKey = false
			sanitized = append(sanitized, x)
		}
		b, _ := json.Marshal(sanitized)
		integrationsJSON = string(b)
	}
	serviceUnit, err := validateServiceUnit(req.ServiceUnit)
	if err != nil {
		return App{}, err
	}
	now := s.d.Now().Unix()
	app := App{
		HostID: "local", Name: req.Name, Description: req.Description, Kind: "link",
		URL: openURL, LocalURL: localURL, RemoteURL: remoteURL,
		Owner: string(a), Source: "manual", Status: "active", CreatedAt: now, UpdatedAt: now,
		Integrations: integrationsJSON, PreviewURL: previewURL, PreviewOrientation: previewOrientation,
		ServiceUnit: serviceUnit,
	}
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		id, err := newAppID(ctx, tx.Reads, req.Name, "")
		if err != nil {
			return err
		}
		app.ID = id
		if err := tx.InsertApp(ctx, app); err != nil {
			return storeErr(err, "failed to save the app")
		}
		if req.Icon != "" {
			raw, _ := json.Marshal(IconDef{Src: req.Icon})
			if err := tx.SetAppAppearance(ctx, id, app.Name, string(raw), now); err != nil {
				return storeErr(err, "failed to save the icon")
			}
		}
		for putName, sec := range toPut {
			if err := tx.PutIntegrationSecret(ctx, id, putName, sec, now); err != nil {
				return storeErr(err, "failed to save integration secret")
			}
		}
		return s.d.giveAccessPort(ctx, tx, id, app, now)
	})
	if err != nil {
		return App{}, err
	}
	return app, nil
}

// appSnap is the superset snapshot of the change target app:<id> (D5). The
// "icon" key keeps the M3 appearance shape so both change kinds share it.
// The preview settings and the code directory were added later: a snapshot
// taken before they existed simply has no key for them.
type appSnap struct {
	Name         string        `json:"name"`
	Icon         IconDef       `json:"icon"`
	Description  string        `json:"description"`
	URL          string        `json:"url"`
	LocalURL     string        `json:"local_url,omitempty"`
	RemoteURL    string        `json:"remote_url,omitempty"`
	Workdir      string        `json:"workdir"`
	Widgets      []WidgetDecl  `json:"widgets"`
	Integrations []Integration `json:"integrations"`

	PreviewURL         string `json:"preview_url"`
	PreviewOrientation string `json:"preview_orientation"`
	NotifyNote         string `json:"notify_note,omitempty"`
	ServiceUnit        string `json:"service_unit,omitempty"`
}

func appSnapOf(m store.AppMeta) appSnap {
	return appSnap{
		Name: m.Name, Icon: IconDef{}, Description: m.Description, URL: m.URL,
		LocalURL: m.LocalURL, RemoteURL: m.RemoteURL, Workdir: m.Workdir,
		Widgets: parseWidgets(m.Widgets), Integrations: parseIntegrations(m.Integrations),
		PreviewURL: m.PreviewURL, PreviewOrientation: m.PreviewOrientation, NotifyNote: m.NotifyNote,
		ServiceUnit: m.ServiceUnit,
	}
}

// sameExcept tells whether the two snapshots agree on every field but the
// name and the code directory.
func (a appSnap) sameExcept(b appSnap) bool {
	return a.Icon == b.Icon && a.Description == b.Description && a.URL == b.URL &&
		a.LocalURL == b.LocalURL && a.RemoteURL == b.RemoteURL &&
		a.PreviewURL == b.PreviewURL && a.PreviewOrientation == b.PreviewOrientation &&
		a.NotifyNote == b.NotifyNote && a.ServiceUnit == b.ServiceUnit &&
		reflect.DeepEqual(a.Widgets, b.Widgets) && reflect.DeepEqual(a.Integrations, b.Integrations)
}

// appSnapFields parses a snapshot and tells which keys were present, so a
// restore only writes back what the snapshot recorded.
type appSnapFields struct {
	Name         *string        `json:"name"`
	Icon         *IconDef       `json:"icon"`
	Description  *string        `json:"description"`
	URL          *string        `json:"url"`
	LocalURL     *string        `json:"local_url"`
	RemoteURL    *string        `json:"remote_url"`
	Workdir      *string        `json:"workdir"`
	Widgets      *[]WidgetDecl  `json:"widgets"`
	Integrations *[]Integration `json:"integrations"`

	PreviewURL         *string `json:"preview_url"`
	PreviewOrientation *string `json:"preview_orientation"`
	NotifyNote         *string `json:"notify_note"`
	ServiceUnit        *string `json:"service_unit"`
}

// settingsSnap is the snapshot of the change target "settings".
type settingsSnap struct {
	DisplayName string `json:"display_name"`
	Favicon     string `json:"favicon"`
	Locale      string `json:"locale,omitempty"`
}

type settingsSnapFields struct {
	DisplayName *string `json:"display_name"`
	Favicon     *string `json:"favicon"`
	Locale      *string `json:"locale"`
}

// seenID reads the notification read watermark; missing means 0.
func seenID(ctx context.Context, r store.Reads) (int64, error) {
	v, ok, err := r.Setting(ctx, settingSeenID)
	if err != nil {
		return 0, storeErr(err, "failed to read the seen id")
	}
	if !ok {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, nil
	}
	return n, nil
}

// iconDefRaw marshals an IconDef the way it is stored: "" when empty.
func iconDefRaw(d IconDef) string {
	if d.empty() {
		return ""
	}
	b, err := json.Marshal(d)
	if err != nil {
		panic("service: icon definition is not JSON-encodable: " + err.Error())
	}
	return string(b)
}

// SetMeta changes an app's metadata. Every write is
// recorded as change kind "app" with a superset snapshot.
func (s *UIService) SetMeta(ctx context.Context, a Actor, appID string, p AppMetaPatch, dryRun bool) (WriteResult[HomeApp], error) {
	return s.setMeta(ctx, a, appID, p, dryRun, nil)
}

// SetMetaAskedFrom is SetMeta for a page that asks: framers are the origins
// Hearth is served at for it, the pages that would show the app's preview.
// They decide whether a page with a frame-ancestors list of its own admits
// one; asked without them, only a list that admits every host does.
func (s *UIService) SetMetaAskedFrom(ctx context.Context, a Actor, appID string, p AppMetaPatch, dryRun bool, framers []string) (WriteResult[HomeApp], error) {
	return s.setMeta(ctx, a, appID, p, dryRun, framers)
}

func (s *UIService) setMeta(ctx context.Context, a Actor, appID string, p AppMetaPatch, dryRun bool, framers []string) (WriteResult[HomeApp], error) {
	var zero WriteResult[HomeApp]
	if err := a.validate(); err != nil {
		return zero, err
	}
	if p.Name == nil && p.Description == nil && p.URL == nil && p.LocalURL == nil && p.RemoteURL == nil && p.Workdir == nil && p.Icon == nil && p.Widgets == nil && p.Integrations == nil &&
		p.PreviewURL == nil && p.PreviewOrientation == nil && p.NotifyNote == nil && p.ServiceUnit == nil {
		return zero, herr.New("empty_patch", "nothing to change", "pass name, description, url, local_url, remote_url, workdir, icon, widgets, integrations, preview_url, preview_orientation, notify_note and/or service_unit")
	}
	var name *string
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if c := utf8.RuneCountInString(n); c < 1 || c > 40 {
			return zero, herr.New("invalid_name", "name must be 1–40 characters", "pass a short display name")
		}
		name = &n
	}
	// The code directory is looked at before the transaction opens, like the
	// preview address: a disk that does not answer is not waited for on the
	// connection the write holds.
	var workdir *string
	var workdirWarn string
	if p.Workdir != nil {
		v, err := normalizeWorkdir(*p.Workdir)
		if err != nil {
			return zero, err
		}
		workdir = &v
		loc := resolveLocale(ctx, s.d.Store.Reads())
		workdirWarn = workdirWarning(v, loc)
	}
	var previewURL, previewOrientation *string
	if p.PreviewURL != nil {
		v := strings.TrimSpace(*p.PreviewURL)
		if err := validatePreviewURL(appID, v); err != nil {
			return zero, err
		}
		// A page the server saw refuse to be framed is not kept as the
		// preview address, in a dry run as in the write. Asked before the
		// transaction opens, so that the page's answer is not waited for
		// on a connection the write holds.
		if err := s.previewRefused(ctx, appID, v, framers); err != nil {
			return zero, err
		}
		previewURL = &v
	}
	if p.PreviewOrientation != nil {
		// "auto" is the default and is stored as "" so that choosing it over
		// nothing is not recorded as a change.
		v := strings.TrimSpace(*p.PreviewOrientation)
		if v == previewAuto {
			v = ""
		}
		switch v {
		case "", "portrait", "landscape":
		default:
			return zero, herr.New("invalid_orientation",
				fmt.Sprintf("preview_orientation %q is not one of %s", *p.PreviewOrientation, previewOrientations),
				"use auto, portrait or landscape, or an empty string for auto")
		}
		previewOrientation = &v
	}
	var notifyNote *string
	if p.NotifyNote != nil {
		v, err := validateNotifyNote(*p.NotifyNote)
		if err != nil {
			return zero, err
		}
		notifyNote = &v
	}
	var serviceUnit *string
	if p.ServiceUnit != nil {
		v, err := validateServiceUnit(*p.ServiceUnit)
		if err != nil {
			return zero, err
		}
		serviceUnit = &v
	}
	var normIntegrations []Integration
	if p.Integrations != nil {
		var err error
		normIntegrations, err = normalizeIntegrations(*p.Integrations)
		if err != nil {
			return zero, err
		}
		if a.IsAgent() {
			for _, x := range normIntegrations {
				if x.ClearKey {
					return zero, herr.New("param_not_agent_writable",
						"agents cannot clear existing integration keys",
						"omit clear_key; users clear saved API keys in Hearth Settings")
				}
			}
		}
	}
	var (
		app      App
		nextDef  IconDef
		next     store.AppMeta
		before   appSnap
		after    appSnap
		changeID string
		plan     *WritePlan
		noChange bool
		// What a changed link address means for local_url.
		syncLocal    bool
		nextLocalURL string
		// Some replaced declaration changed its embed url under a crop.
		cropsDropped bool
		// This write changes the code directory to one that is not on the disk.
		workdirChanged bool
		droppedKeys    []string
	)
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		if app, err = getApp(ctx, tx.Reads, appID); err != nil {
			return err
		}
		kind := appKind(app)
		var urlVal *string
		if p.URL != nil {
			if kind != "link" {
				return herr.New("app_kind_mismatch", "url only applies to link apps", "only a link app has its own open address")
			}
			v := strings.TrimSpace(*p.URL)
			if v != "" {
				if err := validateLinkURL(v); err != nil {
					return err
				}
			}
			urlVal = &v
		}
		var localURLVal, remoteURLVal *string
		if p.LocalURL != nil {
			if kind != "link" && kind != "builtin" && app.Source != "discovered" {
				return herr.New("app_kind_mismatch", "local_url only applies to link or discovered apps", "only a link or discovered app can edit its LAN address")
			}
			v := strings.TrimSpace(*p.LocalURL)
			if v != "" {
				if err := validateLinkURL(v); err != nil {
					return err
				}
			}
			localURLVal = &v
		}
		if p.RemoteURL != nil {
			if kind != "link" && kind != "builtin" && app.Source != "discovered" {
				return herr.New("app_kind_mismatch", "remote_url only applies to link or discovered apps", "only a link or discovered app can edit its remote address")
			}
			v := strings.TrimSpace(*p.RemoteURL)
			if v != "" {
				if err := validateLinkURL(v); err != nil {
					return err
				}
			}
			remoteURLVal = &v
		}
		raw, err := tx.AppIconDef(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read icon definition")
		}
		curDef, err := parseIconDef(raw)
		if err != nil {
			return err
		}
		if nextDef, err = applyIconPatch(curDef, p.Icon); err != nil {
			return err
		}
		cur, err := tx.AppMeta(ctx, appID)
		if err != nil {
			if err == store.ErrNotFound {
				return appNotFound(appID)
			}
			return storeErr(err, "failed to read app meta")
		}
		existingSecrets, err := tx.Reads.IntegrationSecrets(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read integration secrets")
		}
		next = cur
		if name != nil {
			next.Name = *name
		}
		if p.Description != nil {
			next.Description = *p.Description
		}
		if urlVal != nil {
			next.URL = *urlVal
		}
		if workdir != nil {
			next.Workdir = *workdir
			workdirChanged = *workdir != cur.Workdir
		}
		if localURLVal != nil {
			next.LocalURL = *localURLVal
			syncLocal, nextLocalURL = true, *localURLVal
		}
		if remoteURLVal != nil {
			next.RemoteURL = *remoteURLVal
		}
		// A link whose primary address changed gets the local_url that goes with
		// the new one, in the same write, unless local_url was set explicitly.
		// Only clear an existing local_url when it pointed to this machine and
		// the link moved away, so a user-entered LAN IP on another host is kept.
		if urlVal != nil && localURLVal == nil {
			if lu, ok := s.d.linkLocalURL(App{URL: next.URL, Source: app.Source}); ok {
				if lu != "" {
					next.LocalURL = lu
					nextLocalURL, syncLocal = lu, true
				} else if _, wasLocal := s.d.linkOrigin(cur.LocalURL); wasLocal {
					next.LocalURL = ""
					nextLocalURL, syncLocal = "", true
				}
			}
		}
		// Keep link.URL in sync when local_url or remote_url is edited directly
		// so open/preview targets do not cling to a stale URL.
		if kind == "link" && urlVal == nil {
			if localURLVal != nil && cur.URL != "" && cur.URL == cur.LocalURL {
				next.URL = next.LocalURL
			}
			if remoteURLVal != nil && cur.URL != "" && cur.URL == cur.RemoteURL {
				next.URL = next.RemoteURL
			}
			if next.URL == "" {
				switch {
				case next.LocalURL != "" && !isLoopbackOrigin(next.LocalURL):
					next.URL = next.LocalURL
				case next.RemoteURL != "":
					next.URL = next.RemoteURL
				}
			}
		}
		if urlVal != nil && next.URL == "" && next.LocalURL == "" && next.RemoteURL == "" {
			return validateLinkURL("")
		}
		if previewURL != nil {
			next.PreviewURL = *previewURL
		}
		if previewOrientation != nil {
			next.PreviewOrientation = *previewOrientation
		}
		if notifyNote != nil {
			next.NotifyNote = *notifyNote
		}
		if serviceUnit != nil {
			if kind == "builtin" && *serviceUnit != "" {
				return herr.New("app_kind_mismatch", "service_unit does not apply to official apps", "official apps are built into Hearth")
			}
			next.ServiceUnit = *serviceUnit
		}
		next.IconDef = iconDefRaw(nextDef)
		if p.Widgets != nil {
			// A declaration sent without its crops keeps the ones it had, as
			// long as its embed url did not change.
			ws, dropped := keepWidgetsCrops(parseWidgets(cur.Widgets), *p.Widgets)
			// The size pages an official app ships with stay as they are.
			if err := checkBuiltinWidgets(appID, ws); err != nil {
				return err
			}
			if err := validateWidgets(kind, ws); err != nil {
				return err
			}
			cropsDropped = dropped
			b, _ := json.Marshal(withSizedWidgets(ws))
			next.Widgets = string(b)
		} else if synced, changed := syncEmbedWidgetsOnAddressChange(cur, next, parseWidgets(cur.Widgets)); changed {
			b, _ := json.Marshal(withSizedWidgets(synced))
			next.Widgets = string(b)
		}
		toPut := map[string]string{}
		var toDel []string
		if p.Integrations != nil {
			sanitized := make([]Integration, 0, len(normIntegrations))
			kept := make(map[string]bool, len(normIntegrations))
			for _, x := range normIntegrations {
				kept[x.Name] = true
				oldSec := existingSecrets[x.Name]
				switch {
				case x.AuthKind == "" || x.ClearKey:
					if oldSec != "" {
						toDel = append(toDel, x.Name)
					}
					x.KeyHint = ""
				case strings.TrimSpace(x.Key) != "":
					sec := strings.TrimSpace(x.Key)
					if sec != oldSec {
						toPut[x.Name] = sec
					}
					x.KeyHint = hintOfSecret(sec)
				default:
					x.KeyHint = hintOfSecret(oldSec)
				}
				x.Key = ""
				x.ClearKey = false
				sanitized = append(sanitized, x)
			}
			for oldName := range existingSecrets {
				if !kept[oldName] {
					toDel = append(toDel, oldName)
				}
			}
			if a.IsAgent() && len(toDel) > 0 {
				return herr.New("param_not_agent_writable",
					"agents cannot clear existing integration keys",
					"keep integrations that have saved keys (with their auth_kind) or let the user remove them in Hearth Settings")
			}
			droppedKeys = append([]string(nil), toDel...)
			b, _ := json.Marshal(sanitized)
			next.Integrations = string(b)
		}
		before, after = appSnapOf(cur), appSnapOf(next)
		for i := range before.Integrations {
			before.Integrations[i].Key = ""
			before.Integrations[i].ClearKey = false
			if sec := existingSecrets[before.Integrations[i].Name]; sec != "" && before.Integrations[i].KeyHint == "" {
				before.Integrations[i].KeyHint = hintOfSecret(sec)
			}
		}
		before.Icon, after.Icon = curDef, nextDef
		secretsChanged := len(toPut) > 0 || len(toDel) > 0
		applyMetaAndSecrets := func() error {
			now := s.d.Now().Unix()
			if err := tx.PutAppMeta(ctx, appID, next, now); err != nil {
				if err == store.ErrNotFound {
					return appNotFound(appID)
				}
				return storeErr(err, "failed to save the app meta")
			}
			for _, delName := range toDel {
				if err := tx.DeleteIntegrationSecret(ctx, appID, delName); err != nil {
					return storeErr(err, "failed to delete integration secret")
				}
			}
			for putName, sec := range toPut {
				if err := tx.PutIntegrationSecret(ctx, appID, putName, sec, now); err != nil {
					return storeErr(err, "failed to save integration secret")
				}
			}
			if syncLocal {
				return tx.SetAppLocalURL(ctx, appID, nextLocalURL, now)
			}
			return nil
		}
		loc := resolveLocale(ctx, tx.Reads)
		summary := i18n.T(loc, "app.meta.update", cur.Name)
		switch {
		case before.sameExcept(after) && before.Name != after.Name && before.Workdir == after.Workdir:
			summary = i18n.T(loc, "app.summary.rename", before.Name, after.Name)
		case before.sameExcept(after) && before.Workdir != after.Workdir && before.Name == after.Name:
			summary = workdirSummary(before.Name, before.Workdir, after.Workdir, loc)
		}
		changeID, noChange, plan, err = s.commit(ctx, tx, a, dryRun, change{
			kind: "app", target: "app:" + appID, summary: summary,
			before: snap(before), after: snap(after),
		}, applyMetaAndSecrets)
		if err != nil {
			return err
		}
		// When only a secret changed (e.g. rotated to another secret with the same
		// 4-char hint), snapshots stay identical so commit reported noChange; still
		// persist the new secret and clear noChange.
		if !dryRun && noChange && secretsChanged {
			if err := applyMetaAndSecrets(); err != nil {
				return err
			}
			noChange = false
		}
		return nil
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	if syncLocal && !dryRun && !noChange {
		app.LocalURL = nextLocalURL
		// The access port follows the new address; a link that is no
		// longer on this machine loses it.
		if _, err := s.d.ensureLan(ctx); err != nil {
			slog.Warn("lan: the access port of a link could not follow its new address", "app", appID, "err", err.Error())
		}
	}
	app.Name, app.Description, app.URL = next.Name, next.Description, next.URL
	app.LocalURL, app.RemoteURL = next.LocalURL, next.RemoteURL
	app.PreviewURL, app.PreviewOrientation = next.PreviewURL, next.PreviewOrientation
	app.Widgets, app.Integrations = next.Widgets, next.Integrations
	app.NotifyNote = next.NotifyNote
	app.ServiceUnit = next.ServiceUnit
	h, err := s.homeApp(ctx, app, nextDef)
	if err != nil {
		return zero, err
	}
	loc := s.locale(ctx)
	var warns []string
	if noChange {
		warns = append(warns, i18n.T(loc, "ui.noChange"))
	}
	if cropsDropped {
		warns = append(warns, i18n.T(loc, "widget.warn.embedUrlChanged"))
	}
	if workdirChanged && workdirWarn != "" {
		warns = append(warns, workdirWarn)
	}
	for _, k := range droppedKeys {
		warns = append(warns, i18n.T(loc, "app.warn.droppedIntegrationKey", k))
	}
	return withPlan(newResult(dryRun, changeID, warns, h), plan), nil
}

// Mute sets or clears an app's notification mute.
func (s *AppService) Mute(ctx context.Context, appID string, until *int64) (App, error) {
	if _, err := s.Get(ctx, appID); err != nil {
		return App{}, err
	}
	var u int64
	if until != nil && *until > s.d.Now().UnixMilli() {
		u = *until
	}
	if err := s.d.Store.SetAppMute(ctx, appID, u, s.d.Now().Unix()); err != nil {
		return App{}, storeErr(err, "failed to save the mute")
	}
	return s.Get(ctx, appID)
}

// RotateNotifyKey replaces an app's notify key and returns it once; the old
// key stops working immediately.
func (s *AppService) RotateNotifyKey(ctx context.Context, appID string) (string, error) {
	if _, err := s.Get(ctx, appID); err != nil {
		return "", err
	}
	key := s.d.NewKey()
	if err := s.d.Store.SetAppNotifyKey(ctx, appID, key, s.d.Now().Unix()); err != nil {
		return "", storeErr(err, "failed to save the notify key")
	}
	return key, nil
}

// EnsureNotifyKey issues a notify key for an app that does not have one yet
// (such as adopted or link apps), or regenerates it when rotate is true.
func (s *AppService) EnsureNotifyKey(ctx context.Context, appID string, rotate bool) (string, error) {
	app, err := s.Get(ctx, appID)
	if err != nil {
		return "", err
	}
	if app.NotifyKey != "" && !rotate {
		return "", herr.New("notify_key_exists",
			"app "+appID+" already has a notify key (only shown once at creation)",
			"pass rotate=true to regenerate a new key (old key stops working immediately), or use `hearth notify send --app "+appID+"` on the host")
	}
	return s.RotateNotifyKey(ctx, appID)
}

// Delete removes an app of any kind and leaves it under「已删除」. Link apps
// lose their access port; service and static apps also lose the tailscale
// serve entries Hearth created for them. The widgets and the integration
// secrets go with it. A candidate linked to the app stays linked: the service
// is not found again under 发现 until the app is restored.
func (s *AppService) Delete(ctx context.Context, appID string) (App, error) {
	app, err := s.d.Store.GetApp(ctx, appID)
	if errors.Is(err, store.ErrNotFound) {
		return App{}, appNotFound(appID)
	}
	if err != nil {
		return App{}, storeErr(err, "failed to read app")
	}
	switch appKind(app) {
	case "link", "builtin":
		// Its access port goes with it, so the port is free for the next app.
		if _, err := s.d.Store.SoftDeleteExposures(ctx, appID, s.d.Now().Unix()); err != nil {
			return App{}, storeErr(err, "failed to delete exposures")
		}
		if err := s.d.Store.SoftDeleteApp(ctx, appID, s.d.Now().Unix()); err != nil {
			if err != store.ErrNotFound {
				return App{}, storeErr(err, "failed to delete app")
			}
		}
	default:
		a, err := s.Unpublish(ctx, appID, false)
		if err != nil {
			return App{}, err
		}
		app = *a
	}
	if err := s.d.Store.DeleteAppWidgets(ctx, appID); err != nil {
		return App{}, storeErr(err, "failed to delete app widgets")
	}
	if err := s.d.Store.DeleteAppIntegrationSecrets(ctx, appID); err != nil {
		return App{}, storeErr(err, "failed to delete integration secrets")
	}
	if s.d.DataDir != "" {
		_ = os.RemoveAll(filepath.Join(s.d.DataDir, "widgets", appID))
	}
	app.NotifyKey = ""
	return app, nil
}
