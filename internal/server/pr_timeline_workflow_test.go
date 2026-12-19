package server

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerSyncsPullRequestTimeline is an ordinary client workflow over
// the real HTTP server (not a fidelity recording): a review-metrics tool
// reads acme/api#11's timeline (its comment, force push, commit and review)
// a page at a time over GraphQL with itemTypes and cursors
// (https://docs.github.com/en/graphql/reference/objects#pullrequest,
// timelineItems), and over REST following the Link header
// (https://docs.github.com/en/rest/issues/timeline). Both give the same
// items in the same order. bob then reviews, and the tool resumes from its
// saved GraphQL cursor and sees only the new review. Where items sit
// relative to each other is believed, not captured (card 128).
func TestConsumerSyncsPullRequestTimeline(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	gqlIDs, cursor := c.timelinePages("")
	restIDs := c.restTimeline()
	if len(gqlIDs) < 4 || !slices.Equal(gqlIDs, restIDs) {
		t.Fatalf("GraphQL items %v, REST items %v", gqlIDs, restIDs)
	}

	bob := lifecycleClient{t: t, srv: c.srv, token: world.Token(world.Bob)}
	bob.object(bob.do(http.MethodPost, "/repos/acme/api/pulls/11/reviews", `{"event":"COMMENT","body":"One more look."}`), http.StatusOK)
	more, _ := c.timelinePages(cursor)
	all := c.restTimeline()
	if len(more) != 1 || !strings.HasPrefix(more[0], "PullRequestReview:") || !slices.Equal(all, append(gqlIDs, more...)) {
		t.Errorf("after bob's review: resumed %v, REST %v", more, all)
	}
}

// timelinePages reads #11's timeline after cursor, two items a page, and
// returns each item as "type:node ID" (a commit's node ID is its commit's)
// and the last cursor.
func (c lifecycleClient) timelinePages(after string) ([]string, string) {
	c.t.Helper()
	var out []string
	for range 50 {
		args := `first: 2, itemTypes: [ISSUE_COMMENT, HEAD_REF_FORCE_PUSHED_EVENT, PULL_REQUEST_COMMIT, PULL_REQUEST_REVIEW]`
		if after != "" {
			args += fmt.Sprintf(", after: %q", after)
		}
		var read struct {
			Repository struct {
				PullRequest struct {
					TimelineItems struct {
						PageInfo struct {
							HasNextPage bool
							EndCursor   string
						}
						Nodes []struct {
							Typename string `json:"__typename"`
							ID       string
							Commit   struct{ ID string }
						}
					}
				}
			}
		}
		c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { timelineItems(`+args+`) {
			pageInfo { hasNextPage endCursor }
			nodes { __typename ... on Node { id } ... on PullRequestCommit { commit { id } } } } } } }`, &read)
		items := read.Repository.PullRequest.TimelineItems
		for _, n := range items.Nodes {
			id := n.ID
			if n.Typename == "PullRequestCommit" {
				id = n.Commit.ID
			}
			out = append(out, n.Typename+":"+id)
		}
		if items.PageInfo.EndCursor != "" {
			after = items.PageInfo.EndCursor
		}
		if !items.PageInfo.HasNextPage {
			return out, after
		}
	}
	c.t.Fatal("more than 50 pages")
	return nil, ""
}

var nextLink = regexp.MustCompile(`<([^>]+)>; rel="next"`)

// restTimeline reads #11's whole timeline over REST, two items a page by
// the Link header, as timelinePages names its items, leaving out the kinds
// timelinePages doesn't ask for.
func (c lifecycleClient) restTimeline() []string {
	c.t.Helper()
	types := map[string]string{"commented": "IssueComment", "head_ref_force_pushed": "HeadRefForcePushedEvent", "committed": "PullRequestCommit", "reviewed": "PullRequestReview"}
	var out []string
	path := "/repos/acme/api/issues/11/timeline?per_page=2"
	for range 50 {
		r := c.do(http.MethodGet, path, "")
		for _, it := range c.list(r) {
			if typ, ok := types[fmt.Sprint(it["event"])]; ok {
				out = append(out, typ+":"+fmt.Sprint(it["node_id"]))
			}
		}
		m := nextLink.FindStringSubmatch(r.header.Get("Link"))
		if m == nil {
			return out
		}
		path = strings.TrimPrefix(m[1], c.srv.URL)
	}
	c.t.Fatal("more than 50 pages")
	return nil
}
