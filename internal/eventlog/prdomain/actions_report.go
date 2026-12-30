package prdomain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// What a report on a check run may say, given what was reported of it before
// (docs/actions.md#what-a-runner-reports). A report on a GitHub Actions job is its runner's, or the
// twin's own, which ends a job that is to stop or is out of time.

// ReportedRun is a check run as the reports on it left it.
type ReportedRun struct {
	Name   string
	Status CheckStatus
	// Job is a GitHub Actions job's place in its run's plan, 0 for any other check run, and
	// Attempt that of its run.
	Job, Attempt int
	// Steps are the job's as last told, without their logs, LoggedSteps those that have told
	// one, by number, and LoggedWhole that the job has told its log whole.
	Steps       []CheckStep
	LoggedSteps map[int]bool
	LoggedWhole bool
	// Artifacts are the names that the attempt has used.
	Artifacts []string
	// Twins is that the report is the one that the twin itself makes now (RunNow).
	Twins bool
}

// Valid is what is wrong with a new check run itself, by GitHub Actions or another App.
func (p CheckRunCreated) Valid(actions bool) error {
	if p.Name == "" {
		return fmt.Errorf("%w: a check run needs a name", eventlog.ErrInvalid)
	}
	if err := checkRequest(p.Status, p.Conclusion, p.StartedAt, p.CompletedAt, p.Output, p.Actions, true, actions); err != nil {
		return err
	}
	if p.Conclusion == "" && (p.Status == CheckCompleted || p.CompletedAt != nil) {
		return ErrCheckIncomplete
	}
	return nil
}

// Valid is what is wrong with a report itself, by GitHub Actions or another App.
func (p CheckRunUpdated) Valid(actor string, actions bool) error {
	if p.Name != nil && *p.Name == "" {
		return fmt.Errorf("%w: a check run needs a name", eventlog.ErrInvalid)
	}
	if err := checkRequest(p.Status, p.Conclusion, p.StartedAt, p.CompletedAt, p.Output, p.Actions, false, actions); err != nil {
		return err
	}
	return checkSteps(actor, p.Steps)
}

// ReportsJob refuses what a runner can't say of a job of a run that isn't over: that it started,
// and on which runner, its steps, and how it ended, once, and with which outputs; and an end that
// brings on what the twin can't make. The twin's own isn't held to the last: what it could
// queue without labels was refused before (Plan.checkFollowing).
func (p CheckRunUpdated) ReportsJob(was ReportedRun, of RunNow) error {
	switch {
	case was.Twins && p.Conclusion == "": // a pending job's turn has come
		return nil
	case !was.Twins && (p.Status == CheckPending || p.Status == CheckWaiting || p.Concurrency != ""):
		return fmt.Errorf("%w: GitHub Actions says itself when a job is pending or waiting, and in which concurrency group", eventlog.ErrInvalid)
	case !was.Twins && (was.Status == CheckPending || was.Status == CheckWaiting):
		return fmt.Errorf("%w: job %d is %s, and no runner gets it before its turn", eventlog.ErrInvalid, p.Run, was.Status)
	}
	if err := p.checkReported(was); err != nil {
		return err
	}
	if p.EnvironmentURL != nil {
		if env := of.Plan[was.Job-1].Environment; was.Twins || env == nil || env.URLExpr == "" {
			return fmt.Errorf("%w: job %d has no environment whose url its runner works out", eventlog.ErrInvalid, p.Run)
		}
	}
	if err := p.checkOutputs(was, of); err != nil || p.Conclusion == "" || was.Twins {
		return err
	}
	jobs := of.jobs()
	jobs[was.Job] = SuiteRun{Status: CheckCompleted, Conclusion: p.Conclusion, Outputs: p.outputsOf(was), Ended: lastToEnd}
	return of.Plan.checkFollowing(jobs, of.Stop)
}

