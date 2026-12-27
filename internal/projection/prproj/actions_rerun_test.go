package prproj_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Re-running a workflow run (card 313, docs/actions.md#re-running).

const ciFile = ".github/workflows/ci.yml"

// TestRerunGate: a required check waits again as its job is run again, from the request on,
// also while the job waits for another, and passes again. One that isn't run again holds
// what it held. The domain and the projection read the same after every event.
func TestRerunGate(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "lint"}, prdomain.RequiredCheck{Context: "ship"})
	var run *story.WorkflowRunRef
	does := func(what func()) func(*story.World) { return func(*story.World) { what() } }
	passes := func(names ...string) func(*story.World) {
		return does(func() {
			for _, name := range names {
				run.Job(name).Succeeds()
			}
		})
	}
	checkGateSteps(t, w, []gateStep{
		{"ship skipped after a failure, which passes a required check", does(func() {
			run = api.Workflow(ciFile, "CI").By("bob").PlansJobs(
				prdomain.PlannedJob{Key: "lint"}, prdomain.PlannedJob{Key: "build"}, prdomain.PlannedJob{Key: "ship", Needs: []string{"build"}},
			).Run(api.RefSHA("feature"), "push")
			run.Job("lint").Succeeds()
			run.Job("build").Fails()
		}), prproj.MergeStateUnstable},
		{"the failed ones again: ship isn't there", does(func() { run.RerunFailed("bob") }), prproj.MergeStateBlocked},
		{"build passes, and ship is queued", passes("build"), prproj.MergeStateBlocked},
		{"ship passes, and lint passed before", passes("ship"), prproj.MergeStateClean},
		{"ship again, alone", does(func() { run.RerunJob("alice", "ship") }), prproj.MergeStateBlocked},
		{"it fails", does(func() { run.Job("ship").Fails() }), prproj.MergeStateBlocked},
		{"all again", does(func() { run.Rerun("alice") }), prproj.MergeStateBlocked},
		{"all but ship", passes("lint", "build"), prproj.MergeStateBlocked},
		{"and ship", passes("ship"), prproj.MergeStateClean},
		{"deleted, with every attempt", does(func() { run.Delete("alice") }), prproj.MergeStateBlocked},
	})
}

// TestNewestRunGate: of a workflow's runs on a commit only the newest meets a required
// check or fails one, whatever event each was for: an older success doesn't help, also
// while the newest is run again and its job still to come, and an older failure doesn't
// hold. Another workflow's run of the name counts beside it.
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks
func TestNewestRunGate(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "deploy"})
	jobs := []prdomain.PlannedJob{{Key: "build"}, {Key: "deploy", Needs: []string{"build"}, When: prdomain.WhenAlways}}
	run := func(file, event string) *story.WorkflowRunRef {
		return api.Workflow(".github/workflows/"+file, "CI").By("bob").PlansJobs(jobs...).Run(api.RefSHA("feature"), event)
	}
	var older, newer, other *story.WorkflowRunRef
	does := func(what func()) func(*story.World) { return func(*story.World) { what() } }
	checkGateSteps(t, w, []gateStep{
		{"the older passes", does(func() {
			older = run("ci.yml", "push")
			older.Job("build").Succeeds()
			older.Job("deploy").Succeeds()
		}), prproj.MergeStateClean},
		{"a newer one, whose deploy is to come", does(func() { newer = run("ci.yml", "pull_request") }), prproj.MergeStateBlocked},
		{"it fails", does(func() { newer.Job("build").Fails(); newer.Job("deploy").Fails() }), prproj.MergeStateBlocked},
		{"it is run again, and its deploy to come again", does(func() { newer.RerunFailed("bob") }), prproj.MergeStateBlocked},
		{"its build passes", does(func() { newer.Job("build").Succeeds() }), prproj.MergeStateBlocked},
		{"and its deploy", does(func() { newer.Job("deploy").Succeeds() }), prproj.MergeStateClean},
		{"the older is run again, which leaves it the older", does(func() { older.Rerun("bob") }), prproj.MergeStateUnstable},
		{"and fails", does(func() { older.Job("build").Fails(); older.Job("deploy").Fails() }), prproj.MergeStateUnstable},
		{"another workflow's fails", does(func() {
			other = run("other.yml", "push")
			other.Job("build").Succeeds()
			other.Job("deploy").Fails()
		}), prproj.MergeStateBlocked},
		{"that is deleted", does(func() { other.Delete("alice") }), prproj.MergeStateUnstable},
		{"the newer is deleted, and the older is the newest", does(func() { newer.Delete("alice") }), prproj.MergeStateBlocked},
	})
}

