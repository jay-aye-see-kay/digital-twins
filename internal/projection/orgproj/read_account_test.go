package orgproj_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

func TestAccountLookups(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Name: new("Bob B"), Email: new("bob@example.test")})
	rd := orgproj.NewReader(w.proj)

	bob, err := rd.User(ctx, "BOB")
	if err != nil || bob.Login != "bob" || bob.Kind != orgproj.KindUser || *bob.Name != "Bob B" || *bob.Email != "bob@example.test" {
		t.Errorf("User(BOB) = %+v, %v", bob, err)
	}
	if bob.Description != nil || bob.Location != nil || !bob.UpdatedAt.After(bob.CreatedAt) {
		t.Errorf("an unset field is nil, and the profile change bumped updated_at: %+v", bob)
	}
	if _, err := rd.User(ctx, "acme"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("an organisation is no user: %v", err)
	}
	if o, err := rd.Owner(ctx, "ACME"); err != nil || o.Kind != orgproj.KindOrganization || o.Login != "acme" {
		t.Errorf("Owner(acme) = %+v, %v", o, err)
	}
	if o, err := rd.Owner(ctx, "bob"); err != nil || o.Kind != orgproj.KindUser {
		t.Errorf("Owner(bob) = %+v, %v", o, err)
	}
	if _, err := rd.Owner(ctx, "builder[bot]"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a bot owns nothing: %v", err)
	}

	// By ID, in the one ID space of users and organisations, and the bot's own.
	if a, err := rd.AccountByID(ctx, bob.ID, orgproj.KindOrganization, orgproj.KindUser); err != nil || a.Login != "bob" {
		t.Errorf("AccountByID(bob) = %+v, %v", a, err)
	}
	if _, err := rd.AccountByID(ctx, bob.ID, orgproj.KindOrganization); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a user's ID as an organisation: %v", err)
	}
	if _, err := rd.AccountByID(ctx, 99999, orgproj.KindUser); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("an ID nobody has: %v", err)
	}
	var bot orgproj.Account
	for id := int64(1); id < 40; id++ {
		if a, err := rd.AccountByID(ctx, id, orgproj.KindBot); err == nil {
			bot = a
		}
	}
	if bot.Login != "builder[bot]" || bot.NodeID()[:4] != "BOT_" {
		t.Errorf("the App's bot: %+v", bot)
	}
}

func TestOrgViewerFlagsAndSettings(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", TwoFactorRequired: new(true), MembersCanForkPrivateRepos: new(true)})
	rd := orgproj.NewReader(w.proj)
	for _, tc := range []struct {
		viewer        orgproj.Viewer
		member, owner bool
	}{
		{"alice", true, true}, {"bob", true, false}, {"carol", false, false}, {"builder[bot]", false, false}, {"", false, false},
	} {
		o, err := rd.Org(ctx, tc.viewer, "ACME")
		if err != nil {
			t.Fatal(err)
		}
		if o.ViewerIsMember != tc.member || o.ViewerIsOwner != tc.owner || (o.Settings != nil) != tc.owner {
			t.Errorf("%q: member %v owner %v settings %v", tc.viewer, o.ViewerIsMember, o.ViewerIsOwner, o.Settings)
		}
		if tc.owner && (!o.Settings.TwoFactorRequired || !o.Settings.MembersCanForkPrivateRepos) {
			t.Errorf("alice's settings: %+v", *o.Settings)
		}
		byID, err := rd.OrgByID(ctx, tc.viewer, o.ID)
		if err != nil || byID.Login != "acme" || byID.ViewerIsOwner != tc.owner {
			t.Errorf("OrgByID: %+v, %v", byID, err)
		}
	}
	if _, err := rd.Org(ctx, "alice", "bob"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a user is no organisation: %v", err)
	}
}

func logins[T any](page projection.Paged[T], login func(T) string) []string {
	out := make([]string, 0, len(page.Items))
	for _, it := range page.Items {
		out = append(out, login(it))
	}
	return out
}

