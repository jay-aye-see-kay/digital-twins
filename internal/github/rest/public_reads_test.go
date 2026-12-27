package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// TestPublicReadsAreOfARepository: an operation that is read of a public repository without
// a permission is one of a repository's own, as that is what installationGate asks about.
func TestPublicReadsAreOfARepository(t *testing.T) {
	t.Parallel()
	n := 0
	for _, op := range operations {
		if !optable.Must()[op.id].Permissions.Public {
			continue
		}
		if n++; !strings.HasPrefix(op.path, "/repos/{owner}/{repo}/") {
			t.Errorf("%s is %s", op.id, op.path)
		}
	}
	if n == 0 {
		t.Error("none is public")
	}
}

// TestAppsReadPublicRepositories: an installation token with no permission but metadata
// reads of a public repository what the pages say takes none,
// and is a 403 for the same of a private one, and for what they don't say it of
// ("This endpoint can be used without authentication or the aforementioned permissions if
// only public resources are requested").
// https://docs.github.com/en/rest/actions/workflow-runs#list-workflow-runs-for-a-repository
func TestAppsReadPublicRepositories(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	r := f.send(http.MethodPost, jwt, "/app/installations/"+inst+"/access_tokens", `{"permissions":{"metadata":"read"}}`)
	wantStatus(t, r, http.StatusCreated, "")
	bare := "token:" + fmt.Sprint(r.object(t)["token"])
	for _, path := range []string{
		"/actions/runs", "/actions/workflows", "/actions/artifacts", "/commits/main/check-runs", "/commits/main/check-suites", "/commits/main/status",
		"/commits/main/statuses", "/issues", "/issues/1", "/issues/1/comments", "/issues/comments", "/labels", "/milestones", "/assignees",
		"/pulls", "/pulls/1", "/pulls/1/files", "/pulls/1/reviews", "/pulls/1/comments", "/pulls/1/requested_reviewers", "/contents/README.md",
	} {
		got := f.get(bare, "/repos/acme/api"+path)
		if want := f.get("", "/repos/acme/api"+path); got.Status != http.StatusOK || want.Status != http.StatusOK {
			t.Errorf("%s of a public repository: %d %s\nanyone reads %d %s", path, got.Status, got.Raw, want.Status, want.Raw)
		}
		wantStatus(t, f.get(bare, "/repos/acme/ops"+path), http.StatusForbidden, "Resource not accessible by integration")
	}
	for _, path := range []string{"/branches/main/protection", "/hooks", "/invitations"} {
		wantStatus(t, f.get(bare, "/repos/acme/api"+path), http.StatusForbidden, "Resource not accessible by integration")
	}
	wantStatus(t, f.send(http.MethodPost, bare, "/repos/acme/api/issues/1/comments", `{"body":"x"}`), http.StatusForbidden, "Resource not accessible by integration")
	if got := f.get(bare, "/repos/acme/api/issues").Header.Get("X-Accepted-Github-Permissions"); got != "issues=read" {
		t.Errorf("it accepts %q", got)
	}
}
