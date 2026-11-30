package store

import (
	"context"
	"fmt"
)

// SetAppHealth records one health check. checkedAt is
// milliseconds. bump also touches updated_at (seconds) so the change shows up
// as apps.changed; pass it only when the state actually changed — a round
// without a change updates health_checked_at alone.
func (s *Store) SetAppHealth(ctx context.Context, id, health string, checkedAt int64, bump bool, now int64) error {
	var (
		query string
		args  []any
	)
	if bump {
		query = `UPDATE apps SET health = ?, health_checked_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`
		args = []any{health, checkedAt, now, id}
	} else {
		query = `UPDATE apps SET health = ?, health_checked_at = ? WHERE id = ? AND deleted_at IS NULL`
		args = []any{health, checkedAt, id}
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("set health of %q: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("set health of %q: %w", id, err)
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}
