package prdomain

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// The logs of GitHub Actions' jobs (card 317, docs/actions.md#logs). A runner tells a
// job's log in its reports (CheckRunUpdated), step by step (CheckStep.Log) or whole
// (CheckRunUpdated.Log), and never both, as each would say what the other has. Who can
// write to the repository deletes a run's (WorkflowRunLogsDeleted).

// TypeWorkflowRunLogsDeleted is the logs of a workflow run deleted. The run stays.
const TypeWorkflowRunLogsDeleted eventlog.Type = "workflow_run_logs_deleted"

var (
	// ErrWorkflowRunLogsLater means a run isn't over, so its logs can't be deleted. What
	// GitHub answers isn't known (A38).
	ErrWorkflowRunLogsLater = errors.New("the workflow run isn't over")
	// ErrWorkflowRunLogsGone means a run's logs are deleted already: a command handler
	// appends nothing.
	ErrWorkflowRunLogsGone = errors.New("the workflow run's logs are deleted already")
)

// WorkflowRunLogsDeleted is someone with write, or an App with actions at write, deleting
// all the logs of a workflow run, by its database ID, once it is over.
type WorkflowRunLogsDeleted struct {
	Repo string `json:"repo"`
	Run  int64  `json:"run"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunLogsDeleted) EventType() eventlog.Type { return TypeWorkflowRunLogsDeleted }

// WithBlobs has the domain ask a store, and not only the events themselves, for the logs
// and artifacts they name. It is for a new one, before Runners.
func (d *Domain) WithBlobs(blobs blob.Source) *Domain {
	d.blobs, d.runners = blobs, runners.New(d.checkRunnerRule, blobs)
	d.runners.Why(d.whyNot)
	return d
}

var _ eventlog.Completer = (*Domain)(nil)

// Missing implements eventlog.Completer: the logs and artifacts that aren't in the store.
func (d *Domain) Missing(p eventlog.Payload) []string {
	n, ok := p.(blob.Namer)
	if !ok {
		return nil
	}
	var out []string
	for _, r := range n.Blobs() {
		if errors.Is(d.blobs.Check(r), blob.ErrMissing) {
			out = append(out, fmt.Sprintf("%s (%d bytes)", r.Digest, r.Size))
		}
	}
	return out
}

// Blobs implements blob.Namer: the job's log, or its steps', and its artifacts.
func (p CheckRunUpdated) Blobs() []blob.Ref {
	out := p.logBlobs()
	for _, a := range p.Artifacts {
		out = append(out, a.Ref())
	}
	return out
}

func (p CheckRunUpdated) logBlobs() []blob.Ref {
	var out []blob.Ref
	if p.Log != nil {
		out = append(out, p.Log.Ref)
	}
	for _, s := range p.Steps {
		if s.Log != nil {
			out = append(out, s.Log.Ref)
		}
	}
	return out
}

// jobLogs is what a runner has told of a job's log.
type jobLogs struct {
	whole bool
	steps map[int]bool // those that have told one, by number
	// last are the job's steps as last told, without their logs.
	last []CheckStep
	// deleted is that they were, and that there will be none.
	deleted bool
}

// checkLogs checks the logs in a report of a job, whose other parts are checked. The
// twin's own reports have none, and nobody to refuse.
func (p CheckRunUpdated) checkLogs(d *Domain, actor string, run *checkRun, twins bool) error {
	blobs, inSteps := p.logBlobs(), len(run.logs.steps) > 0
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
	case len(blobs) == 0 && !inSteps || twins:
		return nil
	case !orgdomain.IsActions(actor):
		return fmt.Errorf("%w: only GitHub Actions' jobs have logs", eventlog.ErrInvalid)
	case run.status == CheckQueued && p.Runner == nil && len(blobs) > 0:
		return fmt.Errorf("%w: job %d has a log, and no runner has started it", eventlog.ErrInvalid, p.Run)
	case (p.Log != nil || run.logs.whole) && inSteps:
		return fmt.Errorf("%w: the log of job %d is told whole and by its steps: tell it one way", eventlog.ErrInvalid, p.Run)
	}
	for _, r := range blobs {
		switch err := d.blobs.Check(r); {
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
func (p CheckRunUpdated) checkStepLogs(run *checkRun) error {
	steps := p.Steps
	if len(steps) == 0 {
		steps = run.logs.last
	}
	for _, n := range slices.Sorted(maps.Keys(run.logs.steps)) {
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
		case s.Conclusion == ConclusionSkipped || s.Log != nil || run.logs.steps[s.Number]:
		case s.Status != CheckQueued:
			return fmt.Errorf("%w: job %d is over and other steps have logs, but step %d, %q, has none: say \"\" if it wrote nothing", eventlog.ErrInvalid, p.Run, s.Number, s.Name)
		case len(p.Steps) > 0 || p.Conclusion != ConclusionCancelled: // else the cancel skips it (reportJob, in prproj)
			return fmt.Errorf("%w: job %d is over and other steps have logs, but step %d, %q, is still queued: say how it ended, such as %q", eventlog.ErrInvalid, p.Run, s.Number, s.Name, ConclusionSkipped)
		}
	}
	return nil
}

func (p CheckRunUpdated) applyLogs(run *checkRun) {
	if p.Log != nil {
		run.logs.whole = true
	}
	if len(p.Steps) > 0 {
		run.logs.last = slices.Clone(p.Steps)
	}
	for i, s := range p.Steps {
		run.logs.last[i].Log = nil // the event has it
		if s.Log == nil {
			continue
		}
		if run.logs.steps == nil {
			run.logs.steps = map[int]bool{}
		}
		run.logs.steps[s.Number] = true
	}
}

func (p WorkflowRunLogsDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.actionsWriter(ev, p.Repo)
	if err != nil {
		return err
	}
	s, err := a.rs.workflowRun(p.Run)
	if err != nil {
		return err
	}
	cs := a.rs.check
	if !cs.runOver(s) {
		return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, ErrWorkflowRunLogsLater, p.Run)
	}
	for _, id := range s.runs {
		if run := cs.runs[id]; run.job != 0 && !run.logs.deleted {
			return nil
		}
	}
	return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, ErrWorkflowRunLogsGone, p.Run)
}

func (p WorkflowRunLogsDeleted) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	for _, id := range cs.suite[cs.workflowRuns[p.Run]].runs {
		if run := cs.runs[id]; run.job != 0 {
			run.logs = jobLogs{deleted: true}
		}
	}
}
