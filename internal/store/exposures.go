package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The kinds of entries in the exposures table: one row per way an app is
// reached that Hearth set up.
const (
	// KindTailscaleServe is an entry in tailscale serve, reached over the
	// tailnet as https://<node>:<remote_port>/.
	KindTailscaleServe = "tailscale-serve"
	// KindLanProxy is a listener Hearth itself holds, reached over the LAN as
	// http://<machine>:<remote_port>/ and forwarded to the app.
	KindLanProxy = "lan-proxy"
)

// Exposure is one entry point Hearth knows about. Only rows with Managed=true
// were created by Hearth and may be modified by it.
type Exposure struct {
	ID         string `json:"id"`
	AppID      string `json:"app_id"`
	Kind       string `json:"kind"`
	RemotePort int    `json:"remote_port"`
	Target     string `json:"target"`
	URL        string `json:"url"`
	Managed    bool   `json:"managed"`
	CreatedAt  int64  `json:"created_at"`
}

const exposureColumns = `id, app_id, kind, remote_port, target, url, managed, created_at`

// insertExposures stores the exposure rows of one app on one connection.
//
// A row's id is its port ("ts:8443", "lan:8500"). Deleting an app only marks
// its rows deleted, so the port of a deleted app comes back as the id of a
// new row: the old row is history and gives way. A soft-deleted tailnet row
// that is still flagged as left behind keeps its port busy in tailscale
// serve, so no new row can want the same id while it waits.
func insertExposures(ctx context.Context, db execer, exps []*Exposure) error {
	for _, exp := range exps {
		if exp == nil {
			continue
		}
		if _, err := db.ExecContext(ctx, `DELETE FROM exposures WHERE id = ? AND deleted_at IS NOT NULL`, exp.ID); err != nil {
			return fmt.Errorf("replace the deleted exposure %q: %w", exp.ID, err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO exposures (`+exposureColumns+`) VALUES (?,?,?,?,?,?,?,?)`,
			exp.ID, exp.AppID, exp.Kind, exp.RemotePort, exp.Target, exp.URL, boolToInt(exp.Managed), exp.CreatedAt); err != nil {
			return fmt.Errorf("insert exposure %q: %w", exp.ID, err)
		}
	}
	return nil
}

// PublishTx inserts an app and its exposures atomically (its access port and,
// when there is one, its tailnet entry). exps may be empty.
func (s *Store) PublishTx(ctx context.Context, a App, exps ...*Exposure) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// A previously unpublished app with the same id still holds the primary
	// key as a tombstone. Publishing again replaces the tombstone; live apps
	// are untouched (their insert below fails on the key as before).
	if err := clearTombstone(ctx, tx, a.ID); err != nil {
		return err
	}
	if err := s.insertApp(ctx, tx, a); err != nil {
		return err
	}
	if err := insertExposures(ctx, tx, exps); err != nil {
		return err
	}
	return tx.Commit()
}

// InsertExposure stores one exposure on the pool.
func (s *Store) InsertExposure(ctx context.Context, exp Exposure) error {
	return insertExposures(ctx, s.db, []*Exposure{&exp})
}

// InsertExposure stores one exposure inside a transaction, next to the app it
// belongs to.
func (t *Tx) InsertExposure(ctx context.Context, exp Exposure) error {
	return insertExposures(ctx, t.q, []*Exposure{&exp})
}

// DeleteLanProxy drops the access port row of an app: the app no longer runs
// on this machine, so there is nothing for the port to forward to.
func (s *Store) DeleteLanProxy(ctx context.Context, appID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM exposures WHERE app_id = ? AND kind = '`+KindLanProxy+`' AND deleted_at IS NULL`, appID); err != nil {
		return fmt.Errorf("delete lan proxy of %q: %w", appID, err)
	}
	return nil
}

// ListExposures returns the live exposures of one app. Never nil.
func (s *Store) ListExposures(ctx context.Context, appID string) ([]Exposure, error) {
	return listExposures(ctx, s.db, appID, "")
}

// ListExposuresOf returns the live exposures of one app of one kind. Never nil.
func (s *Store) ListExposuresOf(ctx context.Context, appID, kind string) ([]Exposure, error) {
	return listExposures(ctx, s.db, appID, kind)
}

func listExposures(ctx context.Context, q dbtx, appID, kind string) ([]Exposure, error) {
	query := `SELECT ` + exposureColumns + ` FROM exposures WHERE app_id = ? AND deleted_at IS NULL`
	args := []any{appID}
	if kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	defer rows.Close()
	out := []Exposure{}
	for rows.Next() {
		var e Exposure
		var managed int
		if err := rows.Scan(&e.ID, &e.AppID, &e.Kind, &e.RemotePort, &e.Target, &e.URL, &managed, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan exposure: %w", err)
		}
		e.Managed = managed != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// LiveLanProxies returns the access port exposure of every app that has one.
func (s *Store) LiveLanProxies(ctx context.Context) ([]Exposure, error) {
	return s.Reads().LiveLanProxies(ctx)
}

// LiveLanProxies is LiveLanProxies on the read side, for use inside a
// transaction.
func (r Reads) LiveLanProxies(ctx context.Context) ([]Exposure, error) {
	return listWhere(ctx, r.q, `kind = '`+KindLanProxy+`' AND deleted_at IS NULL`, `created_at, id`)
}

// LanPorts maps app id → access port, for every app that has one.
func (r Reads) LanPorts(ctx context.Context) (map[string]int, error) {
	rows, err := r.LiveLanProxies(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, e := range rows {
		out[e.AppID] = e.RemotePort
	}
	return out, nil
}

// LanPort is the access port of one app, 0 when it has none.
func (s *Store) LanPort(ctx context.Context, appID string) (int, error) {
	var port int
	err := s.db.QueryRowContext(ctx,
		`SELECT remote_port FROM exposures WHERE app_id = ? AND kind = '`+KindLanProxy+`' AND deleted_at IS NULL ORDER BY created_at LIMIT 1`, appID).Scan(&port)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("lan port of %q: %w", appID, err)
	}
	return port, nil
}

// SetLanProxyTarget repoints the access port of an app: the address it
// forwards to changed, the port stays.
func (s *Store) SetLanProxyTarget(ctx context.Context, appID, target string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE exposures SET target = ? WHERE app_id = ? AND kind = '`+KindLanProxy+`' AND deleted_at IS NULL`, target, appID); err != nil {
		return fmt.Errorf("retarget lan proxy of %q: %w", appID, err)
	}
	return nil
}

// OrphanExposures are the tailnet entries Hearth could not take away: the
// rows MarkOrphanExposures flagged when their app was removed while
// Tailscale was out of reach. The remote reconcile removes such an entry,
// if it is still the one Hearth wrote, and then the row.
func (s *Store) OrphanExposures(ctx context.Context) ([]Exposure, error) {
	return listWhere(ctx, s.db, `managed = 1 AND orphan = 1`, `deleted_at, id`)
}

// MarkOrphanExposures flags the live tailnet entries of an app as left behind
// in tailscale serve, for the reconcile to remove once Tailscale can be
// reached. Only called when they could not be removed here and now.
func (s *Store) MarkOrphanExposures(ctx context.Context, appID string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE exposures SET orphan = 1 WHERE app_id = ? AND managed = 1 AND kind = '`+KindTailscaleServe+`' AND deleted_at IS NULL`, appID); err != nil {
		return fmt.Errorf("mark orphan exposures of %q: %w", appID, err)
	}
	return nil
}

// DeleteExposure removes one exposure row for good, after an orphan's entry
// has been dealt with.
func (s *Store) DeleteExposure(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM exposures WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete exposure %q: %w", id, err)
	}
	return nil
}

// ReleaseExposures ends Hearth's ownership of an app's live entries without
// touching them (unpublish --keep-serve): the entries stay exactly as they
// are, are never flagged as orphans, and the remote reconcile stops counting
// them as its own.
func (s *Store) ReleaseExposures(ctx context.Context, appID string, now int64) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE exposures SET managed = 0, deleted_at = ? WHERE app_id = ? AND deleted_at IS NULL`, now, appID); err != nil {
		return fmt.Errorf("release exposures of %q: %w", appID, err)
	}
	return nil
}

func listWhere(ctx context.Context, q dbtx, where, order string) ([]Exposure, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+exposureColumns+` FROM exposures WHERE `+where+` ORDER BY `+order)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	defer rows.Close()
	out := []Exposure{}
	for rows.Next() {
		var e Exposure
		var managed int
		if err := rows.Scan(&e.ID, &e.AppID, &e.Kind, &e.RemotePort, &e.Target, &e.URL, &managed, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan exposure: %w", err)
		}
		e.Managed = managed != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// SoftDeleteExposures marks all live exposures of an app deleted and returns
// how many rows were affected.
func (s *Store) SoftDeleteExposures(ctx context.Context, appID string, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE exposures SET deleted_at = ? WHERE app_id = ? AND deleted_at IS NULL`, now, appID)
	if err != nil {
		return 0, fmt.Errorf("delete exposures of %q: %w", appID, err)
	}
	return res.RowsAffected()
}

