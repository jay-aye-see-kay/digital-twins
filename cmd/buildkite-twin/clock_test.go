package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/buildkite/go-buildkite/v5"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
)

// TestAMonthAndThenRealTime: a month of builds is told on a simulated clock, one a day, which a
// rule runs; then the clock is let run from there, and the next build passes by itself.
func TestAMonthAndThenRealTime(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-run=false")
	s.unlimited()
	s.harness(http.MethodPost, "runners", `{"start_after":1,"run_for":1,"outcome":{"exit_status":0}}`)
	client := s.client("read_builds", "write_builds")
	build := func() string {
		b, _, err := client.Builds.Create(t.Context(), world.Org, "web", buildkite.CreateBuild{Commit: "HEAD", Branch: "main", Message: "A day"})
		if err != nil {
			t.Fatal(err)
		}
		return strconv.Itoa(b.Number)
	}
	state := func(number string) buildkite.Build {
		b, _, err := client.Builds.Get(t.Context(), world.Org, "web", number, nil)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const days = 30
	var first time.Time
	for day := range days {
		made := build()
		s.harness(http.MethodPost, "clock", `{"advance":"24h"}`)
		b := state(made)
		if day == 0 {
			first = b.CreatedAt.Time
		}
		if since := b.CreatedAt.Sub(first).Round(time.Hour); b.State != "blocked" && b.State != "passed" || since != time.Duration(day)*24*time.Hour {
			t.Errorf("day %d: %s, %s after the first", day+1, b.State, since)
		}
	}

	if got := s.harness(http.MethodPost, "clock", `{"run":true}`); !strings.Contains(got, `"running":true`) {
		t.Error(got)
	}
	made := build()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	for b := state(made); b.State == "scheduled" || b.State == "running"; b = state(made) {
		if ctx.Err() != nil {
			t.Fatalf("it is %s for ever", b.State)
		}
	}
	if since := state(made).CreatedAt.Sub(first); since < days*24*time.Hour || since > days*24*time.Hour+time.Hour {
		t.Errorf("the last is %s after the first", since)
	}
}
