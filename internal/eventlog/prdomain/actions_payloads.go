package prdomain

import ()

// What `github.event` has of the events beside a push and a pull request (card 346), each a
// part of the webhook's payload: a member that isn't here is unknown, and not null.

// PlanningStatus is a planning status of an issue, one of an organisation's
// defaults.
type PlanningStatus struct {
	ID             int
	Name, Category string
}

// PlanningOf is a plain issue's planning status, the organisation's default
// statuses as the lab's Free-plan organisation has them (captured 2026-12-03,
// issues-rest and new-repos). Closed, it follows the state reason: Done,
// Not planned or Duplicate. Open, it is Todo with an assignee and Backlog
// without: every capture fits that, but which change moves it is believed,
// not known (GitHub may set Todo on the first assignment and leave it).
func PlanningOf(state State, reason StateReason, assignees int) PlanningStatus {
	switch {
	case state != Open && reason == NotPlanned:
		return PlanningStatus{6, "Not planned", "not_planned"}
	case state != Open && reason == Duplicate:
		return PlanningStatus{7, "Duplicate", "duplicate"}
	case state != Open:
		return PlanningStatus{5, "Done", "completed"}
	case assignees > 0:
		return PlanningStatus{3, "Todo", "planned"}
	}
	return PlanningStatus{2, "Backlog", "backlog"}
}
