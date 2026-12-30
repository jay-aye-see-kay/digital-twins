package graphql

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The tests in this file are the GraphQL rows of docs/domain.md's visibility
// matrix, asked of the base world as each kind of viewer (docs/base-world.md):
//
//	owen    owner                       alice, bob   members with direct grants
//	dana    member, base permission     dave         outside collaborator (billing)
//	erin    non-member                  carol        invited, not a member
//	frank   a user with repositories    acme-reader  the App, read on everything
//
// Anonymous is refused before any of this (TestGraphQLAuthentication).

// lookup walks a decoded response: a string is an object key, an int a list
// index. It returns nil if the path isn't there.
func lookup(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[k]
		case int:
			s, ok := v.([]any)
			if !ok || k >= len(s) {
				return nil
			}
			v = s[k]
		}
	}
	return v
}

// list is the `key` of each object in the list at path, as strings; it fails
// the test if the query had errors or the path isn't a list.
func (f *fixture) list(viewer, query, key string, path ...any) []string {
	f.t.Helper()
	r := f.ask(viewer, query)
	if len(r.Errors) != 0 {
		f.t.Fatalf("%s: %s", viewer, r.Raw)
	}
	items := arr(lookup(r.Data, path...))
	if items == nil {
		f.t.Fatalf("%s: no list at %v: %s", viewer, path, r.Raw)
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, str(lookup(it, key)))
	}
	return out
}

// idCursor is the cursor of a connection ordered by database ID.
func idCursor(id int64) string { return projection.Cursor{ID: id}.Encode() }

// ---- Organization ----