// TestNewestRunInQueue: the same of a merge queue's group, in each direction.
func TestNewestRunInQueue(t *testing.T) {
	t.Parallel()
	w, r := queueWorld()
	r.By("alice").Ruleset("queue", queueRuleset(gitmodel.Squash, 2))
	r.Queue("main").Enqueue(1)
	entry := domainQueue(t, w)[0]
	ci := w.Repo(queueRepo).By("bob").Workflow(ciFile, "CI").PlansJobs(prdomain.PlannedJob{Key: "ci"}).On(prdomain.QueueBranch("main", 1, entry.Group.Parent))
	want := map[int]string{}
	then := func(state string) { want[len(mustEvents(t, w))] = "#1 on main " + state }
	older := ci.RunTitled(entry.Group.Commit, "merge_group", "Merge #1")
	older.Job("ci").Succeeds()
	then("MERGEABLE")
	newer := ci.RunTitled(entry.Group.Commit, "merge_group", "Merge #1")
	want[len(mustEvents(t, w))-1] = "#1 on main AWAITING_CHECKS" // requested, and its job not queued
	then("AWAITING_CHECKS")
	older.Rerun("bob").Job("ci").Fails()
	then("AWAITING_CHECKS")
	newer.Job("ci").Succeeds()
	then("MERGEABLE")
	checkQueueStates(t, w, want)
}

// reporting is a job that may make check runs, which the test has it do (reports).
func reporting() prdomain.PlannedJob {
	return prdomain.PlannedJob{Key: "report", Permissions: map[string]string{"checks": "write"}}
}

// reports has the job of a run take its token, make the check "ci" with it, and end.
func reports(run *story.WorkflowRunRef, repo, sha, token string, c prdomain.CheckConclusion) {
	run.Job("report").Starts().Token(token).Does(prdomain.CheckRunCreated{Repo: repo, HeadSHA: sha, Name: "ci", Conclusion: c}).Succeeds()
}

// TestTokenCheckGate: the check run that a job makes with its token is read as the jobs of its
// run are, by the domain and the projection alike: of the newest run of its workflow, and not
// once its job is run again.
func TestTokenCheckGate(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "ci"})
	sha := api.RefSHA("feature")
	run := func(event string) *story.WorkflowRunRef {
		return api.Workflow(ciFile, "CI").By("bob").PlansJobs(reporting(), prdomain.PlannedJob{Key: "other"}).Run(sha, event)
	}
	var older, newer *story.WorkflowRunRef
	does := func(what func()) func(*story.World) { return func(*story.World) { what() } }
	checkGateSteps(t, w, []gateStep{
		{"a dispatched run's", does(func() {
			r := run("workflow_dispatch")
			reports(r, "acme/api", sha, "t1", prdomain.ConclusionSuccess)
			r.Job("other").Succeeds()
		}), prproj.MergeStateBlocked},
		{"a push's", does(func() {
			older = run("push")
			reports(older, "acme/api", sha, "t2", prdomain.ConclusionSuccess)
			older.Job("other").Succeeds()
		}), prproj.MergeStateClean},
		{"a newer run", does(func() { newer = run("pull_request") }), prproj.MergeStateBlocked},
		{"whose own fails", does(func() {
			reports(newer, "acme/api", sha, "t3", prdomain.ConclusionFailure)
			newer.Job("other").Succeeds()
		}), prproj.MergeStateBlocked},
		{"its job is run again", does(func() { newer.RerunJob("bob", "report") }), prproj.MergeStateBlocked},
		{"and makes it anew", does(func() { reports(newer, "acme/api", sha, "t4", prdomain.ConclusionSuccess) }), prproj.MergeStateClean},
		{"another job is run again", does(func() { newer.RerunJob("bob", "other").Job("other").Succeeds() }), prproj.MergeStateClean},
		{"all are", does(func() { newer.Rerun("bob"); newer.Job("other").Succeeds() }), prproj.MergeStateBlocked},
		{"the newer is deleted", does(func() { newer.Job("report").Succeeds(); newer.Delete("alice") }), prproj.MergeStateClean},
		{"and the older", does(func() { older.Delete("alice") }), prproj.MergeStateBlocked},
	})
}