func (p CheckRunUpdated) checkReported(run ReportedRun) error {
	starts := run.Status == CheckQueued && (p.Status == CheckInProgress || p.Conclusion != "")
	switch {
	case run.Status == CheckCompleted:
		return Unmodelled("a report on job %d, which has finished", p.Run)
	case p.Name != nil && *p.Name != run.Name:
		return Unmodelled("renaming job %d", p.Run)
	case p.Status == CheckQueued && run.Status != CheckQueued:
		return Unmodelled("queuing job %d again", p.Run)
	case run.Status == CheckQueued && !starts && (len(p.Steps) > 0 || p.StartedAt != nil):
		return fmt.Errorf("%w: job %d has steps or a start in a report that doesn't start it: say %q, and its runner", eventlog.ErrInvalid, p.Run, CheckInProgress)
	case p.Runner != nil && !starts:
		return fmt.Errorf("%w: job %d gets its runner as it starts", eventlog.ErrInvalid, p.Run)
	case p.Runner == nil && starts && p.Conclusion != ConclusionCancelled:
		return fmt.Errorf("%w: job %d started without saying on which runner", eventlog.ErrInvalid, p.Run)
	case p.Runner != nil && (p.Runner.Name == "" || p.Runner.GroupName == "" || p.Runner.ID < 0 || p.Runner.GroupID < 0):
		return fmt.Errorf("%w: a runner needs a name and a group, and IDs that aren't negative", eventlog.ErrInvalid)
	}
	switch p.Conclusion { //nolint:exhaustive // the rest are refused below
	case "", ConclusionSuccess, ConclusionFailure, ConclusionCancelled, ConclusionTimedOut:
		return nil
	case ConclusionSkipped:
		return fmt.Errorf("%w: GitHub skips a job, by its run's plan, and no runner does", eventlog.ErrInvalid)
	}
	return Unmodelled("a job's conclusion %q", p.Conclusion)
}

// Follows refuses what doesn't follow from the run's status: stale is when it goes stale if it
// isn't completed, zero for a GitHub Actions job, which never does.
func (p CheckRunUpdated) Follows(was CheckStatus, stale, at time.Time) error {
	switch completed := was == CheckCompleted; {
	case !completed && !stale.IsZero() && !at.Before(stale):
		return Unmodelled("run %d went stale at %s", p.Run, stale.Format(time.RFC3339))
	case completed && (p.Status == CheckQueued || p.Status == CheckInProgress) && p.Conclusion == "":
		return Unmodelled("reopening completed run %d", p.Run)
	case !completed && (p.Status == CheckCompleted || p.CompletedAt != nil) && p.Conclusion == "":
		return ErrCheckIncomplete
	}
	return nil
}

// Leaves refuses logs and artifacts that a report can't leave, given the store of their bytes.
func (p CheckRunUpdated) Leaves(blobs blob.Source, actor string, was ReportedRun) error {
	if err := p.checkLogs(blobs, actor, was); err != nil {
		return err
	}
	return p.checkArtifacts(blobs, was)
}

// checkLogs checks the logs in a report of a job, whose other parts are checked. The
// twin's own reports have none, and nobody to refuse.
func (p CheckRunUpdated) checkLogs(blobs blob.Source, actor string, run ReportedRun) error {
	told, inSteps := p.logBlobs(), len(run.LoggedSteps) > 0
	for _, s := range p.Steps {
		if s.Log == nil {
			continue
		}
		inSteps = true
		if s.Status == CheckQueued || s.Conclusion == ConclusionSkipped {
			return fmt.Errorf("%w: step %d has a log, and didn't run", eventlog.ErrInvalid, s.Number)
		}
	}
	switch {
	case len(told) == 0 && !inSteps || run.Twins:
		return nil
	case !orgdomain.IsActions(actor):
		return fmt.Errorf("%w: only GitHub Actions' jobs have logs", eventlog.ErrInvalid)
	case run.Status == CheckQueued && p.Runner == nil && len(told) > 0:
		return fmt.Errorf("%w: job %d has a log, and no runner has started it", eventlog.ErrInvalid, p.Run)
	case (p.Log != nil || run.LoggedWhole) && inSteps:
		return fmt.Errorf("%w: the log of job %d is told whole and by its steps: tell it one way", eventlog.ErrInvalid, p.Run)
	}
	for _, r := range told {
		switch err := blobs.Check(r); {
		case errors.Is(err, blob.ErrMissing):
			return fmt.Errorf("%w: a log of job %d: %w. One of more than %d bytes is put at /_twin/blobs/{digest} first", eventlog.ErrReference, p.Run, err, blob.InlineMax)
		case err != nil:
			return fmt.Errorf("%w: a log of job %d: %w", eventlog.ErrInvalid, p.Run, err)
		}
	}
	if !inSteps {
		return nil
	}
	return p.checkStepLogs(run)
}

