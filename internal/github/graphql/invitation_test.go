package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 085's invitations: Team.invitations and node(id:) of an
// OrganizationInvitation and a RepositoryInvitation, each to whom REST shows
// it (resolver_invitation.go), and no one else. Believed, as there.

// inviteFrankToEngineering has owen invite frank to acme with the
// engineering team, and dana by email with no team.
func inviteFrankToEngineering(f *fixture) {
	f.t.Helper()
	f.append(eventlog.By("owen", orgdomain.MemberInvited{Org: "acme", Invitee: "frank", Role: orgdomain.RoleAdmin, Teams: []string{"engineering"}}),
		eventlog.By("owen", orgdomain.MemberInvited{Org: "acme", Email: "new@acme.test", Role: orgdomain.RoleMember, Teams: []string{"engineering"}}))
}

const teamInvitations = `{ organization(login: "acme") { team(slug: "engineering") { invitations(first: 10) {
	totalCount edges { cursor node { id } } nodes { id createdAt email invitationSource invitationType role
	invitee { login } inviterActor { login } organization { login } } } } } }`

func TestTeamInvitations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	// Carol's invitation names no team.
	f.ask(world.Owner, teamInvitations).wantData(t, `{"organization":{"team":{"invitations":{"totalCount":0,"edges":[],"nodes":[]}}}}`)
	inviteFrankToEngineering(f)
	r := f.ask(world.Owner, teamInvitations)
	nodes := arr(lookup(r.Data, "organization", "team", "invitations", "nodes"))
	if len(r.Errors) != 0 || len(nodes) != 2 {
		t.Fatalf("owen: %s", r.Raw)
	}
	frank, email := obj(nodes[0]), obj(nodes[1])
	if !strings.HasPrefix(str(frank["id"]), "OI_") || frank["createdAt"] == nil || frank["email"] != nil ||
		frank["invitationSource"] != "MEMBER" || frank["invitationType"] != "USER" || frank["role"] != "ADMIN" ||
		str(obj(frank["invitee"])["login"]) != "frank" || str(obj(frank["inviterActor"])["login"]) != "owen" ||
		str(obj(frank["organization"])["login"]) != "acme" {
		t.Errorf("frank's invitation: %v", frank)
	}
	if email["email"] != "new@acme.test" || email["invitationType"] != "EMAIL" || email["invitee"] != nil || email["role"] != "DIRECT_MEMBER" {
		t.Errorf("the email invitation: %v", email)
	}
	// Whoever sees the team sees its invitations, as REST's
	// teams/list-pending-invitations-in-org; the App's token has members.
	for _, v := range []string{world.Alice, world.Bob, world.Dana, world.AppBot} {
		if got := f.ask(v, teamInvitations); len(got.Errors) != 0 || len(arr(lookup(got.Data, "organization", "team", "invitations", "nodes"))) != 2 {
			t.Errorf("%s: %s", v, got.Raw)
		}
	}
	// Someone who can't see the team gets no team, so no invitations: the
	// pending invitee and outsiders.
	for _, v := range []string{world.Carol, world.Frank, world.Erin} {
		f.ask(v, teamInvitations).want(t, `{"organization":{"team":null}}`)
	}
	// A token needs one of the scopes REST's list accepts.
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-gist", Login: "alice", Scopes: []string{"gist"}}))
	if r := f.ask("token:alice-gist", teamInvitations); len(r.Errors) != 1 || r.Errors[0]["type"] != typeInsufficientScopes || r.Data != nil {
		t.Errorf("a gist token: %s", r.Raw)
	}
	// The secret team's are its members' and the owners'.
	const secret = `{ organization(login: "acme") { team(slug: "security") { invitations(first: 5) { totalCount } } } }`
	f.ask(world.Dana, secret).want(t, `{"organization":{"team":null}}`)
	f.ask(world.Mia, secret).want(t, `{"organization":{"team":{"invitations":{"totalCount":0}}}}`)
}

