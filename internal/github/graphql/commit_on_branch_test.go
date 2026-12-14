package graphql

import (
	"fmt"
	"testing"
)

// TestCreateCommitOnBranch (card 111): a file added and one deleted on a
// branch made at main, authored by the viewer and committed by GitHub, with
// the refusals the twin knows.
func TestCreateCommitOnBranch(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { id ref(qualifiedName: "refs/heads/main") { target { oid ... on Commit { tree { entries { name } } } } } } }`).Data)["repository"])
	repo, target := str(r["id"]), obj(obj(r["ref"])["target"])
	main := str(target["oid"])
	entries, _ := obj(target["tree"])["entries"].([]any)
	gone := str(obj(entries[0])["name"])
	f.ask("bob", fmt.Sprintf(`mutation { createRef(input: {repositoryId: %q, name: "refs/heads/gql/commit", oid: %q}) { ref { id } } }`, repo, main))

	commit := func(head, changes string) string {
		return fmt.Sprintf(`mutation { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/api", branchName: "gql/commit"}, expectedHeadOid: %q, message: {headline: "Add notes", body: "Two lines."}%s}) { commit { oid message author { name } committer { name email } parents(first: 1) { nodes { oid } } tree { entries { name object { ... on Blob { text } } } } } ref { name } } }`, head, changes)
	}
	changes := fmt.Sprintf(`, fileChanges: {additions: [{path: "NOTES.md", contents: "aGkK"}], deletions: [{path: %q}]}`, gone)
	f.ask("dana", commit(main, changes)).wantError(t, "FORBIDDEN", `["createCommitOnBranch"]`, "dana does not have the correct permissions to execute `CreateCommitOnBranch`")
	got := obj(obj(f.ask("bob", commit(main, changes)).Data)["createCommitOnBranch"])
	c := obj(got["commit"])
	parents, _ := obj(c["parents"])["nodes"].([]any)
	if c["message"] != "Add notes\n\nTwo lines." || len(parents) != 1 || obj(parents[0])["oid"] != main ||
		obj(c["committer"])["email"] != "noreply@github.com" || obj(got["ref"])["name"] != "gql/commit" {
		t.Errorf("the commit: %v", got)
	}
	names := map[string]any{}
	after, _ := obj(c["tree"])["entries"].([]any)
	for _, e := range after {
		names[str(obj(e)["name"])] = obj(obj(e)["object"])["text"]
	}
	if _, kept := names[gone]; kept || names["NOTES.md"] != "hi\n" {
		t.Errorf("the commit's tree: %v", names)
	}
	tip := obj(obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "refs/heads/gql/commit") { target { oid } } } }`).Data)["repository"])["ref"])
	if obj(tip["target"])["oid"] != c["oid"] {
		t.Errorf("gql/commit after the commit: %v, the commit %v", tip, c["oid"])
	}
	f.ask("bob", commit(main, changes)).wantError(t, "NOT_IMPLEMENTED", `["createCommitOnBranch"]`, "not implemented: Mutation.createCommitOnBranch whose expectedHeadOid isn't the branch's head")
	f.ask("bob", commit(str(c["oid"]), `, fileChanges: {deletions: [{path: "no-such.md"}]}`)).wantError(t, "NOT_IMPLEMENTED", `["createCommitOnBranch"]`, "not implemented: Mutation.createCommitOnBranch that the twin doesn't model (docs/domain-git.md#contents)")
}