func TestMembersAndPendingMembers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	rd := orgproj.NewReader(w.proj)
	member := func(m orgproj.Member) string { return m.Login + ":" + string(m.Role) }

	for _, tc := range []struct {
		viewer orgproj.Viewer
		want   []string
	}{
		{"alice", []string{"alice:admin", "bob:member"}},
		{"bob", []string{"alice:admin", "bob:member"}},
		{"carol", nil}, // concealed memberships; carol's invitation is no membership
		{"builder[bot]", nil},
		{"", nil},
	} {
		page, err := rd.Members(ctx, tc.viewer, "acme", projection.PageArgs{Size: 10})
		if err != nil {
			t.Fatal(err)
		}
		if got := logins(page, member); !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%q sees %v, want %v", tc.viewer, got, tc.want)
		}
		wantTotal := len(tc.want)
		if page.Total != wantTotal {
			t.Errorf("%q: total %d, want %d", tc.viewer, page.Total, wantTotal)
		}
	}
	// A public membership is seen by everyone, and concealing it hides it again.
	w.do("bob", orgdomain.MembershipPublicised{Org: "acme", Member: "bob"})
	page, err := rd.Members(ctx, "carol", "acme", projection.PageArgs{Size: 10})
	if err != nil || !slices.Equal(logins(page, member), []string{"bob:member"}) {
		t.Errorf("carol after bob went public: %v, %v", logins(page, member), err)
	}
	w.do("bob", orgdomain.MembershipConcealed{Org: "acme", Member: "bob"})
	if page, err = rd.Members(ctx, "carol", "acme", projection.PageArgs{Size: 10}); err != nil || page.Total != 0 {
		t.Errorf("carol after bob concealed it: %v, %v", logins(page, member), err)
	}
	// The App's bot reads concealed members with the members permission only.
	w.do("alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"members": "read"}})
	if page, err = rd.Members(ctx, "builder[bot]", "acme", projection.PageArgs{Size: 10}); err != nil || page.Total != 2 {
		t.Errorf("the bot with the members permission: %v, %v", logins(page, member), err)
	}
	if _, err := rd.Members(ctx, "alice", "nobody", projection.PageArgs{Size: 10}); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("an unknown organisation: %v", err)
	}
	if _, err := rd.Members(ctx, "alice", "bob", projection.PageArgs{Size: 10}); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a user has no members: %v", err)
	}

}

func TestPendingMembers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	w.do("alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"members": "read"}})
	rd := orgproj.NewReader(w.proj)
	pending := func(a orgproj.Account) string { return a.Login }
	pp, err := rd.PendingMembers(ctx, "alice", "acme", projection.PageArgs{Size: 10})
	if err != nil || !slices.Equal(logins(pp, pending), []string{"carol"}) {
		t.Errorf("pending members for the owner: %v, %v", logins(pp, pending), err)
	}
	// A user who isn't an owner sees them too (captured: a member got a
	// connection, not an error); an App's bot without ownership doesn't
	// (believed).
	for _, v := range []orgproj.Viewer{"bob", "carol", ""} {
		if pp, err := rd.PendingMembers(ctx, v, "acme", projection.PageArgs{Size: 10}); err != nil || !slices.Equal(logins(pp, pending), []string{"carol"}) {
			t.Errorf("pending members for %q: %v, %v", v, logins(pp, pending), err)
		}
	}
	if _, err := rd.PendingMembers(ctx, "builder[bot]", "acme", projection.PageArgs{Size: 10}); !errors.Is(err, orgproj.ErrForbidden) {
		t.Errorf("pending members for the bot: %v, want ErrForbidden", err)
	}
}

func TestCollaborators(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Write})
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/web", User: "bob", Permission: orgdomain.Triage})
	rd := orgproj.NewReader(w.proj)
	collab := func(c orgproj.Collaborator) string { return c.Login + ":" + string(c.Permission) }
	list := func(v orgproj.Viewer, repo string, q orgproj.CollaboratorQuery) ([]string, int, error) {
		q.Page.Size = 10
		page, err := rd.Collaborators(ctx, v, repo, q)
		return logins(page, collab), page.Total, err
	}

	// acme/api is private: alice owns the organisation, bob has base read,
	// carol is outside with write.
	for _, tc := range []struct {
		name string
		q    orgproj.CollaboratorQuery
		want []string
	}{
		{"all", orgproj.CollaboratorQuery{}, []string{"alice:admin", "bob:read", "carol:write"}},
		{"all, spelled", orgproj.CollaboratorQuery{Affiliation: orgproj.CollaboratorsAll}, []string{"alice:admin", "bob:read", "carol:write"}},
		{"direct", orgproj.CollaboratorQuery{Affiliation: orgproj.CollaboratorsDirect}, []string{"carol:write"}},
		{"outside", orgproj.CollaboratorQuery{Affiliation: orgproj.CollaboratorsOutside}, []string{"carol:write"}},
		{"login", orgproj.CollaboratorQuery{Login: "BOB"}, []string{"bob:read"}},
		{"query", orgproj.CollaboratorQuery{Query: "aro"}, []string{"carol:write"}},
	} {
		got, total, err := list("alice", "acme/api", tc.q)
		if err != nil || !slices.Equal(got, tc.want) || total != len(tc.want) {
			t.Errorf("%s: %v (total %d), %v; want %v", tc.name, got, total, err, tc.want)
		}
	}
	// A member with a direct triage grant on the public repository is a
	// direct collaborator at triage, and a member with only base read isn't one.
	if got, _, err := list("alice", "acme/web", orgproj.CollaboratorQuery{Affiliation: orgproj.CollaboratorsDirect}); err != nil || !slices.Equal(got, []string{"bob:triage"}) {
		t.Errorf("direct on web: %v, %v", got, err)
	}
	// Public read isn't collaboration: erin-like users with nothing don't appear.
	if got, _, err := list("alice", "acme/web", orgproj.CollaboratorQuery{}); err != nil || !slices.Equal(got, []string{"alice:admin", "bob:triage"}) {
		t.Errorf("all on web: %v, %v", got, err)
	}

	// Write access is needed; read is not enough, and a hidden repository is missing.
	if _, _, err := list("bob", "acme/api", orgproj.CollaboratorQuery{}); !errors.Is(err, orgproj.ErrForbidden) {
		t.Errorf("bob has read: %v, want ErrForbidden", err)
	}
	if _, _, err := list("carol", "acme/api", orgproj.CollaboratorQuery{}); err != nil {
		t.Errorf("carol has write: %v", err)
	}
	if _, _, err := list("dave", "acme/api", orgproj.CollaboratorQuery{}); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a private repository dave can't see: %v, want ErrNotFound", err)
	}
	if _, _, err := list("dave", "acme/web", orgproj.CollaboratorQuery{}); !errors.Is(err, orgproj.ErrForbidden) {
		t.Errorf("a public repository, read only: %v, want ErrForbidden", err)
	}
	if _, _, err := list("alice", "acme/nope", orgproj.CollaboratorQuery{}); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a missing repository: %v, want ErrNotFound", err)
	}
	if _, _, err := list("alice", "acme/api", orgproj.CollaboratorQuery{Affiliation: "everyone"}); !errors.Is(err, orgproj.ErrFilter) {
		t.Errorf("an unknown affiliation: %v, want ErrFilter", err)
	}
}

