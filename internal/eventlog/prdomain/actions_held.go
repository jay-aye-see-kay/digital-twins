package prdomain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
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

// heldRuns are the runs of one event.
type heldRuns struct {
	of   int64
	due  time.Time
	runs []heldRun
}

type heldRun struct {
	trigger

	at workflowAt
	// told is that somebody told of the run meanwhile.
	told bool
}

// holds says that a trigger's runs wait. A dispatch's don't, as its answer can name the run,
// nor a schedule's, whose time is its own.
func (d *Domain) holds(t trigger) bool {
	switch t.event {
	case workflowfile.EventDispatch, workflowfile.EventRepoDispatch, workflowfile.EventSchedule:
		return false
	}
	return d.org.RunDelay() > 0
}

// hold keeps a workflow's run for later, if it is for the trigger.
func (d *Domain) hold(ev eventlog.Event, t trigger, at workflowAt) {
	listens, err := t.listens(at.on)
	if err == nil && !listens && (len(at.unread) == 0 || !t.mayListen(at.readFile, at.unread[0].Reason.Whose())) {
		return
	}
	t.admits = func(workflowfile.Trigger) (bool, error) { return listens, err }
	if t.known != nil {
		known := t.known() // which a workflow and its run add to
		t.known = func() map[string]workflowplan.Value { return maps.Clone(known) }
	}
	if n := len(d.later); n == 0 || d.later[n-1].of != ev.Seq {
		d.later = append(d.later, heldRuns{of: ev.Seq, due: ev.At.Add(d.org.RunDelay())})
	}
	last := &d.later[len(d.later)-1]
	last.runs = append(last.runs, heldRun{trigger: t, at: at})
}

func (d *Domain) heldAt(of int64) int {
	return slices.IndexFunc(d.later, func(h heldRuns) bool { return h.of == of })
}

// release starts the runs of an event whose time has come, of the workflows that are still on.
func (d *Domain) release(ev eventlog.Event, p WorkflowRunsDue) {
	i := d.heldAt(p.Of)
	runs := d.later[i].runs
	d.later = slices.Delete(d.later, i, i+1)
	for _, r := range runs {
		rs := r.rs
		wf := rs.checks().workflow(r.at.path)
		if r.told || d.current(rs.fullName) != rs || !d.org.StartsRuns(rs.fullName) || wf != nil && wf.disabled {
			continue
		}
		d.startFile(ev, r.trigger, r.at)
	}
}

// toldHeld has a run that somebody tells of not be started as well.
func (d *Domain) toldHeld(rs *repoState, p WorkflowRunRequested) {
	for _, h := range d.later {
		for i, r := range h.runs {
			if r.rs == rs && !r.told && (runKey{r.at.path, r.event, r.sha, r.branch}) == p.key() {
				h.runs[i].told = true
				return
			}
		}
	}
}

// wakeHeld offers the runs that wait (Domain.Wake).
func (d *Domain) wakeHeld(offer func(time.Time, eventlog.Draft)) {
	for _, h := range d.later {
		offer(h.due, eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: WorkflowRunsDue{Of: h.of}})
	}
}

func (p WorkflowRunsDue) check(d *Domain, ev eventlog.Event) error {
	if !orgdomain.IsActions(ev.Actor) {
		return fmt.Errorf("%w: a %s by %q: only %s makes one", eventlog.ErrNotAllowed, ev.Type(), ev.Actor, orgdomain.ActionsBot)
	}
	i := d.heldAt(p.Of)
	if i < 0 {
		return fmt.Errorf("%w: %w: event %d", eventlog.ErrReference, errNoneHeld, p.Of)
	}
	if due := d.later[i].due; ev.At.Before(due) {
		return fmt.Errorf("%w: the workflow runs of event %d aren't due before %s", eventlog.ErrInvalid, p.Of, due.Format(time.RFC3339))
	}
	return nil
}

var errNoneHeld = errors.New("no workflow runs wait for their time")

func (WorkflowRunsDue) apply(*Domain, eventlog.Event) {}
