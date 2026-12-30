package twin

import (
	"context"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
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

// Actions reads it.
func (t *Twin) Actions(ctx context.Context) (out Actions, err error) {
	err = t.Exclusive(func() error {
		return t.state.Ask(ctx, func(db projection.DB) error {
			out.Starts, out.Repositories = orgproj.RunSwitches(db)
			out.NotStarted, out.Standing = prproj.NotStarted(db), prproj.StandingDismissals(db)
			return nil
		})
	})
	return out, err //nolint:wrapcheck // it says what it is
}

// RunnerRules are the endpoints of control.RunnersPath: rules that run GitHub Actions' jobs
// (docs/actions.md#rules-that-run-jobs).
func (t *Twin) RunnerRules() map[string]http.HandlerFunc {
	return control.Runners(t.Shell, t.state, `{"conclusion": "failure", "log": "FAIL\n"}`, prproj.RuleHeld)
}
