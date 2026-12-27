package prdomain_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 346: runs that come a while after what starts them (docs/consistency.md#workflow-runs).

const (
	onPush = "on: push\nrun-name: push of ${{ github.event.head_commit.message }}\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"
	onPull = "on: {pull_request: {paths: ['*.go']}}\nrun-name: ${{ github.event.action }} ${{ github.event.pull_request.title }} ${{ github.run_number }}\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"
	onHand = "on: workflow_dispatch\nrun-name: by hand\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"
	onLost = "on: push\njobs: {a: {runs-on: x, environment: prod, steps: [{run: a}]}}\n"
)

func startHeld(t *testing.T, seconds int, files ...string) *started {
	t.Helper()
	s := startWorld(t, files...)
	s.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{WorkflowRunDelay: &seconds})
	s.mark()
	return s
}

func TestRunsAreHeld(t *testing.T) {
	t.Parallel()
	s := startHeld(t, 10, onPush, onPull, onHand, onLost)
	pr := s.pull()
	s.want("at once: neither a run nor one that is missing")
	title := "Another title"
	pr.By("bob").Edit(&title, nil, nil)
	s.Wait(4 * time.Second)
	s.api.Branch("main").Push(story.Commit("Later").File("y.go", "package main\n"))
	s.Do("alice", prdomain.WorkflowDispatched{Repo: "acme/api", Path: ".github/workflows/c.yml", Ref: gitmodel.HeadsPrefix + "main"})
	s.want("a dispatch doesn't wait", "c.yml workflow_dispatch alice main: by hand")
	s.Wait(6 * time.Second)
	s.User("tick")
	s.want("ten seconds on, as things were", "a.yml push bob x: push of On x", "b.yml pull_request bob x: opened About x 1", "!d.yml push: unplanned-environment")
	s.Wait(10 * time.Second)
	s.User("tock")
	s.want("the second push's", "a.yml push alice main: push of Later", "!d.yml push: unplanned-environment")
	s.Check(t)
}

// TestHeldRunsThatNeverCome: what happens meanwhile stops them, or tells of them.
func TestHeldRunsThatNeverCome(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		do   func(*started, string)
		want []string
	}{
		"the workflow turned off": {do: func(s *started, _ string) {
			s.Do("alice", prdomain.WorkflowDisabled{Repo: "acme/api", Path: ".github/workflows/a.yml"})
		}},
		"the switch":             {do: func(s *started, _ string) { s.api.StartsRuns(false) }},
		"the repository deleted": {do: func(s *started, _ string) { s.Do("alice", orgdomain.RepoDeleted{Repo: "acme/api"}) }},
		"the delay set to 0": {
			do: func(s *started, _ string) {
				none := 0
				s.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{WorkflowRunDelay: &none})
			},
			want: []string{"a.yml push alice main: push of Go"},
		},
		"told": {
			do: func(s *started, sha string) {
				s.Do("alice", prdomain.WorkflowRunRequested{Repo: "acme/api", Path: ".github/workflows/a.yml", Name: "CI", Event: "push", SHA: sha, Branch: "main", Title: "Told",
					Jobs: prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}, When: "success"}}})
			},
			want: []string{"a.yml push alice main: Told"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := startHeld(t, 10, onPush)
			s.api.Branch("main").Push(story.Commit("Go").File("y.go", "package main\n"))
			sha := s.api.RefSHA("main")
			c.do(s, sha)
			s.Wait(10 * time.Second)
			s.User("tick")
			s.want(name, c.want...)
			s.Check(t)
		})
	}
}

// TestHeldRunsByTheClock: nothing but the clock brings them, a saved log goes on with them, and
// nobody else says that they are due.
func TestHeldRunsByTheClock(t *testing.T) {
	t.Parallel()
	s := startHeld(t, 10, onPush)
	s.api.Branch("main").Push(story.Commit("Go").File("y.go", "package main\n"))
	of := int64(len(s.events()))
	saved, err := s.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	log := loadedAt(t, saved, s.events()[of-1].At).log
	last := func() []eventlog.Type {
		since := log.Events()[of:]
		out := make([]eventlog.Type, 0, len(since))
		for _, ev := range since {
			out = append(out, ev.Type())
		}
		return out
	}
	due := prdomain.WorkflowRunsDue{Of: of}
	for name, c := range map[string]struct {
		draft eventlog.Draft
		want  error
	}{
		"early":            {eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: due}, eventlog.ErrInvalid},
		"of nothing":       {eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.WorkflowRunsDue{Of: 1}}, eventlog.ErrReference},
		"by somebody else": {eventlog.Draft{Actor: "alice", Payload: due}, eventlog.ErrNotAllowed},
	} {
		if _, err := log.Append(c.draft); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	for seconds, want := range [][]eventlog.Type{9: nil, 10: {prdomain.TypeWorkflowRunsDue, prdomain.TypeWorkflowRunRequested, prdomain.TypeCheckRunCreated}} {
		if _, err := log.SetClock(log.Events()[of-1].At.Add(time.Duration(seconds) * time.Second)); err != nil {
			t.Fatal(err)
		}
		if got := last(); !slices.Equal(got, want) {
			t.Errorf("after %d s: %v, want %v", seconds, got, want)
		}
	}
}
