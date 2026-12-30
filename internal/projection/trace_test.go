package projection_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// inputs is a projection as readtrace.Verify asks it: its rows (the clock and
// budgets aren't the projection's).
type inputs struct{ p *projection.Projection }

func (in inputs) Rows(query string, args []any) ([]readtrace.Row, error) {
	return in.p.Rows(context.Background(), query, args) //nolint:wrapcheck // a test double
}

func (inputs) Now() time.Time                        { return time.Time{} }
func (inputs) Covers(readtrace.Budget) (bool, error) { return true, nil }

// traced runs fn with p tracing into a new trace, and returns it.
func traced(p *projection.Projection, fn func()) *readtrace.Trace {
	tr := readtrace.New()
	p.Trace(tr)
	defer p.Trace(nil)
	fn()
	return tr
}

func logins(ctx context.Context, t *testing.T, db projection.ReadDB) []string {
	t.Helper()
	got, err := projection.QueryAll(ctx, db, func(r *sql.Rows) (string, error) {
		var s string
		return s, r.Scan(&s)
	}, `SELECT login FROM a_users ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestTraceRecordsWhatAReadRead: a traced read records each statement with
// the rows it read, as far as it read them, and the trace holds until those
// rows change.
func TestTraceRecordsWhatAReadRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newProjection(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	for i, login := range []string{"alice", "bob"} {
		if err := do(p, userEvent(int64(i+1), login)); err != nil {
			t.Fatal(err)
		}
	}
	var first string
	tr := traced(p, func() {
		db, err := p.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := logins(ctx, t, db); len(got) != 2 {
			t.Errorf("read %v", got)
		}
		// One row of many: only the row read is recorded.
		if err := db.QueryRowContext(ctx, `SELECT login FROM a_users ORDER BY id DESC`).Scan(&first); err != nil {
			t.Fatal(err)
		}
	})
	if why := tr.Why(); why != "" {
		t.Fatalf("the trace of plain reads is incomplete: %s", why)
	}
	reads := tr.Reads()
	if len(reads) != 2 {
		t.Fatalf("recorded %d statements, want 2: %+v", len(reads), reads)
	}
	for _, r := range reads {
		desc := strings.Contains(r.Query, "DESC")
		if want := map[bool]int{false: 2, true: 1}[desc]; len(r.Rows) != want || r.EOF == desc {
			t.Errorf("%s: %d rows, EOF %v", r.Query, len(r.Rows), r.EOF)
		}
	}
	if why, err := tr.Verify(inputs{p}); why != "" || err != nil {
		t.Fatalf("the trace doesn't hold in its own state: %q, %v", why, err)
	}
	if err := do(p, userEvent(3, "carol")); err != nil {
		t.Fatal(err)
	}
	if why, err := tr.Verify(inputs{p}); !strings.Contains(why, "SELECT login FROM a_users ORDER BY id") || err != nil {
		t.Errorf("a new row: Verify says %q, %v", why, err)
	}
}

// TestTraceIsIncomplete: anything a traced read does that its rows don't
// show makes the trace incomplete.
func TestTraceIsIncomplete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, x := range []struct {
		name string
		do   func(t *testing.T, p *projection.Projection)
		want string
	}{
		{"a statement outside Read", func(t *testing.T, p *projection.Projection) {
			t.Helper()
			var n int
			if err := projection.Database(p).QueryRowContext(ctx, `SELECT count(*) FROM a_users`).Scan(&n); err != nil {
				t.Fatal(err)
			}
		}, "outside Projection.Read"},
		{"a write", func(t *testing.T, p *projection.Projection) {
			t.Helper()
			if err := do(p, userEvent(2, "bob")); err != nil {
				t.Fatal(err)
			}
		}, "wrote"},
		{"a failed statement", func(t *testing.T, p *projection.Projection) {
			t.Helper()
			db, err := p.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.QueryContext(ctx, `SELECT nope FROM a_users`); err == nil { //nolint:sqlclosecheck,rowserrcheck // it must fail
				t.Fatal("a bad statement ran")
			}
		}, "failed"},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			p := newProjection(t, users("a"))
			defer p.Close() //nolint:errcheck // a test
			if err := do(p, userEvent(1, "alice")); err != nil {
				t.Fatal(err)
			}
			tr := traced(p, func() { x.do(t, p) })
			if !strings.Contains(tr.Why(), x.want) {
				t.Errorf("incomplete %q, want it to say %q", tr.Why(), x.want)
			}
		})
	}
}

// TestUntracedReadsRecordNothing: with no trace, reads and ticks run as
// ever, and a trace set later records only what is read while it is.
func TestUntracedReadsRecordNothing(t *testing.T) {
	t.Parallel()
	p := newProjection(t, users("a"))
	defer p.Close() //nolint:errcheck // a test
	if err := do(p, userEvent(1, "alice")); err != nil {
		t.Fatal(err)
	}
	logins(context.Background(), t, readDB(t, p))
	tr := traced(p, func() {})
	if err := do(p, userEvent(2, "bob")); err != nil {
		t.Fatal(err)
	}
	if len(tr.Reads()) != 0 || tr.Why() != "" {
		t.Errorf("a trace no longer set recorded %d reads, incomplete %q", len(tr.Reads()), tr.Why())
	}
}
