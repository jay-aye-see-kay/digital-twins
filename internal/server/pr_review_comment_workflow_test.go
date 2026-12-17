package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerPostsReviewComment is an ordinary client workflow over the
// real HTTP server (not a fidelity recording), as a review bot comments on
// lines of a diff with octokit's pulls.createReviewComment: alice asks bob
// to review her acme/api#7; bob reads the head and comments on lines 11 to
// 13 of middleware.go, follows the 201's Location to the comment, and dana
// answers it with in_reply_to. A syncing consumer then sees one new thread in
// GraphQL with both comments at the range bob chose, each comment in a
// COMMENTED review of its own in REST, and bob's review request ended.
// bob's comment off the diff is refused and changes nothing.
//
// Sources: "Create a review comment for a pull request" (201 with the
// comment and its Location; line, side, start_line, start_side,
// subject_type; in_reply_to),
// https://docs.github.com/en/rest/pulls/comments?apiVersion=2022-11-28#create-a-review-comment-for-a-pull-request;
// "Get all requested reviewers for a pull request" ("Once a requested
// reviewer submits a review, they are no longer considered a requested
// reviewer"),
// https://docs.github.com/en/rest/pulls/review-requests?apiVersion=2022-11-28;
// PullRequest.reviewThreads,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
func TestConsumerPostsReviewComment(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, dana := alice, alice
	bob.token, dana.token = world.Token(world.Bob), world.Token(world.Dana)
	alice.object(alice.do(http.MethodPost, pull7+"/requested_reviewers", `{"reviewers":["bob"]}`), http.StatusCreated)
	before := alice.threads()

	head, _ := bob.object(bob.do(http.MethodGet, pull7, ""), http.StatusOK)["head"].(map[string]any)
	sha := fmt.Sprint(head["sha"])
	posted := bob.do(http.MethodPost, pull7+"/comments", `{"commit_id":"`+sha+`","path":"middleware.go","start_line":11,"start_side":"RIGHT","line":13,"side":"RIGHT","body":"Time the handler only."}`)
	root := bob.object(posted, http.StatusCreated)
	loc := posted.header.Get("Location")
	if !strings.HasPrefix(loc, alice.srv.URL+"/") || loc != root["url"] {
		t.Fatalf("Location %q, url %v: not a link into the twin", loc, root["url"])
	}
	if got := alice.object(alice.do(http.MethodGet, strings.TrimPrefix(loc, alice.srv.URL), ""), http.StatusOK); got["id"] != root["id"] || got["body"] != root["body"] {
		t.Errorf("the comment at its Location: %v", got)
	}

	reply := dana.object(dana.do(http.MethodPost, pull7+"/comments", fmt.Sprintf(`{"commit_id":"%s","path":"middleware.go","in_reply_to":%v,"body":"Agreed."}`, sha, root["id"])), http.StatusCreated)
	if reply["in_reply_to_id"] != root["id"] || reply["line"] != root["line"] || reply["pull_request_review_id"] == root["pull_request_review_id"] {
		t.Errorf("the reply: %v", reply)
	}
	for _, c := range []map[string]any{root, reply} {
		if r := seen(alice, fmt.Sprint(c["pull_request_review_id"])); r != "COMMENTED" {
			t.Errorf("comment %v's review reads %q", c["id"], r)
		}
	}
	if users, teams := alice.requested(pull7); len(users)+len(teams) != 0 {
		t.Errorf("still asked after bob's comment: %v %v", users, teams)
	}
	threads := alice.threads()
	if want := append(slices.Clone(before), "middleware.go 11-13 RIGHT LINE: bob Time the handler only. | dana Agreed."); !slices.Equal(threads, want) {
		t.Errorf("the threads in GraphQL: %q, want %q", threads, want)
	}

	if r := bob.do(http.MethodPost, pull7+"/comments", `{"commit_id":"`+sha+`","path":"middleware.go","line":40,"body":"Off the diff."}`); r.status != http.StatusNotImplemented {
		t.Errorf("a comment off the diff: %d %s", r.status, r.body)
	}
	if again := alice.threads(); !slices.Equal(again, threads) {
		t.Errorf("after the refusal: %q", again)
	}
}

// threads are acme/api#7's review threads in GraphQL as c sees them, each
// its place and its comments' authors and bodies.
func (c lifecycleClient) threads() []string {
	c.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					Nodes []struct {
						Path, DiffSide, SubjectType string
						Line, StartLine             int
						Comments                    struct {
							Nodes []struct {
								Body   string
								Author struct{ Login string }
							}
						}
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviewThreads(first:10) { nodes { path line startLine diffSide subjectType comments(first:10) { nodes { body author { login } } } } } } } }`, &data)
	nodes := data.Repository.PullRequest.ReviewThreads.Nodes
	out := make([]string, 0, len(nodes))
	for _, th := range nodes {
		comments := make([]string, 0, len(th.Comments.Nodes))
		for _, cm := range th.Comments.Nodes {
			comments = append(comments, cm.Author.Login+" "+cm.Body)
		}
		out = append(out, fmt.Sprintf("%s %d-%d %s %s: %s", th.Path, th.StartLine, th.Line, th.DiffSide, th.SubjectType, strings.Join(comments, " | ")))
	}
	return out
}
