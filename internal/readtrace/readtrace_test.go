package readtrace_test

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
)

// state is a made-up state of the twin, as Verify asks it.
type state struct {
	rows    map[string][]readtrace.Row
	now     time.Time
	left    map[string]int // by the budget's key
	fetched int
}

func (s *state) Rows(query string, args []any) ([]readtrace.Row, error) {
	s.fetched++
	return s.rows[readtrace.Key(query, args)], nil
}

func (s *state) Now() time.Time { return s.now }

func (s *state) Covers(b readtrace.Budget) (bool, error) { return b.Cost <= s.left[b.Key], nil }

func row(vals ...driver.Value) readtrace.Row { return readtrace.HashRow(vals) }

func epoch() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// TestVerify: a trace holds while every statement returns the rows it read
// and every condition holds, and says which input stopped holding.
func TestVerify(t *testing.T) {
	t.Parallel()
	const q = "SELECT id FROM repos WHERE owner_id = ?"
	a, b, c := row(int64(1), "api"), row(int64(2), "ops"), row(int64(3), "web")
	release := epoch().AddDate(0, 3, 0)
	tr := readtrace.New()
	tr.AddRead(q, []any{int64(7)}, []readtrace.Row{a, b}, true)
	tr.AddRead("SELECT 1", nil, []readtrace.Row{a}, false) // read one row, not to the end
	tr.ClockBefore(release, true)
	tr.Covers(readtrace.Budget{Key: "alice", Resource: "core", Cost: 1})
	base := func() *state {
		return &state{
			rows: map[string][]readtrace.Row{
				readtrace.Key(q, []any{int64(7)}): {a, b},
				readtrace.Key("SELECT 1", nil):    {a, c},
			},
			now: epoch(), left: map[string]int{"alice": 10},
		}
	}
	for _, x := range []struct {
		name   string
		change func(*state)
		want   string // "" holds; otherwise a part of the reason
	}{
		{"nothing changed", func(*state) {}, ""},
		{"a later now on the same side", func(s *state) { s.now = release.Add(-time.Second) }, ""},
		{"rows past those a partial read saw", func(s *state) { s.rows[readtrace.Key("SELECT 1", nil)] = []readtrace.Row{a} }, ""},
		{"a row appears", func(s *state) { s.rows[readtrace.Key(q, []any{int64(7)})] = []readtrace.Row{a, b, c} }, "the rows of SELECT id"},
		{"a row goes", func(s *state) { s.rows[readtrace.Key(q, []any{int64(7)})] = []readtrace.Row{a} }, "the rows of SELECT id"},
		{"a row changes", func(s *state) { s.rows[readtrace.Key(q, []any{int64(7)})] = []readtrace.Row{a, c} }, "the rows of SELECT id"},
		{"a partial read's rows change", func(s *state) { s.rows[readtrace.Key("SELECT 1", nil)] = []readtrace.Row{c} }, "the rows of SELECT 1"},
		{"the clock crosses the date", func(s *state) { s.now = release }, "no longer the clock is before"},
		{"the budget runs out", func(s *state) { s.left["alice"] = 0 }, "core budget"},
	} {
		s := base()
		x.change(s)
		got, err := tr.Verify(s)
		if err != nil {
			t.Fatal(err)
		}
		if (got == "") != (x.want == "") || !strings.Contains(got, x.want) {
			t.Errorf("%s: Verify says %q, want %q", x.name, got, x.want)
		}
	}
}

// TestIncomplete: an incomplete trace never holds, and keeps its first
// reason.
func TestIncomplete(t *testing.T) {
	t.Parallel()
	tr := readtrace.New()
	tr.AddRead("SELECT 1", nil, nil, true)
	tr.Incomplete("a fault rule matched")
	tr.Incomplete("a statement wrote")
	s := &state{rows: map[string][]readtrace.Row{}}
	got, err := tr.Verify(s)
	if err != nil {
		t.Fatal(err)
	}
	if got != "incomplete: a fault rule matched" || tr.Why() != "a fault rule matched" {
		t.Errorf("Verify says %q, Why %q", got, tr.Why())
	}
	if s.fetched != 0 {
		t.Errorf("an incomplete trace ran %d statements to verify", s.fetched)
	}
}

