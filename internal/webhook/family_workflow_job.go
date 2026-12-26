package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// AboutJob is what a workflow_job payload is about: the job, by its check run's ID.
type AboutJob struct{ ID int64 }

// Actions of workflow_job and workflow_run.
const (
	queued     = "queued"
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
// and is announced as that alone (docs/actions.md, open question A6). A report of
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
			if p.Conclusion != "" {
				action = completed
			}
			return t.oweJob(ctx, t.Event.Seq, p.CheckSuite, action, "")
		}),
		prdomain.TypeCheckRunUpdated: after(func(ctx context.Context, t *Tick, p prdomain.CheckRunUpdated) error {
			job, err := t.checkRunState(ctx, p.Run)
			if err != nil || job.AppID != orgdomain.ActionsAppID {
				return err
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
		}),
	}}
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