// TestTokenCheckInQueue: the same of a merge queue's group.
func TestTokenCheckInQueue(t *testing.T) {
	t.Parallel()
	w, r := queueWorld()
	r.By("alice").Ruleset("queue", queueRuleset(gitmodel.Squash, 2))
	r.Queue("main").Enqueue(1)
	group := domainQueue(t, w)[0].Group
	ci := w.Repo(queueRepo).By("bob").Workflow(ciFile, "CI").PlansJobs(reporting()).On(prdomain.QueueBranch("main", 1, group.Parent))
	want := map[int]string{}
	then := func(state string) { want[len(mustEvents(t, w))] = "#1 on main " + state }
	reports(ci.RunTitled(group.Commit, "workflow_dispatch", "By hand"), queueRepo, group.Commit, "t1", prdomain.ConclusionSuccess)
	then("AWAITING_CHECKS")
	reports(ci.RunTitled(group.Commit, "merge_group", "Merge #1"), queueRepo, group.Commit, "t2", prdomain.ConclusionSuccess)
	then("MERGEABLE")
	newer := ci.RunTitled(group.Commit, "merge_group", "Merge #1")
	then("AWAITING_CHECKS")
	reports(newer, queueRepo, group.Commit, "t3", prdomain.ConclusionSuccess)
	then("MERGEABLE")
	checkQueueStates(t, w, want)
}

// checkQueueStates replays a story and compares the queue's first entry after some of its
// events, by how many there are.
func checkQueueStates(t *testing.T, w *story.World, want map[int]string) {
	t.Helper()
	tw := newTwin(t)
	moved := tw.movesQueues()
	tw.replay(mustEvents(t, w), func(i int, ev eventlog.Event) {
		moved(ev)
		if state, ok := want[i+1]; ok {
			if got := tw.checkQueue(fmt.Sprint("event ", i+1)); got != state {
				t.Errorf("after event %d (%s): %s, want %s", i+1, ev.Type(), got, state)
			}
		}
	})
}

// TestRerunInQueue: a merge queue's group whose check a run passed waits for it again once
// that is run again, and is ready when it passes.
func TestRerunInQueue(t *testing.T) {
	t.Parallel()
	w, r := queueWorld()
	r.By("alice").Ruleset("queue", queueRuleset(gitmodel.Squash, 2))
	r.Queue("main").Enqueue(1)
	group := w.Repo(queueRepo).By("bob")
	entry := domainQueue(t, w)[0]
	run := group.Workflow(ciFile, "CI").Plans("ci").On(prdomain.QueueBranch("main", 1, entry.Group.Parent)).RunTitled(entry.Group.Commit, "merge_group", "Merge #1")
	run.Job("ci").Succeeds()
	want := map[int]string{len(mustEvents(t, w)): "#1 on main MERGEABLE"}
	run.Rerun("alice")
	want[len(mustEvents(t, w))-1], want[len(mustEvents(t, w))] = "#1 on main AWAITING_CHECKS", "#1 on main AWAITING_CHECKS"
	run.Job("ci").Succeeds()
	want[len(mustEvents(t, w))] = "#1 on main MERGEABLE"
	checkQueueStates(t, w, want)
}

