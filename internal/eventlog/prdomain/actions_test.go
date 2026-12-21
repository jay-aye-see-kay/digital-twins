package prdomain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// GitHub Actions as a check source (card 146): Actions' bot, which every
// world has, reports workflow runs and jobs on any repository but an
// archived one; nothing else may.

const ciPath = ".github/workflows/ci.yml"

func actionsRun(sha string, number int) prdomain.CheckSuiteCreated {
	return prdomain.CheckSuiteCreated{Repo: "acme/api", HeadSHA: sha, WorkflowRun: &prdomain.WorkflowRun{
		Path: ciPath, Name: "CI", Event: "push", RunNumber: number, RunAttempt: 1, DisplayTitle: "Initial commit",
	}}
}

func TestActionsSuite(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		actor string
		edit  func(x *suiteWorld, p *prdomain.CheckSuiteCreated)
		err   error
	}{
		{"Actions with no installation", orgdomain.ActionsBot, nil, nil},
		{"a second workflow run on the commit", orgdomain.ActionsBot, func(x *suiteWorld, p *prdomain.CheckSuiteCreated) {
			x.w.Do(orgdomain.ActionsBot, actionsRun(x.sha, 1))
			p.WorkflowRun.RunNumber = 2
		}, nil},
		{"a re-run", orgdomain.ActionsBot, func(x *suiteWorld, p *prdomain.CheckSuiteCreated) {
			x.w.Do(orgdomain.ActionsBot, actionsRun(x.sha, 1))
			p.WorkflowRun.RunAttempt = 2
		}, prdomain.ErrCheckUnmodelled},
		{"a repeated run number", orgdomain.ActionsBot, func(x *suiteWorld, _ *prdomain.CheckSuiteCreated) {
			x.w.Do(orgdomain.ActionsBot, actionsRun(x.sha, 1))
		}, eventlog.ErrInvalid},
		{"a run number below the last", orgdomain.ActionsBot, func(x *suiteWorld, p *prdomain.CheckSuiteCreated) {
			x.w.Do(orgdomain.ActionsBot, actionsRun(x.sha, 5))
			p.WorkflowRun.RunNumber = 4
		}, eventlog.ErrInvalid},
		{"a skipped run number", orgdomain.ActionsBot, func(x *suiteWorld, p *prdomain.CheckSuiteCreated) {
			x.w.Do(orgdomain.ActionsBot, actionsRun(x.sha, 1))
			p.WorkflowRun.RunNumber = 7
		}, nil},
		{"attempt 0", orgdomain.ActionsBot, func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.WorkflowRun.RunAttempt = 0 }, eventlog.ErrInvalid},
		{"a renamed workflow", orgdomain.ActionsBot, func(x *suiteWorld, p *prdomain.CheckSuiteCreated) {
			x.w.Do(orgdomain.ActionsBot, actionsRun(x.sha, 1))
			p.WorkflowRun.RunNumber, p.WorkflowRun.Name = 2, "Build"
		}, prdomain.ErrCheckUnmodelled},
		{"a path outside .github/workflows", orgdomain.ActionsBot, func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) {
			p.WorkflowRun.Path = ".github/ci.yml"
		}, eventlog.ErrInvalid},
		{"no display title", orgdomain.ActionsBot, func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.WorkflowRun.DisplayTitle = "" }, eventlog.ErrInvalid},
		{"a malformed event", orgdomain.ActionsBot, func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.WorkflowRun.Event = "Push" }, eventlog.ErrInvalid},
		{"no workflow run", orgdomain.ActionsBot, func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.WorkflowRun = nil }, eventlog.ErrInvalid},
		{"another App with a workflow run", "ci[bot]", nil, eventlog.ErrInvalid},
		{"an archived repository", orgdomain.ActionsBot, func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.Repo = "acme/old" }, eventlog.ErrNotAllowed},
		{"an unknown commit", orgdomain.ActionsBot, func(_ *suiteWorld, p *prdomain.CheckSuiteCreated) { p.HeadSHA = "main" }, eventlog.ErrReference},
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

