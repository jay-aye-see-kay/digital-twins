package prdomain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// GitHub Actions (cards 146 and 296): a workflow run is requested by who
// triggered it, with its plan; the twin makes its jobs, and Actions' bot, which
// every world has, reports on them.

const ciPath = ".github/workflows/ci.yml"

func planned(keys ...string) prdomain.Plan {
	out := make(prdomain.Plan, len(keys))
	for i, k := range keys {
		out[i] = prdomain.PlannedJob{Key: k, Name: k, Labels: []string{"ubuntu-latest"}}
	}
	return out
}

func actionsRun(sha string, number int) prdomain.WorkflowRunRequested {
	return prdomain.WorkflowRunRequested{
		Repo: "acme/api", Path: ciPath, Name: "CI", Event: "push", SHA: sha, Branch: "main", Title: "Initial commit",
		RunNumber: number, Jobs: planned("build"),
	}
}

func TestWorkflowRunRequested(t *testing.T) { //nolint:funlen // one table
	t.Parallel()

	type edit = func(x *suiteWorld, p *prdomain.WorkflowRunRequested)
	plan := func(jobs ...prdomain.PlannedJob) edit {
		return func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Jobs = jobs }
	}
	on := []string{"ubuntu-latest"}
	cases := []struct {
		name  string
		actor string
		edit  edit
		err   error
	}{
		{"by who pushed", "alice", nil, nil},
		{"by a reader", "carol", nil, nil},
		{"by an App", "ci[bot]", nil, nil},
		{"by who can't see the repository", "mallory", nil, eventlog.ErrReference},
		{"by Actions itself", orgdomain.ActionsBot, nil, prdomain.ErrCheckUnmodelled},
		{"a second on the commit", "alice", func(x *suiteWorld, p *prdomain.WorkflowRunRequested) {
			x.w.Do("alice", actionsRun(x.sha, 0))
			p.RunNumber = 2
		}, nil},
		{"a repeated run number", "alice", func(x *suiteWorld, _ *prdomain.WorkflowRunRequested) {
			x.w.Do("alice", actionsRun(x.sha, 1))
		}, eventlog.ErrInvalid},
		{"a run number below the last", "alice", func(x *suiteWorld, p *prdomain.WorkflowRunRequested) {
			x.w.Do("alice", actionsRun(x.sha, 5))
			p.RunNumber = 4
		}, eventlog.ErrInvalid},
		{"a skipped run number", "alice", func(x *suiteWorld, p *prdomain.WorkflowRunRequested) {
			x.w.Do("alice", actionsRun(x.sha, 1))
			p.RunNumber = 7
		}, nil},
		{"a negative run number", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.RunNumber = -1 }, eventlog.ErrInvalid},
		{"a renamed workflow", "alice", func(x *suiteWorld, p *prdomain.WorkflowRunRequested) {
			x.w.Do("alice", actionsRun(x.sha, 1))
			p.RunNumber, p.Name = 2, "Build"
		}, nil},
		{"no name", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Name = "" }, eventlog.ErrInvalid},
		{"a path outside .github/workflows", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Path = ".github/ci.yml" }, eventlog.ErrInvalid},
		{"no title", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Title = "" }, eventlog.ErrInvalid},
		{"a malformed event", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Event = "Push" }, eventlog.ErrInvalid},
		{"an archived repository", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Repo = "acme/old" }, eventlog.ErrNotAllowed},
		{"an unknown commit", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.SHA = "main" }, eventlog.ErrReference},
		{"an unknown branch", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Branch = "gone" }, eventlog.ErrReference},
		{"no branch", "alice", func(_ *suiteWorld, p *prdomain.WorkflowRunRequested) { p.Branch = "" }, eventlog.ErrReference},
		{"a tag", "alice", func(x *suiteWorld, p *prdomain.WorkflowRunRequested) {
			x.w.Do("alice", prdomain.RefCreated{Repo: "acme/api", Ref: "refs/tags/v1", SHA: x.sha})
			p.Branch = "v1"
		}, nil},
		{"no jobs", "alice", plan(), prdomain.ErrCheckUnmodelled},
		{"two jobs of one name", "alice", plan(prdomain.PlannedJob{Key: "a", Name: "x", Labels: on}, prdomain.PlannedJob{Key: "b", Name: "x", Labels: on}), prdomain.ErrCheckUnmodelled},
		{"a malformed key", "alice", plan(prdomain.PlannedJob{Key: "1a", Name: "x", Labels: on}), eventlog.ErrInvalid},
		{"a job without a name", "alice", plan(prdomain.PlannedJob{Key: "a", Labels: on}), eventlog.ErrInvalid},
		{"an empty label", "alice", plan(prdomain.PlannedJob{Key: "a", Name: "a", Labels: []string{""}}), eventlog.ErrInvalid},
		{"an unknown condition", "alice", plan(prdomain.PlannedJob{Key: "a", Name: "a", Labels: on, When: "sometimes"}), eventlog.ErrInvalid},
		{"a need that isn't there", "alice", plan(prdomain.PlannedJob{Key: "a", Name: "a", Labels: on, Needs: []string{"b"}}), eventlog.ErrInvalid},
		{"jobs that need each other", "alice", plan(
			prdomain.PlannedJob{Key: "a", Name: "a", Labels: on, Needs: []string{"b"}},
			prdomain.PlannedJob{Key: "b", Name: "b", Labels: on, Needs: []string{"a"}},
		), eventlog.ErrInvalid},
		{"a matrix that needs different things", "alice", plan(
			prdomain.PlannedJob{Key: "a", Name: "a", Labels: on},
			prdomain.PlannedJob{Key: "m", Name: "m (1)", Labels: on, Needs: []string{"a"}},
			prdomain.PlannedJob{Key: "m", Name: "m (2)", Labels: on},
		), eventlog.ErrInvalid},
		{"a matrix that can be skipped, without its name", "alice", plan(
			prdomain.PlannedJob{Key: "a", Name: "a", Labels: on},
			prdomain.PlannedJob{Key: "m", Name: "m (1)", Labels: on, Needs: []string{"a"}},
			prdomain.PlannedJob{Key: "m", Name: "m (2)", Labels: on, Needs: []string{"a"}},
		), nil},
		{"a matrix of two names", "alice", plan(
			prdomain.PlannedJob{Key: "m", Name: "m (1)", Labels: on, MatrixName: "m (${{ matrix.x }})"},
			prdomain.PlannedJob{Key: "m", Name: "m (2)", Labels: on},
		), eventlog.ErrInvalid},
		{"a job named as another's matrix", "alice", plan(
			prdomain.PlannedJob{Key: "m", Name: "m (1)", Labels: on, MatrixName: "m"},
			prdomain.PlannedJob{Key: "n", Name: "m", Labels: on},
		), prdomain.ErrCheckUnmodelled},
		{"needs later in the file", "alice", plan(
			prdomain.PlannedJob{Key: "b", Name: "b", Labels: on, Needs: []string{"a"}},
			prdomain.PlannedJob{Key: "a", Name: "a", Labels: on},
		), nil},
	}
	for _, c := range cases {
		x := newSuiteWorld()
		p := actionsRun(x.sha, 1)
		if c.edit != nil {
			c.edit(x, &p)
		}
		x.w.Check(t)
		x.w.Do(c.actor, p)
		wantErr(t, c.name, x.w.Err(), c.err)
	}
}

