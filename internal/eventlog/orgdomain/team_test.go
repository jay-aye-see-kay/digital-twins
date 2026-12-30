package orgdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

func TestTeamSlug(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"Capture shape 20261203T121125Z": "capture-shape-20261203t121125z", // captured, graphql-shape
		"My TEam Näme":                   "my-team-name",                   // teams/get-by-name's description
		"  Front--end & Ops! ":           "front-end-ops",
		"snake_case":                     "snake_case",
		"!!!":                            "",
	} {
		if got := orgdomain.TeamSlug(name); got != want {
			t.Errorf("TeamSlug(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestTeamRules: what the log refuses about teams.
func TestTeamRules(t *testing.T) {
	t.Parallel()

	w := base(t) // alice owns acme, bob is a member, carol and dave aren't
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed})
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Child", Parent: "core"})
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Grandchild", Parent: "child"})
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Hidden"}) // secret by default
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public})
	for _, c := range []struct {
		name  string
		actor string
		p     eventlog.Payload
		want  error
	}{
		{"a non-member creates a team", "carol", orgdomain.TeamCreated{Org: "acme", Name: "X"}, eventlog.ErrNotAllowed},
		{"a duplicate slug", "alice", orgdomain.TeamCreated{Org: "acme", Name: "CORE!"}, eventlog.ErrExists},
		{"a name with no slug", "alice", orgdomain.TeamCreated{Org: "acme", Name: "!!"}, eventlog.ErrInvalid},
		{"a secret team with a parent", "alice", orgdomain.TeamCreated{Org: "acme", Name: "S", Parent: "core", Privacy: orgdomain.TeamSecret}, eventlog.ErrInvalid},
		{"a child of a secret team", "alice", orgdomain.TeamCreated{Org: "acme", Name: "S", Parent: "hidden"}, eventlog.ErrInvalid},
		{"a parent in no team of this organisation", "alice", orgdomain.TeamCreated{Org: "acme", Name: "S", Parent: "nope"}, eventlog.ErrReference},
		{"a member nests under a team they don't maintain", "bob", orgdomain.TeamCreated{Org: "acme", Name: "S", Parent: "core"}, eventlog.ErrNotAllowed},
		{"a team its own parent", "alice", orgdomain.TeamChanged{Org: "acme", Team: "core", Parent: new("core")}, eventlog.ErrInvalid},
		{"a cycle through a grandchild", "alice", orgdomain.TeamChanged{Org: "acme", Team: "core", Parent: new("grandchild")}, eventlog.ErrInvalid},
		{"a team with children made secret", "alice", orgdomain.TeamChanged{Org: "acme", Team: "core", Privacy: new(orgdomain.TeamSecret)}, eventlog.ErrInvalid},
		{"a child made secret", "alice", orgdomain.TeamChanged{Org: "acme", Team: "grandchild", Privacy: new(orgdomain.TeamSecret)}, eventlog.ErrInvalid},
		{"a member who isn't the maintainer edits", "bob", orgdomain.TeamChanged{Org: "acme", Team: "core", Description: new("x")}, eventlog.ErrNotAllowed},
		{"a non-member added", "alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "core", Member: "carol", Role: orgdomain.TeamMember}, eventlog.ErrReference},
		{"a bad role", "alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "core", Member: "bob", Role: "owner"}, eventlog.ErrInvalid},
		{"another account's repository", "alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "dave/tools", Permission: orgdomain.Read}, eventlog.ErrInvalid},
		{"a missing repository", "alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/nope", Permission: orgdomain.Read}, eventlog.ErrReference},
		{"no permission", "alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/api", Permission: orgdomain.None}, eventlog.ErrInvalid},
		{"removing a repository the team hasn't", "alice", orgdomain.TeamRepoRemoved{Org: "acme", Team: "core", Repo: "acme/api"}, eventlog.ErrReference},
	} {
		if err := w.try(c.actor, c.p); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

// TestTeamPermissionsInherit pins the rule: a member's permission is the
// highest of the base permission, their direct grant and every grant of
// their teams and those teams' ancestors; it ends when they leave the
// organisation, and a deleted parent takes its children with it.
func TestTeamPermissionsInherit(t *testing.T) {
	t.Parallel()

	w := base(t) // acme/api is private; bob is a member with base read
	perm := func(login string) orgdomain.Permission {
		t.Helper()
		p, ok := w.org.Permission(login, "acme/api")
		if !ok {
			t.Fatal("no acme/api")
		}
		return p
	}
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed})
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Child", Parent: "core"})
	w.do("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "child", Member: "bob", Role: orgdomain.TeamMember})
	if got := perm("bob"); got != orgdomain.Read {
		t.Fatalf("bob before any grant: %s, want read", got)
	}
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/api", Permission: orgdomain.Maintain})
	if got := perm("bob"); got != orgdomain.Maintain {
		t.Errorf("bob through child's parent: %s, want maintain", got)
	}
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "child", Repo: "acme/api", Permission: orgdomain.Triage})
	if got := perm("bob"); got != orgdomain.Maintain {
		t.Errorf("bob with a lower grant on the child: %s, want the parent's maintain", got)
	}
	w.do("alice", orgdomain.TeamChanged{Org: "acme", Team: "child", Parent: new("")})
	if got := perm("bob"); got != orgdomain.Triage {
		t.Errorf("bob once child is top-level: %s, want triage", got)
	}
	w.do("alice", orgdomain.TeamChanged{Org: "acme", Team: "child", Parent: new("core")})
	w.do("alice", orgdomain.MemberRemoved{Org: "acme", Member: "bob"})
	if got := perm("bob"); got != orgdomain.None {
		t.Errorf("bob after leaving acme: %s, want none", got)
	}
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "bob", Role: orgdomain.RoleMember})
	w.do("bob", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"})
	if got := perm("bob"); got != orgdomain.Read {
		t.Errorf("bob back in acme: %s, want read (not back in his teams)", got)
	}
	w.do("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "child", Member: "bob", Role: orgdomain.TeamMember})
	w.do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "core"})
	if got := perm("bob"); got != orgdomain.Read {
		t.Errorf("bob once core and its child are deleted: %s, want read", got)
	}
	if err := w.try("alice", orgdomain.TeamChanged{Org: "acme", Team: "child", Description: new("x")}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("the child after its parent's deletion: %v, want it gone", err)
	}
}

