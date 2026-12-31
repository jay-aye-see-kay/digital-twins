package pkgdb_test

import (
	"errors"
	"testing"
	"time"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// randomAccess offers random writes of who may do what, about a few people, repositories,
// teams and packages, so that they meet.
type randomAccess struct{ r *rng.Source }

func pick[T any](r *rng.Source, from ...T) T { return from[r.IntN(len(from))] }

func (a randomAccess) user() string { return pick(a.r, "alice", "bob", "carol", "dave", "erin") }
func (a randomAccess) team() string { return pick(a.r, "one", "two", "three") }
func (a randomAccess) repo() string { return pick(a.r, "acme/api", "acme/ops", "bob/own", "bob/api") }
func (a randomAccess) pkg() string  { return pick(a.r, "acme/web", "acme/cli") }

func (a randomAccess) role() orgdomain.Permission {
	return pick(a.r, orgdomain.Read, orgdomain.Triage, orgdomain.Write, orgdomain.Maintain, orgdomain.Admin)
}

// app is what an installation has.
func (a randomAccess) app() (orgdomain.Selection, []string, map[string]string) {
	may := map[string]string{"metadata": "read", "contents": pick(a.r, "read", "write")}
	if a.r.IntN(2) == 0 {
		return orgdomain.SelectionAll, nil, may
	}
	return orgdomain.SelectionSelected, []string{pick(a.r, "api", "ops")}, may
}

// drafts are one write of each kind that there is to offer.
func (a randomAccess) drafts() []write.Payload {
	const org, robot = "acme", "robot"
	user, team, repo, pkg, role := a.user(), a.team(), a.repo(), a.pkg(), a.role()
	selection, repos, may := a.app()
	token := orgdomain.TokenIssued{Token: pick(a.r, "token-1", "token-2"), Login: robot + "[bot]"}
	image := pkgdomain.Container
	return []write.Payload{
		orgdomain.OrgSettingChanged{Org: org, DefaultRepositoryPermission: new(pick(a.r, orgdomain.None, role))},
		orgdomain.OrgProfileChanged{Org: org, Description: new(user)},
		orgdomain.MemberInvited{Org: org, Invitee: user, Role: pick(a.r, orgdomain.RoleMember, orgdomain.RoleMember, orgdomain.RoleAdmin), Teams: pick(a.r, nil, []string{team})},
		orgdomain.InvitationAccepted{Org: org, Invitee: user},
		orgdomain.InvitationAccepted{Org: org, Invitee: user},
		orgdomain.OrgInvitationCancelled{Org: org, Invitee: user},
		orgdomain.MemberRoleChanged{Org: org, Member: user, Role: pick(a.r, orgdomain.RoleMember, orgdomain.RoleAdmin)},
		orgdomain.OutsideCollaboratorRemoved{Org: org, User: user},
		orgdomain.MembershipPublicised{Org: org, Member: user},
		orgdomain.RepoCreated{Owner: org, Name: pick(a.r, "api", "ops"), Visibility: pick(a.r, orgdomain.Public, orgdomain.Private)},
		orgdomain.RepoCreated{Owner: "bob", Name: "own", Visibility: orgdomain.Private},
		orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"},
		orgdomain.RepoVisibilityChanged{Repo: repo, Visibility: pick(a.r, orgdomain.Public, orgdomain.Private)},
		orgdomain.RepoUnarchived{Repo: repo},
		orgdomain.RepoSettingsChanged{Repo: repo, Description: new(user)},
		orgdomain.RepoTopicsReplaced{Repo: repo, Names: []string{team}},
		orgdomain.CollaboratorAdded{Repo: repo, User: user, Permission: role},
		orgdomain.CollaboratorInvited{Repo: repo, User: user, Permission: role},
		orgdomain.CollaboratorInvitationChanged{Repo: repo, User: user, Permission: role},
		orgdomain.CollaboratorInvitationAccepted{Repo: repo, User: user},
		orgdomain.CollaboratorInvitationAccepted{Repo: repo, User: user},
		orgdomain.CollaboratorInvitationRemoved{Repo: repo, User: user},
		orgdomain.CollaboratorInvitationDeclined{Repo: repo, User: user},
		orgdomain.CollaboratorPermissionChanged{Repo: repo, User: user, Permission: role},
		orgdomain.CollaboratorRemoved{Repo: repo, User: user},
		orgdomain.TeamCreated{Org: org, Name: team, Privacy: orgdomain.TeamClosed, Parent: pick(a.r, "", a.team()), Maintainers: pick(a.r, nil, []string{user}), Repos: pick(a.r, nil, []string{"acme/api"})},
		orgdomain.TeamChanged{Org: org, Team: team, Parent: new(pick(a.r, "", a.team()))},
		orgdomain.TeamMemberAdded{Org: org, Team: team, Member: user, Role: orgdomain.TeamMember},
		orgdomain.TeamMemberRemoved{Org: org, Team: team, Member: user},
		orgdomain.TeamMemberRemoved{Org: org, Team: team, Member: user},
		orgdomain.TeamRepoAdded{Org: org, Team: team, Repo: repo, Permission: role},
		orgdomain.TeamsRepoGranted{Org: org, Teams: []string{team}, Repo: repo, Permission: role},
		orgdomain.TeamRepoRemoved{Org: org, Team: team, Repo: repo},
		orgdomain.UserUnblocked{Blocker: pick(a.r, org, "bob"), User: user},
		orgdomain.UserFollowed{Login: user, Target: "bob"},
		orgdomain.RepoStarred{Repo: repo},
		orgdomain.AppRegistered{Slug: robot, Name: "Robot", Owner: org, Webhook: pick(a.r, nil, &orgdomain.Webhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookForm})},
		orgdomain.AppInstalled{App: robot, Org: org, Selection: selection, Repos: repos, Permissions: may},
		orgdomain.AppInstallationChanged{App: robot, Org: org, Selection: selection, Repos: repos, Permissions: may},
		orgdomain.AppInstallationSuspended{App: robot, Org: org},
		orgdomain.AppInstallationUnsuspended{App: robot, Org: org},
		token, token,
		orgdomain.TokenRevoked{Token: token.Token},
		pkgtest.Image(pkg, "", pick(a.r, nil, map[string]string{v1.AnnotationSource: "https://github.com/" + repo}), []byte{byte(a.r.IntN(200))}),
		pkgdomain.PackageLinked{Kind: image, Package: pkg, Repo: repo},
		pkgdomain.PackageUnlinked{Kind: image, Package: pkg},
		pkgdomain.PackageInheritanceChanged{Kind: image, Package: pkg, Inherits: a.r.IntN(2) == 0},
		pkgdomain.PackageAccessGranted{Kind: image, Package: pkg, User: user, Role: pick(a.r, pkgdomain.RoleRead, pkgdomain.RoleAdmin)},
		pkgdomain.PackageAccessGranted{Kind: image, Package: pkg, Team: team, Role: pick(a.r, pkgdomain.RoleRead, pkgdomain.RoleWrite)},
	}
}

