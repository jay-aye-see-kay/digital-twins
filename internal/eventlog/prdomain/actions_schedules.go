package prdomain

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Workflows on `schedule` (card 346, docs/actions.md#schedules). The clock brings each on by
// an event, WorkflowScheduleDue, that a run follows as it does a push; so a file the twin
// can't make a run of is told of too. A schedule is one from the moment that the default
// branch has it, and starts again whenever it stopped: with the file, the workflow, the
// repository or the switch.

// Event types for schedules.
const (
	// TypeWorkflowScheduleDue is a time that a workflow file on the default branch names.
	TypeWorkflowScheduleDue eventlog.Type = "workflow_schedule_due"
	// TypeWorkflowSchedulesLeftOut is the twin leaving out times of schedules, as one move
	// of the clock would have brought on too many.
	TypeWorkflowSchedulesLeftOut eventlog.Type = "workflow_schedules_left_out"
)

// MaxSchedulesDue is how many times of schedules, of all repositories together, come due
// between one event and what is next: the twin's own number. Of more, the latest are kept.
const MaxSchedulesDue = 500

// WorkflowScheduleDue is GitHub starting a workflow at a time that its file on the default
// branch names. Only the twin says so.
type WorkflowScheduleDue struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
	// Cron and Timezone are the schedule, as the file has it.
	Cron     string `json:"cron"`
	Timezone string `json:"timezone,omitempty"`
}

// WorkflowSchedulesLeftOut is the twin not starting what these schedules named up to a
// time. On GitHub it all ran.
type WorkflowSchedulesLeftOut struct {
	Until     time.Time         `json:"until"`
	Schedules []LeftOutSchedule `json:"schedules"`
}

// LeftOutSchedule is a schedule with the first of its times that is left out.
type LeftOutSchedule struct {
	WorkflowScheduleDue

	From time.Time `json:"from"`
}

// EventType implements eventlog.Payload.
func (WorkflowScheduleDue) EventType() eventlog.Type { return TypeWorkflowScheduleDue }

// EventType implements eventlog.Payload.
func (WorkflowSchedulesLeftOut) EventType() eventlog.Type { return TypeWorkflowSchedulesLeftOut }
