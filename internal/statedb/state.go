// Package statedb is a twin's state: one SQLite database, which every read and every
// check asks, and the modules that change it.
//
// It knows no service. A Module is one domain: its tables, the writes it knows, what
// refuses each and what each does, what is derived after any of them, and what the state
// then calls for by itself. The engine (internal/engine) gives a write its time and its
// number, and asks the questions; nothing else writes to the database.
//
// All that is written is written in a transaction (Atomically), and what fails or panics
// is rolled back, so nobody sees half of a write.
//
// A State is not safe for concurrent use: whoever uses it holds the twin.
package statedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Sentinel errors.
var (
	// ErrUndecided means that a system doesn't say whether it runs for a type of write.
	ErrUndecided = errors.New("nobody has decided whether a system runs for this event type")
	// ErrDatabase means a SQLite operation failed.
	ErrDatabase = errors.New("database")
	// ErrRollback means that what failed couldn't be undone by itself (Atomically), as SQLite had
	// gone back to before all of the transaction, which it does if the disk is full. Whatever it was
	// a part of has to fail too.
	ErrRollback = errors.New("roll back")
	// ErrFault means the twin is at fault, and nobody's write: SQL that fails, a change
	// that can't be made, a panic. What was being done is rolled back. Its cause is in its
	// words alone, so that no handler takes it for a refusal.
	ErrFault = errors.New("the twin is at fault")
	// ErrUnbound means a read before Bind said what time it is.
	ErrUnbound = errors.New("the state is not bound to a clock")
)

// Module is one domain. Only Name is required.
type Module struct {
	Name string
	// Schema is the module's DDL: CREATE TABLE and CREATE INDEX statements, run in order
	// as the state is made. A table is after those it references.
	Schema []string
	// Writes are the types of write that there are.
	Writes []Change
	// Check is why the state doesn't take a write of the module's, whatever its type: who may act
	// at all. It is asked before the type's own. Nil has nothing against any.
	Check func(db DB, w write.Write) error
	// Objects is why the state doesn't take a write that another module's checks took, for
	// what this one's rows have against it: a repository's rules, against settings that they
	// can't live under. It is for a module that the other's can't ask, as it comes after it. Nil
	// has nothing against any.
	Objects func(db DB, w write.Write) error
	// Systems derive state after a write, whosever module's it is, in this order.
	Systems []System
	// FollowUps are what the state now calls for by itself. They are asked after every
	// write, in this order. The first write that is offered is made, in the same
	// transaction and at the time of the one before it, and all are asked again, until none
	// offers any.
	FollowUps []FollowUp
	// Deadlines are what time alone brings on. They are asked after every write and as the
	// clock moves, and no answer is kept, so there is nothing to cancel: each has to be
	// quick to say what is first. Of all at one second, this order holds.
	Deadlines []Deadline
}

// Payloads has the zero value of the content of each type of write.
func (m Module) Payloads() []write.Payload {
	out := make([]write.Payload, len(m.Writes))
	for i, c := range m.Writes {
		out[i] = c.Payload
	}
	return out
}

// FollowUp offers what the state calls for, the next first, for as long as offer says to go
// on. It does so only past what the engine leaves out, as that was refused, which is a fault
// of the module's: its own checks take what it offers. Once made, a write isn't called for
// any more: a row has to say so.
type FollowUp func(db DB, offer func(d write.Draft) (goOn bool))

// Deadline is FollowUp for what happens at a time, the soonest first. A time already past
// means at once. The clock is on its way to until: what isn't before that is offered in vain,
// and needn't be. Until is the zero time where all that is asked is when something is next. It
// offers the time and what makes the write, which is called only for one that is to be made.
type Deadline func(db DB, until time.Time, offer func(at time.Time, draft func() write.Draft) (goOn bool))

// System computes derived state after a write, in the same transaction: counts, effective
// permissions, timestamps. It sees every write, other modules' too, and does nothing for
// those it doesn't care about. It can't fail, as a change can't (Checked).
type System struct {
	Name string
	// Runs says of every type of write whether the system runs for it, or is nil for one
	// that sees them all. It is for a system that costs too much to run for all, and that
	// would leave its state wrong if one were forgotten: New refuses a type that isn't there.
	Runs map[write.Type]bool
	Run  func(tx Tx, w write.Write)
}