// TestExactClock: a read of now itself holds only at that moment.
func TestExactClock(t *testing.T) {
	t.Parallel()
	tr := readtrace.New()
	tr.ClockIs(epoch())
	for now, want := range map[time.Time]bool{epoch(): true, epoch().Add(time.Nanosecond): false} {
		got, err := tr.Verify(&state{now: now})
		if err != nil {
			t.Fatal(err)
		}
		if (got == "") != want {
			t.Errorf("at %s: Verify says %q", now, got)
		}
	}
}

// TestAddReadMerges: one statement read twice in a request (resolvers that
// run concurrently) is one read, the longer; reads that disagree make the
// trace incomplete.
func TestAddReadMerges(t *testing.T) {
	t.Parallel()
	a, b := row("a"), row("b")
	tr := readtrace.New()
	tr.AddRead("SELECT x", nil, []readtrace.Row{a}, false)
	tr.AddRead("SELECT x", nil, []readtrace.Row{a, b}, true)
	tr.AddRead("SELECT x", nil, []readtrace.Row{a}, false)
	if r := tr.Reads(); len(r) != 1 || len(r[0].Rows) != 2 || !r[0].EOF || tr.Why() != "" {
		t.Fatalf("reads %+v, incomplete %q", r, tr.Why())
	}
	tr.AddRead("SELECT x", nil, []readtrace.Row{b}, false)
	if !strings.Contains(tr.Why(), "different rows") {
		t.Errorf("reads that disagree: incomplete %q", tr.Why())
	}
	short := readtrace.New()
	short.AddRead("SELECT y", nil, []readtrace.Row{a}, true)
	short.AddRead("SELECT y", nil, []readtrace.Row{a, b}, false)
	if short.Why() == "" {
		t.Error("a read past a read's end isn't incomplete")
	}
}

// TestHashRow: values of different types, or split differently, hash apart.
func TestHashRow(t *testing.T) {
	t.Parallel()
	rows := []readtrace.Row{
		row(int64(1)), row(float64(1)), row("1"), row([]byte("1")), row(true), row(nil),
		row("ab", "c"), row("a", "bc"), row(epoch()), row(epoch().Add(time.Nanosecond)),
	}
	seen := map[readtrace.Row]int{}
	for i, r := range rows {
		if j, ok := seen[r]; ok {
			t.Errorf("rows %d and %d hash the same", j, i)
		}
		seen[r] = i
	}
	if a, b := row("x", int64(2)), row("x", int64(2)); a != b {
		t.Error("a row hashes differently twice")
	}
}

// TestSeen: a statement is run once per state, however many traces read it.
func TestSeen(t *testing.T) {
	t.Parallel()
	seen := readtrace.NewSeen()
	s := &state{rows: map[string][]readtrace.Row{readtrace.Key("SELECT 1", nil): {row("a")}}}
	in := seenInputs{s, seen}
	for range 3 {
		tr := readtrace.New()
		tr.AddRead("SELECT 1", nil, []readtrace.Row{row("a")}, true)
		if got, err := tr.Verify(in); got != "" || err != nil {
			t.Fatalf("Verify: %q, %v", got, err)
		}
	}
	if s.fetched != 1 || seen.Len() != 1 {
		t.Errorf("ran the statement %d times, the record holds %d", s.fetched, seen.Len())
	}
}

type seenInputs struct {
	*state
	seen *readtrace.Seen
}

func (s seenInputs) Rows(query string, args []any) ([]readtrace.Row, error) {
	return s.seen.Rows(query, args, func() ([]readtrace.Row, error) { return s.state.Rows(query, args) })
}

// TestContext: a request's context carries its trace.
func TestContext(t *testing.T) {
	t.Parallel()
	tr := readtrace.New()
	if readtrace.From(context.Background()) != nil || readtrace.From(readtrace.With(context.Background(), tr)) != tr {
		t.Error("From doesn't return the trace With put in")
	}
}
