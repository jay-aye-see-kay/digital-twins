package rest

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TestActionsRetentionAndApprovals (card 383): for how long artifacts and logs are kept and
// whose fork pull requests wait, of a repository and of an organisation, in both versions.
// The bodies, the 204s, the 422 and the limits of 90 and 400 days are documented; that an
// organisation's days are the most its repositories keep is believed, with who gets which
// refusal: https://docs.github.com/en/rest/actions/permissions
func TestActionsRetentionAndApprovals(t *testing.T) { //nolint:funlen,gocognit // two settings, of a repository and of an organisation, in two versions
	t.Parallel()
	const reader = "Must have admin rights to Repository."
	const api, vault, org = "/repos/acme/api/actions/permissions/", "/repos/acme/vault/actions/permissions/", "/orgs/acme/actions/permissions/"
	const days, policy = "artifact-and-log-retention", "fork-pr-contributor-approval"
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
				eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-org", Login: "alice", Scopes: []string{"admin:org", "repo"}}))
			send := func(method, viewer, path, body string, status int, message string) reply {
				t.Helper()
				r := f.send(method, viewer, path, body, "X-GitHub-Api-Version", version)
				wantStatus(t, r, status, message)
				return r
			}
			kept := func(path string, want, most float64) {
				t.Helper()
				got := send(http.MethodGet, "token:alice-org", path+days, "", http.StatusOK, "").object(t)
				if got["days"] != want || got["maximum_allowed_days"] != most || len(got) != 2 {
					t.Errorf("%s: %v, want %v of %v days", path, got, want, most)
				}
			}
			waits := func(path, want string) {
				t.Helper()
				if got := send(http.MethodGet, "token:alice-org", path+policy, "", http.StatusOK, "").object(t); got["approval_policy"] != want || len(got) != 1 {
					t.Errorf("%s: %v, want %s", path, got, want)
				}
			}
			kept(api, 90, 90)
			kept(vault, 90, 400)
			kept(org, 90, 400)
			for _, path := range []string{api, vault, org} {
				waits(path, "first_time_contributors")
			}
			for _, setting := range []string{days, policy} {
				body := map[string]string{days: `{"days":30}`, policy: `{"approval_policy":"all_external_contributors"}`}[setting]
				send(http.MethodPut, "", api+setting, body, http.StatusUnauthorized, "Requires authentication")
				send(http.MethodPut, "token:erin-token", api+setting, body, http.StatusForbidden, reader)
				send(http.MethodPut, "token:watcher-token", api+setting, body, http.StatusForbidden, "Resource not accessible by integration")
				send(http.MethodPut, "token:alice-token", org+setting, body, http.StatusNotFound, "Not Found")
				send(http.MethodGet, "token:erin-token", org+setting, "", http.StatusNotFound, "Not Found")
			}

			// Days: a public repository keeps at most 90, a private one 400, and none more
			// than its organisation.
			for _, c := range []struct {
				path, body string
				status     int
			}{
				{api, `{"days":0}`, http.StatusUnprocessableEntity}, {api, `{"days":91}`, http.StatusUnprocessableEntity},
				{vault, `{"days":401}`, http.StatusUnprocessableEntity}, {org, `{"days":401}`, http.StatusUnprocessableEntity},
				{api, `{"days":30}`, http.StatusNoContent}, {vault, `{"days":400}`, http.StatusNoContent},
			} {
				send(http.MethodPut, "token:alice-org", c.path+days, c.body, c.status, "")
			}
			kept(api, 30, 90)
			kept(vault, 400, 400)
			send(http.MethodPut, "token:alice-org", org+days, `{"days":60}`, http.StatusNoContent, "")
			kept(org, 60, 400)
			kept(api, 30, 60)
			kept(vault, 60, 60)
			send(http.MethodPut, "token:alice-org", api+days, `{"days":70}`, http.StatusNotImplemented, "")

			// An artifact that is uploaded now is kept for the repository's days, and for
			// fewer if its workflow says so; a log is gone after them.
			ids := f.leaveArtifacts()
			for name, want := range map[string]time.Duration{"report": 30 * 24 * time.Hour, "site": 24 * time.Hour, "vault": 60 * 24 * time.Hour} {
				path := artifactPath(ids[name])
				if name == "vault" {
					path = fmt.Sprintf("/repos/acme/vault/actions/artifacts/%d", ids[name])
				}
				a := send(http.MethodGet, "token:alice-org", path, "", http.StatusOK, "").object(t)
				created, err1 := time.Parse(time.RFC3339, fmt.Sprint(a["created_at"]))
				expires, err2 := time.Parse(time.RFC3339, fmt.Sprint(a["expires_at"]))
				if err1 != nil || err2 != nil || expires.Sub(created) != want {
					t.Errorf("the artifact %s is kept from %v to %v, want for %v", name, a["created_at"], a["expires_at"], want)
				}
			}

			// Whose fork pull requests wait: the organisation's policy, until the
			// repository has its own.
			send(http.MethodPut, "token:alice-org", org+policy, `{"approval_policy":"all_external_contributors"}`, http.StatusNoContent, "")
			waits(api, "all_external_contributors")
			send(http.MethodPut, "token:alice-token", api+policy, `{"approval_policy":"first_time_contributors"}`, http.StatusNoContent, "")
			waits(api, "first_time_contributors")
			waits(vault, "all_external_contributors")
			send(http.MethodPut, "token:alice-token", api+policy, `{"approval_policy":"first_time_contributors_new_to_github"}`, http.StatusNotImplemented, "")
			waits(api, "first_time_contributors")
		})
	}
}
