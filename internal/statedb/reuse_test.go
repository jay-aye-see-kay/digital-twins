package statedb_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// These tests ask which connection a state got, and the idle ones are the
// process's, so none of them runs in parallel.

// reusing is an image of two users whose databases are used again, and one of
// the same whose aren't.
func reusing(t *testing.T) (img, plain *statedb.Image) {
	t.Helper()
	first := newState(t, users("a"))
	defer first.Close() //nolint:errcheck // a test
	for i, login := range []string{"alice", "bob"} {
		if err := do(first, newUser(int64(i+1), login)); err != nil {
			t.Fatal(err)
		}
	}
	plain, err := first.Image(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := statedb.CloseIdleConns(); err != nil {
			t.Error(err)
		}
	})
	return plain.Reusing(), plain
}

func fromImage(t *testing.T, img *statedb.Image) *statedb.State {
	t.Helper()
	p, err := statedb.FromImage(img, users("a"))
	if err != nil {
		t.Fatal(err)
	}
	p.Bind(func() time.Time { return time.Time{} })
	return p
}

func connOf(t *testing.T, p *statedb.State) any {
	t.Helper()
	c, err := statedb.ConnOf(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func closed(t *testing.T, p *statedb.State) {
	t.Helper()
	if err := p.Close(); err != nil {
		t.Error(err)
	}
}

func execs(t *testing.T, p *statedb.State, queries ...string) {
	t.Helper()
	for _, q := range queries {
		if _, err := statedb.Database(p).ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// asFresh fails unless the state is what one of the plain image is: the
// same rows, a read clock not yet set and no trace, and the same again after
// the same writes, good and bad. It writes to it.
func asFresh(t *testing.T, got *statedb.State, plain *statedb.Image) {
	t.Helper()
	fresh := fromImage(t, plain)
	defer closed(t, fresh)
	var clocks [2]string
	for i, p := range []*statedb.State{got, fresh} {
		if err := statedb.Database(p).QueryRowContext(context.Background(), `SELECT now FROM temp.read_clock`).Scan(&clocks[i]); err != nil {
			t.Fatal(err)
		}
	}
	if clocks[0] != clocks[1] {
		t.Errorf("the read clock starts at %q, a fresh one's at %q", clocks[0], clocks[1])
	}
	same := func(when string) {
		t.Helper()
		if g, w := dump(t, got), dump(t, fresh); g != w || got.Applied() != fresh.Applied() {
			t.Errorf("%s: at write %d with:\n%s\na fresh one is at %d with:\n%s", when, got.Applied(), g, fresh.Applied(), w)
		}
	}
	same("as made")
	for _, step := range []struct {
		seq   int64
		login string
		want  error
	}{{3, "carol", nil}, {4, "sys", statedb.ErrFault}, {4, "boom", statedb.ErrFault}, {4, "dave", nil}} {
		for _, p := range []*statedb.State{got, fresh} {
			if err := do(p, newUser(step.seq, step.login)); !errors.Is(err, step.want) {
				t.Errorf("write %d of %s: %v, want %v", step.seq, step.login, err, step.want)
			}
		}
		same("after " + step.login)
	}
}

// use is something a test does with a state before it closes it.
type use struct {
	name string
	do   func(*testing.T, *statedb.State)
}

// writeUses are uses that feed the state writes, good and bad.
func writeUses() []use {
	return []use{
		{"nothing", func(*testing.T, *statedb.State) {}},
		{"writes", func(t *testing.T, p *statedb.State) {
			t.Helper()
			for i, login := range []string{"carol", "dave", "erin"} {
				if err := do(p, newUser(int64(i+3), login)); err != nil {
					t.Fatal(err)
				}
			}
			if n := count(t, p, "a_users"); n != 5 {
				t.Errorf("%d users after the writes, want 5", n)
			}
		}},
		{"a refused write", func(t *testing.T, p *statedb.State) {
			t.Helper()
			if err := do(p, newUser(3, "")); !errors.Is(err, write.ErrInvalid) {
				t.Errorf("a user with no name: %v", err)
			}
		}},
		{"a write inside another that is rolled back", func(t *testing.T, p *statedb.State) {
			t.Helper()
			if err := p.Atomically(func(tx statedb.Tx) error {
				if err := do(p, newUser(3, "sys")); !errors.Is(err, statedb.ErrFault) {
					t.Errorf("a system that fails: %v", err)
				}
				return p.Do(tx, newUser(3, "carol"), nil)
			}); err != nil {
				t.Error(err)
			}
		}},
		{"a tick that broke half way", func(t *testing.T, p *statedb.State) {
			t.Helper()
			if err := do(p, newUser(3, "carol")); err != nil {
				t.Fatal(err)
			}
			if err := do(p, newUser(4, "sys")); !errors.Is(err, statedb.ErrFault) {
				t.Errorf("a system that fails: %v", err)
			}
		}},
	}
}

// otherUses are the uses that aren't writes.
func otherUses() []use {
	ctx := context.Background()
	return []use{
		{"the read clock and a trace", func(t *testing.T, p *statedb.State) {
			t.Helper()
			p.Bind(func() time.Time { return time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC) })
			p.Trace(readtrace.New())
			count(t, p, "a_users")
		}},
		{"a write outside a tick", func(t *testing.T, p *statedb.State) {
			t.Helper()
			execs(t, p, `DELETE FROM a_users`)
		}},
		{"a statement that fails", func(t *testing.T, p *statedb.State) {
			t.Helper()
			for _, q := range []string{`SELECT nothing FROM nowhere`, `INSERT INTO a_users (id, login) VALUES (1, 'again')`} {
				if _, err := statedb.Database(p).ExecContext(ctx, q); err == nil {
					t.Errorf("%s ran", q)
				}
			}
		}},
		{"a read given up", func(t *testing.T, p *statedb.State) {
			t.Helper()
			gone, cancel := context.WithCancel(ctx)
			cancel()
			if err := statedb.Database(p).QueryRowContext(gone, `SELECT login FROM a_users`).Scan(new(string)); !errors.Is(err, context.Canceled) {
				t.Errorf("a read of nobody's: %v", err)
			}
		}},
	}
}

// TestAReusedDatabaseIsItsImages: whatever a test does through the state,
// and however it ends, the next state of the image has the same connection
// and is a fresh one.
func TestAReusedDatabaseIsItsImages(t *testing.T) {
	for _, tc := range slices.Concat(writeUses(), otherUses()) {
		t.Run(tc.name, func(t *testing.T) {
			img, plain := reusing(t)
			p := fromImage(t, img)
			conn := connOf(t, p)
			tc.do(t, p)
			closed(t, p)
			next := fromImage(t, img)
			defer closed(t, next)
			if connOf(t, next) != conn {
				t.Error("the connection wasn't used again")
			}
			asFresh(t, next, plain)
		})
	}
}

// TestWhatCantBePutBackIsThrownAway: a connection that a rollback doesn't put
// back as it was, or that nobody can say it does, isn't used again.
func TestWhatCantBePutBackIsThrownAway(t *testing.T) {
	runs := func(queries ...string) func(*testing.T, *statedb.State) {
		return func(t *testing.T, p *statedb.State) {
			t.Helper()
			execs(t, p, queries...)
		}
	}
	beneath := func(queries ...string) func(*testing.T, *statedb.State) {
		return func(t *testing.T, p *statedb.State) {
			t.Helper()
			for _, q := range queries {
				if err := statedb.Beneath(p, q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
		}
	}
	const insert = `INSERT INTO a_users (id, login) VALUES (7, 'leak')`
	for _, tc := range []struct {
		name string
		use  func(*testing.T, *statedb.State)
	}{
		{"a pragma", runs(`PRAGMA recursive_triggers = 1`)},
		{"an attached database", runs(`ATTACH DATABASE ':memory:' AS other`)},
		{"a temporary table", runs(`CREATE TEMP TABLE leak (v INTEGER)`)},
		{"a commit", runs(insert, `COMMIT`)},
		{"a commit after another statement", runs(insert + `; COMMIT`)},
		{"a commit and another transaction", runs(insert, `COMMIT`, `BEGIN`)},
		{"a commit nobody saw", beneath(insert, `COMMIT`, `BEGIN`)},
		{"a rollback nobody saw", beneath(`ROLLBACK`)},
		{"a statement left open", func(t *testing.T, p *statedb.State) {
			t.Helper()
			if err := statedb.LeaveOpen(p, `SELECT login FROM a_users`); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img, plain := reusing(t)
			p := fromImage(t, img)
			tc.use(t, p)
			closed(t, p)
			if n := statedb.IdleConns(); n != 0 {
				t.Errorf("%d connections kept, want none", n)
			}
			next := fromImage(t, img)
			defer closed(t, next)
			asFresh(t, next, plain)
		})
	}
}

// TestRowsLeftOpen when a state is closed keep its connection from the next
// one, which gets another.
func TestRowsLeftOpen(t *testing.T) {
	ctx := context.Background()
	img, plain := reusing(t)
	p := fromImage(t, img)
	conn, reads := connOf(t, p), readDB(t, p)
	rows, err := reads.QueryContext(ctx, `SELECT login FROM a_users ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no users")
	}
	defer rows.Close() //nolint:errcheck // a test's
	closed(t, p)
	next := fromImage(t, img)
	if connOf(t, next) == conn {
		t.Fatal("a connection whose rows are open was used again")
	}
	asFresh(t, next, plain)
	closed(t, next)
	if rows.Next(); rows.Err() != nil {
		t.Errorf("the rows left open: %v", rows.Err())
	}
}

// TestATransactionLeftOpen does the same, and what it writes in the end no
// state of the image has. What is held of a closed state fails.
func TestATransactionLeftOpen(t *testing.T) {
	ctx := context.Background()
	img, plain := reusing(t)
	p := fromImage(t, img)
	conn, reads := connOf(t, p), readDB(t, p)
	tx, err := statedb.Database(p).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM a_users`); err != nil {
		t.Fatal(err)
	}
	closed(t, p)
	next := fromImage(t, img)
	if connOf(t, next) == conn {
		t.Fatal("a connection inside a transaction was used again")
	}
	asFresh(t, next, plain)
	closed(t, next)
	if err := tx.Commit(); err != nil {
		t.Error(err)
	}
	for range 3 { // more than are idle: each of them is the image's
		next = fromImage(t, img)
		defer closed(t, next)
		asFresh(t, next, plain)
	}

	if _, err := reads.QueryContext(ctx, `SELECT login FROM a_users`); err == nil { //nolint:sqlclosecheck,rowserrcheck // it fails
		t.Error("a read of a closed state ran")
	}
	if err := do(p, newUser(3, "late")); !errors.Is(err, statedb.ErrDatabase) {
		t.Errorf("a write for a closed state: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Errorf("closing it again: %v", err)
	}
}

// TestReusedStatementsStayPrepared is what reusing is for: the next state
// runs the same statements without preparing one, its reads' included.
func TestReusedStatementsStayPrepared(t *testing.T) {
	img, _ := reusing(t)
	for i := range 3 {
		p := fromImage(t, img)
		if err := do(p, newUser(3, "carol")); err != nil {
			t.Fatal(err)
		}
		count(t, p, "a_users")
		n, err := statedb.Prepared(p)
		if err != nil {
			t.Fatal(err)
		}
		if (n == 0) != (i > 0) {
			t.Errorf("state %d prepared %d statements", i+1, n)
		}
		closed(t, p)
	}
}

// TestIdleConnectionsAreBounded: the process keeps a few, whatever the images,
// and only of reusing ones.
func TestIdleConnectionsAreBounded(t *testing.T) {
	img, plain := reusing(t)
	other := plain.Reusing()
	all := make([]*statedb.State, 0, 3*statedb.MaxIdleConns)
	for range statedb.MaxIdleConns {
		all = append(all, fromImage(t, img), fromImage(t, other), fromImage(t, plain))
	}
	for i, p := range all {
		closed(t, p)
		if n := statedb.IdleConns(); n > statedb.MaxIdleConns || i < 3 && n != min(i+1, 2) {
			t.Errorf("%d connections kept after closing %d states", n, i+1)
		}
	}
	if n := statedb.IdleConns(); n != statedb.MaxIdleConns {
		t.Errorf("%d connections kept, want %d", n, statedb.MaxIdleConns)
	}
}

// TestAnImageOfAReusedDatabase has what was written to it, and the connection,
// which had to commit for it, isn't used again.
func TestAnImageOfAReusedDatabase(t *testing.T) {
	img, plain := reusing(t)
	p := fromImage(t, img)
	if err := do(p, newUser(3, "carol")); err != nil {
		t.Fatal(err)
	}
	later, err := p.Image(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	copied := fromImage(t, later)
	defer closed(t, copied)
	if dump(t, copied) != dump(t, p) || copied.Applied() != 3 {
		t.Errorf("the image lacks the write:\n%s", dump(t, copied))
	}
	for _, tc := range []struct {
		login string
		want  error
	}{{"sys", statedb.ErrFault}, {"dave", nil}} {
		if err := do(p, newUser(4, tc.login)); !errors.Is(err, tc.want) {
			t.Errorf("%s after the image: %v, want %v", tc.login, err, tc.want)
		}
	}
	if n := count(t, p, "a_users"); n != 4 {
		t.Errorf("%d users after the image, want 4", n)
	}
	closed(t, p)
	if n := statedb.IdleConns(); n != 0 {
		t.Errorf("%d connections kept, want none", n)
	}
	next := fromImage(t, img)
	defer closed(t, next)
	asFresh(t, next, plain)
}

// TestAnEmptyStateIsUsedAgain: a state made of nothing leaves its database for the next, which has
// nothing of what was written to it.
func TestAnEmptyStateIsUsedAgain(t *testing.T) {
	t.Cleanup(func() {
		if err := statedb.CloseIdleConns(); err != nil {
			t.Error(err)
		}
	})
	plain := newState(t, users("a"))
	defer closed(t, plain)
	want := dump(t, plain)
	var conn any
	for i := range 3 {
		p := fromImage(t, statedb.ReusingEmpty())
		if got := dump(t, p); got != want || p.Applied() != 0 {
			t.Errorf("state %d starts at write %d with:\n%s\nwant:\n%s", i, p.Applied(), got, want)
		}
		if i > 0 && connOf(t, p) != conn {
			t.Errorf("state %d has a database of its own", i)
		}
		conn = connOf(t, p)
		if err := do(p, newUser(1, "alice")); err != nil {
			t.Fatal(err)
		}
		closed(t, p)
	}
}
