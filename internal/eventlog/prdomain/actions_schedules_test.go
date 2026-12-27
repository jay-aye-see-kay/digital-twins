package prdomain_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Card 346: workflows on `schedule`, by the clock (docs/actions.md#schedules).
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule

// scheduled is acme/api's log on a clock that a test moves.
type scheduled struct {
	t   *testing.T
	log *eventlog.Log
}

func startSchedules(t *testing.T, files ...string) *scheduled {
	t.Helper()
	s := startWorld(t, files...)
	saved, err := s.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	return loadedAt(t, saved, s.Now())
}

func loadedAt(t *testing.T, text []byte, now time.Time) *scheduled {
	t.Helper()
	clk, err := clock.NewManual(now)
	if err != nil {
		t.Fatal(err)
	}
	log, err := eventlog.Load(bytes.NewReader(text), clk, domains.All)
	if err != nil {
		t.Fatal(err)
	}
	return &scheduled{t, log}
}

// to moves the clock, and is what the schedules did, each as `file actor time: title`, and
// what was left out.
func (s *scheduled) to(at time.Time) []string {
	s.t.Helper()
	from := s.log.Len()
	if _, err := s.log.SetClock(at); err != nil {
		s.t.Fatal(err)
	}
	return s.since(from)
}

func (s *scheduled) since(from int) []string {
	s.t.Helper()
	const layout = "2006-01-02 15:04"
	out := []string{}
	for _, ev := range s.log.Events()[from:] {
		switch p := ev.Payload.(type) {
		case prdomain.WorkflowRunRequested:
			if p.Event == "schedule" {
				out = append(out, fmt.Sprintf("%s %s %s: %s", strings.TrimPrefix(p.Path, ".github/workflows/"), ev.Actor, ev.At.Format(layout), p.Title))
			}
		case prdomain.WorkflowSchedulesLeftOut:
			for _, l := range p.Schedules {
				out = append(out, fmt.Sprintf("%s left out from %s to %s", l.Cron, l.From.Format(layout), p.Until.Format(layout)))
			}
		}
	}
	return out
}

func (s *scheduled) append(actor string, p eventlog.Payload) {
	s.t.Helper()
	if _, err := s.log.Append(eventlog.Draft{Actor: actor, Payload: p}); err != nil {
		s.t.Fatal(err)
	}
}

func (s *scheduled) want(what string, got []string, want ...string) {
	s.t.Helper()
	if !slices.Equal(got, want) {
		s.t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestSchedulesStartRuns(t *testing.T) {
	t.Parallel()
	tokyo := workflowText("{schedule: [{cron: '30 17 * * *', timezone: Asia/Tokyo}]}")
	s := startSchedules(t,
		saying("{schedule: [{cron: '30 5 * * 1,3'}, {cron: '30 5,17 * * 2,4'}]}", "${{ github.event.schedule }} on ${{ github.ref }} #${{ github.run_number }}"),
		tokyo,
	)
	day := func(d, hour, minute int) time.Time { return time.Date(2026, 1, d, hour, minute, 0, 0, time.UTC) } // the 5th is a Monday
	s.want("up to the second before", s.to(day(6, 5, 29)))
	if due, ok := s.log.NextDue(); !ok || !due.Equal(day(6, 5, 30)) {
		t.Errorf("next is %v", due)
	}
	s.want("a day of each", s.to(day(7, 5, 30)), "a.yml alice 2026-01-06 05:30: 30 5,17 * * 2,4 on refs/heads/main #1", "b.yml alice 2026-01-06 08:30: CI",
		"a.yml alice 2026-01-06 17:30: 30 5,17 * * 2,4 on refs/heads/main #2", "a.yml alice 2026-01-07 05:30: 30 5 * * 1,3 on refs/heads/main #3")

	// What ends one, and begins it again from there.
	const a, b = ".github/workflows/a.yml", ".github/workflows/b.yml"
	s.append("bob", prdomain.WorkflowDisabled{Repo: "acme/api", Path: a})
	s.want("turned off", s.to(day(9, 0, 0)), "b.yml alice 2026-01-07 08:30: CI", "b.yml alice 2026-01-08 08:30: CI")
	s.append("bob", prdomain.WorkflowEnabled{Repo: "acme/api", Path: a})
	s.append("bob", prdomain.FileDeleted{Repo: "acme/api", Branch: "main", Path: b, Message: "No more", SHA: gitmodel.BlobSHA(tokyo)})
	s.want("turned on by another, who is then its actor, and one without its file", s.to(day(13, 6, 0)),
		"a.yml bob 2026-01-12 05:30: 30 5 * * 1,3 on refs/heads/main #4", "a.yml bob 2026-01-13 05:30: 30 5,17 * * 2,4 on refs/heads/main #5")
	s.append("twin", orgdomain.WorkflowRunsSet{Repo: "acme/api", Start: false})
	s.want("the harness tells of the runs", s.to(day(15, 0, 0)))
	s.append("twin", orgdomain.WorkflowRunsSet{Repo: "acme/api", Start: true})
	s.want("and the twin again: by who last moved the branch", s.to(day(15, 6, 0)), "a.yml bob 2026-01-15 05:30: 30 5,17 * * 2,4 on refs/heads/main #6")
	s.append("alice", orgdomain.RepoArchived{Repo: "acme/api"})
	s.want("archived", s.to(day(20, 0, 0)))

	// The log saved is the same, on its own clock and later.
	var saved bytes.Buffer
	if err := s.log.Save(&saved); err != nil {
		t.Fatal(err)
	}
	again := loadedAt(t, saved.Bytes(), day(20, 0, 0))
	if got, want := again.since(0), s.since(0); !slices.Equal(got, want) || again.log.Len() != s.log.Len() {
		t.Errorf("loaded: %d events, %q\nwant %d, %q", again.log.Len(), got, s.log.Len(), want)
	}
}

// missing are the runs that weren't started, each as `file why`.
func (s *scheduled) missing() []string {
	s.t.Helper()
	pulls, ok := s.log.Domains()[1].(*prdomain.Domain)
	if !ok {
		s.t.Fatal("the second domain isn't the pull request domain")
	}
	all := pulls.AllNotStarted()
	out := make([]string, 0, len(all))
	for _, n := range all {
		out = append(out, strings.TrimPrefix(n.Path, ".github/workflows/")+" "+strings.Join(n.Why, "; "))
	}
	return out
}

// TestSchedulesAreCapped: a clock that jumps far leaves out all but the latest, says so, and
// the saved log loads the same.
func TestSchedulesAreCapped(t *testing.T) {
	t.Parallel()
	s := startSchedules(t, workflowText("{schedule: [{cron: '*/5 * * * *'}]}"), workflowText("{schedule: [{cron: '0 0 1 * *'}]}"))
	end := time.Date(2027, 1, 5, 9, 0, 0, 0, time.UTC)
	got := s.to(end)
	if want := prdomain.MaxSchedulesDue + 1; len(got) != want+1 {
		t.Fatalf("%d, want %d runs and the two schedules left out", len(got), want)
	}
	s.want("what is said", got[:3], "*/5 * * * * left out from 2026-01-05 09:05 to 2027-01-03 15:20", "0 0 1 * * left out from 2026-02-01 00:00 to 2027-01-03 15:20",
		"a.yml alice 2027-01-03 15:25: CI")
	s.want("the last", got[len(got)-1:], "a.yml alice 2027-01-05 09:00: CI")
	if got := s.to(end.Add(time.Hour)); len(got) != 12 {
		t.Errorf("an hour more has %d", len(got))
	}
	var saved bytes.Buffer
	if err := s.log.Save(&saved); err != nil {
		t.Fatal(err)
	}
	again := loadedAt(t, saved.Bytes(), end.Add(time.Hour))
	if !slices.Equal(again.since(0), s.since(0)) || again.log.Len() != s.log.Len() {
		t.Errorf("loaded it has %d events, want %d", again.log.Len(), s.log.Len())
	}
}

func TestSchedulesRefused(t *testing.T) {
	t.Parallel()
	s := startSchedules(t, workflowText("{schedule: [{cron: '0 12 * * *'}]}"), workflowText("{schedule: [{cron: '0 13 * * *', timezone: Mars/Olympus}]}"),
		strings.Replace(workflowText("{schedule: [{cron: '0 14 * * *'}]}"), "runs-on: ubuntu-latest", "runs-on: ubuntu-latest, environment: production", 1))
	due := prdomain.WorkflowScheduleDue{Repo: "acme/api", Path: ".github/workflows/a.yml", Cron: "0 12 * * *"}
	other := due
	other.Cron = "0 13 * * *"
	for _, c := range []struct {
		name, actor string
		p           eventlog.Payload
		err         error
	}{
		{"by a person", "alice", due, eventlog.ErrNotAllowed},
		{"before its time", orgdomain.ActionsBot, due, eventlog.ErrInvalid},
		{"one there isn't", orgdomain.ActionsBot, other, eventlog.ErrReference},
		{"left out by a person", "alice", prdomain.WorkflowSchedulesLeftOut{}, eventlog.ErrNotAllowed},
		{"nothing left out", orgdomain.ActionsBot, prdomain.WorkflowSchedulesLeftOut{}, eventlog.ErrInvalid},
	} {
		if _, err := s.log.Append(eventlog.Draft{Actor: c.actor, Payload: c.p}); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
	s.want("only the first can be run", s.to(time.Date(2026, 1, 5, 23, 0, 0, 0, time.UTC)), "a.yml alice 2026-01-05 12:00: CI")
	missing := s.missing()
	if len(missing) != 2 || !strings.Contains(missing[0], "b.yml schedule-unclear: \"Mars/Olympus\"") || !strings.Contains(missing[1], "c.yml") {
		t.Errorf("missing: %q", missing)
	}
}