// TestTeamInvitationsNeedTheMembersPermission: an installation token
// without members gets FORBIDDEN for a team's invitations, as for its
// members (typePermissions), and no invitation through node(id:).
func TestTeamInvitationsNeedTheMembersPermission(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	inviteFrankToEngineering(f)
	_, in := f.readerApp()
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "contents", Login: world.AppBot, Installation: in.ID, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	r := f.ask("token:contents", teamInvitations)
	if len(r.Errors) == 0 || strings.Contains(r.Raw, "frank") {
		t.Errorf("a token without members: %s", r.Raw)
	}
	id := str(lookup(f.ask(world.Owner, teamInvitations).Data, "organization", "team", "invitations", "edges", 0, "node", "id"))
	r = f.ask("token:contents", fmt.Sprintf(`{ node(id: %q) { ... on OrganizationInvitation { invitee { login } } } }`, id))
	if len(r.Errors) == 0 || strings.Contains(r.Raw, "frank") {
		t.Errorf("node(id:) for a token without members: %s", r.Raw)
	}
}

func TestOrganizationInvitationNode(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	inviteFrankToEngineering(f)
	id := str(lookup(f.ask(world.Owner, teamInvitations).Data, "organization", "team", "invitations", "edges", 0, "node", "id"))
	q := fmt.Sprintf(`{ node(id: %q) { __typename ... on OrganizationInvitation { id role invitee { login } } } }`, id)
	f.ask(world.Owner, q).want(t, fmt.Sprintf(`{"node":{"__typename":"OrganizationInvitation","id":%q,"role":"ADMIN","invitee":{"login":"frank"}}}`, id))
	// Only an owner, as REST's orgs/list-pending-invitations: not a team
	// maintainer, a member, the invitee, an outsider, nor the App's
	// installation (which isn't an owner).
	for _, v := range []string{world.Alice, world.Dana, world.Frank, world.Erin, world.AppBot} {
		f.ask(v, q).wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	// Cancelled, it's gone; an ID naming another organisation isn't found.
	_, orgID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		t.Fatal(err)
	}
	other := ids.InvitationNode(orgID+1, n)
	f.ask(world.Owner, fmt.Sprintf(`{ node(id: %q) { id } }`, other)).
		wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+other+"'.")
	f.append(eventlog.By("owen", orgdomain.OrgInvitationCancelled{Org: "acme", Invitee: "frank"}))
	f.ask(world.Owner, q).wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+id+"'.")
	f.ask(world.Owner, `{ node(id: "OI_kwA") { id } }`).wantError(t, typeNotFound, `["node"]`, "Invalid global ID template")
}

// TestRepositoryInvitationNode: a repository invitation through node(id:)
// is its repository's admins' and its invitee's, as REST's two lists; the
// invitee who can't read the private repository yet gets it as null.
func TestRepositoryInvitationNode(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/ops", User: "erin", Permission: orgdomain.Triage}),
		eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "frank", Permission: orgdomain.Write}))
	ops := repoInvitationID(f, "acme/ops", world.Erin)
	api := repoInvitationID(f, "acme/api", world.Frank)
	q := func(id string) string {
		return fmt.Sprintf(`{ node(id: %q) { __typename ... on RepositoryInvitation { id email permission permalink
			invitee { login } inviter { login } repository { nameWithOwner } } } }`, id)
	}
	want := func(id, repo, invitee, perm, repository string) string {
		return fmt.Sprintf(`{"node":{"__typename":"RepositoryInvitation","id":%q,"email":null,"permission":%q,"permalink":"https://github.com/%s/invitations",`+
			`"invitee":{"login":%q},"inviter":{"login":"owen"},"repository":%s}}`, id, perm, repo, invitee, repository)
	}
	f.ask(world.Owner, q(ops)).want(t, want(ops, "acme/ops", "erin", "TRIAGE", `{"nameWithOwner":"acme/ops"}`))
	f.ask(world.Erin, q(ops)).want(t, want(ops, "acme/ops", "erin", "TRIAGE", `null`))
	f.ask(world.Frank, q(api)).want(t, want(api, "acme/api", "frank", "WRITE", `{"nameWithOwner":"acme/api"}`))
	// Not a writer or a reader of the repository, another invitee, an
	// outsider, nor the App's installation (no administration).
	for _, c := range []struct{ v, id string }{
		{world.Alice, ops}, {world.Tom, ops}, {world.Dana, ops}, {world.Frank, ops}, {world.Erin, api},
		{world.Alice, api}, {world.Dave, api}, {world.AppBot, ops}, {world.AppBot, api},
	} {
		r := f.ask(c.v, q(c.id))
		if len(r.Errors) == 0 || strings.Contains(r.Raw, "RepositoryInvitation") {
			t.Errorf("%q on %s: %s", c.v, c.id, r.Raw)
		}
	}
	// The ID must name the invitation's repository.
	_, repoID, n, err := ids.ParseRepoNode(ops)
	if err != nil {
		t.Fatal(err)
	}
	moved := ids.RepositoryInvitationNode(repoID+1, n)
	f.ask(world.Owner, q(moved)).wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+moved+"'.")
}

