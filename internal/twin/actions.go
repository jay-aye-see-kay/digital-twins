package twin

import (
	"context"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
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

// Actions reads it. Only use it inside Exclusive.
func (t *Twin) Actions(ctx context.Context) Actions {
	db := t.state.Read(ctx)
	starts, repos := orgdb.RunSwitches(db)
	return Actions{Starts: starts, Repositories: repos, NotStarted: prdb.NotStarted(db), Standing: prdb.StandingDismissals(db)}
}

// RunnerRules are the endpoints of control.RunnersPath: rules that run GitHub Actions' jobs
// (docs/actions.md#rules-that-run-jobs).
func (t *Twin) RunnerRules() map[string]http.HandlerFunc {
	return control.Runners(t.Shell, `{"conclusion": "failure", "log": "FAIL\n"}`, prdb.RuleHeld)
}