// rare are what the others need to be there, or takes most of it away: for one step in many.
func (a randomAccess) rare() []write.Payload {
	return []write.Payload{
		orgdomain.UserCreated{Login: "frank"},
		orgdomain.MemberRemoved{Org: "acme", Member: a.user()},
		orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: a.user()},
		orgdomain.UserBlocked{Blocker: pick(a.r, "acme", "bob"), User: a.user()},
		orgdomain.RepoArchived{Repo: a.repo()},
		orgdomain.RepoDeleted{Repo: a.repo()},
		orgdomain.TeamDeleted{Org: "acme", Team: a.team()},
		orgdomain.AppUninstalled{App: "robot", Org: "acme"},
	}
}

// beginning is acme with its members, two repositories, and a team under another.
func beginning() []write.Draft {
	var out []write.Draft
	do := func(actor string, p write.Payload) { out = append(out, write.By(actor, p)) }
	for _, u := range []string{"alice", "bob", "carol", "dave", "erin"} {
		do(u, orgdomain.UserCreated{Login: u})
	}
	do("alice", orgdomain.OrgCreated{Login: "acme"})
	for _, u := range []string{"bob", "carol", "dave"} {
		do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: u, Role: orgdomain.RoleMember})
		do(u, orgdomain.InvitationAccepted{Org: "acme", Invitee: u})
	}
	for _, name := range []string{"api", "ops"} {
		do("alice", orgdomain.RepoCreated{Owner: "acme", Name: name, Visibility: orgdomain.Private})
	}
	do("alice", orgdomain.TeamCreated{Org: "acme", Name: "one", Privacy: orgdomain.TeamClosed, Repos: []string{"acme/api"}})
	do("alice", orgdomain.TeamCreated{Org: "acme", Name: "two", Privacy: orgdomain.TeamClosed, Parent: "one", Maintainers: []string{"carol"}})
	return out
}

