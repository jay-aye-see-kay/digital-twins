package rest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// send makes a write as a viewer (see get), with a JSON body unless body is
// empty.
func (f *fixture) send(method, login, path, body string, headers ...string) reply {
	f.t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequestWithContext(f.t.Context(), method, path, nil)
	} else {
		r = httptest.NewRequestWithContext(f.t.Context(), method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r.Host = "twin.test"
	if tok := token(login); tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	if err := f.tw.Exclusive(func() error { f.h.ServeHTTP(w, r); return nil }); err != nil {
		f.t.Fatal(err)
	}
	return reply{Status: w.Code, Header: w.Header(), Raw: w.Body.String()}
}

func wantStatus(t *testing.T, r reply, status int, message string) {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status %d, want %d: %s", r.Status, status, r.Raw)
	}
	if message != "" {
		if got := str(t, r.object(t), "message"); got != message {
			t.Errorf("message %q, want %q", got, message)
		}
	}
}

// TestCreateInOrg: the owner's create writes one RepoCreated, stamped
// with the clock's now, and answers 201 with the repository as a read
// shows it and its URL in Location.
func TestCreateInOrg(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"web","description":"The website","private":true,"auto_init":true,"has_issues":false}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoCreated{
		Owner: "acme", Name: "web", Visibility: orgdomain.Private, AutoInit: true, Description: "The website", HasIssues: new(false),
	}})
	wantStatus(t, r, http.StatusCreated, "")
	if got := r.Header.Get("Location"); got != "http://twin.test/repos/acme/web" {
		t.Errorf("Location %q", got)
	}
	if r.Header.Get("ETag") == "" || r.Header.Get("Last-Modified") != "" {
		t.Errorf("ETag %q, Last-Modified %q: want an ETag and no Last-Modified", r.Header.Get("ETag"), r.Header.Get("Last-Modified"))
	}
	if r.Header.Get("Deprecation") == "" || r.Header.Get("Sunset") == "" {
		t.Errorf("a 2022-11-28 create has no Deprecation or Sunset: %v", r.Header)
	}
	body := r.object(t)
	// The 201 is the read once GitHub has set it up, less the fields it adds
	// only on a later GET.
	f.setUp()
	read := f.get(world.Owner, "/repos/acme/web").object(t)
	if _, ok := body["temp_clone_token"]; ok {
		t.Errorf("the 201 has temp_clone_token: %s", r.Raw)
	}
	delete(read, "temp_clone_token")
	if !reflect.DeepEqual(body, read) {
		t.Errorf("the 201's body isn't the read's:\n201  %v\nread %v", body, read)
	}
	// acme is on GitHub Free: a private repository has no wiki.
	if body["private"] != true || body["has_issues"] != false || body["has_wiki"] != false || body["default_branch"] != "main" {
		t.Errorf("body: %s", r.Raw)
	}
	// It is in the organisation's list, for its members too.
	if !strings.Contains(f.get("dana", "/orgs/acme/repos").Raw, `"full_name":"acme/web"`) {
		t.Error("the new repository isn't in acme's list")
	}
	// The name is taken now, case folded.
	twintest.WantNoWrite(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"WEB"}`)
	})
	wantStatus(t, r, http.StatusUnprocessableEntity, msgCreateFailed)
	if !strings.Contains(r.Raw, `"errors":[{"resource":"Repository","code":"custom","field":"name","message":"name already exists on this account"}]`) {
		t.Errorf("422 body: %s", r.Raw)
	}
}

// TestCreateBodyDefaults: the generated decoder fills no default (the
// generator strips them from request bodies), so the write records the
// flags the body sent, the default included, and none it didn't; a flag the
// twin doesn't model, sent as GitHub's default, asks for nothing.
func TestCreateBodyDefaults(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"sent","has_issues":true,"has_wiki":true,"allow_merge_commit":true,"has_downloads":true}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoCreated{
		Owner: "acme", Name: "sent", Visibility: orgdomain.Public, HasIssues: new(true), HasWiki: new(true),
	}})
	wantStatus(t, r, http.StatusCreated, "")
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"unsent"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoCreated{Owner: "acme", Name: "unsent", Visibility: orgdomain.Public}})
	wantStatus(t, r, http.StatusCreated, "")
	body := r.object(t)
	if body["has_issues"] != true || body["has_projects"] != true || body["has_wiki"] != true || body["is_template"] != false {
		t.Errorf("GitHub's defaults, applied: %s", r.Raw)
	}
}

// TestEveryWritePassesTheWriteGate: every write operation served says how it
// treats an App (optable), and passes the one gate (writeGate,
// auth.MayWrite) before it writes: sent by nobody, each is a 401, and with the base world's read-only
// installation token, each is GitHub's integration 403 and writes nothing,
// but the App's own, revoking its token (204) and making one (a JWT's
// alone: the token is a 401). Then, with an installation that may write
// everything, a write the twin doesn't model for a bot is not implemented
// and a user's own is still the 403. A new write whose row has no App fails
// here.
func TestEveryWritePassesTheWriteGate(t *testing.T) {
	f := newBase(t)
	// The gate comes before any lookup, so a parameter left as its
	// template still reaches it; the body only has to pass the generated
	// decoder, which runs first: a write whose body requires more than a
	// name gets its own here.
	params := strings.NewReplacer("{org}", "acme", "{owner}", "acme", "{repo}", "api", "{username}", "dave",
		"{invitation_id}", "1", "{installation_id}", "1", "{key_id}", "1", "{ssh_signing_key_id}", "1",
		"{issue_type_id}", "1", "{issue_number}", "1", "{comment_id}", "1", "{milestone_number}", "1", "{reaction_id}", "1", "{issue_id}", "1", "{pull_number}", "1", "{review_id}", "1", "{check_run_id}", "1",
		"{release_id}", "1", "{package_type}", "container", "{package_name}", "cli", "{package_version_id}", "1")
	unnamed := regexp.MustCompile(`\{\w+\}`)
	n := 0
	for i, op := range operations {
		if !op.generated || op.method == http.MethodGet || op.method == http.MethodHead {
			continue
		}
		n++
		if f.h.table[op.id].App == "" {
			t.Errorf("%s: its row doesn't say how it treats an App", op.id)
		}
		t.Run(op.id, func(t *testing.T) {
			body := gateBody(op)
			tok := fmt.Sprintf("gate-%d", i)
			f.tell(write.By("twin", orgdomain.TokenIssued{Token: tok, Login: world.AppBot}))
			var r reply
			if !f.h.table[op.id].Permissions.JWT {
				twintest.WantNoWrite(t, f.tw, func() { r = f.send(op.method, "", unnamed.ReplaceAllString(params.Replace(op.path), "1"), body) })
				wantStatus(t, r, http.StatusUnauthorized, "Requires authentication")
				// The API answers one itself, in the operation's own words (captured: org-apps 037 and 075).
				if own := r.Header.Get(edge.Header) == ""; own != (op.id == revokeTokenOp) || own != strings.Contains(r.Raw, op.docs) {
					t.Errorf("anonymous: from %q, %s", r.Header.Get(edge.Header), r.Raw)
				}
			}
			switch {
			case op.id == revokeTokenOp:
				r = f.send(op.method, "token:"+tok, params.Replace(op.path), body)
				wantStatus(t, r, http.StatusNoContent, "")
				return
			case f.h.table[op.id].Permissions.JWT:
				twintest.WantNoWrite(t, f.tw, func() { r = f.send(op.method, "token:"+tok, params.Replace(op.path), body) })
				wantStatus(t, r, http.StatusUnauthorized, "A JSON web token could not be decoded")
				return
			}
			twintest.WantNoWrite(t, f.tw, func() { r = f.send(op.method, "token:"+tok, params.Replace(op.path), body) })
			if op.id == "repos/create-commit-comment" || op.id == opReactionsCreateForRelease || op.id == "reactions/delete-for-release" {
				// The writes that take a permission at read (Contents), which this bot holds, or
				// none at all (a release's reactions): its commit comment and its reaction aren't
				// modelled (cards 354 and 356).
				wantStatus(t, r, http.StatusNotImplemented, "not implemented: a write by an App's installation token")
				return
			}
			wantStatus(t, r, http.StatusForbidden, "Resource not accessible by integration")
		})
	}
	if n == 0 {
		t.Fatal("no write operation is served")
	}
	f.writeAsEverything(t, params)
}

// TestKeysTheDescriptionLacks: a request's key that GitHub's description doesn't have changes
// nothing, also in the schemas that answers have too (gen's bodiesAndAnswers), and isn't answered.
func TestKeysTheDescriptionLacks(t *testing.T) {
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	hook := f.send(http.MethodPost, world.Owner, "/repos/acme/api/hooks", `{"config":{"url":"http://hooks.test/a"}}`)
	wantStatus(t, hook, http.StatusCreated, "")
	for _, c := range []struct {
		method, as, path, body string
		status                 int
	}{
		{http.MethodPost, jwt, "/app/installations/" + inst + "/access_tokens", `{"permissions":{"metadata":"read","stray":{"a":1}},"stray":1}`, http.StatusCreated},
		{http.MethodPatch, world.Owner, fmt.Sprintf("/repos/acme/api/hooks/%.0f", hook.object(t)["id"]), `{"config":{"url":"http://hooks.test/b","stray":[1]}}`, http.StatusOK},
		{http.MethodPut, world.Owner, "/repos/acme/api/actions/permissions/fork-pr-contributor-approval", `{"approval_policy":"all_external_contributors","stray":null}`, http.StatusNoContent},
		{http.MethodPut, world.Owner, "/orgs/acme/actions/permissions/fork-pr-contributor-approval", `{"approval_policy":"all_external_contributors","stray":"x"}`, http.StatusNoContent},
		{http.MethodPatch, world.Owner, "/repos/acme/api", `{"description":"New","stray":1}`, http.StatusOK},
	} {
		r := f.send(c.method, c.as, c.path, c.body)
		if wantStatus(t, r, c.status, ""); strings.Contains(r.Raw, "stray") {
			t.Errorf("%s %s: %s", c.method, c.path, r.Raw)
		}
	}
}

// gateBodies are the bodies of single operations gateBody gives its own.
func gateBodies() map[string]string {
	return map[string]string{
		"repos/rename-branch":                        `{"new_name":"x"}`,                                                 // card 110
		"repos/merge-upstream":                       `{"branch":"main"}`,                                                // card 274
		"repos/merge":                                `{"base":"main","head":"x"}`,                                       // card 110
		"repos/create-or-update-file-contents":       `{"message":"x","content":"eA=="}`,                                 // card 111
		"repos/delete-file":                          `{"message":"x","sha":"0123456789abcdef0123456789abcdef01234567"}`, // card 111
		"pulls/create":                               `{"title":"x","head":"x","base":"main"}`,                           // milestone 4
		"pulls/remove-requested-reviewers":           `{"reviewers":["x"]}`,                                              // milestone 4
		"pulls/submit-review":                        `{"event":"COMMENT"}`,                                              // milestone 4
		"pulls/dismiss-review":                       `{"message":"x"}`,                                                  // milestone 4
		"pulls/create-review-comment":                `{"body":"x","commit_id":"x","path":"x","line":1}`,                 // milestone 4
		"pulls/create-reply-for-review-comment":      `{"body":"x"}`,                                                     // milestone 4
		"pulls/update-review-comment":                `{"body":"x"}`,                                                     // card 126
		"pulls/update-review":                        `{"body":"x"}`,                                                     // card 126
		"checks/create":                              `{"name":"x","head_sha":"x"}`,                                      // card 140: only the decoder must accept it
		"pulls/update":                               `{"title":"x"}`,
		"issues/update-milestone":                    `{"title":"x"}`,
		"repos/create-webhook":                       `{"name":"web"}`,
		"actions/review-pending-deployments-for-run": `{"environment_ids":[1],"state":"approved","comment":"x"}`,
		"repos/update-branch-protection":             noProtection, // card 167
	}
}

// gateBody is a body for op that passes the generated decoder, which runs
// before the gate: a write whose body requires more than a name gets its
// own.
func gateBody(op operation) string {
	if b, ok := gateBodies()[op.id]; ok {
		return b
	}
	switch {
	case op.id == "repos/replace-all-topics":
		return `{"names":["x"]}`
	case op.id == "orgs/update-membership-for-authenticated-user":
		return `{"state":"active"}`
	case op.id == "users/set-primary-email-visibility-for-authenticated-user": // card 080
		return `{"visibility":"private"}`
	case op.id == "users/create-public-ssh-key-for-authenticated-user", op.id == "users/create-ssh-signing-key-for-authenticated-user":
		return `{"title":"x","key":"x"}`
	case op.id == "users/add-social-account-for-authenticated-user", op.id == "users/delete-social-account-for-authenticated-user":
		return `{"account_urls":["https://x.com/x"]}`
	case issueTypeBodyOp(op.id): // card 090
		return `{"name":"x","is_enabled":true}`
	case op.id == opIssuesCreate: // card 091
		return `{"title":"x"}`
	case op.id == "issues/create-comment", op.id == "issues/update-comment", // card 094
		op.id == "repos/create-commit-comment", op.id == "repos/update-commit-comment": // card 354
		return `{"body":"x"}`
	case op.id == "issues/create-milestone": // card 095
		return `{"title":"x"}`
	case op.id == "issues/add-labels" || op.id == "issues/set-labels": // card 095
		return `{"labels":["x"]}`
	case reactionCreateOp(op.id): // card 096
		return `{"content":"+1"}`
	case op.id == "issues/add-assignees" || op.id == "issues/remove-assignees": // card 096
		return `{"assignees":["bob"]}`
	case op.id == "issues/add-sub-issue" || op.id == "issues/remove-sub-issue" || op.id == "issues/reprioritize-sub-issue": // card 097
		return `{"sub_issue_id":1,"before_id":2}`
	case op.id == "issues/add-blocked-by-dependency": // card 097
		return `{"issue_id":1}`
	case strings.HasPrefix(op.id, "git/"): // cards 107 and 108
		if b, ok := gitGateBody(op.id); ok {
			return b
		}
	case op.id == "repos/remove-app-access-restrictions" || op.id == "repos/remove-user-access-restrictions":
		return `{"apps":["x"],"users":["x"]}`
	case op.method == http.MethodDelete:
		return ""
	case op.id == "repos/create-or-update-environment" || op.id == "repos/update-webhook-config-for-repo": // which take no other key
		return `{}`
	}
	return `{"name":"x","enabled_repositories":"all","enabled":true,"days":1,"approval_policy":"all_external_contributors",
		"selected_repository_ids":[1],"encrypted_value":"eA==","key_id":"1","value":"x","visibility":"private","config":{"url":"http://x.test"},
		"state":"success","head_sha":"x","ref":"x","tag_name":"x"}`
}

// gitGateBody is gateBody for a Git Data write.
func gitGateBody(op string) (string, bool) {
	sha := strings.Repeat("a", 40)
	switch op {
	case "git/create-ref": // card 107
		return `{"ref":"refs/heads/x","sha":"` + sha + `"}`, true
	case "git/update-ref": // card 107
		return `{"sha":"` + sha + `"}`, true
	case opGitCreateBlob: // card 108
		return `{"content":"x"}`, true
	case opGitCreateTree: // card 108
		return `{"tree":[{"path":"x","mode":"100644","type":"blob","content":"x"}]}`, true
	case "git/create-commit": // card 108
		return `{"message":"x","tree":"` + sha + `"}`, true
	case opGitCreateTag: // card 108
		return `{"tag":"x","message":"x","object":"` + sha + `","type":"commit"}`, true
	}
	return "", false
}

// writeAsEverything sends every write the twin doesn't let a bot make, as
// an installation that may write everything it can hold: a write not
// modelled for a bot is not implemented, and a user's own the 403.
func (f *fixture) writeAsEverything(t *testing.T, params *strings.Replacer) {
	t.Helper()
	all := map[string]string{}
	for _, row := range f.h.table {
		for _, set := range row.Permissions.Sets {
			for name := range set {
				all[name] = "write"
			}
		}
	}
	f.tell(write.By("owen", orgdomain.AppRegistered{Slug: "everything", Name: "Everything", Owner: "acme"}),
		write.By("owen", orgdomain.AppInstalled{App: "everything", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: all}),
		write.By("twin", orgdomain.TokenIssued{Token: "everything-token", Login: "everything[bot]"}))
	for _, op := range operations {
		app := f.h.table[op.id].App
		if app != optable.AppUnmodelled && app != optable.AppRefused {
			continue
		}
		t.Run("writer/"+op.id, func(t *testing.T) {
			var r reply
			twintest.WantNoWrite(t, f.tw, func() { r = f.send(op.method, "token:everything-token", params.Replace(op.path), gateBody(op)) })
			if app == optable.AppUnmodelled {
				wantStatus(t, r, http.StatusNotImplemented, "")
			} else {
				wantStatus(t, r, http.StatusForbidden, "Resource not accessible by integration")
			}
		})
	}
}

// TestCreateRefusals: every refusal writes nothing and leaves the clock.
func TestCreateRefusals(t *testing.T) {
	f := newBase(t)
	f.tell(write.By("alice", orgdomain.TokenIssued{Token: "alice-gist", Login: "alice", Scopes: []string{"gist"}}),
		write.By("owen", orgdomain.TokenIssued{Token: "owen-public", Login: "owen", Scopes: []string{"public_repo"}}))
	cases := []struct {
		name, login, path, body string
		status                  int
		message                 string
	}{
		{"anonymous", "", "/orgs/acme/repos", `{"name":"x"}`, http.StatusUnauthorized, "Requires authentication"},
		{"the App's bot", world.AppBot, "/orgs/acme/repos", `{"name":"x"}`, http.StatusForbidden, "Resource not accessible by integration"},
		{"a member, when members can't create", "alice", "/orgs/acme/repos", `{"name":"x"}`, http.StatusForbidden, msgNeedOrgAdmin},
		{"a non-member", "erin", "/orgs/acme/repos", `{"name":"x"}`, http.StatusForbidden, msgNeedOrgAdmin},
		{"no such organisation", world.Owner, "/orgs/nope/repos", `{"name":"x"}`, http.StatusNotFound, "Not Found"},
		{"a token without repo", "token:alice-gist", "/user/repos", `{"name":"x"}`, http.StatusNotFound, "Not Found"},
		{"public_repo, for a private one", "token:owen-public", "/orgs/acme/repos", `{"name":"x","private":true}`, http.StatusNotFound, "Not Found"},
		// No name and an empty one are the same 422 (captured: org-writes 056 and 057).
		{"no name", world.Owner, "/orgs/acme/repos", `{"private":true}`, http.StatusUnprocessableEntity, msgNameBlank},
		{"an empty name", world.Owner, "/orgs/acme/repos", `{"name":""}`, http.StatusUnprocessableEntity, msgNameBlank},
		{"not JSON", world.Owner, "/orgs/acme/repos", `{"name":`, http.StatusBadRequest, problemsParsingJSON},
		{"a name GitHub rewrites", world.Owner, "/orgs/acme/repos", `{"name":"my repo"}`, http.StatusNotImplemented, ""},
		{"a template", world.Owner, "/orgs/acme/repos", `{"name":"x","license_template":"mit"}`, http.StatusNotImplemented, ""},
		{"no merge method", world.Owner, "/orgs/acme/repos", `{"name":"x","allow_merge_commit":false,"allow_squash_merge":false,"allow_rebase_merge":false}`, http.StatusUnprocessableEntity, msgCreateFailed},
		// An organisation outside an enterprise has no internal repositories (captured: org-writes).
		{"internal visibility", world.Owner, "/orgs/acme/repos", `{"name":"x","visibility":"internal"}`, http.StatusUnprocessableEntity, "Invalid visibility. Valid visibilities are: public, private, internal"},
		{"the owner's name taken in the user's account", "frank", "/user/repos", `{"name":"dotfiles"}`, http.StatusUnprocessableEntity, msgCreateFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNoWrite(t, f.tw, func() { r = f.send(http.MethodPost, c.login, c.path, c.body) })
			wantStatus(t, r, c.status, c.message)
		})
	}
}

// TestCreateFollowsOrgSettings: a create goes through card 066's settings. A
// member may create only the visibilities the organisation lets members
// create, and the new repository starts on the organisation's
// default_repository_branch with the default repository settings.
func TestCreateFollowsOrgSettings(t *testing.T) {
	f := newBase(t)
	f.tell(write.By("owen", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreatePrivateRepositories: new(true), DefaultRepositoryBranch: new("trunk")}))
	var r reply
	twintest.WantNoWrite(t, f.tw, func() { r = f.send(http.MethodPost, "alice", "/orgs/acme/repos", `{"name":"site"}`) })
	wantStatus(t, r, http.StatusForbidden, msgNeedOrgAdmin)
	r = f.send(http.MethodPost, "alice", "/orgs/acme/repos", `{"name":"site","private":true}`)
	wantStatus(t, r, http.StatusCreated, "")
	// Read back as the member who created it: she is its admin.
	r = f.get("alice", "/repos/acme/site")
	body := r.object(t)
	if body["default_branch"] != "trunk" || body["allow_merge_commit"] != true || body["delete_branch_on_merge"] != false ||
		body["web_commit_signoff_required"] != false || body["allow_forking"] != false {
		t.Errorf("body: %s", r.Raw)
	}
	if perms, _ := body["permissions"].(map[string]any); perms["admin"] != true {
		t.Errorf("the creator's permissions: %v", body["permissions"])
	}
}

// TestCreatorIsAdmin: a member who creates an organisation's repository is
// its admin through a direct grant, even when the base permission is none,
// so she can read, list as a direct collaborator and delete it. The grant
// counts toward the organisation's collaborators.
func TestCreatorIsAdmin(t *testing.T) {
	f := newBase(t)
	f.tell(write.By("owen", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.None), MembersCanCreatePrivateRepositories: new(true)}),
		write.By("dana", orgdomain.TokenIssued{Token: "dana-delete", Login: "dana", Scopes: []string{"repo", "delete_repo"}}))
	collaborators := func() float64 {
		n, _ := f.get(world.Owner, "/orgs/acme").object(t)["collaborators"].(float64)
		return n
	}
	before := collaborators()
	r := f.send(http.MethodPost, "dana", "/orgs/acme/repos", `{"name":"site","private":true}`)
	wantStatus(t, r, http.StatusCreated, "")
	if perms, _ := r.object(t)["permissions"].(map[string]any); perms["admin"] != true || perms["push"] != true {
		t.Errorf("the 201's permissions: %v", r.object(t)["permissions"])
	}
	r = f.get("dana", "/repos/acme/site")
	if perms, _ := r.object(t)["permissions"].(map[string]any); r.Status != http.StatusOK || perms["admin"] != true {
		t.Errorf("dana's read: %d %s", r.Status, r.Raw)
	}
	direct := f.get(world.Owner, "/repos/acme/site/collaborators?affiliation=direct")
	if !strings.Contains(direct.Raw, `"login":"dana"`) || !strings.Contains(direct.Raw, `"role_name":"admin"`) || strings.Contains(direct.Raw, `"login":"owen"`) {
		t.Errorf("direct collaborators: %s", direct.Raw)
	}
	// dana had no direct grant on a private repository before.
	if a := collaborators(); a != before+1 {
		t.Errorf("collaborators %v after the create, %v before", a, before)
	}
	r = f.send(http.MethodDelete, "token:dana-delete", "/repos/acme/site", "")
	if r.Status != http.StatusNoContent {
		t.Errorf("the creator's delete: %d %s", r.Status, r.Raw)
	}
}

// TestCreateForUser: POST /user/repos creates in the viewer's own account,
// and a body sent without a JSON Content-Type is still read as JSON.
func TestCreateForUser(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPost, "frank", "/user/repos", `{"name":"blog","has_wiki":false,"has_discussions":true}`, "Content-Type", "application/x-www-form-urlencoded")
	}, twintest.Want{Actor: "frank", Payload: orgdomain.RepoCreated{
		Owner: "frank", Name: "blog", Visibility: orgdomain.Public, HasWiki: new(false), HasDiscussions: new(true),
	}})
	wantStatus(t, r, http.StatusCreated, "")
	body := r.object(t)
	if str(t, body, "full_name") != "frank/blog" || body["has_wiki"] != false || body["has_discussions"] != true || body["private"] != false {
		t.Errorf("body: %s", r.Raw)
	}
	if got := f.get("erin", "/repos/frank/blog"); got.Status != http.StatusOK {
		t.Errorf("a public repository reads %d to a non-member", got.Status)
	}
}

// TestDelete: an admin's delete is one RepoDeleted and a 204; the repository
// is then gone from every read and list, and deleting it again is a 404.
func TestDelete(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodDelete, world.Owner, "/repos/acme/billing", "")
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoDeleted{Repo: "acme/billing"}})
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Fatalf("status %d, body %q", r.Status, r.Raw)
	}
	// A private repository's delete names no scope (new-repos 078).
	if got := header(r, "X-Accepted-OAuth-Scopes"); got != "" {
		t.Errorf("a private repository's delete: X-Accepted-OAuth-Scopes %q, want empty", got)
	}
	for _, login := range []string{world.Owner, "dave"} {
		if got := f.get(login, "/repos/acme/billing"); got.Status != http.StatusNotFound {
			t.Errorf("%s reads the deleted repository: %d", login, got.Status)
		}
	}
	if strings.Contains(f.get(world.Owner, "/orgs/acme/repos").Raw, "acme/billing") {
		t.Error("the deleted repository is still in acme's list")
	}
	twintest.WantNoWrite(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, "/repos/acme/billing", "") })
	wantStatus(t, r, http.StatusNotFound, "Not Found")
	// Its name is free again.
	r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"billing","visibility":"public"}`)
	wantStatus(t, r, http.StatusCreated, "")
	// A public repository's names delete_repo (new-repos 077, forks 046).
	r = f.send(http.MethodDelete, world.Owner, "/repos/acme/billing", "")
	if r.Status != http.StatusNoContent || header(r, "X-Accepted-OAuth-Scopes") != "delete_repo" {
		t.Errorf("a public repository's delete: %d, X-Accepted-OAuth-Scopes %q", r.Status, header(r, "X-Accepted-OAuth-Scopes"))
	}
}