// TestRerunRead: a run and its jobs in each of its attempts. A copied job keeps its times,
// runner, steps and annotations, one no runner took starts as it is copied, and an attempt
// that is past reads as it did.
func TestRerunRead(t *testing.T) { //nolint:gocognit,funlen // one run, read three times
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	run := api.Workflow(ciFile, "CI").By("bob").PlansJobs(
		prdomain.PlannedJob{Key: "lint"}, prdomain.PlannedJob{Key: "docs", When: prdomain.WhenNever}, prdomain.PlannedJob{Key: "build"},
	).Run(api.RefSHA("feature"), "push")
	lint := run.Job("lint").Steps("Set up job", "Lint")
	w.Wait(time.Minute)
	lint.Starts()
	note := story.Annotation("f.txt", 1, 1, prdomain.AnnotationWarning, "long")
	w.Do(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: lint.ID(), Output: &prdomain.CheckOutput{Summary: new("s"), Annotations: []prdomain.CheckAnnotation{note, note}}})
	w.Wait(time.Minute)
	lint.Succeeds()
	run.Job("build").Starts().Fails()
	w.Wait(time.Minute)
	run.RerunFailed("alice")
	w.Wait(time.Minute)
	run.Job("build").Starts()

	tw := newTwin(t)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	ctx, id := t.Context(), int64(0)
	jobs := func(f prproj.JobFilter) []prproj.Job {
		t.Helper()
		list, err := r.WorkflowRunJobs(ctx, "bob", id, run.ID(), f, projection.PageArgs{Size: 100})
		if err != nil {
			t.Fatal(err)
		}
		return list.Items
	}
	var was prproj.CheckSuite
	var before []prproj.Job
	tw.replay(mustEvents(t, w), func(_ int, ev eventlog.Event) {
		if p, ok := ev.Payload.(prdomain.CheckRunUpdated); ok && p.Conclusion == prdomain.ConclusionFailure {
			id = repoID(t, tw, "acme/api")
			was, before = mustSuite(t, r, "bob", id, run.SuiteID()), jobs(prproj.JobFilter{})
		}
	})
	now := mustSuite(t, r, "bob", id, run.SuiteID())
	first, err := r.WorkflowRunAttempt(ctx, "bob", id, run.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	show := func(s prproj.CheckSuite) string {
		x := s.WorkflowRun
		return fmt.Sprint(s.Status, " ", s.Conclusion, " made ", s.CreatedAt, " changed ", s.UpdatedAt, " attempt ", x.RunAttempt, " started ", x.StartedAt, " by ", x.TriggeringActorID, " of ", s.TriggerActorID)
	}
	if show(first) != show(was) || first.Conclusion != prdomain.ConclusionFailure {
		t.Errorf("the first attempt read\n%s, and reads\n%s", show(was), show(first))
	}
	if now.Status != prdomain.CheckInProgress || now.WorkflowRun.RunAttempt != 2 || !now.CreatedAt.Equal(was.CreatedAt) || !now.WorkflowRun.StartedAt.After(was.UpdatedAt) ||
		now.WorkflowRun.TriggeringActorID == was.WorkflowRun.TriggeringActorID || now.TriggerActorID != was.TriggerActorID || now.LatestRunsCount != 3 {
		t.Errorf("the second attempt: %s, %d jobs", show(now), now.LatestRunsCount)
	}
	for _, n := range []int{-1, 0, 3} {
		if _, err := r.WorkflowRunAttempt(ctx, "bob", id, run.ID(), n); err == nil {
			t.Errorf("there is an attempt %d", n)
		}
	}

	text := func(list []prproj.Job) []string {
		out := make([]string, len(list))
		for i, j := range list {
			at := func(t *time.Time) string {
				if t == nil {
					return "-"
				}
				return t.Format(time.TimeOnly)
			}
			runner := "nobody"
			if j.Runner != nil {
				runner = j.Runner.Name
			}
			notes, err := r.CheckRunAnnotations(ctx, "bob", id, j.ID)
			if err != nil {
				t.Fatal(err)
			}
			out[i] = fmt.Sprintf("%d %s %s%s %s %s to %s on %s, %d steps, %d notes", j.Attempt, j.Name, j.Status, j.Conclusion, at(&j.CreatedAt), at(j.StartedAt), at(j.CompletedAt), runner, len(j.Steps), len(notes))
		}
		return out
	}
	one, two, all := jobs(prproj.JobFilter{Attempt: 1}), jobs(prproj.JobFilter{}), jobs(prproj.JobFilter{All: true})
	if !slices.Equal(text(one), text(before)) || !slices.Equal(text(all), slices.Concat(text(one), text(two))) || !slices.Equal(text(two), text(jobs(prproj.JobFilter{Attempt: 2}))) {
		t.Errorf("the first attempt's jobs were %q, and are %q; the second's are %q, and all %q", text(before), text(one), text(two), text(all))
	}
	again := now.WorkflowRun.StartedAt
	for _, c := range []struct {
		name            string
		started, ended  *time.Time
		steps, notes    int
		copied, ownedBy bool
	}{
		{"lint", one[0].StartedAt, one[0].CompletedAt, 2, 2, true, true},
		{"docs", &again, one[1].CompletedAt, 0, 0, true, false},
		{"build", two[2].StartedAt, nil, 0, 0, false, true},
	} {
		i := slices.IndexFunc(two, func(j prproj.Job) bool { return j.Name == c.name })
		j := two[i]
		notes, _ := r.CheckRunAnnotations(ctx, "bob", id, j.ID)
		if !j.CreatedAt.Equal(again) || !j.StartedAt.Equal(*c.started) || (j.CompletedAt == nil) != (c.ended == nil) || c.ended != nil && !j.CompletedAt.Equal(*c.ended) ||
			j.Copied != c.copied || len(j.Steps) != c.steps || len(notes) != c.notes || (j.Runner != nil) != c.ownedBy || j.ID == one[i].ID {
			t.Errorf("%s in the second attempt: %s", c.name, text(two)[i])
		}
	}
	for table, want := range map[string]string{"workflow_runs": "1", "workflow_attempts": "2", "check_runs": "6"} {
		if got := tw.strings(`SELECT count(*) FROM ` + table); got[0] != want {
			t.Errorf("%s has %s rows", table, got[0])
		}
	}
}

