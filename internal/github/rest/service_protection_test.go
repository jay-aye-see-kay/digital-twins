package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Branch protection over REST (card 167,
// docs/domain-branch-protection.md#reading-and-writing-rules). In the base
// world acme/api is public and acme/ops private, and acme is on Free: owen
// is an owner, bob has write on both, dana sees only acme/api.

const (
	noProtection   = `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":null}`
	oneApproval    = `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`
	reviewsPart    = "/required_pull_request_reviews"
	checksPart     = "/required_status_checks"
	contextsPart   = checksPart + "/contexts"
	enforcePart    = "/enforce_admins"
	signedPart     = "/required_signatures"
	pushersPart    = "/restrictions"
	unimplemented  = "not implemented: "
	noAppGrant     = "Resource not accessible by integration"
	onTeam         = `{"actor":"twin","type":"org_plan_set","payload":{"org":"acme","name":"team","space":976562499,"private_repos":10000,"seats":10}}`
	needsAdmin     = "Must have admin rights to Repository."
	msgPlainAbsent = "Not Found"
)

func protectionPath(repo, branch string) string {
	return "/repos/" + repo + "/branches/" + branch + "/protection"
}

// putWith wraps a PUT's body with one more key.
func putWith(field string) string { return strings.TrimSuffix(noProtection, "}") + "," + field + "}" }

// protectionCalls are the operations served, with a body each takes: the
// whole rule, its review part, its checks part (card 168), whether it includes
// admins (card 169), whether it asks for signatures (card 174), and who may
// push (card 175).
func protectionCalls() []struct{ method, part, body string } {
	calls := []struct{ method, part, body string }{
		{http.MethodGet, "", ""},
		{http.MethodPut, "", oneApproval},
		{http.MethodDelete, "", ""},
		{http.MethodGet, reviewsPart, ""},
		{http.MethodPatch, reviewsPart, `{"dismiss_stale_reviews":false}`},
		{http.MethodDelete, reviewsPart, ""},
		{http.MethodGet, checksPart, ""},
		{http.MethodPatch, checksPart, `{"strict":true}`},
		{http.MethodDelete, checksPart, ""},
		{http.MethodGet, contextsPart, ""},
		{http.MethodPost, contextsPart, `["ci"]`},
		{http.MethodPut, contextsPart, `["ci"]`},
		{http.MethodDelete, contextsPart, `["ci"]`},
		{http.MethodGet, enforcePart, ""},
		{http.MethodPost, enforcePart, ""},
		{http.MethodDelete, enforcePart, ""},
		{http.MethodGet, signedPart, ""},
		{http.MethodPost, signedPart, ""},
		{http.MethodDelete, signedPart, ""},
		{http.MethodGet, pushersPart, ""},
	}
	for _, kind := range []string{"/users", "/teams", "/apps"} {
		calls = append(calls, struct{ method, part, body string }{http.MethodGet, pushersPart + kind, ""})
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			calls = append(calls, struct{ method, part, body string }{method, pushersPart + kind, `[]`})
		}
	}
	return append(calls, struct{ method, part, body string }{http.MethodDelete, pushersPart, ""})
}

// refusedOnAll sends them all and wants each refused with nothing
// appended: a read as read says, a write as write says.
func (f *fixture) refusedOnAll(login, repo, branch string, read, write answer) {
	f.t.Helper()
	for _, c := range protectionCalls() {
		want := write
		if c.method == http.MethodGet {
			want = read
		}
		var r reply
		twintest.WantNothingAppended(f.t, f.tw, func() { r = f.send(c.method, login, protectionPath(repo, branch)+c.part, c.body) })
		if r.Status != want.status || str(f.t, r.object(f.t), "message") != want.message {
			f.t.Errorf("%s %s as %q: %d %s, want %d %s", c.method, protectionPath(repo, branch)+c.part, login, r.Status, r.Raw, want.status, want.message)
		}
	}
}

type answer struct {
	status  int
	message string
}

