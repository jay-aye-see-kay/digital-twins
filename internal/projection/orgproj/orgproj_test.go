package orgproj_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

type world struct {
	t       *testing.T
	log     *eventlog.Log
	org     *orgdomain.Domain
	proj    *projection.Projection
	scratch *projection.Projection // rebuilt's
	clock   *clock.Clock
}

// newWorld builds a log whose clock steps by step per event, with the
// projection subscribed, as the server will.
func newWorld(t *testing.T, step time.Duration) *world {
	t.Helper()
	clk, err := clock.NewStep(start(), step)
	if err != nil {
		t.Fatal(err)
	}
	var d *orgdomain.Domain
	l, err := eventlog.New(clk, func() []eventlog.Domain {
		dom := orgdomain.New()
		if d == nil {
			d = dom // the log's own domain; later calls are dry runs
		}
		return []eventlog.Domain{dom}
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := projection.New(orgproj.New(), consistproj.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	l.Subscribe(p)
	// Reads release what the clock has reached, as the server will.
	p.Bind(func() (time.Time, error) { _, err := l.Release(); return clk.Now(), err })
	return &world{t: t, log: l, org: d, proj: p, clock: clk}
}

func (w *world) do(actor string, p eventlog.Payload) eventlog.Event {
	w.t.Helper()
	ev, err := w.log.Append(eventlog.Draft{Actor: actor, Payload: p})
	if err != nil {
		w.t.Fatalf("%s %T: %v", actor, p, err)
	}
	return ev
}

// base is alice owning acme, with bob a member, carol and dave outside,
// acme/api private, acme/web public, and the App "builder" on acme/api only.
func (w *world) base() *world {
	for _, s := range baseSteps() {
		w.do(s.actor, s.p)
	}
	return w
}

type step struct {
	actor string
	p     eventlog.Payload
}

// appSteps change the App's permissions and its installation's, then
// uninstall it and install it again on acme/web only.
func appSteps() []step {
	return []step{
		{"alice", orgdomain.AppPermissionsChanged{App: "builder", Permissions: map[string]string{"metadata": "read", "contents": "write"}}},
		{"alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}}},
		{"alice", orgdomain.AppInstallationSuspended{App: "builder", Org: "acme"}},
		{"alice", orgdomain.AppInstallationUnsuspended{App: "builder", Org: "acme"}},
		{"alice", orgdomain.AppUninstalled{App: "builder", Org: "acme"}},
		{"alice", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"web"}, Permissions: map[string]string{"contents": "write"}}},
		{"alice", orgdomain.AppRegistered{
			Slug: "hooked", Name: "Hooked", Owner: "acme", Permissions: map[string]string{"contents": "read", "pull_requests": "read"},
			Webhook: &orgdomain.Webhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookForm}, Events: []string{"pull_request", "push"},
		}},
		{"hooked[bot]", orgdomain.AppWebhookConfigured{App: "hooked", ContentType: new(orgdomain.HookJSON), Secret: new("s3cret"), InsecureSSL: new(true)}},
		{"alice", orgdomain.AppWebhookChanged{App: "hooked", Active: new(false), Events: []string{"push"}}},
	}
}

// story continues base with one event of every remaining type.
func story() []step {
	// Card 068's first, so the first key's ID is base's 11 events and four more.
	head := slices.Concat(socialSteps(), []step{
		// A member creates a repository: its admin, by a direct grant.
		{"bob", orgdomain.RepoCreated{Owner: "acme", Name: "bobs", Visibility: orgdomain.Private}},
		{"bob", orgdomain.UserProfileChanged{Login: "bob", Name: new("Bob")}},
		{"bob", orgdomain.UserTwoFactorSet{Login: "bob", Method: orgdomain.TwoFactorSMS}},
		{orgdomain.HarnessActor, orgdomain.UserFlagged{Login: "bob"}},
		{"bob", orgdomain.UserProfileChanged{Login: "bob", Company: new("Acme"), Blog: new("https://bob.example"), Hireable: new(true), Pronouns: new("he/him")}},
		{"bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic}},
		{"alice", orgdomain.OrgProfileChanged{Org: "acme", Description: new("Acme Inc")}},
		{"alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.Write), MembersCanCreateRepositories: new(false), TwoFactorRequired: new(true)}},
		{orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: "free", Space: 976562499, PrivateRepos: 10000, Seats: 5}},
		{"alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember}},
		{"carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"}},
		{"alice", orgdomain.MemberRoleChanged{Org: "acme", Member: "carol", Role: orgdomain.RoleAdmin}},
		{"bob", orgdomain.MembershipPublicised{Org: "acme", Member: "bob"}},
		{"bob", orgdomain.MembershipConcealed{Org: "acme", Member: "bob"}},
		{"alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", Description: new("the api"), HasWiki: new(false)}},
		{"alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"go", "api"}}},
		{"alice", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: orgdomain.Private}},
		{"alice", orgdomain.RepoArchived{Repo: "acme/web"}},
		{"alice", orgdomain.RepoUnarchived{Repo: "acme/web"}},
		{"dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public, AutoInit: true}},
		{"bob", orgdomain.RepoForked{Source: "dave/tools", Owner: "bob", Name: "tools"}},
		{"dave", orgdomain.RepoSettingsChanged{Repo: "dave/tools", IsTemplate: new(true)}},
		{"bob", orgdomain.RepoGenerated{Template: "dave/tools", Owner: "bob", Name: "kit", Visibility: orgdomain.Public}},
		{"alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Triage}},
		{"alice", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "dave", Permission: orgdomain.Write}},
		{"alice", orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "dave"}},
		{"alice", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "dave", Permission: orgdomain.Read}},
		{"dave", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/api", User: "dave"}},
		{"alice", orgdomain.CollaboratorInvited{Repo: "acme/web", User: "dave", Permission: orgdomain.Write}},
		{"alice", orgdomain.CollaboratorInvitationChanged{Repo: "acme/web", User: "dave", Permission: orgdomain.Maintain}},
		{"dave", orgdomain.CollaboratorInvitationDeclined{Repo: "acme/web", User: "dave"}},
		{"alice", orgdomain.CollaboratorInvited{Repo: "acme/web", User: "dave", Permission: orgdomain.Write}},
		{"alice", orgdomain.CollaboratorInvitationRemoved{Repo: "acme/web", User: "dave"}},
		{"alice", orgdomain.CollaboratorAdded{Repo: "acme/web", User: "dave", Permission: orgdomain.Maintain}},
	}, appSteps(), teamSteps(), []step{
		// A user-owned repository going private takes it away from everyone but
		// its owner and collaborators, and its public fork is unaffected.
		{"dave", orgdomain.RepoVisibilityChanged{Repo: "dave/tools", Visibility: orgdomain.Private}},
		// A fork of a private repository is private, and only its owner sees it.
		{"bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"}},
		// A repository with a collaborator, deleted: its rows go with it.
		{"alice", orgdomain.RepoCreated{Owner: "acme", Name: "scratch", Visibility: orgdomain.Private}},
		{"alice", orgdomain.CollaboratorAdded{Repo: "acme/scratch", User: "dave", Permission: orgdomain.Read}},
		{"alice", orgdomain.RepoTopicsReplaced{Repo: "acme/scratch", Names: []string{"scratch"}}},
		{"alice", orgdomain.CollaboratorInvited{Repo: "acme/scratch", User: "carol", Permission: orgdomain.Write}},
		{"alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "platform", Repo: "acme/scratch", Permission: orgdomain.Write}},
		{"dave", orgdomain.RepoStarred{Repo: "acme/scratch"}},
		{"dave", orgdomain.RepoSubscriptionSet{Repo: "acme/scratch", State: orgdomain.Subscribed}},
		{"alice", orgdomain.RepoDeleted{Repo: "acme/scratch"}},
	}, starSteps(), []step{
		// Deleting a team deletes its child teams.
		{"alice", orgdomain.TeamDeleted{Org: "acme", Team: "core"}},
		// Blocks (card 078): the organisation's takes dave's grants on its
		// repositories; dave's own takes carol's on his.
		{"alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"}},
		{"dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "carol", Permission: orgdomain.Write}},
		{"dave", orgdomain.UserBlocked{Blocker: "dave", User: "carol"}},
		{"alice", orgdomain.UserUnblocked{Blocker: "acme", User: "dave"}},
	})
	// The issue type steps' creation's sequence, after base's and head's.
	return slices.Concat(head, issueTypeSteps(int64(len(baseSteps())+len(head)+1)), repoWebhookSteps(int64(len(baseSteps())+len(head)+5)),
		orgWebhookSteps(int64(len(baseSteps())+len(head)+11)), membershipSteps(), []step{
			// Tokens: a user's own, one the harness issues for a user, and a bot's.
			{"bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}}},
			{orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "alice-token", Login: "alice", Scopes: []string{"repo"}}},
			{orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "builder-token", Login: "builder[bot]"}},
			{orgdomain.HarnessActor, orgdomain.TokenRevoked{Token: "bob-token"}},
		}, []step{{"alice", orgdomain.WorkflowPermissionsSet{Repo: "acme/api", Approve: new(false)}}}, actionsValueSteps(), profileSteps())
}

