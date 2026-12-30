package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Workflow runs that come a while after what they are for (card 346, workflow_run_delay,
// docs/consistency.md#workflow-runs). Until then there is no run, no check and nothing that is
// said to be missing, as on GitHub: the clock brings WorkflowRunsDue, and they follow it. What
// they are of is as it was when it happened.

// TypeWorkflowRunsDue is the clock reaching the workflow runs that an event was to start.
const TypeWorkflowRunsDue eventlog.Type = "workflow_runs_due"

// WorkflowRunsDue is GitHub getting to the workflow runs of an event. Only the twin says so.
type WorkflowRunsDue struct {
	// Of is that event's sequence.
	Of int64 `json:"of"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunsDue) EventType() eventlog.Type { return TypeWorkflowRunsDue }