// TestProtectionWho: who may ask about a branch's protection, on a public and
// a private repository, on Team, where both have it: a writer, a maintainer,
// a stranger, nobody, and an admin.
func TestProtectionWho(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(onTeam)
	wantStatus(t, f.send(http.MethodPut, world.Owner, protectionPath("acme/ops", "main"), oneApproval), http.StatusOK, "")
	absent, forbidden := answer{http.StatusNotFound, msgPlainAbsent}, answer{http.StatusForbidden, needsAdmin}
	anonymous := answer{http.StatusUnauthorized, "Requires authentication"}
	for _, c := range []struct {
		login, repo string
		read, write answer
	}{
		{world.Bob, "acme/api", absent, forbidden},
		{world.Bob, "acme/ops", absent, forbidden},
		{world.Mia, "acme/api", absent, forbidden},
		{world.Erin, "acme/api", absent, forbidden},
		{world.Erin, "acme/ops", absent, absent},
		{"", "acme/api", absent, anonymous},
		{"", "acme/ops", absent, anonymous},
	} {
		f.refusedOnAll(c.login, c.repo, "main", c.read, c.write)
	}
	// An admin does each, on both.
	for _, repo := range []string{"acme/api", "acme/ops"} {
		for i, c := range protectionCalls() {
			status := http.StatusNotFound // the third deletes the rule
			if i < 3 {
				status = []int{200, 200, 204}[i]
			}
			if r := f.send(c.method, world.Owner, protectionPath(repo, "main")+c.part, c.body); r.Status != status {
				t.Errorf("%s %s%s as an admin: %d %s, want %d", c.method, repo, c.part, r.Status, r.Raw, status)
			}
		}
	}
}

