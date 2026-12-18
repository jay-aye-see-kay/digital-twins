package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerMergesOverGraphQL is an ordinary client workflow over the
// real HTTP server (not a fidelity recording), as gh pr merge and gh pr
// update-branch drive a pull request over GraphQL: alice pushes two
// branches and opens a pull request from each; bob approves both over
// REST; alice squashes the first with mergePullRequest at its head, brings
// the second up to date with updatePullRequestBranch, then reverts the
// first with revertPullRequest. After each step a REST consumer reads the
// same pull requests, refs and files.
//
// Sources: the mutations mergePullRequest, updatePullRequestBranch and
// revertPullRequest,
// https://docs.github.com/en/graphql/reference/mutations#mergepullrequest;
// "Get a pull request" and "Check if a pull request has been merged",
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28.
func TestConsumerMergesOverGraphQL(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)

	first, n1, head := openApproved(alice, bob, "gh-merge")
	second, n2, head2 := openApproved(alice, bob, "gh-update")

	var merged struct {
		MergePullRequest struct {
			PullRequest struct {
				Merged      bool
				MergeCommit struct{ Oid string }
			}
		}
	}
	alice.graphql(fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q, mergeMethod: SQUASH, expectedHeadOid: %q}) { pullRequest { merged mergeCommit { oid } } } }`, first, head), &merged)
	sha := merged.MergePullRequest.PullRequest.MergeCommit.Oid
	pull1 := fmt.Sprintf("/repos/acme/api/pulls/%d", n1)
	got := alice.object(alice.do(http.MethodGet, pull1, ""), http.StatusOK)
	if !merged.MergePullRequest.PullRequest.Merged || got["merged"] != true || got["merge_commit_sha"] != sha || asObject(got["merged_by"])["login"] != world.Alice {
		t.Fatalf("REST reads the merge: %v %v %v", got["merged"], got["merge_commit_sha"], got["merged_by"])
	}
	if r := alice.do(http.MethodGet, pull1+"/merge", ""); r.status != http.StatusNoContent {
		t.Errorf("check-if-merged: %d", r.status)
	}
	main := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	if asObject(main["object"])["sha"] != sha {
		t.Errorf("main %v, want the squash %s", main["object"], sha)
	}

	var updated struct {
		UpdatePullRequestBranch struct{ PullRequest struct{ HeadRefOid string } }
	}
	alice.graphql(fmt.Sprintf(`mutation { updatePullRequestBranch(input: {pullRequestId: %q, expectedHeadOid: %q}) { pullRequest { headRefOid } } }`, second, head2), &updated)
	got = alice.object(alice.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/pulls/%d", n2), ""), http.StatusOK)
	if h := updated.UpdatePullRequestBranch.PullRequest.HeadRefOid; h == head2 || asObject(got["head"])["sha"] != h {
		t.Errorf("updated: GraphQL head %s, REST %v", h, asObject(got["head"])["sha"])
	}
	c := alice.object(alice.do(http.MethodGet, "/repos/acme/api/commits/"+updated.UpdatePullRequestBranch.PullRequest.HeadRefOid, ""), http.StatusOK)
	if ps, _ := c["parents"].([]any); len(ps) != 2 || asObject(ps[1])["sha"] != sha {
		t.Errorf("the update's parents: %v", c["parents"])
	}

	revertOverGraphQL(t, alice, first, n1, sha)
}

// revertOverGraphQL reverts the merged pull request first (number n, merged
// as sha) with revertPullRequest and reads the new pull request, its branch
// and its commit back over REST.
func revertOverGraphQL(t *testing.T, alice lifecycleClient, first string, n1 int, sha string) {
	t.Helper()
	var reverted struct {
		RevertPullRequest struct {
			RevertPullRequest struct {
				Number      int
				HeadRefName string
				HeadRefOid  string
			}
		}
	}
	alice.graphql(fmt.Sprintf(`mutation { revertPullRequest(input: {pullRequestId: %q}) { revertPullRequest { number headRefName headRefOid } } }`, first), &reverted)
	rv := reverted.RevertPullRequest.RevertPullRequest
	got := alice.object(alice.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/pulls/%d", rv.Number), ""), http.StatusOK)
	want := fmt.Sprintf("revert-%d-gh-merge", n1)
	if rv.HeadRefName != want || got["state"] != "open" || got["title"] != `Revert "Add gh.txt from gh-merge"` ||
		got["body"] != fmt.Sprintf("Reverts acme/api#%d", n1) || asObject(got["head"])["sha"] != rv.HeadRefOid {
		t.Errorf("the revert: %s %v %v %v", rv.HeadRefName, got["state"], got["title"], got["body"])
	}
	if r := alice.do(http.MethodGet, "/repos/acme/api/contents/gh.txt?ref="+want, ""); r.status != http.StatusNotFound {
		t.Errorf("gh.txt on %s: %d, want gone", want, r.status)
	}
	c := alice.object(alice.do(http.MethodGet, "/repos/acme/api/commits/"+rv.HeadRefOid, ""), http.StatusOK)
	if ps, _ := c["parents"].([]any); len(ps) != 1 || asObject(ps[0])["sha"] != sha {
		t.Errorf("the revert commit's parents: %v", c["parents"])
	}
}

// openApproved has alice push branch and open a pull request from it with
// createPullRequest, which bob approves over REST: its node ID, number and
// head.
func openApproved(alice, bob lifecycleClient, branch string) (string, int, string) {
	alice.t.Helper()
	alice.pushBranch(branch)
	var repo struct{ Repository struct{ ID string } }
	alice.graphql(`{ repository(owner:"acme",name:"api") { id } }`, &repo)
	var created struct {
		CreatePullRequest struct {
			PullRequest struct {
				ID         string
				Number     int
				HeadRefOid string
			}
		}
	}
	alice.graphql(fmt.Sprintf(`mutation { createPullRequest(input: {repositoryId: %q, baseRefName: "main", headRefName: %q, title: "Add gh.txt from %s"}) { pullRequest { id number headRefOid } } }`, repo.Repository.ID, branch, branch), &created)
	pr := created.CreatePullRequest.PullRequest
	pull := fmt.Sprintf("/repos/acme/api/pulls/%d", pr.Number)
	bob.object(bob.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	return pr.ID, pr.Number, pr.HeadRefOid
}
