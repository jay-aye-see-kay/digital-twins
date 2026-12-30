package rest

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/sealedbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// secretBody is the body that sets a secret: its value sealed for the public key at path,
// as its reader has it, with more members of the body if any.
func secretBody(t *testing.T, f actionsWorld, viewer, keyPath, value, more string) string {
	t.Helper()
	r := f.get(viewer, keyPath)
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	id, _ := got["key_id"].(string)
	public, _ := got["key"].(string)
	key, err := sealedbox.ForPublic(public)
	if err != nil || id == "" || len(got) != 2 {
		t.Fatalf("the public key at %s: %v (%v)", keyPath, got, err)
	}
	sealed, err := key.Seal([]byte(value), bytes.NewReader(bytes.Repeat([]byte(value+"."), 32)))
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"encrypted_value":%q,"key_id":%q%s}`, base64.StdEncoding.EncodeToString(sealed), id, more)
}

// TestRepoSecrets (card 381): a repository's secrets and the key they are sealed for, in
// both versions. The bodies and the statuses of a success are documented, as is who reads
// the key; that GitHub takes what it can't open is believed, with the refusals:
// https://docs.github.com/en/rest/actions/secrets
func TestRepoSecrets(t *testing.T) { //nolint:gocognit,funlen // one repository's secrets, from none to none, in two versions
	t.Parallel()
	const reader, noGrant = "Must have admin rights to Repository.", "Resource not accessible by integration"
	const path, keyPath = "/repos/acme/api/actions/secrets", "/repos/acme/api/actions/secrets/public-key"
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
			// The key: for whoever reads the repository, the same each time, and each
			// repository's and the organisation's its own.
			send(http.MethodGet, "", keyPath, "", http.StatusUnauthorized, "Requires authentication")
			send(http.MethodGet, "token:erin-token", "/repos/acme/vault/actions/secrets/public-key", "", http.StatusNotFound, "Not Found")
			send(http.MethodGet, "token:alice-public", "/repos/acme/vault/actions/secrets/public-key", "", http.StatusNotFound, "Not Found")
			send(http.MethodGet, "token:watcher-token", keyPath, "", http.StatusForbidden, noGrant)
			keys := map[string]bool{}
			for _, c := range [][2]string{
				{"token:erin-token", keyPath}, {"token:alice-token", keyPath}, {"token:keeper-token", keyPath},
				{"token:rita-token", "/repos/acme/vault/actions/secrets/public-key"}, {"token:alice-org", "/orgs/acme/actions/secrets/public-key"},
			} {
				keys[send(http.MethodGet, c[0], c[1], "", http.StatusOK, "").Raw] = true
			}
			if len(keys) != 3 {
				t.Errorf("%d keys of two repositories and an organisation, want 3: %v", len(keys), keys)
			}

			hunter := secretBody(t, f, "token:alice-token", keyPath, "hunter2", "")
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
				send(http.MethodPut, c.viewer, path+"/DEPLOY_KEY", hunter, c.status, c.message)
				send(http.MethodGet, c.viewer, path, "", c.status, c.message)
			}
			send(http.MethodPut, "token:alice-token", path+"/1ST", hunter, http.StatusUnprocessableEntity, "")
			send(http.MethodPut, "token:alice-token", path+"/GITHUB_KEY", hunter, http.StatusUnprocessableEntity, "Secret names must not start with GITHUB_.")
			send(http.MethodPut, "token:alice-token", path+"/A", `{"encrypted_value":"c2VjcmV0","key_id":"1"}`, http.StatusUnprocessableEntity, "key_id is not the ID of the public key")
			send(http.MethodPut, "token:alice-token", path+"/A", strings.Replace(hunter, `"encrypted_value":"`, `"encrypted_value":"*`, 1), http.StatusUnprocessableEntity, "")
			send(http.MethodPut, "token:alice-token", path+"/A", secretBody(t, f, "token:alice-token", keyPath, "", ""), http.StatusNotImplemented, "")
			// Sealed for the organisation's key, with the repository's ID: taken, and nobody reads it.
			foreign := secretBody(t, f, "token:alice-org", "/orgs/acme/actions/secrets/public-key", "elsewhere", "")
			box, _, _ := strings.Cut(foreign, `"key_id"`)
			_, id, _ := strings.Cut(hunter, `"key_id"`)
			foreign = box + `"key_id"` + id

			twintest.WantAppended(t, f.tw, func() {
				if r := send(http.MethodPut, "token:alice-token", path+"/deploy_key", hunter, http.StatusCreated, ""); strings.TrimSpace(r.Raw) != "{}" {
					t.Errorf("a new secret is answered %s, want {}", r.Raw)
				}
			}, twintest.Want{Actor: "alice", Payload: orgdomain.ActionsSecretSet{Repo: "acme/api", Name: "deploy_key", Value: "hunter2"}})
			first := send(http.MethodGet, "token:alice-token", path+"/Deploy_Key", "", http.StatusOK, "").object(t)
			if first["name"] != "DEPLOY_KEY" || first["created_at"] != first["updated_at"] || len(first) != 3 {
				t.Errorf("the secret: %v", first)
			}
			twintest.WantAppended(t, f.tw, func() {
				if r := send(http.MethodPut, "token:keeper-token", path+"/DEPLOY_KEY", foreign, http.StatusNoContent, ""); r.Raw != "" {
					t.Errorf("a secret that was there is answered %q", r.Raw)
				}
			}, twintest.Want{Actor: "keeper[bot]", Payload: orgdomain.ActionsSecretSet{Repo: "acme/api", Name: "DEPLOY_KEY", Sealed: true}})
			second := send(http.MethodGet, "token:keeper-token", path+"/DEPLOY_KEY", "", http.StatusOK, "").object(t)
			if second["created_at"] != first["created_at"] || second["updated_at"] == first["updated_at"] {
				t.Errorf("the secret set again: %v, was %v", second, first)
			}
			send(http.MethodPut, "token:alice-token", path+"/npm_token", secretBody(t, f, "token:alice-token", keyPath, "npm_1", ""), http.StatusCreated, "")
			list := send(http.MethodGet, "token:alice-token", path, "", http.StatusOK, "")
			if got := strings.Join(namesIn(t, list, "secrets"), " "); got != "DEPLOY_KEY NPM_TOKEN" || list.object(t)["total_count"] != float64(2) {
				t.Errorf("the secrets: %s", list.Raw)
			}
			if strings.Contains(list.Raw, "npm_1") || strings.Contains(list.Raw, "value") {
				t.Errorf("a list of secrets has a value: %s", list.Raw)
			}
			send(http.MethodGet, "token:alice-token", path+"/NONE", "", http.StatusNotFound, "Not Found")
			send(http.MethodDelete, "token:alice-token", path+"/NONE", "", http.StatusNotFound, "Not Found")
			send(http.MethodDelete, "token:keeper-token", path+"/npm_token", "", http.StatusNoContent, "")
			send(http.MethodDelete, "token:alice-token", path+"/npm_token", "", http.StatusNotFound, "Not Found")
			send(http.MethodGet, "token:rita-token", "/repos/acme/vault/actions/secrets", "", http.StatusForbidden, reader)
		})
	}
}

// TestOrgSecrets (card 381): an organisation's, with their visibility and selected
// repositories, and those that a repository may read. As TestRepoSecrets; the 409s are the
// description's, but for listing the repositories of one that isn't "selected", which is
// believed.
func TestOrgSecrets(t *testing.T) { //nolint:funlen,gocognit // one organisation's secrets, from none to none, in two versions
	t.Parallel()
	const path, keyPath, notSelected = "/orgs/acme/actions/secrets", "/orgs/acme/actions/secrets/public-key", "Visibility is not set to selected"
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
			names := func(path, list string) string {
				t.Helper()
				return strings.Join(namesIn(t, send(http.MethodGet, "token:alice-org", path, "", http.StatusOK, ""), list), " ")
			}
			sealed := func(value, more string) string {
				t.Helper()
				return secretBody(t, f, "token:alice-org", keyPath, value, more)
			}
			for _, viewer := range []string{"token:erin-token", "token:alice-token"} { // no member, and an owner without admin:org
				send(http.MethodGet, viewer, keyPath, "", http.StatusNotFound, "Not Found")
				send(http.MethodGet, viewer, path, "", http.StatusNotFound, "Not Found")
				send(http.MethodPut, viewer, path+"/A", sealed("a", `,"visibility":"all"`), http.StatusNotFound, "Not Found")
			}
			send(http.MethodGet, "", keyPath, "", http.StatusUnauthorized, "Requires authentication")
			send(http.MethodPut, "token:watcher-token", path+"/A", sealed("a", `,"visibility":"all"`), http.StatusForbidden, "Resource not accessible by integration")

			send(http.MethodPut, "token:alice-org", path+"/everywhere", sealed("1", `,"visibility":"all"`), http.StatusCreated, "")
			send(http.MethodPut, "token:keeper-token", path+"/INSIDE", sealed("2", `,"visibility":"private"`), http.StatusCreated, "")
			send(http.MethodPut, "token:alice-org", path+"/CHOSEN", sealed("3", fmt.Sprintf(`,"visibility":"selected","selected_repository_ids":[%.0f]`, api)), http.StatusCreated, "")
			send(http.MethodPut, "token:alice-org", path+"/B", sealed("3", fmt.Sprintf(`,"visibility":"all","selected_repository_ids":[%.0f]`, api)), http.StatusNotImplemented, "")
			send(http.MethodPut, "token:alice-org", path+"/B", sealed("3", fmt.Sprintf(`,"visibility":"selected","selected_repository_ids":[%.0f]`, other)), http.StatusNotImplemented, "")
			if got := names(path, "secrets"); got != "CHOSEN EVERYWHERE INSIDE" {
				t.Errorf("the organisation's secrets: %s", got)
			}
			chosen := send(http.MethodGet, "token:alice-org", path+"/chosen", "", http.StatusOK, "").object(t)
			if chosen["visibility"] != "selected" || !strings.HasSuffix(fmt.Sprint(chosen["selected_repositories_url"]), "/orgs/acme/actions/secrets/CHOSEN/repositories") || len(chosen) != 5 {
				t.Errorf("a secret of selected repositories: %v", chosen)
			}
			if all := send(http.MethodGet, "token:keeper-token", path+"/EVERYWHERE", "", http.StatusOK, "").object(t); all["visibility"] != "all" || len(all) != 4 {
				t.Errorf("a secret of all repositories: %v", all)
			}

			repos := path + "/CHOSEN/repositories"
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, vault), "", http.StatusNoContent, "")
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, vault), "", http.StatusNoContent, "")
			if got := names(repos, "repositories"); got != "api vault" {
				t.Errorf("selected: %s", got)
			}
			send(http.MethodDelete, "token:keeper-token", fmt.Sprintf("%s/%.0f", repos, api), "", http.StatusNoContent, "")
			send(http.MethodDelete, "token:keeper-token", fmt.Sprintf("%s/%.0f", repos, api), "", http.StatusNoContent, "")
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/%.0f", repos, other), "", http.StatusNotFound, "Not Found")
			// A new value keeps the repositories that the request doesn't name.
			send(http.MethodPut, "token:alice-org", path+"/CHOSEN", sealed("three", `,"visibility":"selected"`), http.StatusNoContent, "")
			if got := names(repos, "repositories"); got != "vault" {
				t.Errorf("selected: %s", got)
			}
			send(http.MethodPut, "token:alice-org", repos, fmt.Sprintf(`{"selected_repository_ids":[%.0f,%.0f]}`, vault, api), http.StatusNoContent, "")
			if got := names(repos, "repositories"); got != "api vault" {
				t.Errorf("selected: %s", got)
			}
			send(http.MethodGet, "token:alice-org", path+"/INSIDE/repositories", "", http.StatusConflict, notSelected)
			send(http.MethodPut, "token:alice-org", path+"/INSIDE/repositories", `{"selected_repository_ids":[]}`, http.StatusConflict, notSelected)
			send(http.MethodPut, "token:alice-org", fmt.Sprintf("%s/INSIDE/repositories/%.0f", path, api), "", http.StatusConflict, notSelected)
			send(http.MethodDelete, "token:alice-org", fmt.Sprintf("%s/INSIDE/repositories/%.0f", path, api), "", http.StatusConflict, notSelected)

			shared := func(repo string) string {
				t.Helper()
				return names("/repos/acme/"+repo+"/actions/organization-secrets", "secrets")
			}
			if public, private := shared("api"), shared("vault"); public != "CHOSEN EVERYWHERE" || private != "CHOSEN EVERYWHERE INSIDE" {
				t.Errorf("shared with the public repository %q, with the private one %q", public, private)
			}
			f.append(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "free", Space: 1, PrivateRepos: 1, Seats: 5}))
			if public, private := shared("api"), shared("vault"); public != "CHOSEN EVERYWHERE" || private != "" {
				t.Errorf("on the Free plan: shared with the public repository %q, with the private one %q", public, private)
			}
			// Another visibility forgets the selected repositories.
			send(http.MethodPut, "token:alice-org", path+"/CHOSEN", sealed("3", `,"visibility":"all"`), http.StatusNoContent, "")
			send(http.MethodPut, "token:alice-org", path+"/CHOSEN", sealed("3", `,"visibility":"selected"`), http.StatusNoContent, "")
			if got := names(repos, "repositories"); got != "" {
				t.Errorf("selected after two changes of visibility: %s", got)
			}
			send(http.MethodDelete, "token:alice-org", path+"/chosen", "", http.StatusNoContent, "")
			send(http.MethodDelete, "token:alice-org", path+"/chosen", "", http.StatusNotFound, "Not Found")
			if got := names(path, "secrets"); got != "EVERYWHERE INSIDE" {
				t.Errorf("the organisation's secrets at the end: %s", got)
			}
		})
	}
}
