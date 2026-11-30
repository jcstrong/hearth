package store

import (
	"context"
	"errors"
	"fmt"
)

// SnapshotRow is one automatic snapshot of the home screen. State is the JSON
// of everything a restore writes back; the service owns its shape. Hash is the
// digest of that JSON, so two rows never hold the same state. Times are milliseconds.
type SnapshotRow struct {
	ID        string
	Hash      string
	State     string
	Summary   string
	Origin    string
	CreatedAt int64
	UpdatedAt int64
}

const snapshotColumns = `id, hash, state, summary, origin, created_at, updated_at`

func scanSnapshot(r rowScanner) (SnapshotRow, error) {
	var s SnapshotRow
	err := r.Scan(&s.ID, &s.Hash, &s.State, &s.Summary, &s.Origin, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

// PutSnapshot stores a snapshot. When one with the same hash exists already,
// nothing new is written and only that row's updated_at moves on; inserted then
// says which of the two happened and row is what is stored now.
func (t *Tx) PutSnapshot(ctx context.Context, s SnapshotRow) (row SnapshotRow, inserted bool, err error) {
	old, err := t.GetSnapshotByHash(ctx, s.Hash)
	switch {
	case err == nil:
		if _, err := t.q.ExecContext(ctx, `UPDATE snapshots SET updated_at = ? WHERE id = ?`, s.UpdatedAt, old.ID); err != nil {
			return SnapshotRow{}, false, fmt.Errorf("touch snapshot %q: %w", old.ID, err)
		}
		old.UpdatedAt = s.UpdatedAt
		return old, false, nil
	case !errors.Is(err, ErrNotFound):
		return SnapshotRow{}, false, err
	}
	if _, err := t.q.ExecContext(ctx,
		`INSERT INTO snapshots (`+snapshotColumns+`) VALUES (?,?,?,?,?,?,?)`,
		s.ID, s.Hash, s.State, s.Summary, s.Origin, s.CreatedAt, s.UpdatedAt); err != nil {
		return SnapshotRow{}, false, fmt.Errorf("insert snapshot %q: %w", s.ID, err)
	}
	return s, true, nil
}

// GetSnapshot returns one snapshot or ErrNotFound.
func (r Reads) GetSnapshot(ctx context.Context, id string) (SnapshotRow, error) {
	s, err := scanSnapshot(r.q.QueryRowContext(ctx, `SELECT `+snapshotColumns+` FROM snapshots WHERE id = ?`, id))
	if isNoRows(err) {
		return SnapshotRow{}, ErrNotFound
	}
	if err != nil {
		return SnapshotRow{}, fmt.Errorf("get snapshot %q: %w", id, err)
	}
	return s, nil
}

// GetSnapshotByHash returns the snapshot whose content hashes to hash, or ErrNotFound.
func (r Reads) GetSnapshotByHash(ctx context.Context, hash string) (SnapshotRow, error) {
	s, err := scanSnapshot(r.q.QueryRowContext(ctx, `SELECT `+snapshotColumns+` FROM snapshots WHERE hash = ?`, hash))
	if isNoRows(err) {
		return SnapshotRow{}, ErrNotFound
	}
	if err != nil {
		return SnapshotRow{}, fmt.Errorf("get snapshot by hash: %w", err)
	}
	return s, nil
}

// TouchSnapshot moves a snapshot's updated_at to at; ErrNotFound if it is gone.
func (t *Tx) TouchSnapshot(ctx context.Context, id string, at int64) error {
	res, err := t.q.ExecContext(ctx, `UPDATE snapshots SET updated_at = ? WHERE id = ?`, at, id)
	if err != nil {
		return fmt.Errorf("touch snapshot %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListSnapshots returns every snapshot, the one updated last first. Never nil.
func (r Reads) ListSnapshots(ctx context.Context) ([]SnapshotRow, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+snapshotColumns+` FROM snapshots
		ORDER BY updated_at DESC, created_at DESC, rowid DESC`)
	if err != nil {
		return nil, fmt.Errorf("list snapshots: %w", err)
	}
	defer rows.Close()
	out := []SnapshotRow{}
	for rows.Next() {
		s, err := scanSnapshot(rows)
		if err != nil {
			return nil, fmt.Errorf("scan snapshot: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// TrimSnapshots deletes every snapshot beyond the newest keep. Which ones are
// newest follows the order of ListSnapshots.
func (t *Tx) TrimSnapshots(ctx context.Context, keep int) error {
	if _, err := t.q.ExecContext(ctx, `DELETE FROM snapshots WHERE id NOT IN
		(SELECT id FROM snapshots ORDER BY updated_at DESC, created_at DESC, rowid DESC LIMIT ?)`, keep); err != nil {
		return fmt.Errorf("trim snapshots: %w", err)
	}
	return nil
}

// SnapshotsStamp summarises the snapshots table so a poller notices any change:
// how many there are and the newest updated_at.
func (r Reads) SnapshotsStamp(ctx context.Context) (count int, maxUpdated int64, err error) {
	err = r.q.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM snapshots), COALESCE((SELECT MAX(updated_at) FROM snapshots), 0)`).Scan(&count, &maxUpdated)
	if err != nil {
		return 0, 0, fmt.Errorf("snapshots stamp: %w", err)
	}
	return count, maxUpdated, nil
}

// DecorationChangeStamp summarises the changes that reshape the home screen
// (layouts, theme, palettes, app looks, settings): the newest sequence number
// and when that change was made. Both are 0 without such a change.
func (r Reads) DecorationChangeStamp(ctx context.Context) (seq, lastAt int64, err error) {
	err = r.q.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0), COALESCE(MAX(created_at), 0) FROM changes
		WHERE kind IN ('layout', 'theme', 'palette', 'appearance', 'app', 'settings')`).Scan(&seq, &lastAt)
	if err != nil {
		return 0, 0, fmt.Errorf("decoration change stamp: %w", err)
	}
	return seq, lastAt, nil
}

// DeleteLayout removes a stored layout so that it follows its source again;
// ErrNotFound if it was not stored.
func (t *Tx) DeleteLayout(ctx context.Context, id string) error {
	res, err := t.q.ExecContext(ctx, `DELETE FROM layouts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete layout %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
