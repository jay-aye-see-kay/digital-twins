package server

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerEditsAndDeletesReviewComments is an ordinary client workflow
// over the real HTTP server (not a fidelity recording), as a review bot
// keeps one inline comment and one review summary up to date with
// octokit's pulls.updateReviewComment, pulls.deleteReviewComment and
// pulls.updateReview: bob comments on line 14 of middleware.go in alice's
// acme/api#7 and posts a comment-only review with a summary; he later
// finds his comment in the pull request's review comments and edits it,
// and edits the summary. dana replies and then deletes her reply. A syncing
// consumer sees the thread in GraphQL with the edited body and no reply,
// and the summary's new body in both APIs. dana's edit of bob's comment and
// alice's edit of bob's review are refused and change nothing.
//
// Sources: "Update a review comment for a pull request" (200 with the
// comment) and "Delete a review comment for a pull request" (204),
// https://docs.github.com/en/rest/pulls/comments?apiVersion=2022-11-28#update-a-review-comment-for-a-pull-request;
// "Update a review for a pull request" (200 with the review),
// https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28#update-a-review-for-a-pull-request;
// PullRequestReview.body and PullRequestReviewComment.body,
// https://docs.github.com/en/graphql/reference/objects#pullrequestreview.
func TestConsumerEditsAndDeletesReviewComments(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, dana := alice, alice
	bob.token, dana.token = world.Token(world.Bob), world.Token(world.Dana)
	before := alice.threads()

	head, _ := bob.object(bob.do(http.MethodGet, pull7, ""), http.StatusOK)["head"].(map[string]any)
	root := bob.object(bob.do(http.MethodPost, pull7+"/comments", `{"commit_id":"`+fmt.Sprint(head["sha"])+`","path":"middleware.go","line":14,"body":"Sample thse?"}`), http.StatusCreated)
	summary := bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"event":"COMMENT","body":"1 finding."}`), http.StatusOK)
	reply := dana.object(dana.do(http.MethodPost, fmt.Sprintf("%s/comments/%v/replies", pull7, root["id"]), `{"body":"+1"}`), http.StatusCreated)

	var mine map[string]any
	for _, c := range bob.list(bob.do(http.MethodGet, pull7+"/comments?per_page=100", "")) {
		if u, _ := c["user"].(map[string]any); u["login"] == world.Bob && c["body"] == "Sample thse?" {
			mine = c
		}
	}
	if mine == nil {
		t.Fatal("bob's comment isn't in the list")
	}
	self, _ := mine["_links"].(map[string]any)["self"].(map[string]any)
	edited := bob.object(bob.do(http.MethodPatch, trimServer(bob, fmt.Sprint(self["href"])), `{"body":"Sample these?"}`), http.StatusOK)
	if edited["id"] != root["id"] || edited["body"] != "Sample these?" || edited["created_at"] != root["created_at"] {
		t.Errorf("the edit's 200: %v", edited)
	}
	if got := bob.object(bob.do(http.MethodPut, fmt.Sprintf("%s/reviews/%v", pull7, summary["id"]), `{"body":"1 finding, fixed."}`), http.StatusOK); got["body"] != "1 finding, fixed." || got["state"] != "COMMENTED" {
		t.Errorf("the summary's 200: %v", got)
	}
	if r := dana.do(http.MethodDelete, fmt.Sprintf("/repos/acme/api/pulls/comments/%v", reply["id"]), ""); r.status != http.StatusNoContent || len(r.body) != 0 {
		t.Errorf("dana's deletion: %d %s", r.status, r.body)
	}

	thread := "middleware.go 14-14 RIGHT LINE: bob Sample these?"
	threads := alice.threads()
	if want := append(slices.Clone(before), thread); !slices.Equal(threads, want) {
		t.Errorf("the threads in GraphQL: %q, want %q", threads, want)
	}
	if got := alice.reviewBody(fmt.Sprint(summary["id"])); got != "1 finding, fixed." {
		t.Errorf("the summary in GraphQL: %q", got)
	}
	if got := alice.object(alice.do(http.MethodGet, fmt.Sprintf("%s/reviews/%v", pull7, summary["id"]), ""), http.StatusOK); got["body"] != "1 finding, fixed." {
		t.Errorf("the summary over REST: %v", got)
	}

	if r := dana.do(http.MethodPatch, fmt.Sprintf("/repos/acme/api/pulls/comments/%v", root["id"]), `{"body":"Mine now."}`); r.status != http.StatusForbidden {
		t.Errorf("dana editing bob's comment: %d %s", r.status, r.body)
	}
	if r := alice.do(http.MethodPut, fmt.Sprintf("%s/reviews/%v", pull7, summary["id"]), `{"body":"Mine now."}`); r.status != http.StatusNotImplemented {
		t.Errorf("alice editing bob's review: %d %s", r.status, r.body)
	}
	if again := alice.threads(); !slices.Equal(again, threads) {
		t.Errorf("after the refusals: %q", again)
	}
	if got := alice.reviewBody(fmt.Sprint(summary["id"])); got != "1 finding, fixed." {
		t.Errorf("the summary after the refusals: %q", got)
	}
}

// trimServer is a link into the twin as a path on c's server.
func trimServer(c lifecycleClient, link string) string {
	c.t.Helper()
	if len(link) < len(c.srv.URL) || link[:len(c.srv.URL)] != c.srv.URL {
		c.t.Fatalf("%q is not a link into the twin at %s", link, c.srv.URL)
	}
	return link[len(c.srv.URL):]
}

// reviewBody is the body of acme/api#7's review with database ID id, as
// GraphQL reads it.
func (c lifecycleClient) reviewBody(id string) string {
	c.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				Reviews struct {
					Nodes []struct {
						DatabaseID int `json:"databaseId"`
						Body       string
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviews(first:100) { nodes { databaseId body } } } } }`, &data)
	for _, r := range data.Repository.PullRequest.Reviews.Nodes {
		if strconv.Itoa(r.DatabaseID) == id {
			return r.Body
		}
	}
	c.t.Fatalf("no review %s in GraphQL", id)
	return ""
}
