package server

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRepliesToReviewComment is an ordinary client workflow over
// the real HTTP server (not a fidelity recording), as a review tool answers
// inline comments with octokit's pulls.createReplyForReviewComment: bob
// comments on line 14 of middleware.go in alice's acme/api#7; alice lists
// the pull request's review comments, finds bob's thread (no
// in_reply_to_id) and replies to it, follows the 201's Location, and dana
// replies too. A syncing consumer then sees the thread in GraphQL with the
// three comments in order, each reply's replyTo bob's comment, and each
// reply a COMMENTED review of its own in REST. alice's reply to a reply,
// and to bob's comment through another pull request, are refused and
// change nothing.
//
// Sources: "Create a reply for a review comment" (201 with the reply and
// its Location; a top-level comment's ID; "Replies to replies are not
// supported"; 404),
// https://docs.github.com/en/rest/pulls/comments?apiVersion=2022-11-28#create-a-reply-for-a-review-comment;
// "List review comments on a pull request" (in_reply_to_id),
// https://docs.github.com/en/rest/pulls/comments?apiVersion=2022-11-28#list-review-comments-on-a-pull-request;
// PullRequestReviewComment.replyTo,
// https://docs.github.com/en/graphql/reference/objects#pullrequestreviewcomment.
func TestConsumerRepliesToReviewComment(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, dana := alice, alice
	bob.token, dana.token = world.Token(world.Bob), world.Token(world.Dana)
	before := alice.threads()

	head, _ := bob.object(bob.do(http.MethodGet, pull7, ""), http.StatusOK)["head"].(map[string]any)
	root := bob.object(bob.do(http.MethodPost, pull7+"/comments", `{"commit_id":"`+fmt.Sprint(head["sha"])+`","path":"middleware.go","line":14,"body":"Sample these?"}`), http.StatusCreated)

	var found map[string]any
	for _, c := range alice.list(alice.do(http.MethodGet, pull7+"/comments?per_page=100", "")) {
		if _, reply := c["in_reply_to_id"]; !reply && c["body"] == "Sample these?" {
			found = c
		}
	}
	if found == nil || found["id"] != root["id"] {
		t.Fatalf("bob's comment in the list: %v", found)
	}
	posted := alice.do(http.MethodPost, fmt.Sprintf("%s/comments/%v/replies", pull7, found["id"]), `{"body":"Only in staging."}`)
	reply := alice.object(posted, http.StatusCreated)
	loc := posted.header.Get("Location")
	if !strings.HasPrefix(loc, alice.srv.URL+"/") || loc != reply["url"] {
		t.Fatalf("Location %q, url %v: not a link into the twin", loc, reply["url"])
	}
	if got := bob.object(bob.do(http.MethodGet, strings.TrimPrefix(loc, alice.srv.URL), ""), http.StatusOK); got["id"] != reply["id"] || got["in_reply_to_id"] != root["id"] || got["line"] != root["line"] {
		t.Errorf("the reply at its Location: %v", got)
	}
	dana.object(dana.do(http.MethodPost, fmt.Sprintf("%s/comments/%v/replies", pull7, root["id"]), `{"body":"+1"}`), http.StatusCreated)

	// A current one-line thread's startLine is its line (observed,
	// docs/graphql-pull-requests.md).
	thread := "middleware.go 14-14 RIGHT LINE: bob Sample these? | alice Only in staging. | dana +1"
	threads := alice.threads()
	if want := append(slices.Clone(before), thread); !slices.Equal(threads, want) {
		t.Errorf("the threads in GraphQL: %q, want %q", threads, want)
	}
	if got := alice.repliesTo(fmt.Sprint(root["id"])); got != 2 {
		t.Errorf("GraphQL comments replying to bob's: %d", got)
	}
	if r := seen(bob, fmt.Sprint(reply["pull_request_review_id"])); r != "COMMENTED" {
		t.Errorf("the reply's review reads %q", r)
	}

	for _, path := range []string{
		fmt.Sprintf("%s/comments/%v/replies", pull7, reply["id"]),
		fmt.Sprintf("/repos/acme/api/pulls/3/comments/%v/replies", root["id"]),
	} {
		if r := alice.do(http.MethodPost, path, `{"body":"Again."}`); r.status != http.StatusNotImplemented && r.status != http.StatusNotFound {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	if again := alice.threads(); !slices.Equal(again, threads) {
		t.Errorf("after the refusals: %q", again)
	}
}

// repliesTo counts acme/api#7's review comments in GraphQL whose replyTo is
// comment id.
func (c lifecycleClient) repliesTo(id string) int {
	c.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					Nodes []struct {
						Comments struct {
							Nodes []struct {
								ReplyTo *struct {
									DatabaseID int `json:"databaseId"`
								}
							}
						}
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviewThreads(first:10) { nodes { comments(first:10) { nodes { replyTo { databaseId } } } } } } } }`, &data)
	n := 0
	for _, th := range data.Repository.PullRequest.ReviewThreads.Nodes {
		for _, cm := range th.Comments.Nodes {
			if cm.ReplyTo != nil && strconv.Itoa(cm.ReplyTo.DatabaseID) == id {
				n++
			}
		}
	}
	return n
}
