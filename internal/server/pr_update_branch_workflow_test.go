package server

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerUpdatesPullRequestBranch is an ordinary client workflow over
// the real HTTP server (not a fidelity recording), as a bot keeping pull
// requests current uses octokit's pulls.updateBranch: alice reads her
// acme/api#7, whose main has moved on, and asks for its branch to be
// updated with a stale expected_head_sha (422, nothing changes), then with
// the head she read (202). The head is then a merge commit of the old head
// and main everywhere a consumer looks: pulls/get's head.sha, the pull
// request's commits (the merge commit last), the head branch's ref, and
// GraphQL's headRefOid.
//
// Sources: "Update a pull request branch" (202 message and url;
// expected_head_sha's 422),
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#update-a-pull-request-branch;
// PullRequest.headRefOid,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
func TestConsumerUpdatesPullRequestBranch(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)

	pr := alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)
	head, _ := pr["head"].(map[string]any)
	before, _ := head["sha"].(string)
	branch, _ := head["ref"].(string)
	main := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	mainSHA, _ := main["object"].(map[string]any)["sha"].(string)
	stale := "0000000000000000000000000000000000000000"
	if r := alice.do(http.MethodPut, pull7+"/update-branch", `{"expected_head_sha":"`+stale+`"}`); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("a stale expected_head_sha: %d %s", r.status, r.body)
	}
	accepted := alice.object(alice.do(http.MethodPut, pull7+"/update-branch", `{"expected_head_sha":"`+before+`"}`), http.StatusAccepted)
	if accepted["message"] != "Updating pull request branch." || accepted["url"] != "https://github.com/repos/acme/api/pulls/7" {
		t.Errorf("the 202: %v", accepted)
	}

	pr = alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)
	head, _ = pr["head"].(map[string]any)
	after, _ := head["sha"].(string)
	if after == before || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(after) {
		t.Fatalf("the head after the update: %q (before %q)", after, before)
	}
	c := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/commits/"+after, ""), http.StatusOK)
	parents, _ := c["parents"].([]any)
	if len(parents) != 2 || parents[0].(map[string]any)["sha"] != before || parents[1].(map[string]any)["sha"] != mainSHA { //nolint:forcetypeassert // parents are objects
		t.Errorf("the merge commit's parents: %v, want %s and main %s", parents, before, mainSHA)
	}
	commits := alice.list(alice.do(http.MethodGet, pull7+"/commits?per_page=100", ""))
	if len(commits) == 0 || commits[len(commits)-1]["sha"] != after {
		t.Errorf("the pull request's commits don't end with the merge commit %s: %d commits", after, len(commits))
	}
	ref := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/"+branch, ""), http.StatusOK)
	if o, _ := ref["object"].(map[string]any); o["sha"] != after {
		t.Errorf("%s after the update: %v, want %s", branch, ref, after)
	}
	var data struct {
		Repository struct{ PullRequest struct{ HeadRefOid string } }
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { headRefOid } } }`, &data)
	if got := data.Repository.PullRequest.HeadRefOid; got != after {
		t.Errorf("GraphQL's headRefOid %s, want %s", got, after)
	}
}

// TestConsumerMergesPullRequestAsync is an ordinary client workflow over
// the real HTTP server, as a merge bot uses octokit's pulls.mergeAsync and
// polls pulls.getMergeAsyncResult: bob approves alice's acme/api#7, alice
// asks for its merge (202 "pending" with a UUID), polls the UUID until it
// isn't pending (at once: the twin merges in the request's write) and reads
// "merged" with a sha that is pulls/get's merge_commit_sha, main's ref and
// GraphQL's mergeCommit. Asking again is the "already merged" 200.
//
// Sources: "Merge a pull request asynchronously" and "Get the result of an
// asynchronous merge request",
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#merge-a-pull-request-asynchronously.
func TestConsumerMergesPullRequestAsync(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)
	bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)

	asked := alice.object(alice.do(http.MethodPut, pull7+"/merge-async", `{"merge_method":"merge"}`), http.StatusAccepted)
	details, _ := asked["details"].(map[string]any)
	uuid, _ := details["uuid"].(string)
	if asked["status"] != "pending" || uuid == "" || details["merge_method"] != "merge" {
		t.Fatalf("the 202: %v", asked)
	}
	var result map[string]any
	for range 10 {
		result = alice.object(alice.do(http.MethodGet, pull7+"/merge-async/"+uuid, ""), http.StatusOK)
		if result["status"] != "pending" && result["status"] != "enqueued" {
			break
		}
	}
	details, _ = result["details"].(map[string]any)
	commit, _ := details["sha"].(string)
	if result["status"] != "merged" || len(commit) != 40 {
		t.Fatalf("the result: %v", result)
	}
	pr := alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)
	if pr["merged"] != true || pr["merge_commit_sha"] != commit {
		t.Errorf("#7 after the merge: merged %v merge_commit_sha %v, want %s", pr["merged"], pr["merge_commit_sha"], commit)
	}
	ref := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	if o, _ := ref["object"].(map[string]any); o["sha"] != commit {
		t.Errorf("main after the merge: %v, want %s", ref, commit)
	}
	bob.mergedInGraphQL(commit)
	again := alice.object(alice.do(http.MethodPut, pull7+"/merge-async", ""), http.StatusOK)
	if d, _ := again["details"].(map[string]any); again["status"] != "merged" || d["sha"] != commit {
		t.Errorf("asking again: %v", again)
	}
}
