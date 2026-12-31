package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
	return Family{Event: "workflow_run", Causes: map[write.Type]Rule{
		prdomain.TypeWorkflowRunRequested: after(func(ctx context.Context, c *Cause, _ prdomain.WorkflowRunRequested) error {
			run, err := c.workflowRunState(ctx, ids.Child(c.Write.Seq, 1))
			if err != nil {
				return err
			}
			return c.oweRun(ctx, run, "requested", "")
		}),
		// A job that is skipped can be a run's last.
		prdomain.TypeCheckRunCreated: after(func(ctx context.Context, c *Cause, p prdomain.CheckRunCreated) error {
			if p.Job == 0 {
				return nil // another App's
			}
			return c.oweRunOver(ctx, p.CheckSuite)
		}),
		prdomain.TypeCheckRunUpdated: before(func(ctx context.Context, c *Cause, p prdomain.CheckRunUpdated) (After, error) {
			job, err := c.checkRunState(ctx, p.Run)
			if err != nil || !job.Job {
				return nil, err
			}
			was, err := c.workflowRunState(ctx, job.SuiteID)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) error {
				if starts(p) && !was.Started {
					if err := c.oweRunStarted(ctx, job.SuiteID); err != nil {
						return err
					}
				}
				return c.oweRunOver(ctx, job.SuiteID)
			}, nil
		}),
	}}
}

// oweRunStarted owes in_progress. A run that is over with the report that started it
// was never in progress to tell of.
func (c *Cause) oweRunStarted(ctx context.Context, suite int64) error {
	run, err := c.workflowRunState(ctx, suite)
	if err != nil {
		return err
	}
	withheld := ""
	if run.Status == prdomain.CheckCompleted {
		withheld = startNotTold
	}
	return c.oweRun(ctx, run, inProgress, withheld)
}

// oweRunOver owes completed, if the run is over with this write of a job's.
func (c *Cause) oweRunOver(ctx context.Context, suite int64) error {
	run, err := c.workflowRunState(ctx, suite)
	if err != nil || run.Status != prdomain.CheckCompleted {
		return err
	}
	return c.oweRun(ctx, run, completed, "")
}

func (c *Cause) oweRun(ctx context.Context, run prdb.WorkflowRunState, action, withheld string) error {
	return c.Owe(ctx, Notice{Action: action, To: Repository(run.RepoID), About: AboutWorkflowRun{Suite: run.SuiteID}, Sender: run.TriggeredBy, Withheld: withheld})
}

func (c *Cause) workflowRunState(ctx context.Context, suite int64) (prdb.WorkflowRunState, error) {
	run, err := c.Pulls.WorkflowRunState(ctx, suite)
	if err != nil {
		return run, fmt.Errorf("%s: %w", c.event, err)
	}
	return run, nil
}
