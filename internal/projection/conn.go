package projection

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"sync"

	"modernc.org/sqlite"
)

// Modernc's driver parses and plans a statement again on every call, then throws it
// away. That was about a third of building a twin (card 062): reads and writes run the
// same few hundred statements, written in the code, over and over. And in modernc's SQLite
// every allocation the parser makes takes one process-wide lock, so twins in one process
// (the agreement tests run dozens) queued on it (card 055).
//
// openDB opens the projection's database through stmtConnector, whose
// connections keep each statement they have run, by its text, and run it
// again from there. A kept statement gives exactly the rows, results and
// errors a freshly parsed one would: modernc runs both the same way (its
// conn.ExecContext is prepare, the statement's exec, close), and SQLite
// re-prepares a kept statement itself if the schema changes.
//
// A statement whose rows are still open can't be run again until they are
// closed (running it would reset them), so a connection keeps a list of idle
// statements per text: one in use is off the list, and a nested query of the
// same text gets a statement of its own. Nobody prepares one by itself (Prepare).
//
// The connection is also where read traces see every statement (trace.go):
// slot is the projection's trace of the request being served, if any.
func openDB(dsn string, slot *traceSlot) *sql.DB {
	return sql.OpenDB(stmtConnector{dsn: dsn, driver: driverOf(), slot: slot})
}

func driverOf() driver.Driver { return &sqlite.Driver{} }

// oneConn keeps db to one connection, which never expires: an in-memory
// database lives in its connection.
func oneConn(db *sql.DB) *sql.DB {
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
	return db
}

// maxIdleStatements bounds the statements a connection keeps idle. The SQL
// is written in the code, so there are a few hundred; a query built with
// values in its text only misses, and past the bound its statement is closed
// after use as it always was.
const maxIdleStatements = 4096

type stmtConnector struct {
	dsn    string
	driver driver.Driver
	slot   *traceSlot
}

func (c stmtConnector) Connect(context.Context) (driver.Conn, error) {
	inner, err := c.driver.Open(c.dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: open: %w", ErrDatabase, err)
	}
	sc, err := newStmtConn(inner)
	if err != nil {
		return nil, err
	}
	sc.slot = c.slot
	return sc, nil
}

func (c stmtConnector) Driver() driver.Driver { return c.driver }

// innerConn is what stmtConn needs of modernc's connection.
type innerConn interface {
	driver.Conn
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

// innerStmt is what stmtConn needs of modernc's statement.
type innerStmt interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
}

// ErrDriver means the SQLite driver lacks an interface the projection relies
// on: a driver upgrade changed it.
var ErrDriver = errors.New("unexpected SQLite driver")

func newStmtConn(c driver.Conn) (*stmtConn, error) {
	inner, ok := c.(innerConn)
	if !ok {
		return nil, errors.Join(fmt.Errorf("%w: connection %T", ErrDriver, c), c.Close())
	}
	return &stmtConn{inner: inner, idle: map[string][]innerStmt{}}, nil
}

// stmtConn is a connection that keeps the statements it runs. The methods
// database/sql looks for are exactly modernc's, forwarded, so database/sql
// treats it as it treats modernc's own (it doesn't implement
// NamedValueChecker, so neither does this).
type stmtConn struct {
	inner innerConn
	slot  *traceSlot // nil in tests that make a connection alone

	// home is the image the connection goes back to when it is closed, inside
	// whose transaction it runs meanwhile (reuse.go). Nil for any other, which
	// is every one of the command's.
	home *Image
	// spoiled is whether a held connection ran what a rollback doesn't undo.
	spoiled bool

	// mu guards idle: database/sql may close rows from another goroutine
	// when a context ends.
	mu    sync.Mutex
	idle  map[string][]innerStmt
	nIdle int
	out   int // the statements taken and not given back or dropped
	// prepared counts the statements prepared for ExecContext and
	// QueryContext, for the tests.
	prepared int
}

var (
	_ driver.Conn            = (*stmtConn)(nil)
	_ driver.ConnBeginTx     = (*stmtConn)(nil)
	_ driver.ExecerContext   = (*stmtConn)(nil)
	_ driver.QueryerContext  = (*stmtConn)(nil)
	_ driver.Pinger          = (*stmtConn)(nil)
	_ driver.SessionResetter = (*stmtConn)(nil)
	_ driver.Validator       = (*stmtConn)(nil)
)

// take is an idle statement for query, or a new one.
func (c *stmtConn) take(ctx context.Context, query string) (innerStmt, error) {
	if c.home != nil && !undoable(query) {
		c.spoiled = true
	}
	return c.fetch(ctx, query)
}

// fetch is take for the connection's own statements too.
func (c *stmtConn) fetch(ctx context.Context, query string) (innerStmt, error) {
	c.mu.Lock()
	if l := c.idle[query]; len(l) > 0 {
		s := l[len(l)-1]
		c.idle[query] = l[:len(l)-1]
		c.nIdle--
		c.out++
		c.mu.Unlock()
		return s, nil
	}
	c.prepared++
	c.mu.Unlock()
	ds, err := c.inner.PrepareContext(ctx, query)
	if err != nil {
		return nil, err //nolint:wrapcheck // the driver's own error, as its ExecContext returns it
	}
	s, ok := ds.(innerStmt)
	if !ok {
		return nil, errors.Join(fmt.Errorf("%w: statement %T", ErrDriver, ds), ds.Close())
	}
	c.mu.Lock()
	c.out++
	c.mu.Unlock()
	return s, nil
}

// drop closes a statement that was taken and isn't to be run again.
func (c *stmtConn) drop(s innerStmt) error {
	c.mu.Lock()
	c.out--
	c.mu.Unlock()
	return s.Close() //nolint:wrapcheck // the driver's own error
}

