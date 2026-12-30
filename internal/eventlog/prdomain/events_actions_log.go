package prdomain

import (
	"errors"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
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

// WithBlobs has the domain ask a state, and not only the events themselves, for the logs
// and artifacts they name. It is for a new one.
func (d *Domain) WithBlobs(blobs blob.Source) *Domain {
	d.blobs = blobs
	return d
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
