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
	orgHooksPath = "/orgs/" + world.Org + "/hooks"
	// hookOwner is the owner with a token that has the scope, which the base
	// world's hasn't.
	hookOwner = "token:org-hooks"
)

// hookScope issues it.
func hookScope() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", orgdomain.TokenIssued{Token: "org-hooks", Login: "owen", Scopes: []string{"admin:org_hook"}})}
}

// TestOrgWebhooks: an organisation's own webhook made, read, changed and deleted by
// an owner, in both versions, each write its own event. Believed, from GitHub's
// description of the operations.
func TestOrgWebhooks(t *testing.T) {
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) { orgWebhookLife(t, version) })
	}
}

func orgWebhookLife(t *testing.T, version string) { //nolint:funlen // one life, step by step
	t.Helper()
	f := newBase(t)
	f.append(hookScope()...)
	var r reply
	send := func(method, path, body string, status int, want eventlog.Payload) {
		t.Helper()
		twintest.WantAppended(t, f.tw, func() {
			r = f.send(method, hookOwner, path, body, "X-GitHub-Api-Version", version)
		}, twintest.Want{Actor: world.Owner, Payload: want})
		wantStatus(t, r, status, "")
	}
	reads := func(path string) reply {
		t.Helper()
		r := f.get(hookOwner, path, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		return r
	}
	// Documented defaults: push, active; and of the configuration, form and checked
	// certificates.
	set := orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookForm}
	send(http.MethodPost, orgHooksPath, `{"name":"web","config":{"url":"http://localhost:8182/hook"}}`, http.StatusCreated,
		orgdomain.OrgWebhookCreated{Org: world.Org, Webhook: set, Events: []string{"push"}})
	made := r.object(t)
	id := int64(made["id"].(float64)) //nolint:forcetypeassert // a panic is the failure
	one := fmt.Sprintf("%s/%d", orgHooksPath, id)
	url := "http://twin.test" + one
	config := map[string]any{"url": set.URL, "content_type": "form", "insecure_ssl": "0"}
	want := map[string]any{
		"type": "Organization", "id": float64(id), "name": "web", "active": true, "events": []any{"push"}, "config": config,
		"created_at": made["created_at"], "updated_at": made["created_at"],
		"url": url, "ping_url": url + "/pings", "deliveries_url": url + "/deliveries",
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
		if is := reads(one + "/config").object(t); !reflect.DeepEqual(is, config) {
			t.Errorf("%s, its configuration: %v\nwant %v", step, is, config)
		}
	}
	check("made", made)
	if got := r.Header.Get("Location"); got != url {
		t.Errorf("Location %q, want %q", got, url)
	}

	// The config endpoint changes what it is given.
	set.Secret, set.Active, config["secret"] = "s3cret", new(true), "********"
	send(http.MethodPatch, one+"/config", `{"secret":"s3cret"}`, http.StatusOK, orgdomain.OrgWebhookEdited{Org: world.Org, ID: id, Webhook: set, Events: []string{"push"}})
	if got := r.object(t); !reflect.DeepEqual(got, config) {
		t.Errorf("configured: %v, want %v", got, config)
	}
	// Without a config the webhook keeps it, its secret too.
	want["events"], want["active"], set.Active = []any{"status"}, false, new(false)
	send(http.MethodPatch, one, `{"events":["status"],"active":false}`, http.StatusOK, orgdomain.OrgWebhookEdited{Org: world.Org, ID: id, Webhook: set, Events: []string{"status"}})
	check("resubscribed", r.object(t))
	// A config without the secret takes it away (documented).
	delete(config, "secret")
	set.Secret, want["events"] = "", []any{"*"}
	send(http.MethodPatch, one, `{"name":"web","config":{"url":"http://localhost:8182/hook"},"events":["*"]}`, http.StatusOK, orgdomain.OrgWebhookEdited{Org: world.Org, ID: id, Webhook: set, Events: []string{"*"}})
	check("reconfigured", r.object(t))

	send(http.MethodPost, orgHooksPath, `{"name":"web","active":false,"config":{"url":"http://localhost:8183/","content_type":"json","insecure_ssl":1}}`, http.StatusCreated,
		orgdomain.OrgWebhookCreated{Org: world.Org, Events: []string{"push"},
			Webhook: orgdomain.Webhook{URL: "http://localhost:8183/", ContentType: orgdomain.HookJSON, InsecureSSL: true, Active: new(false)}})
	page := reads(orgHooksPath + "?per_page=1")
	if got := page.list(t); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("the first page: %v", got)
	}
	if link := page.Header.Get("Link"); !strings.Contains(link, "/organizations/") || !strings.Contains(link, `/hooks?per_page=1&page=2>; rel="next"`) {
		t.Errorf("Link %q", link)
	}
	send(http.MethodDelete, one, "", http.StatusNoContent, orgdomain.OrgWebhookDeleted{Org: world.Org, ID: id})
	wantStatus(t, f.get(hookOwner, one), http.StatusNotFound, "Not Found")
	if got := reads(orgHooksPath).list(t); len(got) != 1 {
		t.Errorf("listed: %v", got)
	}
}