// TestProtectionApps: an App needs administration, to read or to write, on a
// repository its installation covers. Its writes are its bot's.
func TestProtectionApps(t *testing.T) {
	t.Parallel()
	f, _ := newAppWriters(t)
	for slug, grant := range map[string]string{"ruler": "write", "looker": "read"} {
		f.append(fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":%[1]q,"name":%[1]q,"owner":"acme","permissions":{"administration":%[2]q,"contents":"read","metadata":"read"}}}
{"actor":"owen","type":"app_installed","payload":{"app":%[1]q,"org":"acme","repository_selection":"selected","repositories":["shop","api"],"permissions":{"administration":%[2]q,"contents":"read","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"%[1]s-token","login":"%[1]s[bot]"}}`, slug, grant))
	}
	const ruler, looker = "token:ruler-token", "token:looker-token"
	noGrant, absent := answer{http.StatusForbidden, noAppGrant}, answer{http.StatusNotFound, msgPlainAbsent}

	for _, repo := range []string{world.RepoShop, world.RepoAPI} {
		main := protectionPath(repo, "main")
		var r reply
		evs := twintest.Appended(t, f.tw, func() { r = f.send(http.MethodPut, ruler, main, oneApproval) })
		wantStatus(t, r, http.StatusOK, "")
		if len(evs) != 1 || evs[0].Actor != "ruler[bot]" {
			t.Errorf("%s: appended %v", repo, evs)
		}
		if got := f.get(looker, main); got.Status != http.StatusOK || got.Raw != r.Raw {
			t.Errorf("%s as an App that reads: %d %s, want %s", repo, got.Status, got.Raw, r.Raw)
		}
		wantStatus(t, f.get(looker, main+reviewsPart), http.StatusOK, "")
		wantStatus(t, f.send(http.MethodDelete, looker, main, ""), http.StatusForbidden, noAppGrant)
		wantStatus(t, f.send(http.MethodPatch, ruler, main+reviewsPart, `{"required_approving_review_count":2}`), http.StatusOK, "")
		wantStatus(t, f.send(http.MethodDelete, ruler, main+reviewsPart, ""), http.StatusNoContent, "")
		wantStatus(t, f.send(http.MethodDelete, ruler, main, ""), http.StatusNoContent, "")
	}

	apps := apptest.New(t, f.tw, func(method, path, bearer, body string) (int, string) {
		r := f.send(method, "token:"+bearer, path, body)
		return r.Status, r.Raw
	})
	gate := "token:" + apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	f.refusedOnAll(gate, world.RepoShop, "main", noGrant, noGrant)
	f.refusedOnAll(gate, world.RepoAPI, "main", noGrant, noGrant)
	// Out of the installation's reach.
	f.refusedOnAll(ruler, world.RepoSite, "main", noGrant, noGrant)
	f.refusedOnAll(ruler, world.RepoVault, "main", absent, absent)
}

// TestProtectionPlan: a private repository has protected branches on Team,
// not on Free, and a public one on both. An unknown plan is refused by name.
func TestProtectionPlan(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	upgrade := answer{http.StatusForbidden, "Upgrade to GitHub Pro or make this repository public to enable this feature."}
	f.refusedOnAll(world.Owner, "acme/ops", "main", upgrade, upgrade)
	// Who may ask comes first.
	f.refusedOnAll(world.Bob, "acme/ops", "main", answer{http.StatusNotFound, msgPlainAbsent}, answer{http.StatusForbidden, needsAdmin})
	wantStatus(t, f.get(world.Owner, protectionPath("acme/api", "main")), http.StatusOK, "")

	f.append(onTeam)
	unprotected, noReviews := answer{http.StatusNotFound, "Branch not protected"}, "Required pull request reviews not enabled"
	ops := protectionPath("acme/ops", "main")
	wantStatus(t, f.get(world.Owner, ops), unprotected.status, unprotected.message)
	wantStatus(t, f.send(http.MethodPut, world.Owner, ops, noProtection), http.StatusOK, "")
	wantStatus(t, f.get(world.Owner, ops+reviewsPart), http.StatusNotFound, noReviews)
	wantStatus(t, f.get(world.Owner, protectionPath("acme/api", "main")), http.StatusOK, "")

	r := f.get(world.Frank, protectionPath("frank/notes", "main"))
	if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "whose plan the twin doesn't know") {
		t.Errorf("a user's private repository: %d %s", r.Status, r.Raw)
	}
}

// TestProtectionWithoutARule: the answers that aren't a rule, on a public and
// a private repository.
func TestProtectionWithoutARule(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(onTeam)
	noBranch := answer{http.StatusNotFound, "Branch not found"}
	for _, repo := range []string{"acme/api", "acme/ops"} {
		f.append(fmt.Sprintf(`{"actor":"owen","type":"branch_protection_rule_created","payload":{"repo":%q,"pattern":"gone/*","rule":{"reviews":{"approvals":1}}}}`, repo))
		f.refusedOnAll(world.Owner, repo, "no-such-branch", noBranch, noBranch)
		f.refusedOnAll(world.Owner, repo, "gone%2F%2A", noBranch, noBranch)

		main := protectionPath(repo, "main")
		wantStatus(t, f.send(http.MethodPut, world.Owner, main, noProtection), http.StatusOK, "")
		for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
			wantStatus(t, f.send(method, world.Owner, main+reviewsPart, ""), http.StatusNotFound, "Required pull request reviews not enabled")
		}
		wantStatus(t, f.send(http.MethodDelete, world.Owner, main, ""), http.StatusNoContent, "")
		for _, c := range protectionCalls() {
			if c.method != http.MethodPut || c.part != "" {
				wantStatus(t, f.send(c.method, world.Owner, main+c.part, c.body), http.StatusNotFound, "Branch not protected")
			}
		}
	}
	f.append(`{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPut, world.Owner, protectionPath("acme/api", "main"), oneApproval), http.StatusForbidden, msgArchived)
	})
}

// TestProtectionShape: a rule as both versions write it, byte for byte, in
// the captured key order (merge-gate 002, review-decision 072), with the
// checks where the description has them.
func TestProtectionShape(t *testing.T) {
	t.Parallel()
	const base = "http://twin.test/repos/acme/api/branches/main/protection"
	reviews := func(stale bool, n int) string {
		return fmt.Sprintf(`{"url":"%s/required_pull_request_reviews","dismiss_stale_reviews":%t,"require_code_owner_reviews":false,"require_last_push_approval":false,"required_approving_review_count":%d}`, base, stale, n)
	}
	const switches = `"required_signatures":{"url":"` + base + `/required_signatures","enabled":false},"enforce_admins":{"url":"` + base + `/enforce_admins","enabled":false},` +
		`"required_linear_history":{"enabled":false},"allow_force_pushes":{"enabled":false},"allow_deletions":{"enabled":false},"block_creations":{"enabled":false},` +
		`"required_conversation_resolution":{"enabled":false},"lock_branch":{"enabled":false},"allow_fork_syncing":{"enabled":false}}`
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		f := newBase(t)
		h := []string{"X-GitHub-Api-Version", version}
		main := protectionPath("acme/api", "main")
		same := func(step string, r reply, want string) {
			t.Helper()
			if r.Status != http.StatusOK || r.Raw != want {
				t.Errorf("%s, %s: %d\n got %s\nwant %s", version, step, r.Status, r.Raw, want)
			}
		}
		r := f.send(http.MethodPut, world.Owner, main, noProtection, h...)
		same("nothing on", r, `{"url":"`+base+`",`+switches)
		if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != "" {
			t.Errorf("accepted scopes %q", got)
		}
		// {} is the review part with its defaults, one approval.
		const checked = `{"required_status_checks":{"strict":true,"checks":[{"context":"ci/build"},{"context":"ci/lint","app_id":-1}]},"enforce_admins":false,"required_pull_request_reviews":{},"restrictions":null,"allow_deletions":null}`
		whole := func(stale bool, n int) string {
			return `{"url":"` + base + `","required_status_checks":{"url":"` + base + `/required_status_checks","strict":true,"contexts":["ci/build","ci/lint"],"contexts_url":"` + base +
				`/required_status_checks/contexts","checks":[{"context":"ci/build","app_id":null},{"context":"ci/lint","app_id":null}]},"required_pull_request_reviews":` + reviews(stale, n) + `,` + switches
		}
		same("checks and reviews", f.send(http.MethodPut, world.Owner, main, checked, h...), whole(false, 1))
		same("GET", f.get(world.Owner, main, h...), whole(false, 1))
		same("PATCH", f.send(http.MethodPatch, world.Owner, main+reviewsPart, `{"required_approving_review_count":2}`, h...), reviews(false, 2))
		same("PATCH again", f.send(http.MethodPatch, world.Owner, main+reviewsPart, `{"dismiss_stale_reviews":true}`, h...), reviews(true, 2))
		same("GET the part", f.get(world.Owner, main+reviewsPart, h...), reviews(true, 2))
		same("GET after", f.get(world.Owner, main, h...), whole(true, 2))
		if r := f.send(http.MethodDelete, world.Owner, main+reviewsPart, "", h...); r.Status != http.StatusNoContent || r.Raw != "" {
			t.Errorf("DELETE the part: %d %q", r.Status, r.Raw)
		}
		if got := f.get(world.Owner, main, h...).object(t); got["required_pull_request_reviews"] != nil || got["required_status_checks"] == nil {
			t.Errorf("after the part is deleted: %v", got)
		}
	}
}

// TestProtectionEvents: each write is one event with the whole rule, and one
// that changes nothing is none.
func TestProtectionEvents(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	reviewed := func(r prdomain.ReviewRule) prdomain.ProtectionRule { return prdomain.ProtectionRule{Reviews: &r} }
	event := func(p any) twintest.Want {
		switch p := p.(type) {
		case prdomain.BranchProtectionRuleCreated:
			return twintest.Want{Actor: world.Owner, Payload: p}
		case prdomain.BranchProtectionRuleEdited:
			return twintest.Want{Actor: world.Owner, Payload: p}
		case prdomain.BranchProtectionRuleDeleted:
			return twintest.Want{Actor: world.Owner, Payload: p}
		}
		t.Fatalf("no such event: %T", p)
		return twintest.Want{}
	}
	const repo = "acme/api"
	for _, c := range []struct {
		name, method, path, body string
		want                     any
	}{
		{"replace", http.MethodPut, main, oneApproval, prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "main", Rule: reviewed(prdomain.ReviewRule{Approvals: 1})}},
		{"the same", http.MethodPut, main, oneApproval, nil},
		{"an empty change", http.MethodPatch, main + reviewsPart, `{}`, nil},
		{"no body", http.MethodPatch, main + reviewsPart, ``, nil},
		{"a change", http.MethodPatch, main + reviewsPart, `{"required_approving_review_count":0,"dismissal_restrictions":{}}`, prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "main", Rule: reviewed(prdomain.ReviewRule{})}},
		{"conversations", http.MethodPut, main, putWith(`"required_conversation_resolution":true`), prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "main", Rule: prdomain.ProtectionRule{Conversations: true}}},
		{"the reviews back", http.MethodPut, main, oneApproval, prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "main", Rule: reviewed(prdomain.ReviewRule{Approvals: 1})}},
		{"the part off", http.MethodDelete, main + reviewsPart, ``, prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "main"}},
		{"the rule off", http.MethodDelete, main, ``, prdomain.BranchProtectionRuleDeleted{Repo: repo, Pattern: "main"}},
		{"a new rule", http.MethodPut, main, noProtection, prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: "main"}},
	} {
		var r reply
		send := func() { r = f.send(c.method, world.Owner, c.path, c.body) }
		if c.want == nil {
			twintest.WantNothingAppended(t, f.tw, send)
		} else {
			twintest.WantAppended(t, f.tw, send, event(c.want))
		}
		if r.Status/100 != 2 {
			t.Errorf("%s: %d %s", c.name, r.Status, r.Raw)
		}
	}
}

