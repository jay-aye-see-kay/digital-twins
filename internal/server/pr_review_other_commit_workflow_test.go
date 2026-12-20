package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReviewsAnEarlierCommit is an ordinary client workflow over
// the real HTTP server (not a fidelity recording), as a review bot that
// read a pull request's head before a push comments on what it read: bob
// reads acme/api#11's head, alice then pushes over routes.go's metrics line
// through the contents API, and bob comments with commit_id the head he
// read, on the line after the metrics line and on the metrics line itself.
// A syncing consumer reads both back over GraphQL: the first follows the
// code to the head (not outdated, line one lower), the second is outdated
// (line null) on the commit bob sent; both have the commit bob sent as
// their originalCommit. A commit_id that isn't one of the pull request's
// commits, the base's, is refused (501) and changes nothing.
//
// Sources: "Create a review comment for a pull request" (commit_id: "The
// SHA of the commit needing a comment. Not using the latest commit SHA may
// render your comment outdated if a subsequent commit modifies the line
// you specify"),
// https://docs.github.com/en/rest/pulls/comments?apiVersion=2022-11-28#create-a-review-comment-for-a-pull-request.
// Believed, not captured (card 134b).
func TestConsumerReviewsAnEarlierCommit(t *testing.T) {
	t.Parallel()
	const pull11 = "/repos/acme/api/pulls/11"
	bob := newLifecycleClient(t)
	bob.token = world.Token(world.Bob)
	alice := bob
	alice.token = world.Token(world.Alice)
	headOf := func() string {
		head, _ := bob.object(bob.do(http.MethodGet, pull11, ""), http.StatusOK)["head"].(map[string]any)
		return fmt.Sprint(head["sha"])
	}
	read := headOf()

	file := alice.object(alice.do(http.MethodGet, "/repos/acme/api/contents/routes.go?ref=rework-routes", ""), http.StatusOK)
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(fmt.Sprint(file["content"]), "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	const metrics = "\tmux.Handle(\"/metrics\", Metrics())\n"
	at := strings.Index(string(raw), metrics)
	if at < 0 {
		t.Fatalf("routes.go: %q", raw)
	}
	line := 1 + strings.Count(string(raw)[:at], "\n")
	changed := strings.Replace(string(raw), metrics, "\t// Metrics are served on their own port now.\n\tmux.Handle(\"/debug\", Debug())\n", 1)
	alice.object(alice.do(http.MethodPut, "/repos/acme/api/contents/routes.go", fmt.Sprintf(`{"message":"Serve /debug","content":%q,"sha":%q,"branch":"rework-routes"}`,
		base64.StdEncoding.EncodeToString([]byte(changed)), fmt.Sprint(file["sha"]))), http.StatusOK)
	head := headOf()
	if head == read {
		t.Fatal("the push didn't move the head")
	}

	bob.object(bob.do(http.MethodPost, pull11+"/comments", fmt.Sprintf(`{"commit_id":%q,"path":"routes.go","line":%d,"body":"Is health checked first?"}`, read, line+1)), http.StatusCreated)
	bob.object(bob.do(http.MethodPost, pull11+"/comments", fmt.Sprintf(`{"commit_id":%q,"path":"routes.go","line":%d,"body":"Is /metrics authenticated?"}`, read, line)), http.StatusCreated)

	threads := earlierThreads(bob)
	want := []string{
		fmt.Sprintf("%d/%d false %s/%s Is health checked first?", line+2, line+1, head[:7], read[:7]),
		fmt.Sprintf("0/%d true %s/%s Is /metrics authenticated?", line, read[:7], read[:7]),
	}
	if strings.Join(threads, "\n") != strings.Join(want, "\n") {
		t.Errorf("the threads in GraphQL:\n%s\nwant\n%s", strings.Join(threads, "\n"), strings.Join(want, "\n"))
	}

	base, _ := bob.object(bob.do(http.MethodGet, pull11, ""), http.StatusOK)["base"].(map[string]any)
	if r := bob.do(http.MethodPost, pull11+"/comments", fmt.Sprintf(`{"commit_id":%q,"path":"routes.go","line":%d,"body":"On the base."}`, base["sha"], line)); r.status != http.StatusNotImplemented {
		t.Errorf("a commit that isn't the pull request's: %d %s", r.status, r.body)
	}
	if again := earlierThreads(bob); strings.Join(again, "\n") != strings.Join(threads, "\n") {
		t.Errorf("after the refusal: %q", again)
	}
}

// earlierThreads are acme/api#11's review threads in GraphQL as c sees
// them: the line and original line, whether it is outdated, the first
// comment's commit and original commit (abbreviated), and its body.
func earlierThreads(c lifecycleClient) []string {
	c.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					Nodes []struct {
						Line, OriginalLine int
						IsOutdated         bool
						Comments           struct {
							Nodes []struct {
								Body                   string
								Commit, OriginalCommit struct{ AbbreviatedOid string }
							}
						}
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:11) { reviewThreads(first:10) { nodes { line originalLine isOutdated comments(first:1) { nodes { body commit { abbreviatedOid } originalCommit { abbreviatedOid } } } } } } } }`, &data)
	nodes := data.Repository.PullRequest.ReviewThreads.Nodes
	out := make([]string, 0, len(nodes))
	for _, th := range nodes {
		if len(th.Comments.Nodes) == 0 {
			c.t.Fatalf("a thread without comments: %+v", th)
		}
		cm := th.Comments.Nodes[0]
		out = append(out, fmt.Sprintf("%d/%d %t %s/%s %s", th.Line, th.OriginalLine, th.IsOutdated, cm.Commit.AbbreviatedOid, cm.OriginalCommit.AbbreviatedOid, cm.Body))
	}
	return out
}
