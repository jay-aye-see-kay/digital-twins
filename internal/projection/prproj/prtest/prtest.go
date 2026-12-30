// Package prtest is what the tests of the pull request projection share: a twin of the
// modules, and a story with every event type. It is test code in files of its own, so that the tests can stand in several
// packages: prproj, with all that needs what prproj doesn't export (export_test.go), and those
// under shards (docs/projection.md#the-tests-in-shards).
package prtest

import (
	"context"
	"database/sql"
	"flag"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Main is the TestMain of every package of these tests. It runs one test at a time on one P,
// whatever go test was told. They are SQLite's work from end to end, each allocation of which
// takes one lock of the whole process (modernc.org/libc), so a second test beside the first
// spends CPU time to wait for it and ends the package no sooner. What runs side by side is
// the packages.
func Main(m *testing.M) {
	flag.Parse()
	for _, name := range []string{"test.cpu", "test.parallel"} {
		if err := flag.Set(name, "1"); err != nil {
			panic(err)
		}
	}
	m.Run()
}

// Twin is a state of the twin's modules that write here, on the engine with nobody asking it
// anything, whose clock goes where the writes are.
type Twin struct {
	T    *testing.T
	Proj *projection.Projection
	// Now is the moment reads are made at, if set; otherwise the clock's, which is the time
	// of the last event.
	Now time.Time
	// After is called with each event of Replay once it is done, and what it brought on.
	After func(ev eventlog.Event)

	*engine.Shell

	wrote *controltest.Writes
}

// New is a twin with nothing told to it yet.
func New(t *testing.T) *Twin {
	t.Helper()
	return NewOf(t, orgproj.New(), consistproj.New(), prproj.New(), faultproj.New())
}

// NewOf is New with other modules.
func NewOf(t *testing.T, modules ...projection.Module) *Twin {
	t.Helper()
	p, err := projection.New(modules...)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(Start().AddDate(-10, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	w := &Twin{T: t, Proj: p, wrote: &controltest.Writes{}}
	if w.Shell, _, err = engine.New(engine.Config{Clock: clk, Rand: rng.New(1), State: p, Around: w.wrote.Around}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	p.Bind(func() time.Time {
		if !w.Now.IsZero() {
			return w.Now
		}
		return clk.Now()
	})
	return w
}

// Events are all that was written.
func (w *Twin) Events() []eventlog.Event { return w.wrote.After(0) }

// Replay does events (a story's) again one by one, calling after for
// each, with their own timestamps.
func (w *Twin) Replay(events []eventlog.Event, after func(i int, ev eventlog.Event)) {
	w.T.Helper()
	for i, ev := range events {
		done, _, err := w.Do(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload})
		if err != nil {
			w.T.Fatalf("event %d (%s by %s): %v", ev.Seq, ev.Type(), ev.Actor, err)
		}
		if done[0].Seq != ev.Seq {
			w.T.Fatalf("event %d got sequence %d", ev.Seq, done[0].Seq)
		}
		if w.After != nil {
			w.After(ev)
		}
		if after != nil {
			after(i, ev)
		}
	}
}

// Dump is all that the state holds.
func (w *Twin) Dump() string {
	w.T.Helper()
	s, err := w.Proj.Dump(context.Background())
	if err != nil {
		w.T.Fatal(err)
	}
	return s
}

// DB is the state, to read.
func (w *Twin) DB() projection.ReadDB {
	w.T.Helper()
	db, err := w.Proj.Read(context.Background())
	if err != nil {
		w.T.Fatal(err)
	}
	return db
}

// Git is a repository's git store.
func (w *Twin) Git(repo string) (store *gitmodel.Store) {
	w.T.Helper()
	if err := w.Proj.Ask(context.Background(), func(db projection.DB) (err error) {
		var id int64
		if !db.Get(`SELECT id FROM repos WHERE full_name_key = ?`, []any{orgdomain.Fold(repo)}, &id) {
			store = gitmodel.NewStore()
			return nil
		}
		store, err = prproj.Store(db, id)
		return err //nolint:wrapcheck // a test
	}); err != nil {
		w.T.Fatal(err)
	}
	return store
}

// Strings is a query's one text column.
func (w *Twin) Strings(query string, args ...any) []string {
	w.T.Helper()
	out, err := projection.QueryAll(w.T.Context(), w.DB(), func(r *sql.Rows) (string, error) {
		var s string
		return s, r.Scan(&s)
	}, query, args...)
	if err != nil {
		w.T.Fatal(err)
	}
	return out
}
