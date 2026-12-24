package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/static"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// widgetLimits caps Hearth-hosted widget packages (single file <= 256 KiB,
// total <= 1 MiB, at most 50 files).
var widgetLimits = static.Limits{
	MaxBytes:     1 << 20,
	MaxFiles:     50,
	MaxFileBytes: 256 << 10,
}

// WidgetUpsertRequest registers or updates one widget on an existing app.
type WidgetUpsertRequest struct {
	Name        string          `json:"name"`
	Source      string          `json:"source"` // embed | template | page
	Sizes       []uikit.Size    `json:"sizes"`
	Refresh     int             `json:"refresh,omitempty"`
	Embed       *WidgetEmbed    `json:"embed,omitempty"`
	Template    *WidgetTemplate `json:"template,omitempty"`
	Hosting     string          `json:"hosting,omitempty"` // hearth | app (for source="page"); builtin only for a page an official app ships
	HTML        string          `json:"html,omitempty"`    // inline HTML (implies hosting="hearth")
	StaticPath  string          `json:"static_path,omitempty"`
	Entry       string          `json:"entry,omitempty"`
	PlaceSize   uikit.Size      `json:"place_size,omitempty"`   // optional: place/resize app in layout in the same call
	PlaceLayout LayoutID        `json:"place_layout,omitempty"` // optional: defaults to active desktop flow
	AsPreview   bool            `json:"as_preview,omitempty"`   // optional: point app.preview_url at /w/<app_id>/<name> (requires source=page, hosting=hearth)
}