// membershipSteps are story's invitation and membership writes (card 076):
// dave invited with a team and accepting, carol invited and cancelled, an
// email invitation cancelled, dave converted to an outside collaborator (his
// team's grant becoming direct) and then removed as one, and the harness's
// invitation limit.
func membershipSteps() []step {
	return []step{
		{"alice", orgdomain.TeamCreated{Org: "acme", Name: "Ops", Privacy: orgdomain.TeamClosed}},
		{"alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "ops", Repo: "acme/api", Permission: orgdomain.Maintain}},
		{"alice", orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleMember, Teams: []string{"ops"}}},
		{"dave", orgdomain.InvitationAccepted{Org: "acme", Invitee: "dave"}},
		{"alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleAdmin}},
		{"alice", orgdomain.OrgInvitationCancelled{Org: "acme", Invitee: "carol"}},
		{"alice", orgdomain.MemberInvited{Org: "acme", Email: "erin@example.com", Role: orgdomain.RoleMember}},
		{"alice", orgdomain.OrgInvitationCancelled{Org: "acme", Email: "erin@example.com"}},
		{"alice", orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: "dave"}},
		{"alice", orgdomain.OutsideCollaboratorRemoved{Org: "acme", User: "dave"}},
		{orgdomain.HarnessActor, orgdomain.InvitationLimitsSet{RateLimit: new(10), Lifetime: new(0)}},
		{orgdomain.HarnessActor, orgdomain.WorkflowRunsSet{Repo: "acme/api"}},
		{orgdomain.HarnessActor, orgdomain.WorkflowRunsDismissed{Repo: "acme/api"}},
	}
}

// socialSteps are story's follows, keys and social accounts (card 068).
func socialSteps() []step {
	return []step{
		{"bob", orgdomain.UserFollowed{Login: "bob", Target: "alice"}},
		{"bob", orgdomain.UserFollowed{Login: "bob", Target: "acme"}},
		{"bob", orgdomain.UserUnfollowed{Login: "bob", Target: "acme"}},
		{"bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "laptop", Key: testKey}},
		{"bob", orgdomain.SSHKeyRemoved{Login: "bob", ID: 15}},
		{"bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "desk", Key: testKey, ReadOnly: true}},
		{"bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHSigning, Title: "signing", Key: testKey}},
		{"bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob"}}},
		{"bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://bob.example"}}},
		{"bob", orgdomain.SocialAccountRemoved{Login: "bob", URLs: []string{"https://x.com/bob"}}},
		{"alice", orgdomain.UserFollowed{Login: "alice", Target: "bob"}},
	}
}

