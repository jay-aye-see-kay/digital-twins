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

// TestTeamGrantsInherit pins the inheritance rule through the Reader, as
// both APIs read it (card 070; docs/domain.md "Teams"): a member's
// permission is the highest of the base permission, their direct grant and
// every grant of their teams and those teams' ancestors. A team's own
// repository list holds only its own grants; the permission check and the
// collaborators' sources see the inherited ones.
func TestTeamGrantsInherit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, rd, perm := teamGrants(t)
	if got := perm("bob"); got != orgdomain.Maintain {
		t.Errorf("bob through child's parent: %s, want maintain", got)
	}
	child, err := rd.Team(ctx, "bob", "acme", "child")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := rd.TeamRepoPermission(ctx, "bob", child, "acme/api"); err != nil || p != orgdomain.Maintain {
		t.Errorf("child's permission on acme/api: %s, %v; want its parent's maintain", p, err)
	}
	if page, err := rd.TeamRepos(ctx, "bob", child, projection.PageArgs{Size: 10}); err != nil || len(page.Items) != 0 {
		t.Errorf("child's own repositories: %v, %v; want none", page.Items, err)
	}
	collabs, err := rd.Collaborators(ctx, "alice", "acme/api", orgproj.CollaboratorQuery{Login: "bob", Page: projection.PageArgs{Size: 10}})
	if err != nil || len(collabs.Items) != 1 {
		t.Fatalf("bob as a collaborator: %v, %v", collabs.Items, err)
	}
	core, err := rd.Team(ctx, "alice", "acme", "core")
	if err != nil {
		t.Fatal(err)
	}
	if c := collabs.Items[0]; c.Permission != orgdomain.Maintain ||
		!slices.Contains(c.Sources, orgproj.PermissionSource{Permission: orgdomain.Maintain, Team: core.ID}) {
		t.Errorf("bob's sources: %+v (%s), want core's maintain among them", c.Sources, c.Permission)
	}
}

// TestTeamGrantsFollowNesting is the rule as the nesting changes: a lower
// grant on the child doesn't lower the parent's, a top-level child loses the
// parent's, and deleting the parent deletes the child and its grants.
func TestTeamGrantsFollowNesting(t *testing.T) {
	t.Parallel()

	w, rd, perm := teamGrants(t)
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "child", Repo: "acme/api", Permission: orgdomain.Triage})
	if got := perm("bob"); got != orgdomain.Maintain {
		t.Errorf("bob with a lower grant on the child: %s, want the parent's maintain", got)
	}
	w.do("alice", orgdomain.TeamChanged{Org: "acme", Team: "child", Parent: new("")})
	if got := perm("bob"); got != orgdomain.Triage {
		t.Errorf("bob once child is top-level: %s, want triage", got)
	}
	w.do("alice", orgdomain.TeamChanged{Org: "acme", Team: "child", Parent: new("core")})
	w.do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "core"})
	if got := perm("bob"); got != orgdomain.Read {
		t.Errorf("bob once core and its child are deleted: %s, want the base read", got)
	}
	if _, err := rd.Team(context.Background(), "alice", "acme", "child"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("the child after its parent's deletion: %v, want not found", err)
	}
}

// teamGrants is the base world with core (closed) granting maintain on
// acme/api, and its child holding bob, a member with base read; perm is a
// login's permission on acme/api.
func teamGrants(t *testing.T) (*world, *orgproj.Reader, func(string) orgdomain.Permission) {
	t.Helper()
	w := newWorld(t, time.Second).base() // acme/api is private; bob is a member with base read
	rd := orgproj.NewReader(w.proj)
	perm := func(login string) orgdomain.Permission {
		t.Helper()
		p, err := rd.Permission(context.Background(), orgproj.Viewer(login), "acme/api")
		if err != nil {
			t.Fatalf("%s on acme/api: %v", login, err)
		}
		return p
	}
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed})
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Child", Parent: "core"})
	w.do("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "child", Member: "bob", Role: orgdomain.TeamMember})
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/api", Permission: orgdomain.Maintain})
	return w, rd, perm
}

