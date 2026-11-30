package store

import (
	"context"
	"database/sql"
	"fmt"
	"unicode/utf8"
)

// BarkRef is one place on disk that appears to send Bark notifications
// directly. Snippets are already redacted by the scanner.
type BarkRef struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Kind      string `json:"kind"`
	Snippet   string `json:"snippet"`
	KeyHint   string `json:"key_hint,omitempty"`
	Status    string `json:"status"`
	ScannedAt int64  `json:"scanned_at"`
}

// ReplaceBarkRefs replaces the stored refs under each scanned root with refs.
// Refs outside the scanned roots are left alone.
func (s *Store) ReplaceBarkRefs(ctx context.Context, roots []string, refs []BarkRef) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, root := range roots {
		prefix := root + "/"
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM bark_refs WHERE file = ? OR substr(file, 1, ?) = ?`, root, utf8.RuneCountInString(prefix), prefix); err != nil {
			return fmt.Errorf("clear bark refs under %q: %w", root, err)
		}
	}
	for _, r := range refs {
		status := r.Status
		if status == "" {
			status = "discovered"
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO bark_refs (file, line, kind, snippet, key_hint, status, scanned_at) VALUES (?,?,?,?,?,?,?)`,
			r.File, r.Line, r.Kind, r.Snippet, nullString(r.KeyHint), status, r.ScannedAt); err != nil {
			return fmt.Errorf("insert bark ref: %w", err)
		}
	}
	return tx.Commit()
}

// ListBarkRefs returns every stored ref ordered by file and line. Never nil.
func (s *Store) ListBarkRefs(ctx context.Context) ([]BarkRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT file, line, kind, snippet, key_hint, status, scanned_at FROM bark_refs ORDER BY file, line`)
	if err != nil {
		return nil, fmt.Errorf("list bark refs: %w", err)
	}
	defer rows.Close()
	out := []BarkRef{}
	for rows.Next() {
		var r BarkRef
		var hint sql.NullString
		if err := rows.Scan(&r.File, &r.Line, &r.Kind, &r.Snippet, &hint, &r.Status, &r.ScannedAt); err != nil {
			return nil, fmt.Errorf("scan bark ref: %w", err)
		}
		r.KeyHint = hint.String
		out = append(out, r)
	}
	return out, rows.Err()
}
