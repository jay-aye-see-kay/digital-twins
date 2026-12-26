package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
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
// they name.
func (d *Domain) WithBlobs(blobs blob.Source) *Domain {
	d.blobs = blobs
	return d
}

var _ eventlog.Completer = (*Domain)(nil)

// Missing implements eventlog.Completer: the logs that aren't in the store.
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

// Blobs implements blob.Namer: the job's log, or its steps'.
func (p CheckRunUpdated) Blobs() []blob.Ref {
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
	steps map[int]bool
	// deleted is that they were, and that there will be none.
	deleted bool
}

// checkLogs checks the logs in a report of a job, whose other parts are checked.
func (p CheckRunUpdated) checkLogs(d *Domain, actor string, run *checkRun) error {
	blobs := p.Blobs()
	if len(blobs) == 0 && (p.Conclusion == "" || len(run.logs.steps) == 0) {
		return nil
	}
	inSteps := len(run.logs.steps) > 0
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
	if p.Conclusion == "" || !inSteps {
		return nil
	}
	// The job is over: a step whose log is missing beside others would be a gap that no
	// reader of them sees.
	for _, s := range p.Steps {
		if s.Status == CheckCompleted && s.Conclusion != ConclusionSkipped && s.Log == nil && !run.logs.steps[s.Number] {
			return fmt.Errorf("%w: job %d is over and other steps have logs, but step %d, %q, has none: say \"\" if it wrote nothing", eventlog.ErrInvalid, p.Run, s.Number, s.Name)
		}
	}
	return nil
}

func (p CheckRunUpdated) applyLogs(run *checkRun) {
	if p.Log != nil {
		run.logs.whole = true
	}
	for _, s := range p.Steps {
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
		if !cs.runs[id].logs.deleted {
			return nil
		}
	}
	return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, ErrWorkflowRunLogsGone, p.Run)
}

func (p WorkflowRunLogsDeleted) apply(d *Domain, _ eventlog.Event) {
	cs := d.state(p.Repo).checks()
	for _, id := range cs.suite[cs.workflowRuns[p.Run]].runs {
		cs.runs[id].logs = jobLogs{deleted: true}
	}
}