// checkStepLogs checks that no step's log is lost, told in this report or before it, and
// once the job is over that each step that ran has one: a gap beside other steps' would be
// seen by nobody who reads them.
func (p CheckRunUpdated) checkStepLogs(run ReportedRun) error {
	steps := p.Steps
	if len(steps) == 0 {
		steps = run.Steps
	}
	for _, n := range slices.Sorted(maps.Keys(run.LoggedSteps)) {
		// Steps are numbered from 1, in order (checkSteps).
		if n > len(steps) || steps[n-1].Status == CheckQueued || steps[n-1].Conclusion == ConclusionSkipped {
			return fmt.Errorf("%w: step %d of job %d has told a log, and this report leaves the step out or says that it didn't run", eventlog.ErrInvalid, n, p.Run)
		}
	}
	if p.Conclusion == "" {
		return nil
	}
	for _, s := range steps {
		switch {
		case s.Conclusion == ConclusionSkipped || s.Log != nil || run.LoggedSteps[s.Number]:
		case s.Status != CheckQueued:
			return fmt.Errorf("%w: job %d is over and other steps have logs, but step %d, %q, has none: say \"\" if it wrote nothing", eventlog.ErrInvalid, p.Run, s.Number, s.Name)
		case len(p.Steps) > 0 || p.Conclusion != ConclusionCancelled: // else the cancel skips it (reportJob, in prproj)
			return fmt.Errorf("%w: job %d is over and other steps have logs, but step %d, %q, is still queued: say how it ended, such as %q", eventlog.ErrInvalid, p.Run, s.Number, s.Name, ConclusionSkipped)
		}
	}
	return nil
}

// checkArtifacts checks the artifacts in a report of a job, whose other parts are checked.
func (p CheckRunUpdated) checkArtifacts(blobs blob.Source, run ReportedRun) error {
	if len(p.Artifacts) == 0 {
		return nil
	}
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrArtifact, fmt.Sprintf(format, args...))
	}
	switch {
	case run.Status == CheckQueued && p.Runner == nil:
		return invalid("job %d has left artifacts, and no runner has started it", p.Run)
	case len(p.Artifacts) >= ids.ChildrenPerSequence:
		return invalid("%d in one report, of %d at most", len(p.Artifacts), ids.ChildrenPerSequence-1)
	}
	told := map[string]bool{}
	for _, a := range p.Artifacts {
		if told[a.Name] || slices.Contains(run.Artifacts, a.Name) {
			return invalid("attempt %d of the workflow run has one called %q, which can't be changed: delete it first, or give this another name", run.Attempt, a.Name)
		}
		told[a.Name] = true
		if err := a.check(blobs); err != nil {
			return err
		}
	}
	return nil
}

// checkOutputs checks the outputs a report has of a job.
func (p CheckRunUpdated) checkOutputs(run ReportedRun, of RunNow) error {
	if p.Outputs == nil {
		return nil
	}
	switch {
	case p.Conclusion == "":
		return fmt.Errorf("%w: job %d has outputs in a report that doesn't end it: they are worked out at its end", eventlog.ErrInvalid, p.Run)
	case p.unstarted(run):
		return fmt.Errorf("%w: job %d has outputs, and no runner took it", eventlog.ErrInvalid, p.Run)
	}
	size, err := p.checkOutputNames()
	if err != nil {
		return err
	}
	for _, job := range of.Jobs {
		size += outputsSize(job.Outputs)
	}
	if size > MaxRunOutputs {
		return Unmodelled("a workflow run with more than 50 MB of outputs, with those of job %d", p.Run)
	}
	return nil
}
