package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// reviewMutation runs a review mutation as login and returns its payload's
// review (or thread, or comment) at key.
func (w *issueWriter) reviewMutation(login, mutation, input, key, selection string) map[string]any {
	w.t.Helper()
	g := w.cl.graphql(viewerNamed(login), fmt.Sprintf(`mutation { %s(input: {%s}) { %s { %s } } }`, mutation, input, key, selection))
	if len(g.errors) > 0 {
		w.t.Fatalf("%s: %s", mutation, g.raw)
	}
	return obj(obj(g.data[mutation])[key])
}

// reviewReadsBack checks a GraphQL mutation's payload review against REST's
// pulls/get-review of the same review as the same viewer: same review,
// state, body and submission time.
func (w *issueWriter) reviewReadsBack(login string, gql map[string]any) {
	w.t.Helper()
	r := w.cl.send(http.MethodGet, fmt.Sprintf("/repos/acme/api/pulls/7/reviews/%v", gql["databaseId"]), viewerNamed(login).Token, "", "")
	rest := obj(r.body)
	if r.status != http.StatusOK || rest["node_id"] != gql["id"] || rest["state"] != gql["state"] || rest["body"] != gql["body"] ||
		rest["submitted_at"] != gql["submittedAt"] || rest["commit_id"] != obj(gql["commit"])["oid"] {
		w.t.Errorf("GraphQL wrote %v; REST reads %d %v", gql, r.status, rest)
	}
}

const reviewSelection = `id databaseId state body submittedAt commit { oid }`

// TestReviewMutationsReadBackAcrossAPIs (cards 122 and 122b): each GraphQL review
// mutation's payload is what REST reads of the same review, and after each
// the reviews, each by ID, their comments, the pull request's review
// comments and the pull request read back the same through both APIs for
// every kind of viewer (the pending review's author's view isn't compared,
// as for REST's writes).
func TestReviewMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	pr := str(obj(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).data["repository"])["pullRequest"])["id"])
	everyone := []string{"owen", "alice", "bob", "dana", "erin", ""}

	// Bob approves with a thread on a range; alice dismisses it.
	approval := w.reviewMutation("bob", "addPullRequestReview", fmt.Sprintf(`pullRequestId: %q, event: APPROVE, body: "Ship it.",
		threads: [{path: "middleware.go", startLine: 11, line: 13, body: "A range."}]`, pr), "pullRequestReview", reviewSelection)
	w.reviewReadsBack("bob", approval)
	reviewCommentsAgree(t, w)
	dismissed := w.reviewMutation("alice", "dismissPullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, message: "Stale."`, approval["id"]), "pullRequestReview", reviewSelection)
	w.reviewReadsBack("alice", dismissed)
	reviewsAgree(t, w, everyone...)

	// Bob edits his dismissed review's body.
	edited := w.reviewMutation("bob", "updatePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, body: "Shipped."`, approval["id"]), "pullRequestReview", reviewSelection)
	w.reviewReadsBack("bob", edited)
	reviewsAgree(t, w, everyone...)

	// Alice starts a pending review with a thread, and submits it.
	thread := w.reviewMutation("alice", "addPullRequestReviewThread", fmt.Sprintf(`pullRequestId: %q, path: "middleware.go", line: 14, body: "On the log line."`, pr),
		"thread", `id comments(first: 1) { nodes { pullRequestReview { id } } }`)
	reviewsAgree(t, w, "owen", "dana", "erin", "")
	submitted := w.reviewMutation("alice", "submitPullRequestReview", `pullRequestId: "`+pr+`", event: COMMENT, body: "Notes."`, "pullRequestReview", reviewSelection)
	w.reviewReadsBack("alice", submitted)
	reviewCommentsAgree(t, w)

	// Bob replies in alice's thread, both ways.
	w.reviewMutation("bob", "addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewThreadId: %q, body: "Agreed."`, thread["id"]), "comment", `id`)
	reviewCommentsAgree(t, w)
	nodes, _ := obj(obj(w.cl.graphql(w.alice, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { comments(first: 1) { nodes { id } } } } }`, thread["id"])).data["node"])["comments"])["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("alice's thread's comments: %v", nodes)
	}
	root := str(obj(nodes[0])["id"])
	w.reviewMutation("bob", "addPullRequestReviewComment", fmt.Sprintf(`inReplyTo: %q, body: "Also."`, root), "comment", `id`)
	reviewCommentsAgree(t, w)

	// Dana starts a pending review, adds a thread to it and a reply in
	// alice's thread (card 122b), and submits it.
	draft := w.reviewMutation("dana", "addPullRequestReview", fmt.Sprintf(`pullRequestId: %q, body: "Reading."`, pr), "pullRequestReview", reviewSelection)
	w.reviewMutation("dana", "addPullRequestReviewThread", fmt.Sprintf(`pullRequestReviewId: %q, path: "middleware.go", line: 13, body: "Drafted thread."`, draft["id"]), "thread", `id`)
	reviewsAgree(t, w, "owen", "alice", "bob", "erin", "")
	w.reviewMutation("dana", "addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewId: %q, pullRequestReviewThreadId: %q, body: "Drafted reply."`, draft["id"], thread["id"]), "comment", `id`)
	reviewsAgree(t, w, "owen", "alice", "bob", "erin", "")
	done := w.reviewMutation("dana", "submitPullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, event: COMMENT`, draft["id"]), "pullRequestReview", reviewSelection)
	w.reviewReadsBack("dana", done)
	reviewCommentsAgree(t, w)
	reviewsAgree(t, w, everyone...)

	// Bob starts a pending review and deletes it.
	pending := w.reviewMutation("bob", "addPullRequestReview", fmt.Sprintf(`pullRequestId: %q, body: "Drafting."`, pr), "pullRequestReview", reviewSelection)
	reviewsAgree(t, w, "owen", "alice", "dana", "erin", "")
	w.reviewMutation("bob", "deletePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q`, pending["id"]), "pullRequestReview", `id`)
	reviewsAgree(t, w, everyone...)
}
