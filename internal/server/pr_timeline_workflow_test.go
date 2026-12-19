package server

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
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
	gqlIDs, cursor := c.timelinePages(11, "", syncTypes)
	restIDs := c.restTimeline(11, syncKinds())
	if len(gqlIDs) < 4 || !slices.Equal(gqlIDs, restIDs) {
		t.Fatalf("GraphQL items %v, REST items %v", gqlIDs, restIDs)
	}

	bob := lifecycleClient{t: t, srv: c.srv, token: world.Token(world.Bob)}
	bob.object(bob.do(http.MethodPost, "/repos/acme/api/pulls/11/reviews", `{"event":"COMMENT","body":"One more look."}`), http.StatusOK)
	more, _ := c.timelinePages(11, cursor, syncTypes)
	all := c.restTimeline(11, syncKinds())
	if len(more) != 1 || !strings.HasPrefix(more[0], "PullRequestReview:") || !slices.Equal(all, append(gqlIDs, more...)) {
		t.Errorf("after bob's review: resumed %v, REST %v", more, all)
	}
}

// TestConsumerSyncsThreadedPullRequestTimeline is an ordinary client
// workflow over the real HTTP server (not a fidelity recording): a
// review-metrics tool reads acme/api#7's reviews, review threads and
// dismissals a page at a time over GraphQL with itemTypes and cursors
// (https://docs.github.com/en/graphql/reference/objects#pullrequest,
// timelineItems), and over REST following the Link header
// (https://docs.github.com/en/rest/issues/timeline, "line-commented" and
// "reviewed" items). Both give the same items in the same order. bob then
// reviews with a new line comment, alice pushes, and the tool resumes from
// its saved cursor and sees bob's review, his thread and, since the push
// made his approval stale, its dismissal by alice. Where threads and
// dismissals sit is believed, not captured (card 128b).
func TestConsumerSyncsThreadedPullRequestTimeline(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	gqlIDs, cursor := c.timelinePages(7, "", threadTypes)
	restIDs := c.restTimeline(7, threadKinds())
	if !slices.ContainsFunc(gqlIDs, func(s string) bool { return strings.HasPrefix(s, "PullRequestReviewThread:") }) || !slices.Equal(gqlIDs, restIDs) {
		t.Fatalf("GraphQL items %v, REST items %v", gqlIDs, restIDs)
	}

	bob := lifecycleClient{t: t, srv: c.srv, token: world.Token(world.Bob)}
	const pull = "/repos/acme/api/pulls/7"
	head, _ := bob.object(bob.do(http.MethodGet, pull, ""), http.StatusOK)["head"].(map[string]any)
	bob.object(bob.do(http.MethodPost, pull+"/reviews", `{"commit_id":"`+fmt.Sprint(head["sha"])+`","event":"APPROVE","comments":[`+
		`{"path":"middleware.go","line":14,"side":"RIGHT","body":"Fine, but log this."}]}`), http.StatusOK)
	c.object(c.do(http.MethodPut, "/repos/acme/api/contents/stale.txt", `{"message":"Add stale.txt","content":"c3RhbGUK","branch":"`+fmt.Sprint(head["ref"])+`"}`), http.StatusCreated)
	more, _ := c.timelinePages(7, cursor, threadTypes)
	all := c.restTimeline(7, threadKinds())
	kinds := make([]string, 0, len(more))
	for _, m := range more {
		kind, _, _ := strings.Cut(m, ":")
		kinds = append(kinds, kind)
	}
	if !slices.Equal(kinds, []string{"PullRequestReview", "PullRequestReviewThread", "ReviewDismissedEvent"}) || !slices.Equal(all, append(gqlIDs, more...)) {
		t.Errorf("after bob's review and alice's push: resumed %v, REST %v", more, all)
	}
}

// The item types each workflow asks for, and the REST kinds they are.
const (
	syncTypes   = `ISSUE_COMMENT, HEAD_REF_FORCE_PUSHED_EVENT, PULL_REQUEST_COMMIT, PULL_REQUEST_REVIEW`
	threadTypes = `PULL_REQUEST_REVIEW, PULL_REQUEST_REVIEW_THREAD, REVIEW_DISMISSED_EVENT`
)

// syncKinds are the GraphQL types of the REST kinds syncTypes asks for.
func syncKinds() map[string]string {
	return map[string]string{"commented": "IssueComment", "head_ref_force_pushed": "HeadRefForcePushedEvent", "committed": "PullRequestCommit", "reviewed": "PullRequestReview"}
}

// threadKinds are the GraphQL types of the REST kinds threadTypes asks for.
func threadKinds() map[string]string {
	return map[string]string{"reviewed": "PullRequestReview", "line-commented": "PullRequestReviewThread", "review_dismissed": "ReviewDismissedEvent"}
}

// timelinePages reads pull request number's timeline after cursor, two
// items of itemTypes a page, and returns each item as "type:node ID" (a
// commit's node ID is its commit's) and the last cursor.
func (c lifecycleClient) timelinePages(number int, after, itemTypes string) ([]string, string) {
	c.t.Helper()
	var out []string
	for range 50 {
		args := `first: 2, itemTypes: [` + itemTypes + `]`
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
		c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: `+strconv.Itoa(number)+`) { timelineItems(`+args+`) {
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

// restTimeline reads pull request number's whole timeline over REST, two
// items a page by the Link header, as timelinePages names its items, keeping
// only the kinds in types.
func (c lifecycleClient) restTimeline(number int, types map[string]string) []string {
	c.t.Helper()
	var out []string
	path := fmt.Sprintf("/repos/acme/api/issues/%d/timeline?per_page=2", number)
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
