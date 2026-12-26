package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// The harness's words on the workflow runs that the twin starts.
const (
	// TypeWorkflowRunsSet is whether it does.
	TypeWorkflowRunsSet eventlog.Type = "workflow_runs_set"
	// TypeWorkflowRunsDismissed is that some it couldn't start don't matter.
	TypeWorkflowRunsDismissed eventlog.Type = "workflow_runs_dismissed"
)

func workflowRunsPayloads() []eventlog.Payload {
	return []eventlog.Payload{WorkflowRunsSet{}, WorkflowRunsDismissed{}}
}

// WorkflowRunsSet is the harness's switch of the runs that the twin starts by itself from a
// repository's workflow files (docs/actions.md#the-switch): for one repository, or without
// Repo for the whole twin. A repository's own holds, whichever was said last. It is on until
// somebody says otherwise, but for a fork's, as on GitHub "Workflows don't run in forked
// repositories by default".
//
// It is about what comes after it: a run that was started goes on. One that somebody tells
// of (workflow_run_requested) is taken either way. Turned off, it dismisses the runs that
// couldn't be started where it now is off (WorkflowRunsDismissed).
type WorkflowRunsSet struct {
	Repo  string `json:"repo,omitempty"`
	Start bool   `json:"start"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunsSet) EventType() eventlog.Type { return TypeWorkflowRunsSet }

// Unstepped implements eventlog.Unstepped: a setting isn't a GitHub write.
func (WorkflowRunsSet) Unstepped() {}

func (p WorkflowRunsSet) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) says whether the twin starts workflow runs, not %q", eventlog.ErrNotAllowed, HarnessActor, ev.Actor)
	}
	if p.Repo == "" {
		return nil
	}
	_, err := d.repo(p.Repo)
	return err
}

func (p WorkflowRunsSet) apply(d *Domain, ev eventlog.Event) {
	if p.Repo == "" {
		d.noRuns = !p.Start
	} else {
		d.repos[fold(p.Repo)].startsRuns = &p.Start
	}
	if !p.Start && d.dismissRuns != nil {
		d.dismissRuns(ev, "", 0, "")
	}
}

// WorkflowRunsDismissed is the harness saying that workflow runs which the twin couldn't
// start (docs/actions.md#a-run-that-isnt-started) don't matter to it: nothing says any more
// that they are missing, and no merge waits for them. They are a repository's, of the event
// with the sequence Seq unless that is 0, and of the workflow file Path unless it is "".
type WorkflowRunsDismissed struct {
	Repo string `json:"repo"`
	Seq  int64  `json:"seq,omitempty"`
	Path string `json:"path,omitempty"`
}

// EventType implements eventlog.Payload.
func (WorkflowRunsDismissed) EventType() eventlog.Type { return TypeWorkflowRunsDismissed }

// Unstepped implements eventlog.Unstepped: it isn't a GitHub write.
func (WorkflowRunsDismissed) Unstepped() {}

func (p WorkflowRunsDismissed) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) dismisses workflow runs that weren't started, not %q", eventlog.ErrNotAllowed, HarnessActor, ev.Actor)
	}
	if _, err := d.repo(p.Repo); err != nil {
		return err
	}
	if d.notStarted != nil && d.notStarted(p.Repo, p.Seq, p.Path) == 0 {
		return fmt.Errorf("%w: a workflow run of %s that wasn't started, of event %d (0 for any) and file %q (none for any)", eventlog.ErrReference, p.Repo, p.Seq, p.Path)
	}
	return nil
}

func (p WorkflowRunsDismissed) apply(d *Domain, ev eventlog.Event) {
	if d.dismissRuns != nil {
		d.dismissRuns(ev, p.Repo, p.Seq, p.Path)
	}
}

// KnowRunsNotStarted gives the domain what it asks of the workflow runs that couldn't be
// started, which the pull request domain keeps: how many a dismissal is of, and to forget
// them. repo "" is every repository that starts none any more.
func (d *Domain) KnowRunsNotStarted(count func(repo string, seq int64, path string) int, dismiss func(ev eventlog.Event, repo string, seq int64, path string)) {
	d.notStarted, d.dismissRuns = count, dismiss
}

// StartsRuns says whether the twin starts workflow runs in a repository by itself.
func (d *Domain) StartsRuns(fullName string) bool {
	r := d.repos[fold(fullName)]
	switch {
	case r == nil:
		return false
	case r.startsRuns != nil:
		return *r.startsRuns
	}
	return !d.noRuns && r.parent == ""
}

// RunsSwitch is what the harness said of starting runs: for the whole twin, and of the
// repositories it named, by name.
func (d *Domain) RunsSwitch() (start bool, repos map[string]bool) {
	repos = map[string]bool{}
	for _, r := range d.repos {
		if r.startsRuns != nil {
			repos[r.fullName()] = *r.startsRuns
		}
	}
	return !d.noRuns, repos
}

// runsUnless is what a repository's creation says of the switch.
func (r *repo) runsUnless(no bool) {
	if no {
		r.startsRuns = new(bool)
	}
}
