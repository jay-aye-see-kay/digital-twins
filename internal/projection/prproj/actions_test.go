package prproj_test

import (
	"fmt"
	"slices"
	"strings"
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
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestWorkflowRunStates walks a run of build, ship (which needs it) and docs, on
// the head of a pull request whose base requires ship, event by event: its suite,
// the rollup and the merge gate tell one story, and the domain has the same
// state. In particular the run isn't over between two jobs, when none is queued or
// running.
func TestWorkflowRunStates(t *testing.T) { //nolint:funlen // one run, event by event
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "ship"})
	ci := api.Workflow(".github/workflows/ci.yml", "CI").By("bob").PlansJobs(
		prdomain.PlannedJob{Key: "docs", ContinueOnError: true},
		prdomain.PlannedJob{Key: "build", Labels: []string{"self-hosted", "linux"}},
		prdomain.PlannedJob{Key: "ship", Needs: []string{"build"}},
	)
	first := len(mustEvents(t, w))
	run := ci.Run(api.RefSHA("feature"), "pull_request")
	run.Job("docs").Starts().Succeeds()
	run.Job("build").Starts().Succeeds()
	run.Job("ship").Starts().Succeeds()
	last := ci.RunTitled(api.RefSHA("feature"), "pull_request", "Again")
	last.Job("build").Fails()
	last.Job("docs").Fails()

	var got []string
	tw := newTwin(t)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	events := mustEvents(t, w)
	tw.replay(events, func(i int, ev eventlog.Event) {
		if i < first {
			return
		}
		api := repoID(t, tw, "acme/api")
		sha := events[first].Payload.(prdomain.WorkflowRunRequested).SHA //nolint:forcetypeassert // the first event of the runs
		id := run.SuiteID()
		if ev.Seq > last.SuiteID()/1000-1 {
			id = last.SuiteID()
		}
		suite := mustSuite(t, r, "bob", api, id)
		info := tw.pr.CheckSuites("acme/api")[id]
		if status, conclusion := info.Plan.State(info.Jobs, info.Stop, info.Waits); status != suite.Status || conclusion != suite.Conclusion {
			t.Errorf("event %d: the domain has %s %q, the projection %s %q", ev.Seq, status, conclusion, suite.Status, suite.Conclusion)
		}
		if state, err := r.CheckSuiteState(t.Context(), id); err != nil || state.Status != suite.Status {
			t.Errorf("event %d: webhooks read %s (%v), the API %s", ev.Seq, state.Status, err, suite.Status)
		}
		rollup, err := r.Rollup(t.Context(), "bob", api, sha)
		if err != nil {
			t.Fatal(err)
		}
		state := "none"
		if !rollup.Empty() {
			s, err := rollup.State()
			if err != nil {
				t.Fatal(err)
			}
			state = string(s)
		}
		p, err := r.Pull(t.Context(), "bob", "acme/api", 1)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s", suite.Status, suite.Conclusion))+", rollup "+state+", "+p.MergeState())
	})
	blocked := ", rollup pending, " + prproj.MergeStateBlocked
	want := []string{
		"queued, rollup none, " + prproj.MergeStateBlocked, // requested
		"queued" + blocked,      // docs queued
		"queued" + blocked,      // build queued
		"queued" + blocked,      // docs starts
		"queued" + blocked,      // docs succeeds
		"in_progress" + blocked, // build starts
		"in_progress, rollup success, " + prproj.MergeStateBlocked, // build succeeds: nothing is running, and ship hasn't been made
		"queued" + blocked,      // ship queued
		"in_progress" + blocked, // ship starts
		"completed success, rollup success, " + prproj.MergeStateClean,    // ship succeeds
		"queued, rollup success, " + prproj.MergeStateBlocked,             // requested again: the last run's ship counts no more
		"queued, rollup pending, " + prproj.MergeStateBlocked,             // docs queued
		"queued, rollup pending, " + prproj.MergeStateBlocked,             // build queued
		"queued, rollup failure, " + prproj.MergeStateBlocked,             // build fails
		"queued, rollup failure, " + prproj.MergeStateUnstable,            // ship skipped
		"completed failure, rollup failure, " + prproj.MergeStateUnstable, // docs fails, which it may
	}
	if !slices.Equal(got, want) {
		t.Errorf("states\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	prtest.CheckDomainAgreement(t, events, []string{"acme/api"})
}

// TestCancelledRunStates: a run cancelled twice over reads the same in the domain, over
// the APIs and to the webhooks' rules after every event, and its steps end with it.
func TestCancelledRunStates(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	run := api.Workflow(".github/workflows/ci.yml", "CI").By("bob").PlansJobs(
		prdomain.PlannedJob{Key: "build"}, prdomain.PlannedJob{Key: "lint"}, prdomain.PlannedJob{Key: "report", Needs: []string{"build"}, When: prdomain.WhenAlways},
	).Run(api.RefSHA("feature"), "push")
	build := run.Job("build").Steps("compile", "check", "tidy").Starts()
	run.Cancel("bob")
	w.Wait(prdomain.CancelTimeout + time.Second)
	w.User("late") // a story's time comes with its next event
	run.Job("report").Starts()
	run.ForceCancel("bob")

	tw := newTwin(t)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	var got []string
	tw.replay(mustEvents(t, w), func(_ int, ev eventlog.Event) {
		info, ok := tw.pr.CheckSuites("acme/api")[run.SuiteID()]
		if !ok || ev.Type() == orgdomain.TypeUserCreated {
			return
		}
		suite := mustSuite(t, r, "bob", repoID(t, tw, "acme/api"), run.SuiteID())
		status, conclusion := info.Plan.State(info.Jobs, info.Stop, info.Waits)
		state, err := r.CheckSuiteState(t.Context(), run.SuiteID())
		if err != nil || status != suite.Status || conclusion != suite.Conclusion || state.Status != status {
			t.Errorf("event %d: the domain has %s %q, the API %s %q, webhooks %s (%v)", ev.Seq, status, conclusion, suite.Status, suite.Conclusion, state.Status, err)
		}
		if !suite.UpdatedAt.Equal(ev.At) {
			t.Errorf("event %d at %s leaves the run updated at %s", ev.Seq, ev.At, suite.UpdatedAt)
		}
		got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s", suite.Status, suite.Conclusion)))
	})
	want := []string{
		"queued", "queued", "queued", "queued", // requested, build and lint queued, build starts
		"queued", "in_progress", // cancelled: lint ends
		"in_progress", "queued", // the deadline: build ends, report is queued
		"in_progress", "in_progress", "completed cancelled", // report starts, and is stopped by force
	}
	if !slices.Equal(got, want) {
		t.Errorf("states %q\nwant %q", got, want)
	}
	steps, err := r.CheckRunSteps(t.Context(), "bob", repoID(t, tw, "acme/api"), build.ID())
	if err != nil {
		t.Fatal(err)
	}
	ends := make([]string, 0, len(steps))
	for _, s := range steps {
		ends = append(ends, fmt.Sprint(s.Status, " ", s.Conclusion, " ", s.CompletedAt.Sub(*s.StartedAt) > 0))
	}
	if want := []string{"completed cancelled true", "completed skipped false", "completed skipped false"}; !slices.Equal(ends, want) {
		t.Errorf("steps %q, want %q", ends, want)
	}
}

// TestSkippedMatrixAsRequired: a matrix that was skipped is one check run under its
// raw name, so a branch that requires one of its jobs waits for it for good, and one
// that requires the raw name doesn't; the run is over, as the projection and the
// domain both read it.
func TestSkippedMatrixAsRequired(t *testing.T) {
	t.Parallel()
	const raw = "test (${{ matrix.os }})"
	for required, want := range map[string]string{"test (linux)": prproj.MergeStateBlocked, raw: prproj.MergeStateUnstable} {
		w := gateStory()
		api := w.Repo("acme/api")
		api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: required})
		run := api.Workflow(".github/workflows/ci.yml", "CI").By("bob").PlansJobs(
			prdomain.PlannedJob{Key: "build", ContinueOnError: true},
			prdomain.PlannedJob{Key: "test", Name: "test (linux)", MatrixName: raw, Needs: []string{"build"}},
			prdomain.PlannedJob{Key: "test", Name: "test (mac)", MatrixName: raw, Needs: []string{"build"}},
		).Run(api.RefSHA("feature"), "pull_request")
		run.Job("build").Completes(prdomain.ConclusionCancelled)
		events := mustEvents(t, w)
		tw := newTwin(t)
		r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
		tw.replay(events, nil)
		id := repoID(t, tw, "acme/api")
		if s := mustSuite(t, r, "bob", id, run.SuiteID()); s.Status != prdomain.CheckCompleted || s.Conclusion != prdomain.ConclusionCancelled || s.LatestRunsCount != 2 {
			t.Errorf("the run's suite: %+v", s)
		}
		if state, err := r.CheckSuiteState(t.Context(), run.SuiteID()); err != nil || state.Status != prdomain.CheckCompleted {
			t.Errorf("the suite as webhooks read it: %+v, %v", state, err)
		}
		p, err := r.Pull(t.Context(), "bob", "acme/api", 1)
		if err != nil {
			t.Fatal(err)
		}
		// Unstable: the build that failed isn't required.
		if p.MergeState() != want {
			t.Errorf("%s required: %s, want %s", required, p.MergeState(), want)
		}
		prtest.CheckDomainAgreement(t, events, []string{"acme/api"})
	}
}

