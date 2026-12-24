package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/static"
	"github.com/jcstrong/hearth/internal/store"
)

// marshalDecls encodes an optional declaration slice; nil stays "" so the
// stored value normalizes to '[]'.
func marshalDecls[T any](xs []T) string {
	if xs == nil {
		return ""
	}
	b, err := json.Marshal(xs)
	if err != nil {
		panic("service: declarations are not JSON-encodable: " + err.Error())
	}
	return string(b)
}

const (
	staticHostNote  = "静态页面由 hearth serve 托管；serve 没有运行时页面打不开"
	staticPortsHint = "delete unused static apps (hearth app delete <id>)"
)

// publishStatic implements Publish for req.StaticPath != "":
// the source is installed under <DataDir>/static/<id>/<version> and served by
// the StaticManager on a Hearth-chosen loopback port.
func (s *AppService) publishStatic(ctx context.Context, req PublishRequest) (*PublishResult, error) {
	if !filepath.IsAbs(req.StaticPath) {
		return nil, herr.New("static_path_invalid", "static path must be absolute",
			"pass an absolute path; the CLI resolves relative paths for you")
	}
	if req.Port != 0 {
		return nil, herr.New("invalid_argument", "port is chosen by Hearth for static apps",
			"port is chosen by Hearth for static apps; omit --port")
	}
	if s.d.DataDir == "" {
		return nil, herr.New("store_error", "data directory not configured",
			"run hearth serve with --data-dir; static files live under <data dir>/static")
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, herr.New("invalid_argument", "name is required", "pass --name, e.g. --name 家庭日报")
	}
	if err := s.checkRemotePort(req.RemotePort); err != nil {
		return nil, err
	}
	// The code directory is stored as an absolute path, as Publish stores it.
	workdir, err := normalizeWorkdir(req.Workdir)
	if err != nil {
		return nil, err
	}
	req.Workdir = workdir
	if req.ID != "" && !idRe.MatchString(req.ID) {
		return nil, herr.New("invalid_argument", "id must match [a-z0-9][a-z0-9-]*",
			"pass --id with lowercase letters, digits and dashes")
	}
	if req.Owner == "" {
		req.Owner = "unknown"
	}
	if req.Source == "" {
		req.Source = "cli"
	}
	note, err := validateNotifyNote(req.NotifyNote)
	if err != nil {
		return nil, err
	}
	req.NotifyNote = note
	unit, err := validateServiceUnit(req.ServiceUnit)
	if err != nil {
		return nil, err
	}
	req.ServiceUnit = unit
	if err := validateWidgets("static", req.Widgets); err != nil {
		return nil, err
	}
	sanitizedIntegrations, toPut, err := sanitizePublishIntegrations(req.Integrations)
	if err != nil {
		return nil, err
	}
	// An explicit id may hit a live app: the same static app gets a new
	// version, anything else is refused.
	if req.ID != "" {
		a, err := s.d.Store.GetApp(ctx, req.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, storeErr(err, "failed to read app")
		}
		if err == nil {
			if appKind(a) == "static" {
				return s.republishStatic(ctx, req, a)
			}
			return nil, alreadyExists(req.ID)
		}
	}
	port, err := s.pickStaticPort(ctx)
	if err != nil {
		return nil, err
	}
	id := req.ID
	if id == "" {
		id = slugify(req.Name)
	}
	if id == "" {
		id = "app-" + strconv.Itoa(port) // D12
	}
	taken, err := s.d.Store.Reads().AppIDTaken(ctx, id)
	if err != nil {
		return nil, storeErr(err, "failed to check the app id")
	}
	if taken {
		if _, err := s.d.Store.GetApp(ctx, id); err == nil {
			return nil, alreadyExists(id)
		}
		// A tombstone: drop the old files so the version directories start
		// clean (D6). Dry runs write nothing, so the removal waits.
		if !req.DryRun {
			if err := os.RemoveAll(filepath.Join(s.d.DataDir, "static", id)); err != nil {
				return nil, herr.Wrap(err, "store_error", "failed to remove the old static directory", "")
			}
		}
	}

	now := s.d.Now()
	target := "http://127.0.0.1:" + strconv.Itoa(port)
	app := App{
		ID: id, HostID: "local", Name: req.Name, Icon: req.Icon, Description: req.Description,
		Kind: "static", LocalURL: target + "/", Port: port, StaticVersion: 1, Workdir: req.Workdir,
		Owner: req.Owner, Source: req.Source, Status: "active", Managed: true, NotifyKey: s.d.NewKey(),
		Widgets: marshalDecls(req.Widgets), Integrations: marshalDecls(sanitizedIntegrations),
		NotifyNote: req.NotifyNote, ServiceUnit: req.ServiceUnit, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}
	res := &PublishResult{DryRun: req.DryRun}
	if w := workdirWarning(app.Workdir); w != "" {
		res.Notes = append(res.Notes, w)
	}

	// Tailnet and LAN as for any publish: the entry when Tailscale can be
	// used (minus the local port check, the StaticManager owns the listening
	// side), and always an access port.
	servePort := port
	var exp *store.Exposure
	if req.NoExpose {
		res.Notes = append(res.Notes, "registered without tailnet exposure (--no-expose)")
	} else {
		var notes []string
		exp, res.Plan, notes = s.tailnetForPublish(ctx, app.ID, servePort, req.RemotePort, target, req.DryRun, now.Unix())
		res.Notes = append(res.Notes, notes...)
		if exp != nil {
			app.RemoteURL = exp.URL
		}
	}
	lanPort, lanURL, err := s.lanForNewApp(ctx, app.ID, target, now.Unix())
	if err != nil {
		return nil, err
	}
	res.LanPort, res.LanURL = lanPort, lanURL

	if req.DryRun {
		loc := resolveLocale(ctx, s.d.Store.Reads())
		res.App = app
		res.Exposure = exp // planned, not written
		res.App.NotifyKey = ""
		res.Notes = append(res.Notes, i18n.T(loc, "static.note.host"), i18n.T(loc, "static.note.v1"))
		return res, nil
	}

	// Install into .tmp-<rand>, then flip it into place as version 1.
	base := filepath.Join(s.d.DataDir, "static", id)
	tmp := filepath.Join(base, ".tmp-"+randSuffix(8))
	ins, err := static.Install(req.StaticPath, tmp, req.Entry, static.Limits{})
	if err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, filepath.Join(base, "1")); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, herr.Wrap(err, "store_error", "failed to move the static files into place", "")
	}
	vrow := store.StaticVersionRow{
		AppID: id, Version: 1, Entry: ins.Entry, Files: ins.Files, Bytes: ins.Bytes, CreatedAt: now.UnixMilli(),
	}
	if err := s.d.Store.PublishStaticTx(ctx, app, vrow, exp, lanExposure(app.ID, lanPort, target, now.Unix())); err != nil {
		// roll back the files and the serve entry we just added
		_ = os.RemoveAll(base)
		s.undoServeEntry(ctx, exp)
		return nil, herr.Wrap(err, "store_error", "failed to save the app", "check that the data directory is writable")
	}
	if err := s.storePublishIntegrationSecrets(ctx, app.ID, toPut, now.Unix()); err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to save integration secret", "check that the data directory is writable")
	}

	res.App = app
	res.Exposure = exp
	res.NotifyKey = app.NotifyKey
	res.Notify = newNotifyHint(s.d.notifyBase(ctx))
	res.App.NotifyKey = ""
	loc := resolveLocale(ctx, s.d.Store.Reads())
	res.Notes = append(res.Notes,
		"notify_key is shown only once; store it in your app's environment",
		i18n.T(loc, "static.note.host"), i18n.T(loc, "static.note.v1"))
	return res, nil
}

