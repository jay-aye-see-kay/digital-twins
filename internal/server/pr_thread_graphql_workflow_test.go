package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// threadComment is a review comment as these workflows read it.
type threadComment struct {
	ID         string
	DatabaseID int
	Body       string
}

// TestConsumerTendsThreadsOverGraphQL is an ordinary client workflow over
// the real HTTP server (not a fidelity recording), as a GraphQL review tool
// tends acme/api#7's seeded thread: dana edits her comment, alice replies
// and deletes her reply, then resolves the thread and unresolves it, and bob
// marks a file viewed and unmarks it. REST reads the comments after each
// change; the thread's resolution and the viewed file are GraphQL's alone.
//
// Sources: the mutations updatePullRequestReviewComment,
// deletePullRequestReviewComment, resolveReviewThread,
// unresolveReviewThread, markFileAsViewed and unmarkFileAsViewed,
// https://docs.github.com/en/graphql/reference/mutations#resolvereviewthread;
// "Get a review comment for a pull request",
// https://docs.github.com/en/rest/pulls/comments?apiVersion=2022-11-28.
func TestConsumerTendsThreadsOverGraphQL(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, dana := alice, alice
	bob.token = world.Token(world.Bob)
	dana.token = world.Token(world.Dana)

	var threads struct {
		Repository struct {
			PullRequest struct {
				ID            string
				ReviewThreads struct {
					Nodes []struct {
						ID         string
						IsResolved bool
						Comments   struct{ Nodes []threadComment }
					}
				}
			}
		}
	}
	read := func() {
		alice.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { id reviewThreads(first:10) { nodes { id isResolved comments(first:10) { nodes { id databaseId body } } } } } } }`, &threads)
	}
	read()
	pull := threads.Repository.PullRequest.ID
	thread := threads.Repository.PullRequest.ReviewThreads.Nodes[0]
	root := thread.Comments.Nodes[0]
	rootPath := fmt.Sprintf("/repos/acme/api/pulls/comments/%d", root.DatabaseID)

	dana.graphql(fmt.Sprintf(`mutation { updatePullRequestReviewComment(input: {pullRequestReviewCommentId: %q, body: "Edited over GraphQL."}) { pullRequestReviewComment { id } } }`, root.ID), &struct{}{})
	if got := alice.object(alice.do(http.MethodGet, rootPath, ""), http.StatusOK); got["body"] != "Edited over GraphQL." {
		t.Errorf("the edited comment over REST: %v", got)
	}

	repliesAndDeletes(t, alice, thread.ID)

	alice.graphql(fmt.Sprintf(`mutation { resolveReviewThread(input: {threadId: %q}) { thread { id } } }`, thread.ID), &struct{}{})
	read()
	if got := threads.Repository.PullRequest.ReviewThreads.Nodes[0]; !got.IsResolved || len(got.Comments.Nodes) != 1 {
		t.Errorf("the resolved thread: %+v", got)
	}
	bob.graphql(fmt.Sprintf(`mutation { unresolveReviewThread(input: {threadId: %q}) { thread { id } } }`, thread.ID), &struct{}{})
	read()
	if threads.Repository.PullRequest.ReviewThreads.Nodes[0].IsResolved {
		t.Error("the thread is still resolved")
	}

	viewsFile(t, alice, bob, pull)
}

// viewsFile: bob marks acme/api#7's middleware.go viewed, which alice
// doesn't see, and unmarks it.
func viewsFile(t *testing.T, alice, bob lifecycleClient, pull string) {
	t.Helper()
	viewed := func(c lifecycleClient) string {
		var files struct {
			Node struct {
				Files struct {
					Nodes []struct{ Path, ViewerViewedState string }
				}
			}
		}
		c.graphql(fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { files(first: 100) { nodes { path viewerViewedState } } } } }`, pull), &files)
		for _, f := range files.Node.Files.Nodes {
			if f.Path == "middleware.go" {
				return f.ViewerViewedState
			}
		}
		t.Fatal("acme/api#7 lacks middleware.go")
		return ""
	}
	bob.graphql(fmt.Sprintf(`mutation { markFileAsViewed(input: {pullRequestId: %q, path: "middleware.go"}) { pullRequest { id } } }`, pull), &struct{}{})
	if b, a := viewed(bob), viewed(alice); b != "VIEWED" || a != "UNVIEWED" {
		t.Errorf("after bob's mark: bob reads %s, alice %s", b, a)
	}
	bob.graphql(fmt.Sprintf(`mutation { unmarkFileAsViewed(input: {pullRequestId: %q, path: "middleware.go"}) { pullRequest { id } } }`, pull), &struct{}{})
	if b := viewed(bob); b != "UNVIEWED" {
		t.Errorf("after bob's unmark: %s", b)
	}
}

// repliesAndDeletes: alice replies in thread and deletes the reply, which
// REST then doesn't find.
func repliesAndDeletes(t *testing.T, alice lifecycleClient, thread string) {
	t.Helper()
	var replied struct {
		AddPullRequestReviewThreadReply struct{ Comment threadComment }
	}
	alice.graphql(fmt.Sprintf(`mutation { addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: %q, body: "Done."}) { comment { id databaseId body } } }`, thread), &replied)
	reply := replied.AddPullRequestReviewThreadReply.Comment
	replyPath := fmt.Sprintf("/repos/acme/api/pulls/comments/%d", reply.DatabaseID)
	alice.object(alice.do(http.MethodGet, replyPath, ""), http.StatusOK)
	alice.graphql(fmt.Sprintf(`mutation { deletePullRequestReviewComment(input: {id: %q}) { pullRequestReviewComment { id } } }`, reply.ID), &struct{}{})
	if r := alice.do(http.MethodGet, replyPath, ""); r.status != http.StatusNotFound {
		t.Errorf("the deleted reply over REST: %d %s", r.status, r.body)
	}
}
