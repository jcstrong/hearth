package store

import (
	"context"
	"database/sql"
	"fmt"
)

// DeletedApp is a soft-deleted app: what the row kept, its icon definition
// and when it was deleted (seconds). These are the apps listed under
// 「添加应用 › 已删除」; RestoreApp brings one back.
type DeletedApp struct {
	App
	IconDef   string
	DeletedAt int64
}

const deletedAppColumns = appColumns + `, COALESCE(icon_def, ''), deleted_at`

func scanDeletedApp(r rowScanner) (DeletedApp, error) {
	var d DeletedApp
	a, err := scanApp(r, &d.IconDef, &d.DeletedAt)
	d.App = a
	return d, err
}

// ListDeletedApps returns the soft-deleted apps, the most recently deleted
// first. The result is never nil.
func (r Reads) ListDeletedApps(ctx context.Context) ([]DeletedApp, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+deletedAppColumns+` FROM apps WHERE deleted_at IS NOT NULL ORDER BY deleted_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("list deleted apps: %w", err)
	}
	defer rows.Close()
	out := []DeletedApp{}
	for rows.Next() {
		d, err := scanDeletedApp(rows)
		if err != nil {
			return nil, fmt.Errorf("scan deleted app: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list deleted apps: %w", err)
	}
	return out, nil
}

// GetDeletedApp returns one soft-deleted app or ErrNotFound.
func (r Reads) GetDeletedApp(ctx context.Context, id string) (DeletedApp, error) {
	d, err := scanDeletedApp(r.q.QueryRowContext(ctx, `SELECT `+deletedAppColumns+` FROM apps WHERE id = ? AND deleted_at IS NOT NULL`, id))
	if isNoRows(err) {
		return DeletedApp{}, ErrNotFound
	}
	if err != nil {
		return DeletedApp{}, fmt.Errorf("get deleted app %q: %w", id, err)
	}
	return d, nil
}

// HadServeEntry says whether an app has a tailnet entry of Hearth's among its
// exposure rows, deleted ones included: for a soft-deleted app, whether the
// delete took such an entry away or closed its record.
func (r Reads) HadServeEntry(ctx context.Context, appID string) (bool, error) {
	var n int
	if err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM exposures WHERE app_id = ? AND kind = '`+KindTailscaleServe+`' AND managed = 1`, appID).Scan(&n); err != nil {
		return false, fmt.Errorf("serve entries of %q: %w", appID, err)
	}
	return n > 0, nil
}

// SoftDeleteApp is Store.SoftDeleteApp inside a transaction.
func (t *Tx) SoftDeleteApp(ctx context.Context, id string, now int64) error {
	res, err := t.q.ExecContext(ctx,
		`UPDATE apps SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, now, now, id)
	if err != nil {
		return fmt.Errorf("delete app %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete app %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RestoreApp brings a soft-deleted app back. widgets ("" keeps the stored
// list) is what the app keeps of its widgets; remote_url is forgotten when
// forgetRemote, because the tailnet entry it named was taken away with the
// app. The exposure rows are settled in the same place, so that the access
// port created after cannot collide with the row the delete closed: those
// rows are dropped; of the tailnet rows, keepServe revives the ones of
// Hearth's (the entry of a link outlives the link) and the rest are dropped.
// ErrNotFound when id is not a deleted app.
func (t *Tx) RestoreApp(ctx context.Context, id, widgets string, forgetRemote, keepServe bool, now int64) error {
	res, err := t.q.ExecContext(ctx, `
		UPDATE apps
		SET deleted_at = NULL, updated_at = ?, widgets = COALESCE(?, widgets),
		    remote_url = CASE WHEN ? THEN NULL ELSE remote_url END
		WHERE id = ? AND deleted_at IS NOT NULL`, now, nullString(widgets), forgetRemote, id)
	if err != nil {
		return fmt.Errorf("restore app %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("restore app %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	serve := `DELETE FROM exposures WHERE app_id = ? AND kind = '` + KindTailscaleServe + `'`
	if keepServe {
		serve = `UPDATE exposures SET deleted_at = NULL WHERE app_id = ? AND kind = '` + KindTailscaleServe + `' AND managed = 1`
	}
	for _, q := range []string{
		serve,
		`DELETE FROM exposures WHERE app_id = ? AND kind = '` + KindLanProxy + `'`,
	} {
		if _, err := t.q.ExecContext(ctx, q, id); err != nil {
			return fmt.Errorf("settle exposures of %q: %w", id, err)
		}
	}
	return nil
}

// AppIconDefAny is AppIconDef for a deleted app as well: the icon resolver
// also draws the apps under「已删除」.
func (r Reads) AppIconDefAny(ctx context.Context, id string) (string, error) {
	var def sql.NullString
	err := r.q.QueryRowContext(ctx, `SELECT icon_def FROM apps WHERE id = ?`, id).Scan(&def)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get icon def %q: %w", id, err)
	}
	return def.String, nil
}
