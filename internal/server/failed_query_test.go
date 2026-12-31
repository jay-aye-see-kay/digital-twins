package server

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"

	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAFailedQueryIsAFault: a query that fails is the twin's own 500 and leaves nothing, whichever
// way the request came in, and wherever in it the query is: in a read, a write's check, a write's
// change, or the payload of a webhook that the write owes.
func TestAFailedQueryIsAFault(t *testing.T) { //nolint:tparallel // one twin
	t.Parallel()
	gittest.Require(t)
	f, _ := newAppReviewer(t, "http://127.0.0.1:9/hook", WithGitDir(t.TempDir()))
	images, packages := httptest.NewServer(container.New(f.twin.Twin, "")), httptest.NewServer(npm.New(f.twin.Twin, ""))
	t.Cleanup(images.Close)
	t.Cleanup(packages.Close)
	alice := world.Token(world.Alice)
	f.tell(write.By("alice", orgdomain.TokenIssued{Token: packager, Login: "alice", Scopes: []string{"write:packages"}}))
	pull := signIn(t, images, packager, ledgerImage, "pull,push")
	found := f.query(alice, `{ repository(owner: "acme", name: "ledger") { pullRequest(number: 1) { id } } }`)
	var got struct {
		Data struct {
			Repository struct{ PullRequest struct{ ID string } }
		}
	}
	readerDecode(t, found, http.StatusOK, &got)
	for name, r := range map[string]struct {
		table                     string
		server                    *httptest.Server
		token, method, path, body string
		basic                     bool
	}{
		"REST's viewer":              {"tokens", f.srv, alice, http.MethodGet, ledgerAPI, "", false},
		"a REST read":                {"issue_labels", f.srv, alice, http.MethodGet, ledgerAPI + "/pulls/1", "", false},
		"a REST list":                {"labels", f.srv, alice, http.MethodGet, ledgerAPI + "/labels", "", false},
		"a REST write":               {"issue_comments", f.srv, alice, http.MethodPost, commentsAPI, `{"body":"hello"}`, false},
		"a webhook's payload":        {"reactions", f.srv, alice, http.MethodPost, commentsAPI, `{"body":"hello"}`, false},
		"a GraphQL field":            {"issue_labels", f.srv, alice, http.MethodPost, "/graphql", `{"query":"{ repository(owner: \"acme\", name: \"ledger\") { pullRequest(number: 1) { labels(first: 1) { totalCount } } } }"}`, false},
		"a GraphQL write":            {"issue_comments", f.srv, alice, http.MethodPost, "/graphql", `{"query":"mutation { addComment(input: {subjectId: \"` + got.Data.Repository.PullRequest.ID + `\", body: \"hello\"}) { clientMutationId } }"}`, false},
		"/__control's faults":        {"fault_rules", f.srv, alice, http.MethodGet, "/__control/faults", "", false},
		"/__control's actions":       {"runs_not_started", f.srv, alice, http.MethodGet, "/__control/actions", "", false},
		"/__control's delays":        {"consistency", f.srv, alice, http.MethodGet, "/__control/consistency", "", false},
		"/__control's calls":         {"calls", f.srv, alice, http.MethodGet, "/__control/webhooks", "", false},
		"git":                        {"tokens", f.srv, alice, http.MethodGet, "/" + world.RepoLedger + ".git/info/refs?service=git-upload-pack", "", true},
		"the npm registry":           {"packages", packages, packager, http.MethodGet, "/@acme%2fledger", "", false},
		"the image registry's token": {"tokens", images, packager, http.MethodGet, "/token?scope=repository:" + ledgerImage + ":pull,push", "", true},
		"the image registry":         {"packages", images, pull, http.MethodGet, "/v2/acme/ledger/web/tags/list", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			at := &fixture{t: t, twin: f.twin, srv: r.server}
			f.twin.Without(t, r.table, func() (int, string) {
				got := at.doWith(r.method, r.path, r.body, func(req *http.Request) {
					if r.basic {
						req.SetBasicAuth("anyone", r.token)
						return
					}
					req.Header.Set("Authorization", "Bearer "+r.token)
				})
				return got.status, got.body
			})
		})
	}
}

// TestAFailedQueryEndsTheBackground: what sends the webhooks while the clock runs ends with the
// fault, and the twin goes on answering.
func TestAFailedQueryEndsTheBackground(t *testing.T) {
	t.Parallel()
	w, err := world.AppReviewer("http://127.0.0.1:9/hook")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	f := serveTwin(t, "", twintest.Of(t, w), twin.Config{Clock: clock.NewWallFrom(func() time.Time { return now })})
	f.twin.Without(t, "calls", func() (int, string) {
		err := f.twin.KeepDelivering(t.Context())
		if err == nil {
			t.Fatal("it ended with no error")
		}
		return http.StatusInternalServerError, err.Error()
	})
	if got := f.do(http.MethodGet, ledgerAPI, world.Token(world.Alice), ""); got.status != http.StatusOK {
		t.Errorf("afterwards: %d %s", got.status, got.body)
	}
}
