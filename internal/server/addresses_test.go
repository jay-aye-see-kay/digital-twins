package server

import (
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAddressesStayOnTheTwin: every address in what the twin answers over REST and sends to
// a webhook is the twin's, but for GitHub's pages and pictures, and its addresses for git,
// which git is told to bring here (docs/git.md, "Pointing a consumer at it").
func TestAddressesStayOnTheTwin(t *testing.T) {
	t.Parallel()
	w, err := world.AppReviewer("http://127.0.0.1:9/")
	if err != nil {
		t.Fatal(err)
	}
	seed := twintest.Of(t, w)
	j := newJobTokens(t, seed, jobTokensStart())
	alice, owner := world.Token(world.Alice), world.Token(world.Owner)
	for _, repo := range []string{world.RepoLedger, world.RepoAPI} {
		j.call(owner, http.MethodPost, "/repos/"+repo+"/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["*"]}`, http.StatusCreated)
	}
	file := base64.StdEncoding.EncodeToString([]byte("on: push\njobs: {test: {runs-on: ubuntu-latest, steps: [{run: make}]}}\n"))
	j.call(alice, http.MethodPut, ledgerAPI+"/contents/.github/workflows/ci.yml", `{"message":"Test","content":"`+file+`"}`, http.StatusCreated)
	j.call(alice, http.MethodPost, ledgerAPI+"/issues", `{"title":"Round","labels":["bug"]}`, http.StatusCreated)
	j.call(alice, http.MethodPost, ledgerAPI+"/issues/1/comments", `{"body":"Done"}`, http.StatusCreated)
	j.call(owner, http.MethodPost, ledgerAPI+"/pulls/1/reviews", `{"event":"APPROVE"}`, http.StatusOK)
	j.call(owner, http.MethodPut, ledgerAPI+"/pulls/1/merge", "", http.StatusOK)

	start := []string{"/", "/__control/webhooks", "/repos/acme/api", "/orgs/acme", "/user", "/users/bob", "/repos/acme/api/pulls?state=all", ledgerAPI + "/pulls?state=all", ledgerAPI + "/issues?state=all", ledgerAPI + "/actions/runs", ledgerAPI + "/pulls/1/files", ledgerAPI + "/contents", ledgerAPI + "/pulls/1/reviews"}
	for i := range start {
		start[i] = j.f.srv.URL + start[i]
	}
	page, git := []string{"https://github.com/"}, []string{"git://github.com/", "https://github.com/", "git@github.com:"}
	controltest.Addresses{
		Twin: []string{j.f.srv.URL}, Start: start, Ask: controltest.Get("Bearer " + owner),
		Out: map[string][]string{
			// Pages. A push has the page of a commit and of the repository as their url.
			"html_url": page, "current_user_authorizations_html_url": page, "blob_url": page, "diff_url": page, "patch_url": page, "compare": page, "html": page, "html.href": page,
			"details_url": page, "head_commit.url": page, "commits.url": page, "repository.url": page,
			"documentation_url": {"https://docs.github.com/"}, "external_url": {"https://help.github.com/", "https://acme.test/"}, "blog": {"https://alice.example", "https://frank.example"},
			// Pictures.
			"avatar_url": {"https://avatars.githubusercontent.com/"}, "badge_url": page,
			// Repositories, for git.
			"clone_url": git, "git_url": git, "ssh_url": git, "svn_url": git,
			// Where a webhook goes.
			"config.url": {"http://127.0.0.1:9/"}, "hook.url": {"http://127.0.0.1:9/"},
		},
	}.Test(t)
}