// TestWorkflowJobRead: a run's number, plan, branch and who triggered it; a job's
// labels from the plan, its runner and start from the report that starts it, and a
// skipped job's times, all of one second.
func TestWorkflowJobRead(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	ci := api.Workflow(".github/workflows/ci.yml", "CI").By("bob").PlansJobs(
		prdomain.PlannedJob{Key: "build", Labels: []string{"self-hosted", "linux"}},
		prdomain.PlannedJob{Key: "ship", When: prdomain.WhenNever},
	)
	sha := api.RefSHA("feature")
	at := w.Now()
	run := ci.Run(sha, "push")
	build, ship := run.Job("build").ID(), run.Job("ship").ID()
	other := api.App("ci").CheckRun(sha, "build").Queues()
	w.Wait(time.Minute)
	started := w.Now()
	run.Job("build").Starts()
	w.Do("bob", prdomain.WorkflowRunRequested{
		Repo: "acme/api", Path: ".github/workflows/ci.yml", Name: "CI", Event: "push", SHA: sha, Branch: "feature", Title: "Replayed",
		RunNumber: 7, Jobs: prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}}},
	})
	next := ci.Run(sha, "push")

	tw := newTwin(t)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	id := int64(0)
	tw.replay(mustEvents(t, w), func(_ int, ev eventlog.Event) {
		if ev.Seq != build {
			return
		}
		id = repoID(t, tw, "acme/api")
		j, err := r.WorkflowJob(t.Context(), "bob", id, build)
		if err != nil || j.Runner != nil || !slices.Equal(j.Labels, []string{"self-hosted", "linux"}) {
			t.Errorf("queued: %+v, %v", j, err)
		}
		if run := jobRun(t, r, id, build); run.StartedAt == nil || !run.StartedAt.Equal(at) {
			t.Errorf("a queued job started at %v, want %s", run.StartedAt, at)
		}
	})
	j, err := r.WorkflowJob(t.Context(), "bob", id, build)
	if err != nil || j.Runner == nil || j.Runner.Name != "GitHub Actions 1" {
		t.Errorf("started: %+v, %v", j, err)
	}
	if run := jobRun(t, r, id, build); !run.StartedAt.Equal(started) || !run.CreatedAt.Equal(at) {
		t.Errorf("started at %s, made at %s, want %s and %s", run.StartedAt, run.CreatedAt, started, at)
	}
	if run := jobRun(t, r, id, ship); !run.StartedAt.Equal(at) || !run.CompletedAt.Equal(at) || !run.CreatedAt.Equal(at) || run.Conclusion != prdomain.ConclusionSkipped {
		t.Errorf("the skipped job: %+v", run)
	}
	if _, err := r.WorkflowJob(t.Context(), "bob", id, other.ID()); err == nil {
		t.Error("another App's run is a job")
	}
	suite := mustSuite(t, r, "bob", id, run.SuiteID())
	if deref(suite.HeadBranch) != "feature" || deref(suite.After) != sha || suite.WorkflowRun.RunNumber != 1 || len(suite.WorkflowRun.Plan) != 2 {
		t.Errorf("the run: %+v %+v", suite, suite.WorkflowRun)
	}
	if n := mustSuite(t, r, "bob", id, next.SuiteID()).WorkflowRun.RunNumber; n != 8 {
		t.Errorf("the run after run 7 is %d", n)
	}
}

