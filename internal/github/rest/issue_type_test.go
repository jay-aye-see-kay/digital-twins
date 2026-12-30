package rest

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

// issueTypes is a list of issue types' objects.
func issueTypes(t *testing.T, r reply) []map[string]any {
	t.Helper()
	if r.Status != http.StatusOK {
		t.Fatalf("issue types: %d %s", r.Status, r.Raw)
	}
	raw, ok := r.json(t).([]any)
	if !ok {
		t.Fatalf("issue types: %s is not a list", r.Raw)
	}
	out := make([]map[string]any, len(raw))
	for i, x := range raw {
		out[i], _ = x.(map[string]any)
	}
	return out
}

func issueTypeNames(t *testing.T, r reply) string {
	t.Helper()
	types := issueTypes(t, r)
	names := make([]string, 0, len(types))
	for _, it := range types {
		names = append(names, str(t, it, "name"))
	}
	return strings.Join(names, ",")
}

// TestIssueTypesREST: an organisation's defaults to its members, an owner's
// create, update and delete as single events, and a repository's enabled
// types (card 090).
func TestIssueTypesREST(t *testing.T) {
	f := newBase(t)
	list := issueTypes(t, f.get(world.Alice, "/orgs/acme/issue-types"))
	if len(list) != 3 || str(t, list[0], "name") != "Task" || str(t, list[1], "color") != "red" || list[2]["is_enabled"] != true {
		t.Fatalf("acme's defaults: %v", list)
	}
	for _, key := range []string{"id", "node_id", "name", "description", "color", "created_at", "updated_at", "is_enabled"} {
		if _, ok := list[0][key]; !ok {
			t.Errorf("a type has no %s: %v", key, list[0])
		}
	}
	if !strings.HasPrefix(str(t, list[0], "node_id"), "IT_") {
		t.Errorf("node_id %v", list[0]["node_id"])
	}
	wantStatus(t, f.get(world.Dave, "/orgs/acme/issue-types"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get("", "/orgs/acme/issue-types"), http.StatusUnauthorized, "Requires authentication")

	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/issue-types", `{"name":"Epic","is_enabled":true,"description":"Big","color":"purple"}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Description: "Big", Color: orgdomain.IssueTypePurple, Enabled: true}})
	if r.Status != http.StatusOK || str(t, r.object(t), "name") != "Epic" || str(t, r.object(t), "color") != "purple" {
		t.Fatalf("create: %d %s", r.Status, r.Raw)
	}
	id := num(t, r.object(t), "id")
	if got := issueTypeNames(t, f.get(world.Owner, "/orgs/acme/issue-types")); got != "Task,Bug,Feature,Epic" {
		t.Errorf("after the create: %s", got)
	}

	path := fmt.Sprintf("/orgs/acme/issue-types/%d", id)
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, path, `{"name":"Saga","is_enabled":false,"description":null}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.IssueTypeUpdated{Org: "acme", ID: int64(id), Name: new("Saga"), Description: new(""), Enabled: new(false)}})
	o := r.object(t)
	if r.Status != http.StatusOK || str(t, o, "name") != "Saga" || o["description"] != nil || o["is_enabled"] != false || str(t, o, "color") != "purple" {
		t.Fatalf("update: %d %s", r.Status, r.Raw)
	}
	// The repository lists only the enabled ones; a user's has none.
	if got := issueTypeNames(t, f.get(world.Dave, "/repos/acme/billing/issue-types")); got != "Task,Bug,Feature" {
		t.Errorf("acme/billing's types: %s", got)
	}
	if r := f.get(world.Frank, "/repos/frank/dotfiles/issue-types"); r.Status != http.StatusOK || r.Raw != "[]" {
		t.Errorf("a user's repository's types: %d %s", r.Status, r.Raw)
	}
	wantStatus(t, f.get(world.Erin, "/repos/acme/billing/issue-types"), http.StatusNotFound, "Not Found")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, path, "") },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.IssueTypeDeleted{Org: "acme", ID: int64(id)}})
	if r.Status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", r.Status, r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, path, "") })
	wantStatus(t, r, http.StatusNotFound, "Not Found")
}

// TestIssueTypeRefusalsREST: every refusal appends nothing.
func TestIssueTypeRefusalsREST(t *testing.T) {
	f := newBase(t)
	bug := issueTypes(t, f.get(world.Owner, "/orgs/acme/issue-types"))[1]
	bugPath := fmt.Sprintf("/orgs/acme/issue-types/%d", num(t, bug, "id"))
	cases := []struct {
		name, method, login, path, body string
		status                          int
		message                         string
	}{
		{"anonymous", http.MethodPost, "", "/orgs/acme/issue-types", `{"name":"x","is_enabled":true}`, http.StatusUnauthorized, "Requires authentication"},
		{"a member", http.MethodPost, world.Alice, "/orgs/acme/issue-types", `{"name":"x","is_enabled":true}`, http.StatusNotFound, "Not Found"},
		{"an outsider", http.MethodPut, world.Erin, bugPath, `{"name":"x","is_enabled":true}`, http.StatusNotFound, "Not Found"},
		{"no is_enabled", http.MethodPost, world.Owner, "/orgs/acme/issue-types", `{"name":""}`, http.StatusUnprocessableEntity, "Invalid request.\n\nInvalid input: object is missing required key: is_enabled."},
		{"a taken name", http.MethodPost, world.Owner, "/orgs/acme/issue-types", `{"name":"task","is_enabled":true}`, http.StatusNotImplemented, ""},
		{"no such type", http.MethodDelete, world.Owner, "/orgs/acme/issue-types/1", "", http.StatusNotFound, "Not Found"},
		{"a member deleting", http.MethodDelete, world.Alice, bugPath, "", http.StatusNotFound, "Not Found"},
		{"the App's bot, without issue_types", http.MethodDelete, world.AppBot, bugPath, "", http.StatusForbidden, "Resource not accessible by integration"},
	}
	for _, c := range cases {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.login, c.path, c.body) })
		if r.Status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.name, r.Status, c.status, r.Raw)
			continue
		}
		if c.message != "" {
			if got := str(t, r.object(t), "message"); got != c.message {
				t.Errorf("%s: message %q, want %q", c.name, got, c.message)
			}
		}
	}
	wantStatus(t, f.get(world.Alice, "/user/issue-types"), http.StatusForbidden, msgUserIssueTypes)
}

// TestIssueTypesToAnAppREST (card 090's review): an installation is never
// an organisation's member, so its list of the organisation's types is not
// implemented (GitHub's answer wasn't recorded), as GraphQL's, rather than
// a confident 404; without issue_types it is the integration 403.
func TestIssueTypesToAnAppREST(t *testing.T) {
	f := newBase(t)
	wantStatus(t, f.get(world.AppBot, "/orgs/acme/issue-types"), http.StatusForbidden, "Resource not accessible by integration")
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "typer", Name: "Typer", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "typer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"issue_types": "read", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "typer-token", Login: "typer[bot]"}))
	r := f.get("token:typer-token", "/orgs/acme/issue-types")
	if r.Status != http.StatusNotImplemented {
		t.Errorf("an App with issue_types:read: %d %s, want 501", r.Status, r.Raw)
	}
}
