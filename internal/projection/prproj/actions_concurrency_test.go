package prproj_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Concurrency of workflow runs and jobs (card 332, docs/actions.md#concurrency).

// TestPendingGate: nothing merges past a run that waits for its group, whatever an older run of
// its workflow or a status says, and one that isn't required leaves the head unstable.
func TestPendingGate(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
	ci := api.Workflow(ciFile, "CI").By("bob").PlansJobs(prdomain.PlannedJob{Key: "build"}).In(prdomain.Concurrency{Group: "ci", CancelInProgress: true})
	head := api.RefSHA("feature")
	var first, second, other *story.WorkflowRunRef
	var again *story.JobRef
	does := func(what func()) func(*story.World) { return func(*story.World) { what() } }
	checkGateSteps(t, w, []gateStep{
		{"one passes", does(func() { first = ci.Run(head, "push"); first.Job("build").Succeeds() }), prproj.MergeStateClean},
		{"and is run again", does(func() { again = first.Rerun("bob").Job("build").Starts() }), prproj.MergeStateBlocked},
		{"another waits for it", does(func() { second = ci.Run(head, "push") }), prproj.MergeStateBlocked},
		{"a status passes", does(func() { api.Status(head, "build").By("bob").Success() }), prproj.MergeStateBlocked},
		{"the first ends as it passes", does(func() { again.Succeeds() }), prproj.MergeStateBlocked},
		{"the second passes", does(func() { second.Job("build").Succeeds() }), prproj.MergeStateClean}, // the first's run is cancelled, and its check passed
		{"the first is deleted", does(func() { first.Delete("alice") }), prproj.MergeStateClean},
		{"one of another workflow holds a group", does(func() {
			docs := api.Workflow(".github/workflows/docs.yml", "Docs").By("bob").Plans("docs").In(prdomain.Concurrency{Group: "docs"})
			other = docs.Run(head, "push")
			docs.Run(head, "push")
		}), prproj.MergeStateUnstable},
		{"it passes, and the next isn't over", does(func() { other.Job("docs").Succeeds() }), prproj.MergeStateUnstable},
	})
}

// TestGroupsAgree plays random schedules of runs whose groups meet, and has the projection, the
// webhooks' rules and the domain read the same after every event, the twin's own too: who is
// in each group and in which order, which runs wait, and the state of each run and job.
func TestGroupsAgree(t *testing.T) { //nolint:gocognit,funlen // one world, read each way
	t.Parallel()
	for seed := range uint64(12) {
		tw, r := newTwin(t), rng.New(seed)
		tw.replay(mustEvents(t, gateStory()), nil)
		reads := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
		repo := repoID(t, tw, "acme/api")
		waited := 0
		tw.after = func(ev eventlog.Event) {
			suites := tw.pr.CheckSuites("acme/api")
			for id, info := range suites {
				if info.Workflow == "" {
					continue // an App's
				}
				status, conclusion := info.Plan.State(info.Jobs, info.Stop, info.Waits)
				suite := mustSuite(t, reads, "bob", repo, id)
				state, err := reads.WorkflowRunState(t.Context(), id)
				if err != nil || suite.Status != status || suite.Conclusion != conclusion || state.Status != status || suite.WorkflowRun.Waits != info.Waits {
					t.Fatalf("seed %d, event %d (%s): the domain has %s %q, waiting %t; the API %s %q, waiting %t; webhooks %s (%v)", seed, ev.Seq, ev.Type(),
						status, conclusion, info.Waits, suite.Status, suite.Conclusion, suite.WorkflowRun.Waits, state.Status, err)
				}
				if info.Waits && status != prdomain.CheckCompleted {
					waited++
				}
			}
			var want, got []string
			for name, members := range tw.pr.ConcurrencyGroups("acme/api") {
				for i, m := range members {
					want = append(want, fmt.Sprintf("%s %d: %d %d", name, i, m.Suite+1, m.Job))
				}
			}
			groups, err := reads.ConcurrencyGroups(t.Context(), "bob", repo, projection.PageArgs{Size: 100})
			if err != nil {
				t.Fatal(err)
			}
			for _, listed := range groups.Items {
				g, err := reads.ConcurrencyGroup(t.Context(), "bob", repo, listed.Name)
				if err != nil || g.Name != listed.Name || !g.AcquiredAt.Equal(listed.AcquiredAt) || g.AcquiredAt.After(ev.At) {
					t.Fatalf("%+v is listed as %+v (%v)", g, listed, err)
				}
				for _, m := range g.Members {
					got = append(got, fmt.Sprintf("%s %d: %d %d", strings.ToLower(g.Name), m.Position, m.RunID, m.JobID))
				}
			}
			slices.Sort(want)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Fatalf("seed %d, event %d (%s): the groups are %q, and the domain's %q", seed, ev.Seq, ev.Type(), got, want)
			}
		}
		for range 60 {
			randomGroupStep(t, tw, r)
		}
		tw.after = nil
		if waited == 0 {
			t.Errorf("seed %d: no run waited", seed)
		}
		if seed%5 == 0 && tw.dump() != tw.rebuilt() {
			t.Errorf("seed %d: rebuilt, the projection is another", seed)
		}
	}
}

