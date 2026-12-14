package graphql

import (
	"fmt"
	"testing"
)

// TestMergeBranch (card 110): fix-typo merged into a branch made at main,
// as REST's POST /merges does it, with the refusals the twin knows.
func TestMergeBranch(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { id ref(qualifiedName: "refs/heads/main") { target { oid } } } }`).Data)["repository"])
	repo, main := str(r["id"]), str(obj(obj(r["ref"])["target"])["oid"])
	f.ask("bob", fmt.Sprintf(`mutation { createRef(input: {repositoryId: %q, name: "refs/heads/gql/side", oid: %q}) { ref { id } } }`, repo, main))

	merge := func(head, extra string) string {
		return fmt.Sprintf(`mutation { mergeBranch(input: {repositoryId: %q, base: "gql/side", head: %q%s}) { mergeCommit { oid message parents(first: 2) { nodes { oid } } } } }`, repo, head, extra)
	}
	f.ask("dana", merge("fix-typo", "")).wantError(t, "FORBIDDEN", `["mergeBranch"]`, "dana does not have the correct permissions to execute `MergeBranch`")
	got := obj(obj(f.ask("bob", merge("fix-typo", `, commitMessage: "Take the fix"`)).Data)["mergeBranch"])
	c := obj(got["mergeCommit"])
	parents, _ := obj(c["parents"])["nodes"].([]any)
	if c["message"] != "Take the fix" || len(parents) != 2 || obj(parents[0])["oid"] != main {
		t.Errorf("the merge: %v", got)
	}
	tip := obj(obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "refs/heads/gql/side") { target { oid } } } }`).Data)["repository"])["ref"])
	if obj(tip["target"])["oid"] != c["oid"] {
		t.Errorf("gql/side after the merge: %v, the merge %v", tip, c["oid"])
	}
	f.ask("bob", merge("fix-typo", "")).wantError(t, "NOT_IMPLEMENTED", `["mergeBranch"]`, "not implemented: Mutation.mergeBranch with nothing to merge")
	f.ask("bob", merge("no-such", "")).wantError(t, "NOT_IMPLEMENTED", `["mergeBranch"]`, "not implemented: Mutation.mergeBranch of a head that isn't there")
	f.ask("bob", merge("fix-typo", `, authorEmail: "bob@acme.test"`)).wantError(t, "NOT_IMPLEMENTED", `["mergeBranch"]`, "not implemented: Mutation.mergeBranch with an authorEmail")
}