// TestProtectionUnbuilt: a setting the domain refuses is a 501 that names
// it, and leaves the rule as it was. Off or null, it is fine.
func TestProtectionUnbuilt(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	before := f.get(world.Owner, main).Raw
	for _, c := range []struct{ body, names string }{
		{strings.Replace(noProtection, `"required_pull_request_reviews":null`, `"required_pull_request_reviews":{"require_code_owner_reviews":true,"require_last_push_approval":true}`, 1), "reviews.code_owners, reviews.last_push"},
		{strings.Replace(noProtection, `"required_pull_request_reviews":null`, `"required_pull_request_reviews":{"dismissal_restrictions":{"users":["bob"]}}`, 1), prdomain.ListDismissers},
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, main, c.body) })
		wantStatus(t, r, http.StatusNotImplemented, unimplemented+"branch protection: "+c.names)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPatch, world.Owner, main+reviewsPart, `{"require_code_owner_reviews":true}`), http.StatusNotImplemented, unimplemented+"branch protection: reviews.code_owners")
	})
	if after := f.get(world.Owner, main).Raw; after != before {
		t.Errorf("the rule changed: %s, was %s", after, before)
	}
	off := putWith(`"required_linear_history":false,"allow_force_pushes":null,"allow_deletions":false,"block_creations":null,"required_conversation_resolution":false,"lock_branch":null,"allow_fork_syncing":false`)
	wantStatus(t, f.send(http.MethodPut, world.Owner, main, off), http.StatusOK, "")
}

