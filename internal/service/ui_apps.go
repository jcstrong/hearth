package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/iconlib"
	"github.com/jcstrong/hearth/internal/store"
)

// GlyphColors are the two colours of a first-letter icon.
type GlyphColors struct {
	BG string `json:"bg"`
	FG string `json:"fg"`
}

// Glyph is the first-letter fallback icon.
type Glyph struct {
	Char  string      `json:"char"`
	Light GlyphColors `json:"light"`
	Dark  GlyphColors `json:"dark"`
}

// IconMeta tells the front end how to draw an app's icon.
type IconMeta struct {
	Type  string `json:"type"` // image | emoji | glyph | builtin
	Src   string `json:"src,omitempty"`
	Dark  string `json:"dark,omitempty"`
	Mono  string `json:"mono,omitempty"`
	Emoji string `json:"emoji,omitempty"`
	Glyph Glyph  `json:"glyph"`
	// Builtin names the icon of an official app when Type is builtin: its app
	// id. The front end draws it from the theme's tokens.
	Builtin string `json:"builtin,omitempty"`
}

// IconFile is an icon image ready to serve.
type IconFile struct {
	ContentType string
	Data        []byte
	ETag        string
}

// IconResolver turns an app into icon metadata and image bytes. B8 provides the
// real one; defaultIcons covers emoji and first letters.
type IconResolver interface {
	Meta(ctx context.Context, app App) (IconMeta, error)
	// File returns herr icon_not_found when the app has no image.
	File(ctx context.Context, app App, variant string) (IconFile, error)
}

// HomeApp is an app as the home screen sees it.
type HomeApp struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	LocalURL    string   `json:"local_url,omitempty"`
	RemoteURL   string   `json:"remote_url,omitempty"`
	AltURLs     []string `json:"alt_urls,omitempty"`
	// LanPort is the port Hearth listens on for this app and forwards to it,
	// so that devices on the LAN reach it: http://<this machine>:<lan_port>/.
	// 0 for official apps and links elsewhere.
	LanPort int      `json:"lan_port,omitempty"`
	Icon    IconMeta `json:"icon"`
	Health  string   `json:"health,omitempty"` // up | down | unknown
	Unread  int      `json:"unread,omitempty"`
	// Notify7d is how many of the app's notifications are in the history of
	// the last seven days; NotifyLastAt (ms) is when its newest one came.
	Notify7d     int          `json:"notify_7d,omitempty"`
	NotifyLastAt int64        `json:"notify_last_at,omitempty"`
	Kind         string       `json:"kind"`                  // service | link | static | builtin
	Source       string       `json:"source"`                // cli | api | mcp | discovered | manual | builtin
	URL          string       `json:"url,omitempty"`         // links only: preferred open target
	Widgets      []WidgetDecl `json:"widgets"`               // never null
	MutedUntil   *int64       `json:"muted_until,omitempty"` // ms; only while a mute is active

	// Where the interactive preview loads from ("" = the app's own page) and
	// how it is framed: portrait | landscape, auto when nothing is stored.
	// Set from the settings page through PUT /api/apps/{id}/meta. The
	// orientation is always on the wire, unset included: a page shows these
	// settings once it sees the key, so the key has to be there for an app
	// that never had any.
	PreviewURL         string `json:"preview_url,omitempty"`
	PreviewOrientation string `json:"preview_orientation"`

	// Where a discovered app came from. The candidate row is purged a day
	// after its service goes away; the app keeps what the service was.
	Container string `json:"container,omitempty"`
	Image     string `json:"image,omitempty"`
	Process   string `json:"process,omitempty"`
	IconSlug  string `json:"icon_slug,omitempty"` // icon library slug of the fingerprinted service

	NotifyNote  string `json:"notify_note,omitempty"`
	ServiceUnit string `json:"service_unit,omitempty"`
}

// IconDef is what app_set_appearance stores in apps.icon_def.
type IconDef struct {
	Src   string `json:"src,omitempty"`
	Dark  string `json:"dark,omitempty"`
	Mono  string `json:"mono,omitempty"`
	Glyph string `json:"glyph,omitempty"`
}

func (d IconDef) empty() bool { return d == IconDef{} }

// IconPatch changes icon fields; nil keeps a field, a pointer to "" clears it.
type IconPatch struct {
	Src   *string `json:"src,omitempty"`
	Dark  *string `json:"dark,omitempty"`
	Mono  *string `json:"mono,omitempty"`
	Glyph *string `json:"glyph,omitempty"`
}

// AppearancePatch changes an app's display name and icon.
type AppearancePatch struct {
	Name *string    `json:"name,omitempty"`
	Icon *IconPatch `json:"icon,omitempty"`
}

