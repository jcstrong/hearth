package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// dbtx is what both *sql.DB and *sql.Conn offer; reads work on either.
type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Reads is the read side of the UI tables. Store.Reads() reads from the pool;
// Tx embeds one bound to the transaction's connection. The pool holds a single
// connection, so code inside WithTx must read through the Tx, never the Store.
type Reads struct{ q dbtx }

// Reads returns a reader on the connection pool.
func (s *Store) Reads() Reads { return Reads{q: s.db} }

// Tx is a write transaction. Reads see the transaction's own writes.
type Tx struct {
	Reads
}

// WithTx runs fn inside a BEGIN IMMEDIATE transaction: the write lock is taken
// up front, so a concurrent writer in another process (CLI, MCP) waits for the
// busy timeout instead of failing halfway. fn's error rolls the transaction
// back and is returned as is.
func (s *Store) WithTx(ctx context.Context, fn func(tx *Tx) error) (err error) {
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
			// The caller's context may be what failed; roll back regardless.
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		}
	}()
	if err := fn(&Tx{Reads{q: conn}}); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	committed = true
	return nil
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