// TestRepositoryInvitationsForAnApp: an installation sees a repository's
// invitations through node(id:) where it administers the repository, as the
// twin's REST repos/list-invitations has it (administration=write is admin
// on the repository: orgdomain's rule), and a token narrowed away from the
// repository doesn't.
func TestRepositoryInvitationsForAnApp(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/ops", User: "erin", Permission: orgdomain.Read}),
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "admin-app", Name: "Admin", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "admin-app", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read"}}))
	ops := repoInvitationID(f, "acme/ops", world.Erin)
	in := f.installationOn("admin-app")
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "admin-all", Login: "admin-app[bot]", Installation: in}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "admin-api", Login: "admin-app[bot]", Installation: in, Repositories: []string{"api"}}))
	q := fmt.Sprintf(`{ node(id: %q) { ... on RepositoryInvitation { invitee { login } } } }`, ops)
	f.ask("token:admin-all", q).want(t, `{"node":{"invitee":{"login":"erin"}}}`)
	f.ask("token:admin-api", q).wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+ops+"'.")
}

// repoInvitationID is the node ID of the user's invitation to the
// repository, from REST's ID as the owner sees it.
func repoInvitationID(f *fixture, repo, invitee string) string {
	f.t.Helper()
	var id string
	err := f.tw.Exclusive(func() error {
		r, err := f.tw.Reader().Repo(f.t.Context(), world.Owner, repo)
		if err != nil {
			return fmt.Errorf("repo: %w", err)
		}
		page, err := f.tw.Reader().RepoInvitations(f.t.Context(), world.Owner, repo, projection.PageArgs{Size: 10})
		if err != nil {
			return fmt.Errorf("invitations: %w", err)
		}
		for _, in := range page.Items {
			if in.Invitee.Login == invitee {
				id = ids.RepositoryInvitationNode(r.ID, in.ID)
			}
		}
		return nil
	})
	if err != nil || id == "" {
		f.t.Fatalf("%s's invitation to %s: %v", invitee, repo, err)
	}
	return id
}