func TestOrganizationProfileIsTheSameForEveryViewer(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ organization(login: "acme") { __typename id databaseId login name description email location url resourcePath avatarUrl createdAt updatedAt archivedAt } }`
	var first any
	for i, v := range []string{"owen", "alice", "dana", "dave", "erin", "carol", "frank", world.AppBot} {
		r := f.ask(v, q)
		if len(r.Errors) != 0 {
			t.Fatalf("%s: %s", v, r.Raw)
		}
		if i == 0 {
			first = r.Data
			continue
		}
		if fmt.Sprint(r.Data) != fmt.Sprint(first) {
			t.Errorf("%s sees a different profile: %s", v, r.Raw)
		}
	}
	o := obj(lookup(first, "organization"))
	for k, want := range map[string]any{
		"__typename": "Organization", "login": "acme", "name": "Acme", "description": "The base world's organisation",
		"email": nil, "location": nil, "url": "https://github.com/acme", "resourcePath": "/acme", "archivedAt": nil,
		"createdAt": "2025-04-07T09:00:00Z",
	} {
		if o[k] != want {
			t.Errorf("organization.%s = %v, want %v", k, o[k], want)
		}
	}
}

func TestOrganizationViewerFields(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, tc := range []struct {
		viewer         string
		member, canAdm bool
	}{
		{"owen", true, true}, {"alice", true, false}, {"dana", true, false},
		{"dave", false, false}, {"erin", false, false}, {"carol", false, false}, // carol's invitation is pending
		{world.AppBot, false, false},
	} {
		f.ask(tc.viewer, `{ organization(login: "acme") { viewerIsAMember viewerCanAdminister } }`).
			want(t, fmt.Sprintf(`{"organization":{"viewerIsAMember":%t,"viewerCanAdminister":%t}}`, tc.member, tc.canAdm))
	}
}

// Observed 2026-11-29 against ghtwin-lab: membersCanForkPrivateRepositories is
// FORBIDDEN to a member and a non-member, and as it is non-null it nulls the
// organisation. The owner reads it. requiresTwoFactorAuthentication needs
// admin:org, which only the owner's token has, so anyone else's query is
// refused before it runs (captured 2026-12-01; scopes_test.go); behind a
// fragment on an abstract type the check is skipped, and the field is
// FORBIDDEN (believed), nullable, so the organisation survives.
func TestOrganizationSettingsAreForTheOwner(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("owen", `{ organization(login: "acme") { membersCanForkPrivateRepositories requiresTwoFactorAuthentication } }`).
		want(t, `{"organization":{"membersCanForkPrivateRepositories":false,"requiresTwoFactorAuthentication":true}}`)
	for _, v := range []string{"alice", "dana", "dave", "erin", world.AppBot} {
		r := f.ask(v, `{ organization(login: "acme") { login membersCanForkPrivateRepositories } }`)
		r.wantData(t, `{"organization":null}`)
		r.wantError(t, "FORBIDDEN", `["organization","membersCanForkPrivateRepositories"]`,
			v+" does not have the right permission to view membersCanForkPrivateRepositories.")
		q := `{ organization(login: "acme") { login requiresTwoFactorAuthentication } }`
		if v != world.AppBot {
			q = `{ repositoryOwner(login: "acme") { login ... on Organization { requiresTwoFactorAuthentication } } }`
		}
		r = f.ask(v, q)
		key := "repositoryOwner"
		if v == world.AppBot {
			key = "organization"
		}
		r.wantData(t, `{"`+key+`":{"login":"acme","requiresTwoFactorAuthentication":null}}`)
		if len(r.Errors) != 1 || r.Errors[0]["type"] != "FORBIDDEN" {
			t.Errorf("%s: %s", v, r.Raw)
		}
	}
}

func TestUnknownOrganizationAndUser(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, v := range []string{"owen", "alice", "dave", "erin", world.AppBot} {
		r := f.ask(v, `{ organization(login: "nope") { login } }`)
		r.wantData(t, `{"organization":null}`)
		r.wantError(t, "NOT_FOUND", `["organization"]`, "Could not resolve to an Organization with the login of 'nope'.")
		r = f.ask(v, `{ user(login: "nope") { login } }`)
		r.wantData(t, `{"user":null}`)
		r.wantError(t, "NOT_FOUND", `["user"]`, "Could not resolve to a User with the login of 'nope'.")
		// repositoryOwner is null with no error (observed 2026-11-29).
		f.ask(v, `{ repositoryOwner(login: "nope") { login } }`).want(t, `{"repositoryOwner":null}`)
	}
	// An organisation's login isn't a user's, and the reverse.
	f.ask("alice", `{ user(login: "acme") { login } }`).wantError(t, "NOT_FOUND", `["user"]`, "Could not resolve to a User with the login of 'acme'.")
	f.ask("alice", `{ organization(login: "bob") { login } }`).wantError(t, "NOT_FOUND", `["organization"]`, "Could not resolve to an Organization with the login of 'bob'.")
	// Logins match case-insensitively and answer in their own case.
	f.ask("alice", `{ a: organization(login: "ACME") { login } u: user(login: "ALICE") { login } }`).
		want(t, `{"a":{"login":"acme"},"u":{"login":"alice"}}`)
}

// ---- Membership ----

func TestMembersWithRole(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ organization(login: "acme") { membersWithRole(first: 100) { totalCount edges { role node { login } } } } }`
	all := `{"organization":{"membersWithRole":{"totalCount":6,"edges":[` +
		`{"role":"ADMIN","node":{"login":"owen"}},{"role":"MEMBER","node":{"login":"alice"}},` +
		`{"role":"MEMBER","node":{"login":"bob"}},{"role":"MEMBER","node":{"login":"dana"}},` +
		`{"role":"MEMBER","node":{"login":"mia"}},{"role":"MEMBER","node":{"login":"tom"}}]}}}`
	// alice's membership is public, so everyone sees her; the others' are concealed.
	publicOnly := `{"organization":{"membersWithRole":{"totalCount":1,"edges":[{"role":"MEMBER","node":{"login":"alice"}}]}}}`
	for v, want := range map[string]string{
		"owen": all, "alice": all, "bob": all, "dana": all, // members see concealed members (observed for a plain member)
		"dave": publicOnly, "erin": publicOnly, "carol": publicOnly, "frank": publicOnly, // believed
		world.AppBot: all, // the base App has the members permission (believed)
	} {
		f.ask(v, q).want(t, want)
	}
}

