package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutWorkflowRun is what a workflow_run payload is about: the run, by the ID of
// the check suite it is.
type AboutWorkflowRun struct{ Suite int64 }

// workflowRun is the workflow_run event, each action at most once for an attempt:
// requested; in_progress as the first of its jobs starts on a runner, and not as its
// status changes, which can go back to queued (docs/actions.md, open question A22);
// and completed as its last job is over, after which none has an event. A run none
// of whose jobs a runner took is never in progress. A re-run isn't requested: "The requested
// activity type does not occur when a workflow is re-run" (documented). Its sender is who
// triggered the attempt (A7).
func workflowRun() Family {
	return Family{Event: "workflow_run", Causes: map[eventlog.Type]Rule{
		prdomain.TypeWorkflowRunRequested: after(func(ctx context.Context, t *Tick, _ prdomain.WorkflowRunRequested) error {
			run, err := t.workflowRunState(ctx, ids.Child(t.Event.Seq, 1))
			if err != nil {
				return err
			}
			return t.oweRun(ctx, run, "requested", "")
		}),
		// A job that is skipped can be a run's last.
		prdomain.TypeCheckRunCreated: after(func(ctx context.Context, t *Tick, p prdomain.CheckRunCreated) error {
			if p.Job == 0 {
				return nil // another App's
			}
			return t.oweRunOver(ctx, p.CheckSuite)
		}),
		prdomain.TypeCheckRunUpdated: before(func(ctx context.Context, t *Tick, p prdomain.CheckRunUpdated) (After, error) {
			job, err := t.checkRunState(ctx, p.Run)
			if err != nil || job.AppID != orgdomain.ActionsAppID {
				return nil, err
			}
			was, err := t.workflowRunState(ctx, job.SuiteID)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) error {
				if starts(p) && !was.Started {
					if err := t.oweRunStarted(ctx, job.SuiteID); err != nil {
						return err
					}
				}
				return t.oweRunOver(ctx, job.SuiteID)
			}, nil
		}),
	}}
}

// oweRunStarted owes in_progress. A run that is over with the report that started it
// was never in progress to tell of.
func (t *Tick) oweRunStarted(ctx context.Context, suite int64) error {
	run, err := t.workflowRunState(ctx, suite)
	if err != nil {
		return err
	}
	withheld := ""
	if run.Status == prdomain.CheckCompleted {
		withheld = startNotTold
	}
	return t.oweRun(ctx, run, inProgress, withheld)
}

// oweRunOver owes completed, if the run is over with this event of a job's.
func (t *Tick) oweRunOver(ctx context.Context, suite int64) error {
	run, err := t.workflowRunState(ctx, suite)
	if err != nil || run.Status != prdomain.CheckCompleted {
		return err
	}
	return t.oweRun(ctx, run, completed, "")
}

func (t *Tick) oweRun(ctx context.Context, run prproj.WorkflowRunState, action, withheld string) error {
	return t.Owe(ctx, Notice{Action: action, To: Repository(run.RepoID), About: AboutWorkflowRun{Suite: run.SuiteID}, Sender: run.TriggeredBy, Withheld: withheld})
}

func (t *Tick) workflowRunState(ctx context.Context, suite int64) (prproj.WorkflowRunState, error) {
	run, err := t.Pulls.WorkflowRunState(ctx, suite)
	if err != nil {
		return run, fmt.Errorf("%s: %w", t.event, err)
	}
	return run, nil
}