// A job names its workflow run's suite; another App's run can't, and only
// Actions' jobs have steps.
func TestActionsJob(t *testing.T) {
	t.Parallel()

	at := t0().Add(time.Hour)
	later := at.Add(time.Minute)
	cases := []struct {
		name  string
		actor string
		edit  func(p *prdomain.CheckRunCreated, suite int64)
		err   error
	}{
		{"a job in its run", orgdomain.ActionsBot, nil, nil},
		{"no suite", orgdomain.ActionsBot, func(p *prdomain.CheckRunCreated, _ int64) { p.CheckSuite = 0 }, eventlog.ErrReference},
		{"another commit", orgdomain.ActionsBot, func(p *prdomain.CheckRunCreated, _ int64) { p.HeadSHA = "" }, eventlog.ErrReference},
		{"another App naming the suite", "ci[bot]", func(p *prdomain.CheckRunCreated, _ int64) { p.Steps = nil }, eventlog.ErrInvalid},
		{"another App with steps", "ci[bot]", func(p *prdomain.CheckRunCreated, _ int64) { p.CheckSuite = 0 }, eventlog.ErrInvalid},
		{"steps out of order", orgdomain.ActionsBot, func(p *prdomain.CheckRunCreated, _ int64) { p.Steps[0].Number = 2 }, eventlog.ErrInvalid},
		{"a step completed with no conclusion", orgdomain.ActionsBot, func(p *prdomain.CheckRunCreated, _ int64) { p.Steps[0].Conclusion = "" }, eventlog.ErrInvalid},
		{"a step completed before it started", orgdomain.ActionsBot, func(p *prdomain.CheckRunCreated, _ int64) {
			p.Steps[0].StartedAt, p.Steps[0].CompletedAt = &later, &at
		}, eventlog.ErrInvalid},
		{"a waiting job", orgdomain.ActionsBot, func(p *prdomain.CheckRunCreated, _ int64) {
			p.Status, p.Conclusion = prdomain.CheckWaiting, ""
		}, prdomain.ErrCheckUnmodelled},
	}
	for _, c := range cases {
		x := newSuiteWorld()
		x.w.Do(orgdomain.ActionsBot, actionsRun(x.sha, 1))
		suite := ids.Child(lastSeq(t, x.w, prdomain.TypeCheckSuiteCreated), 1)
		p := prdomain.CheckRunCreated{
			Repo: "acme/api", HeadSHA: x.sha, Name: "build", Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess,
			CheckSuite: suite, Steps: []prdomain.CheckStep{{
				Name: "Set up job", Number: 1, Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess,
				StartedAt: &at, CompletedAt: &later,
			}},
		}
		if c.edit != nil {
			c.edit(&p, suite)
		}
		x.w.Check(t)
		x.w.Do(c.actor, p)
		wantErr(t, c.name, x.w.Err(), c.err)
	}
}

// Rerequesting Actions' suite or job is a re-run, which a story tells as the
// next attempt: refused by name.
func TestActionsRerequest(t *testing.T) {
	t.Parallel()

	for _, run := range []bool{false, true} {
		x := newSuiteWorld()
		ci := x.w.Repo("acme/api").Workflow(ciPath, "CI").RunTitled(x.sha, "push", "Initial commit")
		job := ci.Job("build").Succeeds()
		x.w.Check(t)
		var p eventlog.Payload = prdomain.CheckSuiteRerequested{Repo: "acme/api", Suite: ci.SuiteID()}
		if run {
			p = prdomain.CheckRunRerequested{Repo: "acme/api", Run: job.ID()}
		}
		x.w.Do("bob", p)
		wantErr(t, "rerequest", x.w.Err(), prdomain.ErrCheckUnmodelled)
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

// The builder numbers a workflow's runs and titles a pull request's run
// with its title, a push's with the commit's subject.
func TestActionsBuilder(t *testing.T) {
	t.Parallel()

	x := newSuiteWorld()
	api := x.w.Repo("acme/api").By("alice")
	api.Branch("feature").From("main").Push(story.Commit("Add a feature").File("f.txt", "f\n"))
	head := api.RefSHA("feature")
	api.OpenPR("alice", "The feature").Head("feature")
	ci := api.Workflow(ciPath, "CI")
	push := ci.Run(head, "push")
	pr := ci.Run(head, "pull_request")
	x.w.Check(t)
	d := domainOf(t, x.w)
	if got := d.NextRunNumber("acme/api", ciPath); got != 3 {
		t.Errorf("next run number %d, want 3", got)
	}
	suites := d.CheckSuites("acme/api")
	for _, id := range []int64{push.SuiteID(), pr.SuiteID()} {
		if s, ok := suites[id]; !ok || s.App != orgdomain.ActionsApp || s.Workflow != ciPath || s.HeadSHA != head {
			t.Errorf("suite %d: %+v", id, s)
		}
	}
	if title, _ := d.DefaultDisplayTitle("acme/api", head, "pull_request"); title != "The feature" {
		t.Errorf("a pull request run's title %q", title)
	}
	if title, _ := d.DefaultDisplayTitle("acme/api", head, "push"); title != "Add a feature" {
		t.Errorf("a push run's title %q", title)
	}
	if _, ok := d.DefaultDisplayTitle("acme/api", x.sha, "pull_request"); ok {
		t.Error("a pull request run on a commit no open pull request has")
	}
}
