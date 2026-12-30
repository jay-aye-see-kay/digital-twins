package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
)

// What holds of every body of the control plane, by the endpoints that have the most of it.

// TestControlEndpoints: GitHub's twin lists its endpoints, and each takes one JSON value.
func TestControlEndpoints(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	controltest.Endpoints(t, func(method, path, body string) (int, string) {
		r := s.do(method, path, "", body)
		return r.status, r.body
	}, "/__control/runner/job", "/__control/webhooks/deliver", "/__control/invitation-limits", "/__control/snapshot")
}

// TestPermissionsByRequest: a PUT changes the permissions that it names, and an App keeps its
// writes unless the same PUT says them.
func TestPermissionsByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	s.put("apps/critic", `{"owner":"initech","name":"Critic","external_url":"https://critic.test","permissions":{"metadata":"read","contents":"read","issues":"write"},
		"events":["push","issues"],"webhook":{"url":"http://127.0.0.1:1/","content_type":"json"}}`)
	const at = "apps/critic/installations/initech"
	s.put(at, `{}`)
	is := func(permissions, events string) {
		t.Helper()
		app := s.ask(http.MethodGet, "/apps/critic", "ada-token", "")
		if got := fmt.Sprint(app["permissions"], app["events"]); got != "map["+permissions+"] ["+events+"]" {
			t.Errorf("the App has %s, want %s and %s", got, permissions, events)
		}
	}
	s.put("apps/critic", `{"permissions":{"checks":"write"}}`)
	is("checks:write contents:read issues:write metadata:read", "check_run check_suite issues push")
	s.refused(422, "permissions: critic would hear of issues no more, so say its events too", http.MethodPut, "apps/critic", `{"permissions":{"issues":null}}`)
	s.refused(422, "permissions: critic would hear of check_run no more", http.MethodPut, "apps/critic", `{"permissions":{"checks":"read"}}`)
	s.put("apps/critic", `{"permissions":{"issues":null,"checks":null,"pages":null},"events":["push"]}`)
	is("contents:read metadata:read", "push")
	s.unwritten("apps/critic", `{"permissions":{"contents":"read","issues":null}}`)
	s.refused(422, `permissions: GitHub has none called "issue"`, http.MethodPut, "apps/critic", `{"permissions":{"issue":"read"}}`)
	s.refused(422, `permissions.workflows: GitHub has no level "read" of it`, http.MethodPut, "apps/critic", `{"permissions":{"workflows":"read"}}`)
	s.refused(422, `permissions: GitHub has none called "issue"`, http.MethodPut, "apps/other", `{"owner":"ada","name":"O","external_url":"https://o.test","permissions":{"issue":"read"}}`)

	held := func(want string) {
		t.Helper()
		if got := fmt.Sprint(s.rows(s.ask(http.MethodGet, "/orgs/initech/installations", "ada-token", ""), "installations")[0]["permissions"]); got != "map["+want+"]" {
			t.Errorf("the installation holds %s, want %s", got, want)
		}
	}
	held("contents:read issues:write metadata:read")
	s.put(at, `{"permissions":{"issues":null}}`)
	held("contents:read metadata:read")
}

// unwritten puts what is so already.
func (s teller) unwritten(path, body string) {
	s.t.Helper()
	before := s.twin.Status()
	if s.put(path, body); s.twin.Status() != before {
		s.t.Errorf("%s is so already, and was written again", body)
	}
}

// TestTokensByRequest: a token is what a PUT last said of it, whether it was revoked or not, and
// only its holder's to change.
func TestTokensByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	scopes := func(token, want string) {
		t.Helper()
		if r := s.do(http.MethodGet, "/user", token, ""); r.header.Get("X-Oauth-Scopes") != want || (r.status == http.StatusOK) != (want != "") {
			t.Errorf("%s: %d with the scopes %q, want %q", token, r.status, r.header.Get("X-Oauth-Scopes"), want)
		}
	}
	s.unwritten("users/ada", `{"tokens":{"ada-token":{"scopes":["repo","admin:org"]}}}`)
	s.unwritten("users/ada", `{"tokens":{"ada-token":{}}}`)
	s.put("users/ada", `{"tokens":{"ada-token":{"scopes":["user","admin:org","repo"]}}}`)
	scopes("ada-token", "admin:org, repo, user")
	s.put("users/ada", `{"tokens":{"spare":{"scopes":["gist"]}}}`)
	s.put("users/ada", `{"tokens":{"spare":null}}`)
	scopes("spare", "")
	s.put("users/ada", `{"tokens":{"spare":{"scopes":["repo"]}}}`)
	scopes("spare", "repo")
	s.put("users/ada", `{"tokens":{"spare":null}}`)
	s.put("users/ben", `{"tokens":{"spare":{"scopes":["user"]}}}`)
	scopes("spare", "user")
	s.refused(422, "tokens.spare: not allowed: it is the token of ben", http.MethodPut, "users/ada", `{"tokens":{"spare":null}}`)
	s.refused(422, "tokens.new: a user's token gives its scopes", http.MethodPut, "users/ada", `{"tokens":{"new":{}}}`)

}

