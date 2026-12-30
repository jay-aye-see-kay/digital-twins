package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const mustUsePull = "Changes must be made through a pull request."

// TestConsumerIsKeptOffMain is a bot account with write that tries to land its
// change without a review: it writes main over the contents API, commits
// to it and moves it over GraphQL and REST, and deletes the release branch,
// and is refused each time in GitHub's words. Then it makes the same change on
// a branch, opens a pull request, waits for a person's approval and merges.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches.
// Captured (git-rest 255 to 259): the refs API's 422s and the contents API's
// 409. GraphQL's answers are believed.
func TestConsumerIsKeptOffMain(t *testing.T) { //nolint:funlen // one change, step by step
	t.Parallel()
	f, _ := newMarkerWriters(t)
	const bot = "fake-token-shipbot"
	f.tell(eventlog.By("shipbot", orgdomain.UserCreated{Login: "shipbot"}))
	f.tell(eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/shop", User: "shipbot", Permission: orgdomain.Write}))
	f.tell(eventlog.By("shipbot", orgdomain.TokenIssued{Token: bot, Login: "shipbot", Scopes: []string{"repo"}}))
	const repo = "/repos/acme/shop"
	owner := world.Token(world.Owner)
	const rule = `{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`
	for _, branch := range []string{"main", "release"} {
		if r := f.do(http.MethodPut, repo+"/branches/"+branch+"/protection", owner, rule); r.status != http.StatusOK {
			t.Fatalf("%s's rule: %d %s", branch, r.status, r.body)
		}
	}
	tip := func(ref string) string {
		t.Helper()
		var g struct{ Object struct{ Sha string } }
		readerDecode(t, f.do(http.MethodGet, repo+"/git/ref/heads/"+ref, bot, ""), http.StatusOK, &g)
		return g.Object.Sha
	}
	do := func(method, path, body string, want int, into any) {
		t.Helper()
		readerDecode(t, f.do(method, repo+path, bot, body), want, into)
	}
	refused := func(what, method, path, body string, status int, says ...string) {
		t.Helper()
		var r reply
		twintest.WantNothingAppended(t, f.twin, func() { r = f.do(method, path, bot, body) })
		for _, s := range says {
			if r.status != status || !strings.Contains(r.body, s) {
				t.Errorf("%s: %d %s, want %d %s", what, r.status, r.body, status, s)
			}
		}
	}
	mutation := func(what, call string) {
		t.Helper()
		refused(what, http.MethodPost, "/graphql", fmt.Sprintf(`{"query":%q}`, "mutation { "+call+" { clientMutationId } }"), http.StatusOK, `"type":"UNPROCESSABLE"`, `"message":"`+mustUsePull+`"`)
	}

	main := tip("main")
	file := func(branch string) string {
		return fmt.Sprintf(`{"message":"Fix the rounding","content":"Zml4ZWQK","branch":%q}`, branch)
	}
	refused("a file on main", http.MethodPut, repo+"/contents/ROUNDING.md", file("main"), http.StatusConflict, `"message":"Could not create file: `+mustUsePull+`"`)
	mutation("a commit on main", fmt.Sprintf(`createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/shop", branchName: "main"}, expectedHeadOid: %q, message: {headline: "Fix the rounding"}, fileChanges: {additions: [{path: "ROUNDING.md", contents: "Zml4ZWQK"}]}})`, main))

	// The change on a branch of its own is allowed, but moving main to it isn't.
	do(http.MethodPost, "/git/refs", fmt.Sprintf(`{"ref":"refs/heads/fix-rounding","sha":%q}`, main), http.StatusCreated, &struct{}{})
	do(http.MethodPut, "/contents/ROUNDING.md", file("fix-rounding"), http.StatusCreated, &struct{}{})
	fix := tip("fix-rounding")
	refused("main moved", http.MethodPatch, repo+"/git/refs/heads/main", fmt.Sprintf(`{"sha":%q}`, fix), http.StatusUnprocessableEntity, `"message":"`+mustUsePull+`"`)
	var ref struct {
		NodeID string `json:"node_id"`
	}
	do(http.MethodGet, "/git/ref/heads/main", "", http.StatusOK, &ref)
	mutation("main moved over GraphQL", fmt.Sprintf(`updateRef(input: {refId: %q, oid: %q})`, ref.NodeID, fix))
	refused("release deleted", http.MethodDelete, repo+"/git/refs/heads/release", "", http.StatusUnprocessableEntity, `"message":"Cannot delete this branch"`)
	if got := tip("main"); got != main {
		t.Fatalf("main moved to %s", got)
	}

	var pull struct{ Number int }
	do(http.MethodPost, "/pulls", `{"title":"Fix the rounding","head":"fix-rounding","base":"main"}`, http.StatusCreated, &pull)
	path := fmt.Sprintf("/pulls/%d", pull.Number)
	refused("its merge, unreviewed", http.MethodPut, repo+path+"/merge", `{}`, http.StatusMethodNotAllowed, oneMissing)
	if r := f.do(http.MethodPost, repo+path+"/reviews", world.Token(world.Bob), `{"event":"APPROVE"}`); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.body)
	}
	var merged struct {
		Merged bool
		Sha    string
	}
	do(http.MethodPut, path+"/merge", `{}`, http.StatusOK, &merged)
	if got := tip("main"); !merged.Merged || got != merged.Sha || got == main {
		t.Errorf("merged %+v, main is %s", merged, got)
	}
}
