package projection

// Read traces (card 060, internal/readtrace). While a request is traced
// (Projection.Trace), every statement the read path runs records, below
// database/sql, the rows the request read of it: the driver's rows are
// wrapped and hash each row as Next returns it, so what is recorded is what
// the request saw, however it scanned it, and nothing runs twice. The read
// path is Projection.Read's stmtCache, which marks the context of each
// statement it runs; the connection (conn.go) sees every statement, the
// ticks' included, so anything else that runs while a request is traced
// makes the trace incomplete instead: a statement outside the read path, or any
// write but the read clock's and those of a Tx.Untraced. Off, it
// costs one atomic load per statement.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sync/atomic"

	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// traceSlot holds the trace of the request being served, if any. One slot
// belongs to a projection.
type traceSlot struct {
	cur atomic.Pointer[readtrace.Trace]
}

func (s *traceSlot) current() *readtrace.Trace {
	if s == nil {
		return nil
	}
	return s.cur.Load()
}

// Trace makes every read record itself in t until Trace(nil). The twin calls
// it around one request, holding the twin, so no other read runs meanwhile.
func (p *Projection) Trace(t *readtrace.Trace) { p.slot.cur.Store(t) }

// observer is what a statement's rows are recorded in: a request's trace,
// or a verifier's collector (Rows).
type observer interface {
	AddRead(query string, args []any, rows []readtrace.Row, eof bool)
}

type (
	observerKey struct{}
	// untracedKey marks a statement that is no input of the request: the read clock's own
	// update, and what a Tx.Untraced runs.
	untracedKey struct{}
)

// observing marks a read path statement's context: its rows go to o.
func observing(ctx context.Context, o observer) context.Context {
	return context.WithValue(ctx, observerKey{}, o)
}

// observe wraps a statement's rows to record them, if the statement came
// down the read path; otherwise, if a request is traced, the trace is
// incomplete: something read the database another way.
func (s *traceSlot) observe(ctx context.Context, query string, args []driver.NamedValue, rows driver.Rows) driver.Rows {
	if o, ok := ctx.Value(observerKey{}).(observer); ok {
		return &observedRows{Rows: rows, o: o, query: query, args: plainArgs(args)}
	}
	if t := s.current(); t != nil && ctx.Value(untracedKey{}) == nil {
		t.Incomplete("a statement ran outside Projection.Read: " + query)
	}
	return rows
}

// wrote marks a traced request's trace incomplete for a statement that may
// write, other than the read clock's own update.
func (s *traceSlot) wrote(ctx context.Context, query string) {
	if t := s.current(); t != nil && ctx.Value(untracedKey{}) == nil {
		t.Incomplete("a statement wrote during the request: " + query)
	}
}

// failed marks a traced request's trace incomplete for a read that failed:
// the request saw an error, which a trace of rows doesn't record.
func (s *traceSlot) failed(ctx context.Context, query string, err error) {
	if t := s.current(); t != nil && ctx.Value(untracedKey{}) == nil {
		t.Incomplete(fmt.Sprintf("a statement failed: %s: %v", query, err))
	}
}

// plainArgs are a statement's arguments as values to run it with again.
func plainArgs(args []driver.NamedValue) []any {
	out := make([]any, len(args))
	for i, a := range args {
		v := a.Value
		if b, ok := v.([]byte); ok {
			v = append([]byte(nil), b...)
		}
		out[i] = v
	}
	return out
}

// observedRows are rows whose every row, as Next returns it, is hashed into
// the observer when they close.
type observedRows struct {
	driver.Rows

	o     observer
	query string
	args  []any
	seen  []readtrace.Row
	eof   bool
	err   error
	done  bool
}

func (r *observedRows) Next(dest []driver.Value) error {
	err := r.Rows.Next(dest)
	switch {
	case err == nil:
		r.seen = append(r.seen, readtrace.HashRow(dest))
	case errors.Is(err, io.EOF):
		r.eof = true
	default:
		r.err = err
	}
	return err //nolint:wrapcheck // the driver's own answer, io.EOF included
}

func (r *observedRows) Close() error {
	err := r.Rows.Close()
	if !r.done {
		r.done = true
		if r.err != nil {
			if t, ok := r.o.(*readtrace.Trace); ok {
				t.Incomplete(fmt.Sprintf("reading %s failed: %v", r.query, r.err))
			}
		} else {
			r.o.AddRead(r.query, r.args, r.seen, r.eof)
		}
	}
	return err //nolint:wrapcheck // the driver's own answer
}

func (r *observedRows) ColumnTypeDatabaseTypeName(i int) string {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeDatabaseTypeName(i)
	}
	return ""
}

func (r *observedRows) ColumnTypeLength(i int) (int64, bool) {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeLength(i)
	}
	return 0, false
}

func (r *observedRows) ColumnTypeNullable(i int) (bool, bool) {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeNullable(i)
	}
	return false, false
}

func (r *observedRows) ColumnTypePrecisionScale(i int) (int64, int64, bool) {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypePrecisionScale(i)
	}
	return 0, 0, false
}

func (r *observedRows) ColumnTypeScanType(i int) reflect.Type {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeScanType(i)
	}
	return reflect.TypeFor[any]()
}

// The wrappers keep what database/sql reads of the driver's (conn_test.go,
// TestDriverIsModerncs).
var (
	_ innerRows = (*observedRows)(nil)
	_ innerStmt = (*observedStmt)(nil)
)

// observedStmt is a statement prepared on the connection (the read path's
// cache prepares each of its statements once): its runs are observed as the
// connection's own are.
type observedStmt struct {
	innerStmt

	conn  *stmtConn
	query string
}

func (s *observedStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	r, err := s.innerStmt.QueryContext(ctx, args)
	if err != nil {
		s.conn.slot.failed(ctx, s.query, err)
		return nil, err //nolint:wrapcheck // the driver's own error
	}
	return s.conn.slot.observe(ctx, s.query, args, r), nil
}

func (s *observedStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	s.conn.slot.wrote(ctx, s.query)
	return s.innerStmt.ExecContext(ctx, args) //nolint:wrapcheck // the driver's own answer
}

// collector gathers every row of one statement, for Rows.
type collector struct {
	rows []readtrace.Row
	eof  bool
}

func (c *collector) AddRead(_ string, _ []any, rows []readtrace.Row, eof bool) {
	c.rows, c.eof = rows, eof
}

// Rows makes the projection current, as Read does, and returns the hash of
// every row a statement returns: what a trace's read is verified against.
// The statement runs as the read path runs it, so its values have the types
// a request saw.
func (p *Projection) Rows(ctx context.Context, query string, args []any) ([]readtrace.Row, error) {
	db, err := p.Read(ctx)
	if err != nil {
		return nil, err
	}
	var c collector
	// QueryAll reads every row, and the observer hashes each as it is read.
	if _, err := QueryAll(observing(ctx, &c), db, func(*sql.Rows) (struct{}, error) { return struct{}{}, nil }, query, args...); err != nil {
		return nil, err
	}
	if !c.eof {
		return nil, fmt.Errorf("%w: %s: rows not read to the end", ErrDatabase, query)
	}
	return c.rows, nil
}
