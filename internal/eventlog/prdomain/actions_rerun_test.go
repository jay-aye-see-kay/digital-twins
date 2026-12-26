package prdomain_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Re-running a workflow run (card 313, docs/actions.md#re-running). Documented, where a
// rule isn't said to be believed or observed:
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs
// TestRunsBesideAModel plays random plans.

func (a *actionsLog) rerun(p prdomain.WorkflowRunRerequested) error {
	a.t.Helper()
	p.Repo, p.Run = "acme/api", a.suite+1
	_, err := a.Append(eventlog.Draft{Actor: "bob", Payload: p})
	return err //nolint:wrapcheck // the error is what is tested
}

// latest are the jobs of the latest attempt in the order made, a copy in brackets, after
// the run's attempt, status and conclusion.
func (a *actionsLog) latest() string {
	a.t.Helper()
	s := a.domain.CheckSuites("acme/api")[a.suite]
	status, conclusion := s.Plan.State(s.Jobs, s.Stop)
	out := []string{strings.TrimSpace(fmt.Sprintf("%d %s %s", s.Attempt, status, conclusion)) + ":"}
	for _, ev := range a.Events()[a.from:] {
		p, ok := ev.Payload.(prdomain.CheckRunCreated)
		if !ok || a.jobAt(p.Job) != ev.Seq {
			continue
		}
		run, made := s.Jobs[p.Job]
		if !made {
			continue
		}
		state := string(run.Status)
		if run.Conclusion != "" {
			state = string(run.Conclusion)
		}
		if out = append(out, p.Name+"="+state); run.Copied {
			out[len(out)-1] = "[" + out[len(out)-1] + "]"
		}
	}
	return strings.Join(out, " ")
}

func (a *actionsLog) wantLatest(when, want string) {
	a.t.Helper()
	if got := a.latest(); got != want {
		a.t.Errorf("%s\n got %s\nwant %s", when, got, want)
	}
}

func (a *actionsLog) runs(name string, conclusion prdomain.CheckConclusion) {
	a.t.Helper()
	a.report(name, "in_progress")
	a.report(name, string(conclusion))
}

// Re-running the failed jobs runs those, and all that need them, whether they were skipped or
// ran; the others are copied, each from the last attempt's, before the first is queued.
func TestRerunFailedJobs(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("lint", "build", "docs: ?never", "ship: build", "after: ship", "report: build ?always", "maybe: !"))
	a.runs("lint", "success")
	a.runs("build", "failure")
	a.runs("maybe", "failure")
	a.runs("report", "success")
	a.wantLatest("the first attempt", "1 completed failure: lint=success build=failure docs=skipped maybe=failure ship=skipped after=skipped report=success")
	first := a.domain.CheckSuites("acme/api")[a.suite].Runs
	from := len(a.Events())
	if err := a.rerun(prdomain.WorkflowRunRerequested{Failed: true}); err != nil {
		t.Fatal(err)
	}
	a.wantLatest("run again", "2 queued: [lint=success] [docs=skipped] build=queued maybe=queued")
	made := a.Events()[from+1:]
	for i, want := range []prdomain.CheckRunCreated{
		{Name: "lint", Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess, Job: 1, CopyOf: first[0]},
		{Name: "docs", Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSkipped, Job: 3, CopyOf: first[2]},
		{Name: "build", Status: prdomain.CheckQueued, Job: 2},
		{Name: "maybe", Status: prdomain.CheckQueued, Job: 7},
	} {
		got, _ := made[i].Payload.(prdomain.CheckRunCreated)
		if want.Repo, want.CheckSuite, want.HeadSHA = "acme/api", a.suite, got.HeadSHA; fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) || made[i].Actor != orgdomain.ActionsBot {
			t.Errorf("event %d by %s: %+v\nwant %+v", i, made[i].Actor, got, want)
		}
	}
	a.runs("build", "success")
	a.runs("maybe", "success")
	a.runs("report", "success")
	a.runs("ship", "success")
	a.runs("after", "success")
	a.wantLatest("the second attempt", "2 completed success: [lint=success] [docs=skipped] build=success maybe=success ship=success report=success after=success")
	wantErr(t, "nothing failed", a.rerun(prdomain.WorkflowRunRerequested{Failed: true}), prdomain.ErrWorkflowRunPassed)

	// A copy is copied again, from the last attempt's.
	if err := a.rerun(prdomain.WorkflowRunRerequested{Job: a.jobAt(5)}); err != nil {
		t.Fatal(err)
	}
	a.wantLatest("one job", "3 queued: [lint=success] [build=success] [docs=skipped] [ship=success] [report=success] [maybe=success] after=queued")
	a.checkReload()
}

