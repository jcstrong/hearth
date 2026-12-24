package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Change is one entry of the change log as the entry points show it. The
// before / after snapshots stay internal.
type Change struct {
	ID         string `json:"id"`
	Actor      string `json:"actor"`
	Kind       string `json:"kind"` // layout | theme | palette | appearance | app | settings
	Target     string `json:"target"`
	Summary    string `json:"summary"`
	CreatedAt  int64  `json:"created_at"` // milliseconds
	RevertOf   string `json:"revert_of,omitempty"`
	RevertedBy string `json:"reverted_by,omitempty"`
}

// ChangeQuery filters the change list. Limit 0 means 50; the log holds at most
// 500 entries.
type ChangeQuery struct {
	Limit  int
	Target string
}

func publicChange(c store.ChangeRow) Change {
	return Change{ID: c.ID, Actor: c.Actor, Kind: c.Kind, Target: c.Target, Summary: c.Summary,
		CreatedAt: c.CreatedAt, RevertOf: c.RevertOf, RevertedBy: c.RevertedBy}
}

// Changes lists changes, newest first.
func (s *UIService) Changes(ctx context.Context, q ChangeQuery) ([]Change, error) {
	limit := q.Limit
	switch {
	case limit < 0:
		return nil, herr.New("invalid_limit", "limit must be positive", "pass a limit between 1 and 500")
	case limit == 0:
		limit = 50
	case limit > store.MaxChanges:
		limit = store.MaxChanges
	}
	rows, err := s.d.Store.Reads().ListChanges(ctx, limit, q.Target)
	if err != nil {
		return nil, storeErr(err, "failed to list changes")
	}
	out := make([]Change, 0, len(rows))
	for _, r := range rows {
		out = append(out, publicChange(r))
	}
	return out, nil
}

// Revert undoes a change by writing the target back to the change's "before"
// snapshot (batch plan §3.8). The revert is itself a change and can be reverted
// to redo. With later changes on the same target it needs cascade=true, which
// also undoes those.
func (s *UIService) Revert(ctx context.Context, a Actor, changeID string, cascade bool) (WriteResult[Change], error) {
	var zero WriteResult[Change]
	if err := a.validate(); err != nil {
		return zero, err
	}
	var res WriteResult[Change]
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		ch, err := tx.GetChange(ctx, changeID)
		if errors.Is(err, store.ErrNotFound) {
			return herr.New("change_not_found", "no change with id "+changeID, "run `hearth change list` to see change ids")
		}
		if err != nil {
			return storeErr(err, "failed to read the change")
		}
		if ch.RevertedBy != "" {
			return herr.New("already_reverted", fmt.Sprintf("change %s was already reverted by %s", ch.ID, ch.RevertedBy),
				fmt.Sprintf("revert change %s instead to redo", ch.RevertedBy))
		}
		later, err := tx.TargetChangesAfter(ctx, ch.Target, ch.Seq)
		if err != nil {
			return storeErr(err, "failed to read later changes")
		}
		if len(later) > 0 && !cascade {
			return herr.New("revert_conflict", fmt.Sprintf("%d later changes touch %s", len(later), ch.Target),
				fmt.Sprintf("%d later changes (latest: %s); pass cascade=true to undo them too", len(later), later[len(later)-1].Summary))
		}
		cur, err := s.currentSnapshot(ctx, tx, ch.Target)
		if err != nil {
			return err
		}
		// Undo this change and, on cascade, the later ones on the same target:
		// restore their before snapshots newest first, so fields only a newer
		// snapshot knows about (e.g. widgets under an M3 appearance snapshot)
		// also go back, while every shared field ends at this change's own
		// before. With full-shape snapshots (layout, theme, palette) this is
		// the same as restoring only ch.Before.
		for i := len(later) - 1; i >= 0; i-- {
			if err := s.restoreSnapshot(ctx, tx, a, ch.Target, later[i].Before); err != nil {
				return err
			}
		}
		if err := s.restoreSnapshot(ctx, tx, a, ch.Target, ch.Before); err != nil {
			return err
		}
		loc := resolveLocale(ctx, tx.Reads)
		summary := i18n.T(loc, "change.revert", ch.Summary)
		if len(later) > 0 {
			summary = i18n.T(loc, "change.revertCascade", ch.Summary, len(later))
		}
		newID, err := s.insertChange(ctx, tx, a, change{
			kind: ch.Kind, target: ch.Target, summary: summary, before: cur, after: ch.Before, revertOf: ch.ID,
		})
		if err != nil {
			return err
		}
		ids := []string{ch.ID}
		for _, l := range later {
			ids = append(ids, l.ID)
		}
		if err := tx.SetReverted(ctx, newID, ids...); err != nil {
			return storeErr(err, "failed to mark reverted changes")
		}
		// Reverting a revert restores the original, which is then revertible again.
		if ch.RevertOf != "" {
			orig, err := tx.GetChange(ctx, ch.RevertOf)
			if err == nil && orig.RevertedBy == ch.ID {
				if err := tx.ClearReverted(ctx, orig.ID); err != nil {
					return storeErr(err, "failed to reopen the original change")
				}
			}
		}
		row, err := tx.GetChange(ctx, newID)
		if err != nil {
			return storeErr(err, "failed to read the new change")
		}
		res = newResult(false, newID, nil, publicChange(row))
		return nil
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	return res, nil
}