// TestOrgWebhookAccess: who may, by role, scope and App permission (believed,
// docs/webhooks.md W130), for each operation.
func TestOrgWebhookAccess(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.TokenIssued{Token: "org-hooks", Login: "owen", Scopes: []string{"admin:org_hook"}}),
		eventlog.By("owen", orgdomain.TokenIssued{Token: "org-admin", Login: "owen", Scopes: []string{"admin:org", "repo"}}),
		eventlog.By("alice", orgdomain.TokenIssued{Token: "member", Login: "alice", Scopes: []string{"admin:org_hook"}}),
		eventlog.By("erin", orgdomain.TokenIssued{Token: "outsider", Login: "erin", Scopes: []string{"admin:org_hook"}}),
		eventlog.By("owen", orgdomain.OrgWebhookCreated{Org: "acme", Webhook: orgdomain.Webhook{URL: "http://localhost:8182/kept", ContentType: orgdomain.HookJSON}, Events: []string{"push"}}))
	for app, permissions := range map[string]string{
		"reader": `{"metadata":"read","organization_hooks":"read"}`,
		"writer": `{"metadata":"read","organization_hooks":"write"}`,
		"other":  `{"metadata":"read","repository_hooks":"write"}`,
	} {
		f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "hooks-" + app, Name: "Hooks " + app, Owner: "acme", Permissions: twintest.JSON[map[string]string](t, permissions)}),
			eventlog.By("owen", orgdomain.AppInstalled{App: "hooks-" + app, Org: "acme", Selection: orgdomain.SelectionAll, Permissions: twintest.JSON[map[string]string](t, permissions)}),
			eventlog.By("twin", orgdomain.TokenIssued{Token: "app-" + app, Login: "hooks-" + app + "[bot]"}))
	}
	one := fmt.Sprintf("%s/%.0f", orgHooksPath, f.get(hookOwner, orgHooksPath).list(t)[0]["id"])
	for i, c := range []struct {
		viewer            string
		read, write, ping int
	}{
		{hookOwner, 200, 201, 204},
		{world.Owner, 404, 404, 404}, // admin:org isn't admin:org_hook
		{"token:org-admin", 404, 404, 404},
		{"token:member", 404, 404, 404},
		{"token:outsider", 404, 404, 404},
		{anon, 404, 401, 401},
		{"token:app-reader", 200, 403, 403},
		{"token:app-writer", 200, 201, 204},
		{"token:app-other", 403, 403, 403},
	} {
		for _, path := range []string{orgHooksPath, one, one + "/config"} {
			if r := f.get(c.viewer, path); r.Status != c.read {
				t.Errorf("%s reads %s: %d %s, want %d", c.viewer, path, r.Status, r.Raw, c.read)
			}
		}
		body := fmt.Sprintf(`{"name":"web","config":{"url":"http://localhost:8182/%d"}}`, i)
		if r := f.send(http.MethodPost, c.viewer, orgHooksPath, body); r.Status != c.write {
			t.Errorf("%s creates: %d %s, want %d", c.viewer, r.Status, r.Raw, c.write)
		}
		if r := f.send(http.MethodPost, c.viewer, one+"/pings", ""); r.Status != c.ping {
			t.Errorf("%s pings: %d %s, want %d", c.viewer, r.Status, r.Raw, c.ping)
		}
		if c.write >= http.StatusBadRequest {
			for method, path := range map[string]string{http.MethodDelete: one, http.MethodPatch: one + "/config"} {
				if r := f.send(method, c.viewer, path, `{"secret":"x"}`); r.Status != c.write {
					t.Errorf("%s: %s %s: %d %s, want %d", c.viewer, method, path, r.Status, r.Raw, c.write)
				}
			}
		}
	}
	// A repository's webhook isn't found among the organisation's.
	r := f.send(http.MethodPost, world.Owner, repoHooksPath, minimalHook)
	wantStatus(t, r, http.StatusCreated, "")
	wantStatus(t, f.get(hookOwner, fmt.Sprintf("%s/%.0f", orgHooksPath, r.object(t)["id"])), http.StatusNotFound, "Not Found")
}