// randomGroupStep has a run requested, stopped, run again or deleted, or a job start or end, some
// minutes after the last.
func randomGroupStep(t *testing.T, tw *twin, r *rng.Source) { //nolint:funlen // one choice after another
	t.Helper()
	events := tw.log.Events()
	do := func(actor string, p eventlog.Payload) {
		t.Helper()
		at := events[len(events)-1].At.Add(time.Duration(r.IntN(4)) * time.Minute)
		if _, err := tw.log.Append(eventlog.Draft{Actor: actor, At: at, Payload: p}); err != nil && !errors.Is(err, prdomain.ErrCheckUnmodelled) && !errors.Is(err, prdomain.ErrWorkflowRunOver) { // the clock was first
			t.Fatal(err)
		}
	}
	group := func() *prdomain.Concurrency {
		g := prdomain.Concurrency{Group: []string{"g", "G", "h", "i"}[r.IntN(4)]}
		switch r.IntN(3) {
		case 0:
			g.CancelInProgress = true
		case 1:
			g.Queue = prdomain.QueueMax
		}
		return &g
	}
	suites := tw.pr.CheckSuites("acme/api")
	maps.DeleteFunc(suites, func(_ int64, info prdomain.CheckSuiteInfo) bool { return info.Workflow == "" })
	if len(suites) == 0 || r.IntN(5) == 0 {
		sha, _ := tw.pr.Git("acme/api").Tip("feature")
		p := prdomain.WorkflowRunRequested{
			Repo: "acme/api", Path: ciFile, Name: "CI", Event: "push", SHA: sha.SHA, Branch: "feature", Title: "x", Concurrency: group(),
			Jobs: prdomain.Plan{
				{Key: "a", Name: "a", Labels: []string{"x"}}, {Key: "b", Name: "b", Labels: []string{"x"}, Needs: []string{"a"}, When: prdomain.WhenAlways},
				{Key: "m", Name: "m 1", Labels: []string{"x"}, MaxParallel: 1, Concurrency: group()}, {Key: "m", Name: "m 2", Labels: []string{"x"}, MaxParallel: 1, Concurrency: group()},
			},
		}
		if r.IntN(4) == 0 {
			p.Concurrency = nil
		}
		do("bob", p)
		return
	}
	all := slices.Sorted(maps.Keys(suites))
	id := all[r.IntN(len(all))]
	info := suites[id]
	run := id + 1 // both are children of one event
	if status, _ := info.Plan.State(info.Jobs, info.Stop, info.Waits); status == prdomain.CheckCompleted {
		switch r.IntN(4) {
		case 0:
			do("alice", prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: run})
		case 1:
			do("alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: run})
		}
		return
	}
	if r.IntN(10) == 0 {
		do("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: run, Force: r.IntN(3) == 0})
		return
	}
	for i := range info.Plan {
		j, made := info.Jobs[i+1]
		if !made || j.Status == prdomain.CheckCompleted || j.Status == prdomain.CheckPending || r.IntN(2) == 0 {
			continue
		}
		job, _ := tw.pr.WorkflowJob("acme/api", id, info.Plan[i].Name)
		up := prdomain.CheckRunUpdated{Repo: "acme/api", Run: job, Conclusion: []prdomain.CheckConclusion{prdomain.ConclusionSuccess, prdomain.ConclusionFailure}[r.IntN(2)]}
		if j.Status == prdomain.CheckQueued {
			up.Status, up.Conclusion, up.Runner = prdomain.CheckInProgress, "", &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}
		}
		do(orgdomain.ActionsBot, up)
		return
	}
}