// starSteps are story's stars and subscriptions (card 069): one kept, one
// taken back; a subscription changed in place and one removed.
func starSteps() []step {
	return []step{
		{"bob", orgdomain.RepoStarred{Repo: "acme/api"}},
		{"dave", orgdomain.RepoStarred{Repo: "acme/web"}},
		{"dave", orgdomain.RepoUnstarred{Repo: "acme/web"}},
		{"bob", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Ignored}},
		{"bob", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Subscribed}},
		{"dave", orgdomain.RepoSubscriptionSet{Repo: "acme/web", State: orgdomain.Subscribed}},
		{"dave", orgdomain.RepoSubscriptionSet{Repo: "acme/web", State: orgdomain.Unsubscribed}},
	}
}

// teamSteps are story's teams (card 070): a grant through a team, one
// inherited from a parent, a rename, a member leaving and coming back, and a
// secret team deleted. Carol's removal from acme takes her out of platform.
func teamSteps() []step {
	return []step{
		{"alice", orgdomain.TeamCreated{Org: "acme", Name: "Core Team", Privacy: orgdomain.TeamClosed}},
		{"alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "core-team", Member: "bob", Role: orgdomain.TeamMember}},
		{"alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core-team", Repo: "acme/api", Permission: orgdomain.Maintain}},
		{"alice", orgdomain.TeamCreated{Org: "acme", Name: "Platform", Parent: "core-team"}},
		{"alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "platform", Member: "carol", Role: orgdomain.TeamMaintainer}},
		{"carol", orgdomain.TeamRepoAdded{Org: "acme", Team: "platform", Repo: "acme/web", Permission: orgdomain.Admin}},
		{"alice", orgdomain.TeamChanged{Org: "acme", Team: "core-team", Name: new("Core"), Description: new("the core")}},
		{"alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core", Repo: "acme/web", Permission: orgdomain.Triage}},
		{"alice", orgdomain.TeamRepoRemoved{Org: "acme", Team: "core", Repo: "acme/web"}},
		{"bob", orgdomain.TeamMemberRemoved{Org: "acme", Team: "core", Member: "bob"}},
		{"alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "core", Member: "bob", Role: orgdomain.TeamMember}},
		{"alice", orgdomain.TeamCreated{Org: "acme", Name: "Secret Ops"}},
		{"alice", orgdomain.TeamDeleted{Org: "acme", Team: "secret-ops"}},
		// Card 077: review assignment, and both teams given acme/web.
		{"alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true, MemberCount: new(2), Excluded: []string{"bob"}}},
		{"alice", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"core", "platform"}, Repo: "acme/web", Permission: orgdomain.Write}},
		{"carol", orgdomain.MemberRemoved{Org: "acme", Member: "carol"}},
	}
}

