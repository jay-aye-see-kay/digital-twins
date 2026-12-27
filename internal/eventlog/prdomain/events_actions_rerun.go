package prdomain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Re-running a workflow run (card 313, docs/actions.md#re-running): a new attempt of it, in
// the same check suite. The request is one event. The jobs it runs again are made as any
// run's are, and those it doesn't are copied into it, each an event of the twin's.

// Why a workflow run can't be run again, each wrapped with an eventlog kind.
var (
	// ErrWorkflowRunGoing means it isn't over.
	ErrWorkflowRunGoing = errors.New("the workflow run hasn't completed")
	// ErrWorkflowRunOld means it was requested more than WorkflowRerunWithin before.
	ErrWorkflowRunOld = errors.New("the workflow run was requested more than 30 days ago")
	// ErrWorkflowRunReruns means it has been run again MaxReruns times.
	ErrWorkflowRunReruns = errors.New("the workflow run has been run again 50 times")
	// ErrWorkflowRunPassed means none of its jobs failed, so there is none to run again.
	ErrWorkflowRunPassed = errors.New("no job of the workflow run failed")
)

// WorkflowRunRerequested is someone with write, or an App with actions at write, running a
// workflow run that is over again, by its database ID: all its jobs, those that failed
// (Failed), or the one with a check run's ID (Job), and with either of the two the jobs that
// need them. The run keeps its ID and its check suite, and has one attempt more.
type WorkflowRunRerequested struct {
	Repo   string `json:"repo"`
	Run    int64  `json:"run"`
	Failed bool   `json:"failed,omitempty"`
	Job    int64  `json:"job,omitempty"`
	// Debug is that its runners are asked to log more (enable_debug_logging). It is for
	// whoever plays them: no read of a run shows it.
	Debug bool `json:"debug,omitempty"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunRerequested) EventType() eventlog.Type { return TypeWorkflowRunRerequested }

func (p WorkflowRunRerequested) check(d *Domain, ev eventlog.Event) error {
	a, err := d.actionsWriter(ev, p.Repo)
	if err != nil {
		return err
	}
	s, err := a.rs.workflowRun(p.Run)
	if err != nil {
		return err
	}
	cs := a.rs.check
	if p.Job != 0 {
		switch run := cs.runs[p.Job]; {
		case p.Failed:
			return fmt.Errorf("%w: re-running the failed jobs of a run, or job %d of it: say one", eventlog.ErrInvalid, p.Job)
		case run == nil || run.job == 0 || cs.suite[run.suite] != s:
			return fmt.Errorf("%w: job %d of workflow run %d", eventlog.ErrReference, p.Job, p.Run)
		case s.jobs[run.job] != p.Job:
			return unmodelled("re-running job %d, which is of an attempt of its run before the latest", p.Job)
		}
	}
	refused := func(why error) error { return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, why, p.Run) }
	switch {
	case cs.workflow(s.workflow).disabled:
		return fmt.Errorf("%w: %w: %s in %s", eventlog.ErrNotAllowed, ErrWorkflowDisabled, s.workflow, p.Repo)
	case !cs.runOver(s):
		return refused(ErrWorkflowRunGoing)
	case ev.At.Sub(s.created) > WorkflowRerunWithin:
		return refused(ErrWorkflowRunOld)
	case s.attempt > MaxReruns:
		return refused(ErrWorkflowRunReruns)
	}
	jobs := cs.jobs(s)
	again := s.plan.Rerun(jobs, p.Failed, p.place(cs))
	if len(again) == 0 {
		return refused(ErrWorkflowRunPassed)
	}
	return s.plan.checkFollowing(jobs.without(again), StopNone)
}

// place is the place in the plan of the one job asked for, 0 for none.
func (p WorkflowRunRerequested) place(cs *checkState) int {
	if run := cs.runs[p.Job]; run != nil {
		return run.job
	}
	return 0
}

// Rerun are the places of the jobs that a request to run a run again runs, given its latest
// attempt's jobs: the one at a place if that isn't 0, those that failed, or all, each with
// what needs it (reruns). The domain and the projection both ask it.
func (p Plan) Rerun(made RunJobs, failed bool, place int) []int {
	switch {
	case place != 0:
		return p.reruns([]int{place})
	case failed:
		return p.reruns(p.failed(made))
	}
	all := make([]int, len(p))
	for i := range p {
		all[i] = i + 1
	}
	return all
}

// apply starts the new attempt: what of the last is run again is no job of it, and the rest
// is copied next (checkSuite.copying). It has its own limits, hasn't been asked to stop, and
// comes into its concurrency group again.
func (p WorkflowRunRerequested) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	cs := rs.checks()
	suite := cs.workflowRuns[p.Run]
	s := cs.suite[suite]
	again := s.plan.Rerun(cs.jobs(s), p.Failed, p.place(cs))
	for _, place := range again {
		delete(s.jobs, place)
	}
	for _, id := range s.runs {
		if run := cs.runs[id]; run.maker != 0 && slices.Contains(again, run.maker) {
			run.replaced = true
		}
	}
	s.attempt, s.requested, s.stop, s.waits, s.superseded = s.attempt+1, ev.At, StopNone, false, false
	s.by = ev.Actor
	d.running = append(d.running, runningRun{rs, suite})
	d.runComes(rs, suite, ev.At)
}
