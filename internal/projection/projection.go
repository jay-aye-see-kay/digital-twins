// Package projection is the SQLite read model of the event log: the tables
// the GraphQL and REST APIs read, kept in step one event per tick.
//
// The engine here knows nothing about GitHub. A Module owns a domain's tables,
// the event types it applies and the systems that compute its derived state;
// orgproj is the organisation domain's module, and prproj the pull request
// domain's. Projection is an eventlog.Observer, so the log
// applies each event to it before recording the event, and an error from it
// breaks the log: the projection is the one fallible observer.
//
// One tick is: apply the event (the module that owns its type), then run
// every module's systems in order, all in one transaction. A failure rolls the
// transaction back, so the database never holds half a tick. Nothing else
// writes to the database.
//
// What a read sees is what the log has admitted. The log holds future-dated
// events in its schedule and only admits (and so applies) them when the clock
// reaches them, so the projection holds exactly what is visible at the clock's
// now. A wall clock moves unannounced, so reads go through Read, which first
// runs the function given to Bind (the server binds Log.Release): a read can't
// see a projection that is behind the clock, and fails if it can't be made
// current. An observer of the log, which runs while an event is admitted, reads
// inside Pinned instead.
//
// Like the log, a Projection is not safe for concurrent use.
package projection

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Sentinel errors.
var (
	// ErrOutOfOrder means an event arrived that isn't the next in sequence.
	ErrOutOfOrder = errors.New("event out of sequence order")
	// ErrNoModule means no module applies the event's type.
	ErrNoModule = errors.New("no module applies this event type")
	// ErrDuplicateType means two modules claim one event type.
	ErrDuplicateType = errors.New("event type claimed by two modules")
	// ErrUndecided means that a system doesn't say whether it runs for an event type.
	ErrUndecided = errors.New("nobody has decided whether a system runs for this event type")
	// ErrApply means a module failed to apply an event.
	ErrApply = errors.New("apply event")
	// ErrSystem means a system failed.
	ErrSystem = errors.New("system")
	// ErrDatabase means a SQLite operation failed.
	ErrDatabase = errors.New("database")
	// ErrUnbound means a read was attempted before Bind gave the projection
	// its freshness function.
	ErrUnbound = errors.New("projection is not bound to a log")
	// ErrPinned means Pinned was called from inside Pinned.
	ErrPinned = errors.New("projection is already pinned")
	// ErrStale means the freshness function failed, so the read was refused
	// rather than served from state that might not be current.
	ErrStale = errors.New("projection could not be made current")
)

// Module is one domain's part of the projection.
type Module interface {
	// Name identifies the module in errors.
	Name() string
	// Types lists the event types the module applies.
	Types() []eventlog.Type
	// Schema is the module's DDL: CREATE TABLE and CREATE INDEX statements,
	// run in order when the projection is created or rebuilt. Tables use
	// foreign keys, so list a table after the ones it references.
	Schema() []string
	// Apply records the direct effect of an event of one of the module's
	// types: the rows it creates and the fields it sets from the payload.
	// Derived state is not computed here but by a system.
	Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error
	// Systems are the module's derived-state systems, in the order they run.
	Systems() []System
}

// System computes derived state after an event is applied, in the same tick:
// counts, effective permissions, timestamps. It sees every event, including
// other modules', and does nothing for the ones it doesn't care about.
// Brute-force recalculation from the tables is fine at test scale.
type System struct {
	Name string
	// Runs says of every event type of the projection whether the system runs for it, or is
	// nil for one that sees every event. It is for a system that costs too much to run for
	// all, and that would leave its state wrong if one were forgotten: New refuses a type
	// that isn't there.
	Runs map[eventlog.Type]bool
	Run  func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error
}

