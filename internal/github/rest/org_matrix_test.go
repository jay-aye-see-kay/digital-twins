package rest

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The REST rows of docs/domain.md's visibility matrix, against the base world
// as each kind of viewer: owen (owner), alice (member with a public
// membership, write on acme/api), dana (member with the base permission
// only), carol (pending invitee), dave (outside collaborator on acme/billing),
// erin (non-member), mia (maintain on acme/api), tom (triage on acme/ops),
// anonymous, and the App's bot. One test per row, named
// for it. Where the matrix cell is observed on real GitHub the test says so;
// the rest is believed, as the matrix labels it.

const (
	owen, alice, dana, carol, dave, erin = "owen", "alice", "dana", "carol", "dave", "erin"
	anon                                 = ""
	appBot                               = world.AppBot
	mia, tom                             = world.Mia, world.Tom
)

// statuses asks a path as each viewer and checks the status it gets.
func statuses(t *testing.T, f *fixture, path string, want map[string]int) {
	t.Helper()
	for viewer, status := range want {
		if got := f.get(viewer, path); got.Status != status {
			t.Errorf("%s as %q: status %d, want %d (body %s)", path, viewer, got.Status, status, trunc(got.Raw))
		}
	}
}

func trunc(s string) string {
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}

// logins lists a list body's logins (or full names, when asked).
func logins(t *testing.T, r reply, key string) []string {
	t.Helper()
	list := r.list(t)
	out := make([]string, len(list))
	for i, e := range list {
		out[i], _ = e[key].(string)
	}
	return out
}

func errorOf(t *testing.T, r reply) (message, docs, status string) {
	t.Helper()
	m := r.object(t)
	message, _ = m["message"].(string)
	docs, _ = m["documentation_url"].(string)
	status, _ = m["status"].(string)
	return message, docs, status
}

func TestOrgProfile(t *testing.T) { // GET /orgs/{org} (profile fields)
	f := readBase(t)
	statuses(t, f, "/orgs/acme", map[string]int{owen: 200, alice: 200, dave: 200, erin: 200, anon: 200, appBot: 200})
	for _, v := range []string{owen, alice, erin, anon} {
		o := f.get(v, "/orgs/acme").object(t)
		if o["login"] != "acme" || o["type"] != "Organization" || o["public_repos"] != 1.0 || o["archived_at"] != nil {
			t.Errorf("%q: profile %v", v, o)
		}
	}
}

func TestOrgFullDetailFieldsByViewer(t *testing.T) { // GET /orgs/{org}, full-detail fields
	f := readBase(t)
	owner := f.get(owen, "/orgs/acme").object(t)
	// An owner: the settings' values (observed 2026-11-29 for ghtwin-admin).
	if owner["default_repository_permission"] != "read" || owner["two_factor_requirement_enabled"] != true ||
		owner["members_can_create_repositories"] != false || owner["total_private_repos"] != 2.0 || owner["owned_private_repos"] != 2.0 {
		t.Errorf("owner: %v", owner)
	}
	// Six members and carol's pending invitation fill seven seats (captured:
	// a pending invitation fills a seat).
	wantPlan := map[string]any{"name": "free", "space": 976562499.0, "private_repos": 10000.0, "filled_seats": 7.0, "seats": 0.0}
	if !reflect.DeepEqual(owner["plan"], wantPlan) {
		t.Errorf("plan = %v, want %v", owner["plan"], wantPlan)
	}
	// A member: the plan, the counts and the members_can_* flags, with the two
	// owner-only settings null (observed 2026-11-29 for ghtwin-alpha).
	for _, v := range []string{alice, dana} {
		m := f.get(v, "/orgs/acme").object(t)
		if m["default_repository_permission"] != nil || m["two_factor_requirement_enabled"] != nil ||
			!reflect.DeepEqual(m["plan"], wantPlan) || m["total_private_repos"] != 2.0 ||
			m["members_can_create_repositories"] != false {
			t.Errorf("%s: %v", v, m)
		}
	}
	// A non-member, a pending invitee, an outside collaborator, an
	// anonymous caller and (believed) an App: none of them (observed for a
	// non-member and an anonymous caller).
	for _, v := range []string{erin, carol, dave, anon, appBot} {
		m := f.get(v, "/orgs/acme").object(t)
		for _, k := range []string{"plan", "default_repository_permission", "two_factor_requirement_enabled", "total_private_repos", "members_can_create_repositories"} {
			if _, ok := m[k]; ok {
				t.Errorf("%q sees %s", v, k)
			}
		}
	}
}