// besideAll is a twin, and beside it one that works out who may do what after every write.
type besideAll struct {
	t           *testing.T
	narrow, all *domainstest.State
	at          time.Time
}

func newBesideAll(t *testing.T) *besideAll {
	t.Helper()
	twin := func(always bool) *domainstest.State {
		clk, err := clock.NewManual(start())
		if err != nil {
			t.Fatal(err)
		}
		modules := domains.Modules()
		for _, m := range modules {
			for i, system := range m.Systems {
				if always && (system.Name == "permissions" || system.Name == "package_roles") {
					m.Systems[i].Runs = nil
				}
			}
		}
		return domainstest.New(t, clk, modules...)
	}
	b := &besideAll{t: t, narrow: twin(false), all: twin(true), at: start()}
	for _, d := range beginning() {
		if !b.tell(d.Actor, d.Payload) {
			t.Fatalf("the world's %s was refused", d.Payload.WriteType())
		}
	}
	return b
}

// tell offers both a write, and says whether they took it.
func (b *besideAll) tell(actor string, p write.Payload) bool {
	b.t.Helper()
	b.at = b.at.Add(time.Second)
	d := write.Draft{Actor: actor, At: b.at, Payload: p}
	_, err := b.narrow.Tell(d)
	if errors.Is(err, statedb.ErrFault) {
		b.t.Fatal(err)
	}
	if _, all := b.all.Tell(d); (err == nil) != (all == nil) {
		b.t.Fatalf("%s: %v, and where all is worked out %v", p.WriteType(), err, all)
	}
	return err == nil
}

// tellAnyone offers a write by the first who may.
func (b *besideAll) tellAnyone(p write.Payload) bool {
	b.t.Helper()
	for _, actor := range []string{"alice", "bob", "carol", "dave", "erin", "frank", "robot[bot]", orgdomain.HarnessActor} {
		if b.tell(actor, p) {
			return true
		}
	}
	return false
}

// same fails unless both say the same of who may do what.
func (b *besideAll) same(after write.Payload) {
	b.t.Helper()
	var said [2]string
	for i, w := range []*domainstest.State{b.narrow, b.all} {
		var err error
		if said[i], err = w.Rows.Dump(b.t.Context(), "repo_permissions", "package_roles"); err != nil {
			b.t.Fatal(err)
		}
	}
	if said[0] != said[1] {
		b.t.Fatalf("after a %s %+v there is\n%s\nand all the rows come to\n%s", after.WriteType(), after, said[0], said[1])
	}
}

// TestNobodyKeepsWhatWasTaken: in random worlds, who may do what in each repository and with
// each package is after every write what all the rows come to, though most writes don't work it
// out again: a second twin, which does after every write, has the same.
func TestNobodyKeepsWhatWasTaken(t *testing.T) {
	t.Parallel()
	worlds := uint64(12)
	if testing.Short() {
		worlds = 3
	}
	made := map[write.Type]bool{}
	for seed := range worlds {
		b, a := newBesideAll(t), randomAccess{rng.New(seed)}
		for range 400 {
			from := a.drafts()
			if a.r.IntN(12) == 0 {
				from = a.rare()
			}
			if p := pick(a.r, from...); b.tellAnyone(p) {
				made[p.WriteType()] = true
				b.same(p)
			}
		}
		b.narrow.Done()
		b.all.Done()
	}
	if testing.Short() {
		return
	}
	for typ, row := range writetypes.Must() {
		if row.Access && !made[typ] && typ != orgdomain.TypeRepoGenerated {
			t.Errorf("no world had a %s", typ)
		}
	}
}
