package twin

import (
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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

// Actions reads it. It is the log's domains' to say, as it is of the twin and not of GitHub.
func (t *Twin) Actions() (Actions, error) {
	var out Actions
	err := t.Exclusive(func() error {
		for _, d := range t.held.Domains() {
			switch d := d.(type) {
			case *orgdomain.Domain:
				out.Starts, out.Repositories = d.RunsSwitch()
			case *prdomain.Domain:
				out.NotStarted, out.Standing = d.AllNotStarted(), d.StandingDismissals()
			}
		}
		return nil
	})
	if err != nil {
		return Actions{}, fmt.Errorf("workflow runs: %w", err)
	}
	return out, nil
}

// RunnerRules are the methods of control.RunnersPath: rules that run GitHub Actions' jobs
// (docs/actions.md#rules-that-run-jobs).
func (t *Twin) RunnerRules() (map[string]http.HandlerFunc, error) {
	return control.Runners[prdomain.JobOutcome](t.Shell, t.held, `{"conclusion": "failure", "log": "FAIL\n"}`)
}

// notStarted are a repository's runs that weren't started, for the lists that would have
// them (prproj.Reader.KnowNotStarted).
func (t *Twin) notStarted(repo string) []prdomain.NotStarted {
	for _, d := range t.held.Domains() {
		if pulls, ok := d.(*prdomain.Domain); ok {
			return pulls.NotStarted(repo)
		}
	}
	return nil
}