// UpsertWidget registers or updates one widget declaration on any existing app
// (including link and discovered services). When source="page" carries inline
// HTML or static_path, Hearth installs and hosts it under <DataDir>/widgets/.
func (s *UIService) UpsertWidget(ctx context.Context, a Actor, appID string, req WidgetUpsertRequest, dryRun bool) (WriteResult[HomeApp], error) {
	var zero WriteResult[HomeApp]
	if err := a.validate(); err != nil {
		return zero, err
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Source = strings.TrimSpace(req.Source)
	if req.Source == "" {
		switch {
		case req.Embed != nil:
			req.Source = WidgetSourceEmbed
		case req.Template != nil:
			req.Source = WidgetSourceTemplate
		default:
			req.Source = WidgetSourcePage
		}
	}
	if req.PlaceSize != "" && !req.PlaceSize.Valid() {
		return zero, herr.New("invalid_size", fmt.Sprintf("place_size %q is invalid", req.PlaceSize), "use one of icon, s, m, l, xl")
	}
	// A page for the preview alone is registered without sizes (as_preview).
	// It is kept, not refused: the product lets an agent host a preview page
	// that no card shows, and the checks below allow an empty list for a
	// Hearth-hosted page only. It goes into the store as an empty list, never
	// as the null a missing list would become — the CLI sends none, the MCP
	// tool and REST an empty one, and all three end up here.
	if req.Sizes == nil {
		req.Sizes = []uikit.Size{}
	}

	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return zero, err
	}
	kind := appKind(app)
	existing := parseWidgets(app.Widgets)
	var prev *WidgetDecl
	for i := range existing {
		if existing[i].Name == req.Name {
			p := existing[i]
			prev = &p
			break
		}
	}

	decl := WidgetDecl{
		Name:    req.Name,
		Source:  req.Source,
		Sizes:   req.Sizes,
		Refresh: req.Refresh,
	}
	var hostedInstall *hostedWidgetInstall
	// The widget changed its embed url under crops it had; they are not kept.
	var cropsDropped bool

	switch req.Source {
	case WidgetSourceEmbed:
		emb := WidgetEmbed{}
		if req.Embed != nil {
			emb = *req.Embed
		}
		emb.URL = strings.TrimSpace(emb.URL)
		emb.RemoteURL = strings.TrimSpace(emb.RemoteURL)
		if emb.URL == "" {
			emb.URL = fallbackEmbedURL(app)
		}
		if emb.URL == "" {
			return zero, herr.New("invalid_widget", "embed widget requires embed.url", "pass embed.url pointing to the target http(s) page")
		}
		if !(app.Kind == "builtin" && isBuiltinOwnPage(emb.URL, app.ID)) {
			if err := s.rejectSelfEmbed(ctx, emb.URL); err != nil {
				return zero, err
			}
		}
		if emb.RemoteURL != "" && !(app.Kind == "builtin" && isBuiltinOwnPage(emb.RemoteURL, app.ID)) {
			if err := s.rejectSelfEmbed(ctx, emb.RemoteURL); err != nil {
				return zero, err
			}
		}
		// The crops the user drew for this url stay when sizes or refresh are
		// updated; a changed url leaves them behind.
		var prevEmbed *WidgetEmbed
		if prev != nil {
			prevEmbed = prev.Embed
		}
		emb, cropsDropped = carryCrops(emb, prevEmbed)
		decl.Embed = &emb

	case WidgetSourceTemplate:
		if req.Template == nil {
			return zero, herr.New("invalid_widget", "template widget requires template.kind", "pass template.kind: metric, list or status")
		}
		tpl := *req.Template
		tpl.Kind = strings.TrimSpace(tpl.Kind)
		tpl.DataURL = strings.TrimSpace(tpl.DataURL)
		decl.Template = &tpl

	case WidgetSourcePage:
		hosting := strings.TrimSpace(req.Hosting)
		if req.HTML != "" || req.StaticPath != "" {
			if hosting != "" && hosting != WidgetHostingHearth {
				return zero, herr.New("invalid_widget", "html/static_path cannot be combined with hosting=app", "omit hosting or use hosting=hearth")
			}
			hosting = WidgetHostingHearth
		}
		if hosting == "" {
			if prev != nil && prev.EffectiveSource() == WidgetSourcePage {
				hosting = prev.EffectiveHosting()
			} else if kind == "service" || kind == "static" {
				hosting = WidgetHostingApp
			} else {
				hosting = WidgetHostingHearth
			}
		}
		switch hosting {
		case WidgetHostingApp:
			decl.Page = &WidgetPage{Hosting: WidgetHostingApp}
		case WidgetHostingHearth:
			if req.HTML != "" && req.StaticPath != "" {
				return zero, herr.New("invalid_widget", "pass either html or static_path, not both", "use html for a single self-contained file or static_path for a directory/.html/.zip")
			}
			if req.HTML == "" && req.StaticPath == "" {
				// Allow updating sizes/refresh without re-uploading when a hosted version already exists.
				if prev != nil && prev.EffectiveSource() == WidgetSourcePage && prev.Page != nil && prev.Page.Hosting == WidgetHostingHearth && prev.Page.Version > 0 {
					p := *prev.Page
					decl.Page = &p
				} else {
					return zero, herr.New("invalid_widget", "hearth-hosted page widget requires html or static_path",
						"pass inline html or an absolute static_path to host the widget page in Hearth")
				}
			} else {
				if s.d.DataDir == "" {
					return zero, herr.New("store_error", "data directory not configured", "run hearth with --data-dir to host widget files")
				}
				if req.StaticPath != "" && !filepath.IsAbs(req.StaticPath) {
					return zero, herr.New("static_path_invalid", "static_path must be absolute", "pass an absolute path to a directory, .html file or .zip")
				}
				rows, err := s.d.Store.Reads().WidgetVersions(ctx, appID, req.Name)
				if err != nil {
					return zero, storeErr(err, "failed to read widget versions")
				}
				nextVer := 1
				if len(rows) > 0 {
					nextVer = rows[0].Version + 1
				}
				if prev != nil && prev.Page != nil && prev.Page.Version >= nextVer {
					nextVer = prev.Page.Version + 1
				}
				decl.Page = &WidgetPage{Hosting: WidgetHostingHearth, Version: nextVer, Entry: req.Entry}
				if decl.Page.Entry == "" {
					decl.Page.Entry = "index.html"
				}
				hostedInstall = &hostedWidgetInstall{
					version:    nextVer,
					html:       req.HTML,
					staticPath: req.StaticPath,
					entry:      req.Entry,
				}
			}
		case WidgetHostingBuiltin:
			// A page that ships with Hearth: there is nothing to upload. What
			// is asked for has to be the page as shipped, which the checks
			// below see to.
			decl.Page = &WidgetPage{Hosting: WidgetHostingBuiltin}
		default:
			return zero, herr.New("invalid_widget", fmt.Sprintf("unknown page hosting %q", hosting), "use hosting hearth or app")
		}
		if req.AsPreview && hosting != WidgetHostingHearth {
			return zero, herr.New("invalid_widget", "as_preview requires hosting=hearth", "pass html or static_path with as_preview=true")
		}

	default:
		return zero, herr.New("invalid_widget", fmt.Sprintf("unknown widget source %q", req.Source), widgetHint)
	}
	if req.AsPreview && req.Source != WidgetSourcePage {
		return zero, herr.New("invalid_widget", "as_preview only applies to source=page", "use source=page with html or static_path and as_preview=true")
	}

	// Merge and validate before touching disk so invalid inputs leave nothing behind.
	merged := mergeWidgetDecl(existing, decl)
	if err := checkBuiltinWidgets(appID, merged); err != nil {
		return zero, err
	}
	if err := validateWidgets(kind, merged); err != nil {
		return zero, err
	}

	// A page Hearth is about to host is checked where its files are, before
	// anything is installed, so that a dry run says what the write would.
	// What it finds is a warning, never a refusal.
	var lint *lintRun
	var lintJSON string
	if hostedInstall != nil {
		isPreview := req.AsPreview || len(decl.Sizes) == 0
		lint = s.lintPage(ctx, pageFilesOf(req.StaticPath, req.HTML), appID, req.Name, decl.Page.Entry, hostedInstall.version, decl.Sizes, isPreview, app.PreviewOrientation)
		if lint != nil {
			if b, err := json.Marshal(lint.record); err == nil {
				lintJSON = string(b)
			}
		}
	}

	var vrow *store.WidgetVersionRow
	var installedDir string
	if hostedInstall != nil {
		if dryRun {
			// A dry run installs the page as the write would, only under a
			// directory of its own that goes away afterwards: what would stop
			// the write stops the dry run the same way — a package too
			// large or with too many files, a broken archive, no entry file.
			if err := s.dryInstallWidget(appID, req.Name, hostedInstall); err != nil {
				return zero, err
			}
		} else {
			ins, dir, err := s.installHostedWidget(appID, req.Name, hostedInstall)
			if err != nil {
				return zero, err
			}
			installedDir = dir
			decl.Page.Entry = ins.Entry
			merged = mergeWidgetDecl(existing, decl)
			r := store.WidgetVersionRow{
				AppID: appID, WidgetName: req.Name, Version: hostedInstall.version,
				Entry: ins.Entry, Files: ins.Files, Bytes: ins.Bytes, CreatedAt: s.d.Now().UnixMilli(),
			}
			vrow = &r
		}
	}

	var (
		nextDef  IconDef
		nextMeta store.AppMeta
		changeID string
		noChange bool
		plan     *WritePlan
	)
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		curApp, err := getApp(ctx, tx.Reads, appID)
		if err != nil {
			return err
		}
		rawDef, err := tx.AppIconDef(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read icon definition")
		}
		nextDef, err = parseIconDef(rawDef)
		if err != nil {
			return err
		}
		cur, err := tx.AppMeta(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read app meta")
		}
		mergedTx := mergeWidgetDecl(parseWidgets(cur.Widgets), decl)
		if err := checkBuiltinWidgets(appID, mergedTx); err != nil {
			return err
		}
		if err := validateWidgets(appKind(curApp), mergedTx); err != nil {
			return err
		}
		nextMeta = cur
		b, _ := json.Marshal(mergedTx)
		nextMeta.Widgets = string(b)
		if req.AsPreview {
			nextMeta.PreviewURL = "/w/" + appID + "/" + req.Name
		}

		loc := resolveLocale(ctx, tx.Reads)
		before, after := appSnapOf(cur), appSnapOf(nextMeta)
		before.Icon, after.Icon = nextDef, nextDef
		summary := i18n.T(loc, "widget.summary.upsert", cur.Name, decl.Name, decl.Source)
		changeID, noChange, plan, err = s.commit(ctx, tx, a, dryRun, change{
			kind: "app", target: "app:" + appID, summary: summary,
			before: snap(before), after: snap(after),
		}, func() error {
			if vrow != nil {
				if err := tx.AddWidgetVersion(ctx, *vrow); err != nil {
					return storeErr(err, "failed to record widget version")
				}
			}
			if err := tx.PutAppMeta(ctx, appID, nextMeta, s.d.Now().Unix()); err != nil {
				return storeErr(err, "failed to save widget declaration")
			}
			// The lint of the page installed with this write is kept for the
			// settings page, with the write and not before it.
			if lintJSON != "" {
				if err := tx.PutSetting(ctx, lintSettingKey(appID, req.Name), lintJSON); err != nil {
					return storeErr(err, "failed to keep the widget page's lint")
				}
			}
			return nil
		})
		return err
	})
	if err != nil {
		if installedDir != "" {
			_ = os.RemoveAll(installedDir)
		}
		return zero, wrapTx(err)
	}

	if vrow != nil {
		s.pruneWidgetVersions(ctx, appID, req.Name)
	}

	loc := s.locale(ctx)
	var warns []string
	if noChange {
		warns = append(warns, i18n.T(loc, "ui.noChange"))
	}
	if cropsDropped {
		warns = append(warns, i18n.T(loc, "widget.warn.embedUrlChanged"))
	}
	if lint != nil {
		warns = append(warns, lint.lines...)
	}

	// Optional one-step placement so agent can register + place in a single tool call.
	if req.PlaceSize != "" {
		lid := req.PlaceLayout
		if lid == "" {
			params, perr := s.themeParams(ctx, s.d.Store.Reads())
			if perr == nil && params.Flow == "vertical" {
				lid = LayoutDesktopVertical
			} else {
				lid = LayoutDesktopHorizontal
			}
		}
		lres, lerr := s.LayoutOp(ctx, a, lid, LayoutOp{Op: "place", AppID: appID, Size: req.PlaceSize}, dryRun)
		if lerr != nil {
			return zero, lerr
		}
		warns = append(warns, reframePlaceWarnings(lres.Warnings, decl, req.PlaceSize, loc)...)
	}

	h, err := s.HomeApp(ctx, appID)
	if err != nil {
		return zero, err
	}
	if dryRun {
		// The app as the write would leave it: the declarations, and the
		// preview address as_preview points at the page.
		app.Widgets, app.PreviewURL = nextMeta.Widgets, nextMeta.PreviewURL
		if h, err = s.homeApp(ctx, app, nextDef); err != nil {
			return zero, err
		}
	}
	res := withPlan(newResult(dryRun, changeID, warns, h), plan)
	if decl.Source == WidgetSourcePage || decl.Source == WidgetSourceTemplate {
		q := "device=desktop&mode=light"
		if len(decl.Sizes) > 0 {
			q = "size=" + string(decl.Sizes[0]) + "&" + q
		}
		res.PreviewURL = s.d.notifyBase(ctx) + "/w/" + appID + "/" + decl.Name + "?" + q
	}
	return res, nil
}

