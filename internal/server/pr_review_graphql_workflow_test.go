package server

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReviewsOverGraphQL is an ordinary client workflow over the
// real HTTP server (not a fidelity recording), as a GraphQL review tool
// (gh pr review, or an agent drafting comments) reviews alice's acme/api#7:
// bob starts a pending review at the head with a thread, which alice
// doesn't see, and adds a second thread to it; he submits it with a request for changes; alice replies in
// the thread; bob edits his review's body and alice dismisses it. After
// each step a REST consumer reads the same review, comment and reply.
//
// Sources: the mutations addPullRequestReview, addPullRequestReviewThread,
// submitPullRequestReview,
// addPullRequestReviewThreadReply, updatePullRequestReview and
// dismissPullRequestReview,
// https://docs.github.com/en/graphql/reference/mutations#addpullrequestreview;
// "Get a review for a pull request" and "List review comments on a pull
// request", https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28.
func TestConsumerReviewsOverGraphQL(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)

	var pr struct {
		Repository struct {
			PullRequest struct {
				ID         string
				HeadRefOid string
			}
		}
	}
	bob.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { id headRefOid } } }`, &pr)
	pull := pr.Repository.PullRequest

	type review struct {
		ID         string
		DatabaseID int
		State      string
		Body       string
	}
	var started struct {
		AddPullRequestReview struct{ PullRequestReview review }
	}
	bob.graphql(fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, commitOID: %q,
		threads: [{path: "middleware.go", line: 14, body: "Use a structured logger."}]}) { pullRequestReview { id databaseId state body } } }`,
		pull.ID, pull.HeadRefOid), &started)
	pending := started.AddPullRequestReview.PullRequestReview
	id := strconv.Itoa(pending.DatabaseID)
	if pending.State != "PENDING" || seen(bob, id) != "PENDING" || seen(alice, id) != "" {
		t.Fatalf("the pending review: %+v; bob sees %q, alice %q", pending, seen(bob, id), seen(alice, id))
	}

	// He adds a second thread to it by the review's ID (card 122b).
	bob.graphql(fmt.Sprintf(`mutation { addPullRequestReviewThread(input: {pullRequestReviewId: %q, path: "middleware.go", line: 11, body: "And name this."}) { thread { id } } }`, pending.ID), &struct{}{})

	var submitted struct {
		SubmitPullRequestReview struct{ PullRequestReview review }
	}
	bob.graphql(fmt.Sprintf(`mutation { submitPullRequestReview(input: {pullRequestReviewId: %q, event: REQUEST_CHANGES, body: "A few changes, please."}) {
		pullRequestReview { id databaseId state body } } }`, pending.ID), &submitted)
	rest := alice.object(alice.do(http.MethodGet, pull7+"/reviews/"+id, ""), http.StatusOK)
	if got := submitted.SubmitPullRequestReview.PullRequestReview; got.State != "CHANGES_REQUESTED" ||
		rest["node_id"] != pending.ID || rest["state"] != "CHANGES_REQUESTED" || rest["body"] != "A few changes, please." || rest["commit_id"] != pull.HeadRefOid {
		t.Fatalf("the submitted review: GraphQL %+v, REST %v", got, rest)
	}
	comments := reviewComments(alice, id)
	if len(comments) != 2 || comments[0]["body"] != "Use a structured logger." || comments[1]["body"] != "And name this." {
		t.Fatalf("the review's comments over REST: %v", comments)
	}
	root := fmt.Sprint(comments[0]["id"])

	replyOverGraphQL(t, alice, root)

	// Bob edits his review; alice dismisses it.
	bob.graphql(fmt.Sprintf(`mutation { updatePullRequestReview(input: {pullRequestReviewId: %q, body: "One change, please."}) { pullRequestReview { id } } }`, pending.ID), &struct{}{})
	alice.graphql(fmt.Sprintf(`mutation { dismissPullRequestReview(input: {pullRequestReviewId: %q, message: "Addressed."}) { pullRequestReview { id } } }`, pending.ID), &struct{}{})
	rest = bob.object(bob.do(http.MethodGet, pull7+"/reviews/"+id, ""), http.StatusOK)
	if rest["state"] != "DISMISSED" || rest["body"] != "One change, please." {
		t.Errorf("the edited, dismissed review over REST: %v", rest)
	}
}

// replyOverGraphQL finds the thread whose first comment is root and
// replies in it over GraphQL, then reads the reply over REST.
func replyOverGraphQL(t *testing.T, alice lifecycleClient, root string) {
	t.Helper()
	var threads struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					Nodes []struct {
						ID       string
						Comments struct{ Nodes []struct{ DatabaseID int } }
					}
				}
			}
		}
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviewThreads(first:10) { nodes { id comments(first:1) { nodes { databaseId } } } } } } }`, &threads)
	var thread string
	for _, n := range threads.Repository.PullRequest.ReviewThreads.Nodes {
		if len(n.Comments.Nodes) > 0 && strconv.Itoa(n.Comments.Nodes[0].DatabaseID) == root {
			thread = n.ID
		}
	}
	var replied struct {
		AddPullRequestReviewThreadReply struct {
			Comment struct{ DatabaseID int }
		}
	}
	alice.graphql(fmt.Sprintf(`mutation { addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: %q, body: "Will do."}) { comment { databaseId } } }`, thread), &replied)
	reply := alice.object(alice.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/pulls/comments/%d", replied.AddPullRequestReviewThreadReply.Comment.DatabaseID), ""), http.StatusOK)
	if fmt.Sprint(reply["in_reply_to_id"]) != root || reply["body"] != "Will do." || reply["path"] != "middleware.go" {
		t.Errorf("the reply over REST: %v", reply)
	}
}
