package rest

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	repoHooksPath = "/repos/" + world.RepoAPI + "/hooks"
	minimalHook   = `{"config":{"url":"http://localhost:8182/hook"}}`
)

// TestRepoWebhooks: a repository's own webhook made, read, changed and deleted by
// someone who administers it, in both versions, each write its own event.
// Believed, from GitHub's description of the operations.
func TestRepoWebhooks(t *testing.T) {
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) { repoWebhookLife(t, version) })
	}
}

func repoWebhookLife(t *testing.T, version string) { //nolint:funlen // one life, step by step
	t.Helper()
	f := newBase(t)
	var r reply
	send := func(method, path, body string, want eventlog.Payload) {
		t.Helper()
		twintest.WantAppended(t, f.tw, func() {
			r = f.send(method, world.Owner, path, body, "X-GitHub-Api-Version", version)
		}, twintest.Want{Actor: world.Owner, Payload: want})
	}
	set := orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookForm}
	// Documented defaults: form, checked certificates, push, active.
	send(http.MethodPost, repoHooksPath, minimalHook, orgdomain.RepoWebhookCreated{Repo: world.RepoAPI, Webhook: set, Events: []string{"push"}})
	wantStatus(t, r, http.StatusCreated, "")
	made := r.object(t)
	id := int64(made["id"].(float64)) //nolint:forcetypeassert // a panic is the failure
	one := fmt.Sprintf("%s/%d", repoHooksPath, id)
	url := "http://twin.test" + one
	want := map[string]any{
		"type": "Repository", "id": float64(id), "name": "web", "active": true, "events": []any{"push"},
		"config":     map[string]any{"url": set.URL, "content_type": "form", "insecure_ssl": "0"},
		"created_at": made["created_at"], "updated_at": made["created_at"],
		"url": url, "test_url": url + "/test", "ping_url": url + "/pings", "deliveries_url": url + "/deliveries",
	}
	reads := func(path string) reply {
		t.Helper()
		r := f.get(world.Owner, path, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		return r
	}
	check := func(step string, got map[string]any) {
		t.Helper()
		want["updated_at"] = got["updated_at"]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v\nwant %v", step, got, want)
		}
		if one := reads(one).object(t); !reflect.DeepEqual(one, want) {
			t.Errorf("%s, read back: %v\nwant %v", step, one, want)
		}
		if config := reads(one + "/config").object(t); !reflect.DeepEqual(config, want["config"]) {
			t.Errorf("%s, its configuration: %v\nwant %v", step, config, want["config"])
		}
	}
	check("made", made)
	if got := r.Header.Get("Location"); got != url {
		t.Errorf("Location %q, want %q", got, url)
	}

	// The config endpoint changes what it is given.
	config := want["config"].(map[string]any) //nolint:forcetypeassert // set above
	edited := func(events ...string) orgdomain.RepoWebhookEdited {
		return orgdomain.RepoWebhookEdited{Repo: world.RepoAPI, ID: id, Webhook: set, Events: events}
	}
	set.Secret, set.Active, config["secret"] = "s3cret", new(true), "********"
	send(http.MethodPatch, one+"/config", `{"secret":"s3cret"}`, edited("push"))
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); !reflect.DeepEqual(got, want["config"]) {
		t.Errorf("configured: %v, want %v", got, want["config"])
	}

	send(http.MethodPost, one+"/tests", "", orgdomain.RepoWebhookTested{Repo: world.RepoAPI, ID: id})
	wantStatus(t, r, http.StatusNoContent, "")

	// Without a config the webhook keeps it, its secret too.
	want["events"], want["active"], set.Active = []any{"push", "status", "pull_request"}, false, new(false)
	send(http.MethodPatch, one, `{"add_events":["push","status","pull_request"],"active":false}`, edited("push", "status", "pull_request"))
	wantStatus(t, r, http.StatusOK, "")
	check("events added", r.object(t))
	want["events"] = []any{"status", "pull_request"}
	send(http.MethodPatch, one, `{"remove_events":["push"]}`, edited("status", "pull_request"))
	check("events removed", r.object(t))
	// Not subscribed to push, inactive or not, the answer is the same (documented).
	send(http.MethodPost, one+"/tests", "", orgdomain.RepoWebhookTested{Repo: world.RepoAPI, ID: id})
	wantStatus(t, r, http.StatusNoContent, "")

	// A config without the secret takes it away (documented).
	delete(config, "secret")
	set.Secret, want["events"] = "", []any{"*"}
	send(http.MethodPatch, one, `{"config":{"url":"http://localhost:8182/hook"},"events":["*"]}`, edited("*"))
	check("reconfigured", r.object(t))

	send(http.MethodPost, repoHooksPath, `{"name":"web","active":false,"events":["push"],"config":{"url":"http://localhost:8183/","content_type":"json","insecure_ssl":1}}`,
		orgdomain.RepoWebhookCreated{Repo: world.RepoAPI, Events: []string{"push"},
			Webhook: orgdomain.Webhook{URL: "http://localhost:8183/", ContentType: orgdomain.HookJSON, InsecureSSL: true, Active: new(false)}})
	second := r.object(t)
	page := reads(repoHooksPath + "?per_page=1")
	if got := page.list(t); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("the first page: %v", got)
	}
	if link := page.Header.Get("Link"); !strings.Contains(link, `/hooks?per_page=1&page=2>; rel="next"`) {
		t.Errorf("Link %q", link)
	}
	if got := reads(repoHooksPath).list(t); len(got) != 2 || !reflect.DeepEqual(got[1], second) {
		t.Errorf("listed: %v", got)
	}

	send(http.MethodDelete, one, "", orgdomain.RepoWebhookDeleted{Repo: world.RepoAPI, ID: id})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get(world.Owner, one), http.StatusNotFound, "Not Found")
}