// No other way makes a suite of Actions', and nobody but the twin makes a run's
// jobs.
func TestActionsMakesItsOwn(t *testing.T) {
	t.Parallel()

	made := func(x *suiteWorld, suite int64, name string) prdomain.CheckRunCreated {
		return prdomain.CheckRunCreated{
			Repo: "acme/api", HeadSHA: x.sha, Name: name, Status: prdomain.CheckQueued,
			CheckSuite: suite, Job: 1 + strings.Index("bs", name[:1]),
		}
	}
	cases := []struct {
		name  string
		actor string
		event func(x *suiteWorld, suite int64) eventlog.Payload
		err   error
	}{
		{"a suite", orgdomain.ActionsBot, func(x *suiteWorld, _ int64) eventlog.Payload {
			return prdomain.CheckSuiteCreated{Repo: "acme/api", HeadSHA: x.sha}
		}, eventlog.ErrInvalid},
		{"no suite", orgdomain.ActionsBot, func(x *suiteWorld, _ int64) eventlog.Payload { return made(x, 0, "build") }, eventlog.ErrReference},
		{"a job outside the plan", orgdomain.ActionsBot, func(x *suiteWorld, s int64) eventlog.Payload { return made(x, s, "lint") }, eventlog.ErrInvalid},
		{"a job there is", orgdomain.ActionsBot, func(x *suiteWorld, s int64) eventlog.Payload { return made(x, s, "build") }, eventlog.ErrInvalid},
		{"a job whose needs aren't over", orgdomain.ActionsBot, func(x *suiteWorld, s int64) eventlog.Payload { return made(x, s, "ship") }, eventlog.ErrInvalid},
		{"another App naming the suite", "ci[bot]", func(x *suiteWorld, s int64) eventlog.Payload { return made(x, s, "build") }, eventlog.ErrInvalid},
	}
	for _, c := range cases {
		x := newSuiteWorld()
		run := actionsRun(x.sha, 0)
		run.Jobs = planned("build", "ship")
		run.Jobs[1].Needs = []string{"build"}
		x.w.Do("alice", run)
		x.w.Check(t)
		x.w.Do(c.actor, c.event(x, ids.Child(lastSeq(t, x.w, prdomain.TypeWorkflowRunRequested), 1)))
		wantErr(t, c.name, x.w.Err(), c.err)
	}
}