// TestProtectionBodies: a body GitHub's schema refuses is a 422 (its words
// believed), and one whose answer no document gives is a 501.
func TestProtectionBodies(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	checks := func(v string) string {
		return strings.Replace(noProtection, `"required_status_checks":null`, `"required_status_checks":`+v, 1)
	}
	reviews := func(v string) string {
		return strings.Replace(noProtection, `"required_pull_request_reviews":null`, `"required_pull_request_reviews":`+v, 1)
	}
	for _, c := range []struct {
		body    string
		status  int
		message string
	}{
		{`{`, http.StatusBadRequest, "Problems parsing JSON"},
		{`{}`, http.StatusUnprocessableEntity, invalidRequest + `"required_status_checks" wasn't supplied.`},
		{strings.Replace(noProtection, `,"restrictions":null`, ``, 1), http.StatusUnprocessableEntity, invalidRequest + `"restrictions" wasn't supplied.`},
		{strings.Replace(noProtection, `"enforce_admins":null`, `"enforce_admins":"yes"`, 1), http.StatusUnprocessableEntity, invalidRequest + `For 'properties/enforce_admins', "yes" is not a boolean.`},
		{checks(`{"checks":[]}`), http.StatusUnprocessableEntity, invalidRequest + `"strict" wasn't supplied.`},
		{checks(`{"strict":true}`), http.StatusUnprocessableEntity, invalidRequest + `"contexts" wasn't supplied.`},
		{checks(`{"strict":true,"contexts":"ci"}`), http.StatusUnprocessableEntity, invalidRequest + `For 'properties/required_status_checks/properties/contexts', "ci" is not an array.`},
		{checks(`{"strict":true,"contexts":[1]}`), http.StatusUnprocessableEntity, invalidRequest + `For 'properties/required_status_checks/properties/contexts/items', 1 is not a string.`},
		{checks(`{"strict":true,"checks":[{"context":"ci","app_id":"any"}]}`), http.StatusUnprocessableEntity, invalidRequest + `For 'properties/required_status_checks/properties/checks/items/properties/app_id', "any" is not an integer.`},
		{reviews(`[]`), http.StatusUnprocessableEntity, invalidRequest + `For 'properties/required_pull_request_reviews', [] is not an object.`},
		{reviews(`{"required_approving_review_count":7}`), http.StatusUnprocessableEntity, invalidRequest + `7 must be less than or equal to 6.`},
		{reviews(`{"required_approving_review_count":-1}`), http.StatusUnprocessableEntity, invalidRequest + `-1 must be greater than or equal to 0.`},
		{checks(`{"strict":true,"contexts":["a"],"checks":[{"context":"b"}]}`), http.StatusNotImplemented, ""},
		{checks(`{"strict":true,"contexts":["a","a"]}`), http.StatusNotImplemented, unimplemented + `branch protection: context "a" required twice`},
		{checks(`{"strict":true,"contexts":[" "]}`), http.StatusNotImplemented, ""},
		{checks(`{"strict":true,"checks":[{"context":"a","app_id":987654321}]}`), http.StatusNotImplemented, ""},
		{checks(`{"strict":true,"checks":[{"context":"a","app_id":null}]}`), http.StatusNotImplemented, ""},
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, main, c.body) })
		if r.Status != c.status || c.message != "" && str(t, r.object(t), "message") != c.message {
			t.Errorf("%s: %d %s, want %d %q", c.body, r.Status, r.Raw, c.status, c.message)
		}
	}
	wantStatus(t, f.send(http.MethodPatch, world.Owner, main+reviewsPart, `{"required_approving_review_count":"2"}`), http.StatusUnprocessableEntity,
		invalidRequest+`For 'properties/required_approving_review_count', "2" is not an integer.`)
}

