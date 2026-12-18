package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestGraphQLMergeMutationsReadBackAcrossAPIs (card 124): alice brings
// acme/api#7 up to date with updatePullRequestBranch, bob approves it, she
// squashes it with mergePullRequest and reverts it with revertPullRequest.
// After each step REST reads what GraphQL answered, and the pull requests,
// their commits and files, and the repository's refs, branches, commits and
// pull requests agree through both APIs for every kind of viewer.
func TestGraphQLMergeMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	who := []string{"owen", "alice", "dana", "erin", ""}
	id := str(obj(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).data["repository"])["pullRequest"])["id"])

	up := w.lifecycleMutation("updatePullRequestBranch", fmt.Sprintf(`pullRequestId: %q`, id), `headRefOid`)
	if head := obj(w.send("update", http.MethodGet, "/repos/acme/api/pulls/7", "", http.StatusOK)["head"])["sha"]; up["headRefOid"] != head {
		t.Errorf("updated: GraphQL %v, REST %v", up["headRefOid"], head)
	}
	for _, e := range []string{"pull request", "pull request commits", "pull request files"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
	}

	if r := w.cl.send(http.MethodPost, "/repos/acme/api/pulls/7/reviews", viewerNamed("bob").Token, "", `{"event":"APPROVE"}`); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.raw)
	}
	merged := w.lifecycleMutation("mergePullRequest", fmt.Sprintf(`pullRequestId: %q, mergeMethod: SQUASH, commitHeadline: "Add request logging (#7)"`, id), `merged mergeCommit { oid }`)
	rest := w.send("merge", http.MethodGet, "/repos/acme/api/pulls/7", "", http.StatusOK)
	if merged["merged"] != true || rest["merged"] != true || rest["merge_commit_sha"] != obj(merged["mergeCommit"])["oid"] {
		t.Errorf("merged: GraphQL %v, REST %v", merged, rest["merge_commit_sha"])
	}
	for _, e := range []string{"pull request", "pull request as an issue"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
	}

	g := w.cl.graphql(w.alice, fmt.Sprintf(`mutation { revertPullRequest(input: {pullRequestId: %q}) { revertPullRequest { number headRefName headRefOid } } }`, id))
	if len(g.errors) > 0 {
		t.Fatalf("revertPullRequest: %s", g.raw)
	}
	rv := obj(obj(g.data["revertPullRequest"])["revertPullRequest"])
	n := fmt.Sprint(rv["number"])
	rest = w.send("revert", http.MethodGet, "/repos/acme/api/pulls/"+n, "", http.StatusOK)
	if head := obj(rest["head"]); head["ref"] != rv["headRefName"] || head["sha"] != rv["headRefOid"] {
		t.Errorf("reverted: GraphQL %v, REST %v", rv, head)
	}
	for _, e := range []string{"pull request", "pull request commits", "pull request files"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#"+n, who...)
	}
	for _, e := range []string{"repository pull requests", "repository refs", "repository branches", "repository commits"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api", who...)
	}
}