func TestCollaboratorsOfAUserRepository(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	collab := func(c orgproj.Collaborator) string { return c.Login + ":" + string(c.Permission) }
	list := func(v orgproj.Viewer, repo string, q orgproj.CollaboratorQuery) ([]string, error) {
		q.Page.Size = 10
		page, err := rd.Collaborators(ctx, v, repo, q)
		return logins(page, collab), err
	}
	// Its owner is listed, and nobody is an outside collaborator.
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public})
	w.do("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "bob", Permission: orgdomain.Write})
	if got, err := list("dave", "dave/tools", orgproj.CollaboratorQuery{}); err != nil || !slices.Equal(got, []string{"bob:write", "dave:admin"}) {
		t.Errorf("a user's repository: %v, %v", got, err)
	}
	if got, err := list("dave", "dave/tools", orgproj.CollaboratorQuery{Affiliation: orgproj.CollaboratorsOutside}); err != nil || len(got) != 0 {
		t.Errorf("outside collaborators of a user's repository: %v, %v", got, err)
	}
}

func TestUserOrgsAndUserRepos(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/web", User: "bob", Permission: orgdomain.Write})
	rd := orgproj.NewReader(w.proj)
	org := func(o orgproj.Org) string { return o.Login }

	page, err := rd.UserOrgs(ctx, "bob", "bob", projection.PageArgs{Size: 10})
	if err != nil || !slices.Equal(logins(page, org), []string{"acme"}) || !page.Items[0].ViewerIsMember || page.Total != 1 {
		t.Errorf("bob's organisations: %v, %v", logins(page, org), err)
	}
	if page, err = rd.UserOrgs(ctx, "carol", "bob", projection.PageArgs{Size: 10}); err != nil || page.Total != 0 {
		t.Errorf("a concealed membership seen by an outsider: %v, %v", logins(page, org), err)
	}
	if page, err = rd.UserOrgs(ctx, "bob", "nobody", projection.PageArgs{Size: 10}); err != nil || page.Total != 0 {
		t.Errorf("an unknown user belongs to none: %v, %v", logins(page, org), err)
	}

	repo := func(r orgproj.Repo) string { return r.FullName() }
	repos, err := rd.UserRepos(ctx, "bob", "bob", orgproj.UserRepoRelation{}, orgproj.RepoQuery{Sort: orgproj.SortID, Page: first(10)})
	if err != nil || !slices.Equal(logins(repos, repo), []string{"acme/web"}) {
		t.Errorf("bob's repositories: %v, %v", logins(repos, repo), err)
	}
	// With the viewer's organisation affiliation, the repositories bob reaches
	// through the organisation too (bob: owner and collaborator or member).
	repos, err = rd.UserRepos(ctx, "bob", "bob", orgproj.UserRepoRelation{
		OwnerAffiliations:  []orgproj.Affiliation{orgproj.AffiliationOrganizationMember},
		ViewerAffiliations: []orgproj.Affiliation{orgproj.AffiliationOrganizationMember},
	}, orgproj.RepoQuery{Sort: orgproj.SortName, Page: first(10)})
	if err != nil || !slices.Equal(logins(repos, repo), []string{"acme/api", "acme/web"}) {
		t.Errorf("bob's, by organisation: %v, %v", logins(repos, repo), err)
	}
	if _, err = rd.UserRepos(ctx, "bob", "bob", orgproj.UserRepoRelation{}, orgproj.RepoQuery{Sort: "nonsense", Page: first(1)}); !errors.Is(err, orgproj.ErrSort) {
		t.Errorf("an unknown sort: %v", err)
	}
	if repos, err = rd.UserRepos(ctx, "bob", "nobody", orgproj.UserRepoRelation{}, orgproj.RepoQuery{Sort: orgproj.SortID, Page: first(10)}); err != nil || repos.Total != 0 {
		t.Errorf("an unknown user has none: %v, %v", logins(repos, repo), err)
	}
}