func (w *world) db(ctx context.Context) projection.ReadDB {
	w.t.Helper()
	db, err := w.proj.Read(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	return db
}

func (w *world) dump() string {
	w.t.Helper()
	s, err := w.proj.Dump(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// rebuilt returns the dump of a fresh projection built from the log's events. It
// is one projection's Rebuild each time, which makes a database of its own from
// nothing: a projection apiece would only make every table twice.
func (w *world) rebuilt() string {
	w.t.Helper()
	if w.scratch == nil {
		p, err := projection.New(orgproj.New(), consistproj.New())
		if err != nil {
			w.t.Fatal(err)
		}
		w.t.Cleanup(func() {
			if err := p.Close(); err != nil {
				w.t.Error(err)
			}
		})
		w.scratch = p
	}
	if err := w.scratch.Rebuild(w.log.Events()); err != nil {
		w.t.Fatal(err)
	}
	s, err := w.scratch.Dump(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// TestEveryOrgEventTypeIsHandled: every event type the domain owns has a
// handler, and no other type has. A type two features handle fails New.
func TestEveryOrgEventTypeIsHandled(t *testing.T) {
	t.Parallel()

	handled := map[eventlog.Type]bool{}
	for _, typ := range orgproj.New().Types() {
		handled[typ] = true
	}
	for _, p := range orgdomain.New().Payloads() {
		if !handled[p.EventType()] {
			t.Errorf("no feature handles %s", p.EventType())
		}
		delete(handled, p.EventType())
	}
	for typ := range handled {
		t.Errorf("a handler for %s, which the domain doesn't own", typ)
	}
}

// TestEveryEventTypeHasABumpRule: the bump table has a row for every event
// type the domain owns and no other, each with a status and a source (card
// 013), so a new event type can't forget its updatedAt rule.
func TestEveryEventTypeHasABumpRule(t *testing.T) {
	t.Parallel()

	rules := orgproj.BumpRules()
	for _, p := range orgdomain.New().Payloads() {
		r, ok := rules[p.EventType()]
		switch {
		case !ok:
			t.Errorf("%s has no bump rule", p.EventType())
		case r.Bumps == "" || r.Source == "":
			t.Errorf("%s: rule %+v says neither what it bumps nor where it comes from", p.EventType(), r)
		case !slices.Contains([]projection.Status{projection.Known, projection.Captured, projection.Observed, projection.Believed}, r.Status):
			t.Errorf("%s: rule has status %q", p.EventType(), r.Status)
		}
		delete(rules, p.EventType())
	}
	for typ := range rules {
		t.Errorf("a bump rule for %s, which the domain doesn't own", typ)
	}
}

func TestStoryCoversEveryEventType(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second).base()
	for _, s := range story() {
		w.do(s.actor, s.p)
	}
	seen := map[eventlog.Type]bool{}
	for _, ev := range w.log.Events() {
		seen[ev.Type()] = true
	}
	for _, p := range w.org.Payloads() {
		if !seen[p.EventType()] {
			t.Errorf("no event of type %s in the story", p.EventType())
		}
	}
	if got, want := w.proj.Applied(), int64(w.log.Len()); got != want {
		t.Errorf("applied %d events, the log has %d", got, want)
	}
}

// TestIncrementalAndRebuildAgree is the key test: after every event of the
// story, the database built tick by tick is identical to one rebuilt from the
// log, and Rebuild in place gives the same again.
func TestIncrementalAndRebuildAgree(t *testing.T) {
	t.Parallel()

	for _, step := range []time.Duration{0, time.Second} {
		w := newWorld(t, step)
		steps := slices.Concat(baseSteps(), story())
		for i, s := range steps {
			w.do(s.actor, s.p)
			w.checkDerived(i+1, s.p)
			if got, want := w.dump(), w.rebuilt(); got != want {
				t.Fatalf("step %d (%T, clock step %v): incremental and rebuilt databases differ\nincremental:\n%s\nrebuilt:\n%s", i+1, s.p, step, got, want)
			}
		}
		before := w.dump()
		if err := w.proj.Rebuild(w.log.Events()); err != nil {
			t.Fatal(err)
		}
		if after := w.dump(); after != before {
			t.Errorf("Rebuild in place changed the database")
		}
	}
}

// baseSteps is base as steps, so the tests that need every intermediate state
// can replay it.
func baseSteps() []step {
	var steps []step
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		steps = append(steps, step{u, orgdomain.UserCreated{Login: u}})
	}
	return append(steps,
		step{"alice", orgdomain.OrgCreated{Login: "acme"}},
		step{"alice", orgdomain.MemberInvited{Org: "acme", Invitee: "bob", Role: orgdomain.RoleMember}},
		step{"bob", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"}},
		step{"alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private}},
		step{"alice", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public}},
		step{"alice", orgdomain.AppRegistered{Slug: "builder", Name: "Builder", Owner: "acme"}},
		step{"alice", orgdomain.AppInstalled{
			App: "builder", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"},
			Permissions: map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"},
		}},
	)
}

// TestPermissionsAgreeWithOrgdomain checks, after every event, that the
// projection's effective permission for every actor on every repository is
// what orgdomain's index says, and that a viewer reads a repository exactly
// when orgdomain says they can.
func TestPermissionsAgreeWithOrgdomain(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second)
	rd := orgproj.NewReader(w.proj)
	// Whoever there has been so far, and every repository, gone ones among them.
	actors, repos := []string{"nobody"}, []string{}
	grow := func(all []string, query string) []string {
		now, err := projection.QueryAll(ctx, w.db(ctx), str, query)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, now...)
		slices.Sort(all)
		return slices.Compact(all)
	}
	for i, s := range slices.Concat(baseSteps(), story()) {
		w.do(s.actor, s.p)
		actors = grow(actors, `SELECT login FROM actors WHERE kind IN ('User', 'Bot')`)
		repos = grow(repos, `SELECT o.login || '/' || r.name FROM repos r JOIN actors o ON o.id = r.owner_id`)
		for _, repo := range repos {
			for _, actor := range actors {
				want, exists := w.org.Permission(actor, repo)
				got, err := rd.Permission(ctx, orgproj.Viewer(actor), repo)
				switch {
				case !exists:
					if !errors.Is(err, orgproj.ErrNotFound) {
						t.Fatalf("step %d: %s reading missing %s: %v", i+1, actor, repo, err)
					}
				case !want.AtLeast(orgdomain.Read):
					if !errors.Is(err, orgproj.ErrNotFound) {
						t.Fatalf("step %d (%T): %s can't read %s per orgdomain, but the projection gave %q, %v", i+1, s.p, actor, repo, got, err)
					}
				case err != nil || got != want:
					t.Fatalf("step %d (%T): %s on %s: projection %q (%v), orgdomain %q", i+1, s.p, actor, repo, got, err, want)
				}
			}
		}
	}
}

func TestNewOrgStartsWithDefaultSettings(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second)
	w.do("alice", orgdomain.UserCreated{Login: "alice"})
	w.do("alice", orgdomain.OrgCreated{Login: "acme"})
	var got orgdomain.Settings
	w.settings(`SELECT settings FROM orgs`, &got)
	if want := orgdomain.DefaultSettings(); !reflect.DeepEqual(got, want) {
		t.Errorf("a new org's settings = %+v, want orgdomain.DefaultSettings %+v", got, want)
	}
}

// The projection's settings columns change through the events' Change
// methods, as the domain's index does, and a new repository takes its
// organisation's default branch.
func TestSettingsChange(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second)
	w.do("alice", orgdomain.UserCreated{Login: "alice"})
	w.do("alice", orgdomain.OrgCreated{Login: "acme"})
	no, trunk, policy := false, "trunk", orgdomain.PullRequestsByCollaborators
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreateRepositories: &no, DefaultRepositoryBranch: &trunk})
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Public, AutoInit: true})
	w.do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", AllowForking: &no, PullRequestCreationPolicy: &policy})

	var org orgdomain.Settings
	w.settings(`SELECT settings FROM orgs`, &org)
	want := orgdomain.DefaultSettings()
	want.MembersCanCreatePublicRepos, want.MembersCanCreatePrivateRepos, want.MembersCanCreateInternalRepos = false, false, false
	want.DefaultRepositoryBranch = trunk
	if !reflect.DeepEqual(org, want) {
		t.Errorf("org settings = %+v, want %+v", org, want)
	}
	var repo orgdomain.RepoSettings
	w.settings(`SELECT settings FROM repos`, &repo)
	wantRepo := orgdomain.DefaultRepoSettings()
	wantRepo.AllowForking, wantRepo.PullRequestCreationPolicy = false, policy
	if repo != wantRepo {
		t.Errorf("repo settings = %+v, want %+v", repo, wantRepo)
	}
	var branch string
	if err := w.db(context.Background()).QueryRowContext(context.Background(), `SELECT default_branch FROM repos`).Scan(&branch); err != nil {
		t.Fatal(err)
	}
	if branch != trunk {
		t.Errorf("default branch = %q, want the organisation's %q", branch, trunk)
	}
}

