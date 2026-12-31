package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
)

// TestOneMemoAnswersEveryRequest: requests answered from one Memo, which goes on from each to
// the next, answer as each does by itself. So what a Memo keeps is right for whoever asks
// next, and nobody who was given it changed it.
func TestOneMemoAnswersEveryRequest(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	memo := prdb.WithMemo(t.Context())
	repo := "/repos/acme/api"
	for _, path := range []string{
		repo, repo + "/pulls?state=all&per_page=100", repo + "/issues?state=all&per_page=100",
		repo + "/pulls/1", repo + "/pulls/3", repo + "/pulls/3/comments", repo + "/pulls/3/reviews", repo + "/pulls/3/commits", repo + "/pulls/3/files",
		repo + "/pulls/comments", repo + "/issues/comments", repo + "/issues/3", repo + "/issues/3/comments", repo + "/issues/3/timeline", repo + "/issues/3/events",
		repo + "/commits", repo + "/commits/main", repo + "/commits/main/check-runs", repo + "/commits/main/check-suites", repo + "/commits/main/status",
		repo + "/branches", repo + "/labels", repo + "/milestones", repo + "/collaborators", repo + "/forks", repo + "/releases", repo + "/deployments",
		repo + "/actions/runs", repo + "/actions/workflows", "/user/repos", "/user/issues", "/orgs/acme/repos",
		"/search/issues?q=repo:acme/api", "/search/repositories?q=api", "/search/commits?q=repo:acme/api+fix",
	} {
		ask := func(ctx context.Context) string {
			r := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
			r.Header.Set("Authorization", "Bearer "+token("alice"))
			w := httptest.NewRecorder()
			if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(w, r); return nil }); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", path, w.Code, w.Body)
			}
			return w.Body.String()
		}
		want := ask(t.Context())
		for range 2 {
			if got := ask(memo); got != want {
				t.Fatalf("%s\n from the Memo %s\n     by itself %s", path, got, want)
			}
		}
	}
}
