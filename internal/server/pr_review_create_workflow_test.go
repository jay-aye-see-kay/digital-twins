package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerCreatesReview is an ordinary client workflow over the real HTTP
// server (not a fidelity recording), as gh pr review --request-changes and
// octokit's pulls.createReview do it over REST: alice asks bob to review her
// acme/api#7; bob reads the head, submits a request for changes on it with
// an inline comment and a range, follows the review's pull_request_url, and
// a syncing consumer sees the review, its comments and the ended request
// through REST and GraphQL. bob then starts a pending review, which only he
// sees, and alice's approval of her own pull request is refused, changing
// nothing.
//
// Sources: "Create a review for a pull request" (200 with the review; no
// event makes a PENDING review without submitted_at; the comments' line,
// side and start_line),
// https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28#create-a-review-for-a-pull-request;
// "Get all requested reviewers for a pull request" ("Once a requested
// reviewer submits a review, they are no longer considered a requested
// reviewer"),
// https://docs.github.com/en/rest/pulls/review-requests?apiVersion=2022-11-28;
// PullRequest.reviews and reviewRequests,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
func TestConsumerCreatesReview(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)
	const pull = "/repos/acme/api/pulls/7"
	alice.object(alice.do(http.MethodPost, pull+"/requested_reviewers", `{"reviewers":["bob"]}`), http.StatusCreated)

	head, _ := bob.object(bob.do(http.MethodGet, pull, ""), http.StatusOK)["head"].(map[string]any)
	sha := fmt.Sprint(head["sha"])
	body := `{"commit_id":"` + sha + `","body":"A few changes, please.","event":"REQUEST_CHANGES","comments":[` +
		`{"path":"middleware.go","line":14,"side":"RIGHT","body":"Use a structured logger."},` +
		`{"path":"middleware.go","start_line":11,"start_side":"RIGHT","line":13,"side":"RIGHT","body":"Time the handler only."}]}`
	review := bob.object(bob.do(http.MethodPost, pull+"/reviews", body), http.StatusOK)
	id := fmt.Sprint(review["id"])
	if review["state"] != "CHANGES_REQUESTED" || review["commit_id"] != sha || review["submitted_at"] == nil {
		t.Fatalf("the review: %v", review)
	}
	url := fmt.Sprint(review["pull_request_url"])
	if !strings.HasPrefix(url, alice.srv.URL+"/") {
		t.Fatalf("pull_request_url %q: not a link into the twin", url)
	}
	pr := alice.object(alice.do(http.MethodGet, strings.TrimPrefix(url, alice.srv.URL), ""), http.StatusOK)
	if pr["updated_at"] != review["submitted_at"] {
		t.Errorf("the pull request's updated_at %v, the review's submitted_at %v", pr["updated_at"], review["submitted_at"])
	}
	if got := alice.object(alice.do(http.MethodGet, pull+"/reviews/"+id, ""), http.StatusOK); fmt.Sprint(got["id"]) != id || got["body"] != "A few changes, please." {
		t.Errorf("get review: %v", got)
	}
	var lines []string
	for _, c := range alice.list(alice.do(http.MethodGet, pull+"/comments?per_page=100", "")) {
		if fmt.Sprint(c["pull_request_review_id"]) == id {
			lines = append(lines, fmt.Sprintf("%v-%v %v %v", c["start_line"], c["line"], c["side"], c["body"]))
		}
	}
	if want := []string{"<nil>-14 RIGHT Use a structured logger.", "11-13 RIGHT Time the handler only."}; fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Errorf("the review's comments: %v, want %v", lines, want)
	}
	if users, teams := alice.requested(pull); len(users)+len(teams) != 0 {
		t.Errorf("still asked after bob's review: %v %v", users, teams)
	}

	alice.reviewInGraphQL(id, sha)

	bob.startsPendingReview(alice, pull)

	// The author's approval: GitHub's 422, and nothing changes.
	before := len(alice.list(alice.do(http.MethodGet, pull+"/reviews?per_page=100", "")))
	refused := alice.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`)
	if refused.status != http.StatusUnprocessableEntity || !strings.Contains(refused.body, "Review Can not approve your own pull request") {
		t.Errorf("own approval: %d %s", refused.status, refused.body)
	}
	if after := len(alice.list(alice.do(http.MethodGet, pull+"/reviews?per_page=100", ""))); after != before {
		t.Errorf("reviews %d before the refusal, %d after", before, after)
	}
}

// reviewInGraphQL checks acme/api#7 in GraphQL after bob's review id: no
// review request left, and the review with its state, author, commit and
// two comments.
func (c lifecycleClient) reviewInGraphQL(id, sha string) {
	t := c.t
	t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewRequests struct{ TotalCount int }
				Reviews        struct {
					Nodes []struct {
						DatabaseID int `json:"databaseId"`
						State      string
						Author     struct{ Login string }
						Commit     struct{ Oid string }
						Comments   struct{ TotalCount int }
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviewRequests(first:10) { totalCount } reviews(first:100) { nodes { databaseId state author { login } commit { oid } comments(first:10) { totalCount } } } } } }`, &data)
	if n := data.Repository.PullRequest.ReviewRequests.TotalCount; n != 0 {
		t.Errorf("GraphQL reviewRequests: %d", n)
	}
	found := false
	for _, r := range data.Repository.PullRequest.Reviews.Nodes {
		if strconv.Itoa(r.DatabaseID) == id {
			found = r.State == "CHANGES_REQUESTED" && r.Author.Login == "bob" && r.Commit.Oid == sha && r.Comments.TotalCount == 2
			if !found {
				t.Errorf("GraphQL review: %+v", r)
			}
		}
	}
	if !found {
		t.Errorf("GraphQL has no review %s", id)
	}

}

// startsPendingReview has bob (c) start a pending review: no event, no
// submitted_at, and seen by bob alone, not by alice.
func (c lifecycleClient) startsPendingReview(alice lifecycleClient, pull string) {
	t := c.t
	t.Helper()
	// A pending review: no event, no submitted_at, seen by bob alone.
	pending := c.object(c.do(http.MethodPost, pull+"/reviews", `{"body":"Thinking.","comments":[{"path":"middleware.go","line":2,"body":"Later."}]}`), http.StatusOK)
	if _, ok := pending["submitted_at"]; ok || pending["state"] != "PENDING" {
		t.Errorf("the pending review: %v", pending)
	}
	seen := func(as lifecycleClient) bool {
		for _, r := range as.list(as.do(http.MethodGet, pull+"/reviews?per_page=100", "")) {
			if fmt.Sprint(r["id"]) == fmt.Sprint(pending["id"]) {
				return true
			}
		}
		return false
	}
	if !seen(c) || seen(alice) {
		t.Errorf("the pending review is seen by bob %v, by alice %v", seen(c), seen(alice))
	}
}
