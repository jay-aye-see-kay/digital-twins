package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerCommentsByPosition is an ordinary client workflow over the
// real HTTP server (not a fidelity recording), as an older review bot
// comments with the deprecated diff position and a newer one comments on a
// range from a removed or context line to an added one: bob reads
// acme/api#11's head and comments at position 4 of routes.go (its diff is
// one hunk, @@ -5,6 +5,7 @@, adding new line 8 at position 4), then on old
// line 6 to new line 8 (start_side LEFT, side RIGHT). A syncing consumer
// reads both back over GraphQL: the first at line 8 on the RIGHT with
// position and originalPosition 4 and the hunk up to the added line, the
// second with startDiffSide LEFT. A position past the diff is refused (501)
// and changes nothing.
//
// Sources: "Create a review comment for a pull request" (position: "The
// position in the diff where you want to add a review comment ... the
// number of lines down from the first "@@" hunk header"; start_side),
// https://docs.github.com/en/rest/pulls/comments?apiVersion=2022-11-28#create-a-review-comment-for-a-pull-request;
// PullRequestReviewThread.startDiffSide and PullRequestReviewComment.position,
// https://docs.github.com/en/graphql/reference/objects#pullrequestreviewthread.
// Believed, not captured: placing by position and ranges across the sides
// (card 134); reading position and diffHunk is captured (diffs 062).
func TestConsumerCommentsByPosition(t *testing.T) {
	t.Parallel()
	const pull11 = "/repos/acme/api/pulls/11"
	bob := newLifecycleClient(t)
	bob.token = world.Token(world.Bob)
	head, _ := bob.object(bob.do(http.MethodGet, pull11, ""), http.StatusOK)["head"].(map[string]any)
	sha := fmt.Sprint(head["sha"])

	byPosition := bob.object(bob.do(http.MethodPost, pull11+"/comments", `{"commit_id":"`+sha+`","path":"routes.go","position":4,"body":"Is /metrics authenticated?"}`), http.StatusCreated)
	if fmt.Sprintf("%v %v %v", byPosition["line"], byPosition["side"], byPosition["position"]) != "8 RIGHT 4" {
		t.Errorf("the comment by position: %v", byPosition)
	}
	across := bob.object(bob.do(http.MethodPost, pull11+"/comments", `{"commit_id":"`+sha+`","path":"routes.go","start_line":6,"start_side":"LEFT","line":8,"side":"RIGHT","body":"From the old routes to the new."}`), http.StatusCreated)
	if fmt.Sprintf("%v %v", across["start_side"], across["side"]) != "LEFT RIGHT" {
		t.Errorf("the range across the sides: %v", across)
	}

	threads := positionThreads(bob)
	want := []string{
		"routes.go 8-8 <nil>-RIGHT 4/4 Is /metrics authenticated? +\tmux.Handle(\"/metrics\", Metrics())",
		"routes.go 6-8 LEFT-RIGHT 4/4 From the old routes to the new. +\tmux.Handle(\"/metrics\", Metrics())",
	}
	if strings.Join(threads, "\n") != strings.Join(want, "\n") {
		t.Errorf("the threads in GraphQL:\n%s\nwant\n%s", strings.Join(threads, "\n"), strings.Join(want, "\n"))
	}

	if r := bob.do(http.MethodPost, pull11+"/comments", `{"commit_id":"`+sha+`","path":"routes.go","position":40,"body":"Off the diff."}`); r.status != http.StatusNotImplemented {
		t.Errorf("a position past the diff: %d %s", r.status, r.body)
	}
	if again := positionThreads(bob); strings.Join(again, "\n") != strings.Join(threads, "\n") {
		t.Errorf("after the refusal: %q", again)
	}
}

// positionThreads are acme/api#11's review threads in GraphQL as c sees
// them: the place, the sides, the first comment's position and original
// position, its body and its hunk's last line.
func positionThreads(c lifecycleClient) []string {
	c.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					Nodes []struct {
						Path            string
						StartDiffSide   *string
						DiffSide        string
						Line, StartLine int
						Comments        struct {
							Nodes []struct {
								Body, DiffHunk             string
								Position, OriginalPosition int
							}
						}
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:11) { reviewThreads(first:10) { nodes { path line startLine diffSide startDiffSide comments(first:1) { nodes { body diffHunk position originalPosition } } } } } } }`, &data)
	nodes := data.Repository.PullRequest.ReviewThreads.Nodes
	out := make([]string, 0, len(nodes))
	for _, th := range nodes {
		start := "<nil>"
		if th.StartDiffSide != nil {
			start = *th.StartDiffSide
		}
		if len(th.Comments.Nodes) == 0 {
			c.t.Fatalf("a thread without comments: %+v", th)
		}
		cm := th.Comments.Nodes[0]
		lines := strings.Split(cm.DiffHunk, "\n")
		out = append(out, fmt.Sprintf("%s %d-%d %s-%s %d/%d %s %s", th.Path, th.StartLine, th.Line, start, th.DiffSide, cm.Position, cm.OriginalPosition, cm.Body, lines[len(lines)-1]))
	}
	return out
}
