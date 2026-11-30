// Package store owns the SQLite database: opening, migrations and data access.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// ErrNotFound is returned when a row does not exist (or is already deleted).
var ErrNotFound = errors.New("not found")

// SQLite's answer to "another connection holds the lock right now": SQLITE_BUSY,
// and SQLITE_LOCKED for a table another connection locked.
const (
	sqliteBusy   = 5
	sqliteLocked = 6
)

// busyTimeout is how long SQLite waits for another process's lock. Steps it
// does not wait through are retried by Open for as long again.
const (
	busyTimeout    = 5 * time.Second
	openRetryFirst = 5 * time.Millisecond
	openRetryMax   = 50 * time.Millisecond
)

// isLocked says whether err is SQLite refusing to wait for a lock.
func isLocked(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && (se.Code() == sqliteBusy || se.Code() == sqliteLocked)
}

// Store wraps the SQLite connection pool.
type Store struct {
	db *sql.DB
}

// Open creates dataDir if needed, opens <dataDir>/hearth.db in WAL mode and
// applies any pending migrations.
func Open(ctx context.Context, dataDir string) (*Store, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	u := url.URL{
		Scheme:   "file",
		Path:     filepath.Join(abs, "hearth.db"),
		RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)",
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// M0: a single connection avoids SQLite write-lock contention.
	db.SetMaxOpenConns(1)
	st := &Store{db: db}
	if err := st.ready(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

// ready opens the first connection and applies the pending migrations. When
// another process opens the same new database at the same moment (a CLI
// command next to a starting hearth serve), either step can come back
// "database is locked" at once: the busy timeout does not cover the switch to
// WAL, and SQLite answers a wait that could deadlock with BUSY instead of
// waiting. So both are tried again for as long as the busy timeout; every
// step is safe to repeat.
func (s *Store) ready(ctx context.Context) error {
	deadline := time.Now().Add(busyTimeout)
	delay := openRetryFirst
	for {
		err := s.openOnce(ctx)
		if err == nil || !isLocked(err) || time.Now().After(deadline) {
			return err
		}
		if err := sleepContext(ctx, delay); err != nil {
			return err
		}
		delay = min(delay*2, openRetryMax)
	}
}

func (s *Store) openOnce(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	return s.migrate(ctx)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// AppliedMigrations lists applied migration versions in order.
func (s *Store) AppliedMigrations(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// migrationVersion turns "0001_init.sql" into "0001".
func migrationVersion(name string) string {
	base := strings.TrimSuffix(name, ".sql")
	if i := strings.IndexByte(base, '_'); i > 0 {
		return base[:i]
	}
	return base
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		version := migrationVersion(e.Name())
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&n); err != nil {
			return fmt.Errorf("check migration %s: %w", version, err)
		}
		if n > 0 {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return fmt.Errorf("read migration %s: %w", e.Name(), err)
		}
		if err := s.applyMigration(ctx, version, string(body)); err != nil {
			return fmt.Errorf("apply migration %s: %w", e.Name(), err)
		}
	}
	return nil
}

// applyMigration runs one migration and records its version. Both happen
// inside a BEGIN IMMEDIATE transaction that looks the version up again once
// it holds the write lock: two processes that open the same new database at
// once both find the version missing in migrate, and only the one that gets
// the lock first may apply it. The other then finds it recorded and moves on.
func (s *Store) applyMigration(ctx context.Context, version, body string) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		}
	}()
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&n); err != nil {
		return fmt.Errorf("check migration %s: %w", version, err)
	}
	if n == 0 {
		if _, err := conn.ExecContext(ctx, body); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, time.Now().Unix()); err != nil {
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	committed = true
	return nil
}
