package orgproj_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The reads REST needs beyond GraphQL's (read_rest.go), on the test world:
// alice owns acme, bob is a member, carol and dave are outside it, acme/api is
// private and acme/web public, and the App "builder" is installed on api.

func tenRows() projection.PageArgs { return projection.PageArgs{Size: 10} }

func pluck[T any](items []T, login func(T) string) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = login(it)
	}
	return out
}

// membershipWorld is the test world with carol invited as an admin and bob's
// membership public.
func membershipWorld(t *testing.T) (context.Context, *orgproj.Reader) {
	t.Helper()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleAdmin})
	w.do("bob", orgdomain.MembershipPublicised{Org: "acme", Member: "bob"})
	return context.Background(), orgproj.NewReader(w.proj)
}

func TestMembership(t *testing.T) {
	t.Parallel()
	ctx, rd := membershipWorld(t)

	// An owner and a member see any user's membership, pending included.
	for _, v := range []orgproj.Viewer{"alice", "bob"} {
		m, err := rd.Membership(ctx, v, "acme", "carol")
		if err != nil || m.State != orgproj.StatePending || m.Role != orgdomain.RoleAdmin || m.User.Login != "carol" || m.Org.Login != "acme" {
			t.Errorf("%s: %+v, %v", v, m, err)
		}
		if m, err := rd.Membership(ctx, v, "ACME", "BOB"); err != nil || m.State != orgproj.StateActive || !m.Public {
			t.Errorf("%s: bob %+v, %v", v, m, err)
		}
		if _, err := rd.Membership(ctx, v, "acme", "dave"); !errors.Is(err, orgproj.ErrNotFound) {
			t.Errorf("%s: a user with no membership: %v", v, err)
		}
	}
	// A non-member, a pending invitee and an anonymous caller: forbidden for a
	// user that exists, not found for one that doesn't.
	for _, v := range []orgproj.Viewer{"dave", "carol", ""} {
		if _, err := rd.Membership(ctx, v, "acme", "bob"); !errors.Is(err, orgproj.ErrForbidden) {
			t.Errorf("%q: %v", v, err)
		}
		if _, err := rd.Membership(ctx, v, "acme", "nobody"); !errors.Is(err, orgproj.ErrNotFound) {
			t.Errorf("%q, unknown user: %v", v, err)
		}
	}
	if _, err := rd.Membership(ctx, "alice", "nosuchorg", "bob"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("unknown org: %v", err)
	}
	// The App's bot, which has the members permission on its installation, sees them? It has only metadata and pull requests: no.
	if _, err := rd.Membership(ctx, "builder[bot]", "acme", "bob"); !errors.Is(err, orgproj.ErrForbidden) {
		t.Errorf("a bot without the members permission: %v", err)
	}

}

func TestMemberChecks(t *testing.T) {
	t.Parallel()
	ctx, rd := membershipWorld(t)

	// CheckMember: yes, no, or sent to the public list.
	for _, c := range []struct {
		viewer orgproj.Viewer
		user   string
		want   orgproj.MemberCheck
	}{
		{"alice", "bob", orgproj.MemberYes}, {"bob", "alice", orgproj.MemberYes}, {"alice", "carol", orgproj.MemberNo},
		{"alice", "dave", orgproj.MemberNo}, {"dave", "bob", orgproj.MemberUnseen}, {"", "bob", orgproj.MemberUnseen}, {"carol", "bob", orgproj.MemberUnseen},
	} {
		if got, err := rd.CheckMember(ctx, c.viewer, "acme", c.user); err != nil || got != c.want {
			t.Errorf("CheckMember(%q, %s) = %v, %v; want %v", c.viewer, c.user, got, err, c.want)
		}
	}
	if _, err := rd.CheckMember(ctx, "dave", "acme", "nobody"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("unknown user, for a redirected viewer: %v", err)
	}
	if pub, err := rd.IsPublicMember(ctx, "acme", "bob"); err != nil || !pub {
		t.Errorf("bob is public: %v, %v", pub, err)
	}
	for _, u := range []string{"alice", "carol", "nobody"} {
		if pub, err := rd.IsPublicMember(ctx, "acme", u); err != nil || pub {
			t.Errorf("%s is public: %v, %v", u, pub, err)
		}
	}
	if _, err := rd.IsPublicMember(ctx, "nosuchorg", "bob"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("unknown org: %v", err)
	}

	// Public members are public whoever asks (an owner included).
	pm, err := rd.PublicMembers(ctx, "acme", tenRows())
	if err != nil || !slices.Equal(pluck(pm.Items, func(m orgproj.Member) string { return m.Login }), []string{"bob"}) {
		t.Errorf("PublicMembers = %v, %v", pm.Items, err)
	}
	admins, err := rd.MembersWithRole(ctx, "alice", "acme", orgdomain.RoleAdmin, tenRows())
	if err != nil || !slices.Equal(pluck(admins.Items, func(m orgproj.Member) string { return m.Login }), []string{"alice"}) {
		t.Errorf("admins = %v, %v", admins.Items, err)
	}

}

