package statedb

import (
	"context"
	"database/sql"
	"fmt"
)

// reads is what a DB asks: the database, whose one connection keeps the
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
	// kept is what the modules keep of db in memory (kept.go).
	kept *Kept
	// watch is told of every query, for a test (Watch), or nil.
	watch func(query string, args []any)
}

func (r *reads) on() interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
} {
	if r.conn != nil {
		return r.conn
	}
	return r.db
}

// Watch has f told of every query that a read or a rule makes of the state from now on, or if f is
// nil nobody. It is for a test of what is asked.
func Watch(db DB, f func(query string, args []any)) { db.c.watch = f }

// asked is ctx for a query.
func (r *reads) asked(ctx context.Context, query string, args []any) context.Context {
	if r.watch != nil {
		r.watch(query, args)
	}
	if ctx.Done() != nil {
		ctx = context.WithoutCancel(ctx)
	}
	return ctx
}

func (r *reads) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return r.on().QueryContext(r.asked(ctx, query, args), query, args...)
}

func (r *reads) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return r.on().QueryRowContext(r.asked(ctx, query, args), query, args...)
}

// setReadClock writes the moment that reads are made at.
func (r *reads) setReadClock(ctx context.Context, at string) error {
	if _, err := r.on().ExecContext(context.WithoutCancel(ctx), `UPDATE temp.read_clock SET now = ?`, at); err != nil {
		return fmt.Errorf("%w: set the read clock: %w", ErrDatabase, err)
	}
	return nil
}