// TestRepoWebhookAccess: who may, by role, scope and App permission; to test one is a
// write (believed,
// docs/webhooks.md W97).
func TestRepoWebhookAccess(t *testing.T) {
	f := newBase(t)
	f.append(`{"actor":"owen","type":"token_issued","payload":{"token":"reads","login":"owen","scopes":["read:repo_hook"]}}
{"actor":"owen","type":"token_issued","payload":{"token":"writes","login":"owen","scopes":["write:repo_hook"]}}
{"actor":"owen","type":"token_issued","payload":{"token":"neither","login":"owen","scopes":["read:org"]}}`)
	for _, app := range []string{"reader", "writer", "none"} {
		permissions := `{"metadata":"read"}`
		switch app {
		case "reader":
			permissions = `{"metadata":"read","repository_hooks":"read"}`
		case "writer":
			permissions = `{"metadata":"read","repository_hooks":"write"}`
		}
		f.append(fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":"hooks-%[1]s","name":"Hooks %[1]s","owner":"acme","permissions":%[2]s}}
{"actor":"owen","type":"app_installed","payload":{"app":"hooks-%[1]s","org":"acme","repository_selection":"all","permissions":%[2]s}}
{"actor":"twin","type":"token_issued","payload":{"token":"app-%[1]s","login":"hooks-%[1]s[bot]"}}`, app, permissions))
	}
	one := fmt.Sprintf("%s/%.0f/tests", repoHooksPath, f.send(http.MethodPost, world.Owner, repoHooksPath, minimalHook).object(t)["id"])
	for i, c := range []struct {
		viewer      string
		read, write int
	}{
		{world.Owner, 200, 201},
		{"token:reads", 200, 404},
		{"token:writes", 200, 201},
		{"token:neither", 404, 404},
		{world.Alice, 404, 404}, // write, not admin
		{anon, 404, 401},
		{"token:app-reader", 200, 403},
		{"token:app-writer", 200, 201},
		{"token:app-none", 403, 403},
	} {
		if r := f.get(c.viewer, repoHooksPath); r.Status != c.read {
			t.Errorf("%s lists: %d %s, want %d", c.viewer, r.Status, r.Raw, c.read)
		}
		body := fmt.Sprintf(`{"config":{"url":"http://localhost:8182/%d"}}`, i)
		if r := f.send(http.MethodPost, c.viewer, repoHooksPath, body); r.Status != c.write {
			t.Errorf("%s creates: %d %s, want %d", c.viewer, r.Status, r.Raw, c.write)
		}
		tests := c.write
		if tests == http.StatusCreated {
			tests = http.StatusNoContent
		}
		if r := f.send(http.MethodPost, c.viewer, one, ""); r.Status != tests {
			t.Errorf("%s tests: %d %s, want %d", c.viewer, r.Status, r.Raw, tests)
		}
	}
}

// TestRepoWebhookRefusedByName: what GitHub documents no answer to is a 501 that
// says so, and records nothing.
func TestRepoWebhookRefusedByName(t *testing.T) {
	f := newBase(t)
	r := f.send(http.MethodPost, world.Owner, repoHooksPath, `{"active":false,"config":{"url":"http://localhost:8182/hook","content_type":"json","insecure_ssl":"1"}}`)
	wantStatus(t, r, http.StatusCreated, "")
	one := fmt.Sprintf("%s/%.0f", repoHooksPath, r.object(t)["id"])
	config := func(more string) string { return `{"config":{"url":"http://localhost:8184/"` + more + `}}` }
	for _, c := range []struct{ name, method, path, body, says string }{
		{"no body", http.MethodPost, repoHooksPath, "", "without a URL (open question W92)"},
		{"no URL", http.MethodPost, repoHooksPath, `{"config":{"content_type":"json"}}`, "without a URL (open question W92)"},
		{"another name", http.MethodPost, repoHooksPath, `{"name":"irc","config":{"url":"http://localhost:8184/"}}`, "W92"},
		{"an empty secret", http.MethodPost, repoHooksPath, config(`,"secret":""`), "W92"},
		{"an insecure_ssl of neither", http.MethodPost, repoHooksPath, config(`,"insecure_ssl":"yes"`), "W92"},
		{"an unknown content type", http.MethodPost, repoHooksPath, config(`,"content_type":"xml"`), "json or form"},
		{"no events", http.MethodPost, repoHooksPath, `{"events":[],"config":{"url":"http://localhost:8184/"}}`, "no event (open question W92)"},
		{"an event the twin doesn't send", http.MethodPost, repoHooksPath, `{"events":["workflow_dispatch"],"config":{"url":"http://localhost:8184/"}}`, `\"workflow_dispatch\"`},
		{"the same again", http.MethodPost, repoHooksPath, `{"config":{"url":"http://localhost:8182/hook","content_type":"json","insecure_ssl":"1"}}`, "an event in common (open question W92)"},
		{"nothing to change", http.MethodPatch, one, `{}`, "W93"},
		{"nothing to configure", http.MethodPatch, one + "/config", `{}`, "W93"},
		{"a config without its URL", http.MethodPatch, one, `{"config":{"secret":"x"}}`, "W93"},
		{"a config without its content type", http.MethodPatch, one, config(`,"insecure_ssl":"1"`), "W93"},
		{"a config without its insecure_ssl", http.MethodPatch, one, config(`,"content_type":"json"`), "W93"},
		{"events and add_events", http.MethodPatch, one, `{"events":["push"],"add_events":["status"]}`, "W93"},
		{"an event added and removed", http.MethodPatch, one, `{"add_events":["status"],"remove_events":["status"]}`, "W93"},
		{"every event removed", http.MethodPatch, one, `{"remove_events":["push"]}`, "no event (open question W92)"},
		{"an inactive webhook pinged", http.MethodPost, one + "/pings", "", "W95"},
		{"an inactive webhook tested", http.MethodPost, one + "/tests", "", "W202"},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, world.Owner, c.path, c.body) })
		if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, c.says) {
			t.Errorf("%s: %d %s, want a 501 with %q", c.name, r.Status, r.Raw, c.says)
		}
	}
	f.append(`{"actor":"owen","type":"repo_archived","payload":{"repo":"` + world.RepoAPI + `"}}`)
	f.append(`{"actor":"owen","type":"repo_unarchived","payload":{"repo":"` + world.RepoAPI + `"}}`)
	r = f.send(http.MethodPatch, world.Owner, one, `{"active":true}`)
	wantStatus(t, r, http.StatusOK, "")
	f.append(`{"actor":"owen","type":"repo_archived","payload":{"repo":"` + world.RepoAPI + `"}}`)
	if r := f.send(http.MethodPost, world.Owner, one+"/tests", ""); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "W96") {
		t.Errorf("tested in an archived repository: %d %s", r.Status, r.Raw)
	}
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		if r := f.send(method, world.Owner, one, `{"active":true}`); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "W96") {
			t.Errorf("%s in an archived repository: %d %s", method, r.Status, r.Raw)
		}
	}
}
