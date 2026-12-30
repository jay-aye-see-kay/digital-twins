package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// variablesApps are an App with the variables' permissions, installed on acme, and an
// owner's token for the organisation's own.
func variablesApps() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("alice", orgdomain.AppRegistered{Slug: "writer", Name: "writer", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
		eventlog.By("alice", orgdomain.AppInstalled{App: "writer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "writer-token", Login: "writer[bot]"}),
		eventlog.By("alice", orgdomain.AppRegistered{Slug: "watcher", Name: "watcher", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
		eventlog.By("alice", orgdomain.AppInstalled{App: "watcher", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "watcher-token", Login: "watcher[bot]"}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "alice-public", Login: "alice", Scopes: []string{"public_repo"}}),
		eventlog.By("alice", orgdomain.AppRegistered{Slug: "keeper", Name: "keeper", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions_variables": "write", "metadata": "read", "organization_actions_variables": "write", "organization_secrets": "write", "secrets": "write"}}),
		eventlog.By("alice", orgdomain.AppInstalled{App: "keeper", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions_variables": "write", "metadata": "read", "organization_actions_variables": "write", "organization_secrets": "write", "secrets": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "keeper-token", Login: "keeper[bot]"}),
		eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-org", Login: "alice", Scopes: []string{"admin:org", "repo"}}),
	}
}

// TestRepoVariables (card 379): a repository's configuration variables, in both versions.
// The bodies, the statuses of a success and the names' conventions are documented; the
// 409 is what gh's `variable set` reads; who gets which refusal and the words are
// believed: https://docs.github.com/en/rest/actions/variables
func TestRepoVariables(t *testing.T) { //nolint:gocognit,funlen // one repository's variables, from none to none, in two versions
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	const path = "/repos/acme/api/actions/variables"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.append(variablesApps()...)
			send := func(method, viewer, path, body string, status int, message string) reply {
				t.Helper()
				r := f.send(method, viewer, path, body, "X-GitHub-Api-Version", version)
				wantStatus(t, r, status, message)
				return r
			}
			for _, c := range []struct {
				viewer  string
				status  int
				message string
			}{
				{"", http.StatusUnauthorized, "Requires authentication"},
				{"token:erin-token", http.StatusForbidden, reader},
				{"token:alice-public", http.StatusForbidden, reader},
				{"token:watcher-token", http.StatusForbidden, noGrant},
			} {
				send(http.MethodPost, c.viewer, path, `{"name":"REGION","value":"eu"}`, c.status, c.message)
				if c.viewer != "" {
					send(http.MethodGet, c.viewer, path, "", c.status, c.message)
				}
			}
			send(http.MethodGet, "", path, "", http.StatusUnauthorized, "Requires authentication")
			for name, message := range map[string]string{
				"1ST": "Variable name can only contain", "WITH SPACE": "Variable name can only contain", "": "Variable name can only contain",
				"GITHUB_X": "Variable names must not start with GITHUB_.", "github_x": "Variable names must not start with GITHUB_.",
			} {
				r := f.send(http.MethodPost, "token:alice-token", path, fmt.Sprintf(`{"name":%q,"value":"x"}`, name), "X-GitHub-Api-Version", version)
				if r.Status != http.StatusUnprocessableEntity || !strings.Contains(r.Raw, message) {
					t.Errorf("a variable named %q: %d %s", name, r.Status, r.Raw)
				}
			}
			send(http.MethodPost, "token:alice-token", path, `{"name":"EMPTY","value":""}`, http.StatusNotImplemented, "")
			send(http.MethodPost, "token:alice-token", path, `{"name":"BIG","value":"`+strings.Repeat("x", 48*1024+1)+`"}`, http.StatusNotImplemented, "")

			created := send(http.MethodPost, "token:alice-token", path, `{"name":"region","value":"eu"}`, http.StatusCreated, "")
			if strings.TrimSpace(created.Raw) != "{}" {
				t.Errorf("a created variable is answered %s, want {}", created.Raw)
			}
			send(http.MethodPost, "token:keeper-token", path, `{"name":"REGION","value":"us"}`, http.StatusConflict, "Already exists - Variable already exists")
			send(http.MethodPost, "token:keeper-token", path, `{"name":"_tier","value":"1"}`, http.StatusCreated, "")
			got := send(http.MethodGet, "token:alice-token", path+"/Region", "", http.StatusOK, "").object(t)
			if got["name"] != "REGION" || got["value"] != "eu" || got["created_at"] != got["updated_at"] || len(got) != 4 {
				t.Errorf("the variable: %v", got)
			}
			send(http.MethodGet, "token:alice-token", path+"/NONE", "", http.StatusNotFound, "Not Found")
			send(http.MethodPatch, "token:alice-token", path+"/NONE", `{"value":"x"}`, http.StatusNotFound, "Not Found")
			send(http.MethodDelete, "token:alice-token", path+"/NONE", "", http.StatusNotFound, "Not Found")

			// A change that changes nothing leaves updated_at; one that does moves it.
			send(http.MethodPatch, "token:alice-token", path+"/region", `{"name":"REGION","value":"eu"}`, http.StatusNoContent, "")
			if same := send(http.MethodGet, "token:alice-token", path+"/REGION", "", http.StatusOK, "").object(t); same["updated_at"] != got["updated_at"] {
				t.Errorf("a change of nothing moved updated_at: %v", same)
			}
			send(http.MethodPatch, "token:alice-token", path+"/region", `{"name":"_TIER"}`, http.StatusConflict, "Already exists - Variable already exists")
			send(http.MethodPatch, "token:alice-token", path+"/region", `{"name":"2"}`, http.StatusUnprocessableEntity, "")
			send(http.MethodPatch, "token:keeper-token", path+"/region", `{"name":"zone","value":"us"}`, http.StatusNoContent, "")
			send(http.MethodGet, "token:alice-token", path+"/REGION", "", http.StatusNotFound, "Not Found")
			send(http.MethodGet, "token:watcher-token", path+"/ZONE", "", http.StatusForbidden, noGrant)
			zone := send(http.MethodGet, "token:keeper-token", path+"/ZONE", "", http.StatusOK, "").object(t)
			if zone["value"] != "us" || zone["created_at"] != got["created_at"] || zone["updated_at"] == got["updated_at"] {
				t.Errorf("the renamed variable: %v, was %v", zone, got)
			}

			// The list is by name, 10 to a page and 30 at most.
			for i := range 31 {
				send(http.MethodPost, "token:alice-token", path, fmt.Sprintf(`{"name":"N%02d","value":"%d"}`, i, i), http.StatusCreated, "")
			}
			for query, want := range map[string]struct {
				first string
				n     int
				next  bool
			}{"": {"N00", 10, true}, "?per_page=100": {"N00", 30, true}, "?per_page=30&page=2": {"N30", 3, false}, "?per_page=5&page=2": {"N05", 5, true}, "?page=9": {"", 0, false}} {
				r := send(http.MethodGet, "token:alice-token", path+query, "", http.StatusOK, "")
				list := r.object(t)
				variables := namesIn(t, r, "variables")
				if list["total_count"] != float64(33) || len(variables) != want.n || want.n > 0 && variables[0] != want.first {
					t.Errorf("GET %s: %d of %v, the first %v", query, len(variables), list["total_count"], variables)
				}
				if link := r.Header.Get("Link"); want.next != strings.Contains(link, `rel="next"`) {
					t.Errorf("GET %s: Link %q", query, link)
				}
			}
			send(http.MethodDelete, "token:alice-token", path+"/zone", "", http.StatusNoContent, "")
			send(http.MethodDelete, "token:alice-token", path+"/zone", "", http.StatusNotFound, "Not Found")

			// A private repository's take the repo scope, and a reader of it is refused.
			const vault = "/repos/acme/vault/actions/variables"
			send(http.MethodGet, "token:rita-token", vault, "", http.StatusForbidden, reader)
			send(http.MethodGet, "token:erin-token", vault, "", http.StatusNotFound, "Not Found")
			send(http.MethodGet, "token:alice-public", vault, "", http.StatusNotFound, "Not Found")
			send(http.MethodPost, "token:alice-token", vault, `{"name":"A","value":"1"}`, http.StatusCreated, "")
		})
	}
}

// TestOrgVariables (card 379): an organisation's, with their visibility and selected
// repositories, and those that a repository may read. As TestRepoVariables; the 409 of
// selected repositories is the description's.
func TestOrgVariables(t *testing.T) { //nolint:gocognit,funlen // one organisation's variables, from none to none, in two versions
	t.Parallel()
	const path, notSelected = "/orgs/acme/actions/variables", "Visibility is not set to selected"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.append(variablesApps()...)
			send := func(method, viewer, path, body string, status int, message string) reply {
				t.Helper()
				r := f.send(method, viewer, path, body, "X-GitHub-Api-Version", version)
				wantStatus(t, r, status, message)
				return r
			}
			id := func(viewer, repo string) any {
				t.Helper()
				return send(http.MethodGet, viewer, "/repos/"+repo, "", http.StatusOK, "").object(t)["id"]
			}
			api, vault, other := id("token:alice-org", "acme/api"), id("token:alice-org", "acme/vault"), id("token:dave-token", "dave/api")
			names := func(viewer, path, list string) string {
				t.Helper()
				return strings.Join(namesIn(t, send(http.MethodGet, viewer, path, "", http.StatusOK, ""), list), " ")
			}
			for _, viewer := range []string{"token:erin-token", "token:alice-token"} { // no member, and an owner without admin:org
				send(http.MethodGet, viewer, path, "", http.StatusNotFound, "Not Found")
				send(http.MethodPost, viewer, path, `{"name":"A","value":"1","visibility":"all"}`, http.StatusNotFound, "Not Found")
			}
			send(http.MethodGet, "", path, "", http.StatusUnauthorized, "Requires authentication")
			send(http.MethodPost, "token:watcher-token", path, `{"name":"A","value":"1","visibility":"all"}`, http.StatusForbidden, "Resource not accessible by integration")

			send(http.MethodPost, "token:alice-org", path, `{"name":"everywhere","value":"1","visibility":"all"}`, http.StatusCreated, "")
			send(http.MethodPost, "token:keeper-token", path, `{"name":"INSIDE","value":"2","visibility":"private"}`, http.StatusCreated, "")
			send(http.MethodPost, "token:alice-org", path, fmt.Sprintf(`{"name":"CHOSEN","value":"3","visibility":"selected","selected_repository_ids":[%.0f]}`, api), http.StatusCreated, "")
			send(http.MethodPost, "token:alice-org", path, `{"name":"NOWHERE","value":"4","visibility":"selected"}`, http.StatusCreated, "")
			send(http.MethodPost, "token:alice-org", path, `{"name":"CHOSEN","value":"3","visibility":"all"}`, http.StatusConflict, "Already exists - Variable already exists")
			send(http.MethodPost, "token:alice-org", path, `{"name":"gITHUB_A","value":"3","visibility":"all"}`, http.StatusUnprocessableEntity, "Variable names must not start with GITHUB_.")
			// What no page says the answer to is refused by name.
			send(http.MethodPost, "token:alice-org", path, fmt.Sprintf(`{"name":"B","value":"3","visibility":"all","selected_repository_ids":[%.0f]}`, api), http.StatusNotImplemented, "")
			send(http.MethodPost, "token:alice-org", path, fmt.Sprintf(`{"name":"B","value":"3","visibility":"selected","selected_repository_ids":[%.0f]}`, other), http.StatusNotImplemented, "")
			if got := names("token:alice-org", path, "variables"); got != "CHOSEN EVERYWHERE INSIDE NOWHERE" {
				t.Errorf("the organisation's variables: %s", got)
			}

			chosen := send(http.MethodGet, "token:alice-org", path+"/chosen", "", http.StatusOK, "").object(t)
			if chosen["visibility"] != "selected" || !strings.HasSuffix(fmt.Sprint(chosen["selected_repositories_url"]), "/orgs/acme/actions/variables/CHOSEN/repositories") || len(chosen) != 6 {
				t.Errorf("a variable of selected repositories: %v", chosen)
			}
			if all := send(http.MethodGet, "token:keeper-token", path+"/EVERYWHERE", "", http.StatusOK, "").object(t); all["visibility"] != "all" || len(all) != 5 {
				t.Errorf("a variable of all repositories: %v", all)
			}

			// The selected repositories: listed, one more, one fewer, and all at once.
			repos := path + "/CHOSEN/repositories"
			selected := func() string {
				t.Helper()
				r := send(http.MethodGet, "token:alice-org", repos, "", http.StatusOK, "")
				out := namesIn(t, r, "repositories")
				if total := r.object(t)["total_count"]; total != float64(len(out)) {
					t.Errorf("total_count %v of %v", total, out)
				}
				return strings.Join(out, " ")
			}
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, vault), "", http.StatusNoContent, "")
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, vault), "", http.StatusNoContent, "")
			if got := selected(); got != "api vault" {
				t.Errorf("selected: %s", got)
			}
			send(http.MethodDelete, "token:keeper-token", fmt.Sprintf("%s/%.0f", repos, api), "", http.StatusNoContent, "")
			send(http.MethodDelete, "token:keeper-token", fmt.Sprintf("%s/%.0f", repos, api), "", http.StatusNoContent, "")
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, other), "", http.StatusNotFound, "Not Found")
			if got := selected(); got != "vault" {
				t.Errorf("selected: %s", got)
			}
			send(http.MethodPut, "token:alice-org", repos, fmt.Sprintf(`{"selected_repository_ids":[%.0f,%.0f]}`, vault, api), http.StatusNoContent, "")
			if got := selected(); got != "api vault" {
				t.Errorf("selected: %s", got)
			}
			for _, c := range [][2]string{{http.MethodGet, ""}, {http.MethodPut, `{"selected_repository_ids":[]}`}} {
				send(c[0], "token:alice-org", path+"/INSIDE/repositories", c[1], http.StatusConflict, notSelected)
			}
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/INSIDE/repositories/%.0f", path, api), "", http.StatusConflict, notSelected)
			send(http.MethodDelete, "token:alice-org", fmt.Sprintf("%s/INSIDE/repositories/%.0f", path, api), "", http.StatusConflict, notSelected)
			send(http.MethodGet, "token:alice-org", path+"/NONE/repositories", "", http.StatusNotFound, "Not Found")

			// What a repository may read of them: by visibility.
			shared := func(repo string) string {
				t.Helper()
				return names("token:alice-org", "/repos/acme/"+repo+"/actions/organization-variables", "variables")
			}
			if public, private := shared("api"), shared("vault"); public != "CHOSEN EVERYWHERE" || private != "CHOSEN EVERYWHERE INSIDE" {
				t.Errorf("shared with the public repository %q, with the private one %q", public, private)
			}
			// On the Free plan a private repository reads none.
			f.append(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "free", Space: 1, PrivateRepos: 1, Seats: 5}))
			if public, private := shared("api"), shared("vault"); public != "CHOSEN EVERYWHERE" || private != "" {
				t.Errorf("on the Free plan: shared with the public repository %q, with the private one %q", public, private)
			}

			// A change: the visibility forgets the selected repositories.
			send(http.MethodPatch, "token:alice-org", path+"/chosen", `{"visibility":"all","value":"three"}`, http.StatusNoContent, "")
			send(http.MethodGet, "token:alice-org", repos, "", http.StatusConflict, notSelected)
			send(http.MethodPatch, "token:alice-org", path+"/chosen", fmt.Sprintf(`{"name":"PICKED","visibility":"selected","selected_repository_ids":[%.0f]}`, vault), http.StatusNoContent, "")
			if got := names("token:alice-org", path+"/PICKED/repositories", "repositories"); got != "vault" {
				t.Errorf("selected after the change: %s", got)
			}
			send(http.MethodPatch, "token:alice-org", path+"/everywhere", fmt.Sprintf(`{"selected_repository_ids":[%.0f]}`, vault), http.StatusNotImplemented, "")
			send(http.MethodPatch, "token:alice-org", path+"/PICKED", `{}`, http.StatusNoContent, "")
			send(http.MethodDelete, "token:alice-org", path+"/picked", "", http.StatusNoContent, "")
			send(http.MethodDelete, "token:alice-org", path+"/picked", "", http.StatusNotFound, "Not Found")
			if got := names("token:alice-org", path, "variables"); got != "EVERYWHERE INSIDE NOWHERE" {
				t.Errorf("the organisation's variables at the end: %s", got)
			}
		})
	}
}

// namesIn are the names of the things in the list that a body has under key.
func namesIn(t *testing.T, r reply, key string) []string {
	t.Helper()
	list, ok := r.object(t)[key].([]any)
	if !ok {
		t.Fatalf("no list %q in %s", key, r.Raw)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		o, _ := item.(map[string]any)
		name, ok := o["name"].(string)
		if !ok {
			t.Fatalf("an item without a name in %s", r.Raw)
		}
		out = append(out, name)
	}
	return out
}