// TestTeamGrantIsNotDirect pins how a team's grant sits beside the direct
// ones: it raises the permission but isn't a direct grant (card 075's
// Standing, the collaborators' direct affiliation), a lower direct grant
// doesn't lower it, and it doesn't lower a creator's direct admin (card 072's
// CreatorGrant).
func TestTeamGrantIsNotDirect(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w, rd, perm := teamGrants(t)
	standing := func(login, repo string) orgproj.Standing {
		t.Helper()
		u, err := rd.User(ctx, login)
		if err != nil {
			t.Fatal(err)
		}
		r, err := rd.Repo(ctx, orgproj.Viewer("alice"), repo)
		if err != nil {
			t.Fatal(err)
		}
		st, err := rd.Standing(ctx, r.ID, u)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := standing("bob", "acme/api"); st.Direct != orgdomain.None || !st.Member {
		t.Errorf("bob's standing through a team: %+v, want no direct grant, a member", st)
	}
	direct, err := rd.Collaborators(ctx, "alice", "acme/api", orgproj.CollaboratorQuery{
		Affiliation: orgproj.CollaboratorsDirect, Login: "bob", Page: projection.PageArgs{Size: 10},
	})
	if err != nil || len(direct.Items) != 0 {
		t.Errorf("bob among the direct collaborators: %v, %v; want not", direct.Items, err)
	}
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "bob", Permission: orgdomain.Triage})
	if st, got := standing("bob", "acme/api"), perm("bob"); st.Direct != orgdomain.Triage || got != orgdomain.Maintain {
		t.Errorf("bob with a direct triage: %s direct, %s; want triage and the team's maintain", st.Direct, got)
	}

	w.do("bob", orgdomain.RepoCreated{Owner: "acme", Name: "bobs", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/bobs", Permission: orgdomain.Read})
	got, err := rd.Permission(ctx, orgproj.Viewer("bob"), "acme/bobs")
	if st := standing("bob", "acme/bobs"); err != nil || got != orgdomain.Admin || st.Direct != orgdomain.CreatorGrant {
		t.Errorf("the creator with a team's read: %s (%v), direct %s; want admin, directly", got, err, st.Direct)
	}
}

// TestTeamWritesProject (card 077): a new team's maintainers and
// repositories, its review assignment read back (off with the defaults until
// set), several teams given a repository, and a team membership that is an
// invitation.
func TestTeamWritesProject(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base() // alice owns acme, bob is a member, carol isn't
	rd := orgproj.NewReader(w.proj)
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed, Maintainers: []string{"bob", "alice"}, Repos: []string{"acme/api"}})
	core, err := rd.Team(ctx, "alice", "acme", "core")
	if err != nil {
		t.Fatal(err)
	}
	if core.MembersCount != 2 || core.ReposCount != 1 {
		t.Errorf("core's counts: %d members, %d repositories; want 2 and 1", core.MembersCount, core.ReposCount)
	}
	if want := (orgproj.TeamReview{Algorithm: orgdomain.TeamReviewRoundRobin, MemberCount: 1, NotifyTeam: true}); core.Review != want {
		t.Errorf("review before any set: %+v, want %+v", core.Review, want)
	}
	if _, role, err := rd.TeamMembershipOf(ctx, core, "bob"); err != nil || role != orgdomain.TeamMaintainer {
		t.Errorf("bob in core: %s, %v; want maintainer", role, err)
	}
	if p, err := rd.TeamRepoPermission(ctx, "alice", core, "acme/api"); err != nil || p != orgdomain.Read {
		t.Errorf("core on acme/api: %s, %v; want read", p, err)
	}
	w.do("bob", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true, Algorithm: orgdomain.TeamReviewLoadBalance, MemberCount: new(3), NotifyTeam: new(false), Excluded: []string{"alice"}})
	if core, err = rd.Team(ctx, "alice", "acme", "core"); err != nil {
		t.Fatal(err)
	}
	if want := (orgproj.TeamReview{Enabled: true, Algorithm: orgdomain.TeamReviewLoadBalance, MemberCount: 3}); core.Review != want {
		t.Errorf("review once set: %+v, want %+v", core.Review, want)
	}
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Other", Privacy: orgdomain.TeamClosed})
	w.do("alice", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"core", "other"}, Repo: "acme/api", Permission: orgdomain.Write})
	if p, err := rd.TeamRepoPermission(ctx, "alice", core, "acme/api"); err != nil || p != orgdomain.Write {
		t.Errorf("core on acme/api after the grant: %s, %v; want write", p, err)
	}
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember, Teams: []string{"other"}})
	carol, err := rd.User(ctx, "carol")
	if err != nil {
		t.Fatal(err)
	}
	other, err := rd.Team(ctx, "alice", "acme", "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := rd.TeamInvitationTo(ctx, other, carol.ID); err != nil || !ok {
		t.Errorf("carol's invitation with other: %t, %v; want it", ok, err)
	}
	if _, ok, err := rd.TeamInvitationTo(ctx, core, carol.ID); err != nil || ok {
		t.Errorf("carol's invitation with core: %t, %v; want none", ok, err)
	}
}

// TestInvitationLimitFollowsAgeAndPlan (card 272): an organisation may make 50
// invitation changes a day, and 500 once it is more than a month old or on a
// paid plan (set-membership-for-user's description), unless the harness set a
// limit for all.
func TestInvitationLimitFollowsAgeAndPlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	org, err := rd.Org(ctx, "alice", "acme")
	if err != nil {
		t.Fatal(err)
	}
	want := func(when string, limit int) {
		t.Helper()
		if _, got, err := rd.InvitationBudget(ctx, org.ID); err != nil || got != limit {
			t.Errorf("%s: limit %d, %v; want %d", when, got, err, limit)
		}
	}
	plan := func(name string) {
		w.do(orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: name, Space: 1, PrivateRepos: 1, Seats: 5})
	}
	want("new, with no plan told", orgdomain.DefaultInvitationLimit)
	plan("team")
	want("on a paid plan", orgdomain.RaisedInvitationLimit)
	plan("free")
	want("back on the free one", orgdomain.DefaultInvitationLimit)
	month := org.CreatedAt.AddDate(0, 1, 0)
	if _, err := w.log.SetClock(month); err != nil {
		t.Fatal(err)
	}
	want("a month old to the second", orgdomain.DefaultInvitationLimit)
	if _, err := w.log.SetClock(month.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	want("more than a month old", orgdomain.RaisedInvitationLimit)
	w.do(orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{RateLimit: new(3)})
	want("with the harness's", 3)
}