// An installation without the members permission is refused the members
// (card 081: its permissions decide each field, GitHub's FORBIDDEN, and as
// the connection is non-null the organisation goes null), and one without
// the private repositories sees what any outsider does of them (believed:
// the matrix's "App, not permitted" column).
func TestAnAppWithoutPermissionSeesWhatAnOutsiderDoes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "acme-reader", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"}, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	f.ask(world.AppBot, `{ organization(login: "acme") { membersWithRole(first: 100) { totalCount } } }`).
		wantError(t, "FORBIDDEN", `["organization","membersWithRole"]`, "Resource not accessible by integration")
	f.ask(world.AppBot, `{ organization(login: "acme") { repositories(first: 100) { nodes { name } } } }`).
		want(t, `{"organization":{"repositories":{"nodes":[{"name":"api"}]}}}`)
	f.ask(world.AppBot, `{ repository(owner: "acme", name: "ops") { name } }`).
		wantError(t, "NOT_FOUND", `["repository"]`, "Could not resolve to a Repository with the name 'acme/ops'.")
	f.ask(world.AppBot, `{ repository(owner: "acme", name: "api") { name } }`).want(t, `{"repository":{"name":"api"}}`)
}

// pendingMembers needs admin:org: a user's token without it is refused
// before the query runs (captured 2026-12-01). Behind a fragment the check is
// skipped and a member gets the connection, not an error (captured; that it
// holds what the owner sees is believed). An App's bot that isn't an owner is
// refused the field (believed), and as the connection is non-null the
// organisation goes null.
func TestPendingMembersAreTheOwners(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	carol := f.ask("owen", `{ user(login: "carol") { databaseId } }`)
	id := num(lookup(carol.Data, "user", "databaseId"))
	f.ask("owen", `{ organization(login: "acme") { pendingMembers(first: 10) { totalCount nodes { login } edges { cursor } } } }`).
		want(t, fmt.Sprintf(`{"organization":{"pendingMembers":{"totalCount":1,"nodes":[{"login":"carol"}],"edges":[{"cursor":%q}]}}}`, idCursor(int64(id))))
	for _, v := range []string{"alice", "dana", "dave", "erin"} {
		r := f.ask(v, `{ organization(login: "acme") { pendingMembers(first: 10) { totalCount } } }`)
		r.wantData(t, `null`)
		r.wantError(t, "INSUFFICIENT_SCOPES", `null`, scopeMessage("pendingMembers", "['admin:org']", "['gist', 'read:org', 'repo', 'user']"))
		f.ask(v, `{ repositoryOwner(login: "acme") { ... on Organization { pendingMembers(first: 10) { totalCount } } } }`).
			want(t, `{"repositoryOwner":{"pendingMembers":{"totalCount":1}}}`)
	}
	r := f.ask(world.AppBot, `{ organization(login: "acme") { pendingMembers(first: 10) { totalCount } } }`)
	r.wantData(t, `{"organization":null}`)
	r.wantError(t, "FORBIDDEN", `["organization","pendingMembers"]`, world.AppBot+" does not have the right permission to view pendingMembers.")
}

// ---- Repositories ----

func TestRepositoryLookupByViewer(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	type result struct{ api, ops, billing bool }
	for v, want := range map[string]result{
		"owen": {true, true, true}, "alice": {true, true, true}, "bob": {true, true, true}, "dana": {true, true, true},
		"dave": {true, false, true}, "erin": {true, false, false}, "carol": {true, false, false}, "frank": {true, false, false},
		world.AppBot: {true, true, true},
	} {
		for name, visible := range map[string]bool{"api": want.api, "ops": want.ops, "billing": want.billing} {
			r := f.ask(v, fmt.Sprintf(`{ repository(owner: "acme", name: %q) { nameWithOwner } }`, name))
			if visible {
				r.want(t, fmt.Sprintf(`{"repository":{"nameWithOwner":"acme/%s"}}`, name))
				continue
			}
			// GitHub's NOT_FOUND, the same for a private repository as for none at all.
			r.wantData(t, `{"repository":null}`)
			r.wantError(t, "NOT_FOUND", `["repository"]`, fmt.Sprintf("Could not resolve to a Repository with the name 'acme/%s'.", name))
		}
		f.ask(v, `{ repository(owner: "acme", name: "nope") { name } }`).
			wantError(t, "NOT_FOUND", `["repository"]`, "Could not resolve to a Repository with the name 'acme/nope'.")
	}
}

