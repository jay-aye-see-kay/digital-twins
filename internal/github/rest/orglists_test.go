package rest

import (
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

func TestOrgsList(t *testing.T) { // GET /organizations
	f := newBase(t)
	// Two more organisations, made by the harness, after acme.
	f.append(eventlog.By("twin", orgdomain.OrgCreated{Login: "beta"}),
		eventlog.By("twin", orgdomain.OrgCreated{Login: "gamma", Description: new("")}))
	// Anyone may list them, in ID order (captured: org-users 132 and 133).
	for _, v := range []string{anon, erin, owen, appBot} {
		if got := logins(t, f.get(v, "/organizations"), "login"); !slices.Equal(got, []string{"acme", "beta", "gamma"}) {
			t.Errorf("%q: %v", v, got)
		}
	}
	// It pages by since alone: next is since the page's last ID, first a
	// URI template (captured: org-users 600).
	first := f.get(anon, "/organizations?per_page=1")
	page := first.list(t)
	if len(page) != 1 || page[0]["login"] != "acme" {
		t.Fatalf("first page: %s", first.Raw)
	}
	id := jsonNumber(page[0]["id"])
	want := `<http://twin.test/organizations?per_page=1&since=` + id + `>; rel="next", <http://twin.test/organizations{?since}>; rel="first"`
	if got := first.Header.Get("Link"); got != want {
		t.Errorf("Link:\n got %s\nwant %s", got, want)
	}
	if got := logins(t, f.get(anon, "/organizations?since="+id), "login"); !slices.Equal(got, []string{"beta", "gamma"}) {
		t.Errorf("since %s: %v", id, got)
	}
	// The last page has only first; the item is organization-simple, with a
	// null description and an empty one kept apart.
	last := f.get(anon, "/organizations?since="+id)
	if got := last.Header.Get("Link"); got != `<http://twin.test/organizations{?since}>; rel="first"` {
		t.Errorf("last Link: %s", got)
	}
	items := last.list(t)
	if d, ok := items[0]["description"]; !ok || d != nil {
		t.Errorf("beta's description: %v", items[0])
	}
	if items[1]["description"] != "" {
		t.Errorf("gamma's description: %v", items[1])
	}
	if r := f.get(anon, "/organizations?since=acme"); r.Status != 501 {
		t.Errorf("since that isn't an ID: %d", r.Status)
	}
}

func TestOrgsListForUser(t *testing.T) { // GET /users/{username}/orgs
	f := newBase(t)
	// Public memberships only, to everyone, the user included (captured:
	// org-users; the docs say "regardless of authentication"). Alice's is
	// public, Bob's concealed.
	for _, v := range []string{anon, alice, "bob", erin, owen} {
		if got := logins(t, f.get(v, "/users/alice/orgs"), "login"); !slices.Equal(got, []string{"acme"}) {
			t.Errorf("alice's, as %q: %v", v, got)
		}
		if got := f.get(v, "/users/bob/orgs"); got.Status != 200 || got.Raw != "[]" {
			t.Errorf("bob's, as %q: %d %s", v, got.Status, got.Raw)
		}
	}
	if got := f.get(anon, "/users/nosuchuser/orgs"); got.Status != 404 {
		t.Errorf("unknown user: %d", got.Status)
	}
	// Concealing it takes it off.
	f.append(eventlog.By("alice", orgdomain.MembershipConcealed{Org: "acme", Member: "alice"}))
	if got := f.get(anon, "/users/alice/orgs"); got.Raw != "[]" {
		t.Errorf("after concealing: %s", got.Raw)
	}
}

func TestFailedInvitations(t *testing.T) { // GET /orgs/{org}/failed_invitations
	f := readBase(t)
	// The owner's (captured: org-users, a 403 for members and a pending
	// invitee); nothing makes an invitation fail, so it is empty.
	statuses(t, f, "/orgs/acme/failed_invitations", map[string]int{owen: 200, alice: 403, carol: 403, erin: 403, anon: 401})
	if got := f.get(owen, "/orgs/acme/failed_invitations"); got.Raw != "[]" {
		t.Errorf("owner: %s", got.Raw)
	}
	if msg, _, _ := errorOf(t, f.get(alice, "/orgs/acme/failed_invitations")); msg != "You must be an admin to view organization failed invitations." {
		t.Errorf("403: %q", msg)
	}
}

func TestOrgRoles(t *testing.T) { // GET /orgs/{org}/organization-roles[/{role_id}]
	f := readBase(t)
	// The owner's; 404 to anyone else (captured: org-users).
	statuses(t, f, "/orgs/acme/organization-roles", map[string]int{owen: 200, alice: 404, carol: 404, erin: 404})
	statuses(t, f, "/orgs/acme/organization-roles/8136", map[string]int{owen: 200, alice: 404, erin: 404})
	body := f.get(owen, "/orgs/acme/organization-roles").object(t)
	roles, _ := body["roles"].([]any)
	if jsonNumber(body["total_count"]) != "10" || len(roles) != 10 {
		t.Fatalf("roles: %v", body)
	}
	// Each role is the list's item, by ID; an ID that isn't one is a 404.
	for _, r := range roles {
		role, _ := r.(map[string]any)
		one := f.get(owen, "/orgs/acme/organization-roles/"+jsonNumber(role["id"])).object(t)
		if one["name"] != role["name"] || one["source"] != "Predefined" || one["organization"] != nil {
			t.Errorf("role %v: %v", role["id"], one)
		}
	}
	if got := f.get(owen, "/orgs/acme/organization-roles/1"); got.Status != 404 {
		t.Errorf("role 1: %d", got.Status)
	}
}