// TestInvitationsNeedTheirScopesThroughNode: node(id:) and a fragment
// narrowing it skip scopeErrors' check, so the invitations check their
// token's scopes as they resolve (scopeGate), with the scopes REST's lists
// accept: a gist token is refused, one with a scope REST accepts isn't.
// Believed, as scopeGate.
func TestInvitationsNeedTheirScopesThroughNode(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	inviteFrankToEngineering(f)
	f.append(eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/ops", User: "erin", Permission: orgdomain.Triage}),
		eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-gist", Login: "owen", Scopes: []string{"gist"}}),
		eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-adminorg", Login: "owen", Scopes: []string{"admin:org"}}),
		eventlog.By("erin", orgdomain.TokenIssued{Token: "erin-gist", Login: "erin", Scopes: []string{"gist"}}),
		eventlog.By("erin", orgdomain.TokenIssued{Token: "erin-invite", Login: "erin", Scopes: []string{"repo:invite"}}))
	oi := str(lookup(f.ask(world.Owner, teamInvitations).Data, "organization", "team", "invitations", "edges", 0, "node", "id"))
	ri := repoInvitationID(f, "acme/ops", world.Erin)
	teamID := str(lookup(f.ask(world.Owner, `{ organization(login: "acme") { team(slug: "engineering") { id } } }`).Data, "organization", "team", "id"))
	gist := "['gist']"

	oiQ := fmt.Sprintf(`{ node(id: %q) { ... on OrganizationInvitation { invitee { login } } } }`, oi)
	f.ask("token:owen-gist", oiQ).wantError(t, typeInsufficientScopes, `["node"]`, scopeMessage("node", "['admin:org', 'repo']", gist))
	f.ask("token:owen-adminorg", oiQ).want(t, `{"node":{"invitee":{"login":"frank"}}}`)
	nodesQ := fmt.Sprintf(`{ nodes(ids: [%q]) { ... on OrganizationInvitation { invitee { login } } } }`, oi)
	f.ask("token:owen-gist", nodesQ).wantError(t, typeInsufficientScopes, `["nodes",0]`, scopeMessage("nodes", "['admin:org', 'repo']", gist))

	riQ := fmt.Sprintf(`{ node(id: %q) { ... on RepositoryInvitation { invitee { login } } } }`, ri)
	f.ask("token:erin-gist", riQ).wantError(t, typeInsufficientScopes, `["node"]`, scopeMessage("node", "['public_repo', 'repo', 'repo:invite']", gist))
	f.ask("token:erin-invite", riQ).want(t, `{"node":{"invitee":{"login":"erin"}}}`)
	// The repository's admin needs none, as REST's repos/list-invitations.
	f.ask("token:owen-gist", riQ).want(t, `{"node":{"invitee":{"login":"erin"}}}`)

	teamQ := fmt.Sprintf(`{ node(id: %q) { ... on Team { invitations(first: 5) { nodes { email } } } } }`, teamID)
	r := f.ask("token:owen-gist", teamQ)
	r.wantError(t, typeInsufficientScopes, `["node","invitations"]`,
		scopeMessage("invitations", "['admin:org', 'read:org', 'repo', 'user', 'write:org']", gist))
	r.wantData(t, `{"node":{"invitations":null}}`)
	f.ask("token:owen-adminorg", teamQ).want(t, `{"node":{"invitations":{"nodes":[{"email":null},{"email":"new@acme.test"}]}}}`)
}

// TestRepositoryInvitationByAnApp: an App's bot can invite a collaborator,
// but RepositoryInvitation.inviter is a User!, which the bot isn't: that one
// field is "not implemented" (and, non-null, nulls the invitation), while
// the rest of an invitation without it resolves. Believed.
func TestRepositoryInvitationByAnApp(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "builder", Name: "Builder", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read"}}))
	f.append(eventlog.Draft{Actor: "builder[bot]", Installation: f.installationOn("builder"), Payload: orgdomain.CollaboratorInvited{Repo: "acme/ops", User: "erin", Permission: orgdomain.Triage}})
	id := repoInvitationID(f, "acme/ops", world.Erin)
	f.ask(world.Owner, fmt.Sprintf(`{ node(id: %q) { ... on RepositoryInvitation { invitee { login } permission } } }`, id)).
		want(t, `{"node":{"invitee":{"login":"erin"},"permission":"TRIAGE"}}`)
	r := f.ask(world.Owner, fmt.Sprintf(`{ node(id: %q) { ... on RepositoryInvitation { inviter { login } } } }`, id))
	r.wantError(t, typeNotImplemented, `["node","inviter"]`, "not implemented: RepositoryInvitation.inviter of an App's bot")
	r.wantData(t, `{"node":null}`)
}
