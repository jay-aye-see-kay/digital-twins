package prdomain_test

import (
	"bytes"
	"encoding/json"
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
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Cancelling a workflow run, and what time does to one (card 308,
// docs/actions.md#cancelling). Documented, where a rule isn't said to be believed:
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-cancellation
// https://docs.github.com/en/actions/reference/limits
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax

const (
	cancelled = prdomain.ConclusionCancelled
	start     = prdomain.CheckInProgress
)

// actionsLog is one workflow run on a manual clock, played event by event.
type actionsLog struct {
	*eventlog.Log
	t      *testing.T
	clock  *clock.Clock
	domain *prdomain.Domain
	from   int // the events before the run
	suite  int64
}

func playRun(t *testing.T, jobs prdomain.Plan) *actionsLog {
	t.Helper()
	x := newSuiteWorld()
	x.w.Check(t)
	saved, err := x.w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	a := &actionsLog{t: t}
	if a.clock, err = clock.NewManual(x.w.Now()); err != nil {
		t.Fatal(err)
	}
	a.Log, err = eventlog.Load(strings.NewReader(string(saved)), a.clock, func() []eventlog.Domain {
		all := domains.All()
		if a.domain == nil {
			a.domain, _ = all[1].(*prdomain.Domain)
		}
		return all
	})
	if err != nil {
		t.Fatal(err)
	}
	run := actionsRun(x.sha, 0)
	run.Jobs = jobs
	a.from = len(a.Events())
	a.do("alice", run)
	a.suite = ids.Child(int64(a.from+1), 1)
	return a
}

func (a *actionsLog) do(actor string, p eventlog.Payload) {
	a.t.Helper()
	if _, err := a.Append(eventlog.Draft{Actor: actor, Payload: p}); err != nil {
		a.t.Fatalf("%s: %v", p.EventType(), err)
	}
}

func (a *actionsLog) cancel(force bool) {
	a.t.Helper()
	a.do("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: a.suite + 1, Force: force})
}

// report has a runner report on the job with the name: start, or a conclusion.
func (a *actionsLog) report(name, what string) {
	a.t.Helper()
	id, ok := a.domain.WorkflowJob("acme/api", a.suite, name)
	if !ok {
		a.t.Fatalf("no job %s", name)
	}
	p := prdomain.CheckRunUpdated{Repo: "acme/api", Run: id}
	if what == string(start) {
		p.Status, p.Runner = start, &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}
	} else {
		p.Conclusion = prdomain.CheckConclusion(what)
	}
	a.do(orgdomain.ActionsBot, p)
}

func (a *actionsLog) wait(d time.Duration) {
	a.t.Helper()
	if _, err := a.AdvanceClock(d); err != nil {
		a.t.Fatal(err)
	}
}

// state is the run's status and conclusion, then each job's, in the order made.
func (a *actionsLog) state() string {
	a.t.Helper()
	s := a.domain.CheckSuites("acme/api")[a.suite]
	status, conclusion := s.Plan.State(s.Jobs, s.Stop, s.Waits)
	out := append(make([]string, 0, 1+len(s.Runs)), strings.TrimSpace(string(status)+" "+string(conclusion))+":")
	for _, id := range s.Runs {
		name, state := "", ""
		for _, ev := range a.Events()[a.from:] {
			switch p := ev.Payload.(type) {
			case prdomain.CheckRunCreated:
				if ev.Seq == id {
					name, state = p.Name, string(p.Status)
					if p.Conclusion != "" {
						state = string(p.Conclusion)
					}
				}
			case prdomain.CheckRunUpdated:
				if p.Run == id && p.Conclusion != "" {
					state = string(p.Conclusion)
				} else if p.Run == id && p.Status != "" {
					state = string(p.Status)
				}
			}
		}
		out = append(out, name+"="+state)
	}
	return strings.Join(out, " ")
}

func (a *actionsLog) want(when, want string) {
	a.t.Helper()
	if got := a.state(); got != want {
		a.t.Errorf("%s\n got %s\nwant %s", when, got, want)
	}
}

// Cancelling a run nobody reports on again: what is queued ends at once, but for what
// runs always(); what runs has five minutes; what waits is made as its needs end, with
// what its if: says.
func TestCancelRun(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("build", "lint", "clean: ?always", "test: build", "alert: build ?failure", "never: build ?never", "notify: test",
		"tidy: build ?not_cancelled", "report: test ?always"))
	a.report("build", "in_progress")
	a.wait(time.Hour)
	a.cancel(false)
	a.want("asked", "queued: build=in_progress lint=cancelled clean=queued")
	a.wait(prdomain.CancelTimeout - time.Second)
	a.want("a second before the deadline", "queued: build=in_progress lint=cancelled clean=queued")
	a.wait(time.Second)
	const stopped = "build=cancelled lint=cancelled clean=%s test=cancelled alert=skipped never=skipped notify=cancelled tidy=cancelled report=%s"
	a.want("at the deadline", "queued: "+fmt.Sprintf(stopped, "queued", "queued"))
	a.report("clean", "in_progress")
	a.report("report", "in_progress")
	a.wait(time.Hour)
	a.want("an hour later the jobs that run always() still do", "in_progress: "+fmt.Sprintf(stopped, "in_progress", "in_progress"))
	a.report("clean", "success")
	a.report("report", "failure")
	a.want("a failure after the stop leaves it cancelled (observed)", "completed cancelled: "+fmt.Sprintf(stopped, "success", "failure"))
}

// A job on failure() goes on past a cancel, queued, running or waiting, once a job it
// needs has failed, as its if: is still true (the page's rule; for failure() believed). A
// forced one ends it.
func TestCancelKeepsFailureJobs(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("lint", "build", "alert: lint ?failure", "page: lint ?failure", "both: lint build ?failure", "none: build ?failure"))
	a.report("lint", "in_progress")
	a.report("build", "in_progress")
	a.report("lint", "failure")
	a.report("alert", "in_progress")
	a.cancel(false)
	a.wait(prdomain.CancelTimeout)
	a.want("five minutes on", "queued: lint=failure build=cancelled alert=in_progress page=queued both=queued none=skipped")
	a.cancel(true)
	a.want("forced", "completed cancelled: lint=failure build=cancelled alert=cancelled page=cancelled both=cancelled none=skipped")
}