func alreadyExists(id string) error {
	return herr.New("already_exists", "an app with id "+id+" already exists",
		"pick another --id, or `hearth app unpublish "+id+"` first")
}

// pickStaticPort takes the lowest port of the static range that no live app
// holds and nothing currently listens on.
func (s *AppService) pickStaticPort(ctx context.Context) (int, error) {
	apps, err := s.d.Store.ListApps(ctx)
	if err != nil {
		return 0, storeErr(err, "failed to list apps")
	}
	held := make(map[int]bool, len(apps))
	for _, a := range apps {
		if a.Port != 0 {
			held[a.Port] = true
		}
	}
	for p := s.d.StaticPorts[0]; p <= s.d.StaticPorts[1]; p++ {
		if held[p] {
			continue
		}
		b, err := s.d.Prober.Probe(ctx, p)
		if err != nil {
			return 0, herr.Wrap(err, "probe_failed", "could not inspect local port", "")
		}
		if b == netprobe.NotListening {
			return p, nil
		}
	}
	return 0, herr.New("static_ports_exhausted",
		fmt.Sprintf("static ports %d–%d are all taken", s.d.StaticPorts[0], s.d.StaticPorts[1]),
		staticPortsHint)
}

// republishStatic installs a new version of an existing static app: same port,
// same notify key, serve untouched.
func (s *AppService) republishStatic(ctx context.Context, req PublishRequest, a App) (*PublishResult, error) {
	rows, err := s.d.Store.Reads().StaticVersions(ctx, a.ID)
	if err != nil {
		return nil, storeErr(err, "failed to read static versions")
	}
	cur := a.StaticVersion
	if len(rows) > 0 && rows[0].Version > cur {
		cur = rows[0].Version
	}
	v := cur + 1
	// A code directory given with the new version replaces the stored one,
	// like widgets and integrations; left out, the app keeps it.
	var workdir, serviceUnit *string
	if req.Workdir != "" {
		w, err := normalizeWorkdir(req.Workdir)
		if err != nil {
			return nil, err
		}
		workdir = &w
	}
	if req.ServiceUnit != "" {
		u, err := validateServiceUnit(req.ServiceUnit)
		if err != nil {
			return nil, err
		}
		serviceUnit = &u
	}
	res := &PublishResult{DryRun: req.DryRun, App: a}
	res.App.NotifyKey = ""
	if workdir != nil {
		res.App.Workdir = *workdir
		if w := workdirWarning(*workdir); w != "" {
			res.Notes = append(res.Notes, w)
		}
	}
	if serviceUnit != nil {
		res.App.ServiceUnit = *serviceUnit
	}
	if req.DryRun {
		loc := resolveLocale(ctx, s.d.Store.Reads())
		res.App.StaticVersion = v
		res.Notes = append(res.Notes, i18n.T(loc, "static.note.vN", v))
		return res, nil
	}
	base := filepath.Join(s.d.DataDir, "static", a.ID)
	tmp := filepath.Join(base, ".tmp-"+randSuffix(8))
	ins, err := static.Install(req.StaticPath, tmp, req.Entry, static.Limits{})
	if err != nil {
		return nil, err
	}
	vdir := filepath.Join(base, strconv.Itoa(v))
	if err := os.Rename(tmp, vdir); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, herr.Wrap(err, "store_error", "failed to move the static files into place", "")
	}
	now := s.d.Now()
	var widgets, integrations *string
	var toPut map[string]string
	if req.Widgets != nil {
		w := marshalDecls(req.Widgets)
		widgets = &w
	}
	if req.Integrations != nil {
		sanitized, putMap, err := sanitizePublishIntegrations(req.Integrations)
		if err != nil {
			return nil, err
		}
		toPut = putMap
		i := marshalDecls(sanitized)
		integrations = &i
	}
	vrow := store.StaticVersionRow{
		AppID: a.ID, Version: v, Entry: ins.Entry, Files: ins.Files, Bytes: ins.Bytes, CreatedAt: now.UnixMilli(),
	}
	if err := s.d.Store.AddStaticVersion(ctx, a.ID, vrow, widgets, integrations, workdir, serviceUnit, now.Unix()); err != nil {
		_ = os.RemoveAll(vdir)
		return nil, storeErr(err, "failed to save the static version")
	}
	if err := s.storePublishIntegrationSecrets(ctx, a.ID, toPut, now.Unix()); err != nil {
		return nil, storeErr(err, "failed to save integration secret")
	}
	res.App.StaticVersion = v
	// Keep the newest 3 versions; older directories and rows go away.
	if rows, err := s.d.Store.Reads().StaticVersions(ctx, a.ID); err != nil {
		slog.Warn("static: cannot list versions for pruning", "app", a.ID, "err", err.Error())
	} else {
		for _, r := range rows[min(3, len(rows)):] {
			if err := s.d.Store.DeleteStaticVersion(ctx, a.ID, r.Version); err != nil {
				slog.Warn("static: cannot delete an old version row", "app", a.ID, "version", r.Version, "err", err.Error())
				continue
			}
			_ = os.RemoveAll(filepath.Join(base, strconv.Itoa(r.Version)))
		}
	}
	loc := resolveLocale(ctx, s.d.Store.Reads())
	res.Notes = append(res.Notes, i18n.T(loc, "static.note.vN", v))
	return res, nil
}

// StaticSites lists what the static Manager should serve: every live static
// app at the directory of its current version (M4 批次计划 §3.4.5; S7 wires
// NewManager(svc.Apps.StaticSites, logger).Run(ctx, kick, 5*time.Second)).
func (s *AppService) StaticSites(ctx context.Context) ([]static.Site, error) {
	out := []static.Site{}
	if s.d.DataDir == "" {
		return out, nil
	}
	apps, err := s.d.Store.ListApps(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to list apps")
	}
	for _, a := range apps {
		if appKind(a) != "static" || a.StaticVersion <= 0 || a.Port <= 0 {
			continue
		}
		rows, err := s.d.Store.Reads().StaticVersions(ctx, a.ID)
		if err != nil {
			return nil, storeErr(err, "failed to read static versions")
		}
		entry := ""
		for _, r := range rows {
			if r.Version == a.StaticVersion {
				entry = r.Entry
				break
			}
		}
		if entry == "" {
			continue
		}
		out = append(out, static.Site{
			AppID: a.ID, Port: a.Port,
			Dir:   filepath.Join(s.d.DataDir, "static", a.ID, strconv.Itoa(a.StaticVersion)),
			Entry: entry,
		})
	}
	return out, nil
}