// TestDeleteRefusals: who may not delete, and what each is told.
func TestDeleteRefusals(t *testing.T) {
	f := newBase(t)
	f.tell(write.By("alice", orgdomain.RepoForked{Source: "acme/api", Owner: "alice", Name: "api"}))
	cases := []struct {
		name, login, repo string
		status            int
		message           string
	}{
		{"anonymous", "", "acme/api", http.StatusUnauthorized, "Requires authentication"},
		{"the App's bot", world.AppBot, "acme/api", http.StatusForbidden, "Resource not accessible by integration"},
		{"a writer", "alice", "acme/ops", http.StatusForbidden, msgNeedRepoAdmin},
		{"a maintainer", "mia", "acme/api", http.StatusForbidden, msgNeedRepoAdmin},
		{"a reader of a public repository", "erin", "acme/api", http.StatusForbidden, msgNeedRepoAdmin},
		{"one the viewer can't see", "erin", "acme/ops", http.StatusNotFound, "Not Found"},
		{"one that doesn't exist", world.Owner, "acme/nope", http.StatusNotFound, "Not Found"},
		{"an admin without delete_repo", "frank", "frank/dotfiles", http.StatusForbidden, msgNeedRepoAdmin},
		{"a repository with forks", world.Owner, "acme/api", http.StatusNotImplemented, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNoWrite(t, f.tw, func() { r = f.send(http.MethodDelete, c.login, "/repos/"+c.repo, "") })
			wantStatus(t, r, c.status, c.message)
		})
	}
}