// settings reads the one settings column query selects into v.
func (w *world) settings(query string, v any) {
	w.t.Helper()
	var raw string
	if err := w.db(context.Background()).QueryRowContext(context.Background(), query).Scan(&raw); err != nil {
		w.t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		w.t.Fatal(err)
	}
}

func TestDerivedOrgState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	counts := func() (pub, priv, seats int) {
		t.Helper()
		err := w.db(ctx).QueryRowContext(ctx, `SELECT public_repos, private_repos, filled_seats FROM orgs`).Scan(&pub, &priv, &seats)
		if err != nil {
			t.Fatal(err)
		}
		return pub, priv, seats
	}
	if pub, priv, seats := counts(); pub != 1 || priv != 1 || seats != 2 {
		t.Errorf("counts after base: %d public, %d private, %d seats; want 1, 1, 2", pub, priv, seats)
	}
	w.do("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	if pub, priv, seats := counts(); pub != 0 || priv != 2 || seats != 3 {
		t.Errorf("counts after going private and inviting: %d, %d, %d; want 0, 2, 3 (a pending invitation takes a seat)", pub, priv, seats)
	}
	w.do("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"})
	w.do("bob", orgdomain.RepoForked{Source: "acme/web", Owner: "bob", Name: "web"})
	if pub, priv, seats := counts(); pub != 0 || priv != 2 || seats != 3 {
		t.Errorf("counts after a fork into bob's account: %d, %d, %d; want 0, 2, 3 (the fork isn't acme's)", pub, priv, seats)
	}
}

func TestUpdatedAtBumps(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	updated := func(table, where, val string) string {
		t.Helper()
		var s string
		if err := w.db(ctx).QueryRowContext(ctx, `SELECT updated_at FROM `+table+` WHERE `+where+` = ?`, val).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	created := updated("actors", "login_key", "acme")
	if created != "2026-01-01T00:00:04Z" {
		t.Fatalf("acme created at %s", created)
	}
	// Membership and repository creation bump nothing (open, see bump.go).
	if got := updated("actors", "login_key", "acme"); got != created {
		t.Errorf("the org's updated_at moved to %s without a profile or setting change", got)
	}
	at := w.do("alice", orgdomain.OrgProfileChanged{Org: "acme", Description: new("x")}).At
	if got := updated("actors", "login_key", "acme"); got != projection.FormatTime(at) {
		t.Errorf("org profile change: updated_at %s, want %s", got, projection.FormatTime(at))
	}
	repoCreated := updated("repos", "full_name_key", "acme/api")
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Read})
	if got := updated("repos", "full_name_key", "acme/api"); got != repoCreated {
		t.Errorf("a collaborator bumped the repository to %s", got)
	}
	at = w.do("alice", orgdomain.RepoArchived{Repo: "acme/api"}).At
	if got := updated("repos", "full_name_key", "acme/api"); got != projection.FormatTime(at) {
		t.Errorf("archive: updated_at %s, want %s", got, projection.FormatTime(at))
	}
	if got := updated("repos", "full_name_key", "acme/web"); got == projection.FormatTime(at) {
		t.Error("archiving acme/api bumped acme/web")
	}
}

func TestRepoColumnsFromEvents(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("dave", orgdomain.UserProfileChanged{Login: "dave", Name: new("Dave")})
	created := w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public, AutoInit: true, DefaultBranch: "trunk"})
	fork := w.do("bob", orgdomain.RepoForked{Source: "dave/tools", Owner: "bob", Name: "tools"})
	rd := orgproj.NewReader(w.proj)

	tools, err := rd.Repo(ctx, "bob", "Dave/Tools")
	if err != nil {
		t.Fatal(err)
	}
	if tools.ID != created.Seq || tools.NodeID() == "" || tools.IsEmpty || tools.DefaultBranch != "trunk" ||
		tools.PushedAt == nil || !tools.PushedAt.Equal(created.At.Add(orgdomain.SetupTime)) || !tools.UpdatedAt.Equal(*tools.PushedAt) || tools.Owner.Login != "dave" || tools.Owner.Kind != "User" {
		t.Errorf("dave/tools: %+v", tools)
	}
	forked, err := rd.Repo(ctx, "bob", "bob/tools")
	if err != nil {
		t.Fatal(err)
	}
	if !forked.Fork || forked.ParentID == nil || *forked.ParentID != tools.ID || forked.ID != fork.Seq ||
		forked.IsEmpty || forked.Permission != orgdomain.Admin {
		t.Errorf("bob/tools: %+v", forked)
	}
	api, err := rd.Repo(ctx, "alice", "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	// An empty repository's pushed_at is set too, when GitHub finishes
	// creating it (captured 2026-12-02).
	if !api.IsEmpty || api.PushedAt == nil || !api.PushedAt.Equal(api.CreatedAt.Add(orgdomain.SetupTime)) || api.Description != nil || api.Homepage != nil || api.DefaultBranch != "main" ||
		!api.HasIssues || !api.HasWiki || api.HasDiscussions || !api.Private() || api.Permission != orgdomain.Admin ||
		api.FullName() != "acme/api" {
		t.Errorf("acme/api: %+v", api)
	}
}

