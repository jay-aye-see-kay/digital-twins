package projection

import (
	"context"
	"database/sql"
	"fmt"
)

// reads is the ReadDB that Read returns: the database, whose one connection keeps the
// statements that it has run (conn.go), and inside a write the write's transaction.
//
// A query runs to its end, whoever gives up on the request that it is for: it is short, and
// database/sql would start two goroutines for each to be able to stop it.
type reads struct {
	db *sql.DB
	// conn is the connection for as long as a write is being made, nil for none: every
	// statement is then its own, and sees what it has written, and one may run while the rows
	// of another are open.
	conn *sql.Conn
	// slot is the trace of the request being served, if any: each statement
	// this runs is marked as the read path's, so its rows go to the trace
	// (trace.go).
	slot *traceSlot
	// kept is what the modules keep of db in memory (kept.go).
	kept *Kept
}

var _ ReadDB = (*reads)(nil)

func (r *reads) on() interface {
	ReadDB
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
} {
	if r.conn != nil {
		return r.conn
	}
	return r.db
}

// asked is ctx for a query, marked as the read path's when a request is traced.
func (r *reads) asked(ctx context.Context) context.Context {
	if ctx.Done() != nil {
		ctx = context.WithoutCancel(ctx)
	}
	if t := r.slot.current(); t != nil && ctx.Value(untracedKey{}) == nil {
		return observing(ctx, t)
	}
	return ctx
}

func (r *reads) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return r.on().QueryContext(r.asked(ctx), query, args...) //nolint:wrapcheck // the database's own answer, as from *sql.DB
}

func (r *reads) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return r.on().QueryRowContext(r.asked(ctx), query, args...)
}

// setReadClock writes the moment that reads are made at, which is the one write that a
// traced request may make.
func (r *reads) setReadClock(ctx context.Context, at string) error {
	ctx = context.WithValue(context.WithoutCancel(ctx), untracedKey{}, true)
	if _, err := r.on().ExecContext(ctx, `UPDATE temp.read_clock SET now = ?`, at); err != nil {
		return fmt.Errorf("%w: set the read clock: %w", ErrDatabase, err)
	}
	return nil
}
