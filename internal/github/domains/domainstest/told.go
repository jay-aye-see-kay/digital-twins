package domainstest

import (
	"context"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Empty is a State of all of the twin's modules with nothing told to it yet.
func Empty(tb testing.TB) *State {
	tb.Helper()
	clk, err := clock.NewManual(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		tb.Fatal(err)
	}
	return New(tb, clk, domains.Modules()...)
}

// From is a State of all of the twin's modules that goes on from an image, a story's: a copy to
// ask, or to make a write in that the story isn't to have. It costs what the world weighs. The
// writes are those that the image came of, if the test asks for them (Writes).
func From(tb testing.TB, img *statedb.Image, before ...write.Write) *State {
	tb.Helper()
	s := on(tb, img, engine.Config{}, domains.Modules())
	s.wrote = controltest.Wrote(before)
	return s
}

// Refusal is why a write isn't taken, nil if it is. It changes nothing.
func (s *State) Refusal(w write.Write) error {
	s.tb.Helper()
	return s.Rows.Ask(context.Background(), func(db statedb.DB) error { return s.Rows.Check(db, w) }) //nolint:wrapcheck // the refusal
}