func TestViewersSeeWhatTheyMay(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Write})
	rd := orgproj.NewReader(w.proj)

	type seen struct {
		viewer orgproj.Viewer
		repo   string
		want   orgdomain.Permission // None means not found
	}
	for _, c := range []seen{
		{"alice", "acme/api", orgdomain.Admin},
		{"ALICE", "ACME/API", orgdomain.Admin},
		{"bob", "acme/api", orgdomain.Read},
		{"dave", "acme/api", orgdomain.Write},
		{"carol", "acme/api", orgdomain.None},
		{"carol", "acme/web", orgdomain.Read},
		{"", "acme/api", orgdomain.None},
		{"", "acme/web", orgdomain.Read},
		{"unknown", "acme/api", orgdomain.None},
		{"builder[bot]", "acme/api", orgdomain.Write},
		{"builder[bot]", "acme/web", orgdomain.Read},
		{"alice", "acme/missing", orgdomain.None},
	} {
		got, err := rd.Permission(ctx, c.viewer, c.repo)
		if c.want == orgdomain.None {
			if !errors.Is(err, orgproj.ErrNotFound) {
				t.Errorf("%q reading %s: %q, %v; want not found", c.viewer, c.repo, got, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q reading %s: %q, %v; want %q", c.viewer, c.repo, got, err, c.want)
		}
	}
	// A private repository and a missing one give the same error.
	_, hidden := rd.Repo(ctx, "carol", "acme/api")
	_, missing := rd.Repo(ctx, "carol", "acme/missing")
	if hidden == nil || missing == nil || strings.ReplaceAll(hidden.Error(), "acme/api", "X") != strings.ReplaceAll(missing.Error(), "acme/missing", "X") {
		t.Errorf("hidden and missing differ: %v / %v", hidden, missing)
	}
}

// TestRemovedMemberKeepsDirectGrant covers the believed rule that a removed
// member's collaboration survives, and that base access goes.
func TestRemovedMemberKeepsDirectGrant(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "bob", Permission: orgdomain.Write})
	rd := orgproj.NewReader(w.proj)
	if p, err := rd.Permission(ctx, "bob", "acme/api"); err != nil || p != orgdomain.Write {
		t.Fatalf("bob before removal: %q, %v", p, err)
	}
	w.do("alice", orgdomain.MemberRemoved{Org: "acme", Member: "bob"})
	if p, err := rd.Permission(ctx, "bob", "acme/api"); err != nil || p != orgdomain.Write {
		t.Errorf("bob after removal: %q, %v; want the direct write grant", p, err)
	}
	w.do("alice", orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "bob"})
	if _, err := rd.Permission(ctx, "bob", "acme/api"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("bob with no grant and no membership: %v; want not found", err)
	}
}

// TestRemovedCollaboratorUnstars covers the believed rule from GitHub's
// description of remove-collaborator, "Unstars the repository": the star goes,
// in the projection and in the domain (so the user can star it again once
// re-added), while their subscription stays.
func TestRemovedCollaboratorUnstars(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Read})
	w.do("dave", orgdomain.RepoStarred{Repo: "acme/api"})
	w.do("dave", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Subscribed})
	rd := orgproj.NewReader(w.proj)
	repo, err := rd.Repo(ctx, "alice", "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	counts := func() (int, int) {
		t.Helper()
		stars, subscribers, err := rd.StarCounts(ctx, repo.ID)
		if err != nil {
			t.Fatal(err)
		}
		return stars, subscribers
	}
	beforeStars, beforeSubs := counts()
	w.do("alice", orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "dave"})
	if stars, subs := counts(); stars != beforeStars-1 || subs != beforeSubs {
		t.Errorf("after removal: %d stars, %d subscribers; want %d and %d", stars, subs, beforeStars-1, beforeSubs)
	}
	if got, want := w.dump(), w.rebuilt(); got != want {
		t.Error("the incremental projection differs from a rebuild after the removal")
	}
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Read})
	w.do("dave", orgdomain.RepoStarred{Repo: "acme/api"})
}

