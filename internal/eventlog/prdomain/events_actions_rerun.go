package prdomain

import (
	"errors"
	"fmt"
	"time"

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

// Refuses is why a run whose workflow is on can't be run again so. created is when it was first
// asked for, and place that of Job in its plan, 0 for none.
func (p WorkflowRunRerequested) Refuses(r RunNow, created time.Time, place int) error {
	refused := func(why error) error { return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, why, p.Run) }
	switch {
	case !r.completed():
		return refused(ErrWorkflowRunGoing)
	case r.At.Sub(created) > WorkflowRerunWithin:
		return refused(ErrWorkflowRunOld)
	case r.Attempt > MaxReruns:
		return refused(ErrWorkflowRunReruns)
	}
	jobs := r.jobs()
	again := r.Plan.Rerun(jobs, p.Failed, place)
	if len(again) == 0 {
		return refused(ErrWorkflowRunPassed)
	}
	return r.Plan.checkFollowing(jobs.without(again), StopNone)
}