// TestRerunsAgree plays random runs, with random reports, cancels and re-runs, and has the
// projection, the webhooks' rules and the domain read the same after every event: the run's
// state, and the jobs of its latest attempt.
func TestRerunsAgree(t *testing.T) {
	t.Parallel()
	for seed := range uint64(12) {
		w := gateStory()
		api, r := w.Repo("acme/api"), rng.New(seed)
		jobs := []prdomain.PlannedJob{
			{Key: "a"}, {Key: "b", ContinueOnError: r.IntN(2) == 0},
			{Key: "m", Name: "m 1", MatrixName: "m", Needs: []string{"a"}}, {Key: "m", Name: "m 2", MatrixName: "m", Needs: []string{"a"}},
			{Key: "c", Needs: []string{"m"}, When: []prdomain.JobWhen{"", prdomain.WhenAlways, prdomain.WhenFailure}[r.IntN(3)]}, {Key: "d", Needs: []string{"b"}},
			{Key: "e", Needs: []string{"m", "b"}, If: []string{"!failure() && !cancelled()", "always() && needs.m.result != 'success'", "cancelled()"}[r.IntN(3)]},
		}
		// An older run whose job passed, which a gate must not take for the newest's.
		api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "d"})
		api.Workflow(ciFile, "CI").By("bob").Plans("d").Run(api.RefSHA("feature"), "push").Job("d").Succeeds()
		run := api.Workflow(ciFile, "CI").By("bob").PlansJobs(jobs...).Run(api.RefSHA("feature"), "push")
		for range 30 {
			info := randomStep(t, w, run, jobs, r)
			if info.Attempt > 5 {
				break
			}
		}
		events := mustEvents(t, w)
		tw := newTwin(t)
		reads := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
		tw.replay(events, func(_ int, ev eventlog.Event) {
			info, ok := tw.pr.CheckSuites("acme/api")[run.SuiteID()]
			if !ok {
				return
			}
			repo := repoID(t, tw, "acme/api")
			suite := mustSuite(t, reads, "bob", repo, run.SuiteID())
			status, conclusion := info.Plan.State(info.Jobs, info.Stop, info.Waits)
			state, err := reads.WorkflowRunState(t.Context(), run.SuiteID())
			if err != nil || suite.Status != status || suite.Conclusion != conclusion || state.Status != status || suite.WorkflowRun.RunAttempt != info.Attempt {
				t.Errorf("seed %d, event %d (%s): the domain has attempt %d %s %q, the API %d %s %q, webhooks %s (%v)", seed, ev.Seq, ev.Type(),
					info.Attempt, status, conclusion, suite.WorkflowRun.RunAttempt, suite.Status, suite.Conclusion, state.Status, err)
			}
			list, err := reads.WorkflowRunJobs(t.Context(), "bob", repo, run.ID(), prproj.JobFilter{}, projection.PageArgs{Size: 100})
			if err != nil {
				t.Fatal(err)
			}
			started := false
			for _, j := range list.Items {
				started = started || j.Runner != nil && !j.Copied && j.Attempt == info.Attempt
			}
			if len(list.Items) != len(info.Jobs) || started != state.Started {
				t.Errorf("seed %d, event %d (%s): the API lists %d jobs, the domain has %d; started is %v", seed, ev.Seq, ev.Type(), len(list.Items), len(info.Jobs), state.Started)
			}
		})
		if seed < 3 {
			prtest.CheckDomainAgreement(t, events, []string{"acme/api"})
		}
	}
}