func splitTarget(t string) (kind, id string) {
	kind, id, _ = strings.Cut(t, ":")
	return kind, id
}

func noSnapshot(target string) error {
	return herr.New("internal", "the change of "+target+" has no snapshot to restore", "report this issue")
}

// currentSnapshot is the target's present state, in the same shape the change
// log stores.
func (s *UIService) currentSnapshot(ctx context.Context, tx *store.Tx, target string) (*string, error) {
	kind, id := splitTarget(target)
	switch kind {
	case "layout":
		apps, err := tx.ListApps(ctx)
		if err != nil {
			return nil, storeErr(err, "failed to list apps")
		}
		cur, err := s.effective(ctx, tx.Reads, LayoutID(id), apps)
		if err != nil {
			return nil, err
		}
		return layoutSnapshot(cur.Items, cur.Hidden), nil
	case "theme":
		p, _, err := s.storedTheme(ctx, tx.Reads)
		if err != nil {
			return nil, err
		}
		return snap(p), nil
	case "palette":
		row, err := tx.GetPalette(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, storeErr(err, "failed to read palette")
		}
		p, err := paletteFromRow(row)
		if err != nil {
			return nil, err
		}
		return snap(p), nil
	case "app":
		m, err := tx.AppMeta(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, appNotFound(id)
		}
		if err != nil {
			return nil, storeErr(err, "failed to read app meta")
		}
		s := appSnapOf(m)
		raw, err := tx.AppIconDef(ctx, id)
		if err != nil {
			return nil, storeErr(err, "failed to read icon definition")
		}
		if s.Icon, err = parseIconDef(raw); err != nil {
			return nil, err
		}
		return snap(s), nil
	case "settings":
		s := settingsSnap{Locale: i18n.LocaleAuto}
		if v, ok, err := tx.Setting(ctx, settingDisplayName); err != nil {
			return nil, storeErr(err, "failed to read settings")
		} else if ok {
			s.DisplayName = v
		}
		if v, ok, err := tx.Setting(ctx, settingFavicon); err != nil {
			return nil, storeErr(err, "failed to read settings")
		} else if ok {
			s.Favicon = v
		}
		if v, ok, err := tx.Setting(ctx, settingLocale); err != nil {
			return nil, storeErr(err, "failed to read settings")
		} else if ok {
			if norm, valid := i18n.ValidSetting(v); valid {
				s.Locale = norm
			}
		}
		return snap(s), nil
	}
	return nil, herr.New("internal", "unknown change target "+target, "report this issue")
}

