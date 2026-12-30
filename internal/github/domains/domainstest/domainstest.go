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
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// State is a state of the modules, which keeps what it writes.
type State struct {
	*engine.Shell

	Rows  *statedb.State
	tb    testing.TB
	wrote *controltest.Writes
	// Each, if set, is called for every write, those that the twin makes by itself too, with the
	// state as that one leaves it.
	Each func(w write.Write)
}

// New is an empty one on a clock, which it takes over.
func New(tb testing.TB, clk *clock.Clock, modules ...statedb.Module) *State {
	tb.Helper()
	return on(tb, statedb.ReusingEmpty(), engine.Config{Clock: clk, Rand: rng.New(1)}, modules)
}

func on(tb testing.TB, img *statedb.Image, cfg engine.Config, modules []statedb.Module) *State {
	tb.Helper()
	p, err := engine.NewState(img, modules...)
	if err != nil {
		tb.Fatal(err)
	}
	s := &State{Rows: p, tb: tb, wrote: &controltest.Writes{}}
	cfg.State, cfg.Around = p, []statedb.Around{s.around}
	if s.Shell, _, err = engine.New(cfg); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(s.Done)
	return s
}

// Done lets go of it before the test ends, for a test that has hundreds.
func (s *State) Done() {
	if err := s.Close(); err != nil {
		s.tb.Error(err)
	}
}

func (s *State) around(tx statedb.Tx, w write.Write) (func() error, error) {
	keep, err := s.wrote.Around(tx, w)
	return func() error {
		if s.Each != nil {
			s.Each(w)
		}
		return keep()
	}, err //nolint:wrapcheck // a test
}

// Writes are all that was written, with what From was told was before it.
func (s *State) Writes() []write.Write { return s.wrote.Between(0, s.Rows.Applied()) }

// Len is how many there were.
func (s *State) Len() int { return len(s.Writes()) }

// Tell does one write.
func (s *State) Tell(d write.Draft) (write.Write, error) {
	done, _, err := s.Do(d)
	if err != nil {
		return write.Write{}, err //nolint:wrapcheck // for the test to see
	}
	return done[0], nil
}

// Redo does the writes of a story one by one, each at its time, calling after for each,
// once what it brought on is done too.
func (s *State) Redo(writes []write.Write, after func(i int, w write.Write)) {
	s.tb.Helper()
	for i, w := range writes {
		got, err := s.Tell(w.Draft())
		if err != nil {
			s.tb.Fatalf("event %d (%s by %s): %v", w.Seq, w.Type(), w.Actor, err)
		}
		if got.Seq != w.Seq {
			s.tb.Fatalf("event %d got sequence %d", w.Seq, got.Seq)
		}
		if after != nil {
			after(i, w)
		}
	}
}

// Dump is all that the state holds.
func (s *State) Dump() string {
	s.tb.Helper()
	all, err := s.Rows.Dump(context.Background())
	if err != nil {
		s.tb.Fatal(err)
	}
	return all
}

// DB is the state, to read.
func (s *State) DB() statedb.ReadDB {
	s.tb.Helper()
	db, err := s.Rows.Read(context.Background())
	if err != nil {
		s.tb.Fatal(err)
	}
	return db
}

// Strings is a query's one text column.
func (s *State) Strings(query string, args ...any) []string {
	s.tb.Helper()
	out, err := statedb.QueryAll(context.Background(), s.DB(), func(r *sql.Rows) (string, error) {
		var x string
		return x, r.Scan(&x)
	}, query, args...)
	if err != nil {
		s.tb.Fatal(err)
	}
	return out
}