// appearanceSnap is the before / after snapshot of an app target.
type appearanceSnap struct {
	Name string  `json:"name"`
	Icon IconDef `json:"icon"`
}

func parseIconDef(raw string) (IconDef, error) {
	var d IconDef
	if raw == "" {
		return d, nil
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return IconDef{}, herr.Wrap(err, "store_error", "stored icon definition is corrupted", "set the appearance again with app_set_appearance")
	}
	return d, nil
}

// homeApp builds the public view of an app: the resolver's metadata overlaid
// with whatever app_set_appearance stored.
func (s *UIService) homeApp(ctx context.Context, app App, def IconDef) (HomeApp, error) {
	return s.homeAppWith(ctx, app, def, nil)
}

// iconMeta is how an app's icon is drawn: the resolver's metadata overlaid
// with whatever app_set_appearance stored.
func (s *UIService) iconMeta(ctx context.Context, app App, def IconDef) (IconMeta, error) {
	meta, err := s.d.Icons.Meta(ctx, app)
	if err != nil {
		return IconMeta{}, err
	}
	if def.Src != "" {
		if id, ok := strings.CutPrefix(def.Src, "builtin:"); ok && builtin.Known(id) {
			meta = IconMeta{Type: "builtin", Builtin: id, Glyph: glyphFor(app.Name)}
		} else if isSingleEmoji(def.Src) {
			meta.Type, meta.Emoji, meta.Src = "emoji", def.Src, ""
		} else {
			meta.Type, meta.Emoji = "image", ""
			// B8's resolver reads icon_def itself and serves cached icons from
			// /api/apps/{id}/icon?v={etag}; fall back to the raw reference
			// only when it could not produce a local icon URL.
			if meta.Src == "" {
				if slug, ok := strings.CutPrefix(def.Src, "lib:"); ok {
					meta.Src = "/api/iconlib/" + slug
				} else {
					meta.Src = def.Src
				}
			}
		}
	}
	if def.Dark != "" {
		meta.Dark = def.Dark
	}
	if def.Mono != "" {
		meta.Mono = def.Mono
	}
	if def.Glyph != "" {
		meta.Glyph.Char = def.Glyph
	}
	return meta, nil
}

// homeAppWith is homeApp with the access ports of every app already read
// (lan: app id → port); a nil map reads the one of this app.
func (s *UIService) homeAppWith(ctx context.Context, app App, def IconDef, lan map[string]int) (HomeApp, error) {
	lanPort := 0
	if lan != nil {
		lanPort = lan[app.ID]
	} else {
		var err error
		if lanPort, err = s.d.Store.LanPort(ctx, app.ID); err != nil {
			return HomeApp{}, storeErr(err, "failed to read the access port")
		}
	}
	meta, err := s.iconMeta(ctx, app, def)
	if err != nil {
		return HomeApp{}, herr.Wrap(err, "icon_error", "failed to resolve the icon of "+app.ID, "retry; if it persists check the icon cache directory")
	}
	name, desc := app.Name, app.Description
	if appKind(app) == "builtin" {
		loc := s.locale(ctx)
		if builtin.IsDefaultName(app.ID, name) {
			name = i18n.T(loc, "builtin."+app.ID+".name")
		}
		if builtin.IsDefaultDesc(app.ID, desc) {
			desc = i18n.T(loc, "builtin."+app.ID+".desc")
		}
	}
	h := HomeApp{ID: app.ID, Name: name, Description: desc,
		LocalURL: app.LocalURL, RemoteURL: app.RemoteURL, AltURLs: app.AltURLs, Icon: meta,
		Kind: appKind(app), Source: app.Source, URL: app.URL, LanPort: lanPort,
		Widgets: parseWidgets(app.Widgets), Health: app.Health,
	}
	if h.Health == "" {
		h.Health = "unknown"
	}
	if app.MutedUntil > s.d.Now().UnixMilli() {
		until := app.MutedUntil
		h.MutedUntil = &until
	}
	h.Container, h.Image, h.Process, h.IconSlug = app.Container, app.Image, app.Process, app.IconSlug
	h.NotifyNote = app.NotifyNote
	h.ServiceUnit = app.ServiceUnit
	h.PreviewURL, h.PreviewOrientation = app.PreviewURL, app.PreviewOrientation
	if h.PreviewOrientation == "" {
		h.PreviewOrientation = previewAuto
	}
	return h, nil
}

