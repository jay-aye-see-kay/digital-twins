// Package prtest is what the tests of the pull request state share: a twin of the
// modules, and a story with every write type. It is test code in files of its own, so that the tests can stand in several
// packages: prdb, with all that needs what prdb doesn't export (export_test.go), and those
// under shards (docs/state.md#the-tests-in-shards).
package prtest

import (
	"context"
	"flag"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
	// of the last write.
	Now time.Time
	// After is called with each write of Replay once it is done, and what it brought on.
	After func(w write.Write)

	*domainstest.State
}

// New is a twin with nothing told to it yet.
func New(t *testing.T) *Twin {
	t.Helper()
	return NewOf(t, orgdb.Module(), consistency.Module(), prdb.Module(), faults.Module(), prdb.RunnerRules())
}

// NewOf is New with other modules.
func NewOf(t *testing.T, modules ...statedb.Module) *Twin {
	t.Helper()
	clk, err := clock.NewManual(Start().AddDate(-25, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	w := &Twin{T: t, State: domainstest.New(t, clk, modules...)}
	w.Rows.Bind(func() time.Time {
		if !w.Now.IsZero() {
			return w.Now
		}
		return clk.Now()
	})
	return w
}

// Redo is State's, which calls After too.
func (w *Twin) Redo(writes []write.Write, after func(i int, wr write.Write)) {
	w.T.Helper()
	w.State.Replay(writes, func(i int, wr write.Write) {
		if w.After != nil {
			w.After(wr)
		}
		if after != nil {
			after(i, wr)
		}
	})
}

// RedoEach is Replay, but calls each for every write (State.Each).
func (w *Twin) RedoEach(writes []write.Write, each func(wr write.Write)) {
	w.T.Helper()
	w.Each = each
	defer func() { w.Each = nil }()
	w.Redo(writes, nil)
}

// Git is a repository's git store.
func (w *Twin) Git(repo string) (store *gitmodel.Store) {
	w.T.Helper()
	if err := w.Rows.Ask(context.Background(), func(db statedb.DB) (err error) {
		var id int64
		if !db.Get(`SELECT id FROM repos WHERE full_name_key = ?`, []any{orgdomain.Fold(repo)}, &id) {
			store = gitmodel.NewStore()
			return nil
		}
		store, err = prdb.Store(db, id)
		return err //nolint:wrapcheck // a test
	}); err != nil {
		w.T.Fatal(err)
	}
	return store
}
