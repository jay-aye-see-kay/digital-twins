package twin

import (
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Actions is what the control plane shows of the workflow runs that the twin starts.
type Actions struct {
	// Starts is whether it does, and Repositories those the harness said something else of.
	Starts       bool
	Repositories map[string]bool
	// NotStarted are the runs it couldn't start, and Standing what the harness dismisses of
	// those to come.
	NotStarted []prdomain.NotStarted
	Standing   []prdomain.StandingDismissal
}

// Actions reads it. The rows have the first three (run_switches, runs_not_started), and what the
// harness dismisses of those to come is still to be kept: tasks/ready/406-actions-runs.md.
func (*Twin) Actions() (Actions, error) {
	return Actions{}, fmt.Errorf("%w: which workflow runs the twin starts (406)", ErrNotYet)
}

// RunnerRules are the methods of control.RunnersPath: rules that run GitHub Actions' jobs
// (docs/actions.md#rules-that-run-jobs).
func (t *Twin) RunnerRules() map[string]http.HandlerFunc {
	return control.Runners(t.Shell, t.state, `{"conclusion": "failure", "log": "FAIL\n"}`, prproj.RuleHeld(t.bytes))
}
