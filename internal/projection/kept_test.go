package projection_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// keeper is userModule, and keeps every login in memory: each load, in a tick or in a read,
// adds those with an ID over the last it has.
type keeper struct{ userModule }

type keptLogins struct {
	last   int64
	logins []string
}

func (keeper) load(ctx context.Context, q projection.Querier) ([]string, error) {
	var out []string
	err := projection.KeptBy(ctx, q, "logins", func() *keptLogins { return &keptLogins{} }, func(k *keptLogins) error {
		more, err := projection.QueryAll(ctx, q, func(r *sql.Rows) (string, error) {
			var login string
			return login, r.Scan(&k.last, &login)
		}, `SELECT id, login FROM a_users WHERE id > ? ORDER BY id`, k.last)
		k.logins = append(k.logins, more...)
		out = slices.Clone(k.logins)
		return err //nolint:wrapcheck // a test double
	})
	return out, err //nolint:wrapcheck // a test double
}

func (m keeper) Systems() []projection.System {
	load := projection.System{Name: "keep", Run: func(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
		_, err := m.load(ctx, tx)
		return err
	}}
	return append([]projection.System{load}, m.userModule.Systems()...) // which fail after it
}

// TestWhatIsKeptIsWhatIsThere: what a module keeps of the database is what its rows say
// after a tick, one that failed when it had been read, a rebuild, and in a database that
// another projection used before.
func TestWhatIsKeptIsWhatIsThere(t *testing.T) { //nolint:funlen // one database after another
	m := keeper{userModule{name: "a"}}
	check := func(what string, p *projection.Projection, want ...string) {
		t.Helper()
		for range 2 {
			got, err := m.load(t.Context(), readDB(t, p))
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("%s: %v (%v), want %v", what, got, err, want)
			}
		}
	}
	observe := func(p *projection.Projection, seq int64, login string) error {
		return p.Observe(userEvent(seq, login))
	}
	p := newProjection(t, m)
	defer closed(t, p)
	if err := observe(p, 1, "alice"); err != nil {
		t.Fatal(err)
	}
	check("a tick", p, "alice")
	if err := observe(p, 2, "sys"); err == nil {
		t.Fatal("the system didn't fail")
	}
	check("a tick that failed", p, "alice")
	if err := observe(p, 2, "bob"); err != nil {
		t.Fatal(err)
	}
	check("the next", p, "alice", "bob")

	plain, err := p.Image(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer projection.CloseIdleConns() //nolint:errcheck // a test
	img := plain.Reusing()
	for _, login := range []string{"carol", "dave"} { // on one database, one after the other
		q, err := projection.FromImage(img, m)
		if err != nil {
			t.Fatal(err)
		}
		q.Bind(func() (time.Time, error) { return time.Time{}, nil })
		check("an image", q, "alice", "bob")
		if err := observe(q, 3, login); err != nil {
			t.Fatal(err)
		}
		check("after an image", q, "alice", "bob", login)
		closed(t, q)
	}

	if err := p.Rebuild([]eventlog.Event{userEvent(1, "erin")}); err != nil {
		t.Fatal(err)
	}
	check("a rebuild", p, "erin")
	if err := p.Rebuild([]eventlog.Event{userEvent(1, "frank"), userEvent(2, "sys")}); err == nil {
		t.Fatal("a rebuild from an event that fails didn't")
	}
	check("a rebuild that failed", p, "erin")
}

// TestATraceKeepsNothing: a traced request reads every row its answer comes from, whatever
// is kept, and leaves what is kept as it was.
func TestATraceKeepsNothing(t *testing.T) {
	t.Parallel()
	m := keeper{userModule{name: "a"}}
	p := newProjection(t, m)
	defer closed(t, p)
	if err := p.Observe(userEvent(1, "alice")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tr := traced(p, func() {
			if got, err := m.load(t.Context(), readDB(t, p)); err != nil || !slices.Equal(got, []string{"alice"}) {
				t.Errorf("%v (%v)", got, err)
			}
		})
		if reads := tr.Reads(); len(reads) != 1 || len(reads[0].Rows) != 1 {
			t.Errorf("the trace has %+v, want one read of one row", reads)
		}
	}
}