// State is the SQLite database and the modules that fill it. Create one with New or
// FromImage.
type State struct {
	modules []Module
	schema  string // schemaHash
	file    string // Make
	byType  map[write.Type]known
	db      *sql.DB
	reads   *reads     // every statement of a read or a rule (reads.go)
	slot    *traceSlot // the trace of the request being read, if any (trace.go)

	// applied is the number of the last write, and last its time.
	applied int64
	last    time.Time
	// states counts the states there have been, those rolled back too (ReadState).
	states int64
	// wrote counts the statements that may have written (write.go).
	wrote int

	now func() time.Time
	// at is the time of the last write of the innermost transaction, zero for none yet.
	at time.Time
	// readAt is the read clock as the last Read set it (ReadState), and
	// readClock what it wrote to temp.read_clock in db ("" for nothing yet).
	readAt    time.Time
	readClock string
}

// known is a type of write, and whose it is.
type known struct {
	Change

	of *Module
}

// New returns an empty state of the given modules, in an in-memory database: the first of
// a process makes the tables, and the ones after copy them (empty, image.go).
func New(modules ...Module) (*State, error) { return Make("", nil, modules...) }

// Make returns a state of the given modules, as an image has it (image.go), or if from is nil an
// empty one. Its database is a new file of that name, for a state that may be larger than
// memory, or if that is "" in memory. The file is scratch: the caller removes it, with those
// that SQLite has beside it, once the state is closed.
func Make(file string, from *Image, modules ...Module) (*State, error) {
	p, err := unopened(modules)
	if err != nil {
		return nil, err
	}
	p.file = file
	ctx := context.Background()
	var db *sql.DB
	switch {
	case from == nil:
		db, err = p.empty(ctx)
	case from.reuse:
		db, err = p.reused(ctx, from)
	default:
		db, err = p.restore(ctx, from)
	}
	if err == nil && file != "" {
		if _, err = db.ExecContext(ctx, `PRAGMA journal_mode = WAL`); err != nil {
			err = fmt.Errorf("%w: a write-ahead log: %w", ErrDatabase, errors.Join(err, db.Close()))
		}
	}
	if err != nil {
		return nil, err
	}
	return p.opened(db)
}

// unopened is a state of the modules that has no database yet.
func unopened(modules []Module) (*State, error) {
	p := &State{modules: modules, schema: schemaHash(modules), byType: map[write.Type]known{}, slot: &traceSlot{}}
	for i, m := range modules {
		for _, c := range m.Writes {
			typ := c.Payload.WriteType()
			if _, twice := p.byType[typ]; twice {
				return nil, fmt.Errorf("module %s: %w: %s", m.Name, write.ErrDuplicateType, typ)
			}
			p.byType[typ] = known{c, &modules[i]}
		}
	}
	types := p.WriteTypes()
	for _, m := range modules {
		for _, s := range m.Systems {
			for _, typ := range types {
				if _, decided := s.Runs[typ]; s.Runs != nil && !decided {
					return nil, fmt.Errorf("%w: %s.%s, %s", ErrUndecided, m.Name, s.Name, typ)
				}
			}
		}
	}
	return p, nil
}

// opened is the state with its database, which says what the last write was. One of
// other modules is closed, and refused.
func (p *State) opened(db *sql.DB) (*State, error) {
	p.db, p.reads = db, &reads{db: db, slot: p.slot, kept: &Kept{by: map[any]any{}}}
	var schema string
	err := db.QueryRowContext(context.Background(), `SELECT schema, applied_seq, last_at FROM meta`).Scan(&schema, &p.applied, ScanTime(&p.last))
	switch {
	case err != nil:
		err = fmt.Errorf("%w: %w", ErrImage, err)
	case schema != p.schema:
		err = fmt.Errorf("%w: it has other tables", ErrImage)
	}
	if err != nil {
		return nil, errors.Join(err, p.Close())
	}
	return p, nil
}

