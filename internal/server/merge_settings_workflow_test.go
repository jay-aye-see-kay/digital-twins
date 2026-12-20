package server

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerFollowsSquashOnlyPolicy is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): owen makes acme/api
// squash-only, with the pull request's title and description as the squash
// commit's, through octokit's repos.update. A merge bot reads the policy
// from GraphQL (mergeCommitAllowed, squashMergeAllowed, rebaseMergeAllowed)
// and the text it would write (viewerMergeHeadlineText and
// viewerMergeBodyText), finds a merge commit refused (405) with nothing
// changed, and squashes #7: the squash commit has one parent and the text
// the bot was shown.
//
// Sources: "Update a repository" (allow_merge_commit, allow_squash_merge,
// allow_rebase_merge, squash_merge_commit_title and _message),
// https://docs.github.com/en/rest/repos/repos?apiVersion=2022-11-28#update-a-repository;
// "Merge a pull request" (405),
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#merge-a-pull-request;
// Repository.squashMergeAllowed and PullRequest.viewerMergeHeadlineText,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
// The 405's words and the squash text's " (#7)" are believed, not captured.
func TestConsumerFollowsSquashOnlyPolicy(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	owen, bob := alice, alice
	owen.token, bob.token = world.Token(world.Owner), world.Token(world.Bob)

	repo := owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_merge_commit":false,"allow_rebase_merge":false,
		"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY"}`), http.StatusOK)
	if repo["allow_merge_commit"] != false || repo["allow_rebase_merge"] != false || repo["allow_squash_merge"] != true {
		t.Fatalf("the policy: %v", repo)
	}
	var data struct {
		Repository struct {
			MergeCommitAllowed, SquashMergeAllowed, RebaseMergeAllowed bool
			PullRequest                                                struct {
				Title, Body                                  string
				ViewerMergeHeadlineText, ViewerMergeBodyText string
			}
		}
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed
		pullRequest(number:7) { title body viewerMergeHeadlineText(mergeType: SQUASH) viewerMergeBodyText(mergeType: SQUASH) } } }`, &data)
	r, p := data.Repository, data.Repository.PullRequest
	if r.MergeCommitAllowed || !r.SquashMergeAllowed || r.RebaseMergeAllowed || p.ViewerMergeHeadlineText != p.Title+" (#7)" || p.ViewerMergeBodyText != p.Body {
		t.Fatalf("the policy in GraphQL: %+v", data)
	}

	bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	refused := alice.object(alice.do(http.MethodPut, pull7+"/merge", `{"merge_method":"merge"}`), http.StatusMethodNotAllowed)
	if refused["message"] != "Merge commits are not allowed on this repository." {
		t.Errorf("the merge commit's refusal: %v", refused)
	}
	if pr := alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK); pr["merged"] != false {
		t.Fatalf("#7 after the refusal: %v", pr["merged"])
	}

	merged := alice.object(alice.do(http.MethodPut, pull7+"/merge", `{"merge_method":"squash"}`), http.StatusOK)
	sha, _ := merged["sha"].(string)
	c := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/commits/"+sha, ""), http.StatusOK)
	if parents, _ := c["parents"].([]any); c["message"] != p.ViewerMergeHeadlineText+"\n\n"+p.ViewerMergeBodyText || len(parents) != 1 {
		t.Errorf("the squash commit: message %q, parents %v", c["message"], c["parents"])
	}
}