// A repository is as private to a viewer who is told it doesn't exist as one
// that really doesn't: the same error, down to the message.
func TestHiddenRepositoryIsIndistinguishableFromMissing(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	hidden := f.ask("erin", `{ repository(owner: "acme", name: "ops") { name } }`)
	missing := f.ask("erin", `{ repository(owner: "acme", name: "ops2") { name } }`)
	if len(hidden.Errors) != 1 || len(missing.Errors) != 1 {
		t.Fatal(hidden.Raw, missing.Raw)
	}
	if got, want := hidden.Errors[0]["message"], "Could not resolve to a Repository with the name 'acme/ops'."; got != want {
		t.Errorf("hidden: %q, want %q", got, want)
	}
	// Same shape, only the name differs.
	if h, m := jsonString(t, hidden.Errors[0]["locations"]), jsonString(t, missing.Errors[0]["locations"]); h != m {
		t.Errorf("locations differ: %s %s", h, m)
	}
}

func TestOrganizationRepositoriesByViewer(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ organization(login: "acme") { repositories(first: 100) { totalCount nodes { name } } } }`
	for v, want := range map[string][]string{
		"owen": {"api", "ops", "billing"}, "alice": {"api", "ops", "billing"}, "dana": {"api", "ops", "billing"},
		// A viewer sees what they can read: dave has a grant on billing (the
		// matrix said "public only", which holds for an outside collaborator
		// with no grant).
		"dave": {"api", "billing"}, "erin": {"api"}, "carol": {"api"}, "frank": {"api"},
		world.AppBot: {"api", "ops", "billing"},
	} {
		if got := f.list(v, q, "name", "organization", "repositories", "nodes"); !slices.Equal(got, want) {
			t.Errorf("%s sees %v, want %v", v, got, want)
		}
		f.ask(v, q) // also: totalCount is the visible count
		if n := lookup(f.ask(v, q).Data, "organization", "repositories", "totalCount"); n != float64(len(want)) {
			t.Errorf("%s: totalCount %v, want %d", v, n, len(want))
		}
	}
}

func TestViewerPermission(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// null for an App, whatever it can do (the schema says so).
	for v, want := range map[string][3]string{ // api, ops, billing
		"owen":  {"ADMIN", "ADMIN", "ADMIN"},
		"alice": {"WRITE", "WRITE", "READ"}, // direct grants, and the base permission elsewhere
		"bob":   {"WRITE", "WRITE", "READ"},
		"dana":  {"READ", "READ", "READ"}, // base permission only
		"dave":  {"READ", "", "WRITE"},    // public read, no access to ops, a grant on billing
		"erin":  {"READ", "", ""},
		"frank": {"READ", "", ""},
	} {
		for i, name := range []string{"api", "ops", "billing"} {
			r := f.ask(v, fmt.Sprintf(`{ repository(owner: "acme", name: %q) { viewerPermission viewerCanAdminister } }`, name))
			if want[i] == "" {
				r.wantData(t, `{"repository":null}`)
				continue
			}
			r.want(t, fmt.Sprintf(`{"repository":{"viewerPermission":%q,"viewerCanAdminister":%t}}`, want[i], want[i] == "ADMIN"))
		}
	}
	f.ask(world.AppBot, `{ repository(owner: "acme", name: "api") { viewerPermission } }`).
		want(t, `{"repository":{"viewerPermission":null}}`)
	// A user-owned repository: its owner is admin, a collaborator has the grant.
	f.ask("frank", `{ repository(owner: "frank", name: "notes") { viewerPermission } }`).want(t, `{"repository":{"viewerPermission":"ADMIN"}}`)
	f.ask("alice", `{ repository(owner: "frank", name: "notes") { viewerPermission } }`).want(t, `{"repository":{"viewerPermission":"WRITE"}}`)
	f.ask("erin", `{ repository(owner: "frank", name: "notes") { viewerPermission } }`).wantError(t, "NOT_FOUND", `["repository"]`,
		"Could not resolve to a Repository with the name 'frank/notes'.")
}

// ---- Collaborators ----

func TestCollaboratorsNeedWriteAccess(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ repository(owner: "acme", name: %q) { name collaborators(first: 100) { totalCount edges { permission node { login } } } } }`
	api := `{"repository":{"name":"api","collaborators":{"totalCount":6,"edges":[` +
		`{"permission":"ADMIN","node":{"login":"owen"}},{"permission":"WRITE","node":{"login":"alice"}},` +
		`{"permission":"WRITE","node":{"login":"bob"}},{"permission":"READ","node":{"login":"dana"}},` +
		`{"permission":"MAINTAIN","node":{"login":"mia"}},{"permission":"READ","node":{"login":"tom"}}]}}}`
	billing := `{"repository":{"name":"billing","collaborators":{"totalCount":7,"edges":[` +
		`{"permission":"ADMIN","node":{"login":"owen"}},{"permission":"READ","node":{"login":"alice"}},` +
		`{"permission":"READ","node":{"login":"bob"}},{"permission":"READ","node":{"login":"dana"}},` +
		`{"permission":"WRITE","node":{"login":"dave"}},{"permission":"TRIAGE","node":{"login":"mia"}},` +
		`{"permission":"READ","node":{"login":"tom"}}]}}}`
	// The owner, and anyone with write access, list them: members appear at
	// their effective permission (observed 2026-11-29: owner ADMIN, members at
	// their base permission or direct grant, in user ID order).
	f.ask("owen", fmt.Sprintf(q, "api")).want(t, api)
	f.ask("alice", fmt.Sprintf(q, "api")).want(t, api)
	f.ask("mia", fmt.Sprintf(q, "api")).want(t, api) // maintain is above write (the spec: "write, maintain or admin")
	f.ask("owen", fmt.Sprintf(q, "billing")).want(t, billing)
	f.ask("dave", fmt.Sprintf(q, "billing")).want(t, billing) // an outside collaborator with write
	// mia's triage on billing is her platform team's (card 070).
	// Read access is not enough (observed 2026-11-29: a member with base read,
	// and a non-member on a public repository): the repository is served and
	// the field is null with FORBIDDEN.
	for _, v := range []string{"dana", "tom", "erin", "dave", "frank", world.AppBot} { // tom's triage is below write; the App's bot is read-only
		r := f.ask(v, fmt.Sprintf(q, "api"))
		r.wantData(t, `{"repository":{"name":"api","collaborators":null}}`)
		r.wantError(t, "FORBIDDEN", `["repository","collaborators"]`, "You do not have permission to view repository collaborators.")
	}
	// alice has only the base read on billing, so she is refused there.
	f.ask("alice", fmt.Sprintf(q, "billing")).wantError(t, "FORBIDDEN", `["repository","collaborators"]`, "You do not have permission to view repository collaborators.")
}