func TestOwnMemberships(t *testing.T) {
	t.Parallel()
	ctx, rd := membershipWorld(t)

	// The user's own memberships, pending included, and by state.
	carol, _ := rd.User(ctx, "carol")
	all, err := rd.UserMemberships(ctx, carol, "", tenRows())
	if err != nil || len(all.Items) != 1 || all.Items[0].State != orgproj.StatePending || all.Items[0].Org.Login != "acme" || all.Items[0].User.Login != "carol" {
		t.Errorf("carol's memberships: %+v, %v", all.Items, err)
	}
	if got, _ := rd.UserMemberships(ctx, carol, orgproj.StateActive, tenRows()); len(got.Items) != 0 || got.Total != 0 {
		t.Errorf("active: %+v", got.Items)
	}
	if m, err := rd.OwnMembership(ctx, carol, "acme"); err != nil || m.State != orgproj.StatePending {
		t.Errorf("OwnMembership: %+v, %v", m, err)
	}
	dave, _ := rd.User(ctx, "dave")
	if _, err := rd.OwnMembership(ctx, dave, "acme"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("no membership: %v", err)
	}
	if _, err := rd.OwnMembership(ctx, carol, "bob"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a user's login is no organisation: %v", err)
	}
}

func TestInvitationsAndOutsideCollaborators(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	invite := w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Write})
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/web", User: "bob", Permission: orgdomain.Write}) // a member's grant: not outside
	rd := orgproj.NewReader(w.proj)

	inv, err := rd.Invitations(ctx, "alice", "acme", "", tenRows())
	if err != nil || len(inv.Items) != 1 {
		t.Fatalf("Invitations = %+v, %v", inv.Items, err)
	}
	if i := inv.Items[0]; i.ID != invite.Seq || i.Invitee.Login != "carol" || i.Inviter.Login != "alice" || i.Role != orgdomain.RoleMember || !i.CreatedAt.Equal(invite.At) {
		t.Errorf("invitation = %+v, want id %d at %v", i, invite.Seq, invite.At)
	}
	if got, _ := rd.Invitations(ctx, "alice", "acme", orgdomain.RoleAdmin, tenRows()); len(got.Items) != 0 {
		t.Errorf("role filter: %+v", got.Items)
	}
	for _, v := range []orgproj.Viewer{"bob", "dave", "carol", "", "builder[bot]"} {
		if _, err := rd.Invitations(ctx, v, "acme", "", tenRows()); !errors.Is(err, orgproj.ErrForbidden) {
			t.Errorf("%q: %v", v, err)
		}
		if _, err := rd.OutsideCollaborators(ctx, v, "acme", orgproj.TwoFactorAll, tenRows()); !errors.Is(err, orgproj.ErrForbidden) {
			t.Errorf("%q: outside collaborators: %v", v, err)
		}
	}
	if _, err := rd.Invitations(ctx, "alice", "nosuchorg", "", tenRows()); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("unknown org: %v", err)
	}
	out, err := rd.OutsideCollaborators(ctx, "alice", "acme", orgproj.TwoFactorAll, tenRows())
	if err != nil || !slices.Equal(pluck(out.Items, func(a orgproj.Account) string { return a.Login }), []string{"dave"}) {
		t.Errorf("outside collaborators = %v, %v", out.Items, err)
	}
	// Accepting ends the invitation.
	w.do("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"})
	if got, _ := rd.Invitations(ctx, "alice", "acme", "", tenRows()); len(got.Items) != 0 {
		t.Errorf("accepted invitation still listed: %+v", got.Items)
	}
}

func TestCollaboratorPermissionRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Maintain})
	rd := orgproj.NewReader(w.proj)

	for _, c := range []struct {
		repo, login string
		want        orgdomain.Permission
	}{
		{"acme/api", "dave", orgdomain.Maintain}, {"acme/api", "alice", orgdomain.Admin}, {"acme/api", "bob", orgdomain.Read}, // base read
		{"acme/api", "carol", orgdomain.None},         // private: nothing
		{"acme/web", "carol", orgdomain.Read},         // public: read for anyone
		{"acme/web", "acme", orgdomain.None},          // an organisation is a user with none
		{"acme/api", "builder[bot]", orgdomain.Write}, // the installation's level (pull requests: write)
		{"ACME/API", "DAVE", orgdomain.Maintain},      // case-insensitive
	} {
		got, err := rd.CollaboratorPermission(ctx, "alice", c.repo, c.login)
		if err != nil || got.Permission != c.want {
			t.Errorf("%s %s: %v, %v; want %v", c.repo, c.login, got.Permission, err, c.want)
		}
	}
	if _, err := rd.CollaboratorPermission(ctx, "alice", "acme/api", "nobody"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
	if _, err := rd.CollaboratorPermission(ctx, "alice", "acme/nosuch", "bob"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("unknown repository: %v", err)
	}
	if _, err := rd.CollaboratorPermission(ctx, "bob", "acme/web", "dave"); !errors.Is(err, orgproj.ErrForbidden) {
		t.Errorf("a viewer with read: %v", err)
	}
	if _, err := rd.CollaboratorPermission(ctx, "carol", "acme/api", "dave"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a viewer who can't read it: %v", err)
	}
	// MinPermission keeps collaborators at or above a permission.
	c, err := rd.Collaborators(ctx, "alice", "acme/api", orgproj.CollaboratorQuery{MinPermission: orgdomain.Maintain, Page: tenRows()})
	if err != nil || !slices.Equal(pluck(c.Items, func(c orgproj.Collaborator) string { return c.Login }), []string{"alice", "dave"}) {
		t.Errorf("maintain and up: %+v, %v", c.Items, err)
	}
}

func TestViewerRepos(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/web", User: "dave", Permission: orgdomain.Write})
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public})
	rd := orgproj.NewReader(w.proj)
	names := func(p projection.Paged[orgproj.Repo], err error) []string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return pluck(p.Items, func(r orgproj.Repo) string { return r.FullName() })
	}
	q := func(a ...orgproj.Affiliation) orgproj.ViewerRepoQuery {
		return orgproj.ViewerRepoQuery{Sort: orgproj.SortFullName, Page: tenRows(), Affiliations: a}
	}
	const owner, collab, member = orgproj.AffiliationOwner, orgproj.AffiliationCollaborator, orgproj.AffiliationOrganizationMember
	for _, c := range []struct {
		viewer orgproj.Viewer
		aff    []orgproj.Affiliation
		want   []string
	}{
		{"dave", []orgproj.Affiliation{owner}, []string{"dave/tools"}},
		{"dave", []orgproj.Affiliation{collab}, []string{"acme/web"}}, // a direct grant on a repository they don't own
		{"dave", []orgproj.Affiliation{member}, nil},
		{"dave", []orgproj.Affiliation{owner, collab, member}, []string{"acme/web", "dave/tools"}},
		{"bob", []orgproj.Affiliation{collab}, nil}, // base read is no grant
		{"bob", []orgproj.Affiliation{member}, []string{"acme/api", "acme/web"}},
		{"alice", []orgproj.Affiliation{member}, []string{"acme/api", "acme/web"}},
		{"bob", nil, nil}, // no affiliation: nothing
		{"", []orgproj.Affiliation{owner, collab, member}, nil},
		{"nobody", []orgproj.Affiliation{owner, collab, member}, nil},
	} {
		if got := names(rd.ViewerRepos(ctx, c.viewer, q(c.aff...))); !slices.Equal(got, c.want) && (len(got) != 0 || len(c.want) != 0) {
			t.Errorf("%q %v: %v, want %v", c.viewer, c.aff, got, c.want)
		}
	}
	// Related, for type=member: owned, granted or through membership, not just public.
	related := func(v orgproj.Viewer) []string {
		return names(rd.VisibleRepos(ctx, v, orgproj.RepoQuery{Sort: orgproj.SortFullName, Filter: orgproj.RepoFilter{Related: true}, Page: tenRows()}))
	}
	if got := related("bob"); !slices.Equal(got, []string{"acme/api", "acme/web"}) {
		t.Errorf("related to bob: %v", got)
	}
	if got := related("carol"); len(got) != 0 {
		t.Errorf("related to carol: %v", got)
	}
	if got := related("dave"); !slices.Equal(got, []string{"acme/web", "dave/tools"}) {
		t.Errorf("related to dave: %v", got)
	}
	// MembershipOnly (since or before): only what membership alone reaches,
	// not a repository the viewer also collaborates on, nor their own.
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "bob", Permission: orgdomain.Write})
	mo := func(v orgproj.Viewer) []string {
		qq := q(owner, collab, member)
		qq.MembershipOnly = true
		return names(rd.ViewerRepos(ctx, v, qq))
	}
	if got := mo("bob"); !slices.Equal(got, []string{"acme/web"}) {
		t.Errorf("bob, membership only: %v", got)
	}
	if got := mo("dave"); len(got) != 0 {
		t.Errorf("dave, membership only: %v", got)
	}
}

