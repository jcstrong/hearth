package store

import (
	"context"
	"database/sql"
	"fmt"
)

// LayoutRow is a stored layout. Items and Hidden are JSON text; the service
// owns their shape.
type LayoutRow struct {
	ID        string
	Version   int
	Items     string
	Hidden    string
	UpdatedBy string
	UpdatedAt int64
}

// ThemeRow is the single stored theme. Params is JSON text.
type ThemeRow struct {
	Params    string
	Version   int
	UpdatedBy string
	UpdatedAt int64
}

// PaletteRow is a custom palette. Def is JSON text.
type PaletteRow struct {
	ID        string
	Kind      string
	Name      string
	Def       string
	CreatedBy string
	CreatedAt int64
	UpdatedAt int64
}

// ChangeRow is one entry of the change log. Before / After are JSON snapshots of
// the target; nil means "did not exist" (before) or "was deleted" (after).
type ChangeRow struct {
	Seq        int64
	ID         string
	Actor      string
	Kind       string
	Target     string
	Summary    string
	Before     *string
	After      *string
	CreatedAt  int64 // milliseconds
	RevertOf   string
	RevertedBy string
}

// MaxChanges is how many change records are kept.
const MaxChanges = 500

// ---- apps ------------------------------------------------------------------

// ListApps returns non-deleted apps, oldest first. The result is never nil.
func (r Reads) ListApps(ctx context.Context) ([]App, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+appColumns+` FROM apps WHERE deleted_at IS NULL ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	defer rows.Close()
	apps := []App{}
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			return nil, fmt.Errorf("scan app: %w", err)
		}
		apps = append(apps, a)
	}
	return apps, rows.Err()
}

// GetApp returns one non-deleted app or ErrNotFound.
func (r Reads) GetApp(ctx context.Context, id string) (App, error) {
	a, err := scanApp(r.q.QueryRowContext(ctx, `SELECT `+appColumns+` FROM apps WHERE id = ? AND deleted_at IS NULL`, id))
	if isNoRows(err) {
		return App{}, ErrNotFound
	}
	if err != nil {
		return App{}, fmt.Errorf("get app %q: %w", id, err)
	}
	return a, nil
}

// AppIconDefs returns the stored icon_def JSON of every app that has one.
func (r Reads) AppIconDefs(ctx context.Context) (map[string]string, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT id, icon_def FROM apps WHERE deleted_at IS NULL AND icon_def IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("list icon defs: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, def string
		if err := rows.Scan(&id, &def); err != nil {
			return nil, fmt.Errorf("scan icon def: %w", err)
		}
		out[id] = def
	}
	return out, rows.Err()
}

// AppIconDef returns one app's icon_def JSON, "" when unset.
func (r Reads) AppIconDef(ctx context.Context, id string) (string, error) {
	var def sql.NullString
	err := r.q.QueryRowContext(ctx, `SELECT icon_def FROM apps WHERE id = ? AND deleted_at IS NULL`, id).Scan(&def)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get icon def %q: %w", id, err)
	}
	return def.String, nil
}

// AppsStamp summarises the apps table so a poller can notice any change: the
// number of live apps and the newest updated_at over all rows (soft deletes
// bump updated_at too).
func (r Reads) AppsStamp(ctx context.Context) (count int, maxUpdated int64, err error) {
	err = r.q.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM apps WHERE deleted_at IS NULL), COALESCE((SELECT MAX(updated_at) FROM apps), 0)`).Scan(&count, &maxUpdated)
	if err != nil {
		return 0, 0, fmt.Errorf("apps stamp: %w", err)
	}
	return count, maxUpdated, nil
}

