package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerMergesPullRequest is an ordinary client workflow over the real
// HTTP server (not a fidelity recording), as a merge bot uses octokit's
// pulls.merge: alice reads her acme/api#7 and tries to merge it at its head
// SHA, which main's review rule refuses (405) and a stale SHA refuses (409),
// each changing nothing. bob approves; alice merges at the head SHA with a
// title (the first line of its commit's message). The 200's sha is then the merge commit everywhere a syncing
// consumer looks: pulls/get (merged, merge_commit_sha, merged_by), the
// check-if-merged 204, main's ref, the commit's two parents, and GraphQL's
// merged, state and mergeCommit. Merging again answers the same sha.
//
// Sources: "Merge a pull request" (200 sha, merged, message; 405 not
// mergeable; 409 head modified),
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#merge-a-pull-request;
// "Check if a pull request has been merged" (204/404),
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#check-if-a-pull-request-has-been-merged;
// PullRequest.merged, mergeCommit,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
func TestConsumerMergesPullRequest(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)

	pr := alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)
	head, _ := pr["head"].(map[string]any)
	sha, _ := head["sha"].(string)
	if pr["merged"] != false || pr["state"] != "open" || sha == "" {
		t.Fatalf("#7 before the merge: %v", pr)
	}
	if r := alice.do(http.MethodGet, pull7+"/merge", ""); r.status != http.StatusNotFound {
		t.Fatalf("check-if-merged before: %d", r.status)
	}
	if r := alice.do(http.MethodPut, pull7+"/merge", `{"sha":"`+sha+`"}`); r.status != http.StatusMethodNotAllowed {
		t.Fatalf("merging unapproved: %d %s", r.status, r.body)
	}
	bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	stale := "0000000000000000000000000000000000000000"
	if r := alice.do(http.MethodPut, pull7+"/merge", `{"sha":"`+stale+`"}`); r.status != http.StatusConflict {
		t.Fatalf("merging at a stale sha: %d %s", r.status, r.body)
	}

	merged := alice.object(alice.do(http.MethodPut, pull7+"/merge", `{"sha":"`+sha+`","commit_title":"Add request logging (#7)"}`), http.StatusOK)
	commit, _ := merged["sha"].(string)
	if merged["merged"] != true || merged["message"] != "Pull Request successfully merged" || len(commit) != 40 {
		t.Fatalf("the merge's answer: %v", merged)
	}

	pr = alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)
	by, _ := pr["merged_by"].(map[string]any)
	if pr["merged"] != true || pr["state"] != "closed" || pr["merge_commit_sha"] != commit || by["login"] != "alice" {
		t.Errorf("#7 after the merge: merged %v state %v merge_commit_sha %v merged_by %v", pr["merged"], pr["state"], pr["merge_commit_sha"], by)
	}
	if r := alice.do(http.MethodGet, pull7+"/merge", ""); r.status != http.StatusNoContent {
		t.Errorf("check-if-merged after: %d", r.status)
	}
	ref := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	if obj, _ := ref["object"].(map[string]any); obj["sha"] != commit {
		t.Errorf("main after the merge: %v, want %s", ref, commit)
	}
	c := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/commits/"+commit, ""), http.StatusOK)
	msg, _ := c["message"].(string)
	if parents, _ := c["parents"].([]any); !strings.HasPrefix(msg, "Add request logging (#7)\n\n") || len(parents) != 2 {
		t.Errorf("the merge commit: message %q, parents %v", c["message"], c["parents"])
	}

	bob.mergedInGraphQL(commit)
	if again := alice.object(alice.do(http.MethodPut, pull7+"/merge", ""), http.StatusOK); again["sha"] != commit {
		t.Errorf("merging again: %v", again)
	}
}

// mergedInGraphQL checks that acme/api#7 reads merged in GraphQL, with
// commit its merge commit.
func (c lifecycleClient) mergedInGraphQL(commit string) {
	c.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				Merged      bool
				State       string
				MergeCommit struct{ Oid string }
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { merged state mergeCommit { oid } } } }`, &data)
	if got := data.Repository.PullRequest; !got.Merged || got.State != "MERGED" || got.MergeCommit.Oid != commit {
		c.t.Errorf("#7 in GraphQL: %+v, want merge commit %s", got, commit)
	}
}
