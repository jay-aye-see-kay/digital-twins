// Package domainstest has modules of GitHub's twin on the engine with nobody asking it
// anything, for the tests of each.
package domainstest

import (
	"context"
	"database/sql"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// State is a state of the modules, which keeps what it writes.
type State struct {
	*engine.Shell

	Proj  *projection.Projection
	tb    testing.TB
	wrote *controltest.Writes
	// Each is called for every write, as ReplayEach has it.
	Each func(ev eventlog.Event)
}

// New is an empty one on a clock, which it takes over.
func New(tb testing.TB, clk *clock.Clock, modules ...projection.Module) *State {
	tb.Helper()
	p, err := engine.NewState(nil, modules...)
	if err != nil {
		tb.Fatal(err)
	}
	s := &State{Proj: p, tb: tb, wrote: &controltest.Writes{}}
	if s.Shell, _, err = engine.New(engine.Config{Clock: clk, Rand: rng.New(1), State: p, Around: []projection.Around{s.around}}); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := s.Close(); err != nil {
			tb.Error(err)
		}
	})
	return s
}

func (s *State) around(tx projection.Tx, ev eventlog.Event) (func() error, error) {
	keep, err := s.wrote.Around(tx, ev)
	return func() error {
		if s.Each != nil {
			s.Each(ev)
		}
		return keep()
	}, err //nolint:wrapcheck // a test
}

// Events are all that was written.
func (s *State) Events() []eventlog.Event { return s.wrote.Between(0, s.Proj.Applied()) }

// Len is how many there were.
func (s *State) Len() int { return len(s.Events()) }

// Tell does one write.
func (s *State) Tell(d eventlog.Draft) (eventlog.Event, error) {
	done, _, err := s.Do(d)
	if err != nil {
		return eventlog.Event{}, err //nolint:wrapcheck // for the test to see
	}
	return done[0], nil
}

// Replay does events (a story's) again one by one, each at its time, calling after for each,
// once what it brought on is done too.
func (s *State) Replay(events []eventlog.Event, after func(i int, ev eventlog.Event)) {
	s.tb.Helper()
	for i, ev := range events {
		got, err := s.Tell(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload})
		if err != nil {
			s.tb.Fatalf("event %d (%s by %s): %v", ev.Seq, ev.Type(), ev.Actor, err)
		}
		if got.Seq != ev.Seq {
			s.tb.Fatalf("event %d got sequence %d", ev.Seq, got.Seq)
		}
		if after != nil {
			after(i, ev)
		}
	}
}

// ReplayEach is Replay, but calls each for every write, those that the twin makes by itself
// too, with the state as that one leaves it.
func (s *State) ReplayEach(events []eventlog.Event, each func(ev eventlog.Event)) {
	s.tb.Helper()
	s.Each = each
	defer func() { s.Each = nil }()
	s.Replay(events, nil)
}

// Dump is all that the state holds.
func (s *State) Dump() string {
	s.tb.Helper()
	all, err := s.Proj.Dump(context.Background())
	if err != nil {
		s.tb.Fatal(err)
	}
	return all
}

// DB is the state, to read.
func (s *State) DB() projection.ReadDB {
	s.tb.Helper()
	db, err := s.Proj.Read(context.Background())
	if err != nil {
		s.tb.Fatal(err)
	}
	return db
}

// Strings is a query's one text column.
func (s *State) Strings(query string, args ...any) []string {
	s.tb.Helper()
	out, err := projection.QueryAll(context.Background(), s.DB(), func(r *sql.Rows) (string, error) {
		var x string
		return x, r.Scan(&x)
	}, query, args...)
	if err != nil {
		s.tb.Fatal(err)
	}
	return out
}
