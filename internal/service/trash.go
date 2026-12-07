package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
)

// DeletedApp is an app under「添加应用 › 已删除」: the app in the home-screen
// shape, as the delete left it, and when that was (ms).
type DeletedApp struct {
	HomeApp
	DeletedAt int64 `json:"deleted_at"`
}

// DeletedApps lists the deleted apps, the most recently deleted first. An
// app's access port went with the delete, so none has one here.
func (s *UIService) DeletedApps(ctx context.Context) ([]DeletedApp, error) {
	return s.deletedApps(ctx, "")
}

// DeletedApp is one entry of「已删除」.
func (s *UIService) DeletedApp(ctx context.Context, id string) (DeletedApp, error) {
	out, err := s.deletedApps(ctx, id)
	if err != nil {
		return DeletedApp{}, err
	}
	return out[0], nil
}

func (s *UIService) deletedApps(ctx context.Context, only string) ([]DeletedApp, error) {
	r := s.d.Store.Reads()
	rows := []store.DeletedApp{}
	if only == "" {
		ds, err := r.ListDeletedApps(ctx)
		if err != nil {
			return nil, storeErr(err, "failed to list the deleted apps")
		}
		rows = ds
	} else {
		d, err := r.GetDeletedApp(ctx, only)
		if errors.Is(err, store.ErrNotFound) {
			return nil, appNotFound(only)
		}
		if err != nil {
			return nil, storeErr(err, "failed to read app")
		}
		rows = append(rows, d)
	}
	out := make([]DeletedApp, 0, len(rows))
	for _, d := range rows {
		// One entry that cannot be drawn does not take the others with it.
		def, err := parseIconDef(d.IconDef)
		if err != nil {
			slog.Warn("deleted app: the stored icon definition is corrupted, drawn without it", "app", d.ID, "err", err.Error())
		}
		h, err := s.homeAppWith(ctx, d.App, def, map[string]int{})
		if err != nil {
			slog.Warn("deleted app: not listed, its icon could not be resolved", "app", d.ID, "err", err.Error())
			continue
		}
		out = append(out, DeletedApp{HomeApp: h, DeletedAt: d.DeletedAt * 1000})
	}
	return out, nil
}

// Restore brings an app back from「已删除」and returns it live.
func (s *AppService) Restore(ctx context.Context, id string) (App, error) {
	return restoreApp(ctx, s.d, id)
}

// restoreApp brings a deleted app back. The access port the delete took away
// is created again. No tailscale serve entry is written here: a link keeps
// the record of its entry, which outlived the delete, and a published app
// forgets the address of the entry the delete took away, so the remote
// reconcile gives it a new one as after a publish. The widget pages Hearth
// hosted for the app went with the delete, so their declarations are not
// brought back; embeds and templates are.
func restoreApp(ctx context.Context, d Deps, id string) (App, error) {
	r := d.Store.Reads()
	tomb, err := r.GetDeletedApp(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return App{}, appNotFound(id)
	}
	if err != nil {
		return App{}, storeErr(err, "failed to read app")
	}
	app := tomb.App
	widgets, err := restorableWidgets(app.ID, app.Widgets)
	if err != nil {
		return App{}, err
	}
	served, err := r.HadServeEntry(ctx, id)
	if err != nil {
		return App{}, storeErr(err, "failed to read the tailnet entries")
	}
	link := appKind(app) == "link" || appKind(app) == "builtin"
	now := d.Now().Unix()
	err = d.Store.WithTx(ctx, func(tx *store.Tx) error {
		if err := tx.RestoreApp(ctx, id, widgets, served && !link, link, now); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return appNotFound(id)
			}
			return storeErr(err, "failed to restore app")
		}
		return d.giveAccessPort(ctx, tx, id, app, now)
	})
	if err != nil {
		return App{}, err
	}
	return getApp(ctx, r, id)
}

// restorableWidgets is the widget list a restored app keeps, "" when the
// stored one stands: what it had minus the pages Hearth hosted for it, whose
// files went with the delete. Embeds, templates and pages the app serves
// itself are as they were. A list that cannot be read is left alone.
func restorableWidgets(appID, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	var decls []WidgetDecl
	if err := json.Unmarshal([]byte(raw), &decls); err != nil {
		slog.Warn("restore: the stored widgets are corrupted, left as they are", "app", appID, "err", err.Error())
		return "", nil
	}
	kept := make([]WidgetDecl, 0, len(decls))
	for _, w := range decls {
		if w.EffectiveSource() == WidgetSourcePage && w.EffectiveHosting() == WidgetHostingHearth {
			continue
		}
		kept = append(kept, w)
	}
	if len(kept) == len(decls) {
		return "", nil
	}
	return marshalDecls(kept), nil
}

