package projection

// Databases made from one image and used again, for tests (card 294). A test
// that starts from an image needs a database of its own, and making one is a
// connection, a copy of the image, SQLite reading the whole schema and every
// statement prepared again. A connection of a reusing image (Image.Reusing)
// holds a transaction open from the image on, and a write's own transaction is
// a savepoint in it, so rolling back the outer one leaves the image as it was
// and the statements prepared. Closing the database does that, and leaves the
// connection for the next one from the image.
//
// What is used again is the connection, below database/sql: each projection has
// a *sql.DB of its own, so whatever a finished test still holds of it (a read,
// rows, a statement) fails or finishes on that one and never reaches the next
// test's. A connection whose rows or transaction are still open isn't closed by
// database/sql, and so isn't used again until they are.
//
// A connection is thrown away instead if anything may be left on it that the
// rollback doesn't undo (reset). The command never asks for a reusing image, and
// its transactions are SQLite's own.

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// errNotReset means a connection can't be shown to be its image's again. It
// stays in this file: the connection is closed.
var errNotReset = errors.New("the connection isn't its image's")

// maxIdleConns bounds the connections kept for all the images of a process,
// oldest out first. A binary's tests run a few at a time but start from several
// images, and each connection holds a copy of its image, a page cache and a few
// hundred statements: about 10 MB for the base world.
const maxIdleConns = 12

// idleConn is a connection nobody uses, in a transaction that has changed
// nothing of its image.
type idleConn struct {
	img   *Image
	inner innerConn
	stmts map[string][]innerStmt
	n     int
}

func (c *idleConn) close() error {
	return (&stmtConn{inner: c.inner, idle: c.stmts, nIdle: c.n}).discard()
}

// idleConns are the process's, the last used at the end.
var idleConns = struct { //nolint:gochecknoglobals // tests of one binary share it; empty in the command, which asks for no reusing image
	mu   sync.Mutex
	list []*idleConn
}{}

// takeIdle is an idle connection of the image, or nil.
func takeIdle(img *Image) *idleConn {
	idleConns.mu.Lock()
	defer idleConns.mu.Unlock()
	for i, c := range slices.Backward(idleConns.list) {
		if c.img == img {
			idleConns.list = slices.Delete(idleConns.list, i, i+1)
			return c
		}
	}
	return nil
}

// giveIdle keeps a connection for the next projection of its image, and closes
// the one unused for longest if that is one too many.
func giveIdle(c *idleConn) error {
	idleConns.mu.Lock()
	idleConns.list = append(idleConns.list, c)
	var oldest *idleConn
	if len(idleConns.list) > maxIdleConns {
		oldest = idleConns.list[0]
		idleConns.list = slices.Delete(idleConns.list, 0, 1)
	}
	idleConns.mu.Unlock()
	if oldest == nil {
		return nil
	}
	return oldest.close()
}

// Reusing is the image with its projections' databases used again: closing one
// puts its database back as the image has it, for the next FromImage. A
// projection of it answers as one of the image does. It is for tests, where one
// binary makes hundreds of projections of one image; a process that makes one
// gains nothing. A deferred constraint would never be checked, as the outermost
// transaction, which here is never committed, is where that is done: no module has one.
func (i *Image) Reusing() *Image {
	return &Image{db: i.db, reuse: true}
}