// TestWikiFollowsPlanAndVisibility: a private repository of an organisation
// on GitHub Free shows no wiki, and one created there starts without one, so
// making it public shows none until it is asked for (orgdb's noWiki); one
// asked for while public is kept but hidden while private on Free.
func TestWikiFollowsPlanAndVisibility(t *testing.T) {
	f := newBase(t)
	wiki := func() any { return f.get(world.Owner, "/repos/acme/web").object(t)["has_wiki"] }
	wantStatus(t, f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"web","private":true}`), http.StatusCreated, "")
	if got := wiki(); got != false {
		t.Errorf("private on Free: has_wiki %v", got)
	}
	f.tell(write.By("owen", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: orgdomain.Public}))
	if got := wiki(); got != false {
		t.Errorf("made public: has_wiki %v", got)
	}
	f.tell(write.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/web", HasWiki: new(true)}))
	if got := wiki(); got != true {
		t.Errorf("asked for once public: has_wiki %v", got)
	}
	f.tell(write.By("owen", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: orgdomain.Private}))
	if got := wiki(); got != false {
		t.Errorf("private again: has_wiki %v", got)
	}
	f.tell(write.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10}))
	if got := wiki(); got != true {
		t.Errorf("on Team: has_wiki %v", got)
	}
	// Asked for none, it has none on any plan.
	wantStatus(t, f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"nowiki","private":true,"has_wiki":false}`), http.StatusCreated, "")
	if got := f.get(world.Owner, "/repos/acme/nowiki").object(t)["has_wiki"]; got != false {
		t.Errorf("asked for no wiki: has_wiki %v", got)
	}
}