// placeSizeUnchangedWarning is what a --place-size that moves nothing says.
// The layout op's generic「没有变化，未记录变更」would contradict the same
// answer's applied status and change_id: the widget write above them was
// recorded.
const placeSizeUnchangedWarning = "主屏位置未变化"

// reframePlaceWarnings adjusts the layout op's warnings to the write's after
// state. The op judges the store, which on a dry run does not hold this very
// write: when the write registers the placed size, the enlarged-icon hint is
// stale and drops. The generic no-change note names only the position, which
// is all a place op decided.
func reframePlaceWarnings(warnings []string, decl WidgetDecl, place uikit.Size, loc ...i18n.Locale) []string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	noChg := i18n.T(l, "ui.noChange")
	fallbackTxt := sizeWarningText(place, l)
	out := make([]string, 0, len(warnings))
	for _, w := range warnings {
		switch {
		case w == noChg:
			out = append(out, i18n.T(l, "layout.warn.placeUnchanged"))
		case w == fallbackTxt && declaresSize(decl.Sizes, place):
		default:
			out = append(out, w)
		}
	}
	return out
}

// RemoveWidget deletes one named widget declaration from an app (revertible).
func (s *UIService) RemoveWidget(ctx context.Context, a Actor, appID, name string, dryRun bool) (WriteResult[HomeApp], error) {
	var zero WriteResult[HomeApp]
	if err := a.validate(); err != nil {
		return zero, err
	}
	var (
		nextDef  IconDef
		nextMeta store.AppMeta
		changeID string
		noChange bool
		plan     *WritePlan
	)
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		if _, err := getApp(ctx, tx.Reads, appID); err != nil {
			return err
		}
		rawDef, err := tx.AppIconDef(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read icon definition")
		}
		nextDef, err = parseIconDef(rawDef)
		if err != nil {
			return err
		}
		cur, err := tx.AppMeta(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read app meta")
		}
		ws := parseWidgets(cur.Widgets)
		kept := make([]WidgetDecl, 0, len(ws))
		found := false
		for _, w := range ws {
			if w.Name == name {
				found = true
				continue
			}
			kept = append(kept, w)
		}
		if !found {
			return widgetNotFound(appID, name)
		}
		// A size page the binary ships is part of its official app.
		if err := checkBuiltinWidgets(appID, kept); err != nil {
			return err
		}
		nextMeta = cur
		b, _ := json.Marshal(kept)
		nextMeta.Widgets = string(b)
		before, after := appSnapOf(cur), appSnapOf(nextMeta)
		before.Icon, after.Icon = nextDef, nextDef
		loc := resolveLocale(ctx, tx.Reads)
		changeID, noChange, plan, err = s.commit(ctx, tx, a, dryRun, change{
			kind: "app", target: "app:" + appID, summary: i18n.T(loc, "widget.summary.remove", cur.Name, name),
			before: snap(before), after: snap(after),
		}, func() error {
			return tx.PutAppMeta(ctx, appID, nextMeta, s.d.Now().Unix())
		})
		return err
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	h, err := s.HomeApp(ctx, appID)
	if err != nil {
		return zero, err
	}
	var warns []string
	if noChange {
		warns = append(warns, i18n.T(s.locale(ctx), "ui.noChange"))
	}
	return withPlan(newResult(dryRun, changeID, warns, h), plan), nil
}

