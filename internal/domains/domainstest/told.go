package domainstest

import (
	"context"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Told is a State of all of the twin's modules that has written the events, a story's, whose clock
// stands at the last.
func Told(tb testing.TB, events []eventlog.Event) *State {
	tb.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if len(events) > 0 {
		start = events[0].At
	}
	clk, err := clock.NewManual(start)
	if err != nil {
		tb.Fatal(err)
	}
	s := New(tb, clk, domains.Modules()...)
	s.Replay(events, nil)
	return s
}

// From is a State of all of the twin's modules that goes on from an image, a story's: a copy to
// ask, or to make a write in that the story isn't to have. It costs what the world weighs, and Told
// as many writes as there were.
func From(tb testing.TB, img *projection.Image) *State {
	tb.Helper()
	return on(tb, img, engine.Config{}, domains.Modules())
}

// Refusal is why a write isn't taken, nil if it is. It changes nothing.
func (s *State) Refusal(ev eventlog.Event) error {
	s.tb.Helper()
	return s.Proj.Ask(context.Background(), func(db projection.DB) error { return s.Proj.Check(db, ev) }) //nolint:wrapcheck // the refusal
}
