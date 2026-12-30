package graphql

import (
	"context"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// twinNotice is the twin's own word beside GitHub's data, in the answer's extensions as
// `twin`: the workflow runs that GitHub has, or may have, on the commits whose checks or
// merge states were selected, and that the twin couldn't start
// (docs/checks.md#a-check-that-is-missing).
type twinNotice struct {
	MissingRuns []missingRun `json:"missing_runs"`
	See         string       `json:"see"`
}

type missingRun struct {
	Repo    string   `json:"repo"`
	Path    string   `json:"path,omitempty"` // left out where the token may not read it (prproj's missingShown)
	Event   string   `json:"event"`
	SHA     string   `json:"sha"`
	Reasons []string `json:"reasons,omitempty"`
}

// sayMissing adds the notice of what the reads under ctx noted, if the server has them note
// it (prproj.WithMissingRuns).
func sayMissing(ctx context.Context, resp *gqlgen.Response, oc *gqlgen.OperationContext) {
	_, missing := prproj.WithMissingRuns(ctx)
	runs := missing.Runs(selectsAnywhere(oc.Operation.SelectionSet, "mergeStateStatus"))
	if len(runs) == 0 {
		return
	}
	notice := twinNotice{See: "GET /__control/actions"}
	for _, n := range runs {
		notice.MissingRuns = append(notice.MissingRuns, missingRun{n.Repo, n.Path, n.Event, n.SHA, n.Why})
	}
	if resp.Extensions == nil {
		resp.Extensions = map[string]any{}
	}
	resp.Extensions["twin"] = notice
}

// selectsAnywhere says that a selection has a field somewhere in it.
func selectsAnywhere(set ast.SelectionSet, name string) bool {
	for _, f := range fields(set) {
		if f.Name == name || selectsAnywhere(f.SelectionSet, name) {
			return true
		}
	}
	return false
}
