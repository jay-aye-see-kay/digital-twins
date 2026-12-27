package prproj_test

import (
	"context"
	"slices"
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

// twin is a log with both domains and a projection of both, subscribed as the
// server does it, and the log's own domain instances for comparison.
type twin struct {
	t       *testing.T
	log     *eventlog.Log
	org     *orgdomain.Domain
	pr      *prdomain.Domain
	proj    *projection.Projection
	scratch *projection.Projection // rebuilt's
	// now is the moment reads are made at, if set; otherwise the time of the
	// last event (the log has no clock).
	now time.Time
	// after is called with each event once it is applied, and before what it brings on
	// by itself is (watcher).
	after func(ev eventlog.Event)
}

// watcher is a domain with no events of its own, which tells the twin of every one.
type watcher struct{ w *twin }

func (watcher) Payloads() []eventlog.Payload { return nil }
func (watcher) Check(eventlog.Event) error   { return nil }
func (watcher) Apply(eventlog.Event)         {}

// Follow implements eventlog.Follower, and brings on nothing.
func (o watcher) Follow(last eventlog.Event, _ eventlog.Skip) (eventlog.Draft, bool) {
	if o.w.after != nil {
		o.w.after(last)
	}
	return eventlog.Draft{}, false
}

func newTwin(t *testing.T) *twin {
	t.Helper()
	var org *orgdomain.Domain
	var pr *prdomain.Domain
	w := &twin{t: t}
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
	p, err := projection.New(orgproj.New(), consistproj.New(), prproj.New(), faultproj.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	l.Subscribe(p)
	w.log, w.org, w.pr, w.proj = l, org, pr, p
	p.Bind(func() (time.Time, error) {
		if !w.now.IsZero() {
			return w.now, nil
		}
		var last time.Time
		if evs := l.Events(); len(evs) > 0 {
			last = evs[len(evs)-1].At
		}
		return last, nil
	})
	return w
}

// replay appends events (a story's) to the twin one by one, calling after for
// each, with their own timestamps.
func (w *twin) replay(events []eventlog.Event, after func(i int, ev eventlog.Event)) {
	w.t.Helper()
	if after != nil && len(events) > 0 {
		last := events[0].Seq - 1
		w.after = func(ev eventlog.Event) {
			if ev.Seq > last {
				last = ev.Seq
				after(int(ev.Seq-events[0].Seq), ev)
			}
		}
		defer func() { w.after = nil }()
	}
	for _, ev := range events {
		got, err := w.log.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload})
		if err != nil {
			w.t.Fatalf("event %d (%s by %s): %v", ev.Seq, ev.Type(), ev.Actor, err)
		}
		if got.Seq != ev.Seq {
			w.t.Fatalf("event %d got sequence %d", ev.Seq, got.Seq)
		}
	}
}

func (w *twin) dump() string {
	w.t.Helper()
	s, err := w.proj.Dump(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *twin) db() projection.ReadDB {
	w.t.Helper()
	db, err := w.proj.Read(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return db
}

// rebuilt is the dump of a fresh projection built from the log's events. It
// is one projection's Rebuild each time, which makes a database of its own from
// nothing: a projection apiece would only make every table twice.
func (w *twin) rebuilt() string {
	w.t.Helper()
	if w.scratch == nil {
		p, err := projection.New(orgproj.New(), consistproj.New(), prproj.New(), faultproj.New())
		if err != nil {
			w.t.Fatal(err)
		}
		w.t.Cleanup(func() {
			if err := p.Close(); err != nil {
				w.t.Error(err)
			}
		})
		w.scratch = p
	}
	if err := w.scratch.Rebuild(w.log.Events()); err != nil {
		w.t.Fatal(err)
	}
	s, err := w.scratch.Dump(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// TestEveryPullRequestEventTypeIsHandled: every event type the domain owns has a
// handler, and no other type has. A type two features handle fails New.
func TestEveryPullRequestEventTypeIsHandled(t *testing.T) {
	t.Parallel()

	handled := map[eventlog.Type]bool{}
	for _, typ := range prproj.New().Types() {
		handled[typ] = true
	}
	for _, p := range prdomain.New(orgdomain.New()).Payloads() {
		if !handled[p.EventType()] {
			t.Errorf("no feature handles %s", p.EventType())
		}
		delete(handled, p.EventType())
	}
	for typ := range handled {
		t.Errorf("a handler for %s, which the domain doesn't own", typ)
	}
}

// TestEveryEventTypeHasABumpRule: the bump table has a row for every event
// type the domain owns and no other, each with a status and a source (card
// 013), so a new event type can't forget its updatedAt rule.
func TestEveryEventTypeHasABumpRule(t *testing.T) {
	t.Parallel()

	rules := prproj.BumpRules()
	for _, p := range prdomain.New(orgdomain.New()).Payloads() {
		r, ok := rules[p.EventType()]
		switch {
		case !ok:
			t.Errorf("%s has no bump rule", p.EventType())
		case r.Bumps == "" || r.Source == "":
			t.Errorf("%s: rule %+v says neither what it bumps nor where it comes from", p.EventType(), r)
		case !slices.Contains([]projection.Status{projection.Known, projection.Captured, projection.Observed, projection.Believed}, r.Status):
			t.Errorf("%s: rule has status %q", p.EventType(), r.Status)
		}
		delete(rules, p.EventType())
	}
	for typ := range rules {
		t.Errorf("a bump rule for %s, which the domain doesn't own", typ)
	}
}

func TestStoryCoversEveryEventType(t *testing.T) {
	t.Parallel()

	events, err := tellStory(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[eventlog.Type]bool{}
	for _, ev := range events {
		seen[ev.Type()] = true
	}
	for _, p := range prdomain.New(orgdomain.New()).Payloads() {
		if !seen[p.EventType()] {
			t.Errorf("no event of type %s in the story", p.EventType())
		}
	}
}

// TestIncrementalAndRebuildAgree is the key test: after every event of the
// story the database built tick by tick is identical to one rebuilt from the
// log, with the clock still (same-second ties) and stepping.
func TestIncrementalAndRebuildAgree(t *testing.T) {
	t.Parallel()

	// A subtest each, side by side: the test is the package's longest by far.
	for _, step := range []time.Duration{0, time.Second} {
		t.Run(step.String(), func(t *testing.T) {
			t.Parallel()
			events, err := tellStory(step).Events()
			if err != nil {
				t.Fatal(err)
			}
			w := newTwin(t)
			w.replay(events, func(i int, ev eventlog.Event) {
				if got, want := w.dump(), w.rebuilt(); got != want {
					t.Fatalf("event %d (%s, step %v): incremental and rebuilt databases differ\nincremental:\n%s\nrebuilt:\n%s", i+1, ev.Type(), step, got, want)
				}
			})
			before := w.dump()
			if err := w.proj.Rebuild(w.log.Events()); err != nil {
				t.Fatal(err)
			}
			if after := w.dump(); after != before {
				t.Error("Rebuild in place changed the database")
			}
		})
	}
}