func jobRun(t *testing.T, r *prproj.Reader, repo, id int64) prproj.CheckRun {
	t.Helper()
	run, err := r.CheckRun(t.Context(), "bob", repo, id)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func mustEvents(t *testing.T, w *story.World) []eventlog.Event {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	return events
}

// TestWorkflowRunHeadRepository: a run's branch is in its own repository, or for a
// pull request's run in the one that comes from. When pull requests of two
// repositories fit as well as each other, the twin doesn't say.
func TestWorkflowRunHeadRepository(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	w.User("dave")
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Do("dave", prdomain.PROpened{Repo: "acme/api", Title: "The same branch", Base: "main", Head: "feature", HeadRepo: "dave/api"})
	ci := api.Workflow(".github/workflows/ci.yml", "CI").By("bob").On("feature").Plans("build")
	shared := api.RefSHA("feature")
	push := ci.RunTitled(shared, "push", "x")
	either := ci.RunTitled(shared, "pull_request", "x")
	w.Repo("dave/api").Branch("feature").By("dave").Push(story.Commit("More").File("more.txt", "more\n"))
	forks := ci.RunTitled(w.Repo("dave/api").RefSHA("feature"), "pull_request", "x")
	own := ci.RunTitled(shared, "pull_request", "x")

	tw := newTwin(t)
	tw.replay(mustEvents(t, w), func(int, eventlog.Event) {})
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	id := repoID(t, tw, "acme/api")
	for _, c := range []struct {
		name string
		run  *story.WorkflowRunRef
		want string
	}{
		{"a push", push, "acme/api"}, {"a pull request, of either", either, ""}, {"the fork's", forks, "dave/api"}, {"its own", own, "acme/api"},
	} {
		suite := mustSuite(t, r, "bob", id, c.run.SuiteID())
		got := ""
		if head := suite.WorkflowRun.HeadRepository; head != nil {
			got = head.FullName()
		}
		if got != c.want {
			t.Errorf("%s: from %q, want %q", c.name, got, c.want)
		}
		pulls, err := r.WorkflowRunPulls(t.Context(), "bob", suite)
		if err != nil || (len(pulls) == 1) != (c.want == "acme/api") {
			t.Errorf("%s: %d pull requests, %v", c.name, len(pulls), err)
		}
	}
}

// TestDeletedRunUnreports: a run deleted is as one that never was for the rollup, the
// merge gate and the numbers of the runs that follow; the projection and the domain
// read the same after each step.
func TestDeletedRunUnreports(t *testing.T) {
	t.Parallel()
	w := gateStory()
	api := w.Repo("acme/api")
	ci := api.Workflow(".github/workflows/ci.yml", "CI").By("bob").Plans("ci")
	var passed, failed *story.WorkflowRunRef
	run := func() *story.WorkflowRunRef { return ci.Run(api.RefSHA("feature"), "push") }
	checkGateSteps(t, w, []gateStep{
		{"required, and no run", func(*story.World) {
			api.By("alice").RequireChecks("main", false, prdomain.RequiredCheck{Context: "ci"})
		}, prproj.MergeStateBlocked},
		{"passed", func(*story.World) { passed = run(); passed.Job("ci").Succeeds() }, prproj.MergeStateClean},
		{"failed beside it", func(*story.World) { failed = run(); failed.Job("ci").Fails() }, prproj.MergeStateBlocked},
		{"the failure deleted", func(*story.World) { failed.Delete("bob") }, prproj.MergeStateClean},
		{"both deleted", func(*story.World) { passed.Delete("alice") }, prproj.MergeStateBlocked},
	})
	third := run()
	tw := newTwin(t)
	tw.replay(mustEvents(t, w), func(int, eventlog.Event) {})
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	id := repoID(t, tw, "acme/api")
	if n := mustSuite(t, r, "bob", id, third.SuiteID()).WorkflowRun.RunNumber; n != 3 {
		t.Errorf("the run after two deleted ones is number %d", n)
	}
	runs, err := r.WorkflowRuns(t.Context(), "bob", id, prproj.WorkflowRunFilter{}, false, projection.PageArgs{Size: 10})
	if err != nil || runs.Total != 1 {
		t.Errorf("%d runs listed (%v)", runs.Total, err)
	}
	for _, table := range []string{"workflow_runs", "workflow_plan_jobs", "check_runs", "job_runners"} {
		if got := tw.strings(`SELECT count(*) FROM ` + table); got[0] != map[string]string{"job_runners": "0"}[table] && got[0] != "1" {
			t.Errorf("%s has %s rows", table, got[0])
		}
	}
}

// TestQueueLosesADeletedRun: a merge queue's group whose check a workflow run passed
// waits for it again once that run is deleted, in the domain and the projection.
func TestQueueLosesADeletedRun(t *testing.T) {
	t.Parallel()
	w, r := queueWorld()
	r.By("alice").Ruleset("queue", queueRuleset(gitmodel.Squash, 2))
	r.Queue("main").Enqueue(1)
	group := w.Repo(queueRepo).By("bob")
	entry := domainQueue(t, w)[0]
	run := group.Workflow(".github/workflows/ci.yml", "CI").Plans("ci").On(prdomain.QueueBranch("main", 1, entry.Group.Parent)).RunTitled(entry.Group.Commit, "merge_group", "Merge #1")
	run.Job("ci").Succeeds()
	before := len(mustEvents(t, w))
	run.Delete("alice")

	tw := newTwin(t)
	moved := tw.movesQueues()
	tw.replay(mustEvents(t, w), func(i int, ev eventlog.Event) {
		moved(ev)
		switch i + 1 {
		case before:
			if got := tw.checkQueue("passed"); got != "#1 on main MERGEABLE" {
				t.Errorf("passed: %s", got)
			}
		case before + 1:
			if got := tw.checkQueue("deleted"); got != "#1 on main AWAITING_CHECKS" {
				t.Errorf("deleted: %s", got)
			}
		}
	})
}

// domainQueue is main's queue as the domain has it at the end of a story.
func domainQueue(t *testing.T, w *story.World) []prdomain.QueuedInfo {
	t.Helper()
	tw := newTwin(t)
	tw.replay(mustEvents(t, w), func(int, eventlog.Event) {})
	return tw.pr.MergeQueue(queueRepo, "main")
}

// TestWorkflowFilesAreMany: a push may bring more workflow files than an event has
// children for. Each is a workflow with an ID of its own, those that come after have
// higher ones, and what is in a file is nobody's business in the tick: a text that is no
// YAML is a workflow file too.
func TestWorkflowFilesAreMany(t *testing.T) {
	t.Parallel()
	const many = 2500
	w := gateStory()
	api := w.Repo("acme/api")
	commit := story.Commit("Many").File(".github/workflows/bytes.yml", "\x00\t: [")
	for i := range many {
		commit = commit.File(fmt.Sprintf(".github/workflows/w%04d.yml", i), fmt.Sprintf("name: W%d\n", i))
	}
	api.Branch("main").By("alice").Push(commit)
	api.Workflow(".github/workflows/elsewhere.yml", "Elsewhere").By("bob").On("main").Plans("a").Run(api.RefSHA("main"), "push")
	api.Branch("main").By("alice").Push(story.Commit("One more").File(".github/workflows/a.yml", "on: push\n"))

	tw := newTwin(t)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	tw.replay(mustEvents(t, w), func(int, eventlog.Event) {})
	list, err := r.Workflows(t.Context(), prproj.Viewer("bob"), repoID(t, tw, "acme/api"))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != many+3 {
		t.Fatalf("%d workflows", len(list))
	}
	for i, x := range list {
		if i > 0 && x.ID <= list[i-1].ID {
			t.Fatalf("workflow %d after %d", x.ID, list[i-1].ID)
		}
	}
	if a, b := list[many+1].Path, list[many+2].Path; a != ".github/workflows/elsewhere.yml" || b != ".github/workflows/a.yml" {
		t.Errorf("the last are %s and %s", a, b)
	}
	if name, err := r.WorkflowName(t.Context(), list[0]); err != nil || name != list[0].Path {
		t.Errorf("a file of bytes is called %q, %v", name, err)
	}
}
