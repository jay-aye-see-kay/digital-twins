package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutJob is what a workflow_job payload is about: the job, by its check run's ID.
type AboutJob struct{ ID int64 }

// Actions of workflow_job and workflow_run.
const (
	queued     = "queued"
	waiting    = "waiting"
	inProgress = "in_progress"
)

// startNotTold is why the twin can't make in_progress for a job, or for a run whose
// only job it is, that one report starts and ends.
const startNotTold = "one report started the job and ended it, so it was never in progress here: report its start first"

// jobCopied is why the twin sends nothing of a job that a re-run didn't run again: it is
// queued, started and completed by nobody, though it has an ID of its own.
const jobCopied = "whether a job that a re-run copies into its new attempt is announced isn't known (docs/actions.md, open question A35)"

// workflowJob is the workflow_job event: queued as GitHub Actions makes a job,
// in_progress as a runner's report starts it and completed as one ends it, each once,
// as a finished job takes no more reports. A job that is skipped is made completed,
// and is announced as that alone (docs/actions.md, open question A6). One that is pending is
// queued once its turn has come: no action has that status (its schema, and A61). A report of
// steps sends nothing: GitHub has no action for it. waiting is for an environment's
// approval, which isn't modelled. Its sender is who triggered the attempt (A7).
func workflowJob() Family {
	return Family{Event: "workflow_job", Causes: map[eventlog.Type]Rule{
		prdomain.TypeCheckRunCreated: after(func(ctx context.Context, t *Tick, p prdomain.CheckRunCreated) error {
			if p.Job == 0 {
				return nil // another App's
			}
			if p.CopyOf != 0 {
				return t.oweJob(ctx, t.Event.Seq, p.CheckSuite, completed, jobCopied)
			}
			action := queued
			switch {
			case p.Conclusion != "":
				action = completed
			case p.Status == prdomain.CheckPending:
				return nil
			case p.Status == prdomain.CheckWaiting:
				action = waiting // "A job in a workflow run was created and is waiting for approvals"
			}
			return t.oweJob(ctx, t.Event.Seq, p.CheckSuite, action, "")
		}),
		prdomain.TypeCheckRunUpdated: before(func(ctx context.Context, t *Tick, p prdomain.CheckRunUpdated) (After, error) {
			job, err := t.checkRunState(ctx, p.Run)
			if err != nil || !job.Job {
				return nil, err
			}
			return func(ctx context.Context) error { return t.oweReport(ctx, job, p) }, nil
		}),
	}}
}

// oweReport owes what a report on a job tells, which was as it says before.
func (t *Tick) oweReport(ctx context.Context, job prproj.CheckRunState, p prdomain.CheckRunUpdated) error {
	if (job.Status == prdomain.CheckPending || job.Status == prdomain.CheckWaiting) && p.Status == prdomain.CheckQueued {
		return t.oweJob(ctx, p.Run, job.SuiteID, queued, "")
	}
	if p.Status == prdomain.CheckWaiting { // a pending job whose turn has come, and which now waits for its environment
		return t.oweJob(ctx, p.Run, job.SuiteID, waiting, "")
	}
	if starts(p) {
		withheld := ""
		if completes(p) {
			withheld = startNotTold
		}
		if err := t.oweJob(ctx, p.Run, job.SuiteID, inProgress, withheld); err != nil {
			return err
		}
	}
	if !completes(p) {
		return nil
	}
	return t.oweJob(ctx, p.Run, job.SuiteID, completed, "")
}

// starts reports whether a report on a job starts it: the one that gives it its
// runner, which the domain takes only then.
func starts(p prdomain.CheckRunUpdated) bool { return p.Runner != nil }

func (t *Tick) oweJob(ctx context.Context, job, suite int64, action, withheld string) error {
	run, err := t.workflowRunState(ctx, suite)
	if err != nil {
		return err
	}
	return t.Owe(ctx, Notice{Action: action, To: Repository(run.RepoID), About: AboutJob{ID: job}, Sender: run.TriggeredBy, Withheld: withheld})
}
