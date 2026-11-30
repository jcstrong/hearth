package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Setting returns a setting value on the read side; ok is false when unset.
func (r Reads) Setting(ctx context.Context, key string) (value string, ok bool, err error) {
	err = r.q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get setting %q: %w", key, err)
	}
	return value, true, nil
}

// PutSetting upserts a setting inside a transaction.
func (t *Tx) PutSetting(ctx context.Context, key, value string) error {
	if _, err := t.q.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return fmt.Errorf("put setting %q: %w", key, err)
	}
	return nil
}
