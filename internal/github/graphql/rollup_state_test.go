package graphql

import (
	"fmt"
	"testing"
)

// A rollup with an unsettled state still serves contexts. A selection of
// PullRequest.state on the same Node interface must not trigger the refusal.
func TestRollupStateSelectionOnNodes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	postStatus(f, head, "ci/deploy", "error")
	checkRun(f, "acme/api", head, "e2e", `,"conclusion":"failure"`)

	r := f.ask("dana", `{ `+rollupOf3+`id statusCheckRollup { id } } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("looking up IDs: %s", r.Raw)
	}
	pr := obj(obj(obj(r.Data)["repository"])["pullRequest"])
	pullID, rollupID := str(pr["id"]), str(obj(pr["statusCheckRollup"])["id"])
	if pullID == "" || rollupID == "" {
		t.Fatalf("missing IDs: %s", r.Raw)
	}

	const fragments = `... on StatusCheckRollup { contexts { checkRunCount } } ... on PullRequest { state }`
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { %s } }`, rollupID, fragments)).
		want(t, `{"node":{"contexts":{"checkRunCount":1}}}`)
	f.ask("dana", fmt.Sprintf(`{ nodes(ids: [%q, %q]) { %s } }`, pullID, rollupID, fragments)).
		want(t, `{"nodes":[{"state":"OPEN"},{"contexts":{"checkRunCount":1}}]}`)

	// Actually asking for rollup state still refuses it. The error belongs to
	// the aliased field, and non-null state bubbles only to the list element.
	r = f.ask("dana", fmt.Sprintf(`{ nodes(ids: [%q, %q]) { ... on PullRequest { state } ... on StatusCheckRollup { verdict: state } } }`, pullID, rollupID))
	r.wantError(t, "NOT_IMPLEMENTED", `["nodes",1,"verdict"]`,
		"not implemented: StatusCheckRollup.state: not modelled: rollup state: an error status beside another failing context")
	r.wantData(t, `{"nodes":[{"state":"OPEN"},null]}`)
}