// SetAppLocalURL records (or, with "", clears) where a link's address lives
// on this machine. updated_at is bumped so apps.changed fires.
func (s *Store) SetAppLocalURL(ctx context.Context, id, localURL string, now int64) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE apps SET local_url = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, nullString(localURL), now, id); err != nil {
		return fmt.Errorf("set local url of %q: %w", id, err)
	}
	return nil
}

// SetAppLocalURL is SetAppLocalURL inside a transaction.
func (t *Tx) SetAppLocalURL(ctx context.Context, id, localURL string, now int64) error {
	if _, err := t.q.ExecContext(ctx,
		`UPDATE apps SET local_url = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, nullString(localURL), now, id); err != nil {
		return fmt.Errorf("set local url of %q: %w", id, err)
	}
	return nil
}

// clearTombstone removes every row of a soft-deleted app with this id so the
// id can be published again (M4 批次计划 D6): static versions first — they
// reference the app row — then exposures, then the app row itself. Live apps
// are untouched.
func clearTombstone(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM static_versions WHERE app_id = ? AND app_id IN (SELECT id FROM apps WHERE id = ? AND deleted_at IS NOT NULL)`, id, id); err != nil {
		return fmt.Errorf("clear static versions of %q: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM exposures WHERE app_id = ? AND app_id IN (SELECT id FROM apps WHERE id = ? AND deleted_at IS NOT NULL)`, id, id); err != nil {
		return fmt.Errorf("clear old exposures of %q: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM apps WHERE id = ? AND deleted_at IS NOT NULL`, id); err != nil {
		return fmt.Errorf("clear tombstone of %q: %w", id, err)
	}
	return nil
}