// reused opens a database on an idle connection of the image, or else a new one
// that can be used again.
func (p *Projection) reused(ctx context.Context, img *Image) (*sql.DB, error) {
	if idle := takeIdle(img); idle != nil {
		from := &idleConnector{conn: idle, driver: driverOf(), slot: p.slot}
		db := oneConn(sql.OpenDB(from))
		// Connect now: until then the connection isn't database/sql's to close.
		if err := onConn(ctx, db, func(*stmtConn) error { return nil }); err != nil {
			err = errors.Join(err, db.Close())
			if from.conn != nil {
				err = errors.Join(err, from.conn.close())
			}
			return nil, err
		}
		p.again = true
		return db, nil
	}
	db, err := p.restore(ctx, img)
	if err != nil {
		return nil, err
	}
	if err := onConn(ctx, db, func(c *stmtConn) error { return c.hold(ctx, img) }); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// Reused is whether the projection was made on a database an earlier one of its
// image left (Image.Reusing). Nothing it answers depends on it.
func (p *Projection) Reused() bool { return p.again }

// idleConnector gives a database the one connection it is made for.
type idleConnector struct {
	conn   *idleConn
	driver driver.Driver
	slot   *traceSlot
}

// Connect hands the connection over. A second would be an empty database, which
// nobody asked for.
func (c *idleConnector) Connect(context.Context) (driver.Conn, error) {
	idle := c.conn
	if idle == nil {
		return nil, fmt.Errorf("%w: the reused connection is gone", ErrDatabase)
	}
	c.conn = nil
	return &stmtConn{inner: idle.inner, slot: c.slot, idle: idle.stmts, nIdle: idle.n, home: idle.img}, nil
}

func (c *idleConnector) Driver() driver.Driver { return c.driver }

// The statements a held connection runs of its own.
const (
	sqlBegin      = "BEGIN"
	sqlCommit     = "COMMIT"
	sqlRollback   = "ROLLBACK"
	sqlSavepoint  = "SAVEPOINT tick"
	sqlRelease    = "RELEASE tick"
	sqlRollbackTo = "ROLLBACK TO tick"
)

// hold opens the outer transaction on a connection that stands at the image.
func (c *stmtConn) hold(ctx context.Context, img *Image) error {
	if err := c.run(ctx, sqlBegin); err != nil {
		return fmt.Errorf("%w: hold: %w", ErrDatabase, err)
	}
	c.home = img
	return nil
}

// settle makes a held connection an ordinary one: what it wrote is committed,
// and it isn't used again. SQLite serialises only what is committed.
func (c *stmtConn) settle(ctx context.Context) error {
	if c.home == nil {
		return nil
	}
	if err := c.run(ctx, sqlCommit); err != nil {
		return fmt.Errorf("%w: settle: %w", ErrDatabase, err)
	}
	c.home = nil
	return nil
}

// run runs one of the connection's own statements, whatever becomes of the
// caller: half a transaction's end is none.
func (c *stmtConn) run(ctx context.Context, query string) error {
	ctx = context.WithoutCancel(ctx)
	s, err := c.fetch(ctx, query)
	if err != nil {
		return err
	}
	if _, err := s.ExecContext(ctx, nil); err != nil {
		return errors.Join(err, c.drop(s))
	}
	return c.give(query, s)
}

// undoable says whether a rollback of the outer transaction undoes all that the
// statement does: a query, or a change to rows. A pragma, an attached database
// or the end of a transaction it doesn't, and what isn't recognised isn't
// trusted, nor is a text that may be more than one statement.
func undoable(query string) bool {
	if strings.Contains(query, ";") {
		return false
	}
	query = strings.TrimLeft(query, " \t\r\n")
	verb := query
	if i := strings.IndexAny(query, " \t\r\n("); i >= 0 {
		verb = query[:i]
	}
	switch strings.ToUpper(verb) {
	case "SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "REPLACE":
		return true
	}
	return query == sqlNest || query == sqlUnnest || query == sqlNestBack
}

// putBack leaves a held connection for the next projection of its image, and
// says whether it did: if not, it is still to be closed.
func (c *stmtConn) putBack() (kept bool, err error) {
	if err := c.reset(context.Background()); err != nil {
		return false, nil //nolint:nilerr // not a failure of the test that used it: it is closed instead
	}
	c.mu.Lock()
	idle := &idleConn{img: c.home, inner: c.inner, stmts: c.idle, n: c.nIdle}
	c.idle, c.nIdle, c.home = nil, 0, nil
	c.mu.Unlock()
	return true, giveIdle(idle)
}

// reset rolls the connection back to its image. It fails if it can't tell that
// nothing else is left: a statement ran that a rollback doesn't undo, or one is
// still open, or the outer transaction ended before this, or the database's
// bytes aren't the image's.
func (c *stmtConn) reset(ctx context.Context) error {
	c.mu.Lock()
	open := c.out
	c.mu.Unlock()
	if c.spoiled || open != 0 {
		return fmt.Errorf("%w: %d statements open, another that can't be undone: %t", errNotReset, open, c.spoiled)
	}
	if err := c.run(ctx, sqlRollback); err != nil {
		return err
	}
	s, ok := c.inner.(serializer)
	if !ok {
		return fmt.Errorf("%w: connection %T can't serialise", ErrDriver, c.inner)
	}
	now, err := s.Serialize()
	if err != nil {
		return fmt.Errorf("%w: serialise: %w", ErrDatabase, err)
	}
	if !bytes.Equal(now, c.home.db) {
		return fmt.Errorf("%w: its bytes are others", errNotReset)
	}
	return c.run(ctx, sqlBegin)
}

// tick is a transaction inside a held connection's.
type tick struct{ c *stmtConn }

func (c *stmtConn) beginTick(ctx context.Context) (driver.Tx, error) {
	if err := c.run(ctx, sqlSavepoint); err != nil {
		return nil, err
	}
	return tick{c}, nil
}

func (t tick) Commit() error { return t.end(sqlRelease) }

// Rollback undoes the tick, then ends it: a savepoint outlives its rollback.
func (t tick) Rollback() error { return t.end(sqlRollbackTo, sqlRelease) }

func (t tick) end(queries ...string) error {
	for _, q := range queries {
		if err := t.c.run(context.Background(), q); err != nil {
			t.c.spoiled = true
			return err
		}
	}
	return nil
}

// keptStmt is a statement prepared on a held connection by its caller (the
// reads' cache): closing it leaves it to the connection, so the next projection
// has it prepared.
type keptStmt struct {
	innerStmt

	conn   *stmtConn
	query  string
	failed bool
	once   sync.Once
}

func (s *keptStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	r, err := s.innerStmt.QueryContext(ctx, args)
	s.failed = s.failed || err != nil
	return r, err //nolint:wrapcheck // the driver's own answer
}

// ExecContext isn't cut short by its caller's context: SQLite rolls back the
// whole transaction of a write it interrupts, and here that is the test's world.
func (s *keptStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	r, err := s.innerStmt.ExecContext(context.WithoutCancel(ctx), args)
	s.failed = s.failed || err != nil
	return r, err //nolint:wrapcheck // the driver's own answer
}

func (s *keptStmt) Close() error {
	var err error
	s.once.Do(func() {
		if s.failed {
			err = s.conn.drop(s.innerStmt)
			return
		}
		err = s.conn.give(s.query, s.innerStmt)
	})
	return err
}
