package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerDismissesApproval is an ordinary client workflow over the
// real HTTP server (not a fidelity recording), as a merge bot or a
// maintainer withdraws an approval (octokit's pulls.dismissReview): acme/api
// protects main with one required approval. bob approves alice's
// acme/api#7, which a syncing consumer sees as APPROVED with GraphQL's
// reviewDecision APPROVED; dana (read) trying to dismiss it is refused and
// changes nothing; alice dismisses it with a message; the consumer then
// sees, through REST and GraphQL, the same review (id, node ID, body)
// DISMISSED, the decision back to REVIEW_REQUIRED, the merge state BLOCKED,
// the pull request's updated_at at the dismissal, and a review_dismissed
// issue event carrying the message, following the review's
// pull_request_url.
//
// Sources: "Dismiss a review for a pull request" (the 200 with the review;
// message required),
// https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28#dismiss-a-review-for-a-pull-request;
// "Dismissing a pull request review" (a dismissed review no longer counts
// towards required reviews),
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/reviewing-changes-in-pull-requests/dismissing-a-pull-request-review;
// PullRequest.reviewDecision and mergeStateStatus,
// https://docs.github.com/en/graphql/reference/objects#pullrequest; the
// review_dismissed issue event,
// https://docs.github.com/en/rest/using-the-rest-api/issue-event-types#review_dismissed.
func TestConsumerDismissesApproval(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, dana := alice, alice
	bob.token, dana.token = world.Token(world.Bob), world.Token(world.Dana)

	if d := alice.decision(); d.ReviewDecision != "REVIEW_REQUIRED" {
		t.Fatalf("before any approval: %+v", d)
	}
	approval := bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"event":"APPROVE","body":"Looks good."}`), http.StatusOK)
	id, node := fmt.Sprint(approval["id"]), fmt.Sprint(approval["node_id"])
	if d := alice.decision(); d.ReviewDecision != "APPROVED" || seen(alice, id) != "APPROVED" {
		t.Fatalf("approved: %+v, REST %q", d, seen(alice, id))
	}

	// dana has read only: refused, and nothing changes.
	if r := dana.do(http.MethodPut, pull7+"/reviews/"+id+"/dismissals", `{"message":"No."}`); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "without write") {
		t.Errorf("dana dismissing: %d %s", r.status, r.body)
	}
	if d := alice.decision(); d.ReviewDecision != "APPROVED" || seen(dana, id) != "APPROVED" {
		t.Errorf("after dana's attempt: %+v, REST %q", d, seen(dana, id))
	}

	dismissed := alice.object(alice.do(http.MethodPut, pull7+"/reviews/"+id+"/dismissals", `{"message":"The logging changed since.","event":"DISMISS"}`), http.StatusOK)
	if fmt.Sprint(dismissed["id"]) != id || dismissed["node_id"] != node || dismissed["state"] != "DISMISSED" || dismissed["body"] != "Looks good." ||
		dismissed["submitted_at"] != approval["submitted_at"] {
		t.Fatalf("the dismissed review: %v", dismissed)
	}
	url := fmt.Sprint(dismissed["pull_request_url"])
	if !strings.HasPrefix(url, alice.srv.URL+"/") {
		t.Fatalf("pull_request_url %q: not a link into the twin", url)
	}
	pr := dana.object(dana.do(http.MethodGet, strings.TrimPrefix(url, alice.srv.URL), ""), http.StatusOK)
	if fmt.Sprint(pr["updated_at"]) <= fmt.Sprint(approval["submitted_at"]) {
		t.Errorf("the pull request's updated_at %v, not after the approval's %v", pr["updated_at"], approval["submitted_at"])
	}

	for _, c := range []lifecycleClient{alice, bob, dana} {
		if s := seen(c, id); s != "DISMISSED" {
			t.Errorf("listed as %q", s)
		}
	}
	d := dana.decision()
	if d.ReviewDecision != "REVIEW_REQUIRED" || d.MergeStateStatus != "BLOCKED" || d.UpdatedAt != pr["updated_at"] {
		t.Errorf("GraphQL after the dismissal: %+v, REST updated_at %v", d, pr["updated_at"])
	}
	if got := dana.reviewByGraphQL(id); got.ID != node || got.State != "DISMISSED" || got.Body != "Looks good." || got.Author.Login != "bob" {
		t.Errorf("dana's GraphQL review: %+v", got)
	}
	var event map[string]any
	for _, e := range dana.list(dana.do(http.MethodGet, "/repos/acme/api/issues/7/events?per_page=100", "")) {
		if e["event"] == "review_dismissed" {
			event = e
		}
	}
	review, _ := event["dismissed_review"].(map[string]any)
	actor, _ := event["actor"].(map[string]any)
	if review == nil || fmt.Sprint(review["review_id"]) != id || review["dismissal_message"] != "The logging changed since." || actor["login"] != world.Alice {
		t.Errorf("the review_dismissed issue event: %v", event)
	}
}

// pullDecision is acme/api#7's review state in GraphQL.
type pullDecision struct {
	ReviewDecision, MergeStateStatus, UpdatedAt string
}

// decision is acme/api#7's reviewDecision, mergeStateStatus and updatedAt
// in GraphQL as c sees them.
func (c lifecycleClient) decision() pullDecision {
	c.t.Helper()
	var data struct {
		Repository struct{ PullRequest pullDecision }
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviewDecision mergeStateStatus updatedAt } } }`, &data)
	return data.Repository.PullRequest
}