// TestInstallationTokensByRequest: the same of a token of an App's, by what it is narrowed to.
func TestInstallationTokensByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	s.ask(http.MethodPost, "/orgs/initech/repos", "ada-token", `{"name":"api"}`)
	s.put("orgs/globex", `{"owner":"ada"}`)
	s.put("apps/critic", `{"owner":"ada","name":"Critic","external_url":"https://critic.test","public":true,"permissions":{"metadata":"read","issues":"write"}}`)
	const at = "apps/critic/installations/initech"
	s.put(at, `{"tokens":{"bot":{"repositories":["api"],"permissions":{"metadata":"read","issues":"write"}}}}`)
	s.put("apps/critic/installations/globex", `{}`)
	reaches := func(want ...any) {
		t.Helper()
		list := s.rows(s.ask(http.MethodGet, "/installation/repositories", "bot", ""), "repositories")
		got := make([]any, len(list))
		for i, r := range list {
			got[i] = r["name"]
		}
		if !slices.Equal(got, want) {
			t.Errorf("it reaches %q, want %q", got, want)
		}
	}
	reaches("api")
	s.unwritten(at, `{"tokens":{"bot":{"repositories":["api"],"permissions":{"issues":"write"}}}}`)
	s.put(at, `{"tokens":{"bot":{"repositories":["web"]}}}`)
	reaches("web")
	s.put(at, `{"tokens":{"bot":{"permissions":{"issues":null}}}}`)
	if r := s.do(http.MethodPost, "/repos/initech/web/issues", "bot", `{"title":"No"}`); r.status != http.StatusForbidden {
		t.Errorf("a permission taken away: %d %s", r.status, r.body)
	}
	s.refused(422, "tokens.bot: not allowed: it is the token of critic[bot] on initech", http.MethodPut, "apps/critic/installations/globex", `{"tokens":{"bot":null}}`)
	s.put(at, `{"tokens":{"bot":null}}`)
	s.put(at, `{"tokens":{"bot":{}}}`)
	reaches("web", "api")
}

// TestMembersByRequest: who is in an organisation, without the two calls of the API that it takes.
func TestMembersByRequest(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	for _, name := range []string{"ada", "ben", "cleo", "dora"} {
		s.put("users/"+name, fmt.Sprintf(`{"tokens":{"%s-token":{"scopes":["admin:org"]}}}`, name))
	}
	roles := func(want string) {
		t.Helper()
		var got []string
		for _, name := range []string{"ada", "ben", "cleo", "dora"} {
			if r := s.do(http.MethodGet, "/user/memberships/orgs/initech", name+"-token", ""); r.status == http.StatusOK {
				m := s.ask(http.MethodGet, "/user/memberships/orgs/initech", name+"-token", "")
				got = append(got, fmt.Sprint(name, " ", m["role"], " ", m["state"]))
			}
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("the members are %q, want %q", got, want)
		}
	}
	const members = `{"owner":"ada","members":{"ada":"admin","ben":"member"}}`
	s.put("orgs/initech", members)
	roles("ada admin active, ben member active")
	s.unwritten("orgs/initech", members)
	s.ask(http.MethodPut, "/orgs/initech/memberships/cleo", "ada-token", `{"role":"member"}`)
	roles("ada admin active, ben member active, cleo member pending")
	s.put("orgs/initech", `{"members":{"cleo":"admin","ben":"admin","dora":null}}`)
	roles("ada admin active, ben admin active, cleo admin active")
	s.put("orgs/initech", `{"members":{"ada":null,"ben":"member"}}`)
	roles("ben member active, cleo admin active")
	s.refused(422, "members.cleo: not allowed", http.MethodPut, "orgs/initech", `{"members":{"cleo":null}}`)
	s.refused(422, `members.nobody: not found: `, http.MethodPut, "orgs/initech", `{"members":{"nobody":"member"}}`)
	s.refused(422, "members.dora: ", http.MethodPut, "orgs/initech", `{"members":{"dora":"owner"}}`)
}

// TestWhatIsLeftOutStays: of a plan, and of an address.
func TestWhatIsLeftOutStays(t *testing.T) {
	t.Parallel()
	s := newTeller(t)
	s.initech()
	s.put("orgs/initech", `{"plan":{"seats":20}}`)
	if got := fmt.Sprint(s.ask(http.MethodGet, "/orgs/initech", "ada-token", "")["plan"]); got != "map[filled_seats:2 name:team private_repos:10000 seats:20 space:9.76562499e+08]" {
		t.Errorf("the plan: %s", got)
	}
	s.refused(400, "plan: name: a JSON number won't do", http.MethodPut, "orgs/initech", `{"plan":{"name":7}}`)

	s.put("users/ada", `{"tokens":{"ada-token":{"scopes":["user"]}},"emails":{"ada@initech.test":{"primary":true,"verified":true,"visibility":"public"}}}`)
	has := func(want string) {
		t.Helper()
		if r := s.do(http.MethodGet, "/user/emails", "ada-token", ""); r.body != want {
			t.Errorf("her addresses: %s, want %s", r.body, want)
		}
	}
	s.put("users/ada", `{"emails":{"ADA@initech.test":{"visibility":"private"},"ada@home.test":{}}}`)
	has(`[{"email":"ADA@initech.test","primary":true,"verified":true,"visibility":"private"},{"email":"ada@home.test","primary":false,"verified":false,"visibility":null}]`)
	s.put("users/ada", `{"emails":{"ada@home.test":{"primary":true,"verified":true,"visibility":"private"},"ada@initech.test":{"primary":false}}}`)
	has(`[{"email":"ada@home.test","primary":true,"verified":true,"visibility":"private"},{"email":"ada@initech.test","primary":false,"verified":true,"visibility":null}]`)
	s.refused(422, "emails.ada@home.test: the twin has nobody lose an address", http.MethodPut, "users/ada", `{"emails":{"ada@home.test":null}}`)
	s.refused(422, "emails.x@home.test: a primary address must be verified", http.MethodPut, "users/ada", `{"emails":{"x@home.test":{"primary":true}}}`)
}
