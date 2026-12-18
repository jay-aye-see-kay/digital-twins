package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestThreadMutationsReadBackAcrossAPIs (card 125): dana edits her comment
// on acme/api#7 with updatePullRequestReviewComment, alice replies, deletes
// the reply with deletePullRequestReviewComment, and resolves and
// unresolves the thread, and dana marks a file viewed and unmarks it. After
// each step REST reads what GraphQL answered, and the pull request's review
// comments, reviews, files and the pull request agree through both APIs for
// every kind of viewer.
func TestThreadMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	who := []string{"owen", "alice", "dana", "erin", ""}
	agree := func() {
		t.Helper()
		for _, e := range []string{"pull request review comments", "review comments by ID", "pull request reviews", "comments of each review", "pull request"} {
			entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
		}
	}
	threads := obj(obj(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) {
		reviewThreads(first: 1) { nodes { id comments(first: 1) { nodes { id databaseId } } } } } } }`).data["repository"])["pullRequest"])["reviewThreads"])
	thread := obj(list(threads["nodes"])[0])
	root := obj(list(obj(thread["comments"])["nodes"])[0])

	edited := w.reviewMutation("dana", "updatePullRequestReviewComment", fmt.Sprintf(`pullRequestReviewCommentId: %q, body: "Use slog."`, root["id"]), "pullRequestReviewComment", `body updatedAt`)
	rest := w.send("edit", http.MethodGet, fmt.Sprintf("/repos/acme/api/pulls/comments/%v", root["databaseId"]), "", http.StatusOK)
	if rest["body"] != edited["body"] || rest["updated_at"] != edited["updatedAt"] {
		t.Errorf("edited: GraphQL %v, REST %v %v", edited, rest["body"], rest["updated_at"])
	}
	agree()

	reply := w.reviewMutation("alice", "addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewThreadId: %q, body: "Done."`, thread["id"]), "comment", `id databaseId`)
	w.reviewMutation("alice", "deletePullRequestReviewComment", fmt.Sprintf(`id: %q`, reply["id"]), "pullRequestReviewComment", `id`)
	if r := w.cl.send(http.MethodGet, fmt.Sprintf("/repos/acme/api/pulls/comments/%v", reply["databaseId"]), w.alice.Token, "", ""); r.status != http.StatusNotFound {
		t.Errorf("the deleted reply over REST: %d %s", r.status, r.raw)
	}
	agree()

	for _, m := range []string{"resolveReviewThread", "unresolveReviewThread"} {
		w.reviewMutation("alice", m, fmt.Sprintf(`threadId: %q`, thread["id"]), "thread", `isResolved`)
		agree()
	}

	// A viewed file is GraphQL's alone: the files still agree for everyone.
	pull := str(obj(obj(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { id } } }`).data["repository"])["pullRequest"])["id"])
	for _, m := range []string{"markFileAsViewed", "unmarkFileAsViewed"} {
		w.reviewMutation("dana", m, fmt.Sprintf(`pullRequestId: %q, path: "middleware.go"`, pull), "pullRequest", `id`)
		for _, e := range []string{"pull request files", "pull request"} {
			entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
		}
	}
}