// TestGoingPrivateTakesStars covers the believed rule from GitHub's page on
// visibility (docs/domain.md, stars and watching): a repository made private
// loses its stars and watchers, and keeps who ignores it; made public again it
// starts from none.
func TestGoingPrivateTakesStars(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("dave", orgdomain.RepoStarred{Repo: "acme/web"})
	w.do("dave", orgdomain.RepoSubscriptionSet{Repo: "acme/web", State: orgdomain.Ignored})
	w.do("bob", orgdomain.RepoSubscriptionSet{Repo: "acme/web", State: orgdomain.Subscribed})
	rd := orgproj.NewReader(w.proj)
	repo, err := rd.Repo(ctx, "alice", "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	if stars, subs, err := rd.StarCounts(ctx, repo.ID); err != nil || stars == 0 || subs == 0 {
		t.Fatalf("before: %d stars, %d subscribers, %v", stars, subs, err)
	}
	for _, v := range []orgdomain.Visibility{orgdomain.Private, orgdomain.Public} {
		w.do("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: v})
		if stars, subs, err := rd.StarCounts(ctx, repo.ID); err != nil || stars != 0 || subs != 0 {
			t.Errorf("made %s: %d stars, %d subscribers, %v", v, stars, subs, err)
		}
	}
	if s, err := rd.ViewerSubscription(ctx, "dave", "acme/web"); err != nil || s == nil {
		t.Errorf("dave's ignoring: %v, %v; want it kept", s, err)
	}
	w.do("dave", orgdomain.RepoStarred{Repo: "acme/web"}) // the domain has forgotten his star
	if got, want := w.dump(), w.rebuilt(); got != want {
		t.Errorf("the rebuilt projection differs:\n%s\nwant:\n%s", got, want)
	}
}

// TestBlockTakesStars covers the believed rule from card 078 (docs/domain.md
// Blocks): an organisation's block takes the user's stars and watches on its
// repositories, and refuses new ones until it is lifted.
func TestBlockTakesStars(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("dave", orgdomain.RepoStarred{Repo: "acme/web"})
	w.do("dave", orgdomain.RepoSubscriptionSet{Repo: "acme/web", State: orgdomain.Ignored})
	rd := orgproj.NewReader(w.proj)
	repo, err := rd.Repo(ctx, "alice", "acme/web")
	if err != nil {
		t.Fatal(err)
	}
	stars, _, err := rd.StarCounts(ctx, repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"})
	if after, _, err := rd.StarCounts(ctx, repo.ID); err != nil || after != stars-1 {
		t.Errorf("stars after the block: %d, %v; want %d", after, err, stars-1)
	}
	if s, err := rd.ViewerSubscription(ctx, "dave", "acme/web"); err != nil || s != nil {
		t.Errorf("dave's subscription after the block: %v, %v; want none", s, err)
	}
	if got, want := w.dump(), w.rebuilt(); got != want {
		t.Error("the incremental projection differs from a rebuild after the block")
	}
	for _, p := range []eventlog.Payload{
		orgdomain.RepoStarred{Repo: "acme/web"},
		orgdomain.RepoSubscriptionSet{Repo: "acme/web", State: orgdomain.Subscribed},
	} {
		if _, err := w.log.Append(eventlog.Draft{Actor: "dave", Payload: p}); !errors.Is(err, orgdomain.ErrBlocked) {
			t.Errorf("dave's %T once blocked: %v; want ErrBlocked", p, err)
		}
	}
	w.do("alice", orgdomain.UserUnblocked{Blocker: "acme", User: "dave"})
	w.do("dave", orgdomain.RepoStarred{Repo: "acme/web"})
}

// checkDerived is an oracle independent of the systems: it recomputes the
// derived tables from orgdomain's index and from the base tables with
// different code, and compares. If the incremental and rebuilt databases
// agreed but both were wrong, this fails.
func (w *world) checkDerived(step int, p eventlog.Payload) {
	w.t.Helper()
	ctx := context.Background()
	db := w.db(ctx)
	w.checkPermissions(ctx, db, step, p)
	w.checkCounts(ctx, db, step, p)
}

func str(r *sql.Rows) (string, error) {
	var s string
	return s, r.Scan(&s) //nolint:wrapcheck // a test
}

func (w *world) checkPermissions(ctx context.Context, db projection.ReadDB, step int, p eventlog.Payload) {
	w.t.Helper()

	// repo_permissions: every user and bot against every repository, by
	// orgdomain's own answer.
	logins, err := projection.QueryAll(ctx, db, str, `SELECT login FROM actors WHERE kind IN ('User', 'Bot')`)
	if err != nil {
		w.t.Fatal(err)
	}
	repos, err := projection.QueryAll(ctx, db, str, `SELECT o.login || '/' || r.name FROM repos r JOIN actors o ON o.id = r.owner_id`)
	if err != nil {
		w.t.Fatal(err)
	}
	var want []string
	for _, repo := range repos {
		for _, login := range logins {
			perm, ok := w.org.Permission(login, repo)
			if !ok {
				w.t.Fatalf("step %d: the projection has repository %s that orgdomain doesn't", step, repo)
			}
			if perm.AtLeast(orgdomain.Read) {
				want = append(want, fmt.Sprintf("%s|%s|%s|%d", login, repo, perm, perm.Rank()))
			}
		}
	}
	got, err := projection.QueryAll(ctx, db, str, `SELECT a.login || '|' || o.login || '/' || r.name || '|' || rp.permission || '|' || rp.rank
		FROM repo_permissions rp JOIN actors a ON a.id = rp.actor_id JOIN repos r ON r.id = rp.repo_id JOIN actors o ON o.id = r.owner_id`)
	if err != nil {
		w.t.Fatal(err)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		w.t.Fatalf("step %d (%T): repo_permissions differ from orgdomain's answers\n got %v\nwant %v", step, p, got, want)
	}
}

func (w *world) checkCounts(ctx context.Context, db projection.ReadDB, step int, p eventlog.Payload) {
	w.t.Helper()
	// org counts, from the base rows, grouped in Go.
	type count struct{ pub, priv, seats int }
	counts := map[string]*count{}
	orgs, err := projection.QueryAll(ctx, db, str, `SELECT a.login FROM orgs o JOIN actors a ON a.id = o.actor_id`)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, o := range orgs {
		counts[o] = &count{}
	}
	owned, err := projection.QueryAll(ctx, db, str, `SELECT o.login || '|' || r.visibility FROM repos r JOIN actors o ON o.id = r.owner_id`)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, row := range owned {
		login, vis, _ := strings.Cut(row, "|")
		if c := counts[login]; c != nil {
			if vis == "public" {
				c.pub++
			} else {
				c.priv++
			}
		}
	}
	seats, err := projection.QueryAll(ctx, db, str, `SELECT o.login FROM memberships m JOIN actors o ON o.id = m.org_id WHERE m.state IN ('active', 'pending')`)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, login := range seats {
		counts[login].seats++
	}
	stored, err := projection.QueryAll(ctx, db, str, `SELECT a.login || '|' || o.public_repos || '|' || o.private_repos || '|' || o.filled_seats
		FROM orgs o JOIN actors a ON a.id = o.actor_id`)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, row := range stored {
		parts := strings.Split(row, "|")
		c := counts[parts[0]]
		if want := fmt.Sprintf("%s|%d|%d|%d", parts[0], c.pub, c.priv, c.seats); row != want {
			w.t.Fatalf("step %d (%T): org counts %s, recomputed %s", step, p, row, want)
		}
	}
}

func TestPrivateForkAndUserRepoVisibility(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public})
	w.do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	rd := orgproj.NewReader(w.proj)
	read := func(v orgproj.Viewer, repo string) error {
		_, err := rd.Repo(ctx, v, repo)
		return err //nolint:wrapcheck // a test
	}
	if err := read("bob", "bob/api"); err != nil {
		t.Errorf("a fork's owner can't read it: %v", err)
	}
	for _, v := range []orgproj.Viewer{"carol", "dave", "", "alice"} {
		if err := read(v, "bob/api"); !errors.Is(err, orgproj.ErrNotFound) {
			t.Errorf("%q read bob's private fork: %v", v, err)
		}
	}
	if err := read("carol", "dave/tools"); err != nil {
		t.Fatalf("a public user repository: %v", err)
	}
	w.do("dave", orgdomain.RepoVisibilityChanged{Repo: "dave/tools", Visibility: orgdomain.Private})
	for _, v := range []orgproj.Viewer{"carol", "bob", "alice", ""} {
		if err := read(v, "dave/tools"); !errors.Is(err, orgproj.ErrNotFound) {
			t.Errorf("%q read dave's now-private repository: %v", v, err)
		}
	}
	if err := read("dave", "dave/tools"); err != nil {
		t.Errorf("the owner lost their own repository: %v", err)
	}
	w.do("dave", orgdomain.RepoVisibilityChanged{Repo: "dave/tools", Visibility: orgdomain.Public})
	if err := read("", "dave/tools"); err != nil {
		t.Errorf("back to public: %v", err)
	}
}