// HomeApps lists every app for the home screen, oldest first.
func (s *UIService) HomeApps(ctx context.Context) ([]HomeApp, error) {
	r := s.d.Store.Reads()
	apps, err := r.ListApps(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to list apps")
	}
	defs, err := r.AppIconDefs(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to read icon definitions")
	}
	lanPorts, err := r.LanPorts(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to read the access ports")
	}
	seen, err := seenID(ctx, r)
	if err != nil {
		return nil, err
	}
	unread, err := r.UnreadCounts(ctx, seen)
	if err != nil {
		return nil, storeErr(err, "failed to count unread notifications")
	}
	stats, err := r.AppNotifyStats(ctx, s.d.Now().Add(-statsWindow).Unix())
	if err != nil {
		return nil, storeErr(err, "failed to read the notification history")
	}
	out := make([]HomeApp, 0, len(apps))
	for _, a := range apps {
		def, err := parseIconDef(defs[a.ID])
		if err != nil {
			return nil, err
		}
		h, err := s.homeAppWith(ctx, a, def, lanPorts)
		if err != nil {
			return nil, err
		}
		h.Unread = unread[a.ID]
		h.Notify7d, h.NotifyLastAt = stats[a.ID].Recent, stats[a.ID].LastAt*1000
		out = append(out, h)
	}
	return out, nil
}

// HomeApp returns a single app in the home-screen shape (used by the REST
// write endpoints that answer with one app).
func (s *UIService) HomeApp(ctx context.Context, id string) (HomeApp, error) {
	r := s.d.Store.Reads()
	app, err := getApp(ctx, r, id)
	if err != nil {
		return HomeApp{}, err
	}
	raw, err := r.AppIconDef(ctx, id)
	if err != nil {
		return HomeApp{}, storeErr(err, "failed to read icon definition")
	}
	def, err := parseIconDef(raw)
	if err != nil {
		return HomeApp{}, err
	}
	h, err := s.homeApp(ctx, app, def)
	if err != nil {
		return HomeApp{}, err
	}
	seen, err := seenID(ctx, r)
	if err != nil {
		return HomeApp{}, err
	}
	unread, err := r.UnreadCounts(ctx, seen)
	if err != nil {
		return HomeApp{}, storeErr(err, "failed to count unread notifications")
	}
	stats, err := r.AppNotifyStats(ctx, s.d.Now().Add(-statsWindow).Unix())
	if err != nil {
		return HomeApp{}, storeErr(err, "failed to read the notification history")
	}
	h.Unread = unread[id]
	h.Notify7d, h.NotifyLastAt = stats[id].Recent, stats[id].LastAt*1000
	return h, nil
}

const maxDataURI = 64 * 1024

// validateIconRef checks one icon reference: an http(s) URL, a data:image/ URI
// of at most 64 KB, a library icon "lib:<slug>", the icon an official app
// ships with ("builtin:<app id>"), or (src only) a single emoji.
func validateIconRef(field, v string, allowEmoji bool) error {
	switch {
	case strings.HasPrefix(v, "data:image/"):
		if len(v) > maxDataURI {
			return herr.New("invalid_icon", fmt.Sprintf("icon.%s data URI is %d bytes, over the 64KB limit", field, len(v)),
				"use an http(s) URL, or a smaller image")
		}
		return nil
	case strings.HasPrefix(v, "builtin:"):
		if builtin.Known(strings.TrimPrefix(v, "builtin:")) {
			return nil
		}
		return herr.New("invalid_icon", fmt.Sprintf("icon.%s names no official app", field), "use builtin:system or builtin:containers")
	case strings.HasPrefix(v, "http://"), strings.HasPrefix(v, "https://"):
		u, err := url.Parse(v)
		if err != nil || u.Host == "" || len(v) > 2048 {
			return herr.New("invalid_icon", fmt.Sprintf("icon.%s is not a valid URL", field), "use a full http(s) URL under 2048 characters")
		}
		return nil
	case strings.HasPrefix(v, "lib:"):
		slug := strings.TrimPrefix(v, "lib:")
		if _, _, ok := iconlib.Icon(slug); ok {
			return nil
		}
		return herr.New("invalid_icon", fmt.Sprintf("icon.%s references an unknown library icon", field), "search slugs with GET /api/iconlib?q=")
	case allowEmoji && isSingleEmoji(v):
		return nil
	}
	hint := "use an http(s) URL, a data:image/ URI (≤ 64KB) or an official app's icon (builtin:system, builtin:containers)"
	if allowEmoji {
		hint += ", or a single emoji"
	}
	return herr.New("invalid_icon", fmt.Sprintf("icon.%s is not an accepted icon reference", field), hint)
}