// restoreSnapshot writes a target back to a snapshot. Layouts, theme and
// appearance snapshots always exist; a palette snapshot of nil means "the
// palette did not exist", so restoring it deletes the palette.
func (s *UIService) restoreSnapshot(ctx context.Context, tx *store.Tx, a Actor, target string, before *string) error {
	kind, id := splitTarget(target)
	now := s.d.Now().UnixMilli()
	switch kind {
	case "layout":
		if before == nil {
			return noSnapshot(target)
		}
		if _, err := layoutInfoOf(LayoutID(id)); err != nil {
			return err
		}
		var ls layoutSnap
		if err := json.Unmarshal([]byte(*before), &ls); err != nil {
			return herr.Wrap(err, "internal", "the change snapshot is corrupted", "report this issue")
		}
		version := 0
		if row, err := tx.GetLayout(ctx, id); err == nil {
			version = row.Version
		} else if !errors.Is(err, store.ErrNotFound) {
			return storeErr(err, "failed to read layout")
		}
		items, _ := json.Marshal(nonNilItems(ls.Items))
		hidden, _ := json.Marshal(nonNilStrings(ls.Hidden))
		if err := tx.PutLayout(ctx, store.LayoutRow{ID: id, Version: version + 1, Items: string(items), Hidden: string(hidden), UpdatedBy: string(a), UpdatedAt: now}); err != nil {
			return storeErr(err, "failed to save the layout")
		}
		return nil

	case "theme":
		if before == nil {
			return noSnapshot(target)
		}
		var p uikit.ThemeParams
		if err := json.Unmarshal([]byte(*before), &p); err != nil {
			return herr.Wrap(err, "internal", "the change snapshot is corrupted", "report this issue")
		}
		set, _, err := s.customPalettes(ctx, tx.Reads)
		if err != nil {
			return err
		}
		if err := s.validateParams(p, set); err != nil {
			var he *herr.Error
			if errors.As(err, &he) && he.Code == "palette_not_found" {
				return herr.New("palette_not_found", he.Message, "the palette was removed since; revert that palette removal first, then retry")
			}
			return err
		}
		_, version, err := s.storedTheme(ctx, tx.Reads)
		if err != nil {
			return err
		}
		return s.putTheme(ctx, tx, a, p, version+1)

	case "palette":
		if before == nil {
			params, _, err := s.storedTheme(ctx, tx.Reads)
			if err != nil {
				return err
			}
			if params.Scheme == id || params.Neutral == id {
				return herr.New("palette_in_use", fmt.Sprintf("palette %q is used by the current theme", id), "switch the theme to another palette first")
			}
			if err := tx.DeletePalette(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
				return storeErr(err, "failed to delete the palette")
			}
			return nil
		}
		var p uikit.Palette
		if err := json.Unmarshal([]byte(*before), &p); err != nil {
			return herr.Wrap(err, "internal", "the change snapshot is corrupted", "report this issue")
		}
		def, _ := json.Marshal(paletteDef{Neutral: p.Neutral, Accent: p.Accent})
		if err := tx.PutPalette(ctx, store.PaletteRow{ID: id, Kind: p.Kind, Name: p.Name, Def: string(def), CreatedBy: string(a), CreatedAt: now, UpdatedAt: now}); err != nil {
			return storeErr(err, "failed to save the palette")
		}
		return nil

	case "app":
		if before == nil {
			return noSnapshot(target)
		}
		var f appSnapFields
		if err := json.Unmarshal([]byte(*before), &f); err != nil {
			return herr.Wrap(err, "internal", "the change snapshot is corrupted", "report this issue")
		}
		cur, err := tx.AppMeta(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return appNotFound(id)
		}
		if err != nil {
			return storeErr(err, "failed to read app meta")
		}
		next := cur
		if f.Name != nil {
			next.Name = *f.Name
		}
		if f.Description != nil {
			next.Description = *f.Description
		}
		if f.URL != nil {
			next.URL = *f.URL
			// local_url follows a link's address: where on this machine it lives, if it does.
			if f.LocalURL == nil {
				if full, err := tx.GetApp(ctx, id); err == nil {
					full.URL = *f.URL
					if lu, ok := s.d.linkLocalURL(full); ok {
						next.LocalURL = lu
					}
				}
			}
		}
		if f.LocalURL != nil {
			next.LocalURL = *f.LocalURL
		}
		if f.RemoteURL != nil {
			next.RemoteURL = *f.RemoteURL
		}
		// Snapshots older than the code directory carry no key for it.
		if f.Workdir != nil {
			next.Workdir = *f.Workdir
		}
		// Snapshots older than the preview settings carry neither key.
		if f.PreviewURL != nil {
			next.PreviewURL = *f.PreviewURL
		}
		if f.PreviewOrientation != nil {
			next.PreviewOrientation = *f.PreviewOrientation
		}
		if f.NotifyNote != nil {
			next.NotifyNote = *f.NotifyNote
		}
		if f.ServiceUnit != nil {
			next.ServiceUnit = *f.ServiceUnit
		}
		if f.Icon != nil {
			next.IconDef = iconDefRaw(*f.Icon)
		}
		if f.Widgets != nil {
			b, err := json.Marshal(*f.Widgets)
			if err != nil {
				return herr.Wrap(err, "internal", "the change snapshot is corrupted", "report this issue")
			}
			next.Widgets = string(b)
		}
		if f.Integrations != nil {
			b, err := json.Marshal(*f.Integrations)
			if err != nil {
				return herr.Wrap(err, "internal", "the change snapshot is corrupted", "report this issue")
			}
			next.Integrations = string(b)
		}
		if err := tx.PutAppMeta(ctx, id, next, s.d.Now().Unix()); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return appNotFound(id)
			}
			return storeErr(err, "failed to save the app meta")
		}
		return nil

	case "settings":
		if before == nil {
			return noSnapshot(target)
		}
		var f settingsSnapFields
		if err := json.Unmarshal([]byte(*before), &f); err != nil {
			return herr.Wrap(err, "internal", "the change snapshot is corrupted", "report this issue")
		}
		if f.DisplayName != nil {
			if err := tx.PutSetting(ctx, settingDisplayName, *f.DisplayName); err != nil {
				return storeErr(err, "failed to save settings")
			}
		}
		if f.Favicon != nil {
			if err := tx.PutSetting(ctx, settingFavicon, *f.Favicon); err != nil {
				return storeErr(err, "failed to save settings")
			}
		}
		if f.Locale != nil {
			if err := tx.PutSetting(ctx, settingLocale, *f.Locale); err != nil {
				return storeErr(err, "failed to save settings")
			}
		}
		version := 0
		if v, ok, err := tx.Setting(ctx, settingSettingsVersion); err != nil {
			return storeErr(err, "failed to read the settings version")
		} else if ok {
			if n, err := strconv.Atoi(v); err == nil {
				version = n
			}
		}
		if err := tx.PutSetting(ctx, settingSettingsVersion, strconv.Itoa(version+1)); err != nil {
			return storeErr(err, "failed to save the settings version")
		}
		return nil
	}
	return herr.New("internal", "unknown change target "+target, "report this issue")
}

