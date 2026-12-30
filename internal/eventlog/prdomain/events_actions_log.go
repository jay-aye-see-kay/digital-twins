package prdomain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