// A matrix that failed fast is run again whole, as the jobs it cancelled are among the
// failed ones (believed); one that a skip or a cancel ended unexpanded is expanded; and one
// job of a matrix runs alone, beside the failures of the last attempt.
func TestRerunMatrix(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("m/1", "m/2", "m/3", "z: m"))
	a.runs("m/1", "success")
	a.runs("m/2", "failure")
	a.wantLatest("failed fast", "1 completed failure: m/1=success m/2=failure m/3=cancelled z=skipped")
	for range 2 { // the second time m/1 is a copy
		if err := a.rerun(prdomain.WorkflowRunRerequested{Failed: true}); err != nil {
			t.Fatal(err)
		}
		a.runs("m/2", "failure")
	}
	a.wantLatest("failed fast again", "3 completed failure: [m/1=success] m/2=failure m/3=cancelled z=skipped")
	if err := a.rerun(prdomain.WorkflowRunRerequested{Job: a.jobAt(3)}); err != nil {
		t.Fatal(err)
	}
	a.wantLatest("one job of it", "4 queued: [m/1=success] [m/2=failure] m/3=queued")
	a.runs("m/3", "success")
	a.wantLatest("which can't make the run pass", "4 completed failure: [m/1=success] [m/2=failure] m/3=success z=skipped")

	for _, asked := range []prdomain.WorkflowRunRerequested{{Failed: true}, {}} {
		a = playRun(t, plan("build", "m/1: build", "m/2: build"))
		a.runs("build", "failure")
		a.wantLatest("skipped", "1 completed failure: build=failure m/${{ matrix.x }}=skipped")
		if err := a.rerun(asked); err != nil {
			t.Fatal(err)
		}
		a.runs("build", "success")
		a.wantLatest("expanded", "2 queued: build=success m/1=queued m/2=queued")
	}

	// A matrix that doesn't say its name, which only a cancel could end, is refused where a
	// re-run would skip it, as a report would be.
	p := plan("build", "m/1: build", "m/2: build")
	p[1].MatrixName, p[2].MatrixName = "", ""
	a = playRun(t, p)
	a.cancel(false)
	before := len(a.Events())
	if err := a.rerun(prdomain.WorkflowRunRerequested{Job: a.jobAt(2)}); err == nil || !strings.Contains(err.Error(), "matrix_name") || len(a.Events()) != before {
		t.Errorf("a matrix to be skipped, without its name: %v, %d events", err, len(a.Events())-before)
	}
}

// Each attempt has its own cancel and its own limits.
func TestRerunLimits(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	a := playRun(t, plan("a", "b: a"))
	a.report("a", "in_progress")
	a.wait(time.Hour)
	a.cancel(true)
	a.wantLatest("cancelled", "1 completed cancelled: a=cancelled b=cancelled")
	a.wait(29 * day)
	if err := a.rerun(prdomain.WorkflowRunRerequested{Failed: true}); err != nil {
		t.Fatal(err)
	}
	a.wait(35*day - time.Second)
	a.wantLatest("a second before 35 days of its own", "2 queued: a=queued")
	a.wait(time.Second)
	a.wantLatest("35 days of its own", "2 completed cancelled: a=cancelled b=cancelled")
	wantErr(t, "64 days after its request", a.rerun(prdomain.WorkflowRunRerequested{}), prdomain.ErrWorkflowRunOld)

	a = playRun(t, plan("a"))
	a.runs("a", "failure")
	a.wait(30*day - a.clock.Now().Sub(a.Events()[a.from].At))
	if err := a.rerun(prdomain.WorkflowRunRerequested{}); err != nil {
		t.Errorf("30 days after its request: %v", err)
	}
	a.runs("a", "failure")
	a.wait(time.Second)
	wantErr(t, "a second later", a.rerun(prdomain.WorkflowRunRerequested{}), prdomain.ErrWorkflowRunOld)

	a = playRun(t, plan("a"))
	for i := range prdomain.MaxReruns {
		a.runs("a", "failure")
		if err := a.rerun(prdomain.WorkflowRunRerequested{Failed: i%2 == 0}); err != nil {
			t.Fatalf("re-run %d: %v", i+1, err)
		}
	}
	a.runs("a", "failure")
	wantErr(t, "a 51st re-run", a.rerun(prdomain.WorkflowRunRerequested{}), prdomain.ErrWorkflowRunReruns)
}