// What a runner may say of a job, and once.
func TestActionsJobReport(t *testing.T) { //nolint:funlen // one table
	t.Parallel()

	at := t0().Add(time.Hour)
	later := at.Add(time.Minute)
	runner := &prdomain.JobRunner{ID: 1, Name: "r1", GroupName: "g"}
	step := func(edit func(*prdomain.CheckStep)) []prdomain.CheckStep {
		s := prdomain.CheckStep{Name: "Set up job", Number: 1, Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess, StartedAt: &at, CompletedAt: &later}
		edit(&s)
		return []prdomain.CheckStep{s}
	}
	type up = prdomain.CheckRunUpdated
	name := "other"
	done := up{Conclusion: prdomain.ConclusionSuccess, Runner: runner}
	start := up{Status: prdomain.CheckInProgress, Runner: runner}
	cases := []struct {
		name   string
		before []up
		report up
		err    error
	}{
		{"starts", nil, start, nil},
		{"ends at once", nil, done, nil},
		{"ends", []up{start}, up{Conclusion: prdomain.ConclusionTimedOut}, nil},
		{"steps", []up{start}, up{Steps: step(func(*prdomain.CheckStep) {})}, nil},
		{"cancelled with no runner", nil, up{Conclusion: prdomain.ConclusionCancelled}, nil},
		{"steps before it starts", nil, up{Steps: step(func(*prdomain.CheckStep) {})}, eventlog.ErrInvalid},
		{"a start that isn't one", nil, up{StartedAt: &at}, eventlog.ErrInvalid},
		{"starts on no runner", nil, up{Status: prdomain.CheckInProgress}, eventlog.ErrInvalid},
		{"ends on no runner", nil, up{Conclusion: prdomain.ConclusionFailure}, eventlog.ErrInvalid},
		{"a runner without a group", nil, up{Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 1, Name: "r1"}}, eventlog.ErrInvalid},
		{"a second runner", []up{start}, start, eventlog.ErrInvalid},
		{"queued again", []up{start}, up{Status: prdomain.CheckQueued}, prdomain.ErrCheckUnmodelled},
		{"a second end", []up{done}, up{Conclusion: prdomain.ConclusionFailure}, prdomain.ErrCheckUnmodelled},
		{"renamed", []up{start}, up{Name: &name}, prdomain.ErrCheckUnmodelled},
		{"skipped", nil, up{Conclusion: prdomain.ConclusionSkipped}, eventlog.ErrInvalid},
		{"neutral", []up{start}, up{Conclusion: prdomain.ConclusionNeutral}, prdomain.ErrCheckUnmodelled},
		{"action required", []up{start}, up{Conclusion: prdomain.ConclusionActionRequired}, prdomain.ErrCheckUnmodelled},
		{"waiting", nil, up{Status: prdomain.CheckWaiting}, eventlog.ErrInvalid},
		{"steps out of order", []up{start}, up{Steps: step(func(s *prdomain.CheckStep) { s.Number = 2 })}, eventlog.ErrInvalid},
		{"a step completed with no conclusion", []up{start}, up{Steps: step(func(s *prdomain.CheckStep) { s.Conclusion = "" })}, eventlog.ErrInvalid},
		{"a step completed before it started", []up{start}, up{Steps: step(func(s *prdomain.CheckStep) { s.StartedAt, s.CompletedAt = &later, &at })}, eventlog.ErrInvalid},
	}
	for _, c := range cases {
		x := newSuiteWorld()
		x.w.Do("alice", actionsRun(x.sha, 0))
		job := lastSeq(t, x.w, prdomain.TypeCheckRunCreated)
		for _, p := range append(c.before, c.report) {
			x.w.Check(t)
			p.Repo, p.Run = "acme/api", job
			x.w.Do(orgdomain.ActionsBot, p)
		}
		wantErr(t, c.name, x.w.Err(), c.err)
	}

	// Another App's run has neither steps nor a runner.
	for _, p := range []up{{Steps: step(func(*prdomain.CheckStep) {})}, {Runner: runner}} {
		x := newSuiteWorld()
		x.w.Do("ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: x.sha, Name: "build"})
		p.Repo, p.Run = "acme/api", lastSeq(t, x.w, prdomain.TypeCheckRunCreated)
		x.w.Check(t)
		x.w.Do("ci[bot]", p)
		wantErr(t, "another App's run", x.w.Err(), eventlog.ErrInvalid)
	}
}

