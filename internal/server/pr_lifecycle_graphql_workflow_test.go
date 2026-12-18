package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerPullRequestLifecycleOverGraphQL is an ordinary client
// workflow over the real HTTP server (not a fidelity recording), as gh's pr
// commands drive a pull request over GraphQL: alice pushes a branch (REST's
// git refs and contents), opens a pull request from it with
// createPullRequest and asks bob with requestReviewsByLogin (gh pr create
// --reviewer), retitles and labels it with updatePullRequest (gh pr edit),
// closes and reopens it (gh pr close, gh pr reopen); bob reviews it over
// REST and alice asks him again with rerequestReviews. After each step a
// REST consumer reads the same pull request.
//
// Sources: the mutations createPullRequest, requestReviewsByLogin,
// updatePullRequest, closePullRequest, reopenPullRequest and
// rerequestReviews,
// https://docs.github.com/en/graphql/reference/mutations#createpullrequest;
// "Get a pull request" and "Get all requested reviewers for a pull
// request", https://docs.github.com/en/rest/pulls?apiVersion=2022-11-28.
func TestConsumerPullRequestLifecycleOverGraphQL(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)

	alice.pushBranch("gh-create")

	var repo struct{ Repository struct{ ID string } }
	alice.graphql(`{ repository(owner:"acme",name:"api") { id } }`, &repo)
	var created struct {
		CreatePullRequest struct {
			PullRequest struct {
				ID     string
				Number int
			}
		}
	}
	alice.graphql(fmt.Sprintf(`mutation { createPullRequest(input: {repositoryId: %q, baseRefName: "main", headRefName: "gh-create", title: "Add gh.txt", body: "From gh."}) { pullRequest { id number } } }`, repo.Repository.ID), &created)
	pr := created.CreatePullRequest.PullRequest
	pull := fmt.Sprintf("/repos/acme/api/pulls/%d", pr.Number)
	got := alice.object(alice.do(http.MethodGet, pull, ""), http.StatusOK)
	if got["node_id"] != pr.ID || got["title"] != "Add gh.txt" || got["body"] != "From gh." || got["state"] != "open" || asObject(got["head"])["ref"] != "gh-create" {
		t.Fatalf("REST reads the new pull request: %v", got)
	}

	var asked struct{}
	alice.graphql(fmt.Sprintf(`mutation { requestReviewsByLogin(input: {pullRequestId: %q, userLogins: ["bob"], union: true}) { clientMutationId } }`, pr.ID), &asked)
	if logins := requested(alice, pull); len(logins) != 1 || logins[0] != "bob" {
		t.Errorf("asked: %v", logins)
	}

	var label struct {
		Repository struct{ Label struct{ ID string } }
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { label(name:"docs") { id } } }`, &label)
	alice.graphql(fmt.Sprintf(`mutation { updatePullRequest(input: {pullRequestId: %q, title: "Add gh.txt, documented", labelIds: [%q]}) { clientMutationId } }`, pr.ID, label.Repository.Label.ID), &asked)
	got = alice.object(alice.do(http.MethodGet, pull, ""), http.StatusOK)
	if labels, _ := got["labels"].([]any); got["title"] != "Add gh.txt, documented" || len(labels) != 1 || asObject(labels[0])["name"] != "docs" {
		t.Errorf("edited: %v %v", got["title"], got["labels"])
	}

	alice.graphql(fmt.Sprintf(`mutation { closePullRequest(input: {pullRequestId: %q}) { clientMutationId } }`, pr.ID), &asked)
	if got = alice.object(alice.do(http.MethodGet, pull, ""), http.StatusOK); got["state"] != "closed" || got["closed_at"] == nil {
		t.Errorf("closed: %v %v", got["state"], got["closed_at"])
	}
	alice.graphql(fmt.Sprintf(`mutation { reopenPullRequest(input: {pullRequestId: %q}) { clientMutationId } }`, pr.ID), &asked)
	if got = alice.object(alice.do(http.MethodGet, pull, ""), http.StatusOK); got["state"] != "open" || got["closed_at"] != nil {
		t.Errorf("reopened: %v %v", got["state"], got["closed_at"])
	}

	// Bob's review ends his request; alice asks him again.
	bob.object(bob.do(http.MethodPost, pull+"/reviews", `{"event":"COMMENT","body":"One question."}`), http.StatusOK)
	if logins := requested(alice, pull); len(logins) != 0 {
		t.Errorf("after bob's review: %v", logins)
	}
	var bobID struct{ User struct{ ID string } }
	alice.graphql(`{ user(login:"bob") { id } }`, &bobID)
	alice.graphql(fmt.Sprintf(`mutation { rerequestReviews(input: {pullRequestId: %q, userIds: [%q]}) { clientMutationId } }`, pr.ID, bobID.User.ID), &asked)
	if logins := requested(alice, pull); len(logins) != 1 || logins[0] != "bob" {
		t.Errorf("asked again: %v", logins)
	}
}

// requested is the logins REST lists as asked to review the pull request.
func requested(c lifecycleClient, pull string) []string {
	c.t.Helper()
	o := c.object(c.do(http.MethodGet, pull+"/requested_reviewers", ""), http.StatusOK)
	users, _ := o["users"].([]any)
	out := make([]string, 0, len(users))
	for _, u := range users {
		out = append(out, fmt.Sprint(asObject(u)["login"]))
	}
	return out
}

// pushBranch makes the branch from main with one commit, over REST's git
// refs and contents, as a consumer pushes before opening a pull request.
func (c lifecycleClient) pushBranch(branch string) {
	c.t.Helper()
	main := c.object(c.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	sha := fmt.Sprint(asObject(main["object"])["sha"])
	c.object(c.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/`+branch+`","sha":"`+sha+`"}`), http.StatusCreated)
	c.object(c.do(http.MethodPut, "/repos/acme/api/contents/gh.txt", `{"message":"Add gh.txt","content":"Z2gK","branch":"`+branch+`"}`), http.StatusCreated)
}

// asObject is v as a JSON object, or nil.
func asObject(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}
