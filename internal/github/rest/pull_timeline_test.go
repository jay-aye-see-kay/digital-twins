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
// force push and a review; and its review threads as "line-commented"
// items (card 128b) in every threaded pull request of the base world.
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

	// Every threaded pull request of the base world (card 128b).
	for _, n := range []string{"1", "2", "3", "7", "9", "10"} {
		wantLineCommented(t, n, f.get(world.Alice, "/repos/acme/api/issues/"+n+"/timeline?per_page=100").list(t))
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

// wantLineCommented checks that pull request n's timeline items have a
// review thread, each with its node ID and comments.
func wantLineCommented(t *testing.T, n string, items []map[string]any) {
	t.Helper()
	threads := 0
	for _, it := range items {
		if it["event"] != "line-commented" {
			continue
		}
		threads++
		comments, ok := it["comments"].([]any)
		if _, hasNode := it["node_id"]; !ok || len(comments) == 0 || !hasNode {
			t.Errorf("#%s: line-commented item %v", n, it)
		}
	}
	if threads == 0 {
		t.Errorf("#%s: no line-commented item", n)
	}
}
