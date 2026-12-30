package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TestActionsEnabled (card 382): whether Actions is on, of a repository and by its
// organisation's policy, in both versions. The bodies and the 204s are documented; who gets
// which refusal is believed, and what no page says the answer to is refused by name:
// https://docs.github.com/en/rest/actions/permissions
func TestActionsEnabled(t *testing.T) { //nolint:funlen,gocognit // one repository and its organisation, setting by setting, in two versions
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	const path, orgPath = "/repos/acme/api/actions/permissions", "/orgs/acme/actions/permissions"
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newActionsWorld(t)
			f.append(eventlog.By("alice", orgdomain.AppRegistered{Slug: "writer", Name: "writer", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
				eventlog.By("alice", orgdomain.AppInstalled{App: "writer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "write", "metadata": "read"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "writer-token", Login: "writer[bot]"}),
				eventlog.By("alice", orgdomain.AppRegistered{Slug: "watcher", Name: "watcher", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
				eventlog.By("alice", orgdomain.AppInstalled{App: "watcher", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"actions": "read", "metadata": "read"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "watcher-token", Login: "watcher[bot]"}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "alice-public", Login: "alice", Scopes: []string{"public_repo"}}),
				eventlog.By("alice", orgdomain.AppRegistered{Slug: "keeper", Name: "keeper", Owner: "acme", URL: "https://acme.test/", Permissions: map[string]string{"administration": "write", "metadata": "read", "organization_administration": "write"}}),
				eventlog.By("alice", orgdomain.AppInstalled{App: "keeper", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read", "organization_administration": "write"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: "keeper-token", Login: "keeper[bot]"}),
				eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-org", Login: "alice", Scopes: []string{"admin:org", "repo"}}))
			send := func(method, viewer, path, body string, status int, message string) reply {
				t.Helper()
				r := f.send(method, viewer, path, body, "X-GitHub-Api-Version", version)
				wantStatus(t, r, status, message)
				return r
			}
			has := func(enabled bool) {
				t.Helper()
				got := send(http.MethodGet, "token:alice-token", path, "", http.StatusOK, "").object(t)
				if got["enabled"] != enabled || got["allowed_actions"] != "all" || got["sha_pinning_required"] != false || len(got) != 3 {
					t.Errorf("the repository's permissions: %v, want enabled %t", got, enabled)
				}
			}
			policy := func(want string) {
				t.Helper()
				got := send(http.MethodGet, "token:alice-org", orgPath, "", http.StatusOK, "").object(t)
				_, url := got["selected_repositories_url"]
				if got["enabled_repositories"] != want || got["allowed_actions"] != "all" || url != (want == "selected") {
					t.Errorf("the organisation's permissions: %v, want %s", got, want)
				}
			}
			id := func(viewer, repo string) any {
				t.Helper()
				return send(http.MethodGet, viewer, "/repos/"+repo, "", http.StatusOK, "").object(t)["id"]
			}
			api, vault, other := id("token:alice-org", "acme/api"), id("token:alice-org", "acme/vault"), id("token:dave-token", "dave/api")
			has(true)
			policy("all")
			for _, c := range []struct {
				viewer, path string
				status       int
				message      string
			}{
				{"", path, http.StatusUnauthorized, "Requires authentication"},
				{"token:erin-token", path, http.StatusForbidden, reader},
				{"token:alice-public", path, http.StatusForbidden, reader},
				{"token:watcher-token", path, http.StatusForbidden, noGrant},
				{"token:erin-token", orgPath, http.StatusNotFound, "Not Found"},
				{"token:alice-token", orgPath, http.StatusNotFound, "Not Found"},
				{"token:watcher-token", orgPath, http.StatusForbidden, noGrant},
			} {
				body := `{"enabled":false}`
				if c.path == orgPath {
					body = `{"enabled_repositories":"none"}`
				}
				send(http.MethodPut, c.viewer, c.path, body, c.status, c.message)
			}
			// What the twin can't hold a workflow to is refused by name.
			send(http.MethodPut, "token:alice-token", path, `{"enabled":true,"allowed_actions":"selected"}`, http.StatusNotImplemented, "")
			send(http.MethodPut, "token:alice-token", path, `{"enabled":true,"sha_pinning_required":true}`, http.StatusNotImplemented, "")
			send(http.MethodPut, "token:alice-org", orgPath, `{"enabled_repositories":"all","allowed_actions":"local_only"}`, http.StatusNotImplemented, "")
			send(http.MethodGet, "token:alice-org", orgPath+"/repositories", "", http.StatusNotImplemented, "")
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/repositories/%.0f", orgPath, api), "", http.StatusNotImplemented, "")
			send(http.MethodGet, "token:alice-token", path+"/selected-actions", "", http.StatusNotImplemented, "not implemented")

			// The repository's own switch, and a dispatch where it is off.
			send(http.MethodPut, "token:alice-token", path, `{"enabled":false,"allowed_actions":"all","sha_pinning_required":false}`, http.StatusNoContent, "")
			has(false)
			send(http.MethodPost, "token:alice-token", "/repos/acme/api/actions/workflows/release.yml/dispatches", `{"ref":"main"}`, http.StatusNotImplemented, "")
			send(http.MethodPut, "token:keeper-token", path, `{"enabled":true}`, http.StatusNoContent, "")
			has(true)
			dispatched := http.StatusNoContent
			if version == "2026-03-10" {
				dispatched = http.StatusOK // which names the run always
			}
			send(http.MethodPost, "token:alice-token", "/repos/acme/api/actions/workflows/release.yml/dispatches", `{"ref":"main"}`, dispatched, "")

			// The organisation's policy: none, then selected repositories.
			send(http.MethodPut, "token:alice-org", orgPath, `{"enabled_repositories":"none"}`, http.StatusNoContent, "")
			policy("none")
			has(false)
			send(http.MethodPut, "token:alice-token", path, `{"enabled":true}`, http.StatusNotImplemented, "")
			send(http.MethodPut, "token:keeper-token", orgPath, `{"enabled_repositories":"selected"}`, http.StatusNoContent, "")
			policy("selected")
			has(false)
			repos := orgPath + "/repositories"
			selected := func() string {
				t.Helper()
				r := send(http.MethodGet, "token:alice-org", repos, "", http.StatusOK, "")
				names := namesIn(t, r, "repositories")
				if total := r.object(t)["total_count"]; total != float64(len(names)) {
					t.Errorf("total_count %v of %v", total, names)
				}
				return strings.Join(names, " ")
			}
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, api), "", http.StatusNoContent, "")
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, api), "", http.StatusNoContent, "")
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, other), "", http.StatusNotFound, "Not Found")
			has(true)
			if got := selected(); got != "api" {
				t.Errorf("selected: %s", got)
			}
			send(http.MethodPut, "token:keeper-token", repos, fmt.Sprintf(`{"selected_repository_ids":[%.0f]}`, vault), http.StatusNoContent, "")
			has(false)
			send(http.MethodPut, "token:alice-org", repos, fmt.Sprintf(`{"selected_repository_ids":[%.0f]}`, other), http.StatusNotImplemented, "")
			send(http.MethodDelete, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, vault), "", http.StatusNoContent, "")
			send(http.MethodDelete, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, vault), "", http.StatusNoContent, "")
			if got := selected(); got != "" {
				t.Errorf("selected at the end: %s", got)
			}
			send(http.MethodPut, "token:alice-org", orgPath, `{"enabled_repositories":"all"}`, http.StatusNoContent, "")
			has(true)
		})
	}
}
