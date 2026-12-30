// Package prtest is what the tests of the pull request projection share: a twin of the
// modules, and a story with every event type. It is test code in files of its own, so that the tests can stand in several
// packages: prproj, with all that needs what prproj doesn't export (export_test.go), and those
// under shards (docs/projection.md#the-tests-in-shards).
package prtest

import (
	"context"
	"flag"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Main is the TestMain of every package of these tests, and of prdomain's. It runs one test at a time on one P,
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
	T *testing.T
	// Now is the moment reads are made at, if set; otherwise the clock's, which is the time
	// of the last event.
	Now time.Time
	// After is called with each event of Replay once it is done, and what it brought on.
	After func(ev eventlog.Event)

	*domainstest.State
}

// New is a twin with nothing told to it yet.
func New(t *testing.T) *Twin {
	t.Helper()
	return NewOf(t, orgproj.New(), consistproj.New(), prproj.New(), faultproj.New(), prproj.RunnerRules())
}

// NewOf is New with other modules.
func NewOf(t *testing.T, modules ...projection.Module) *Twin {
	t.Helper()
	clk, err := clock.NewManual(Start().AddDate(-25, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	w := &Twin{T: t, State: domainstest.New(t, clk, modules...)}
	w.Proj.Bind(func() time.Time {
		if !w.Now.IsZero() {
			return w.Now
		}
		return clk.Now()
	})
	return w
}

// Replay is State's, which calls After too.
func (w *Twin) Replay(events []eventlog.Event, after func(i int, ev eventlog.Event)) {
	w.T.Helper()
	w.State.Replay(events, func(i int, ev eventlog.Event) {
		if w.After != nil {
			w.After(ev)
		}
		if after != nil {
			after(i, ev)
		}
	})
}

// ReplayEach is Replay, but calls each for every write (State.Each).
func (w *Twin) ReplayEach(events []eventlog.Event, each func(ev eventlog.Event)) {
	w.T.Helper()
	w.Each = each
	defer func() { w.Each = nil }()
	w.Replay(events, nil)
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