// What a stop, a failure in a matrix or the clock could queue without labels is refused
// by name before, with nothing recorded: at the request, or at the failing report.
func TestNoLabelsAfterAStop(t *testing.T) {
	t.Parallel()
	bare := func(jobs ...string) prdomain.Plan {
		p := plan(jobs...)
		p[len(p)-1].Labels = nil
		return p
	}
	for _, p := range []prdomain.Plan{bare("a", "z: a ?always"), bare("a", "z: a ?not_cancelled")} {
		x := newSuiteWorld()
		run := actionsRun(x.sha, 0)
		run.Jobs = p
		x.w.Do("alice", run)
		wantErr(t, "a job that always runs", x.w.Err(), eventlog.ErrInvalid)
	}
	for _, stopped := range []bool{false, true} {
		a := playRun(t, bare("m/1", "m/2", "z: m ?failure"))
		a.report("m/1", "in_progress")
		a.report("m/2", "in_progress")
		if stopped {
			a.cancel(false)
		}
		before := len(a.Events())
		id, _ := a.domain.WorkflowJob("acme/api", a.suite, "m/1")
		_, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Conclusion: prdomain.ConclusionFailure}})
		wantErr(t, "a failure that z runs on", err, eventlog.ErrInvalid)
		if n := len(a.Events()); n != before || !strings.Contains(fmt.Sprint(err), `job "z" needs the labels`) {
			t.Errorf("%d events more, and %v", n-before, err)
		}
		a.wait(6 * time.Hour)
		a.want("the clock instead", "completed cancelled: m/1=cancelled m/2=cancelled z=skipped")
	}
}

// A forced cancel ends every job at once, whatever its if: says, the first way or
// after an ordinary one.
func TestForceCancelRun(t *testing.T) {
	t.Parallel()
	for _, first := range []bool{false, true} {
		a := playRun(t, plan("build", "clean: ?always", "report: build ?always", "never: build ?never"))
		a.report("build", "in_progress")
		if first {
			a.cancel(false)
			a.want("asked", "queued: build=in_progress clean=queued")
		}
		a.cancel(true)
		a.want("forced", "completed cancelled: build=cancelled clean=cancelled report=cancelled never=skipped")
		if _, err := a.Append(eventlog.Draft{Actor: "alice", Payload: prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: a.suite + 1}}); err == nil {
			t.Error("cancelled a run that is over")
		} else {
			wantErr(t, "a run that is over", err, prdomain.ErrWorkflowRunOver)
		}
	}
}

// A runner that hears of the stop ends its job itself, in any way, and the run is
// cancelled whatever it says; asking again doesn't give it more time.
func TestCancelledRunnerAnswers(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("a", "b"))
	a.report("a", "in_progress")
	a.report("b", "in_progress")
	a.cancel(false)
	a.wait(time.Minute)
	a.report("a", "success")
	a.want("one ended in time", "in_progress: a=success b=in_progress")
	a.wait(3 * time.Minute)
	a.cancel(false)
	a.wait(time.Minute)
	a.want("five minutes after the first request", "completed cancelled: a=success b=cancelled")
}

