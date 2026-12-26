package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TypeWorkflowRunsSet is the harness saying whether the twin starts workflow runs.
const TypeWorkflowRunsSet eventlog.Type = "workflow_runs_set"

func workflowRunsPayloads() []eventlog.Payload { return []eventlog.Payload{WorkflowRunsSet{}} }

// WorkflowRunsSet is the harness's switch of the runs that the twin starts by itself from a
// repository's workflow files (docs/actions.md#the-switch): for one repository, or without
// Repo for the whole twin. A repository's own holds, whichever was said last. It is on until
// somebody says otherwise, but for a fork's, as on GitHub "Workflows don't run in forked
// repositories by default".
//
// It is about what comes after it: a run that was started goes on. One that somebody tells
// of (workflow_run_requested) is taken either way.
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

func (p WorkflowRunsSet) apply(d *Domain, _ eventlog.Event) {
	if p.Repo == "" {
		d.noRuns = !p.Start
		return
	}
	d.repos[fold(p.Repo)].startsRuns = &p.Start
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