// layoutDiffSummary describes a whole-layout save in a short localized phrase.
func layoutDiffSummary(cur Layout, items []uikit.Item, hidden []string, names map[string]string, loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	var parts []string
	for _, id := range hidden {
		if !slices.Contains(cur.Hidden, id) {
			parts = append(parts, i18n.T(l, "layout.diff.remove", nameOf(names, id)))
		}
	}
	for _, id := range cur.Hidden {
		if !slices.Contains(hidden, id) {
			parts = append(parts, i18n.T(l, "layout.diff.restore", nameOf(names, id)))
		}
	}
	oldByKey := map[string]uikit.Item{}
	for _, it := range cur.Items {
		oldByKey[it.Key] = it
	}
	newKeys := map[string]bool{}
	var added, removedSpacers int
	for _, it := range items {
		newKeys[it.Key] = true
		old, ok := oldByKey[it.Key]
		switch {
		case !ok && it.Kind == uikit.KindSpacer:
			added++
		case ok && old.Size != it.Size && it.Kind == uikit.KindApp:
			parts = append(parts, i18n.T(l, "layout.op.resize", nameOf(names, it.AppID), it.Size))
		case ok && old.Size != it.Size:
			parts = append(parts, i18n.T(l, "layout.op.resizeSpacer"))
		}
	}
	for _, it := range cur.Items {
		if !newKeys[it.Key] && it.Kind == uikit.KindSpacer {
			removedSpacers++
		}
	}
	if added > 0 {
		parts = append(parts, i18n.T(l, "layout.op.addSpacer"))
	}
	if removedSpacers > 0 {
		parts = append(parts, i18n.T(l, "layout.op.removeSpacer"))
	}
	var oldOrder, newOrder []string
	for _, it := range cur.Items {
		if newKeys[it.Key] {
			oldOrder = append(oldOrder, it.Key)
		}
	}
	for _, it := range items {
		if _, ok := oldByKey[it.Key]; ok {
			newOrder = append(newOrder, it.Key)
		}
	}
	if !slices.Equal(oldOrder, newOrder) {
		parts = append(parts, i18n.T(l, "layout.diff.reorder"))
	}
	sep := i18n.T(l, "layout.diff.sep")
	switch {
	case len(parts) == 0:
		return i18n.T(l, "layout.diff.adjust")
	case len(parts) > 3:
		return i18n.T(l, "layout.diff.more", strings.Join(parts[:3], sep), len(parts))
	}
	return strings.Join(parts, sep)
}