func TestOrgLists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("dave", orgdomain.OrgCreated{Login: "dave-co"})
	w.do(orgdomain.HarnessActor, orgdomain.OrgCreated{Login: "empty"})
	rd := orgproj.NewReader(w.proj)
	// AllOrgs: in ID order, after since, with whether more follow.
	all, more, err := rd.AllOrgs(ctx, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := pluck(all, func(a orgproj.Account) string { return a.Login }); !slices.Equal(got, []string{"acme", "dave-co"}) || !more {
		t.Errorf("first two: %v, more %v", got, more)
	}
	rest, more, err := rd.AllOrgs(ctx, all[1].ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := pluck(rest, func(a orgproj.Account) string { return a.Login }); !slices.Equal(got, []string{"empty"}) || more {
		t.Errorf("after dave-co: %v, more %v", got, more)
	}
	// PublicOrgs: public memberships only, whoever asks.
	public := func(v orgproj.Viewer, user string) []string {
		t.Helper()
		p, err := rd.PublicOrgs(ctx, v, user, tenRows())
		if err != nil {
			t.Fatal(err)
		}
		return pluck(p.Items, func(o orgproj.Org) string { return o.Login })
	}
	if got := public("bob", "bob"); len(got) != 0 {
		t.Errorf("bob's, concealed: %v", got)
	}
	w.do("bob", orgdomain.MembershipPublicised{Org: "acme", Member: "bob"})
	for _, v := range []orgproj.Viewer{"", "bob", "carol"} {
		if got := public(v, "bob"); !slices.Equal(got, []string{"acme"}) {
			t.Errorf("bob's as %q: %v", v, got)
		}
	}
	if _, err := rd.PublicOrgs(ctx, "", "nobody", tenRows()); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("unknown user: %v", err)
	}
}

func TestMembersTwoFactor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	members := func(tf orgproj.TwoFactorFilter) []string {
		t.Helper()
		p, err := rd.MembersFiltered(ctx, "alice", "acme", "", tf, tenRows())
		if err != nil {
			t.Fatal(err)
		}
		return pluck(p.Items, func(m orgproj.Member) string { return m.Login + ":" + string(m.TwoFactor) })
	}
	// No event yet: off, so disabled.
	if got := members(orgproj.TwoFactorDisabled); !slices.Equal(got, []string{"alice:off", "bob:off"}) {
		t.Errorf("disabled: %v", got)
	}
	w.do("alice", orgdomain.UserTwoFactorSet{Login: "alice", Method: orgdomain.TwoFactorSecure})
	w.do("bob", orgdomain.UserTwoFactorSet{Login: "bob", Method: orgdomain.TwoFactorSMS})
	for tf, want := range map[orgproj.TwoFactorFilter][]string{
		orgproj.TwoFactorAll:      {"alice:secure", "bob:sms"},
		orgproj.TwoFactorDisabled: nil,
		orgproj.TwoFactorInsecure: {"bob:sms"},
	} {
		if got := members(tf); !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("%q: %v, want %v", tf, got, want)
		}
	}
}