// give puts a statement back once its run is over, or closes it if the
// connection keeps enough.
func (c *stmtConn) give(query string, s innerStmt) error {
	c.mu.Lock()
	if c.idle != nil && c.nIdle < maxIdleStatements {
		c.idle[query] = append(c.idle[query], s)
		c.nIdle++
		c.out--
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	return c.drop(s)
}

// ExecContext runs query on a kept statement.
func (c *stmtConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.slot.wrote(ctx, query)
	s, err := c.take(ctx, query)
	if err != nil {
		return nil, err
	}
	if c.home != nil {
		// SQLite rolls back the whole transaction of a write it interrupts, and here that is
		// the test's world.
		ctx = context.WithoutCancel(ctx)
	}
	res, err := s.ExecContext(ctx, args)
	if err != nil {
		// modernc resets a statement after a failed run too, but one that
		// failed isn't kept: errors are rare, and this can't go wrong.
		return nil, errors.Join(err, c.drop(s))
	}
	return res, c.give(query, s)
}

// QueryContext runs query on a kept statement, which goes back when the rows
// are closed.
func (c *stmtConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	s, err := c.take(ctx, query)
	if err != nil {
		c.slot.failed(ctx, query, err)
		return nil, err
	}
	r, err := s.QueryContext(ctx, args)
	if err != nil {
		c.slot.failed(ctx, query, err)
		return nil, errors.Join(err, c.drop(s)) // as ExecContext
	}
	return c.slot.observe(ctx, query, args, &stmtRows{Rows: r, conn: c, query: query, stmt: s}), nil
}

// Close closes the connection, or leaves it for the next projection of the
// image it goes back to.
func (c *stmtConn) Close() error {
	if c.home != nil {
		if kept, err := c.putBack(); kept {
			return err
		}
	}
	return c.discard()
}

// discard closes the kept statements, then the connection.
func (c *stmtConn) discard() error {
	c.mu.Lock()
	idle := c.idle
	c.idle, c.nIdle = nil, 0
	c.mu.Unlock()
	var errs []error
	for _, l := range idle {
		for _, s := range l {
			errs = append(errs, s.Close())
		}
	}
	errs = append(errs, c.inner.Close())
	return errors.Join(errs...)
}

// Prepare refuses: the connection keeps the statements it runs, and a read trace wouldn't
// see the runs of others.
func (c *stmtConn) Prepare(query string) (driver.Stmt, error) {
	return nil, fmt.Errorf("%w: a statement prepared by itself: %s", errors.ErrUnsupported, query)
}

// Begin is driver.Conn's; database/sql calls BeginTx.
func (c *stmtConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

// BeginTx begins a transaction, or on a held connection a savepoint in the one that it is held in.
func (c *stmtConn) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	t, begin := transaction{c, []string{sqlCommit}, []string{sqlRollback}}, sqlBegin
	if c.home != nil { // a savepoint outlives its rollback
		t, begin = transaction{c, []string{sqlRelease}, []string{sqlRollbackTo, sqlRelease}}, sqlSavepoint
	}
	return t, c.run(ctx, begin)
}

// transaction is what ends one.
type transaction struct {
	c                *stmtConn
	commit, rollback []string
}

func (t transaction) Commit() error   { return t.end(t.commit) }
func (t transaction) Rollback() error { return t.end(t.rollback) }

func (t transaction) end(queries []string) error {
	for _, q := range queries {
		if err := t.c.run(context.Background(), q); err != nil {
			t.c.spoiled = true
			return err
		}
	}
	return nil
}

// The rest is modernc's.

func (c *stmtConn) Ping(ctx context.Context) error {
	return c.inner.Ping(ctx) //nolint:wrapcheck // forwarded
}

func (c *stmtConn) ResetSession(ctx context.Context) error {
	return c.inner.ResetSession(ctx) //nolint:wrapcheck // forwarded
}

func (c *stmtConn) IsValid() bool { return c.inner.IsValid() }

// innerRows is what database/sql may ask of modernc's rows beyond driver.Rows.
type innerRows interface {
	driver.RowsColumnTypeDatabaseTypeName
	driver.RowsColumnTypeLength
	driver.RowsColumnTypeNullable
	driver.RowsColumnTypePrecisionScale
	driver.RowsColumnTypeScanType
}

// stmtRows are a kept statement's rows: closing them gives the statement
// back. modernc's rows of a kept statement reset it on close rather than
// finalising it, so it is ready to run again.
type stmtRows struct {
	driver.Rows

	conn  *stmtConn
	query string
	stmt  innerStmt
	once  sync.Once
}

func (r *stmtRows) Close() error {
	err := r.Rows.Close()
	r.once.Do(func() {
		if err != nil {
			// A statement that failed to reset isn't safe to run again.
			err = errors.Join(err, r.conn.drop(r.stmt))
			return
		}
		err = r.conn.give(r.query, r.stmt)
	})
	return err
}

func (r *stmtRows) ColumnTypeDatabaseTypeName(i int) string {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeDatabaseTypeName(i)
	}
	return ""
}

func (r *stmtRows) ColumnTypeLength(i int) (int64, bool) {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeLength(i)
	}
	return 0, false
}

func (r *stmtRows) ColumnTypeNullable(i int) (bool, bool) {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeNullable(i)
	}
	return false, false
}

func (r *stmtRows) ColumnTypePrecisionScale(i int) (int64, int64, bool) {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypePrecisionScale(i)
	}
	return 0, 0, false
}

func (r *stmtRows) ColumnTypeScanType(i int) reflect.Type {
	if c, ok := r.Rows.(innerRows); ok {
		return c.ColumnTypeScanType(i)
	}
	return reflect.TypeFor[any]()
}
