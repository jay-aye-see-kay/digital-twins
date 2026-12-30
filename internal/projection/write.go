package projection

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// DB is the state as a rule asks it: a module's Check, a follow-up, a deadline, and what a
// handler shares with those (Projection.Ask).
//
// Get and Has have no error to look at, so that a rule reads as a rule: a query that fails
// panics, and who gave the DB makes that ErrFault. Inside a write, a query may run while
// the rows of another are open; in an Ask it would wait for them for ever, and so does the
// end of a write for rows that nobody closes.
type DB struct {
	ctx context.Context //nolint:containedctx // who asked, for the length of one question
	c   *reads
}

// Context is for a function that takes one beside the DB, as the readers' do.
func (db DB) Context() context.Context { return db.ctx }

// LastWrite is the number and the time of the last write that is done, which is what a
// follow-up and a deadline go by: a check has its own write's.
func (db DB) LastWrite() (seq int64, at time.Time) {
	db.Get(`SELECT applied_seq, last_at FROM meta`, nil, &seq, ScanTime(&at))
	return seq, at
}

// QueryContext implements Querier.
func (db DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.c.QueryContext(ctx, query, args...)
}

// QueryRowContext implements ReadDB.
func (db DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return db.c.QueryRowContext(ctx, query, args...)
}

// Get scans the first row of a query, and says whether there is one.
func (db DB) Get(query string, args []any, into ...any) bool {
	err := db.c.QueryRowContext(db.ctx, query, args...).Scan(into...)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	must(query, err)
	return true
}

// Has is whether a query has a row.
func (db DB) Has(query string, args ...any) (has bool) {
	db.Get(`SELECT EXISTS (`+query+`)`, args, &has)
	return has
}

// All are the rows of a query, each as scan has it: QueryAll as a rule asks it, with no error
// to look at.
func All[T any](db DB, scan func(row *sql.Rows) (T, error), query string, args ...any) []T {
	all, err := QueryAll(db.ctx, db.c, scan, query, args...)
	must(query, err)
	return all
}

func must(query string, err error) {
	if err != nil {
		panic(fmt.Sprintf("%v: %v: %s", ErrDatabase, err, query))
	}
}

// Tx is DB for who changes the state: a module's Apply and its systems.
type Tx struct {
	DB

	p *Projection
}

// Exec runs a statement that has to change one row: a write that was checked names what
// there is, so anything else is a fault, and panics as Get does.
func (tx Tx) Exec(query string, args ...any) {
	if n := tx.ExecAll(query, args...); n != 1 {
		panic(fmt.Sprintf("%d rows changed, not 1: %s", n, query))
	}
}

// ExecAll runs a statement, and is how many rows it changed.
func (tx Tx) ExecAll(query string, args ...any) int64 {
	res, err := tx.ExecContext(tx.ctx, query, args...)
	must(query, err)
	n, err := res.RowsAffected()
	must(query, err)
	return n
}

// ExecContext runs a statement, for who looks at its error.
func (tx Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	tx.p.wrote++
	return tx.c.conn.ExecContext(ctx, query, args...) //nolint:wrapcheck // the database's own answer, as from *sql.DB
}

// Around sees a write from both sides. It is called once the write is checked, with the
// state as the write finds it, and what it returns, if not nil, with the state as the
// write and the systems leave it. An error of the first refuses the write, as Check's
// does. One of the second is a fault.
type Around func(tx Tx, ev eventlog.Event) (after func() error, err error)

// Atomically does all of fn or nothing: an error or a panic, which becomes ErrFault, rolls
// it back. One inside another can fail by itself.
//
//nolint:contextcheck,nolintlint // contextcheck reads it here: a write is nobody's to cancel half way
func (p *Projection) Atomically(fn func(tx Tx) error) error {
	ctx := context.Background()
	tx := Tx{DB{ctx, p.reads}, p}
	if p.reads.conn != nil {
		return p.nested(ctx, tx, fn)
	}
	conn, err := p.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("%w: connection: %w", ErrDatabase, err)
	}
	defer conn.Close() //nolint:errcheck // it only gives it back
	// Not database/sql's own transaction, which starts a goroutine for each query in it.
	var t driver.Tx
	if err := conn.Raw(func(c any) (err error) {
		t, err = c.(driver.ConnBeginTx).BeginTx(ctx, driver.TxOptions{}) //nolint:forcetypeassert // openDB's connections have it
		return err                                                       //nolint:wrapcheck // below
	}); err != nil {
		return fmt.Errorf("%w: begin: %w", ErrDatabase, err)
	}
	p.reads.conn = conn
	defer func() { p.reads.conn = nil }()
	return p.attempt(tx, fn, t.Commit, t.Rollback)
}

// Joined is Atomically, but that inside another it is part of that one, and fails with it.
func (p *Projection) Joined(fn func(tx Tx) error) error {
	if p.reads.conn == nil {
		return p.Atomically(fn)
	}
	return fn(Tx{DB{context.Background(), p.reads}, p})
}

// Untraced is the transaction as whoever records beside a request's read trace has it
// (engine.Held.UseUp): what it reads is no input of the request's, and what it writes
// none of its answer's.
func (tx Tx) Untraced() Tx {
	tx.ctx = context.WithValue(tx.ctx, untracedKey{}, true)
	return tx
}