// A matrix still waiting when its run is cancelled is one job, under its raw name
// (observed), and under its key when the plan doesn't say it (twin).
func TestCancelUnexpandedMatrix(t *testing.T) {
	t.Parallel()
	for _, named := range []bool{true, false} {
		p, want := plan("build", "m/1: build", "m/2: build", "z: m"), "m/${{ matrix.x }}"
		if !named {
			p[1].MatrixName, p[2].MatrixName, want = "", "", "m"
		}
		a := playRun(t, p)
		a.cancel(false)
		a.want("cancelled", "completed cancelled: build=cancelled "+want+"=cancelled z=cancelled")
	}
}

// A job of a matrix that fails cancels the others, queued and running, unless the
// matrix says fail_fast: false or the job may fail. The run has failed.
func TestFailFast(t *testing.T) {
	t.Parallel()
	off := false
	for _, c := range []struct {
		name string
		edit func(prdomain.Plan)
		ends string
		now  string
		then string
	}{
		{"by default", nil, "failure", "queued: m/1=failure m/2=in_progress m/3=cancelled other=queued", "m/1=failure m/2=cancelled m/3=cancelled other=queued z=skipped"},
		{"timed out", nil, "timed_out", "queued: m/1=timed_out m/2=in_progress m/3=cancelled other=queued", "m/1=timed_out m/2=cancelled m/3=cancelled other=queued z=skipped"},
		{"a job cancelled alone", nil, "cancelled", "queued: m/1=cancelled m/2=in_progress m/3=queued other=queued", "m/1=cancelled m/2=in_progress m/3=queued other=queued"},
		{"off", func(p prdomain.Plan) {
			for i := range p[:3] {
				p[i].FailFast = &off
			}
		}, "failure", "queued: m/1=failure m/2=in_progress m/3=queued other=queued", "m/1=failure m/2=in_progress m/3=queued other=queued"},
		{"one that may fail", func(p prdomain.Plan) { p[0].ContinueOnError = true }, "failure",
			"queued: m/1=failure m/2=in_progress m/3=queued other=queued", "m/1=failure m/2=in_progress m/3=queued other=queued"},
	} {
		p := plan("m/1", "m/2", "m/3", "other", "z: m")
		if c.edit != nil {
			c.edit(p)
		}
		a := playRun(t, p)
		a.report("m/1", "in_progress")
		a.report("m/2", "in_progress")
		a.report("m/1", c.ends)
		a.want(c.name, c.now)
		a.wait(prdomain.CancelTimeout)
		a.want(c.name+", five minutes on", "queued: "+c.then)
	}
}

// What the clock does to a run nobody reports on, and when: the first second it holds
// and the one before.
func TestRunLimits(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	on := func(minutes int, labels ...string) prdomain.Plan {
		return prdomain.Plan{{Key: "a", Name: "a", Labels: labels, TimeoutMinutes: minutes}}
	}
	for _, c := range []struct {
		name  string
		plan  prdomain.Plan
		runs  bool
		after time.Duration
	}{
		{"queued for a self-hosted runner", on(0, "self-hosted", "linux"), false, day},
		{"queued for a label of one's own", on(0, "gpu"), false, day},
		{"queued for GitHub's runner on a self-hosted label", on(0, "ubuntu-latest", "self-hosted"), false, day},
		{"queued for GitHub's runner", on(0, "ubuntu-latest"), false, 35 * day},
		{"running on GitHub's", on(0, "macos-26-large"), true, 6 * time.Hour},
		{"running on one's own, by default", on(0, "self-hosted"), true, 6 * time.Hour},
		{"running, with less time", on(10, "self-hosted"), true, 10 * time.Minute},
		{"running on GitHub's, asking for more", on(10000, "Windows-2025"), true, 6 * time.Hour},
		{"running on one's own, asking for more", on(10000, "self-hosted"), true, 5 * day},
		{"asking for more than a duration holds", on(200000000, "self-hosted"), true, 5 * day},
	} {
		a := playRun(t, c.plan)
		state := "queued"
		if c.runs {
			a.report("a", "in_progress")
			state = "in_progress"
		}
		a.wait(c.after - time.Second)
		a.want(c.name+", a second before", state+": a="+state)
		a.wait(time.Second)
		a.want(c.name, "completed cancelled: a=cancelled")
	}

	// A run has 35 days from its request, however late its last job started, and one
	// that runs always() has no more.
	a := playRun(t, plan("a", "b: a", "c: b ?always"))
	a.wait(35*day - time.Hour)
	a.report("a", "in_progress")
	a.report("a", "success")
	a.report("b", "in_progress")
	a.wait(time.Hour)
	a.want("out of time", "completed cancelled: a=success b=cancelled c=cancelled")
	last := a.Events()[len(a.Events())-3]
	if p, ok := last.Payload.(prdomain.WorkflowRunCancelRequested); !ok || !p.Force || last.Actor != orgdomain.ActionsBot {
		t.Errorf("what ended it: %+v", last)
	}
}