// SetAppAppearance sets an app's display name and icon_def ("" clears it) and
// bumps updated_at. It returns ErrNotFound for an unknown or deleted app.
func (t *Tx) SetAppAppearance(ctx context.Context, id, name, iconDef string, now int64) error {
	res, err := t.q.ExecContext(ctx,
		`UPDATE apps SET name = ?, icon_def = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		name, nullString(iconDef), now, id)
	if err != nil {
		return fmt.Errorf("set appearance %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set appearance %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- layouts ---------------------------------------------------------------

// GetLayout returns a stored layout or ErrNotFound.
func (r Reads) GetLayout(ctx context.Context, id string) (LayoutRow, error) {
	var l LayoutRow
	err := r.q.QueryRowContext(ctx,
		`SELECT id, version, items, hidden, updated_by, updated_at FROM layouts WHERE id = ?`, id).
		Scan(&l.ID, &l.Version, &l.Items, &l.Hidden, &l.UpdatedBy, &l.UpdatedAt)
	if isNoRows(err) {
		return LayoutRow{}, ErrNotFound
	}
	if err != nil {
		return LayoutRow{}, fmt.Errorf("get layout %q: %w", id, err)
	}
	return l, nil
}

// PutLayout inserts or replaces a layout row.
func (t *Tx) PutLayout(ctx context.Context, l LayoutRow) error {
	_, err := t.q.ExecContext(ctx,
		`INSERT INTO layouts (id, version, items, hidden, updated_by, updated_at) VALUES (?,?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET version = excluded.version, items = excluded.items, hidden = excluded.hidden,
		   updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		l.ID, l.Version, l.Items, l.Hidden, l.UpdatedBy, l.UpdatedAt)
	if err != nil {
		return fmt.Errorf("put layout %q: %w", l.ID, err)
	}
	return nil
}

// ---- theme -----------------------------------------------------------------

// GetTheme returns the stored theme or ErrNotFound (use defaults then).
func (r Reads) GetTheme(ctx context.Context) (ThemeRow, error) {
	var th ThemeRow
	err := r.q.QueryRowContext(ctx, `SELECT params, version, updated_by, updated_at FROM theme WHERE id = 1`).
		Scan(&th.Params, &th.Version, &th.UpdatedBy, &th.UpdatedAt)
	if isNoRows(err) {
		return ThemeRow{}, ErrNotFound
	}
	if err != nil {
		return ThemeRow{}, fmt.Errorf("get theme: %w", err)
	}
	return th, nil
}

// PutTheme inserts or replaces the theme row.
func (t *Tx) PutTheme(ctx context.Context, th ThemeRow) error {
	_, err := t.q.ExecContext(ctx,
		`INSERT INTO theme (id, params, version, updated_by, updated_at) VALUES (1,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET params = excluded.params, version = excluded.version,
		   updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		th.Params, th.Version, th.UpdatedBy, th.UpdatedAt)
	if err != nil {
		return fmt.Errorf("put theme: %w", err)
	}
	return nil
}

// ---- palettes --------------------------------------------------------------

const paletteColumns = `id, kind, name, def, created_by, created_at, updated_at`

func scanPalette(r rowScanner) (PaletteRow, error) {
	var p PaletteRow
	err := r.Scan(&p.ID, &p.Kind, &p.Name, &p.Def, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

// GetPalette returns a custom palette or ErrNotFound.
func (r Reads) GetPalette(ctx context.Context, id string) (PaletteRow, error) {
	p, err := scanPalette(r.q.QueryRowContext(ctx, `SELECT `+paletteColumns+` FROM palettes WHERE id = ?`, id))
	if isNoRows(err) {
		return PaletteRow{}, ErrNotFound
	}
	if err != nil {
		return PaletteRow{}, fmt.Errorf("get palette %q: %w", id, err)
	}
	return p, nil
}

// ListPalettes returns every custom palette ordered by creation. Never nil.
func (r Reads) ListPalettes(ctx context.Context) ([]PaletteRow, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+paletteColumns+` FROM palettes ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list palettes: %w", err)
	}
	defer rows.Close()
	out := []PaletteRow{}
	for rows.Next() {
		p, err := scanPalette(rows)
		if err != nil {
			return nil, fmt.Errorf("scan palette: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PutPalette inserts a palette, or updates kind, name, def and updated_at of an
// existing one (created_by and created_at stay).
func (t *Tx) PutPalette(ctx context.Context, p PaletteRow) error {
	_, err := t.q.ExecContext(ctx,
		`INSERT INTO palettes (`+paletteColumns+`) VALUES (?,?,?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET kind = excluded.kind, name = excluded.name, def = excluded.def, updated_at = excluded.updated_at`,
		p.ID, p.Kind, p.Name, p.Def, p.CreatedBy, p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("put palette %q: %w", p.ID, err)
	}
	return nil
}

// DeletePalette removes a palette; ErrNotFound if it does not exist.
func (t *Tx) DeletePalette(ctx context.Context, id string) error {
	res, err := t.q.ExecContext(ctx, `DELETE FROM palettes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete palette %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- changes ---------------------------------------------------------------

const changeColumns = `seq, id, actor, kind, target, summary, "before", "after", created_at, revert_of, reverted_by`

func scanChange(r rowScanner) (ChangeRow, error) {
	var c ChangeRow
	var before, after, revertOf, revertedBy sql.NullString
	err := r.Scan(&c.Seq, &c.ID, &c.Actor, &c.Kind, &c.Target, &c.Summary, &before, &after, &c.CreatedAt, &revertOf, &revertedBy)
	if err != nil {
		return c, err
	}
	if before.Valid {
		s := before.String
		c.Before = &s
	}
	if after.Valid {
		s := after.String
		c.After = &s
	}
	c.RevertOf, c.RevertedBy = revertOf.String, revertedBy.String
	return c, nil
}

func nullPtr(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}

// InsertChange appends a change and returns its sequence number. It also trims
// the log to the newest MaxChanges entries.
func (t *Tx) InsertChange(ctx context.Context, c ChangeRow) (int64, error) {
	res, err := t.q.ExecContext(ctx,
		`INSERT INTO changes (id, actor, kind, target, summary, "before", "after", created_at, revert_of, reverted_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Actor, c.Kind, c.Target, c.Summary, nullPtr(c.Before), nullPtr(c.After), c.CreatedAt,
		nullString(c.RevertOf), nullString(c.RevertedBy))
	if err != nil {
		return 0, fmt.Errorf("insert change %q: %w", c.ID, err)
	}
	seq, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("insert change %q: %w", c.ID, err)
	}
	if _, err := t.q.ExecContext(ctx,
		`DELETE FROM changes WHERE seq <= ?`, seq-MaxChanges); err != nil {
		return 0, fmt.Errorf("trim changes: %w", err)
	}
	return seq, nil
}

// GetChange returns one change by id or ErrNotFound.
func (r Reads) GetChange(ctx context.Context, id string) (ChangeRow, error) {
	c, err := scanChange(r.q.QueryRowContext(ctx, `SELECT `+changeColumns+` FROM changes WHERE id = ?`, id))
	if isNoRows(err) {
		return ChangeRow{}, ErrNotFound
	}
	if err != nil {
		return ChangeRow{}, fmt.Errorf("get change %q: %w", id, err)
	}
	return c, nil
}

func (r Reads) queryChanges(ctx context.Context, query string, args ...any) ([]ChangeRow, error) {
	rows, err := r.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list changes: %w", err)
	}
	defer rows.Close()
	out := []ChangeRow{}
	for rows.Next() {
		c, err := scanChange(rows)
		if err != nil {
			return nil, fmt.Errorf("scan change: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListChanges returns up to limit changes, newest first, optionally only those
// of one target. Never nil.
func (r Reads) ListChanges(ctx context.Context, limit int, target string) ([]ChangeRow, error) {
	if target == "" {
		return r.queryChanges(ctx, `SELECT `+changeColumns+` FROM changes ORDER BY seq DESC LIMIT ?`, limit)
	}
	return r.queryChanges(ctx, `SELECT `+changeColumns+` FROM changes WHERE target = ? ORDER BY seq DESC LIMIT ?`, target, limit)
}

// ChangesAfter returns changes with seq > after, oldest first, at most limit.
func (r Reads) ChangesAfter(ctx context.Context, after int64, limit int) ([]ChangeRow, error) {
	return r.queryChanges(ctx, `SELECT `+changeColumns+` FROM changes WHERE seq > ? ORDER BY seq LIMIT ?`, after, limit)
}

// TargetChangesAfter returns the changes of one target with seq > after, oldest
// first.
func (r Reads) TargetChangesAfter(ctx context.Context, target string, after int64) ([]ChangeRow, error) {
	return r.queryChanges(ctx, `SELECT `+changeColumns+` FROM changes WHERE target = ? AND seq > ? ORDER BY seq`, target, after)
}

// MaxChangeSeq returns the newest change sequence number, 0 for an empty log.
func (r Reads) MaxChangeSeq(ctx context.Context) (int64, error) {
	var seq int64
	if err := r.q.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM changes`).Scan(&seq); err != nil {
		return 0, fmt.Errorf("max change seq: %w", err)
	}
	return seq, nil
}

// SetReverted marks the given changes as reverted by byID. Changes that already
// carry a reverted_by keep it.
func (t *Tx) SetReverted(ctx context.Context, byID string, ids ...string) error {
	for _, id := range ids {
		if _, err := t.q.ExecContext(ctx,
			`UPDATE changes SET reverted_by = ? WHERE id = ? AND reverted_by IS NULL`, byID, id); err != nil {
			return fmt.Errorf("mark change %q reverted: %w", id, err)
		}
	}
	return nil
}

// ClearReverted removes the reverted_by mark of a change (used when a revert is
// itself reverted, which restores the original).
func (t *Tx) ClearReverted(ctx context.Context, id string) error {
	if _, err := t.q.ExecContext(ctx, `UPDATE changes SET reverted_by = NULL WHERE id = ?`, id); err != nil {
		return fmt.Errorf("clear reverted %q: %w", id, err)
	}
	return nil
}