// TestOrgWebhookRefusedByName: what GitHub documents no answer to is a 501 that
// says so, and records nothing.
func TestOrgWebhookRefusedByName(t *testing.T) {
	f := newBase(t)
	f.append(hookScope()...)
	r := f.send(http.MethodPost, hookOwner, orgHooksPath, `{"name":"web","active":false,"config":{"url":"http://localhost:8182/hook","content_type":"json"}}`)
	wantStatus(t, r, http.StatusCreated, "")
	one := fmt.Sprintf("%s/%.0f", orgHooksPath, r.object(t)["id"])
	hook := func(more, config string) string {
		return `{"name":"web"` + more + `,"config":{"url":"http://localhost:8184/"` + config + `}}`
	}
	for _, c := range []struct{ name, method, path, body, says string }{
		{"another name", http.MethodPost, orgHooksPath, `{"name":"irc","config":{"url":"http://localhost:8184/"}}`, "W92"},
		{"a username", http.MethodPost, orgHooksPath, hook("", `,"username":"kdaigle"`), "W131"},
		{"a password", http.MethodPost, orgHooksPath, hook("", `,"password":"password"`), "W131"},
		{"an empty secret", http.MethodPost, orgHooksPath, hook("", `,"secret":""`), "W92"},
		{"no events", http.MethodPost, orgHooksPath, hook(`,"events":[]`, ""), "W92"},
		{"an event the twin doesn't send", http.MethodPost, orgHooksPath, hook(`,"events":["workflow_dispatch"]`, ""), `\"workflow_dispatch\"`},
		{"the same again", http.MethodPost, orgHooksPath, `{"name":"web","config":{"url":"http://localhost:8182/hook","content_type":"json"}}`, "W132"},
		{"nothing to change", http.MethodPatch, one, `{}`, "W93"},
		{"no change", http.MethodPatch, one, "", "W93"},
		{"renamed", http.MethodPatch, one, `{"name":"irc","active":true}`, "W92"},
		{"nothing to configure", http.MethodPatch, one + "/config", `{}`, "W93"},
		{"a config without its content type", http.MethodPatch, one, `{"config":{"url":"http://localhost:8184/"}}`, "W93"},
		{"an inactive webhook pinged", http.MethodPost, one + "/pings", "", "W95"},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, hookOwner, c.path, c.body) })
		if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, c.says) {
			t.Errorf("%s: %d %s, want a 501 with %q", c.name, r.Status, r.Raw, c.says)
		}
	}
	// The description requires these, so they get GitHub's own answer to a body
	// without what is required, as every operation's does.
	for _, c := range []struct{ method, path, body, missing string }{
		{http.MethodPost, orgHooksPath, `{"config":{"url":"http://localhost:8184/"}}`, "name"},
		{http.MethodPost, orgHooksPath, `{"name":"web"}`, "config"},
		{http.MethodPost, orgHooksPath, `{"name":"web","config":{}}`, "url"},
		{http.MethodPatch, one, `{"config":{"secret":"x"}}`, "url"},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, hookOwner, c.path, c.body) })
		if r.Status != http.StatusUnprocessableEntity || !strings.Contains(r.Raw, `\"`+c.missing+`\" wasn't supplied`) {
			t.Errorf("%s without %s: %d %s", c.method, c.missing, r.Status, r.Raw)
		}
	}
}