// Who may run a run again, and which.
func TestWhoReruns(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	type ask = prdomain.WorkflowRunRerequested
	for _, c := range []struct {
		name, actor string
		ask         func(x *suiteWorld, run, job int64) ask
		err         error
	}{
		{"who triggered it", "alice", nil, nil},
		{"a writer", "bob", nil, nil},
		{"a reader", "carol", nil, eventlog.ErrNotAllowed},
		{"who can't see it", "mallory", nil, eventlog.ErrReference},
		{"an App without actions", "ci[bot]", nil, eventlog.ErrNotAllowed},
		{"GitHub Actions itself", orgdomain.ActionsBot, nil, eventlog.ErrNotAllowed},
		{"no such run", "alice", func(_ *suiteWorld, run, _ int64) ask { return ask{Run: run + 1} }, eventlog.ErrReference},
		{"a job", "alice", func(_ *suiteWorld, run, job int64) ask { return ask{Run: run, Job: job} }, nil},
		{"no such job", "alice", func(_ *suiteWorld, run, job int64) ask { return ask{Run: run, Job: job + 100} }, eventlog.ErrReference},
		{"another App's check run", "alice", func(x *suiteWorld, run, _ int64) ask {
			x.w.Do("ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: x.sha, Name: "build"})
			return ask{Run: run, Job: lastSeq(t, x.w, prdomain.TypeCheckRunCreated)}
		}, eventlog.ErrReference},
		{"a job and the failed ones", "alice", func(_ *suiteWorld, run, job int64) ask { return ask{Run: run, Job: job, Failed: true} }, eventlog.ErrInvalid},
		{"a run that isn't over", "alice", func(x *suiteWorld, run, _ int64) ask {
			x.w.Do("alice", ask{Repo: "acme/api", Run: run})
			return ask{Run: run}
		}, prdomain.ErrWorkflowRunGoing},
		{"a job of an earlier attempt", "alice", func(x *suiteWorld, run, job int64) ask {
			x.w.Do("alice", ask{Repo: "acme/api", Run: run}).Do("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: run})
			return ask{Run: run, Job: job}
		}, prdomain.ErrCheckUnmodelled},
		{"of a workflow turned off", "alice", func(x *suiteWorld, run, _ int64) ask {
			x.w.Do("alice", prdomain.WorkflowDisabled{Repo: "acme/api", Path: ciPath})
			return ask{Run: run}
		}, prdomain.ErrWorkflowDisabled},
		{"and on again", "alice", func(x *suiteWorld, run, _ int64) ask {
			x.w.Do("alice", prdomain.WorkflowDisabled{Repo: "acme/api", Path: ciPath}).Do("alice", prdomain.WorkflowEnabled{Repo: "acme/api", Path: ciPath})
			return ask{Run: run}
		}, nil},
		{"in an archived repository", "alice", func(x *suiteWorld, run, _ int64) ask {
			x.w.Do("alice", orgdomain.RepoArchived{Repo: "acme/api"})
			return ask{Run: run}
		}, eventlog.ErrNotAllowed},
		{"a run deleted", "alice", func(x *suiteWorld, run, _ int64) ask {
			x.w.Do("alice", ask{Repo: "acme/api", Run: run}).Do("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: run}).
				Do("alice", prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: run})
			return ask{Run: run}
		}, eventlog.ErrReference},
	} {
		x := newSuiteWorld()
		run := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").Plans("build").RunTitled(x.sha, "push", "Initial commit")
		run.Job("build").Fails()
		p := ask{Run: run.ID()}
		if c.ask != nil {
			p = c.ask(x, run.ID(), run.Job("build").ID())
		}
		p.Repo = "acme/api"
		x.w.Check(t)
		x.w.Do(c.actor, p)
		wantErr(t, c.name, x.w.Err(), c.err)
	}
}