func TestCollaboratorAffiliationAndFilters(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, tc := range []struct {
		repo, args string
		want       []string
	}{
		{"api", `affiliation: DIRECT`, []string{"alice", "bob", "mia"}},
		{"api", `affiliation: OUTSIDE`, nil},
		{"api", `affiliation: ALL`, []string{"owen", "alice", "bob", "dana", "mia", "tom"}},
		{"billing", `affiliation: DIRECT`, []string{"dave"}},
		{"billing", `affiliation: OUTSIDE`, []string{"dave"}},
		{"api", `login: "ALICE"`, []string{"alice"}},
		{"api", `login: "nobody"`, nil},
		{"api", `query: "dan"`, []string{"dana"}}, // the login, and the name "Dana Member"
		{"api", `query: "reviewer"`, []string{"bob"}},
	} {
		q := fmt.Sprintf(`{ repository(owner: "acme", name: %q) { collaborators(first: 100, %s) { nodes { login } } } }`, tc.repo, tc.args)
		got := f.list("owen", q, "login", "repository", "collaborators", "nodes")
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%s %s: %v, want %v", tc.repo, tc.args, got, tc.want)
		}
	}
	// A user's own repository: its owner is listed, and is no direct collaborator.
	r := f.ask("frank", `{ repository(owner: "frank", name: "notes") { all: collaborators(first: 10) { edges { permission node { login } } } direct: collaborators(first: 10, affiliation: DIRECT) { nodes { login } } outside: collaborators(first: 10, affiliation: OUTSIDE) { totalCount } } }`)
	r.want(t, `{"repository":{"all":{"edges":[{"permission":"ADMIN","node":{"login":"frank"}},{"permission":"WRITE","node":{"login":"alice"}}]},"direct":{"nodes":[{"login":"alice"}]},"outside":{"totalCount":0}}}`)
}