// TestTeamCreationFollowsSetting: members_can_create_teams (card 066's
// setting) lets a member create a team; an owner always may.
func TestTeamCreationFollowsSetting(t *testing.T) {
	t.Parallel()

	w := base(t) // alice owns acme, bob is a member
	w.do("bob", orgdomain.TeamCreated{Org: "acme", Name: "Bobs"})
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreateTeams: new(false)})
	if err := w.try("bob", orgdomain.TeamCreated{Org: "acme", Name: "More"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a member while members can't create teams: %v, want not allowed", err)
	}
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Owners"})
}

// TestTeamAdminFollowsOrgSettings: an admin grant through a team is a
// repository admin for card 066's and 072's rules, as a direct grant is: it
// may delete the repository while members_can_delete_repositories is on.
func TestTeamAdminFollowsOrgSettings(t *testing.T) {
	t.Parallel()

	w := base(t) // alice owns acme, bob is a member with base read
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed})
	w.do("alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "core", Member: "bob", Role: orgdomain.TeamMember})
	if err := w.try("bob", orgdomain.RepoDeleted{Repo: "acme/web"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("bob below admin deletes: %v, want not allowed", err)
	}
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/web", Permission: orgdomain.Admin})
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanDeleteRepositories: new(false)})
	if err := w.try("bob", orgdomain.RepoDeleted{Repo: "acme/web"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a team admin while members can't delete: %v, want not allowed", err)
	}
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanDeleteRepositories: new(true)})
	w.do("bob", orgdomain.RepoDeleted{Repo: "acme/web"})
	if err := w.try("alice", orgdomain.TeamRepoRemoved{Org: "acme", Team: "core", Repo: "acme/web"}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("the deleted repository's team grant: %v, want it gone", err)
	}
}

