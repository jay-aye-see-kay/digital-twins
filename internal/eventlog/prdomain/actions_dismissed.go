package prdomain

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// The harness dismisses workflow runs that the twin couldn't start (card 345,
// docs/actions.md#a-run-that-isnt-started): those that are there, or with a standing
// dismissal those to come too.

// TypeWorkflowRunsDismissed is that some workflow runs that the twin couldn't start don't matter.
const TypeWorkflowRunsDismissed eventlog.Type = "workflow_runs_dismissed"

// WorkflowRunsDismissed is the harness saying that workflow runs which the twin couldn't
// start (docs/actions.md#a-run-that-isnt-started) don't matter to it: nothing says any more
// that they are missing, and no merge waits for them. They are a repository's, of the event
// with the sequence Seq unless that is 0, of the workflow file Path unless it is "", and
// those that weren't started for the reason of the name Reason, and for no other, unless it
// is "".
//
// Standing true is of those to come too, for a Path or a Reason, until the same with
// Standing false ends it.
type WorkflowRunsDismissed struct {
	Repo     string `json:"repo"`
	Seq      int64  `json:"seq,omitempty"`
	Path     string `json:"path,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Standing *bool  `json:"standing,omitempty"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunsDismissed) EventType() eventlog.Type { return TypeWorkflowRunsDismissed }

// Unstepped implements eventlog.Unstepped: it isn't a GitHub write.
func (WorkflowRunsDismissed) Unstepped() {}

// Valid is what is wrong with the dismissal itself.
func (p WorkflowRunsDismissed) Valid() error {
	if p.Standing != nil && (p.Seq != 0 || p.Path == "" && p.Reason == "") {
		return fmt.Errorf("%w: a standing dismissal is of a path, a reason or both, and of no event: to have a repository start no runs at all, say so with a %s", eventlog.ErrInvalid, orgdomain.TypeWorkflowRunsSet)
	}
	if known := missingReasons(); p.Reason != "" && !known[p.Reason] {
		return fmt.Errorf("%w: no run isn't started for a reason named %q, want one of %s", eventlog.ErrInvalid, p.Reason, strings.Join(slices.Sorted(maps.Keys(known)), ", "))
	}
	return nil
}

// StandingDismissal is a dismissal of the runs of a repository that can't be started, from
// the event Since on: of the workflow file Path unless it is "", and for the reason Reason
// alone unless it is "".
type StandingDismissal struct {
	Repo, Path, Reason string
	Since              int64
	// Dismissed is how many it dismissed, those of the event itself too.
	Dismissed int
}

// missingReasons are the names of the reasons for which a run isn't started
// (NotStarted.Why): those of a file, and those of what triggered it.
func missingReasons() map[string]bool {
	out := map[string]bool{
		"approval-needed": true, "event-unbuilt": true, "event-unclear": true, "run-refused": true, "runs-too-many": true,
		workflowfile.ErrPattern.Error(): true, workflowfile.ErrSchedule.Error(): true, "schedules-too-many": true, "rename-unclear": true,
	}
	for _, r := range workflowfile.Reasons() {
		out[string(r)] = true
	}
	for _, r := range workflowplan.Reasons() {
		out[string(r)] = true
	}
	return out
}

// Reasons are the names in Why, which has each beside where it is and in words.
func (n NotStarted) Reasons() []string {
	known, out := missingReasons(), make([]string, 0, len(n.Why))
	for _, why := range n.Why {
		for part := range strings.SplitSeq(why, ": ") {
			if known[part] {
				if !slices.Contains(out, part) {
					out = append(out, part)
				}
				break
			}
		}
	}
	return out
}

// Of says that the dismissal is of a run that wasn't started: for a reason, of one that nothing
// else keeps from being started.
func (p WorkflowRunsDismissed) Of(n NotStarted) bool {
	return (p.Seq == 0 || p.Seq == n.Seq) && (p.Path == "" || p.Path == n.Path) && (p.Reason == "" || slices.Equal(n.Reasons(), []string{p.Reason}))
}
