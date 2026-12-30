package prdomain_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 314: what a workflow file plans is what a run can be requested with. Nothing
// requests one from a file yet, so the test does.

// plannedFrom plans a file for a push, as a run's request has the jobs. ok is false for a
// file that isn't planned.
func plannedFrom(t *testing.T, text []byte) (plan prdomain.Plan, ok bool) {
	t.Helper()
	w, unread := workflowfile.Read(text)
	if len(unread) > 0 {
		t.Fatal(unread)
	}
	p, refusals := workflowplan.Of(w, workflowplan.Context{
		GitHub: map[string]workflowplan.Value{
			"event_name": workflowplan.Text("push"), "ref": workflowplan.Text("refs/heads/main"), "event": workflowplan.Part(),
		},
		Inputs: workflowplan.Map(),
	})
	for _, j := range p.Jobs {
		plan = append(plan, prdomain.PlannedJob{
			Key: j.Key, Name: j.Name, MatrixName: j.MatrixName, Labels: j.Labels, Needs: j.Needs, When: prdomain.JobWhen(j.When), If: j.If,
			ContinueOnError: j.ContinueOnError, FailFast: j.FailFast, TimeoutMinutes: j.TimeoutMinutes, Permissions: j.Permissions,
		})
	}
	return plan, len(refusals) == 0
}

// eventsOf are all the events of a story, those that the twin made by itself too.
func eventsOf(t *testing.T, w *story.World) []eventlog.Event {
	t.Helper()
	return replayed(t, w).Events()
}

// toldOf are those that it told.
func toldOf(t *testing.T, w *story.World) []eventlog.Event {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func TestFilesPlansAreTaken(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("../../github/workflowfile/testdata/reads/*.yml")
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string][]byte{"skipped": []byte(`
on: push
jobs:
  build: {runs-on: x, if: github.event_name == 'release', steps: [{run: make}]}
  test: {needs: build, runs-on: '${{ matrix.os }}', strategy: {matrix: {os: [x, y]}}, steps: [{run: make}]}
  ship: {needs: test, uses: ./.github/workflows/ship.yml, strategy: {matrix: {to: [a, b]}}}
  tell: {needs: [build, ship], if: always(), runs-on: x, steps: [{run: make}]}
`)}
	for _, name := range names {
		if texts[filepath.Base(name)], err = os.ReadFile(name); err != nil { //nolint:gosec // G304: a name of testdata
			t.Fatal(err)
		}
	}
	taken := 0
	for name, text := range texts {
		plan, ok := plannedFrom(t, text)
		if !ok {
			continue
		}
		taken++
		x := newSuiteWorld()
		run := actionsRun(x.sha, 0)
		run.Jobs = plan
		x.w.Do("alice", run)
		if err := x.w.Err(); err != nil {
			t.Errorf("%s: %v, of %+v", name, err, plan)
		}
		if name != "skipped" {
			continue
		}
		var got []string
		for _, ev := range eventsOf(t, x.w) {
			if p, ok := ev.Payload.(prdomain.CheckRunCreated); ok {
				got = append(got, p.Name+" "+string(p.Status))
			}
		}
		if want := []string{"build completed", "test completed", "ship completed", "tell queued"}; !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if taken < 6 {
		t.Errorf("only %d files were planned", taken)
	}
}

// TestFilesLimits: what a file says of failing fast and of time is in the request, and the
// two agree on how many jobs a matrix has.
func TestFilesLimits(t *testing.T) {
	t.Parallel()
	matrix := func(n int) []byte {
		return []byte(`{on: push, jobs: {a: {runs-on: x, timeout-minutes: 5, steps: [{run: make}],
			strategy: {fail-fast: false, matrix: {v: [0` + strings.Repeat(", 1", n-1) + `]}}, name: "${{ strategy.job-index }}"}}}`)
	}
	plan, ok := plannedFrom(t, matrix(prdomain.MatrixLimit))
	if !ok || len(plan) != prdomain.MatrixLimit || plan[0].FailFast == nil || *plan[0].FailFast || plan[0].TimeoutMinutes != 5 {
		t.Fatalf("%v %+v", ok, plan)
	}
	x := newSuiteWorld()
	run := actionsRun(x.sha, 0)
	run.Jobs = plan
	x.w.Do("alice", run)
	x.w.Check(t)
	if _, ok := plannedFrom(t, matrix(prdomain.MatrixLimit+1)); ok {
		t.Error("a matrix over the limit is planned")
	}
}

// TestConditionsAgree holds the words that a file's plan uses against what the domain makes
// of them.
func TestConditionsAgree(t *testing.T) {
	t.Parallel()
	for _, when := range []prdomain.JobWhen{prdomain.WhenSuccess, prdomain.WhenAlways, prdomain.WhenFailure, prdomain.WhenNotCancelled, prdomain.WhenNever} {
		for _, end := range []prdomain.CheckConclusion{prdomain.ConclusionSuccess, prdomain.ConclusionFailure, prdomain.ConclusionCancelled} {
			x := newSuiteWorld()
			run := actionsRun(x.sha, 0)
			run.Jobs = planned("build", "next")
			run.Jobs[1].Needs, run.Jobs[1].When = []string{"build"}, when
			x.w.Do("alice", run)
			x.w.Do(orgdomain.ActionsBot, prdomain.CheckRunUpdated{
				Repo: "acme/api", Run: lastSeq(t, x.w, prdomain.TypeCheckRunCreated), Conclusion: end,
				Runner: &prdomain.JobRunner{ID: 1, Name: "r1", GroupName: "g"},
			})
			x.w.Check(t)
			var next eventlog.Payload
			for _, ev := range eventsOf(t, x.w) {
				if p, ok := ev.Payload.(prdomain.CheckRunCreated); ok {
					next = p
				}
			}
			made, _ := next.(prdomain.CheckRunCreated)
			holds, why := workflowplan.Condition{When: workflowplan.When(when)}.Holds(workflowplan.Facts{
				Failed: end == prdomain.ConclusionFailure, Unpassed: end != prdomain.ConclusionSuccess,
			})
			if made.Name != "next" || len(why) > 0 || holds != (made.Status == prdomain.CheckQueued) {
				t.Errorf("%s after %s: %v %v, and the domain makes %+v", when, end, holds, why, made)
			}
		}
	}
}
