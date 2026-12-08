package store

import (
	"context"
	"fmt"
)

// StaticVersionRow is one row of static_versions. CreatedAt is
// stored in milliseconds.
type StaticVersionRow struct {
	AppID     string
	Version   int
	Entry     string
	Files     int
	Bytes     int64
	CreatedAt int64
}

// PublishStaticTx stores a new static app, its first version and its
// exposures (the tailnet entry and the access port, either optional)
// atomically, clearing any tombstone of the same id first.
func (s *Store) PublishStaticTx(ctx context.Context, a App, v StaticVersionRow, exps ...*Exposure) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := clearTombstone(ctx, tx, a.ID); err != nil {
		return err
	}
	if err := insertApp(ctx, tx, a); err != nil {
		return err
	}
	if err := insertExposures(ctx, tx, exps); err != nil {
		return err
	}
	if err := insertStaticVersion(ctx, tx, v); err != nil {
		return err
	}
	return tx.Commit()
}

func insertStaticVersion(ctx context.Context, db execer, v StaticVersionRow) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO static_versions (app_id, version, entry, files, bytes, created_at) VALUES (?,?,?,?,?,?)`,
		v.AppID, v.Version, v.Entry, v.Files, v.Bytes, v.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert static version %q/%d: %w", v.AppID, v.Version, err)
	}
	return nil
}

// AddStaticVersion records a new version of an existing static app and points
// apps.static_version at it, all in one transaction. widgets and integrations
// (raw JSON), workdir ("" clears it) and serviceUnit ("" clears it) are
// written only when non-nil. It returns ErrNotFound for an unknown or deleted app.
func (s *Store) AddStaticVersion(ctx context.Context, appID string, v StaticVersionRow, widgets, integrations, workdir, serviceUnit *string, now int64) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		// the app is updated first: a missing or deleted id must surface as
		// ErrNotFound, not as a foreign-key failure on the version row
		set := `static_version = ?, updated_at = ?`
		args := []any{v.Version, now}
		if widgets != nil {
			w := *widgets
			if w == "" {
				w = "[]"
			}
			set += `, widgets = ?`
			args = append(args, w)
		}
		if integrations != nil {
			i := *integrations
			if i == "" {
				i = "[]"
			}
			set += `, integrations = ?`
			args = append(args, i)
		}
		if workdir != nil {
			set += `, workdir = ?`
			args = append(args, nullString(*workdir))
		}
		if serviceUnit != nil {
			set += `, service_unit = ?`
			args = append(args, *serviceUnit)
		}
		args = append(args, appID)
		res, err := tx.q.ExecContext(ctx, `UPDATE apps SET `+set+` WHERE id = ? AND deleted_at IS NULL`, args...)
		if err != nil {
			return fmt.Errorf("point app %q at version %d: %w", appID, v.Version, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("point app %q at version %d: %w", appID, v.Version, err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return insertStaticVersion(ctx, tx.q, v)
	})
}

// StaticVersions returns the version rows of one app, newest first. The
// result is never nil.
func (r Reads) StaticVersions(ctx context.Context, appID string) ([]StaticVersionRow, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT app_id, version, entry, files, bytes, created_at FROM static_versions WHERE app_id = ? ORDER BY version DESC`, appID)
	if err != nil {
		return nil, fmt.Errorf("list static versions of %q: %w", appID, err)
	}
	defer rows.Close()
	out := []StaticVersionRow{}
	for rows.Next() {
		var v StaticVersionRow
		if err := rows.Scan(&v.AppID, &v.Version, &v.Entry, &v.Files, &v.Bytes, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan static version: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list static versions of %q: %w", appID, err)
	}
	return out, nil
}

// DeleteStaticVersion removes one version row.
func (s *Store) DeleteStaticVersion(ctx context.Context, appID string, version int) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM static_versions WHERE app_id = ? AND version = ?`, appID, version); err != nil {
		return fmt.Errorf("delete static version %q/%d: %w", appID, version, err)
	}
	return nil
}