// One jump over many deadlines, each bringing on the next, is the same log as small
// steps, each event at its own second, and once saved loads to the same bytes.
func TestDeadlinesInOneJump(t *testing.T) {
	t.Parallel()
	const total = 40 * 24 * time.Hour
	jobs := plan("a", "b", "m/1: a ?always", "m/2: a ?always", "c: m ?always", "d: c ?always")
	jobs[2].Labels, jobs[3].Labels, jobs[4].Labels = []string{"self-hosted"}, []string{"arm"}, []string{"self-hosted"}
	var logs [2][]string
	for i, step := range []time.Duration{total, 7 * time.Minute} {
		a := playRun(t, jobs)
		a.report("a", "in_progress")
		a.wait(3 * time.Second)
		for left := total; left > 0; left -= step {
			a.wait(min(step, left))
		}
		a.want("at the end", "completed cancelled: a=cancelled b=cancelled m/1=cancelled m/2=cancelled c=cancelled d=cancelled")
		var saved, again bytes.Buffer
		if err := a.Save(&saved); err != nil {
			t.Fatal(err)
		}
		if log, err := eventlog.Load(bytes.NewReader(saved.Bytes()), a.clock, domains.All); err != nil {
			t.Fatal(err)
		} else if err := log.Save(&again); err != nil || !bytes.Equal(again.Bytes(), saved.Bytes()) {
			t.Errorf("the saved log loads as another (%v)", err)
		}
		for _, ev := range a.Events()[a.from:] {
			line, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			logs[i] = append(logs[i], string(line))
		}
	}
	if !slices.Equal(logs[0], logs[1]) {
		t.Errorf("in one jump\n%s\nin steps\n%s", strings.Join(logs[0], "\n"), strings.Join(logs[1], "\n"))
	}
}

// Who may stop a run: who can write, and an App with actions at write. Nobody plays the
// clock.
func TestWhoCancels(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		actor string
		run   int64
		err   error
	}{
		{"alice", 0, nil},
		{"bob", 0, nil},
		{"carol", 0, eventlog.ErrNotAllowed},
		{"mallory", 0, eventlog.ErrReference},
		{"ci[bot]", 0, eventlog.ErrNotAllowed}, // checks, and no actions
		{orgdomain.ActionsBot, 0, eventlog.ErrInvalid},
		{"alice", 1, eventlog.ErrReference},
	} {
		x := newSuiteWorld()
		run := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").Plans("build").RunTitled(x.sha, "push", "Initial commit")
		x.w.Check(t)
		x.w.Do(c.actor, prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: run.ID() + c.run, Force: true})
		wantErr(t, c.actor, x.w.Err(), c.err)
	}
}

// An archived repository's runs stand still, and what came due meanwhile happens once
// it is open again.
func TestDeadlinesOfAnArchivedRepository(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("a"))
	a.report("a", "in_progress")
	a.do("alice", orgdomain.RepoArchived{Repo: "acme/api"})
	a.wait(50 * 24 * time.Hour)
	a.want("archived", "in_progress: a=in_progress")
	a.do("alice", orgdomain.RepoUnarchived{Repo: "acme/api"})
	a.wait(0)
	a.want("open again", "completed cancelled: a=cancelled")
	if last := a.Events()[len(a.Events())-1]; !last.At.Equal(a.clock.Now()) {
		t.Errorf("cancelled at %s, want now, %s", last.At, a.clock.Now())
	}
}

func TestPlanLimits(t *testing.T) {
	t.Parallel()
	matrix := func(n int) prdomain.Plan {
		p := make(prdomain.Plan, n)
		for i := range p {
			p[i] = job(fmt.Sprintf("m/%d", i))
		}
		return p
	}
	no := false
	for _, c := range []struct {
		name string
		plan prdomain.Plan
		err  error
	}{
		{"256 jobs of a matrix", matrix(256), nil},
		{"257", matrix(257), eventlog.ErrInvalid},
		{"no time", prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}, TimeoutMinutes: -1}}, eventlog.ErrInvalid},
		{"a job named as the key of a matrix that doesn't say its name", func() prdomain.Plan {
			p := append(matrix(2), job("n"))
			p[0].MatrixName, p[1].MatrixName, p[2].Name = "", "", "m"
			return p
		}(), prdomain.ErrCheckUnmodelled},
		{"a matrix that differs in fail_fast", func() prdomain.Plan { p := matrix(2); p[0].FailFast = &no; return p }(), eventlog.ErrInvalid},
	} {
		x := newSuiteWorld()
		run := actionsRun(x.sha, 0)
		run.Jobs = c.plan
		x.w.Do("alice", run)
		wantErr(t, c.name, x.w.Err(), c.err)
	}
}
