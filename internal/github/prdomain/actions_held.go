package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Workflow runs that come a while after what they are for (card 346, workflow_run_delay,
// docs/consistency.md#workflow-runs). Until then there is no run, no check and nothing that is
// said to be missing, as on GitHub: the clock brings WorkflowRunsDue, and they follow it. What
// they are of is as it was when it happened.

// TypeWorkflowRunsDue is the clock reaching the workflow runs that a write was to start.
const TypeWorkflowRunsDue write.Type = "workflow_runs_due"

// WorkflowRunsDue is GitHub getting to the workflow runs of a write. Only the twin says so.
type WorkflowRunsDue struct {
	// Of is that write's sequence.
	Of int64 `json:"of"`
}

// WriteType implements write.Payload.
func (WorkflowRunsDue) WriteType() write.Type { return TypeWorkflowRunsDue }