// TestProtectionRequiredChecks: which App a required check is pinned to. One
// given is that one, -1 is any source, and one left out is the App that ran it,
// or any source when none did (B22): a user's status doesn't pin it. A name an
// App only posted a status of is refused by name. TestPinChecks has the rest.
func TestProtectionRequiredChecks(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	appID := f.get(world.Owner, "/apps/"+world.App).object(t)["id"]
	send := func(part string) reply {
		return f.send(http.MethodPut, world.Owner, main, strings.Replace(noProtection, `"required_status_checks":null`, `"required_status_checks":{"strict":false,`+part+`}`, 1))
	}
	want := func(part string, app any) {
		t.Helper()
		r := send(part)
		wantStatus(t, r, http.StatusOK, "")
		c := sub(t, r.object(t), "required_status_checks")
		first, ok := subs(t, c, "checks")[0].(map[string]any)
		if !ok || first["app_id"] != app || subs(t, c, "contexts")[0] != first["context"] {
			t.Errorf("%s: %v", part, c)
		}
	}
	want(`"checks":[{"context":"fresh"}]`, nil)
	want(`"contexts":["fresh"]`, nil)
	want(`"contexts":["fresh","other"],"checks":[{"context":"other"},{"context":"fresh"}]`, nil)
	want(`"contexts":[],"checks":[{"context":"fresh"}]`, nil)
	want(fmt.Sprintf(`"checks":[{"context":"fresh","app_id":%.0f}]`, appID), appID)
	if r := send(`"checks":[]`); r.Status != http.StatusOK || len(subs(t, sub(t, r.object(t), "required_status_checks"), "checks")) != 0 {
		t.Errorf("no checks: %d %s", r.Status, r.Raw)
	}

	// The CI App reports one, on some commit of the repository.
	sha := f.branchSHA(world.Owner, "acme/api", "main")
	wantStatus(t, f.send(http.MethodPost, "token:"+world.CIAppToken, "/repos/acme/api/check-runs", fmt.Sprintf(`{"name":"reported","head_sha":%q}`, sha)), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPost, "token:"+world.CIAppToken, "/repos/acme/api/statuses/"+sha, `{"context":"By-App","state":"success"}`), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/statuses/"+sha, `{"context":"by-user","state":"success"}`), http.StatusCreated, "")
	ciID := f.get(world.Owner, "/apps/"+world.CIApp).object(t)["id"]
	for _, part := range []string{`"contexts":[%q]`, `"checks":[{"context":%q}]`} {
		want(fmt.Sprintf(part, "reported"), ciID)
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = send(fmt.Sprintf(part, "by-app")) })
		wantStatus(t, r, http.StatusNotImplemented, unimplemented+`which App GitHub pins the required check "by-app" to: an App has reported it only as a commit status (give its app_id in checks, or -1 for any)`)
	}
	want(`"checks":[{"context":"reported","app_id":-1}]`, nil)
	want(`"checks":[{"context":"by-app","app_id":-1}]`, nil)
	want(`"contexts":["by-user"]`, nil)
}