func applyIconPatch(cur IconDef, p *IconPatch) (IconDef, error) {
	next := cur
	if p == nil {
		return next, nil
	}
	set := func(field string, dst *string, v *string, allowEmoji bool) error {
		if v == nil {
			return nil
		}
		if *v != "" {
			if err := validateIconRef(field, *v, allowEmoji); err != nil {
				return err
			}
		}
		*dst = *v
		return nil
	}
	if err := set("src", &next.Src, p.Src, true); err != nil {
		return IconDef{}, err
	}
	if err := set("dark", &next.Dark, p.Dark, false); err != nil {
		return IconDef{}, err
	}
	if err := set("mono", &next.Mono, p.Mono, false); err != nil {
		return IconDef{}, err
	}
	if p.Glyph != nil {
		if n := utf8.RuneCountInString(*p.Glyph); n > 1 {
			return IconDef{}, herr.New("invalid_icon", "icon.glyph must be a single character", "pass one character, e.g. \"J\", or \"\" to clear it")
		}
		next.Glyph = *p.Glyph
	}
	return next, nil
}

// SetAppearance changes an app's display name and icon definition. It only
// stores; fetching icons is the icon pipeline's job.
func (s *UIService) SetAppearance(ctx context.Context, a Actor, appID string, patch AppearancePatch, dryRun bool) (WriteResult[HomeApp], error) {
	var zero WriteResult[HomeApp]
	if err := a.validate(); err != nil {
		return zero, err
	}
	if patch.Name == nil && patch.Icon == nil {
		return zero, herr.New("empty_patch", "nothing to change", "pass name and/or icon{src,dark,mono,glyph}")
	}
	var name *string
	if patch.Name != nil {
		n := strings.TrimSpace(*patch.Name)
		if c := utf8.RuneCountInString(n); c < 1 || c > 40 {
			return zero, herr.New("invalid_name", "name must be 1–40 characters", "pass a short display name")
		}
		name = &n
	}
	var (
		app      App
		nextName string
		nextDef  IconDef
		changeID string
		noChange bool
		plan     *WritePlan
	)
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		if app, err = getApp(ctx, tx.Reads, appID); err != nil {
			return err
		}
		raw, err := tx.AppIconDef(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read icon definition")
		}
		curDef, err := parseIconDef(raw)
		if err != nil {
			return err
		}
		nextName = app.Name
		if name != nil {
			nextName = *name
		}
		if nextDef, err = applyIconPatch(curDef, patch.Icon); err != nil {
			return err
		}
		loc := resolveLocale(ctx, tx.Reads)
		summary := i18n.T(loc, "app.summary.appearance", app.Name)
		switch {
		case nextName != app.Name && nextDef != curDef:
			summary = i18n.T(loc, "app.summary.renameAndAppear", app.Name, nextName)
		case nextName != app.Name:
			summary = i18n.T(loc, "app.summary.rename", app.Name, nextName)
		}
		changeID, noChange, plan, err = s.commit(ctx, tx, a, dryRun, change{
			kind: "appearance", target: "app:" + appID, summary: summary,
			before: snap(appearanceSnap{app.Name, curDef}), after: snap(appearanceSnap{nextName, nextDef}),
		}, func() error { return s.writeAppearance(ctx, tx, appID, nextName, nextDef) })
		return err
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	app.Name = nextName
	h, err := s.homeApp(ctx, app, nextDef)
	if err != nil {
		return zero, err
	}
	var warns []string
	if noChange {
		warns = append(warns, i18n.T(s.locale(ctx), "ui.noChange"))
	}
	return withPlan(newResult(dryRun, changeID, warns, h), plan), nil
}

func (s *UIService) writeAppearance(ctx context.Context, tx *store.Tx, appID, name string, def IconDef) error {
	raw := ""
	if !def.empty() {
		b, _ := json.Marshal(def)
		raw = string(b)
	}
	if err := tx.SetAppAppearance(ctx, appID, name, raw, s.d.Now().Unix()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return appNotFound(appID)
		}
		return storeErr(err, "failed to save the appearance")
	}
	return nil
}

// IconFile returns the icon image of an app; variant is "", "dark" or "mono".
func (s *UIService) IconFile(ctx context.Context, appID, variant string) (IconFile, error) {
	switch variant {
	case "", "dark", "mono":
	default:
		return IconFile{}, herr.New("invalid_variant", fmt.Sprintf("icon variant %q is invalid", variant), "use dark or mono, or omit it")
	}
	r := s.d.Store.Reads()
	app, err := r.GetApp(ctx, appID)
	if errors.Is(err, store.ErrNotFound) {
		// An app under「已删除」keeps its icon for as long as it is listed there.
		d, derr := r.GetDeletedApp(ctx, appID)
		if errors.Is(derr, store.ErrNotFound) {
			return IconFile{}, appNotFound(appID)
		}
		if derr != nil {
			return IconFile{}, storeErr(derr, "failed to read app")
		}
		app = d.App
	} else if err != nil {
		return IconFile{}, storeErr(err, "failed to read app")
	}
	return s.d.Icons.File(ctx, app, variant)
}