// nested is Atomically inside another, as a savepoint.
func (p *Projection) nested(ctx context.Context, tx Tx, fn func(tx Tx) error) error {
	run := func(queries ...string) func() error {
		return func() error {
			for _, q := range queries {
				if _, err := p.reads.conn.ExecContext(ctx, q); err != nil {
					return fmt.Errorf("%s: %w", q, err)
				}
			}
			return nil
		}
	}
	if err := run(sqlNest)(); err != nil {
		return fmt.Errorf("%w: %w", ErrDatabase, err)
	}
	return p.attempt(tx, fn, run(sqlUnnest), run(sqlNestBack, sqlUnnest)) // a savepoint outlives its rollback
}

// Atomically's statements inside another.
const (
	sqlNest     = "SAVEPOINT nested"
	sqlUnnest   = "RELEASE nested"
	sqlNestBack = "ROLLBACK TO nested"
)

// attempt runs fn and commits it, or if either fails has all be as it was.
func (p *Projection) attempt(tx Tx, fn func(tx Tx) error, commit, rollback func() error) error {
	applied, last, wrote, at := p.applied, p.last, p.wrote, p.at
	err := Caught(func() error { return fn(tx) })
	p.at = at
	if err == nil {
		if err = commit(); err == nil {
			return nil
		}
		err = fmt.Errorf("%w: commit: %w", ErrDatabase, err)
	}
	if rerr := rollback(); rerr != nil {
		err = errors.Join(err, fmt.Errorf("%w: %w: %w", ErrDatabase, ErrRollback, rerr))
	}
	p.applied, p.last = applied, last
	p.states++
	p.readClock = "" // whose table is rolled back too
	if p.wrote != wrote {
		p.reads.kept.drop() // it may have rows that are no more
	}
	return err
}

// Ask has fn ask the state as a rule does, at the moment that a Read would.
func (p *Projection) Ask(ctx context.Context, fn func(db DB) error) error {
	if _, err := p.Read(ctx); err != nil {
		return err
	}
	return Caught(func() error { return fn(DB{ctx, p.reads}) })
}

// Do does one write, which has its time and its number, inside Atomically: its module
// checks it and changes the rows, and then the systems run. The error is the module's
// refusal, with nothing written, or ErrFault.
func (p *Projection) Do(tx Tx, ev eventlog.Event, around Around) error {
	m := p.byType[ev.Type()]
	if m == nil {
		return fmt.Errorf("%w: %s", eventlog.ErrUnknownType, ev.Type())
	}
	p.at = ev.At
	if err := p.check(tx.DB, m, ev); err != nil {
		return err
	}
	var after func() error
	if around != nil {
		var err error
		if after, err = around(tx, ev); err != nil {
			return fmt.Errorf("event %d (%s): %w", ev.Seq, ev.Type(), err)
		}
	}
	fault := func(what string, err error) error {
		return fmt.Errorf("%w: event %d (%s): %s: %s", ErrFault, ev.Seq, ev.Type(), what, err.Error())
	}
	if m.Apply != nil {
		if err := m.Apply(tx, ev); err != nil {
			return fault(m.Name, err)
		}
	}
	for _, m := range p.modules {
		for _, s := range m.Systems {
			if s.Runs != nil && !s.Runs[ev.Type()] {
				continue
			}
			if err := s.Run(tx, ev); err != nil {
				return fault(m.Name+"."+s.Name, err)
			}
		}
	}
	tx.Exec(`UPDATE meta SET applied_seq = ?, last_at = ?`, ev.Seq, FormatTime(ev.At))
	p.applied, p.last = ev.Seq, ev.At
	p.states++
	if after != nil {
		if err := after(); err != nil {
			return fault("after it", err)
		}
	}
	return nil
}

// Check is what Do would refuse a write for, inside Ask.
func (p *Projection) Check(db DB, ev eventlog.Event) error {
	m := p.byType[ev.Type()]
	if m == nil {
		return fmt.Errorf("%w: %s", eventlog.ErrUnknownType, ev.Type())
	}
	return p.check(db, m, ev)
}

func (p *Projection) check(db DB, m *Module, ev eventlog.Event) error {
	var err error
	if m.Check != nil {
		err = m.Check(db, ev)
	}
	for _, o := range p.modules {
		if err == nil && o.Objects != nil {
			err = o.Objects(db, ev)
		}
	}
	if err != nil {
		return fmt.Errorf("event %d (%s): %w", ev.Seq, ev.Type(), err)
	}
	return nil
}

// Caught runs fn, and makes a panic ErrFault, which says where it was.
func Caught(fn func() error) (err error) {
	defer func() {
		if thrown := recover(); thrown != nil {
			err = fmt.Errorf("%w: %v (%s)", ErrFault, thrown, strings.Join(thrownAt(), " < "))
		}
	}()
	return fn()
}

// thrownAt are the calls that a panic came through, the last first. Only a deferred
// function that recovers it can ask.
func thrownAt() []string {
	calls := make([]uintptr, 64)
	frames := runtime.CallersFrames(calls[:runtime.Callers(1, calls)])
	at := make([]string, 0, 6)
	for thrown := false; len(at) < 6; {
		f, more := frames.Next()
		switch {
		case f.Function == "runtime.gopanic":
			thrown, at = true, at[:0]
		case thrown && !strings.HasPrefix(f.Function, "runtime."):
			file := f.File
			if _, inModule, ok := strings.Cut(file, "/digital-twins/"); ok {
				file = inModule
			}
			at = append(at, fmt.Sprintf("%s:%d", file, f.Line))
		}
		if !more {
			break
		}
	}
	return at
}
