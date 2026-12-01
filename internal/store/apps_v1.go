package store

import (
	"context"
	"database/sql"
	"fmt"
)

// AppMeta is the editable metadata of an app (updated by SetMeta). Widgets
// and Integrations are raw JSON; IconDef "" means "no icon definition".
type AppMeta struct {
	Name         string
	Description  string
	URL          string
	LocalURL     string
	RemoteURL    string
	Workdir      string
	IconDef      string
	Widgets      string
	Integrations string
	// PreviewURL and PreviewOrientation are "" when unset; the columns are
	// NOT NULL, so they are written as the empty string, never NULL.
	PreviewURL         string
	PreviewOrientation string
}

// AppIDTaken reports whether any app row uses the id, soft-deleted ones
// included (ID uniqueness counts tombstones too).
func (r Reads) AppIDTaken(ctx context.Context, id string) (bool, error) {
	var n int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM apps WHERE id = ?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("app id taken %q: %w", id, err)
	}
	return n > 0, nil
}

// InsertApp stores a new app inside a transaction.
func (t *Tx) InsertApp(ctx context.Context, a App) error { return insertApp(ctx, t.q, a) }

// AppMeta returns the metadata of one non-deleted app; ErrNotFound otherwise.
func (r Reads) AppMeta(ctx context.Context, id string) (AppMeta, error) {
	var m AppMeta
	var desc, u, lu, ru, workdir, iconDef, widgets, integrations sql.NullString
	err := r.q.QueryRowContext(ctx,
		`SELECT name, description, url, local_url, remote_url, workdir, icon_def, widgets, integrations, preview_url, preview_orientation FROM apps WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&m.Name, &desc, &u, &lu, &ru, &workdir, &iconDef, &widgets, &integrations, &m.PreviewURL, &m.PreviewOrientation)
	if isNoRows(err) {
		return AppMeta{}, ErrNotFound
	}
	if err != nil {
		return AppMeta{}, fmt.Errorf("get app meta %q: %w", id, err)
	}
	m.Description, m.URL, m.LocalURL, m.RemoteURL, m.Workdir, m.IconDef, m.Widgets, m.Integrations = desc.String, u.String, lu.String, ru.String, workdir.String, iconDef.String, widgets.String, integrations.String
	return m, nil
}

// PutAppMeta writes the metadata columns and bumps updated_at (seconds).
// Description, URL, LocalURL, RemoteURL, Workdir and IconDef "" are stored as
// NULL; Widgets / Integrations "" is stored as '[]'; the preview columns are
// stored as given, "" included.
// It returns ErrNotFound for an unknown or deleted app.
func (t *Tx) PutAppMeta(ctx context.Context, id string, m AppMeta, now int64) error {
	widgets := m.Widgets
	if widgets == "" {
		widgets = "[]"
	}
	integrations := m.Integrations
	if integrations == "" {
		integrations = "[]"
	}
	res, err := t.q.ExecContext(ctx,
		`UPDATE apps SET name = ?, description = ?, url = ?, local_url = ?, remote_url = ?, workdir = ?, icon_def = ?, widgets = ?, integrations = ?, preview_url = ?, preview_orientation = ?, updated_at = ?
		 WHERE id = ? AND deleted_at IS NULL`,
		m.Name, nullString(m.Description), nullString(m.URL), nullString(m.LocalURL), nullString(m.RemoteURL), nullString(m.Workdir), nullString(m.IconDef), widgets, integrations,
		m.PreviewURL, m.PreviewOrientation, now, id)
	if err != nil {
		return fmt.Errorf("put app meta %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("put app meta %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAppMute stores the mute deadline in milliseconds; until 0 clears it.
// updated_at is bumped so apps.changed fires.
func (s *Store) SetAppMute(ctx context.Context, id string, until, now int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE apps SET muted_until = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		sql.NullInt64{Int64: until, Valid: until != 0}, now, id)
	if err != nil {
		return fmt.Errorf("set app mute %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set app mute %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAppNotifyKey replaces the notify key; the old one stops working at once.
func (s *Store) SetAppNotifyKey(ctx context.Context, id, key string, now int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE apps SET notify_key = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, key, now, id)
	if err != nil {
		return fmt.Errorf("set app notify key %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set app notify key %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UnreadCounts counts notifications with id > seenID per app id. Rows without
// an app are not counted. The result is never nil.
func (r Reads) UnreadCounts(ctx context.Context, seenID int64) (map[string]int, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT app_id, COUNT(*) FROM notifications WHERE id > ? AND app_id IS NOT NULL GROUP BY app_id`, seenID)
	if err != nil {
		return nil, fmt.Errorf("unread counts: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("scan unread count: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
}

// ClearCandidateApp empties candidates.app_id for every candidate linked to
// the app, so they show up under "发现" again right after a delete.
func (s *Store) ClearCandidateApp(ctx context.Context, appID string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE candidates SET app_id = NULL WHERE app_id = ?`, appID); err != nil {
		return fmt.Errorf("clear candidate app %q: %w", appID, err)
	}
	return nil
}

// IntegrationSecrets returns every stored secret for appID keyed by integration name.
func (r Reads) IntegrationSecrets(ctx context.Context, appID string) (map[string]string, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT name, secret FROM app_integration_secrets WHERE app_id = ?`, appID)
	if err != nil {
		return nil, fmt.Errorf("list integration secrets %q: %w", appID, err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, secret string
		if err := rows.Scan(&name, &secret); err != nil {
			return nil, fmt.Errorf("scan integration secret %q: %w", appID, err)
		}
		out[name] = secret
	}
	return out, rows.Err()
}

// IntegrationSecret reads one stored integration secret for appID and name.
func (r Reads) IntegrationSecret(ctx context.Context, appID, name string) (string, bool, error) {
	var secret string
	err := r.q.QueryRowContext(ctx,
		`SELECT secret FROM app_integration_secrets WHERE app_id = ? AND name = ?`, appID, name).Scan(&secret)
	if isNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get integration secret %q/%q: %w", appID, name, err)
	}
	return secret, true, nil
}

// PutIntegrationSecret writes or replaces the stored secret for one integration.
func (t *Tx) PutIntegrationSecret(ctx context.Context, appID, name, secret string, now int64) error {
	if _, err := t.q.ExecContext(ctx,
		`INSERT INTO app_integration_secrets (app_id, name, secret, updated_at)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT (app_id, name) DO UPDATE SET secret = excluded.secret, updated_at = excluded.updated_at`,
		appID, name, secret, now); err != nil {
		return fmt.Errorf("put integration secret %q/%q: %w", appID, name, err)
	}
	return nil
}

// DeleteIntegrationSecret deletes one stored integration secret.
func (t *Tx) DeleteIntegrationSecret(ctx context.Context, appID, name string) error {
	if _, err := t.q.ExecContext(ctx,
		`DELETE FROM app_integration_secrets WHERE app_id = ? AND name = ?`, appID, name); err != nil {
		return fmt.Errorf("delete integration secret %q/%q: %w", appID, name, err)
	}
	return nil
}

// DeleteAppIntegrationSecrets removes all stored integration secrets for an app.
func (s *Store) DeleteAppIntegrationSecrets(ctx context.Context, appID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM app_integration_secrets WHERE app_id = ?`, appID); err != nil {
		return fmt.Errorf("delete app integration secrets %q: %w", appID, err)
	}
	return nil
}