type hostedWidgetInstall struct {
	version    int
	html       string
	staticPath string
	entry      string
}

func (s *UIService) installHostedWidget(appID, name string, h *hostedWidgetInstall) (static.Installed, string, error) {
	return installHostedWidgetAt(filepath.Join(s.d.DataDir, "widgets"), appID, name, h)
}

// dryInstallWidget installs a page the way a write would, under a directory
// of its own that is removed afterwards, and says what the write would have
// said: nothing left behind, on success or failure.
func (s *UIService) dryInstallWidget(appID, name string, h *hostedWidgetInstall) error {
	root, err := os.MkdirTemp("", "hearth-widget-dry-run-")
	if err != nil {
		return herr.Wrap(err, "store_error", "failed to prepare a directory for the dry run", "")
	}
	defer func() { _ = os.RemoveAll(root) }()
	_, _, err = installHostedWidgetAt(root, appID, name, h)
	return err
}

// installHostedWidgetAt installs a page's files under <root>/<app id>/<name>/<version>.
func installHostedWidgetAt(root, appID, name string, h *hostedWidgetInstall) (static.Installed, string, error) {
	base := filepath.Join(root, appID, name)
	tmp := filepath.Join(base, ".tmp-"+randSuffix(8))
	srcPath := h.staticPath
	var tempHTML string
	if h.html != "" {
		if int64(len(h.html)) > widgetLimits.MaxFileBytes {
			return static.Installed{}, "", herr.New("static_too_large",
				fmt.Sprintf("widget html is %d bytes, over the %d byte limit", len(h.html), widgetLimits.MaxFileBytes),
				"keep a single widget page under 256 KiB")
		}
		if err := os.MkdirAll(base, 0o755); err != nil {
			return static.Installed{}, "", herr.Wrap(err, "store_error", "failed to prepare widget directory", "")
		}
		tempHTML = filepath.Join(base, ".src-"+randSuffix(8)+".html")
		if err := os.WriteFile(tempHTML, []byte(h.html), 0o644); err != nil {
			return static.Installed{}, "", herr.Wrap(err, "store_error", "failed to stage widget html", "")
		}
		defer func() { _ = os.Remove(tempHTML) }()
		srcPath = tempHTML
	}
	ins, err := static.Install(srcPath, tmp, h.entry, widgetLimits)
	if err != nil {
		return static.Installed{}, "", err
	}
	vdir := filepath.Join(base, strconv.Itoa(h.version))
	if err := os.Rename(tmp, vdir); err != nil {
		_ = os.RemoveAll(tmp)
		return static.Installed{}, "", herr.Wrap(err, "store_error", "failed to move hosted widget files into place", "")
	}
	return ins, vdir, nil
}