// TestTeamWriteRules (card 077): a new team's maintainers and repositories,
// review assignment, and several teams given a repository at once.
func TestTeamWriteRules(t *testing.T) {
	t.Parallel()

	w := base(t) // alice owns acme, bob is a member, carol and dave aren't
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core", Privacy: orgdomain.TeamClosed, Maintainers: []string{"bob"}, Repos: []string{"acme/api"}})
	if p := w.role("bob", "acme/api"); p != orgdomain.Read {
		t.Errorf("bob through core: %s, want read", p)
	}
	w.do("bob", orgdomain.TeamChanged{Org: "acme", Team: "core", Description: new("bob maintains it")})
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Other", Privacy: orgdomain.TeamClosed})
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public})
	for _, c := range []struct {
		name  string
		actor string
		p     eventlog.Payload
		want  error
	}{
		{"a maintainer who isn't a member", "alice", orgdomain.TeamCreated{Org: "acme", Name: "X", Maintainers: []string{"carol"}}, eventlog.ErrReference},
		{"another account's repository", "alice", orgdomain.TeamCreated{Org: "acme", Name: "X", Repos: []string{"dave/tools"}}, eventlog.ErrInvalid},
		{"a member gives a repository they don't administer", "bob", orgdomain.TeamCreated{Org: "acme", Name: "X", Repos: []string{"acme/web"}}, eventlog.ErrNotAllowed},
		{"review by a member who isn't the maintainer", "bob", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "other", Enabled: true}, eventlog.ErrNotAllowed},
		{"review of no members", "alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true, MemberCount: new(0)}, eventlog.ErrInvalid},
		{"a bad algorithm", "alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true, Algorithm: "random"}, eventlog.ErrInvalid},
		{"excluding a non-member", "alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true, Excluded: []string{"carol"}}, eventlog.ErrReference},
		{"no teams", "alice", orgdomain.TeamsRepoGranted{Org: "acme", Repo: "acme/web", Permission: orgdomain.Write}, eventlog.ErrInvalid},
		{"a team twice", "alice", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"core", "Core"}, Repo: "acme/web", Permission: orgdomain.Write}, eventlog.ErrInvalid},
		{"eleven teams", "alice", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}, Repo: "acme/web", Permission: orgdomain.Write}, eventlog.ErrInvalid},
		{"a team bob doesn't maintain", "bob", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"core", "other"}, Repo: "acme/api", Permission: orgdomain.Write}, eventlog.ErrNotAllowed},
		{"a repository bob doesn't administer", "bob", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"core"}, Repo: "acme/web", Permission: orgdomain.Write}, eventlog.ErrNotAllowed},
		// A non-member is refused before the maintainers are looked at, so
		// naming a member or not gives the one refusal.
		{"a non-member names a member", "carol", orgdomain.TeamCreated{Org: "acme", Name: "X", Maintainers: []string{"bob"}}, eventlog.ErrNotAllowed},
		{"a non-member names a non-member", "carol", orgdomain.TeamCreated{Org: "acme", Name: "X", Maintainers: []string{"dave"}}, eventlog.ErrNotAllowed},
	} {
		if err := w.try(c.actor, c.p); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	w.do("alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true, Excluded: []string{"bob"}})
	w.do("alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "other", Repo: "acme/api", Permission: orgdomain.Maintain})
	// Other has maintain already and keeps it; core gets it.
	w.do("alice", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"core", "other"}, Repo: "acme/api", Permission: orgdomain.Maintain})
	if p := w.role("bob", "acme/api"); p != orgdomain.Maintain {
		t.Errorf("bob after both teams got maintain: %s, want maintain", p)
	}

	// Bob maintains core; only an owner deletes a team with its children.
	w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Core child", Parent: "core"})
	if err := w.try("bob", orgdomain.TeamDeleted{Org: "acme", Team: "core"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a maintainer deletes a team with a child: %v, want not allowed", err)
	}
	w.do("bob", orgdomain.TeamCreated{Org: "acme", Name: "Bobs"})
	w.do("bob", orgdomain.TeamDeleted{Org: "acme", Team: "bobs"})
	w.do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "core"})
}
