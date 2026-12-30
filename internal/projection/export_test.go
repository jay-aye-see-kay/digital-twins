package projection

import (
	"context"
	"database/sql"
	"errors"
)

// MaxIdleConns is the bound on the connections kept.
const MaxIdleConns = maxIdleConns

// ConnOf is the driver's connection under a projection, to tell whether two
// projections had the same one.
func ConnOf(p *Projection) (conn any, err error) {
	err = onConn(context.Background(), p.db, func(c *stmtConn) error { conn = c.inner; return nil })
	return conn, err
}

// Database is a projection's, for a test to do to it what the twin doesn't.
func Database(p *Projection) *sql.DB { return p.db }

// Beneath runs a statement on the driver's connection, where nothing of this
// package sees it.
func Beneath(p *Projection, query string) error {
	return onConn(context.Background(), p.db, func(c *stmtConn) error {
		_, err := c.inner.ExecContext(context.Background(), query, nil)
		return err //nolint:wrapcheck // a test's
	})
}

// LeaveOpen takes a statement of the connection and never gives it back.
func LeaveOpen(p *Projection, query string) error {
	return onConn(context.Background(), p.db, func(c *stmtConn) error {
		_, err := c.take(context.Background(), query)
		return err
	})
}

// Prepared is how many statements the projection's connection has prepared
// since it was made or used again.
func Prepared(p *Projection) (n int, err error) {
	err = onConn(context.Background(), p.db, func(c *stmtConn) error { n = c.prepared; return nil })
	return n, err
}

// IdleConns is how many connections are kept, and CloseIdleConns closes them.
func IdleConns() int {
	idleConns.mu.Lock()
	defer idleConns.mu.Unlock()
	return len(idleConns.list)
}

// CloseIdleConns closes the connections kept.
func CloseIdleConns() error {
	idleConns.mu.Lock()
	list := idleConns.list
	idleConns.list = nil
	idleConns.mu.Unlock()
	var err error
	for _, c := range list {
		err = errors.Join(err, c.close())
	}
	return err
}