// ---- Actors ----

func TestViewer(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, v := range []string{"owen", "alice", "dave", "erin", "carol", "frank"} {
		f.ask(v, `{ viewer { login __typename } }`).want(t, fmt.Sprintf(`{"viewer":{"login":%q,"__typename":"User"}}`, v))
	}
	// An installation isn't a user, and viewer is User!: the whole of data goes (believed).
	r := f.ask(world.AppBot, `{ viewer { login } }`)
	r.wantData(t, `null`)
	r.wantError(t, "FORBIDDEN", `["viewer"]`, "Resource not accessible by integration")
}

func TestUserProfileIsTheSameForEveryViewer(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ user(login: "bob") { __typename id databaseId login name email url resourcePath avatarUrl createdAt updatedAt isSiteAdmin } }`
	want := f.ask("owen", q)
	if len(want.Errors) != 0 {
		t.Fatal(want.Raw)
	}
	for _, v := range []string{"alice", "dave", "erin", "carol", world.AppBot} {
		if got := f.ask(v, q); fmt.Sprint(got.Data) != fmt.Sprint(want.Data) {
			t.Errorf("%s sees %s, owen sees %s", v, got.Raw, want.Raw)
		}
	}
	u := obj(lookup(want.Data, "user"))
	if u["name"] != "Bob Reviewer" || u["email"] != "" || u["isSiteAdmin"] != false || u["resourcePath"] != "/bob" {
		t.Errorf("bob: %v", u)
	}
}

func TestViewerOrganizations(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for v, want := range map[string][]string{
		"owen": {"acme"}, "alice": {"acme"}, "bob": {"acme"}, "dana": {"acme"},
		"dave": nil, "erin": nil, "carol": nil, "frank": nil, // an outside collaborator, a non-member and an invitee belong to none
	} {
		got := f.list(v, `{ viewer { organizations(first: 10) { nodes { login } } } }`, "login", "viewer", "organizations", "nodes")
		if !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
}

func TestUserOrganizationsShowOnlyVisibleMemberships(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, tc := range []struct {
		viewer, user string
		want         []string
	}{
		{"erin", "alice", []string{"acme"}}, // public membership
		{"erin", "bob", nil},                // concealed
		{"dave", "bob", nil},
		{"alice", "bob", []string{"acme"}}, // a fellow member
		{"dana", "bob", []string{"acme"}},
		{"owen", "bob", []string{"acme"}},
		{"bob", "bob", []string{"acme"}},
		{"erin", "owen", nil},
	} {
		q := fmt.Sprintf(`{ user(login: %q) { organizations(first: 10) { nodes { login } } } }`, tc.user)
		got := f.list(tc.viewer, q, "login", "user", "organizations", "nodes")
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%s asking about %s: %v, want %v", tc.viewer, tc.user, got, tc.want)
		}
	}
}
