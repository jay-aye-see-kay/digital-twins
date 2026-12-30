package twin

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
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

// Actions reads it. The state has none of it yet: tasks/ready/406-actions-runs.md.
func (*Twin) Actions() (Actions, error) {
	return Actions{}, fmt.Errorf("%w: which workflow runs the twin starts (406)", ErrNotYet)
}
