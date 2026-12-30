package statedb_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

type keptLogins struct {
	last   int64
	logins []string
}

// load keeps every login of users in memory: each load, in a write or in a read, adds those
// with an ID over the last it has.
func load(ctx context.Context, q statedb.Querier) ([]string, error) {
	var out []string
	err := statedb.KeptBy(q, "logins", func() *keptLogins { return &keptLogins{} }, func(k *keptLogins) error {
		more, err := statedb.QueryAll(ctx, q, func(r *sql.Rows) (string, error) {
			var login string
			return login, r.Scan(&k.last, &login)
		}, `SELECT id, login FROM a_users WHERE id > ? ORDER BY id`, k.last)
		k.logins = append(k.logins, more...)
		out = slices.Clone(k.logins)
		return err //nolint:wrapcheck // a test double
	})
	return out, err //nolint:wrapcheck // a test double
}

// keeper is users, and loads in every write, before the system that fails.
func keeper() statedb.Module {
	m := users("a")
	m.Systems = append([]statedb.System{{Name: "keep", Run: func(tx statedb.Tx, _ write.Write) error {
		_, err := load(tx.Context(), tx)
		return err
	}}}, m.Systems...)
	return m
}

// TestWhatIsKeptIsWhatIsThere: what a module keeps of the database is what its rows say
// after a write, one that failed when it had been read, and in a database that
// another state used before.
func TestWhatIsKeptIsWhatIsThere(t *testing.T) {
	m := keeper()
	check := func(what string, p *statedb.State, want ...string) {
		t.Helper()
		for range 2 {
			got, err := load(t.Context(), readDB(t, p))
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("%s: %v (%v), want %v", what, got, err, want)
			}
		}
	}
	observe := func(p *statedb.State, seq int64, login string) error {
		return do(p, newUser(seq, login))
	}
	p := newState(t, m)
	defer closed(t, p)
	if err := observe(p, 1, "alice"); err != nil {
		t.Fatal(err)
	}
	check("a write", p, "alice")
	if err := observe(p, 2, "sys"); err == nil {
		t.Fatal("the system didn't fail")
	}
	check("a write that failed", p, "alice")
	if err := observe(p, 2, "bob"); err != nil {
		t.Fatal(err)
	}
	check("the next", p, "alice", "bob")

	plain, err := p.Image(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer statedb.CloseIdleConns() //nolint:errcheck // a test
	img := plain.Reusing()
	for _, login := range []string{"carol", "dave"} { // on one database, one after the other
		q, err := statedb.FromImage(img, m)
		if err != nil {
			t.Fatal(err)
		}
		q.Bind(func() time.Time { return time.Time{} })
		check("an image", q, "alice", "bob")
		if err := observe(q, 3, login); err != nil {
			t.Fatal(err)
		}
		check("after an image", q, "alice", "bob", login)
		closed(t, q)
	}
}

// TestATraceKeepsNothing: a traced request reads every row its answer comes from, whatever
// is kept, and leaves what is kept as it was.
func TestATraceKeepsNothing(t *testing.T) {
	t.Parallel()
	m := keeper()
	p := newState(t, m)
	defer closed(t, p)
	if err := do(p, newUser(1, "alice")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tr := traced(p, func() {
			if got, err := load(t.Context(), readDB(t, p)); err != nil || !slices.Equal(got, []string{"alice"}) {
				t.Errorf("%v (%v)", got, err)
			}
		})
		if reads := tr.Reads(); len(reads) != 1 || len(reads[0].Rows) != 1 {
			t.Errorf("the trace has %+v, want one read of one row", reads)
		}
	}
}

// TestWhatIsKeptHalfMade: a panic half way leaves nothing of what was kept, of a read too, which
// rolls nothing back.
func TestWhatIsKeptHalfMade(t *testing.T) {
	p := newState(t, keeper())
	defer closed(t, p)
	ask := func(half bool) (kept int, err error) {
		err = p.Ask(t.Context(), func(db statedb.DB) error {
			return statedb.KeptBy(db, "count", func() *int { return new(int) }, func(n *int) error {
				*n++
				if half {
					panic("half way")
				}
				kept = *n
				return nil
			})
		})
		return kept, err //nolint:wrapcheck // for the test to see
	}
	for _, c := range []struct {
		half bool
		want int
	}{{false, 1}, {false, 2}, {true, 0}, {false, 1}} {
		if n, err := ask(c.half); n != c.want || errors.Is(err, statedb.ErrFault) != c.half {
			t.Errorf("%+v: %d, %v", c, n, err)
		}
	}
}
