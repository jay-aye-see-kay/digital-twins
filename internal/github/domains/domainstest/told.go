package domainstest

import (
	"context"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Told is a State of all of the twin's modules that has written the writes, a story's, whose clock
// stands at the last.
func Told(tb testing.TB, writes []write.Write) *State {
	tb.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if len(writes) > 0 {
		start = writes[0].At
	}
	clk, err := clock.NewManual(start)
	if err != nil {
		tb.Fatal(err)
	}
	s := New(tb, clk, domains.Modules()...)
	s.Replay(writes, nil)
	return s
}

// From is a State of all of the twin's modules that goes on from an image, a story's: a copy to
// ask, or to make a write in that the story isn't to have. It costs what the world weighs, and Told
// as many writes as there were.
func From(tb testing.TB, img *statedb.Image) *State {
	tb.Helper()
	return on(tb, img, engine.Config{}, domains.Modules())
}

// Refusal is why a write isn't taken, nil if it is. It changes nothing.
func (s *State) Refusal(w write.Write) error {
	s.tb.Helper()
	return s.Rows.Ask(context.Background(), func(db statedb.DB) error { return s.Rows.Check(db, w) }) //nolint:wrapcheck // the refusal
}