func TestInstallationRepos(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)

	// The installation: builder is on api only. A public repository is
	// readable by its bot but not one it is installed on.
	p, sel, err := rd.InstallationRepos(ctx, "builder[bot]", nil, tenRows())
	if err != nil || sel != "selected" || !slices.Equal(pluck(p.Items, func(r orgproj.Repo) string { return r.FullName() }), []string{"acme/api"}) || p.Total != 1 {
		t.Errorf("InstallationRepos = %v %q, %v", p.Items, sel, err)
	}
	if _, _, err := rd.InstallationRepos(ctx, "alice", nil, tenRows()); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("a user has no installation: %v", err)
	}
	if k, err := rd.ViewerKind(ctx, "builder[bot]"); err != nil || k != orgproj.KindBot {
		t.Errorf("ViewerKind(bot) = %q, %v", k, err)
	}
	if k, _ := rd.ViewerKind(ctx, "alice"); k != orgproj.KindUser {
		t.Errorf("ViewerKind(alice) = %q", k)
	}
	if k, _ := rd.ViewerKind(ctx, ""); k != "" {
		t.Errorf("ViewerKind(anonymous) = %q", k)
	}
}

func TestOrgDetailAndCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: "free", Space: 100, PrivateRepos: 5, Seats: 2})
	w.do("dave", orgdomain.RepoForked{Source: "acme/web", Owner: "dave", Name: "web"})
	rd := orgproj.NewReader(w.proj)

	o, err := rd.Org(ctx, "alice", "acme")
	if err != nil || o.Settings == nil || o.Settings.BasePermission != orgdomain.Read || o.Member == nil || o.Member.Plan == nil ||
		*o.Member.Plan != (orgproj.Plan{Name: "free", Space: 100, PrivateRepos: 5, Seats: 2}) || o.Member.PrivateRepos != 1 || o.PublicRepos != 1 {
		t.Errorf("owner: %+v, %v", o, err)
	}
	if o.Member.FilledSeats != 2 {
		t.Errorf("filled seats = %d", o.Member.FilledSeats)
	}
	if b, _ := rd.Org(ctx, "bob", "acme"); b.Settings != nil || b.Member == nil || b.Member.Plan == nil {
		t.Errorf("member: %+v", b)
	}
	for _, v := range []orgproj.Viewer{"dave", "carol", ""} {
		if x, _ := rd.Org(ctx, v, "acme"); x.Settings != nil || x.Member != nil || x.PublicRepos != 1 {
			t.Errorf("%q: %+v", v, x)
		}
	}
	if n, err := rd.PublicRepoCount(ctx, "acme"); err != nil || n != 1 {
		t.Errorf("PublicRepoCount(acme) = %d, %v", n, err)
	}
	if n, err := rd.PublicRepoCount(ctx, "dave"); err != nil || n != 1 { // dave's fork
		t.Errorf("PublicRepoCount(dave) = %d, %v", n, err)
	}
	web, _ := rd.Repo(ctx, "alice", "acme/web")
	if n, err := rd.ForkCount(ctx, web.ID); err != nil || n != 1 {
		t.Errorf("ForkCount = %d, %v", n, err)
	}
}

// A removed member can be invited again: the row is deleted, so the primary
// key (org, user) is free, and the new invitation has its own ID, time and
// inviter. The inviter is always an owner: MemberInvited requires one.
func TestReinvitingARemovedMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	first := w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	w.do("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"})
	w.do("alice", orgdomain.MemberRemoved{Org: "acme", Member: "carol"})
	second := w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleAdmin})
	rd := orgproj.NewReader(w.proj)
	inv, err := rd.Invitations(ctx, "alice", "acme", "", tenRows())
	if err != nil || len(inv.Items) != 1 {
		t.Fatalf("Invitations = %+v, %v", inv.Items, err)
	}
	if i := inv.Items[0]; i.ID != second.Seq || i.ID == first.Seq || i.Role != orgdomain.RoleAdmin || !i.CreatedAt.Equal(second.At) || i.Inviter.Login != "alice" {
		t.Errorf("invitation %+v, want id %d (not %d)", i, second.Seq, first.Seq)
	}
	// Not an owner: refused by the log, so no invitation can have a non-owner inviter.
	if _, err := w.Tell(eventlog.Draft{Actor: "bob", Payload: orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleMember}}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a member inviting: %v", err)
	}
}