func (s *UIService) pruneWidgetVersions(ctx context.Context, appID, name string) {
	rows, err := s.d.Store.Reads().WidgetVersions(ctx, appID, name)
	if err != nil {
		slog.Warn("widgets: cannot list versions for pruning", "app", appID, "widget", name, "err", err.Error())
		return
	}
	base := filepath.Join(s.d.DataDir, "widgets", appID, name)
	for _, r := range rows[min(3, len(rows)):] {
		if err := s.d.Store.DeleteWidgetVersion(ctx, appID, name, r.Version); err != nil {
			slog.Warn("widgets: cannot delete old version row", "app", appID, "widget", name, "version", r.Version, "err", err.Error())
			continue
		}
		_ = os.RemoveAll(filepath.Join(base, strconv.Itoa(r.Version)))
	}
}

func mergeWidgetDecl(existing []WidgetDecl, decl WidgetDecl) []WidgetDecl {
	out := make([]WidgetDecl, 0, len(existing)+1)
	replaced := false
	for _, w := range existing {
		if w.Name == decl.Name {
			out = append(out, decl)
			replaced = true
			continue
		}
		out = append(out, w)
	}
	if !replaced {
		out = append(out, decl)
	}
	return out
}

func fallbackEmbedURL(a App) string {
	for _, u := range []string{a.URL, a.RemoteURL, a.LocalURL} {
		if strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
	}
	return ""
}

// rejectSelfEmbed prevents embedding Hearth's own HTTP listener into an embed
// iframe (which would create recursive nesting or same-origin exposure). It is
// the port that identifies Hearth, on any address that names this machine: its
// loopback, one of its network cards or its own name, and the unspecified
// address a browser reads as "this machine" too. A page on another port of
// this machine is another service, an app's access port included.
func (s *UIService) rejectSelfEmbed(ctx context.Context, rawURL string) error {
	selfPort := selfPortOf(s.d.selfListen(ctx))
	if selfPort <= 0 {
		return nil
	}
	t, ok := parseTargetURL(rawURL)
	if !ok || t.port != selfPort {
		return nil
	}
	if ip := net.ParseIP(t.host); ip != nil && ip.IsUnspecified() {
		return selfEmbedError(rawURL, selfPort)
	}
	if s.d.isLocalHost(t.host) {
		return selfEmbedError(rawURL, selfPort)
	}
	return nil
}

func selfEmbedError(rawURL string, port int) error {
	return herr.New("embed_self_forbidden",
		fmt.Sprintf("embed url %s points to Hearth itself (port %d)", rawURL, port),
		"point embed.url at the target app's own page, not Hearth")
}
