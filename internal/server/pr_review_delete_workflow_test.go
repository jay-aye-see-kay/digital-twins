package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerDiscardsPendingReview is an ordinary client workflow over the
// real HTTP server (not a fidelity recording), as a review tool throws away
// a draft (octokit's pulls.createReview without an event, then
// pulls.deletePendingReview) and starts over: alice asks bob to review her
// acme/api#7; bob drafts a pending review with an inline comment, which
// only he sees; alice's attempt to delete it is GitHub's 404 and changes
// nothing; bob deletes it and gets it back as it was, PENDING; then neither
// he nor anyone else finds it or its comment in REST or GraphQL, the pull
// request's updated_at hasn't moved, and bob is still asked to review (a
// deleted draft is no review). He drafts again and approves, and a syncing
// consumer sees only that review, the request ended, and reviewDecision
// APPROVED.
//
// Sources: "Create a review for a pull request" (no event makes a PENDING
// review), "Delete a pending review for a pull request" (the 200 with the
// review),
// https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28#delete-a-pending-review-for-a-pull-request;
// "Get all requested reviewers for a pull request" (a reviewer stops being
// requested once they submit a review),
// https://docs.github.com/en/rest/pulls/review-requests?apiVersion=2022-11-28;
// PullRequest.reviews and reviewDecision,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
func TestConsumerDiscardsPendingReview(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)
	alice.object(alice.do(http.MethodPost, pull7+"/requested_reviewers", `{"reviewers":["bob"]}`), http.StatusCreated)
	before := alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)

	draft := bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"body":"First pass.","comments":[{"path":"middleware.go","line":14,"body":"Hmm."}]}`), http.StatusOK)
	id := fmt.Sprint(draft["id"])
	pendingIsBobs(alice, bob, id)
	if r := alice.do(http.MethodDelete, pull7+"/reviews/"+id, ""); r.status != http.StatusNotFound {
		t.Errorf("alice deleting bob's pending review: %d %s", r.status, r.body)
	}
	if seen(bob, id) != "PENDING" || len(bob.list(bob.do(http.MethodGet, pull7+"/reviews/"+id+"/comments", ""))) != 1 {
		t.Fatalf("after alice's attempt: %q", seen(bob, id))
	}

	gone := bob.object(bob.do(http.MethodDelete, pull7+"/reviews/"+id, ""), http.StatusOK)
	if fmt.Sprint(gone["id"]) != id || gone["node_id"] != draft["node_id"] || gone["state"] != "PENDING" || gone["body"] != "First pass." {
		t.Fatalf("the deleted review: %v", gone)
	}
	if _, ok := gone["submitted_at"]; ok {
		t.Errorf("the deleted review has submitted_at: %v", gone)
	}
	for _, c := range []lifecycleClient{alice, bob} {
		if s := seen(c, id); s != "" {
			t.Errorf("still listed as %q", s)
		}
		if got := c.reviewByGraphQL(id); got.State != "" {
			t.Errorf("still in GraphQL: %+v", got)
		}
		if listed := reviewComments(c, id); len(listed) != 0 {
			t.Errorf("its comment still listed: %v", listed)
		}
	}
	if r := bob.do(http.MethodGet, pull7+"/reviews/"+id, ""); r.status != http.StatusNotFound {
		t.Errorf("bob reads his deleted review: %d", r.status)
	}
	after := alice.object(alice.do(http.MethodGet, pull7, ""), http.StatusOK)
	if after["updated_at"] != before["updated_at"] || fmt.Sprint(after["review_comments"]) != fmt.Sprint(before["review_comments"]) {
		t.Errorf("the pull request moved: updated_at %v -> %v, review_comments %v -> %v", before["updated_at"], after["updated_at"], before["review_comments"], after["review_comments"])
	}
	if d := alice.decision(); d.UpdatedAt != before["updated_at"] || d.ReviewDecision != "REVIEW_REQUIRED" {
		t.Errorf("GraphQL after the deletion: %+v, REST updated_at %v", d, before["updated_at"])
	}
	if users, _ := alice.requested(pull7); len(users) != 1 || users[0] != world.Bob {
		t.Errorf("asked after the deletion: %v, want bob", users)
	}

	startsOver(alice, bob, fmt.Sprint(draft["id"]))
}

// startsOver has bob, whose pending review was deleted, draft a
// fresh one and submit it as an approval: alice then sees it, with its
// comment, the request ended and reviewDecision APPROVED.
func startsOver(alice, bob lifecycleClient, deleted string) {
	t := alice.t
	t.Helper()
	redo := bob.object(bob.do(http.MethodPost, pull7+"/reviews", `{"comments":[{"path":"middleware.go","line":14,"body":"Fine after all."}]}`), http.StatusOK)
	approved := bob.object(bob.do(http.MethodPost, pull7+"/reviews/"+fmt.Sprint(redo["id"])+"/events", `{"event":"APPROVE","body":"LGTM."}`), http.StatusOK)
	if approved["state"] != "APPROVED" || fmt.Sprint(approved["id"]) == deleted {
		t.Fatalf("the approval: %v", approved)
	}
	if d := alice.decision(); d.ReviewDecision != "APPROVED" {
		t.Errorf("GraphQL after the approval: %+v", d)
	}
	if users, teams := alice.requested(pull7); len(users)+len(teams) != 0 {
		t.Errorf("still asked after the approval: %v %v", users, teams)
	}
	if listed := reviewComments(alice, fmt.Sprint(approved["id"])); len(listed) != 1 || listed[0]["body"] != "Fine after all." {
		t.Errorf("the approval's comments: %v", listed)
	}
}