// TestConditionsKept: a plan's if: and a job's outputs are kept as told, a copied job has its
// job's, and the projection has the state the domain does when jobs of a matrix are run again
// and skipped beside one that is copied.
func TestConditionsKept(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	run := api.Workflow(ciFile, "CI").By("bob").PlansJobs(
		prdomain.PlannedJob{Key: "a"}, prdomain.PlannedJob{Key: "b"},
		prdomain.PlannedJob{Key: "m", Name: "m 1", MatrixName: "m", Needs: []string{"a"}, If: "cancelled() && !needs.a.outputs.x"},
		prdomain.PlannedJob{Key: "m", Name: "m 2", MatrixName: "m", Needs: []string{"a"}, If: "cancelled() && !needs.a.outputs.x"},
		prdomain.PlannedJob{Key: "m", Name: "m 3", MatrixName: "m", Needs: []string{"a"}, If: "cancelled() && !needs.a.outputs.x"},
	).Run(api.RefSHA("feature"), "push")
	run.Job("b").Outputs(map[string]string{"y": "1", "x": ""}).Succeeds()
	starts := run.Job("a").Starts()
	run.Cancel("alice")
	starts.Outputs(nil).Succeeds()
	run.Job("m 3").Succeeds()
	run.Job("m 1").Completes(prdomain.ConclusionCancelled)
	run.Job("m 2").Fails()
	run.RerunFailed("alice")

	events := mustEvents(t, w)
	tw := newTwin(t)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	tw.replay(events, func(_ int, ev eventlog.Event) {
		info, ok := tw.pr.CheckSuites("acme/api")[run.SuiteID()]
		if !ok {
			return
		}
		suite := mustSuite(t, r, "bob", repoID(t, tw, "acme/api"), run.SuiteID())
		if status, conclusion := info.Plan.State(info.Jobs, info.Stop, info.Waits); suite.Status != status || suite.Conclusion != conclusion {
			t.Errorf("event %d (%s): %s %q, and the domain has %s %q", ev.Seq, ev.Type(), suite.Status, suite.Conclusion, status, conclusion)
		}
	})
	want := []string{"a {}", `b {"x":"","y":"1"}`, "m 1 -", "m 2 -", "m 3 -", "a {}", `b {"x":"","y":"1"}`, "m 3 -", "m 1 -", "m 2 -"}
	if got := tw.strings(`SELECT name || ' ' || COALESCE(outputs, '-') FROM check_runs WHERE job IS NOT NULL ORDER BY id`); !slices.Equal(got, want) {
		t.Errorf("outputs %q, want %q", got, want)
	}
	if got := tw.strings(`SELECT runs_when || '/' || runs_if FROM workflow_plan_jobs ORDER BY pos`); !slices.Equal(got, []string{"/", "/", "/cancelled() && !needs.a.outputs.x", "/cancelled() && !needs.a.outputs.x", "/cancelled() && !needs.a.outputs.x"}) {
		t.Errorf("conditions %q", got)
	}
	if suite := mustSuite(t, r, "bob", repoID(t, tw, "acme/api"), run.SuiteID()); suite.Conclusion != prdomain.ConclusionSuccess {
		t.Errorf("the second attempt is %s %q", suite.Status, suite.Conclusion)
	}
}

// randomStep has something happen to the run: a job starts or ends, somebody cancels it, or
// runs it again.
func randomStep(t *testing.T, w *story.World, run *story.WorkflowRunRef, jobs []prdomain.PlannedJob, r *rng.Source) prdomain.CheckSuiteInfo {
	t.Helper()
	tw := newTwin(t)
	tw.replay(mustEvents(t, w), nil)
	info := tw.pr.CheckSuites("acme/api")[run.SuiteID()]
	status, conclusion := info.Plan.State(info.Jobs, info.Stop, info.Waits)
	if status == prdomain.CheckCompleted {
		if conclusion != prdomain.ConclusionSuccess && r.IntN(2) == 0 {
			run.RerunFailed("alice")
		} else {
			run.Rerun("bob")
		}
		return info
	}
	if info.Stop == prdomain.StopNone && r.IntN(12) == 0 {
		run.ForceCancel("alice")
		return info
	}
	at := r.IntN(len(jobs))
	for i := range jobs {
		place := (at + i) % len(jobs)
		if j, ok := info.Jobs[place+1]; !ok || j.Status == prdomain.CheckCompleted {
			continue
		}
		job := run.Job(jobs[place].Name)
		if jobs[place].Name == "" {
			job = run.Job(jobs[place].Key)
		}
		up := prdomain.CheckRunUpdated{Repo: "acme/api", Run: job.ID(), Conclusion: []prdomain.CheckConclusion{prdomain.ConclusionSuccess, prdomain.ConclusionSuccess, prdomain.ConclusionFailure}[r.IntN(3)]}
		if info.Jobs[place+1].Status == prdomain.CheckQueued {
			up.Status, up.Conclusion, up.Runner = prdomain.CheckInProgress, "", &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}
		}
		w.Do(orgdomain.ActionsBot, up)
		return info
	}
	return info
}
