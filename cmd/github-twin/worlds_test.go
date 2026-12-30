package main

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command/commandtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// tell has the command at the origin api go on with writes that it has no request for.
func tell(t *testing.T, api string, drafts ...eventlog.Draft) {
	t.Helper()
	commandtest.Tell(t, api, func(from *projection.Image) (*engine.Shell, error) {
		return shell(twin.Config{From: from, Webhooks: webhooktest.Checked(t, rest.NewPayloads(api))})
	}, drafts...)
}

func shell(cfg twin.Config) (*engine.Shell, error) {
	cfg.Feed = rest.NewFeedItems()
	tw, err := twin.New(cfg)
	if err != nil {
		return nil, err //nolint:wrapcheck // for the test to see
	}
	return tw.Shell, nil
}

// reviewerWorld is the flags to start with the world whose reviewer App has its webhook at the
// URL, on a clock that runs, from the machine's time, or on one that steps.
func reviewerWorld(t *testing.T, hookURL string, runs bool) []string {
	t.Helper()
	w, err := world.AppReviewer(hookURL)
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewWall()
	if !runs {
		if clk, err = clock.NewStep(w.Now().Truncate(24*time.Hour), clock.DefaultStep); err != nil { // the twin moves it on to its world's
			t.Fatal(err)
		}
	}
	tw, err := shell(twin.Config{From: twintest.Of(t, w), Clock: clk, Rand: rng.New(1), Webhooks: webhooktest.Checked(t, rest.NewPayloads(""))})
	if err != nil {
		t.Fatal(err)
	}
	return []string{"--from-snapshot", commandtest.Saved(t, tw)}
}
