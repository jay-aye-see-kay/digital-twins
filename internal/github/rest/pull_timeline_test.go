package rest

import (
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A pull request's timeline over REST (card 128): its reviews as "reviewed"
// and its commits as "committed" among the issue's events and comments, as
// GraphQL's PullRequest.timelineItems orders them (the agreement suite
// checks the two agree), in the base world's acme/api#11, which has a
// force push and a review; acme/api#7's review threads are not implemented.
func TestPullRequestTimeline(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.get(world.Alice, "/repos/acme/api/issues/11/timeline?per_page=100")
	wantStatus(t, r, http.StatusOK, "")
	items := r.list(t)
	kinds := eventKinds(items)
	if !slices.Contains(kinds, "reviewed") || !slices.Contains(kinds, "committed") {
		t.Fatalf("timeline = %v, want reviews and commits", kinds)
	}
	for _, it := range items {
		switch it["event"] {
		case "reviewed":
			for _, k := range []string{"id", "node_id", "user", "body", "state", "commit_id", "html_url", "pull_request_url", "_links", "author_association", "submitted_at"} {
				if _, ok := it[k]; !ok {
					t.Errorf("reviewed item without %s: %v", k, it)
				}
			}
		case "committed":
			for _, k := range []string{"sha", "node_id", "url", "html_url", "author", "committer", "tree", "message", "parents", "verification"} {
				if _, ok := it[k]; !ok {
					t.Errorf("committed item without %s: %v", k, it)
				}
			}
		}
	}

	if r := f.get(world.Alice, "/repos/acme/api/issues/7/timeline"); r.Status != http.StatusNotImplemented {
		t.Errorf("a pull request with review threads: status %d, want 501", r.Status)
	}

	// A review submitted later is the last item.
	wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/pulls/11/reviews", `{"event":"COMMENT","body":"Ship it."}`), http.StatusOK, "")
	after := f.get(world.Alice, "/repos/acme/api/issues/11/timeline?per_page=100").list(t)
	if last := after[len(after)-1]; last["event"] != "reviewed" || last["body"] != "Ship it." {
		t.Errorf("last item = %v, want bob's review", last)
	}
	if len(after) != len(items)+1 {
		t.Errorf("%d items after one review, want %d", len(after), len(items)+1)
	}
}