// TestApplyFailsWhenItHitsNoRow: an update or delete that finds nothing means
// the projection and the log disagree, and must fail the tick.
func TestApplyFailsWhenItHitsNoRow(t *testing.T) {
	t.Parallel()

	at := start()
	for _, p := range []eventlog.Payload{
		orgdomain.RepoArchived{Repo: "acme/api"},
		orgdomain.RepoSettingsChanged{Repo: "acme/api", Description: new("x")},
		orgdomain.UserProfileChanged{Login: "ghost", Name: new("x")},
		orgdomain.OrgSettingChanged{Org: "ghost", TwoFactorRequired: new(true)},
		orgdomain.MemberRemoved{Org: "acme", Member: "bob"},
		orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "bob"},
		orgdomain.AppUninstalled{App: "builder", Org: "acme"},
		orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"},
	} {
		proj, err := projection.New(orgproj.New(), consistproj.New())
		if err != nil {
			t.Fatal(err)
		}
		err = proj.Observe(eventlog.Event{Seq: 1, At: at, Actor: "alice", Payload: p})
		if cerr := proj.Close(); cerr != nil {
			t.Error(cerr)
		}
		switch {
		case err == nil:
			t.Errorf("%T on an empty projection was applied", p)
		case !strings.Contains(err.Error(), "changed 0 rows") && !strings.Contains(err.Error(), "lookup found no row"):
			t.Errorf("%T: %v, want a failure for hitting no row", p, err)
		case !errors.Is(err, projection.ErrFault):
			t.Errorf("%T: %v, want ErrApply", p, err)
		}
	}
}

// repoWebhookSteps are story's repository webhook (card 251): made at sequence
// seq, edited, pinged, tested, a delivery asked for again, and deleted.
func repoWebhookSteps(seq int64) []step {
	const repo = "acme/api"
	id := orgdomain.RepoWebhookID(seq)
	hook := orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookJSON, Secret: "s3cret"}
	return []step{
		{"alice", orgdomain.RepoWebhookCreated{Repo: repo, Webhook: hook, Events: []string{"push", "pull_request"}}},
		{"alice", orgdomain.RepoWebhookEdited{Repo: repo, ID: id, Webhook: hook, Events: []string{orgdomain.AnyWebhookEvent}}},
		{"alice", orgdomain.RepoWebhookPinged{Repo: repo, ID: id}},
		{"alice", orgdomain.RepoWebhookTested{Repo: repo, ID: id}},
		{"alice", orgdomain.RepoWebhookRedeliveryRequested{Repo: repo, ID: id, Delivery: ids.Child(seq, 1)}},
		{"alice", orgdomain.RepoWebhookDeleted{Repo: repo, ID: id}},
	}
}

// orgWebhookSteps are story's organisation webhook (card 263), likewise.
func orgWebhookSteps(seq int64) []step {
	const org = "acme"
	id := orgdomain.OrgWebhookID(seq)
	hook := orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookJSON, Secret: "s3cret"}
	return []step{
		{"alice", orgdomain.OrgWebhookCreated{Org: org, Webhook: hook, Events: []string{"push", "pull_request"}}},
		{"alice", orgdomain.OrgWebhookEdited{Org: org, ID: id, Webhook: hook, Events: []string{orgdomain.AnyWebhookEvent}}},
		{"alice", orgdomain.OrgWebhookPinged{Org: org, ID: id}},
		{"alice", orgdomain.OrgWebhookRedeliveryRequested{Org: org, ID: id, Delivery: ids.Child(seq, 1)}},
		{"alice", orgdomain.OrgWebhookDeleted{Org: org, ID: id}},
	}
}

// issueTypeSteps (card 090): one type created, renamed and disabled, and
// deleted, and a default's colour changed; the creation at sequence seq.
func issueTypeSteps(seq int64) []step {
	id := orgdomain.IssueTypeID(seq)
	bug := orgdomain.DefaultIssueTypeID(acmeSeq(), 1)
	return []step{
		{"alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Description: "Big", Color: orgdomain.IssueTypePurple, Enabled: true}},
		{"alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: id, Name: new("Saga"), Description: new(""), Enabled: new(false)}},
		{"alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: bug, Color: new(orgdomain.IssueTypeOrange)}},
		{"alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: id}},
	}
}

// acmeSeq is the sequence of base's OrgCreated for acme.
func acmeSeq() int64 {
	for i, s := range baseSteps() {
		if c, ok := s.p.(orgdomain.OrgCreated); ok && c.Login == "acme" {
			return int64(i + 1)
		}
	}
	panic("base creates no acme")
}
