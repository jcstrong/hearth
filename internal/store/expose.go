package store

import (
	"context"
	"fmt"
)

// ExposeTx records a tailscale serve entry Hearth just created and updates the
// app's remote address while keeping its identity (kind, url, managed):
// port and remote_url are filled, no_expose is cleared; notify_key is
// replaced only when newKey is not empty. now is seconds.
func (s *Store) ExposeTx(ctx context.Context, appID string, exp Exposure, port int, remoteURL, newKey string, altURLs []string, now int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE apps SET
			port = ?, remote_url = ?, alt_urls = ?, no_expose = 0,
			notify_key = CASE WHEN ? = '' THEN notify_key ELSE ? END,
			updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		port, remoteURL, encodeStrings(altURLs), newKey, newKey, now, appID)
	if err != nil {
		return fmt.Errorf("expose app %q: %w", appID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := insertExposures(ctx, tx, []*Exposure{&exp}); err != nil {
		return err
	}
	return tx.Commit()
}

// UnexposeTx ends the tailnet exposure of an app on Hearth's side: the given
// exposure rows go, the app's remote_url is set to fallbackRemoteURL (empty
// clears it; a direct Tailscale IP URL restores HTTP direct access) and, with
// noExpose, the app is left out of automatic exposure from then on. updated_at
// is bumped so apps.changed fires.
func (s *Store) UnexposeTx(ctx context.Context, appID string, exposureIDs []string, noExpose bool, fallbackRemoteURL string, altURLs []string, now int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range exposureIDs {
		if _, err := tx.ExecContext(ctx, `DELETE FROM exposures WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete exposure %q: %w", id, err)
		}
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE apps SET remote_url = ?, alt_urls = ?, no_expose = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		nullString(fallbackRemoteURL), encodeStrings(altURLs), boolToInt(noExpose), now, appID)
	if err != nil {
		return fmt.Errorf("unexpose app %q: %w", appID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UpdateServeExposure moves or repoints the recorded tailnet entry of an
// app to where it was just rewritten.
func (s *Store) UpdateServeExposure(ctx context.Context, oldID string, exp Exposure) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM exposures WHERE id = ?`, oldID); err != nil {
		return fmt.Errorf("delete exposure %q: %w", oldID, err)
	}
	if err := insertExposures(ctx, tx, []*Exposure{&exp}); err != nil {
		return err
	}
	return tx.Commit()
}

// SetAppRemoteURL records the tailnet address of an app ("" clears it).
// updated_at is bumped so apps.changed fires.
func (s *Store) SetAppRemoteURL(ctx context.Context, id, remoteURL string, now int64) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE apps SET remote_url = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, nullString(remoteURL), now, id); err != nil {
		return fmt.Errorf("set remote url of %q: %w", id, err)
	}
	return nil
}

// SetAppAltURLs records the extra addresses of an app. updated_at is bumped so apps.changed fires.
func (s *Store) SetAppAltURLs(ctx context.Context, id string, altURLs []string, now int64) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE apps SET alt_urls = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, encodeStrings(altURLs), now, id); err != nil {
		return fmt.Errorf("set alt urls of %q: %w", id, err)
	}
	return nil
}

// FollowServeEntry keeps the tailnet address of an app that has no entry of
// Hearth's in step with the entry the user made for its service: remoteURL is
// recorded, and "" forgets it once that entry is gone. Nothing is written for
// an app that has an entry of Hearth's (its address is the reconcile's to
// keep), nor when the address is already the one given; changed says whether
// a row was. updated_at is bumped so apps.changed fires.
func (s *Store) FollowServeEntry(ctx context.Context, id, remoteURL string, now int64) (changed bool, err error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE apps SET remote_url = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL AND remote_url IS NOT ?
		  AND NOT EXISTS (SELECT 1 FROM exposures WHERE app_id = ? AND kind = ? AND deleted_at IS NULL)`,
		nullString(remoteURL), now, id, nullString(remoteURL), id, KindTailscaleServe)
	if err != nil {
		return false, fmt.Errorf("follow the serve entry of %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("follow the serve entry of %q: %w", id, err)
	}
	return n > 0, nil
}

// ManagedExposureInfo pairs one live Hearth-created exposure with its app's
// name and liveness, for the network page.
type ManagedExposureInfo struct {
	Exposure
	AppName    string
	AppDeleted bool
}

// ListManagedExposures returns every live managed exposure of one kind joined
// with its app, deleted apps included.
func (s *Store) ListManagedExposures(ctx context.Context, kind string) ([]ManagedExposureInfo, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.app_id, e.kind, e.remote_port, e.target, e.url, e.managed, e.created_at,
			COALESCE(a.name, ''), a.deleted_at IS NOT NULL
		FROM exposures e LEFT JOIN apps a ON a.id = e.app_id
		WHERE e.managed = 1 AND e.kind = ? AND e.deleted_at IS NULL
		ORDER BY e.created_at, e.id`, kind)
	if err != nil {
		return nil, fmt.Errorf("list managed exposures: %w", err)
	}
	defer rows.Close()
	out := []ManagedExposureInfo{}
	for rows.Next() {
		var m ManagedExposureInfo
		var managed int
		if err := rows.Scan(&m.ID, &m.AppID, &m.Kind, &m.RemotePort, &m.Target, &m.URL, &managed, &m.CreatedAt,
			&m.AppName, &m.AppDeleted); err != nil {
			return nil, fmt.Errorf("scan managed exposure: %w", err)
		}
		m.Managed = managed != 0
		out = append(out, m)
	}
	return out, rows.Err()
}