// Rerequesting Actions' suite is a re-run, which is told as one, and what GitHub answers to
// rerequesting its job isn't known: neither is an event of its own.
func TestActionsRerequest(t *testing.T) {
	t.Parallel()

	for _, run := range []bool{false, true} {
		x := newSuiteWorld()
		ci := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").Plans("build").RunTitled(x.sha, "push", "Initial commit")
		job := ci.Job("build").Succeeds()
		x.w.Check(t)
		var p eventlog.Payload = prdomain.CheckSuiteRerequested{Repo: "acme/api", Suite: ci.SuiteID()}
		want := eventlog.ErrInvalid
		if run {
			p, want = prdomain.CheckRunRerequested{Repo: "acme/api", Run: job.ID()}, prdomain.ErrCheckUnmodelled
		}
		x.w.Do("bob", p)
		wantErr(t, "rerequest", x.w.Err(), want)
	}
}

// Actions' bot can't be given a token or installed: no API request acts as
// it, so its events come from the seed and the control plane only.
func TestActionsIsBuiltIn(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	w.User("alice")
	w.Org("acme", "alice")
	w.Do(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "t", Login: orgdomain.ActionsBot})
	if err := w.Err(); !errors.Is(err, orgdomain.ErrBuiltinApp) {
		t.Errorf("a token for Actions: %v", err)
	}
	w = story.New(t0())
	w.User("alice")
	w.Org("acme", "alice")
	w.Do("alice", orgdomain.AppInstalled{App: orgdomain.ActionsApp, Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": "write"}})
	if err := w.Err(); !errors.Is(err, orgdomain.ErrBuiltinApp) {
		t.Errorf("installing Actions: %v", err)
	}
	w = story.New(t0())
	w.User("alice")
	w.Do("alice", orgdomain.AppRegistered{Slug: orgdomain.ActionsApp, Name: "Mine", Owner: "alice"})
	if err := w.Err(); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("registering github-actions: %v", err)
	}
}

// The builder titles a pull request's run
// with its title, a push's with the commit's subject.
func TestActionsBuilder(t *testing.T) {
	t.Parallel()

	x := newSuiteWorld()
	api := x.w.Repo("acme/api").By("alice")
	api.Branch("feature").From("main").Push(story.Commit("Add a feature").File("f.txt", "f\n"))
	head := api.RefSHA("feature")
	api.OpenPR("alice", "The feature").Head("feature")
	ci := api.Workflow(ciPath, "CI").Plans("build")
	push := ci.Run(head, "push")
	pr := ci.Run(head, "pull_request")
	x.w.Check(t)
	d := rowsOf(t, x.w)
	suites := d.CheckSuites("acme/api")
	for _, id := range []int64{push.SuiteID(), pr.SuiteID()} {
		if s, ok := suites[id]; !ok || s.App != orgdomain.ActionsApp || s.Workflow != ciPath || s.HeadSHA != head || s.TriggerActor != "alice" || len(s.Runs) != 1 {
			t.Errorf("suite %d: %+v", id, s)
		}
	}
	titles := map[string]string{}
	for _, ev := range eventsOf(t, x.w) {
		if p, ok := ev.Payload.(prdomain.WorkflowRunRequested); ok && p.SHA == head {
			titles[p.Event] = p.Title
		}
	}
	if titles["pull_request"] != "The feature" || titles["push"] != "Add a feature" {
		t.Errorf("titles %q", titles)
	}
}

// The harness is no account: every event of this domain shows who did it, so none
// takes the harness as its actor, whatever else is wrong with it. But two: that runs that weren't
// started don't matter, and a download of a release's asset, which nobody is known to have made, and which
// only the harness tells.
func TestHarnessIsNoActor(t *testing.T) {
	t.Parallel()
	d := domainstest.NewOld(t, nil)
	for _, p := range prdomain.Payloads() {
		if _, download := p.(prdomain.ReleaseAssetDownloaded); download {
			if err := d.Refusal(eventlog.Event{Seq: 1, At: t0(), Actor: "alice", Payload: p}); !errors.Is(err, eventlog.ErrNotAllowed) {
				t.Errorf("%s by somebody: %v", p.EventType(), err)
			}
			continue
		}
		if _, dismissal := p.(prdomain.WorkflowRunsDismissed); dismissal {
			continue // the harness's own word
		}
		if err := d.Refusal(eventlog.Event{Seq: 1, At: t0(), Actor: orgdomain.HarnessActor, Payload: p}); !errors.Is(err, eventlog.ErrNotAllowed) || !strings.Contains(err.Error(), "harness") {
			t.Errorf("%s by the harness: %v", p.EventType(), err)
		}
	}
}