// TestProtectionUnderAWildcard: a branch whose rule is a wildcard shows it
// under its own URLs, a PUT makes its own rule, which then wins, and what
// would change the wildcard is refused by name (B23).
func TestProtectionUnderAWildcard(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const fix = "fix-typo"
	path := protectionPath("acme/api", fix)
	wantStatus(t, f.get(world.Owner, path), http.StatusNotFound, "Branch not protected")
	f.append(`{"actor":"owen","type":"branch_protection_rule_created","payload":{"repo":"acme/api","pattern":"fix-*","rule":{"reviews":{"approvals":3}}}}`)
	wild := f.get(world.Owner, path)
	wantStatus(t, wild, http.StatusOK, "")
	if o := wild.object(t); o["url"] != "http://twin.test"+path || sub(t, o, "required_pull_request_reviews")["required_approving_review_count"] != 3.0 {
		t.Errorf("the wildcard through the branch: %s", wild.Raw)
	}
	wantStatus(t, f.get(world.Owner, path+reviewsPart), http.StatusOK, "")
	for _, c := range protectionCalls() {
		if c.method != http.MethodGet && (c.method != http.MethodPut || c.part != "") {
			twintest.WantNothingAppended(t, f.tw, func() {
				wantStatus(t, f.send(c.method, world.Owner, path+c.part, c.body), http.StatusNotImplemented,
					unimplemented+`changing the protection of a branch whose rule is a wildcard, "fix-*"`)
			})
		}
	}
	twintest.WantAppended(t, f.tw, func() { wantStatus(t, f.send(http.MethodPut, world.Owner, path, noProtection), http.StatusOK, "") },
		twintest.Want{Actor: world.Owner, Payload: prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: fix}})
	wantStatus(t, f.get(world.Owner, path+reviewsPart), http.StatusNotFound, "Required pull request reviews not enabled")
	wantStatus(t, f.send(http.MethodDelete, world.Owner, path, ""), http.StatusNoContent, "")
	if r := f.get(world.Owner, path); r.Raw != wild.Raw {
		t.Errorf("the wildcard again: %s", r.Raw)
	}
}