// Projection is the SQLite database and the modules that fill it. Create one
// with New.
type Projection struct {
	modules []Module
	systems []moduleSystem // theirs, in the order they run
	byType  map[eventlog.Type]Module
	db      *sql.DB
	reads   *stmtCache // the reads' prepared statements on db (stmts.go)
	slot    *traceSlot // the trace of the request being read, if any (trace.go)
	applied int64
	fresh   func() (time.Time, error)
	// pin is the moment reads are made at inside Pinned, nil outside it.
	pin *time.Time
	// held is the same from Hold to Release.
	held *time.Time
	// readAt is the read clock as the last Read set it (ReadState), and
	// readClock what it wrote to temp.read_clock in db ("" for nothing yet).
	readAt    time.Time
	readClock string
	again     bool // Reused
}

type moduleSystem struct {
	System

	module string
}

var _ eventlog.Observer = (*Projection)(nil)

// New returns an empty projection of the given modules, in an in-memory
// database: the first of a process makes the tables, and the ones after copy
// them (empty, image.go). Subscribe it to the log, then feed it the events the log already
// holds (Log.Events) or call Rebuild with them.
func New(modules ...Module) (*Projection, error) {
	p, err := unopened(modules)
	if err != nil {
		return nil, err
	}
	db, err := p.empty(context.Background())
	if err != nil {
		return nil, err
	}
	p.db, p.reads = db, newStmtCache(db, p.slot)
	return p, nil
}

// unopened is a projection of the modules that has no database yet.
func unopened(modules []Module) (*Projection, error) {
	p := &Projection{modules: modules, byType: map[eventlog.Type]Module{}, slot: &traceSlot{}}
	for _, m := range modules {
		for _, typ := range m.Types() {
			if other, dup := p.byType[typ]; dup {
				return nil, fmt.Errorf("%w: %s (%s and %s)", ErrDuplicateType, typ, other.Name(), m.Name())
			}
			p.byType[typ] = m
		}
		for _, s := range m.Systems() {
			p.systems = append(p.systems, moduleSystem{s, m.Name()})
		}
	}
	for _, s := range p.systems {
		for _, typ := range p.EventTypes() {
			if _, decided := s.Runs[typ]; s.Runs != nil && !decided {
				return nil, fmt.Errorf("%w: %s.%s, %s", ErrUndecided, s.module, s.Name, typ)
			}
		}
	}
	return p, nil
}

// connect opens an empty in-memory database.
func (p *Projection) connect() *sql.DB {
	// One in-memory database lives in one connection, so the pool holds exactly
	// one, which never expires. That also serialises every statement, which is
	// the single-writer rule. Rows must be fully read (and closed) before the
	// next statement runs. The connection keeps the statements it runs (conn.go).
	return oneConn(openDB("file::memory:?_pragma=foreign_keys(1)", p.slot))
}

// readClockSchema makes the read clock: the moment the current read is made
// at, set by Read. It is a temporary table, so it is not part of the
// projection's state: a rebuild doesn't carry it, nor does an image, and
// nothing a tick writes depends on it.
func readClockSchema() []string {
	return []string{`CREATE TEMP TABLE read_clock (now TEXT NOT NULL) STRICT`,
		`INSERT INTO temp.read_clock (now) VALUES ('')`}
}

// open creates an empty database with every module's schema.
func (p *Projection) open(ctx context.Context) (*sql.DB, error) {
	db := p.connect()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%w: begin: %w", ErrDatabase, err), db.Close())
	}
	if err := p.createSchema(ctx, tx); err != nil {
		return nil, errors.Join(err, tx.Rollback(), db.Close())
	}
	for _, s := range readClockSchema() {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return nil, errors.Join(fmt.Errorf("%w: read clock: %w", ErrDatabase, err), tx.Rollback(), db.Close())
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Join(fmt.Errorf("%w: commit schema: %w", ErrDatabase, err), db.Close())
	}
	return db, nil
}

