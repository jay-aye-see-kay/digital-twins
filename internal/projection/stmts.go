package projection

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// maxCachedStatements bounds the statement cache. The reads' SQL is written
// in the code, so there are a few hundred distinct statements; a query built
// with values in its text would only miss the cache, never grow it past this.
const maxCachedStatements = 2048

// stmtCache is the ReadDB that Read returns: the database, with each read
// statement prepared once and kept. Parsing and planning a statement cost
// more than running it, and in modernc's SQLite every allocation the parser
// makes takes one process-wide lock, so twins in one process (the agreement
// tests run dozens) queued on it (card 055). A prepared statement gives
// exactly the rows the same text would: SQLite re-prepares it itself if the
// schema changes.
//
// The database has one connection, which never expires, so a statement is
// prepared on it once. Reads may come from more than one goroutine of one
// request (gqlgen resolves fields concurrently), hence the lock.
type stmtCache struct {
	db *sql.DB
	// tx is the write being made, nil for none. It has the one connection, so every
	// statement is then its own, and sees what it has written. The connection keeps those
	// (conn.go).
	tx *sql.Tx
	// slot is the trace of the request being served, if any: each statement
	// this runs is marked as the read path's, so its rows go to the trace
	// (trace.go).
	slot *traceSlot
	// kept is what the modules keep of db in memory (kept.go).
	kept *Kept

	mu    sync.Mutex
	stmts map[string]*sql.Stmt
}

var _ ReadDB = (*stmtCache)(nil)

func newStmtCache(db *sql.DB, slot *traceSlot) *stmtCache {
	return &stmtCache{db: db, slot: slot, kept: &Kept{by: map[any]any{}}, stmts: map[string]*sql.Stmt{}}
}

// traced marks ctx as the read path's, when a request is traced.
func (c *stmtCache) traced(ctx context.Context) context.Context {
	if t := c.slot.current(); t != nil && ctx.Value(untracedKey{}) == nil {
		return observing(ctx, t)
	}
	return ctx
}

// prepared is the statement for query, prepared now if it isn't yet, or nil
// if the cache is full or the query doesn't prepare. The caller then runs the
// query unprepared, so a query that is wrong fails as it always did.
func (c *stmtCache) prepared(ctx context.Context, query string) *sql.Stmt {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.stmts[query]; ok {
		return s
	}
	if len(c.stmts) >= maxCachedStatements {
		return nil
	}
	s, err := c.db.PrepareContext(ctx, query) //nolint:sqlclosecheck // the cache keeps it; close closes it
	if err != nil {
		return nil
	}
	c.stmts[query] = s
	return s
}

// QueryContext runs query as a prepared statement.
func (c *stmtCache) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	ctx = c.traced(ctx)
	if c.tx != nil {
		return c.tx.QueryContext(ctx, query, args...) //nolint:wrapcheck // the database's own answer, as from *sql.DB
	}
	if s := c.prepared(ctx, query); s != nil { //nolint:sqlclosecheck // the cache owns it (close)
		return s.QueryContext(ctx, args...) //nolint:wrapcheck // the database's own answer, as from *sql.DB
	}
	return c.db.QueryContext(ctx, query, args...) //nolint:wrapcheck // as above
}

// QueryRowContext runs query as a prepared statement.
func (c *stmtCache) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	ctx = c.traced(ctx)
	if c.tx != nil {
		return c.tx.QueryRowContext(ctx, query, args...)
	}
	if s := c.prepared(ctx, query); s != nil { //nolint:sqlclosecheck // the cache owns it (close)
		return s.QueryRowContext(ctx, args...)
	}
	return c.db.QueryRowContext(ctx, query, args...)
}

// setReadClock writes the moment that reads are made at, which is the one write that a
// traced request may make.
func (c *stmtCache) setReadClock(ctx context.Context, at string) error {
	ctx = context.WithValue(ctx, untracedKey{}, true)
	const query = `UPDATE temp.read_clock SET now = ?`
	var err error
	if c.tx != nil {
		_, err = c.tx.ExecContext(ctx, query, at)
	} else {
		_, err = c.db.ExecContext(ctx, query, at)
	}
	if err != nil {
		return fmt.Errorf("%w: set the read clock: %w", ErrDatabase, err)
	}
	return nil
}

// close closes every statement, before the database is closed or replaced.
func (c *stmtCache) close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var errs []error
	for _, q := range slices.Sorted(maps.Keys(c.stmts)) {
		if err := c.stmts[q].Close(); err != nil {
			errs = append(errs, fmt.Errorf("%w: close statement: %w", ErrDatabase, err))
		}
		delete(c.stmts, q)
	}
	return errors.Join(errs...)
}
