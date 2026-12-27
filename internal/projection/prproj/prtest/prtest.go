// Package prtest is what the tests of the pull request projection share: a twin of the log and
// the projection, a story with every event type, and what holds the domain and the projection
// together. It is test code in files of its own, so that the tests can stand in several
// packages: prproj, with all that needs what prproj doesn't export (export_test.go), and those
// under shards (docs/projection.md#the-tests-in-shards).
package prtest

import (
	"context"
	"database/sql"
	"flag"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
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

// Twin is a log with both domains and a projection of both, subscribed as the
// server does it, and the log's own domain instances for comparison.
type Twin struct {
	T    *testing.T
	Log  *eventlog.Log
	Org  *orgdomain.Domain
	PR   *prdomain.Domain
	Proj *projection.Projection

	modules func() []projection.Module
	scratch *projection.Projection // Rebuilt's
	// Now is the moment reads are made at, if set; otherwise the time of the
	// last event (the log has no clock).
	Now time.Time
	// After is called with each event once it is applied, and before what it brings on
	// by itself is (watcher).
	After func(ev eventlog.Event)
}

// watcher is a domain with no events of its own, which tells the twin of every one.
type watcher struct{ w *Twin }

func (watcher) Payloads() []eventlog.Payload { return nil }
func (watcher) Check(eventlog.Event) error   { return nil }
func (watcher) Apply(eventlog.Event)         {}

// Follow implements eventlog.Follower, and brings on nothing.
func (o watcher) Follow(last eventlog.Event, _ eventlog.Skip) (eventlog.Draft, bool) {
	if o.w.After != nil {
		o.w.After(last)
	}
	return eventlog.Draft{}, false
}

// New is a twin with nothing told to it yet.
func New(t *testing.T) *Twin {
	t.Helper()
	return NewOf(t, func() []projection.Module {
		return []projection.Module{orgproj.New(), consistproj.New(), prproj.New(), faultproj.New()}
	})
}

// NewOf is New with a projection of other modules.
func NewOf(t *testing.T, modules func() []projection.Module) *Twin {
	t.Helper()
	var org *orgdomain.Domain
	var pr *prdomain.Domain
	w := &Twin{T: t, modules: modules}
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if org == nil { // the log's own; later calls are dry runs
			var ok1, ok2 bool
			org, ok1 = ds[0].(*orgdomain.Domain)
			pr, ok2 = ds[1].(*prdomain.Domain)
			if !ok1 || !ok2 {
				t.Fatal("domains.All is not the organisation domain and the pull request domain")
			}
			return append([]eventlog.Domain{watcher{w}}, ds...)
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := projection.New(w.modules()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	l.Subscribe(p)
	w.Log, w.Org, w.PR, w.Proj = l, org, pr, p
	p.Bind(func() (time.Time, error) {
		if !w.Now.IsZero() {
			return w.Now, nil
		}
		var last time.Time
		if evs := l.Events(); len(evs) > 0 {
			last = evs[len(evs)-1].At
		}
		return last, nil
	})
	return w
}

// Replay appends events (a story's) to the twin one by one, calling after for
// each, with their own timestamps. It fails if after wasn't, whose comparisons would then
// have passed unmade.
func (w *Twin) Replay(events []eventlog.Event, after func(i int, ev eventlog.Event)) {
	w.T.Helper()
	called := 0
	if after != nil && len(events) > 0 {
		last := events[0].Seq - 1
		w.After = func(ev eventlog.Event) {
			if ev.Seq > last {
				last = ev.Seq
				called++
				after(int(ev.Seq-events[0].Seq), ev)
			}
		}
		defer func() { w.After = nil }()
	}
	for _, ev := range events {
		got, err := w.Log.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload})
		if err != nil {
			w.T.Fatalf("event %d (%s by %s): %v", ev.Seq, ev.Type(), ev.Actor, err)
		}
		if got.Seq != ev.Seq {
			w.T.Fatalf("event %d got sequence %d", ev.Seq, got.Seq)
		}
	}
	if after != nil && called != len(events) {
		w.T.Fatalf("what was to be called after each of %d events was after %d", len(events), called)
	}
}

// Dump is all that the projection holds.
func (w *Twin) Dump() string {
	w.T.Helper()
	s, err := w.Proj.Dump(context.Background())
	if err != nil {
		w.T.Fatal(err)
	}
	return s
}

// DB is the projection, to read.
func (w *Twin) DB() projection.ReadDB {
	w.T.Helper()
	db, err := w.Proj.Read(context.Background())
	if err != nil {
		w.T.Fatal(err)
	}
	return db
}

// Rebuilt is the dump of a fresh projection built from the log's events. It
// is one projection's Rebuild each time, which makes a database of its own from
// nothing: a projection apiece would only make every table twice.
func (w *Twin) Rebuilt() string {
	w.T.Helper()
	if w.scratch == nil {
		p, err := projection.New(w.modules()...)
		if err != nil {
			w.T.Fatal(err)
		}
		w.T.Cleanup(func() {
			if err := p.Close(); err != nil {
				w.T.Error(err)
			}
		})
		w.scratch = p
	}
	if err := w.scratch.Rebuild(w.Log.Events()); err != nil {
		w.T.Fatal(err)
	}
	s, err := w.scratch.Dump(context.Background())
	if err != nil {
		w.T.Fatal(err)
	}
	return s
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