// giveAccessPort gives an app the port phones reach its service through,
// as Adopt does; nothing for an app with nothing on this machine to forward
// to (official apps, links elsewhere).
func (d Deps) giveAccessPort(ctx context.Context, tx *store.Tx, appID string, app App, now int64) error {
	target := d.lanTarget(app)
	if target == "" {
		return nil
	}
	rows, err := tx.Reads.LiveLanProxies(ctx)
	if err != nil {
		return storeErr(err, "failed to read the access ports")
	}
	exp, err := d.newLanExposure(ctx, appID, target, now, rows)
	if err != nil {
		return err
	}
	if err := tx.InsertExposure(ctx, *exp); err != nil {
		return storeErr(err, "failed to save the access port")
	}
	return nil
}

// DeleteCandidate puts a candidate under「已删除」: the link app it would have
// become is stored deleted and linked to the candidate, so the service is
// not found under 发现 until the app is restored. No port is taken and
// nothing is exposed. A candidate that is a live app is left to Delete.
func (s *DiscoveryService) DeleteCandidate(ctx context.Context, a Actor, id string) (App, error) {
	if err := a.validate(); err != nil {
		return App{}, err
	}
	row, err := s.d.Store.Reads().GetCandidate(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return App{}, candidateNotFound(id)
	}
	if err != nil {
		return App{}, storeErr(err, "failed to read the candidate")
	}
	if row.Gone {
		return App{}, candidateNotFound(id)
	}
	if row.AppID != "" {
		if _, err := s.d.Store.GetApp(ctx, row.AppID); err == nil {
			return App{}, herr.New("candidate_adopted", "candidate "+id+" is already an app",
				`delete the app "`+row.AppID+`" instead`)
		}
		return App{}, herr.New("candidate_deleted", "candidate "+id+" is deleted",
			`restore the app "`+row.AppID+`" to find it again`)
	}
	now := s.d.Now().Unix()
	app := appFromCandidate(row, string(a), now)
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		aid, err := newAppID(ctx, tx.Reads, row.Name, "app-"+strconv.Itoa(row.Port))
		if err != nil {
			return err
		}
		app.ID = aid
		if err := tx.InsertApp(ctx, app); err != nil {
			return storeErr(err, "failed to save the app")
		}
		if err := saveCandidateIcon(ctx, tx, aid, row, now); err != nil {
			return err
		}
		if err := tx.SoftDeleteApp(ctx, aid, now); err != nil {
			return storeErr(err, "failed to delete app")
		}
		if err := tx.SetCandidateApp(ctx, id, aid); err != nil {
			return storeErr(err, "failed to link the candidate")
		}
		return nil
	})
	if err != nil {
		return App{}, err
	}
	return app, nil
}

// appFromCandidate is the link app a candidate becomes, adopted or deleted.
// The candidate row outlives the service only for a day; the app keeps what
// the service was so the source can still be shown.
func appFromCandidate(row store.CandidateRow, owner string, now int64) App {
	return App{
		HostID: "local", Name: row.Name, Kind: "link",
		URL: row.URL, LocalURL: row.LocalURL, RemoteURL: row.RemoteURL, Port: row.Port,
		AltURLs: append([]string(nil), row.AltURLs...),
		Owner:   owner, Source: "discovered", Status: "active",
		Container: row.Container, Image: row.Image, Process: row.Process, IconSlug: row.IconSlug,
		CreatedAt: now, UpdatedAt: now,
	}
}

// saveCandidateIcon makes the library icon of a fingerprinted service the
// app's icon. It runs while the app is still live: SetAppAppearance refuses
// a deleted one.
func saveCandidateIcon(ctx context.Context, tx *store.Tx, appID string, row store.CandidateRow, now int64) error {
	if row.IconSlug == "" {
		return nil
	}
	raw, _ := json.Marshal(IconDef{Src: "lib:" + row.IconSlug})
	if err := tx.SetAppAppearance(ctx, appID, row.Name, string(raw), now); err != nil {
		return storeErr(err, "failed to save the icon")
	}
	return nil
}