func (p *Projection) createSchema(ctx context.Context, tx *sql.Tx) error {
	stmts := []string{`CREATE TABLE meta (key TEXT PRIMARY KEY, value INTEGER NOT NULL) STRICT`,
		`INSERT INTO meta (key, value) VALUES ('applied_seq', 0)`}
	for _, m := range p.modules {
		stmts = append(stmts, m.Schema()...)
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("%w: schema: %w: %s", ErrDatabase, err, s)
		}
	}
	return nil
}

// Observe implements eventlog.Observer: one event, one tick, one transaction. A tick that
// panics is rolled back as one that fails: left open, its transaction would keep the one
// connection, and the next tick would wait for it for ever, holding the twin.
func (p *Projection) Observe(ev eventlog.Event) error {
	ctx := context.WithValue(context.Background(), keptKey{}, p.reads.kept)
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: begin: %w", ErrDatabase, err)
	}
	if err := p.tick(ctx, tx, ev); err != nil {
		p.reads.kept.drop() // it may have rows of the tick
		return errors.Join(err, tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		p.reads.kept.drop()
		return fmt.Errorf("%w: commit: %w", ErrDatabase, err)
	}
	p.applied = ev.Seq
	return nil
}

// tick applies one event and runs the systems, inside tx.
func (p *Projection) tick(ctx context.Context, tx *sql.Tx, ev eventlog.Event) (err error) {
	defer func() {
		if thrown := recover(); thrown != nil {
			err = fmt.Errorf("%w: event %d (%s): %w", ErrApply, ev.Seq, ev.Type(), eventlog.Panicked(thrown))
		}
	}()
	if want := p.applied + 1; ev.Seq != want {
		return fmt.Errorf("%w: got %d, want %d", ErrOutOfOrder, ev.Seq, want)
	}
	m, ok := p.byType[ev.Type()]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoModule, ev.Type())
	}
	if err := m.Apply(ctx, tx, ev); err != nil {
		return fmt.Errorf("%w: event %d (%s): %s: %w", ErrApply, ev.Seq, ev.Type(), m.Name(), err)
	}
	for _, s := range p.systems {
		if s.Runs != nil && !s.Runs[ev.Type()] {
			continue
		}
		if err := s.Run(ctx, tx, ev); err != nil {
			return fmt.Errorf("%w: event %d (%s): %s.%s: %w", ErrSystem, ev.Seq, ev.Type(), s.module, s.Name, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'applied_seq'`, ev.Seq); err != nil {
		return fmt.Errorf("%w: record sequence: %w", ErrDatabase, err)
	}
	return nil
}

// Rebuild replaces the database with one built from events, which must be the
// log's recorded events from sequence 1 (Log.Events). It builds a fresh
// database and swaps it in only if every event applies, so a failure leaves
// the projection as it was. The result is identical to applying the events
// one by one: that is what the tests check.
func (p *Projection) Rebuild(events []eventlog.Event) error {
	ctx := context.Background()
	fresh := &Projection{modules: p.modules, systems: p.systems, byType: p.byType, slot: p.slot}
	db, err := p.empty(ctx)
	if err != nil {
		return err
	}
	fresh.db, fresh.reads = db, newStmtCache(db, p.slot)
	for _, ev := range events {
		if err := fresh.Observe(ev); err != nil {
			return errors.Join(fmt.Errorf("rebuild: %w", err), db.Close())
		}
	}
	old, oldReads := p.db, p.reads
	p.db, p.reads, p.applied, p.readClock = db, fresh.reads, fresh.applied, ""
	if err := errors.Join(oldReads.close(), old.Close()); err != nil {
		return fmt.Errorf("%w: close old database: %w", ErrDatabase, err)
	}
	return nil
}

// Applied is the sequence number of the last event applied, 0 for none.
func (p *Projection) Applied() int64 { return p.applied }

// ReadDB is the read-only face of the database that reads get.
type ReadDB interface {
	Querier
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Bind gives the projection the function that makes it current: the server
// passes one that releases the log's due events (Log.Release) and returns the
// clock's now, so a read can never see a projection that is behind the clock,
// and a read-side visibility rule (ReadNow) knows the moment it is read at.
// It must not be called from inside a tick.
func (p *Projection) Bind(fresh func() (time.Time, error)) { p.fresh = fresh }

// ReadNow is SQL for the moment the current read is made at, the clock's now
// as Read last saw it, stored as FormatTime does. Reads use it for GitHub's
// "visible N seconds later" rules (a delayed updatedAt bump, mergeable read
// as null), which hide what a tick already computed until the clock reaches
// a time the tick wrote down. Systems must not use it: a tick depends only on
// its event.
const ReadNow = `(SELECT now FROM temp.read_clock)`

// Read makes the projection current and returns the database for one read.
// It is the only way to reach the database, so a read can't skip the
// freshness step: it fails with ErrUnbound before Bind, and ErrStale if
// freshening fails (a broken log, say). The result is valid until the next
// Observe or Rebuild; callers must not write through it or keep it.
func (p *Projection) Read(ctx context.Context) (ReadDB, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	applied := p.applied
	now, err := p.moment()
	if err != nil {
		return nil, err
	}
	if t := p.slot.current(); t != nil && p.applied != applied {
		// The read wrote: a traced request's rows aren't all of one state.
		t.Incomplete("events were applied during the request")
	}
	// Only Read writes the read clock, so it is only written when it moves:
	// a request reads many times at one moment (card 062).
	if at := FormatTime(now); at != p.readClock {
		if _, err := p.reads.ExecContext(ctx, `UPDATE temp.read_clock SET now = ?`, at); err != nil {
			return nil, fmt.Errorf("%w: set the read clock: %w", ErrDatabase, err)
		}
		p.readClock = at
	}
	p.readAt = now
	return p.reads, nil
}

// moment is when a read is made: the pinned time or the held one, or after making the
// projection current, the clock's now.
func (p *Projection) moment() (time.Time, error) {
	if p.pin != nil {
		return *p.pin, nil
	}
	if p.held != nil {
		return *p.held, nil
	}
	if p.fresh == nil {
		return time.Time{}, ErrUnbound
	}
	now, err := p.fresh()
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %w", ErrStale, err)
	}
	return now, nil
}

// Pinned runs fn with every Read, on this projection and so by every reader
// over it, made at the given moment and releasing nothing: the state is the
// last event applied, and ReadNow is at. It is how an observer of the log
// reads (docs/projection.md#pinned-reads), before the projection's own tick
// for an event or after it: an ordinary Read there would release the log's
// due events while the log is admitting one. It works before Bind, while a
// log is loaded, and can't be nested. at is an event's time, not the clock's
// now, so what fn reads is a function of the log.
func (p *Projection) Pinned(at time.Time, fn func() error) error {
	if p.pin != nil {
		return ErrPinned
	}
	p.pin = &at
	defer func() { p.pin = nil }()
	return fn()
}

// Hold has every Read made at the given moment and release nothing, until Release: for a
// request that has written, whose answer is of what its write came to and not of what the
// clock has already brought on since. Pinned goes before it.
func (p *Projection) Hold(at time.Time) { p.held = &at }

// Release ends Hold.
func (p *Projection) Release() { p.held = nil }

// ReadState says what the last Read read: the last event applied and the
// read clock. A read through it depends on nothing else, so two reads made
// with the same ReadState (and the same arguments) see the same rows. Only
// call it after Read, before the next Observe or Rebuild.
func (p *Projection) ReadState() (applied int64, readAt time.Time) { return p.applied, p.readAt }

// Close releases the database.
func (p *Projection) Close() error {
	if err := errors.Join(p.reads.close(), p.db.Close()); err != nil {
		return fmt.Errorf("%w: close: %w", ErrDatabase, err)
	}
	return nil
}

// EventTypes lists every event type the projection applies, sorted.
func (p *Projection) EventTypes() []eventlog.Type {
	return slices.Sorted(maps.Keys(p.byType))
}
