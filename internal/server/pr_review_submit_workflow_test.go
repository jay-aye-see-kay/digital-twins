package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerSubmitsPendingReview is an ordinary client workflow over the
// real HTTP server (not a fidelity recording), as a review tool drafts
// comments and then submits them (octokit's pulls.createReview without an
// event, then pulls.submitReview): alice asks bob to review her acme/api#7;
// bob starts a pending review with an inline comment, which only he sees,
// in REST and GraphQL; alice's attempt to submit it is GitHub's 404 and
// changes nothing; bob submits it with a request for changes, and a syncing
// consumer then sees the same review (same id and node ID), its comment
// (same id) and the ended request, through REST and GraphQL, following the
// review's pull_request_url.
//
// Sources: "Create a review for a pull request" (no event makes a PENDING
// review) and "Submit a review for a pull request" (the 200 with the
// review; event required),
// https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28#submit-a-review-for-a-pull-request;
// "Get all requested reviewers for a pull request" ("Once a requested
// reviewer submits a review, they are no longer considered a requested
// reviewer"),
// https://docs.github.com/en/rest/pulls/review-requests?apiVersion=2022-11-28;
// PullRequest.reviews, https://docs.github.com/en/graphql/reference/objects#pullrequest.
func TestConsumerSubmitsPendingReview(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)
	alice.object(alice.do(http.MethodPost, pull7+"/requested_reviewers", `{"reviewers":["bob"]}`), http.StatusCreated)

	pending := bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"body":"Drafting.","comments":[{"path":"middleware.go","line":14,"body":"Use a structured logger."}]}`), http.StatusOK)
	id, node := fmt.Sprint(pending["id"]), fmt.Sprint(pending["node_id"])
	if pending["state"] != "PENDING" {
		t.Fatalf("the pending review: %v", pending)
	}
	drafted := bob.list(bob.do(http.MethodGet, pull7+"/reviews/"+id+"/comments", ""))
	if len(drafted) != 1 {
		t.Fatalf("the pending review's comments: %v", drafted)
	}
	comment := fmt.Sprint(drafted[0]["id"])

	pendingIsBobs(alice, bob, id)

	submitted := bob.object(bob.do(http.MethodPost, pull7+"/reviews/"+id+"/events", `{"event":"REQUEST_CHANGES","body":"A few changes, please."}`), http.StatusOK)
	if fmt.Sprint(submitted["id"]) != id || submitted["node_id"] != node || submitted["state"] != "CHANGES_REQUESTED" ||
		submitted["body"] != "A few changes, please." || submitted["submitted_at"] == nil || submitted["commit_id"] != pending["commit_id"] {
		t.Fatalf("the submitted review: %v", submitted)
	}
	url := fmt.Sprint(submitted["pull_request_url"])
	if !strings.HasPrefix(url, alice.srv.URL+"/") {
		t.Fatalf("pull_request_url %q: not a link into the twin", url)
	}
	pr := alice.object(alice.do(http.MethodGet, strings.TrimPrefix(url, alice.srv.URL), ""), http.StatusOK)
	if pr["updated_at"] != submitted["submitted_at"] {
		t.Errorf("the pull request's updated_at %v, the review's submitted_at %v", pr["updated_at"], submitted["submitted_at"])
	}

	// After: everyone's, the same review and comment.
	if seen(alice, id) != "CHANGES_REQUESTED" || seen(bob, id) != "CHANGES_REQUESTED" {
		t.Errorf("submitted: bob sees %q, alice %q", seen(bob, id), seen(alice, id))
	}
	listed := reviewComments(alice, id)
	if len(listed) != 1 || fmt.Sprint(listed[0]["id"]) != comment || listed[0]["body"] != "Use a structured logger." || fmt.Sprint(listed[0]["line"]) != "14" {
		t.Errorf("alice's review comments: %v, want comment %s", listed, comment)
	}
	got := alice.reviewByGraphQL(id)
	if got.ID != node || got.State != "CHANGES_REQUESTED" || got.Author.Login != "bob" || got.Body != "A few changes, please." || got.Comments.TotalCount != 1 {
		t.Errorf("alice's GraphQL review: %+v", got)
	}
	if users, teams := alice.requested(pull7); len(users)+len(teams) != 0 {
		t.Errorf("still asked after bob's submission: %v %v", users, teams)
	}
}

// pull7 is acme/api#7's REST path.
const pull7 = "/repos/acme/api/pulls/7"

// pendingIsBobs checks that bob's pending review id is his alone: alice
// neither lists it nor its comment, in REST or GraphQL, and her attempt to
// submit it is GitHub's 404 and leaves it pending.
func pendingIsBobs(alice, bob lifecycleClient, id string) {
	t := alice.t
	t.Helper()
	if seen(bob, id) != "PENDING" || seen(alice, id) != "" {
		t.Errorf("pending: bob sees %q, alice %q", seen(bob, id), seen(alice, id))
	}
	if got := alice.reviewByGraphQL(id); got.State != "" {
		t.Errorf("alice's GraphQL has the pending review: %+v", got)
	}
	if listed := reviewComments(alice, id); len(listed) != 0 {
		t.Errorf("alice lists a pending comment: %v", listed)
	}
	if r := alice.do(http.MethodPost, pull7+"/reviews/"+id+"/events", `{"event":"APPROVE"}`); r.status != http.StatusNotFound {
		t.Errorf("alice submitting bob's pending review: %d %s", r.status, r.body)
	}
	if seen(bob, id) != "PENDING" {
		t.Errorf("after alice's attempt: %q", seen(bob, id))
	}
}

// seen is the state of review id in acme/api#7's reviews as c lists them,
// or "" if c doesn't.
func seen(c lifecycleClient, id string) string {
	for _, r := range c.list(c.do(http.MethodGet, pull7+"/reviews?per_page=100", "")) {
		if fmt.Sprint(r["id"]) == id {
			return fmt.Sprint(r["state"])
		}
	}
	return ""
}

// reviewComments are review id's comments in acme/api#7's review comments
// as c lists them.
func reviewComments(c lifecycleClient, id string) []map[string]any {
	var out []map[string]any
	for _, cm := range c.list(c.do(http.MethodGet, pull7+"/comments?per_page=100", "")) {
		if fmt.Sprint(cm["pull_request_review_id"]) == id {
			out = append(out, cm)
		}
	}
	return out
}

// graphQLReview is a review as reviewByGraphQL reads it.
type graphQLReview struct {
	ID         string `json:"id"`
	DatabaseID int    `json:"databaseId"`
	State      string
	Body       string
	Author     struct{ Login string }
	Comments   struct{ TotalCount int }
}

// reviewByGraphQL is review id among acme/api#7's reviews in GraphQL as c
// sees them, or the zero review.
func (c lifecycleClient) reviewByGraphQL(id string) graphQLReview {
	c.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				Reviews struct{ Nodes []graphQLReview }
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviews(first:100) { nodes { id databaseId state body author { login } comments(first:10) { totalCount } } } } } }`, &data)
	for _, r := range data.Repository.PullRequest.Reviews.Nodes {
		if strconv.Itoa(r.DatabaseID) == id {
			return r
		}
	}
	return graphQLReview{}
}