// connect opens an empty database, in memory or in the file.
func (p *State) connect() *sql.DB {
	// One in-memory database lives in one connection, so the pool holds exactly
	// one, which never expires. That also serialises every statement, which is
	// the single-writer rule. Outside a write, rows must be fully read (and closed) before the
	// next statement runs. The connection keeps the statements it runs (conn.go).
	if p.file == "" {
		return oneConn(openDB("file::memory:?_pragma=foreign_keys(1)", p.slot))
	}
	// Nobody opens a file again, so nothing has to survive a crash, nor be shared.
	return oneConn(openDB(uri(p.file, "_pragma=foreign_keys(1)&_pragma=synchronous(0)&_pragma=locking_mode(exclusive)"), p.slot))
}

// readClockSchema makes the read clock: the moment the current read is made at, set by
// Read. It is a temporary table, so it is no part of the state, nor of an image.
func readClockSchema() []string {
	return []string{`CREATE TEMP TABLE read_clock (now TEXT NOT NULL) STRICT`,
		`INSERT INTO temp.read_clock (now) VALUES ('')`}
}

// open creates an empty database with every module's schema.
func (p *State) open(ctx context.Context) (*sql.DB, error) {
	db := p.connect()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%w: begin: %w", ErrDatabase, err), db.Close())
	}
	stmts := []string{`CREATE TABLE meta (
			schema TEXT NOT NULL, applied_seq INTEGER NOT NULL, last_at TEXT NOT NULL,
			build TEXT NOT NULL DEFAULT '' -- who saved it (image.go)
		) STRICT`,
		`INSERT INTO meta (schema, applied_seq, last_at) VALUES ('` + p.schema + `', 0, '` + FormatTime(time.Time{}) + `')`}
	for _, m := range p.modules {
		stmts = append(stmts, m.Schema...)
	}
	for _, s := range append(stmts, readClockSchema()...) {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return nil, errors.Join(fmt.Errorf("%w: schema: %w: %s", ErrDatabase, err, s), tx.Rollback(), db.Close())
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Join(fmt.Errorf("%w: commit schema: %w", ErrDatabase, err), db.Close())
	}
	return db, nil
}

// Modules are the state's, in order.
func (p *State) Modules() []Module { return p.modules }

// WriteTypes lists every type of write, sorted.
func (p *State) WriteTypes() []write.Type { return slices.Sorted(maps.Keys(p.byType)) }

// Applied is the number of the last write, 0 for none, and Last its time, the zero time for
// none.
func (p *State) Applied() int64  { return p.applied }
func (p *State) Last() time.Time { return p.last }

// ReadDB is the read-only face of the database that reads get.
type ReadDB interface {
	Querier
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Bind says what time it is, to every read made outside a write.
func (p *State) Bind(now func() time.Time) { p.now = now }

// ReadNow is SQL for the moment the current read is made at, the clock's now
// as Read last saw it, stored as FormatTime does. Reads use it for GitHub's
// "visible N seconds later" rules (a delayed updatedAt bump, mergeable read
// as null), which hide what a write already computed until the clock reaches
// a time the write wrote down. A module's own functions must not use it: they have
// the write's time.
const ReadNow = `(SELECT now FROM temp.read_clock)`

// Read returns the database for one read, made at the clock's now, or inside a write at
// the write's own time: whoever reads there (a webhook's rule) sees the state as the write
// has it so far. Callers must not keep it past the next write.
func (p *State) Read(ctx context.Context) (ReadDB, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	now := p.at
	if now.IsZero() {
		if p.now == nil {
			return nil, ErrUnbound
		}
		now = p.now()
	}
	// Only Read writes the read clock, so it is only written when it moves:
	// a request reads many times at one moment (card 062).
	if at := FormatTime(now); at != p.readClock {
		if err := p.reads.setReadClock(ctx, at); err != nil {
			return nil, err
		}
		p.readClock = at
	}
	p.readAt = now
	return p.reads, nil
}

// ReadState says what the last Read read: which state, a number that no other of this
// state has, and the read clock. A read through it depends on nothing else, so two
// reads made with the same ReadState (and the same arguments) see the same rows. Only
// call it after Read, before the next write.
func (p *State) ReadState() (state int64, readAt time.Time) { return p.states, p.readAt }

// Close releases the database.
func (p *State) Close() error {
	if err := p.db.Close(); err != nil {
		return fmt.Errorf("%w: close: %w", ErrDatabase, err)
	}
	return nil
}