func TestUnknownOrgIsNotFound(t *testing.T) { // GET /orgs/{org}, unknown org
	f := readBase(t)
	statuses(t, f, "/orgs/nosuchorg", map[string]int{owen: 404, alice: 404, dave: 404, erin: 404, anon: 404, appBot: 404})
	msg, docs, status := errorOf(t, f.get(erin, "/orgs/nosuchorg"))
	if msg != "Not Found" || docs != "https://docs.github.com/rest/orgs/orgs#get-an-organization" || status != "404" {
		t.Errorf("body: %q %q %q", msg, docs, status)
	}
	// A user's login is no organisation (observed: /orgs/ghtwin-alpha is a 404).
	if got := f.get(owen, "/orgs/alice"); got.Status != 404 {
		t.Errorf("a user as an organisation: %d", got.Status)
	}
}

func TestMembersList(t *testing.T) { // GET /orgs/{org}/members
	f := newBase(t)
	all := []string{"owen", "alice", "bob", "dana", "mia", "tom"}
	public := []string{"alice"}
	for viewer, want := range map[string][]string{
		owen: all, alice: all, dana: all, appBot: all, // the App has the members permission (believed)
		dave: public, erin: public, carol: public, anon: public, // observed: a non-member and an anonymous caller see only the public members
	} {
		r := f.get(viewer, "/orgs/acme/members")
		if r.Status != 200 || !slices.Equal(logins(t, r, "login"), want) {
			t.Errorf("%q: %d %v, want %v", viewer, r.Status, logins(t, r, "login"), want)
		}
	}
	// role filters; anything else is all (observed for "bogus").
	for q, want := range map[string][]string{
		"?role=admin": {"owen"}, "?role=member": {"alice", "bob", "dana", "mia", "tom"}, "?role=bogus": all, "?role=all": all, "?filter=bogus": all, "?filter=all": all,
	} {
		if got := logins(t, f.get(owen, "/orgs/acme/members"+q), "login"); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	// filter=2fa_disabled is the owner's: 422 for anyone else (observed).
	// Every member of acme has two-factor authentication (base world: nobody
	// lacks it, as on the lab, captured: org-reads); 2fa_insecure is the
	// members whose method is SMS (believed: GitHub's docs call SMS the
	// insecure method), which is Bob.
	msg, docs, _ := errorOf(t, f.get(alice, "/orgs/acme/members?filter=2fa_disabled"))
	if f.get(alice, "/orgs/acme/members?filter=2fa_disabled").Status != 422 || msg != "Only owners can use this filter." ||
		docs != "https://docs.github.com/v3/orgs/members/#audit-two-factor-auth" {
		t.Errorf("member with filter: %q %q", msg, docs)
	}
	if got := f.get(owen, "/orgs/acme/members?filter=2fa_disabled"); got.Status != 200 || got.Raw != "[]" {
		t.Errorf("owner with filter: %d %s", got.Status, got.Raw)
	}
	if got := logins(t, f.get(owen, "/orgs/acme/members?filter=2fa_insecure"), "login"); !slices.Equal(got, []string{"bob"}) {
		t.Errorf("owner with 2fa_insecure: %v", got)
	}
	if r := f.get(alice, "/orgs/acme/members?filter=2fa_insecure"); r.Status != 422 {
		t.Errorf("member with 2fa_insecure: %d", r.Status)
	}
	// A member who turns two-factor off is listed by 2fa_disabled.
	f.append(eventlog.By("bob", orgdomain.UserTwoFactorSet{Login: "bob", Method: orgdomain.TwoFactorOff}))
	if got := logins(t, f.get(owen, "/orgs/acme/members?filter=2fa_disabled"), "login"); !slices.Equal(got, []string{"bob"}) {
		t.Errorf("after bob turns it off: %v", got)
	}
	if got := f.get(owen, "/orgs/acme/members?filter=2FA_DISABLED"); got.Status != 200 {
		t.Errorf("the filter is case-sensitive (observed): %d", got.Status)
	}
}

func TestPublicMembers(t *testing.T) { // GET /orgs/{org}/public_members
	f := readBase(t)
	for _, v := range []string{owen, alice, dana, dave, erin, anon, appBot} {
		r := f.get(v, "/orgs/acme/public_members")
		if r.Status != 200 || !slices.Equal(logins(t, r, "login"), []string{"alice"}) {
			t.Errorf("%q: %d %s", v, r.Status, trunc(r.Raw))
		}
	}
	statuses(t, f, "/orgs/acme/public_members/alice", map[string]int{owen: 204, erin: 204, anon: 204})
	statuses(t, f, "/orgs/acme/public_members/bob", map[string]int{owen: 404, erin: 404, anon: 404})
	// One message for a user who isn't a public member, whether or not they exist (observed).
	for _, u := range []string{"bob", "nosuchuser", "erin"} {
		msg, docs, _ := errorOf(t, f.get(owen, "/orgs/acme/public_members/"+u))
		if msg != "User does not exist or is not a public member of the organization" ||
			docs != "https://docs.github.com/rest/orgs/members#check-public-organization-membership-for-a-user" {
			t.Errorf("%s: %q %q", u, msg, docs)
		}
	}
	if got := f.get(owen, "/orgs/nosuchorg/public_members/alice"); got.Status != 404 {
		t.Errorf("unknown org: %d", got.Status)
	}
}

func TestMemberCheck(t *testing.T) { // GET /orgs/{org}/members/{user}
	f := readBase(t)
	statuses(t, f, "/orgs/acme/members/bob", map[string]int{owen: 204, alice: 204, dana: 204, appBot: 204})
	statuses(t, f, "/orgs/acme/members/erin", map[string]int{owen: 404, alice: 404, dana: 404, appBot: 404})
	// A pending invitee isn't a member (observed 2026-11-29).
	statuses(t, f, "/orgs/acme/members/carol", map[string]int{owen: 404, alice: 404})
	// Everyone else is sent to the public list (observed for a non-member and
	// an anonymous caller, and for a pending invitee).
	for _, v := range []string{dave, erin, carol, anon} {
		r := f.get(v, "/orgs/acme/members/bob")
		if r.Status != http.StatusFound || r.Header.Get("Location") != "http://twin.test/organizations/14/public_members/bob" {
			t.Errorf("%q: %d, Location %q", v, r.Status, r.Header.Get("Location"))
		}
	}
	// The 404's message differs for a user that exists and one that doesn't (observed).
	msg, docs, _ := errorOf(t, f.get(owen, "/orgs/acme/members/erin"))
	if msg != "User does not exist or is not a member of the organization" ||
		docs != "https://docs.github.com/rest/orgs/members#check-organization-membership-for-a-user" {
		t.Errorf("existing non-member: %q %q", msg, docs)
	}
	msg, _, _ = errorOf(t, f.get(owen, "/orgs/acme/members/nosuchuser"))
	if msg != "Not Found" {
		t.Errorf("unknown user: %q", msg)
	}
	// Even a viewer who is redirected gets a 404 for a user that doesn't exist (observed).
	statuses(t, f, "/orgs/acme/members/nosuchuser", map[string]int{erin: 404, anon: 404})
}

func TestMembership(t *testing.T) { // GET /orgs/{org}/memberships/{user}
	f := readBase(t)
	statuses(t, f, "/orgs/acme/memberships/bob", map[string]int{owen: 200, alice: 200, dana: 200, appBot: 200, anon: 401})
	// A non-member gets a 403 for a user that exists and a 404 for one that
	// doesn't; a member a 404 for a user with no membership (observed).
	for _, v := range []string{dave, erin, carol} {
		r := f.get(v, "/orgs/acme/memberships/bob")
		msg, docs, _ := errorOf(t, r)
		if r.Status != 403 || msg != "You must be a member of acme to see membership information for bob." ||
			docs != "https://docs.github.com/rest/orgs/members#get-organization-membership-for-a-user" {
			t.Errorf("%q: %d %q %q", v, r.Status, msg, docs)
		}
		if got := f.get(v, "/orgs/acme/memberships/nosuchuser"); got.Status != 404 {
			t.Errorf("%q, unknown user: %d", v, got.Status)
		}
	}
	statuses(t, f, "/orgs/acme/memberships/erin", map[string]int{owen: 404, alice: 404})
	// The body, as an owner and a member see it (observed: the same).
	for _, v := range []string{owen, alice} {
		m := f.get(v, "/orgs/acme/memberships/owen").object(t)
		if m["state"] != "active" || m["role"] != "admin" || m["direct_membership"] != true ||
			m["url"] != "http://twin.test/orgs/acme/memberships/owen" || m["organization_url"] != "http://twin.test/orgs/acme" ||
			!reflect.DeepEqual(m["enterprise_teams_providing_indirect_membership"], []any{}) {
			t.Errorf("%s: %v", v, m)
		}
	}
	// A pending invitee's membership is state pending, direct_membership false (observed).
	m := f.get(owen, "/orgs/acme/memberships/carol").object(t)
	if m["state"] != "pending" || m["role"] != "member" || m["direct_membership"] != false {
		t.Errorf("carol: %v", m)
	}
	// A pending invitee may read their own membership (captured: org-users),
	// though no one else's.
	if m := f.get(carol, "/orgs/acme/memberships/carol"); m.Status != 200 || m.object(t)["state"] != "pending" {
		t.Errorf("carol's own: %d %s", m.Status, m.Raw)
	}
	if msg, _, _ := errorOf(t, f.get(anon, "/orgs/acme/memberships/bob")); msg != "Requires authentication" {
		t.Errorf("anonymous: %q", msg)
	}
}

func TestPendingInvitations(t *testing.T) { // GET /orgs/{org}/invitations
	f := readBase(t)
	// Owners only; a member and a non-member get the same 403 (observed). An
	// App has no administration permission in the twin (believed).
	statuses(t, f, "/orgs/acme/invitations", map[string]int{owen: 200, alice: 403, dana: 403, dave: 403, erin: 403, carol: 403, anon: 401, appBot: 403})
	msg, docs, _ := errorOf(t, f.get(alice, "/orgs/acme/invitations"))
	if msg != "You must be an admin to view organization pending invitations." ||
		docs != "https://docs.github.com/rest/orgs/members#list-pending-organization-invitations" {
		t.Errorf("403: %q %q", msg, docs)
	}
	list := f.get(owen, "/orgs/acme/invitations").list(t)
	if len(list) != 1 {
		t.Fatalf("invitations: %v", list)
	}
	in := list[0]
	if in["login"] != "carol" || in["role"] != "direct_member" || in["email"] != nil || in["team_count"] != 0.0 ||
		in["invitation_source"] != "member" || in["created_at"] != "2025-04-07T10:00:11.000Z" || in["failed_at"] != nil ||
		sub(t, in, "inviter")["login"] != "owen" {
		t.Errorf("invitation: %v", in)
	}
	if in["id"] != 28.0 || in["invitation_teams_url"] != "http://twin.test/organizations/14/invitations/28/teams" || in["node_id"] != "OI_kwAOHA" {
		t.Errorf("ids: %v %v %v", in["id"], in["invitation_teams_url"], in["node_id"])
	}
	// role and invitation_source filter; anything else is all (observed).
	for q, n := range map[string]int{"?role=admin": 0, "?role=direct_member": 1, "?role=bogus": 1, "?invitation_source=scim": 0, "?invitation_source=member": 1, "?role=billing_manager": 0} {
		if got := len(f.get(owen, "/orgs/acme/invitations"+q).list(t)); got != n {
			t.Errorf("%s: %d invitations, want %d", q, got, n)
		}
	}
}

func TestOutsideCollaborators(t *testing.T) { // GET /orgs/{org}/outside_collaborators
	f := newBase(t)
	statuses(t, f, "/orgs/acme/outside_collaborators", map[string]int{owen: 200, alice: 403, dave: 403, erin: 403, anon: 401, appBot: 403})
	msg, docs, _ := errorOf(t, f.get(alice, "/orgs/acme/outside_collaborators"))
	if msg != "You must be an owner of this organization to list outside collaborators." ||
		docs != "https://docs.github.com/rest/orgs/outside-collaborators#list-outside-collaborators-for-an-organization" {
		t.Errorf("403: %q %q", msg, docs)
	}
	if got := logins(t, f.get(owen, "/orgs/acme/outside_collaborators"), "login"); !slices.Equal(got, []string{"dave"}) {
		t.Errorf("outside collaborators: %v", got)
	}
	if got := f.get(owen, "/orgs/acme/outside_collaborators?filter=2fa_disabled"); got.Status != 200 || got.Raw != "[]" {
		t.Errorf("filter: %d %s", got.Status, got.Raw)
	}
	if got := f.get(owen, "/orgs/acme/outside_collaborators?filter=2fa_insecure"); got.Status != 200 || got.Raw != "[]" {
		t.Errorf("2fa_insecure: %d %s", got.Status, got.Raw)
	}
	// Dave is secure; with SMS he is insecure.
	f.append(eventlog.By("dave", orgdomain.UserTwoFactorSet{Login: "dave", Method: orgdomain.TwoFactorSMS}))
	if got := logins(t, f.get(owen, "/orgs/acme/outside_collaborators?filter=2fa_insecure"), "login"); !slices.Equal(got, []string{"dave"}) {
		t.Errorf("2fa_insecure after dave's sms: %v", got)
	}
}

func TestRepositoryPublic(t *testing.T) { // GET /repos/{o}/{r}, public repo
	f := readBase(t)
	statuses(t, f, "/repos/acme/api", map[string]int{owen: 200, alice: 200, dana: 200, dave: 200, erin: 200, anon: 200, appBot: 200})
	perms := func(v string) any { return f.get(v, "/repos/acme/api").object(t)["permissions"] }
	all := map[string]any{"admin": true, "maintain": true, "push": true, "triage": true, "pull": true}
	if got := perms(owen); !reflect.DeepEqual(got, all) {
		t.Errorf("owner: %v", got)
	}
	// Observed 2026-11-29: write by a direct grant is push, triage and pull.
	if got, want := perms(alice), (map[string]any{"admin": false, "maintain": false, "push": true, "triage": true, "pull": true}); !reflect.DeepEqual(got, want) {
		t.Errorf("member with push: %v", got)
	}
	// Base read is pull only; a non-member and an outside collaborator on another repo too (observed).
	pull := map[string]any{"admin": false, "maintain": false, "push": false, "triage": false, "pull": true}
	for _, v := range []string{dana, dave, erin} {
		if got := perms(v); !reflect.DeepEqual(got, pull) {
			t.Errorf("%s: %v", v, got)
		}
	}
	// No permissions key at all for an anonymous caller (observed).
	if _, ok := f.get(anon, "/repos/acme/api").object(t)["permissions"]; ok {
		t.Error("anonymous caller got permissions")
	}
	// An installation token's flags are all false, pull included, on a
	// repository it reads (captured: org-apps 010 and 048).
	none := map[string]any{"admin": false, "maintain": false, "push": false, "triage": false, "pull": false}
	if got := perms(appBot); !reflect.DeepEqual(got, none) {
		t.Errorf("app: %v", got)
	}
}

func TestRepositoryPrivate(t *testing.T) { // GET /repos/{o}/{r}, private repo
	f := readBase(t)
	// acme/ops: members through the base permission, everyone else 404.
	statuses(t, f, "/repos/acme/ops", map[string]int{owen: 200, alice: 200, dana: 200, appBot: 200, dave: 404, erin: 404, anon: 404, carol: 404})
	// acme/billing: dave has a direct grant, an outside collaborator.
	statuses(t, f, "/repos/acme/billing", map[string]int{owen: 200, dana: 200, dave: 200, erin: 404, anon: 404})
	if got := sub(t, f.get(dave, "/repos/acme/billing").object(t), "permissions"); got["push"] != true || got["admin"] != false {
		t.Errorf("outside collaborator: %v", got)
	}
}

func TestRepositoryMissingIsTheSameAsHidden(t *testing.T) { // GET /repos/{o}/{r}, repo that doesn't exist
	f := readBase(t)
	hidden := f.get(erin, "/repos/acme/ops")
	for _, v := range []string{owen, alice, erin, anon, appBot} {
		missing := f.get(v, "/repos/acme/nosuchrepo")
		if missing.Status != 404 {
			t.Errorf("%q: %d", v, missing.Status)
		}
		if missing.Raw != hidden.Raw {
			t.Errorf("%q: a missing repository's body %s differs from a hidden one's %s", v, missing.Raw, hidden.Raw)
		}
	}
	msg, docs, status := errorOf(t, hidden)
	if msg != "Not Found" || docs != "https://docs.github.com/rest/repos/repos#get-a-repository" || status != "404" {
		t.Errorf("body: %q %q %q", msg, docs, status)
	}
	if got := f.get(erin, "/repos/nosuchowner/nosuchrepo"); got.Raw != hidden.Raw {
		t.Errorf("unknown owner: %s", got.Raw)
	}
}

func TestOrgRepositories(t *testing.T) { // GET /orgs/{org}/repos
	f := readBase(t)
	for viewer, want := range map[string][]string{
		owen: {"acme/api", "acme/ops", "acme/billing"}, alice: {"acme/api", "acme/ops", "acme/billing"}, dana: {"acme/api", "acme/ops", "acme/billing"},
		appBot: {"acme/api", "acme/ops", "acme/billing"},
		dave:   {"acme/api", "acme/billing"}, // public, and the repository they hold a grant on
		erin:   {"acme/api"}, carol: {"acme/api"}, anon: {"acme/api"},
	} {
		r := f.get(viewer, "/orgs/acme/repos")
		if r.Status != 200 || !slices.Equal(logins(t, r, "full_name"), want) {
			t.Errorf("%q: %d %v, want %v", viewer, r.Status, logins(t, r, "full_name"), want)
		}
	}
}

func TestRepositoryPermissionsObject(t *testing.T) { // REST `permissions` object, by viewer
	f := readBase(t)
	// In a list as in a repository, from the effective permission.
	for _, e := range f.get(alice, "/orgs/acme/repos").list(t) {
		p := sub(t, e, "permissions")
		wantPush := e["full_name"] != "acme/billing" // direct grants on api and ops, base read on billing
		if p["push"] != wantPush || p["admin"] != false || p["pull"] != true {
			t.Errorf("%v: %v", e["full_name"], p)
		}
	}
	for _, e := range f.get(dana, "/orgs/acme/repos").list(t) {
		if p := sub(t, e, "permissions"); p["push"] != false || p["pull"] != true {
			t.Errorf("%v: %v", e["full_name"], p)
		}
	}
	// An organisation's list gives an anonymous caller pull (captured:
	// org-users 581); a single repository gives none.
	for _, e := range f.get(anon, "/orgs/acme/repos").list(t) {
		if p := sub(t, e, "permissions"); p["pull"] != true || p["push"] != false || p["admin"] != false {
			t.Errorf("anonymous: %v: %v", e["full_name"], p)
		}
	}
	if _, ok := f.get(anon, "/repos/acme/api").object(t)["permissions"]; ok {
		t.Error("anonymous: GET /repos/acme/api has permissions")
	}
}

func TestCollaborators(t *testing.T) { // GET .../collaborators
	f := readBase(t)
	// acme/api is public. Push access lists them (owner, members at their level);
	// a member with only base read is forbidden (a 403 on a public repository, observed for a non-member).
	// Maintain is above push (the spec: listing needs "write, maintain, or admin").
	statuses(t, f, "/repos/acme/api/collaborators", map[string]int{owen: 200, alice: 200, mia: 200, dana: 403, dave: 403, erin: 403, anon: 401, appBot: 403})
	msg, docs, _ := errorOf(t, f.get(erin, "/repos/acme/api/collaborators"))
	if msg != "Must have push access to view repository collaborators." ||
		docs != "https://docs.github.com/rest/collaborators/collaborators#list-repository-collaborators" {
		t.Errorf("403: %q %q", msg, docs)
	}
	// acme/ops is private: below push the repository's collaborators are a 404
	// (observed for a member with base read on a private repository; believed
	// for tom's triage, which is below push as read is).
	statuses(t, f, "/repos/acme/ops/collaborators", map[string]int{owen: 200, alice: 200, dana: 404, tom: 404, erin: 404, anon: 401})
	// acme/billing: dave holds write.
	statuses(t, f, "/repos/acme/billing/collaborators", map[string]int{owen: 200, dave: 200, dana: 404})
	r := f.get(owen, "/repos/acme/api/collaborators")
	got := map[string]string{}
	for _, e := range r.list(t) {
		got[str(t, e, "login")] = str(t, e, "role_name")
	}
	want := map[string]string{"owen": "admin", "alice": "write", "bob": "write", "dana": "read", "mia": "maintain", "tom": "read"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collaborators: %v, want %v", got, want)
	}
	// affiliation and permission (observed: push lists writers and admins, a bad value is all or a 422).
	for q, want := range map[string][]string{
		"?affiliation=direct": {"alice", "bob", "mia"}, "?affiliation=outside": {}, "?affiliation=bogus": {"owen", "alice", "bob", "dana", "mia", "tom"},
		"?permission=push": {"owen", "alice", "bob", "mia"}, "?permission=admin": {"owen"}, "?permission=pull": {"owen", "alice", "bob", "dana", "mia", "tom"},
		"?permission=triage": {"owen", "alice", "bob", "mia"}, "?permission=maintain": {"owen", "mia"},
	} {
		if got := logins(t, f.get(owen, "/repos/acme/api/collaborators"+q), "login"); !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	bad := f.get(owen, "/repos/acme/api/collaborators?permission=read")
	if msg, _, _ := errorOf(t, bad); bad.Status != 422 || msg != "The permission 'read' is not valid. Supported values are: pull, triage, moderate, push, maintain, admin." {
		t.Errorf("permission=read: %d %q", bad.Status, msg)
	}
	if got := f.get(owen, "/repos/acme/api/collaborators?permission=moderate"); got.Status != 501 {
		t.Errorf("permission=moderate: %d", got.Status)
	}
}

func TestCollaboratorPermission(t *testing.T) { // GET .../collaborators/{user}/permission
	f := readBase(t)
	statuses(t, f, "/repos/acme/api/collaborators/dana/permission", map[string]int{owen: 200, alice: 200, dana: 403, erin: 403, anon: 401, appBot: 403})
	statuses(t, f, "/repos/acme/ops/collaborators/dana/permission", map[string]int{owen: 200, dana: 404, erin: 404})
	msg, docs, _ := errorOf(t, f.get(erin, "/repos/acme/api/collaborators/dana/permission"))
	if msg != "Must have push access to view collaborator permission." ||
		docs != "https://docs.github.com/rest/collaborators/collaborators#get-repository-permissions-for-a-user" {
		t.Errorf("403: %q %q", msg, docs)
	}
	for _, c := range []struct {
		path, permission, role string
		push                   bool
	}{
		{"/repos/acme/api/collaborators/alice/permission", "write", "write", true},
		{"/repos/acme/api/collaborators/owen/permission", "admin", "admin", true},
		{"/repos/acme/api/collaborators/dana/permission", "read", "read", false},
		{"/repos/acme/ops/collaborators/erin/permission", "none", "", false},     // observed: none, with an empty role_name
		{"/repos/acme/api/collaborators/erin/permission", "read", "read", false}, // a public repository is read by anyone (observed)
		{"/repos/acme/api/collaborators/acme/permission", "none", "", false},     // an organisation's login is a user with none (observed)
	} {
		o := f.get(owen, c.path).object(t)
		user := sub(t, o, "user")
		if o["permission"] != c.permission || o["role_name"] != c.role || user["role_name"] != c.role || sub(t, user, "permissions")["push"] != c.push {
			t.Errorf("%s: %v", c.path, o)
		}
	}
	r := f.get(owen, "/repos/acme/api/collaborators/nosuchuser/permission")
	if msg, docs, _ := errorOf(t, r); r.Status != 404 || msg != "nosuchuser is not a user" ||
		docs != "https://docs.github.com/rest/collaborators/collaborators#get-repository-permissions-for-a-user" {
		t.Errorf("unknown user: %d %q %q", r.Status, msg, docs)
	}
	// A forbidden viewer is told so before anything about the user (observed: 403 even for an unknown one).
	if got := f.get(erin, "/repos/acme/api/collaborators/nosuchuser/permission"); got.Status != 403 {
		t.Errorf("forbidden viewer, unknown user: %d", got.Status)
	}
}

func TestUserProfiles(t *testing.T) { // GET /users/{user}
	f := readBase(t)
	statuses(t, f, "/users/alice", map[string]int{owen: 200, alice: 200, dave: 200, erin: 200, anon: 200, appBot: 200})
	statuses(t, f, "/users/acme", map[string]int{owen: 200, anon: 200}) // an organisation's login is a user here (observed)
	r := f.get(anon, "/users/nosuchuser")
	// The 404 has the generic documentation_url, unlike every other (observed).
	if msg, docs, _ := errorOf(t, r); r.Status != 404 || msg != "Not Found" || docs != "https://docs.github.com/rest" {
		t.Errorf("unknown user: %d %q %q", r.Status, msg, docs)
	}
	a := f.get(erin, "/users/alice").object(t)
	b := f.get(anon, "/users/alice").object(t)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("a public profile is the same for every viewer: %v vs %v", a, b)
	}
	if a["name"] != "Alice Author" || a["email"] != "alice@acme.test" || a["type"] != "User" || a["public_repos"] != 0.0 {
		t.Errorf("profile: %v", a)
	}
	// The rest of the profile (card 067): alice set every field, dana none,
	// whose unset fields are null but blog, which is "" (observed).
	for k, want := range map[string]any{
		"bio": "Writes the API.", "company": "Acme", "location": "Wellington", "blog": "https://alice.example",
		"twitter_username": "alice_author", "hireable": true,
	} {
		if a[k] != want {
			t.Errorf("alice's %s = %v, want %v", k, a[k], want)
		}
	}
	d := f.get(anon, "/users/dana").object(t)
	for k, want := range map[string]any{
		"bio": nil, "company": nil, "location": nil, "blog": "", "twitter_username": nil, "hireable": nil, "email": nil,
	} {
		if got, ok := d[k]; !ok || got != want {
			t.Errorf("dana's %s = %v (%t), want %v", k, got, ok, want)
		}
	}
	if b := f.get(anon, "/users/bob").object(t); b["hireable"] != false {
		t.Errorf("bob unticked hireable: %v", b["hireable"])
	}
	if o := f.get(erin, "/users/acme").object(t); o["type"] != "Organization" || o["public_repos"] != 1.0 {
		t.Errorf("organisation as a user: %v", o)
	}
	if _, ok := a["notification_email"]; ok {
		t.Error("/users/{user} has no notification_email")
	}
}

func TestAuthenticatedUser(t *testing.T) { // GET /user
	f := readBase(t)
	for _, v := range []string{owen, alice, dana, carol, dave, erin} {
		r := f.get(v, "/user")
		o := r.object(t)
		if r.Status != 200 || o["login"] != v {
			t.Errorf("%q: %d %v", v, r.Status, o["login"])
		}
		if n, ok := o["notification_email"]; !ok || n != nil { // observed: null, and only here
			t.Errorf("%q: notification_email %v (%t)", v, n, ok)
		}
	}
	r := f.get(anon, "/user")
	if msg, docs, _ := errorOf(t, r); r.Status != 401 || msg != "Requires authentication" || docs != "https://docs.github.com/rest" {
		t.Errorf("anonymous: %d %q %q", r.Status, msg, docs)
	}
	if r := f.get(appBot, "/user"); r.Status != 403 { // believed
		t.Errorf("app: %d %s", r.Status, r.Raw)
	}
}

func TestViewersOrganisations(t *testing.T) { // GET /user/orgs, GET /user/memberships/orgs
	f := readBase(t)
	for viewer, want := range map[string][]string{owen: {"acme"}, alice: {"acme"}, dana: {"acme"}, dave: nil, erin: nil, carol: nil} {
		r := f.get(viewer, "/user/orgs")
		if got := logins(t, r, "login"); r.Status != 200 || !slices.Equal(got, want) {
			t.Errorf("/user/orgs as %q: %d %v, want %v", viewer, r.Status, got, want)
		}
	}
	for viewer, want := range map[string][]string{owen: {"active"}, alice: {"active"}, dana: {"active"}, dave: nil, erin: nil, carol: {"pending"}} {
		r := f.get(viewer, "/user/memberships/orgs")
		if got := logins(t, r, "state"); r.Status != 200 || !slices.Equal(got, want) {
			t.Errorf("/user/memberships/orgs as %q: %d %v, want %v", viewer, r.Status, got, want)
		}
	}
	// Observed: a pending invitee has no organisations but a pending membership of it.
	if m := f.get(carol, "/user/memberships/orgs/acme").object(t); m["state"] != "pending" || m["direct_membership"] != false {
		t.Errorf("carol: %v", m)
	}
	statuses(t, f, "/user/memberships/orgs/acme", map[string]int{owen: 200, alice: 200, carol: 200, dave: 404, erin: 404, anon: 401, appBot: 403})
	statuses(t, f, "/user/orgs", map[string]int{anon: 401, appBot: 403})
	statuses(t, f, "/user/memberships/orgs", map[string]int{anon: 401, appBot: 403})
	if got := logins(t, f.get(alice, "/user/memberships/orgs?state=pending"), "state"); len(got) != 0 {
		t.Errorf("state=pending for a member: %v", got)
	}
	bad := f.get(alice, "/user/memberships/orgs?state=bogus")
	if msg, docs, _ := errorOf(t, bad); bad.Status != 422 || msg != "If you pass a state to this endpoint, it must be either 'pending' or 'active'." ||
		docs != "https://docs.github.com/v3/orgs/#list-your-organization-memberships" {
		t.Errorf("state=bogus: %d %q %q", bad.Status, msg, docs)
	}
	r := f.get(erin, "/user/memberships/orgs/nosuchorg")
	if msg, docs, _ := errorOf(t, r); r.Status != 404 || msg != "Not Found" ||
		docs != "https://docs.github.com/rest/orgs/members#get-an-organization-membership-for-the-authenticated-user" {
		t.Errorf("unknown org: %d %q %q", r.Status, msg, docs)
	}
}

func TestInstallationRepositories(t *testing.T) { // GET /installation/repositories
	f := readBase(t)
	// Observed 2026-11-29: 403 with this message for a user's token, 401 for none.
	statuses(t, f, "/installation/repositories", map[string]int{owen: 403, alice: 403, erin: 403, anon: 401, appBot: 200})
	msg, docs, _ := errorOf(t, f.get(alice, "/installation/repositories"))
	if msg != "You must authenticate with an installation access token in order to list repositories for an installation." ||
		docs != "https://docs.github.com/rest/apps/installations#list-repositories-accessible-to-the-app-installation" {
		t.Errorf("403: %q %q", msg, docs)
	}
	if msg, docs, _ := errorOf(t, f.get(anon, "/installation/repositories")); msg != "Requires authentication" ||
		docs != "https://docs.github.com/rest/apps/installations#list-repositories-accessible-to-the-app-installation" {
		t.Errorf("401: %q %q", msg, docs)
	}
	o := f.get(appBot, "/installation/repositories").object(t)
	repos := subs(t, o, "repositories")
	names := make([]string, len(repos))
	for i, r := range repos {
		rm, _ := r.(map[string]any)
		names[i] = str(t, rm, "full_name")
	}
	// The App is installed on all of acme's repositories, not on frank's public one.
	if o["total_count"] != 3.0 || o["repository_selection"] != "all" || !slices.Equal(names, []string{"acme/api", "acme/ops", "acme/billing"}) {
		t.Errorf("installation repositories: %v %v %v", o["total_count"], o["repository_selection"], names)
	}
}

func TestListsAreDeterministic(t *testing.T) {
	f := readBase(t)
	for _, p := range []string{"/orgs/acme/repos", "/orgs/acme/members", "/user/repos"} {
		a, b := f.get(owen, p), f.get(owen, p)
		if a.Raw != b.Raw || strings.Count(a.Raw, "\n") > 0 {
			t.Errorf("%s: two reads differ, or the body isn't compact", p)
		}
	}
}
