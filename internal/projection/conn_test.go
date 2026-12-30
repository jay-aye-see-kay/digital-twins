package projection

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"slices"
	"testing"

	"modernc.org/sqlite"
)

// connOf runs fn on db's one connection, as the stmtConn under it.
func connOf(t *testing.T, db *sql.DB, fn func(*stmtConn)) {
	t.Helper()
	c, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() //nolint:errcheck // a test's connection
	if err := c.Raw(func(dc any) error {
		sc, ok := dc.(*stmtConn)
		if !ok {
			t.Fatalf("the connection is a %T", dc)
		}
		fn(sc)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db := openDB("file::memory:?_pragma=foreign_keys(1)", nil)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, s := range []string{`CREATE TABLE n (v INTEGER PRIMARY KEY, w TEXT) STRICT`,
		`INSERT INTO n (v, w) VALUES (1, 'a'), (2, 'b'), (3, 'c')`} {
		if _, err := db.ExecContext(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// TestKeptStatementsArePreparedOnce checks that a statement run again, in
// and out of a transaction, is the one kept, not parsed again.
func TestKeptStatementsArePreparedOnce(t *testing.T) {
	db := testDB(t)
	var before int
	connOf(t, db, func(c *stmtConn) { before = c.prepared })
	ctx := t.Context()
	for range 5 {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE n SET w = ? WHERE v = ?`, "x", 1); err != nil {
			t.Fatal(err)
		}
		var w string
		if err := tx.QueryRowContext(ctx, `SELECT w FROM n WHERE v = ?`, 1).Scan(&w); err != nil || w != "x" {
			t.Fatalf("w = %q, %v", w, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	connOf(t, db, func(c *stmtConn) {
		if n := c.prepared - before; n != 4 {
			t.Errorf("%d statements prepared for 2 texts and BEGIN and COMMIT, run 5 times each", n)
		}
	})
}

// TestNestedQueriesOfOneText checks that a query run while its own text's
// rows are still open gets a statement of its own, so neither is disturbed.
func TestNestedQueriesOfOneText(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() //nolint:errcheck // read only
	const q = `SELECT v FROM n WHERE v >= ? ORDER BY v`
	outer, err := tx.QueryContext(ctx, q, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer outer.Close() //nolint:errcheck // read to the end below
	var got [][]int64
	for outer.Next() {
		var v int64
		if err := outer.Scan(&v); err != nil {
			t.Fatal(err)
		}
		got = append(got, append([]int64{v}, from(t, tx, q, v)...))
	}
	if err := outer.Err(); err != nil {
		t.Fatal(err)
	}
	want := [][]int64{{1, 1, 2, 3}, {2, 2, 3}, {3, 3}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// from reads q's values, the inner query of TestNestedQueriesOfOneText.
func from(t *testing.T, tx *sql.Tx, q string, v int64) []int64 {
	t.Helper()
	rows, err := tx.QueryContext(t.Context(), q, v)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // read to the end below
	var out []int64
	for rows.Next() {
		var w int64
		if err := rows.Scan(&w); err != nil {
			t.Fatal(err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestKeptStatementErrorsAreTheDrivers checks that a statement that fails,
// to prepare or to run, fails as it does on modernc's own connection, and
// that the connection carries on.
func TestKeptStatementErrorsAreTheDrivers(t *testing.T) {
	db := testDB(t)
	plain, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close() //nolint:errcheck // a test's database
	ctx := t.Context()
	if _, err := plain.ExecContext(ctx, `CREATE TABLE n (v INTEGER PRIMARY KEY, w TEXT) STRICT`); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`SELEC v FROM n`, `INSERT INTO n (v, w) VALUES (?, ?)`, `INSERT INTO n (v, w) VALUES (?, ?)`} {
		_, want := plain.ExecContext(ctx, q, 4, "a")
		_, got := db.ExecContext(ctx, q, 4, "a")
		if (want == nil) != (got == nil) || (want != nil && want.Error() != got.Error()) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM n`).Scan(&n); err != nil || n != 4 {
		t.Errorf("after the errors: %d rows, %v", n, err)
	}
}

// TestDriverIsModerncs checks that modernc's connection, statements and rows
// still have what stmtConn forwards, so database/sql sees the same driver.
func TestDriverIsModerncs(t *testing.T) {
	c, err := (&sqlite.Driver{}).Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() //nolint:errcheck // a test's connection
	ic, ok := c.(innerConn)
	if !ok {
		t.Fatalf("%T lacks what stmtConn forwards", c)
	}
	if _, ok := c.(driver.NamedValueChecker); ok {
		t.Errorf("%T checks named values; stmtConn must forward that", c)
	}
	ds, err := ic.PrepareContext(context.Background(), `SELECT 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close() //nolint:errcheck // a test's statement
	s, ok := ds.(innerStmt)
	if !ok {
		t.Fatalf("%T lacks what stmtConn uses", ds)
	}
	r, err := s.QueryContext(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close() //nolint:errcheck // a test's rows
	if _, ok := r.(innerRows); !ok {
		t.Errorf("%T lacks a column type method stmtRows forwards", r)
	}
	if _, ok := r.(driver.RowsNextResultSet); ok {
		t.Errorf("%T has result sets; stmtRows must forward them", r)
	}
}
