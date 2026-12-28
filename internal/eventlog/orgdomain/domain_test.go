package orgdomain_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// secondClock stamps one second after the last event.
type secondClock struct{ next time.Time }

func (c *secondClock) Now() time.Time { return c.next }
func (c *secondClock) Advance()       { c.next = c.next.Add(time.Second) }

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

type world struct {
	t   *testing.T
	log *eventlog.Log
	org *orgdomain.Domain
}

func newWorld(t *testing.T) *world {
	t.Helper()
	var d *orgdomain.Domain
	l, err := eventlog.New(&secondClock{next: start()}, func() []eventlog.Domain {
		dom := orgdomain.New()
		if d == nil {
			d = dom // the log's own domain; later calls are dry runs
		}
		return []eventlog.Domain{dom}
	})
	if err != nil {
		t.Fatal(err)
	}
	return &world{t: t, log: l, org: d}
}

// do appends an event that must succeed.
func (w *world) do(actor string, p eventlog.Payload) eventlog.Event {
	w.t.Helper()
	ev, err := w.log.Append(eventlog.Draft{Actor: actor, Payload: p})
	if err != nil {
		w.t.Fatalf("%s %T: %v", actor, p, err)
	}
	return ev
}

// try appends an event and returns the error.
func (w *world) try(actor string, p eventlog.Payload) error {
	if _, err := w.log.Append(eventlog.Draft{Actor: actor, Payload: p}); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	return nil
}

// base is a small world: alice owns acme, bob is a member, carol and dave
// are users outside it, acme/api is private, acme/web is public, and the
// App "builder" is installed on acme/api only.
func base(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		w.do(u, orgdomain.UserCreated{Login: u})
	}
	w.do("alice", orgdomain.OrgCreated{Login: "acme"})
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "bob", Role: orgdomain.RoleMember})
	w.do("bob", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"})
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public})
	w.do("alice", orgdomain.AppRegistered{Slug: "builder", Name: "Builder", Owner: "acme"})
	w.do("alice", orgdomain.AppInstalled{
		App: "builder", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"},
		Permissions: map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"},
	})
	return w
}

type step struct {
	actor string
	p     eventlog.Payload
}

// appSteps change the App's permissions, its installation's, and uninstall it.
func appSteps() []step {
	return []step{
		{"alice", orgdomain.AppPermissionsChanged{App: "builder", Permissions: map[string]string{"metadata": "read", "contents": "read"}}},
		{"alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}}},
		{"alice", orgdomain.AppInstallationSuspended{App: "builder", Org: "acme"}},
		{"alice", orgdomain.AppInstallationUnsuspended{App: "builder", Org: "acme"}},
		{"alice", orgdomain.AppUninstalled{App: "builder", Org: "acme"}},
		{"alice", orgdomain.AppRegistered{
			Slug: "hooked", Name: "Hooked", Owner: "acme", Permissions: map[string]string{"contents": "read", "pull_requests": "read"},
			Webhook: &orgdomain.Webhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookForm}, Events: []string{"pull_request", "push"},
		}},
		{"hooked[bot]", orgdomain.AppWebhookConfigured{App: "hooked", ContentType: new(orgdomain.HookJSON), Secret: new("s3cret"), InsecureSSL: new(true)}},
		{"alice", orgdomain.AppWebhookChanged{App: "hooked", Active: new(false), Events: []string{"push"}}},
	}
}

// repoSteps are story's repositories of dave's own: created, forked, made a
// template and generated from (card 112), and one created and deleted.
func repoSteps() []step {
	return []step{
		{"dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public, AutoInit: true}},
		{"bob", orgdomain.RepoForked{Source: "dave/tools", Owner: "bob", Name: "tools"}},
		{"dave", orgdomain.RepoSettingsChanged{Repo: "dave/tools", IsTemplate: new(true)}},
		{"bob", orgdomain.RepoGenerated{Template: "dave/tools", Owner: "bob", Name: "kit", Visibility: orgdomain.Public}},
		{"dave", orgdomain.RepoCreated{Owner: "dave", Name: "scratch", Visibility: orgdomain.Public}},
		{"dave", orgdomain.RepoDeleted{Repo: "dave/scratch"}},
	}
}

// story continues base with one event of every remaining type.
func story() []step {
	head := slices.Concat([]step{
		// Card 068's first, so the key's ID is base's 11 events and four more.
		{"bob", orgdomain.UserFollowed{Login: "bob", Target: "alice"}},
		{"bob", orgdomain.UserFollowed{Login: "bob", Target: "acme"}},
		{"bob", orgdomain.UserUnfollowed{Login: "bob", Target: "acme"}},
		{"bob", orgdomain.SSHKeyAdded{Login: "bob", Use: orgdomain.SSHAuthentication, Title: "laptop", Key: testKey}},
		{"bob", orgdomain.SSHKeyRemoved{Login: "bob", ID: 15}},
		{"bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob"}}},
		{"bob", orgdomain.SocialAccountRemoved{Login: "bob", URLs: []string{"https://x.com/bob"}}},
		{"bob", orgdomain.UserProfileChanged{Login: "bob", Name: new("Bob")}},
		{"bob", orgdomain.UserTwoFactorSet{Login: "bob", Method: orgdomain.TwoFactorSMS}},
		{orgdomain.HarnessActor, orgdomain.UserFlagged{Login: "bob"}},
		{"bob", orgdomain.UserProfileChanged{Login: "bob", Company: new("Acme"), Blog: new("https://bob.example"), Hireable: new(true), Pronouns: new("he/him")}},
		{"bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic}},
		{"alice", orgdomain.OrgProfileChanged{Org: "acme", Description: new("Acme Inc")}},
		{"alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.Write), MembersCanCreateRepositories: new(false)}},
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
	}, repoSteps(), []step{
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
	}, appSteps(), []step{
		{"alice", orgdomain.TeamCreated{Org: "acme", Name: "Core Team", Privacy: orgdomain.TeamClosed}},
		{"alice", orgdomain.TeamCreated{Org: "acme", Name: "Platform", Parent: "core-team"}},
		{"alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "platform", Member: "carol", Role: orgdomain.TeamMaintainer}},
		{"alice", orgdomain.TeamRepoAdded{Org: "acme", Team: "core-team", Repo: "acme/api", Permission: orgdomain.Admin}},
		{"alice", orgdomain.TeamChanged{Org: "acme", Team: "core-team", Name: new("Core")}},
		{"alice", orgdomain.TeamMemberAdded{Org: "acme", Team: "core", Member: "bob", Role: orgdomain.TeamMember}},
		{"bob", orgdomain.TeamMemberRemoved{Org: "acme", Team: "core", Member: "bob"}},
		{"alice", orgdomain.TeamRepoRemoved{Org: "acme", Team: "core", Repo: "acme/api"}},
		// Card 077: review assignment, and both teams given acme/web.
		{"alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "platform", Enabled: true, Algorithm: orgdomain.TeamReviewLoadBalance, MemberCount: new(2), Excluded: []string{"carol"}}},
		{"alice", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"core", "platform"}, Repo: "acme/web", Permission: orgdomain.Triage}},
		{"carol", orgdomain.MemberRemoved{Org: "acme", Member: "carol"}},
		{"alice", orgdomain.TeamDeleted{Org: "acme", Team: "core"}},
		{"bob", orgdomain.RepoStarred{Repo: "acme/api"}},
		{"bob", orgdomain.RepoUnstarred{Repo: "acme/api"}},
		{"dave", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Ignored}},
		{"alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"}},
		{"alice", orgdomain.UserUnblocked{Blocker: "acme", User: "dave"}},
	})
	// base's 11 events, then head: the type's creation's sequence.
	return slices.Concat(head, issueTypeSteps(int64(11+len(head)+1)), repoWebhookSteps(int64(11+len(head)+4)), orgWebhookSteps(int64(11+len(head)+10)), membershipSteps(), tokenSteps(), profileSteps())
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

// issueTypeSteps are story's issue type writes (card 090): one created,
// renamed and disabled, and deleted, the creation at sequence seq.
func issueTypeSteps(seq int64) []step {
	id := orgdomain.IssueTypeID(seq)
	return []step{
		{"alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Color: orgdomain.IssueTypePurple, Enabled: true}},
		{"alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: id, Name: new("Saga"), Enabled: new(false)}},
		{"alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: id}},
	}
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

// tokenSteps issue tokens, a user's, the harness's and a bot's, and revoke
// one.
func tokenSteps() []step {
	return []step{
		{"alice", orgdomain.WorkflowPermissionsSet{Org: "acme", Default: new("write"), Approve: new(true)}},
		{"alice", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "region", Value: "eu"}},
		{"alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "TIER", Value: "one", Visibility: orgdomain.ActionsVisibilitySelected, SelectedRepositories: []string{"acme/api"}}},
		{"alice", orgdomain.ActionsVariableRepositoryAdded{Org: "acme", Name: "tier", Repo: "acme/web"}},
		{"alice", orgdomain.ActionsVariableRepositoryRemoved{Org: "acme", Name: "TIER", Repo: "acme/api"}},
		{"alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "TIER", NewName: new("LEVEL"), Value: new("two"), Visibility: new(orgdomain.ActionsVisibilityAll)}},
		{"alice", orgdomain.ActionsVariableDeleted{Repo: "acme/api", Name: "REGION"}},
		{"alice", orgdomain.ActionsSecretSet{Repo: "acme/api", Name: "deploy_key", Value: "hunter2"}},
		{"alice", orgdomain.ActionsSecretSet{Org: "acme", Name: "NPM_TOKEN", Value: "npm_1", Visibility: orgdomain.ActionsVisibilitySelected, SelectedRepositories: []string{"acme/api"}}},
		{"alice", orgdomain.ActionsSecretRepositoryAdded{Org: "acme", Name: "npm_token", Repo: "acme/web"}},
		{"alice", orgdomain.ActionsSecretRepositoryRemoved{Org: "acme", Name: "NPM_TOKEN", Repo: "acme/api"}},
		{"alice", orgdomain.ActionsSecretRepositoriesSet{Org: "acme", Name: "NPM_TOKEN", Repositories: []string{"acme/api"}}},
		{"alice", orgdomain.ActionsSecretDeleted{Repo: "acme/api", Name: "DEPLOY_KEY"}},
		{"alice", orgdomain.ActionsPermissionsSet{Repo: "acme/api", Enabled: new(false)}},
		{"alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposSelected, SelectedRepositories: []string{"acme/web"}}},
		{"alice", orgdomain.ActionsRepositoryEnabled{Org: "acme", Repo: "acme/api"}},
		{"alice", orgdomain.ActionsRepositoryDisabled{Org: "acme", Repo: "acme/web"}},
		{"alice", orgdomain.ActionsSettingsChanged{Org: "acme", RetentionDays: new(60), ForkApproval: new(orgdomain.ApproveAllExternal)}},
		{"bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}}},
		{orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "alice-token", Login: "alice", Scopes: []string{"repo"}}},
		{orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "builder-token", Login: "builder[bot]"}},
		{orgdomain.HarnessActor, orgdomain.TokenRevoked{Token: "bob-token"}},
	}
}

func TestEveryEventTypeAppliesAndRoundTrips(t *testing.T) {
	t.Parallel()

	w := base(t)
	for _, step := range story() {
		w.do(step.actor, step.p)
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

	var saved bytes.Buffer
	if err := w.log.Save(&saved); err != nil {
		t.Fatal(err)
	}
	loadedLog, err := eventlog.Load(bytes.NewReader(saved.Bytes()), nil, func() []eventlog.Domain { return []eventlog.Domain{orgdomain.New()} })
	if err != nil {
		t.Fatalf("load: %v\n%s", err, saved.String())
	}
	loaded := &world{t: t, log: loadedLog}
	var again bytes.Buffer
	if err := loaded.log.Save(&again); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved.Bytes(), again.Bytes()) {
		t.Error("the JSONL changed across a round trip")
	}
	if !slices.EqualFunc(w.log.Events(), loaded.log.Events(), func(a, b eventlog.Event) bool {
		return a.Seq == b.Seq && a.At.Equal(b.At) && a.Actor == b.Actor && a.Type() == b.Type()
	}) {
		t.Error("the loaded events differ from the originals")
	}
}

func TestIDsDeriveFromTheSequence(t *testing.T) {
	t.Parallel()

	build := func() (orgSeq int64, node string) {
		w := base(t)
		for _, ev := range w.log.Events() {
			if oc, ok := ev.Payload.(orgdomain.OrgCreated); ok && oc.Login == "acme" {
				return ev.Seq, ids.Node(ids.Organization, ids.Database(ev.Seq))
			}
		}
		t.Fatal("no org_created event")
		return 0, ""
	}
	seqA, nodeA := build()
	seqB, nodeB := build()
	if seqA != 5 || seqA != seqB || nodeA != nodeB {
		t.Errorf("runs gave seq %d and %d, nodes %s and %s; want seq 5 both times, identical nodes", seqA, seqB, nodeA, nodeB)
	}
	// Later entities have higher IDs, so ordering by ID is creation order.
	events := base(t).log.Events()
	for i := 1; i < len(events); i++ {
		if ids.Database(events[i].Seq) <= ids.Database(events[i-1].Seq) {
			t.Fatalf("database IDs do not rise with the sequence at event %d", events[i].Seq)
		}
	}
}

type rejection struct {
	name  string
	actor string
	p     eventlog.Payload
	want  error
}

// rejections are causes that must fail against base, with the class of error.
func rejections() []rejection {
	return slices.Concat(referenceRejections(), accountRejections(), membershipRejections(),
		repoRejections(), collaboratorRejections(), appRejections(), starRejections())
}

func referenceRejections() []rejection {
	return []rejection{
		{"unknown actor", "mallory", orgdomain.OrgProfileChanged{Org: "acme", Name: new("x")}, eventlog.ErrReference},
		{"unknown org", "alice", orgdomain.OrgProfileChanged{Org: "nope", Name: new("x")}, eventlog.ErrReference},
		{"unknown repo", "alice", orgdomain.RepoArchived{Repo: "acme/nope"}, eventlog.ErrReference},
		{"unknown collaborator", "alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "nobody", Permission: orgdomain.Read}, eventlog.ErrReference},
		{"unknown bot", "ghost[bot]", orgdomain.RepoArchived{Repo: "acme/api"}, eventlog.ErrReference},
		{"a repo reference that is not owner/name", "alice", orgdomain.RepoArchived{Repo: "acme"}, eventlog.ErrReference},
	}
}

func accountRejections() []rejection {
	return []rejection{
		{"a user can't be created by someone else", "alice", orgdomain.UserCreated{Login: "erin"}, eventlog.ErrNotAllowed},
		{"duplicate login, any case", "ALICE", orgdomain.UserCreated{Login: "ALICE"}, eventlog.ErrExists},
		{"login taken by an org", "acme", orgdomain.UserCreated{Login: "acme"}, eventlog.ErrExists},
		{"harness login is reserved", orgdomain.HarnessActor, orgdomain.UserCreated{Login: orgdomain.HarnessActor}, eventlog.ErrExists},
		{"bad login", "a--b", orgdomain.UserCreated{Login: "a--b"}, eventlog.ErrInvalid},
		{"org login taken", "bob", orgdomain.OrgCreated{Login: "alice"}, eventlog.ErrExists},
		{"a bot can't create an org", "builder[bot]", orgdomain.OrgCreated{Login: "bots-inc"}, eventlog.ErrReference},
		{"a member can't edit the org", "bob", orgdomain.OrgProfileChanged{Org: "acme", Name: new("x")}, eventlog.ErrNotAllowed},
		{"a profile change must change something", "alice", orgdomain.OrgProfileChanged{Org: "acme"}, eventlog.ErrInvalid},
		{"only you edit your profile", "alice", orgdomain.UserProfileChanged{Login: "bob", Name: new("x")}, eventlog.ErrNotAllowed},
		{"only the harness flags an account", "alice", orgdomain.UserFlagged{Login: "bob"}, eventlog.ErrNotAllowed},
		{"only a user is flagged", orgdomain.HarnessActor, orgdomain.UserFlagged{Login: "acme"}, eventlog.ErrReference},
		{"only you set your two-factor", "alice", orgdomain.UserTwoFactorSet{Login: "bob", Method: orgdomain.TwoFactorSecure}, eventlog.ErrNotAllowed},
		{"a two-factor method is known", "bob", orgdomain.UserTwoFactorSet{Login: "bob", Method: "email"}, eventlog.ErrInvalid},
		{"an org has no two-factor", "alice", orgdomain.UserTwoFactorSet{Login: "acme", Method: orgdomain.TwoFactorSecure}, eventlog.ErrReference},
		{"only you set your emails", "alice", orgdomain.UserEmailSet{Login: "bob", Email: "b@x.test", Verified: true}, eventlog.ErrNotAllowed},
		{"an email has an @", "bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob"}, eventlog.ErrInvalid},
		{"the noreply address is derived", "bob", orgdomain.UserEmailSet{Login: "bob", Email: "1+bob@users.noreply.github.com", Verified: true}, eventlog.ErrInvalid},
		{"a primary address is verified", "bob", orgdomain.UserEmailSet{Login: "bob", Email: "b@x.test", Primary: true, Visibility: orgdomain.EmailPublic}, eventlog.ErrInvalid},
		{"a primary address has a visibility", "bob", orgdomain.UserEmailSet{Login: "bob", Email: "b@x.test", Primary: true, Verified: true}, eventlog.ErrInvalid},
		{"only the primary has a visibility", "bob", orgdomain.UserEmailSet{Login: "bob", Email: "b@x.test", Visibility: orgdomain.EmailPrivate}, eventlog.ErrInvalid},
		{"a profile change changes something", "bob", orgdomain.UserProfileChanged{Login: "bob"}, eventlog.ErrInvalid},
		{"bad base permission", "alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.Triage)}, eventlog.ErrInvalid},
		{"an org setting change must change something", "alice", orgdomain.OrgSettingChanged{Org: "acme"}, eventlog.ErrInvalid},
		{"empty default repository branch", "alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryBranch: new("")}, eventlog.ErrInvalid},
		{"a user isn't an org", "alice", orgdomain.OrgSettingChanged{Org: "bob", TwoFactorRequired: new(true)}, eventlog.ErrReference},
		{"only the harness sets a plan", "alice", orgdomain.OrgPlanSet{Org: "acme", Name: "free"}, eventlog.ErrNotAllowed},
		{"a plan needs a name", orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme"}, eventlog.ErrInvalid},
	}
}

func membershipRejections() []rejection {
	return []rejection{
		{"only owners invite", "bob", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember}, eventlog.ErrNotAllowed},
		{"can't invite a member twice", "alice", orgdomain.MemberInvited{Org: "acme", Invitee: "bob", Role: orgdomain.RoleMember}, eventlog.ErrExists},
		{"can't invite a non-user", "alice", orgdomain.MemberInvited{Org: "acme", Invitee: "acme", Role: orgdomain.RoleMember}, eventlog.ErrReference},
		{"bad role", "alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: "billing_manager"}, eventlog.ErrInvalid},
		{"accept without an invitation", "carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"}, eventlog.ErrReference},
		{"accept an already accepted invitation", "bob", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"}, eventlog.ErrReference},
		{"only the invitee accepts", "alice", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"}, eventlog.ErrNotAllowed},
		{"role of a non-member", "alice", orgdomain.MemberRoleChanged{Org: "acme", Member: "carol", Role: orgdomain.RoleAdmin}, eventlog.ErrReference},
		{"the last owner can't step down", "alice", orgdomain.MemberRoleChanged{Org: "acme", Member: "alice", Role: orgdomain.RoleMember}, eventlog.ErrNotAllowed},
		{"the last owner can't leave", "alice", orgdomain.MemberRemoved{Org: "acme", Member: "alice"}, eventlog.ErrNotAllowed},
		{"a member can't remove another", "bob", orgdomain.MemberRemoved{Org: "acme", Member: "alice"}, eventlog.ErrNotAllowed},
		{"remove a non-member", "alice", orgdomain.MemberRemoved{Org: "acme", Member: "carol"}, eventlog.ErrReference},
		{"only you publicise your membership", "alice", orgdomain.MembershipPublicised{Org: "acme", Member: "bob"}, eventlog.ErrNotAllowed},
		{"a non-member can't publicise", "carol", orgdomain.MembershipPublicised{Org: "acme", Member: "carol"}, eventlog.ErrReference},
	}
}

func repoRejections() []rejection {
	return []rejection{
		{"duplicate repo, any case", "alice", orgdomain.RepoCreated{Owner: "acme", Name: "API", Visibility: orgdomain.Public}, eventlog.ErrExists},
		{"non-member creates in an org", "carol", orgdomain.RepoCreated{Owner: "acme", Name: "x", Visibility: orgdomain.Public}, eventlog.ErrNotAllowed},
		{"create in someone's account", "carol", orgdomain.RepoCreated{Owner: "dave", Name: "x", Visibility: orgdomain.Public}, eventlog.ErrNotAllowed},
		{"internal visibility is a known gap", "alice", orgdomain.RepoCreated{Owner: "acme", Name: "x", Visibility: "internal"}, eventlog.ErrInvalid},
		{"bad repo name", "alice", orgdomain.RepoCreated{Owner: "acme", Name: "a b", Visibility: orgdomain.Public}, eventlog.ErrInvalid},
		{"unknown owner", "alice", orgdomain.RepoCreated{Owner: "nobody", Name: "x", Visibility: orgdomain.Public}, eventlog.ErrReference},
		{"a member isn't a repo admin", "bob", orgdomain.RepoSettingsChanged{Repo: "acme/api", Description: new("x")}, eventlog.ErrNotAllowed},
		{"a non-member can't see to change", "carol", orgdomain.RepoSettingsChanged{Repo: "acme/api", Description: new("x")}, eventlog.ErrNotAllowed},
		{"settings must change something", "alice", orgdomain.RepoSettingsChanged{Repo: "acme/api"}, eventlog.ErrInvalid},
		{"empty default branch", "alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", DefaultBranch: new("")}, eventlog.ErrInvalid},
		{"unknown pull request creation policy", "alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", PullRequestCreationPolicy: new(orgdomain.PullRequestCreationPolicy("owners"))}, eventlog.ErrInvalid},
		{"a merge commit title GitHub doesn't offer", "alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", MergeCommitTitle: new(orgdomain.CommitBlank)}, eventlog.ErrInvalid},
		{"MERGE_MESSAGE goes only with PR_TITLE", "alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", MergeCommitMessage: new(orgdomain.CommitPRBody)}, eventlog.ErrInvalid},
		{"COMMIT_OR_PR_TITLE goes only with COMMIT_MESSAGES", "alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", SquashMergeCommitMessage: new(orgdomain.CommitBlank)}, eventlog.ErrInvalid},
		{"visibility unchanged", "alice", orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Private}, eventlog.ErrInvalid},
		{"unarchive an unarchived repo", "alice", orgdomain.RepoUnarchived{Repo: "acme/api"}, eventlog.ErrInvalid},
		{"fork a private repo you can't see", "carol", orgdomain.RepoForked{Source: "acme/api", Owner: "carol", Name: "api"}, eventlog.ErrReference},
		{"fork into a name in use", "carol", orgdomain.RepoForked{Source: "acme/web", Owner: "acme", Name: "api"}, eventlog.ErrNotAllowed},
		{"fork into the source's own owner", "alice", orgdomain.RepoForked{Source: "acme/web", Owner: "acme", Name: "web2"}, eventlog.ErrInvalid},
		{"generate from a repository that isn't a template", "alice", orgdomain.RepoGenerated{Template: "acme/web", Owner: "acme", Name: "web2", Visibility: orgdomain.Private}, eventlog.ErrInvalid},
		{"generate from a private template you can't see", "carol", orgdomain.RepoGenerated{Template: "acme/api", Owner: "carol", Name: "api", Visibility: orgdomain.Public}, eventlog.ErrReference},
		{"fork into someone's account", "carol", orgdomain.RepoForked{Source: "acme/web", Owner: "dave", Name: "web"}, eventlog.ErrNotAllowed},
		{"delete without admin", "bob", orgdomain.RepoDeleted{Repo: "acme/web"}, eventlog.ErrNotAllowed},
		{"delete an unknown repo", "alice", orgdomain.RepoDeleted{Repo: "acme/nope"}, eventlog.ErrReference},
		{"a member with read can't manage topics", "bob", orgdomain.RepoTopicsReplaced{Repo: "acme/web", Names: []string{"go"}}, eventlog.ErrNotAllowed},
		{"topics of an unknown repo", "alice", orgdomain.RepoTopicsReplaced{Repo: "acme/nope", Names: []string{"go"}}, eventlog.ErrReference},
		{"a topic with a space", "alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"bad topic"}}, eventlog.ErrInvalid},
		{"a topic starting with a hyphen", "alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"-go"}}, eventlog.ErrInvalid},
		{"a topic over 50 characters", "alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{strings.Repeat("a", 51)}}, eventlog.ErrInvalid},
		{"a topic not as GitHub saves it", "alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"Go"}}, eventlog.ErrInvalid},
		{"a topic twice", "alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"go", "go"}}, eventlog.ErrInvalid},
		{"more than 20 topics", "alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: manyTopics(21)}, eventlog.ErrInvalid},
	}
}

// manyTopics is n distinct topics.
func manyTopics(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("topic-%d", i)
	}
	return out
}

func TestTopicNames(t *testing.T) {
	t.Parallel()
	if got := orgdomain.TopicNames([]string{"Go", "api", "GO", "x-1"}); !slices.Equal(got, []string{"go", "api", "x-1"}) {
		t.Errorf("TopicNames = %q", got)
	}
	if got := orgdomain.InvalidTopicNames([]string{"ok", "Bad Topic", "-x", "UPPER", strings.Repeat("a", 50), strings.Repeat("b", 51), ""}); !slices.Equal(got, []string{"Bad Topic", "-x", strings.Repeat("b", 51), ""}) {
		t.Errorf("InvalidTopicNames = %q", got)
	}
}

func collaboratorRejections() []rejection {
	return []rejection{
		{"a member can't add collaborators", "bob", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Read}, eventlog.ErrNotAllowed},
		{"bad permission", "alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.None}, eventlog.ErrInvalid},
		{"change a non-collaborator", "alice", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "carol", Permission: orgdomain.Read}, eventlog.ErrReference},
		{"remove a non-collaborator", "alice", orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "carol"}, eventlog.ErrReference},
	}
}

func starRejections() []rejection {
	return []rejection{
		{"star what you can't read", "carol", orgdomain.RepoStarred{Repo: "acme/api"}, eventlog.ErrReference},
		{"a bot can't star", "builder[bot]", orgdomain.RepoStarred{Repo: "acme/web"}, eventlog.ErrReference},
		{"star an unknown repo", "carol", orgdomain.RepoStarred{Repo: "acme/nope"}, eventlog.ErrReference},
		{"unstar what you haven't starred", "carol", orgdomain.RepoUnstarred{Repo: "acme/web"}, eventlog.ErrReference},
		{"watch what you can't read", "carol", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Subscribed}, eventlog.ErrReference},
		{"a subscription state is known", "bob", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: "participating"}, eventlog.ErrInvalid},
		{"remove a subscription you don't have", "bob", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Unsubscribed}, eventlog.ErrInvalid},
	}
}

func appRejections() []rejection {
	return []rejection{
		{"bad slug", "alice", orgdomain.AppRegistered{Slug: "Bad Slug", Name: "x", Owner: "alice"}, eventlog.ErrInvalid},
		{"only an owner changes an org's App", "bob", orgdomain.AppPermissionsChanged{App: "builder", Permissions: map[string]string{}}, eventlog.ErrNotAllowed},
		{"an App's permissions are given", "alice", orgdomain.AppPermissionsChanged{App: "builder"}, eventlog.ErrInvalid},
		{"an App's permissions have levels", "alice", orgdomain.AppPermissionsChanged{App: "builder", Permissions: map[string]string{"contents": "all"}}, eventlog.ErrInvalid},
		{"no such App to change", "alice", orgdomain.AppPermissionsChanged{App: "nobody", Permissions: map[string]string{}}, eventlog.ErrReference},
		{"duplicate slug", "alice", orgdomain.AppRegistered{Slug: "builder", Name: "x", Owner: "alice"}, eventlog.ErrExists},
		{"app for someone else", "alice", orgdomain.AppRegistered{Slug: "mine", Name: "x", Owner: "bob"}, eventlog.ErrNotAllowed},
		{"app for an org you don't own", "bob", orgdomain.AppRegistered{Slug: "mine", Name: "x", Owner: "acme"}, eventlog.ErrNotAllowed},
		{"an App's homepage is a URL", "alice", orgdomain.AppRegistered{Slug: "mine", Name: "x", Owner: "alice", URL: "example.com"}, eventlog.ErrInvalid},
		{"an App's key is a public key", "alice", orgdomain.AppRegistered{Slug: "mine", Name: "x", Owner: "alice", PublicKey: "not a key"}, eventlog.ErrInvalid},
		{"an App's permission level", "alice", orgdomain.AppRegistered{Slug: "mine", Name: "x", Owner: "alice", Permissions: map[string]string{"issues": "own"}}, eventlog.ErrInvalid},
		{"install an unknown app", "alice", orgdomain.AppInstalled{App: "nope", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrReference},
		{"install twice", "alice", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrExists},
		{"only owners install", "bob", orgdomain.AppUninstalled{App: "builder", Org: "acme"}, eventlog.ErrNotAllowed},
		{"uninstall what isn't installed", "alice", orgdomain.AppUninstalled{App: "builder", Org: "nope"}, eventlog.ErrReference},
		{"change what isn't installed", "alice", orgdomain.AppInstallationChanged{App: "nope", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrReference},
		{"selected without repos", "alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionSelected, Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrInvalid},
		{"all with repos", "alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Repos: []string{"api"}, Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrInvalid},
		{"selected repo doesn't exist", "alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"nope"}, Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrReference},
		{"repo listed twice", "alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api", "API"}, Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrInvalid},
		{"no permissions", "alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll}, eventlog.ErrInvalid},
		{"bad permission level", "alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "owner"}}, eventlog.ErrInvalid},
		{"bad selection", "alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: "some", Permissions: map[string]string{"metadata": "read"}}, eventlog.ErrInvalid},
	}
}

// builderInstallation is base's installation of builder: the eleventh event.
const builderInstallation = 11

func tokenRejections() []rejection {
	later, earlier := start().Add(24*time.Hour), start()
	return []rejection{
		{"empty token", "alice", orgdomain.TokenIssued{Token: "", Login: "alice", Scopes: []string{"repo"}}, eventlog.ErrInvalid},
		{"a token with a space", "alice", orgdomain.TokenIssued{Token: "two words", Login: "alice", Scopes: []string{"repo"}}, eventlog.ErrInvalid},
		{"an unknown holder", "alice", orgdomain.TokenIssued{Token: "t", Login: "nobody", Scopes: []string{"repo"}}, eventlog.ErrReference},
		{"an organisation can't hold one", "alice", orgdomain.TokenIssued{Token: "t", Login: "acme", Scopes: []string{"repo"}}, eventlog.ErrReference},
		{"the harness can't hold one", orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "t", Login: orgdomain.HarnessActor}, eventlog.ErrReference},
		{"an unknown bot", orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "t", Login: "nope[bot]"}, eventlog.ErrReference},
		{"a token for someone else", "bob", orgdomain.TokenIssued{Token: "t", Login: "alice", Scopes: []string{"repo"}}, eventlog.ErrNotAllowed},
		{"a user issuing a bot's token", "alice", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]"}, eventlog.ErrNotAllowed},
		{"an unknown actor", "nobody", orgdomain.TokenIssued{Token: "t", Login: "alice", Scopes: []string{"repo"}}, eventlog.ErrReference},
		{"a user's token without scopes", "alice", orgdomain.TokenIssued{Token: "t", Login: "alice"}, eventlog.ErrInvalid},
		{"a scope GitHub doesn't have", "alice", orgdomain.TokenIssued{Token: "t", Login: "alice", Scopes: []string{"repo", "admin"}}, eventlog.ErrInvalid},
		{"a scope twice", "alice", orgdomain.TokenIssued{Token: "t", Login: "alice", Scopes: []string{"repo", "repo"}}, eventlog.ErrInvalid},
		{"a bad client ID", "alice", orgdomain.TokenIssued{Token: "t", Login: "alice", Scopes: []string{}, OAuthClientID: "not an id"}, eventlog.ErrInvalid},
		{"a bot's token with scopes", orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Scopes: []string{"repo"}}, eventlog.ErrInvalid},
		{"a bot's token with a client ID", orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", OAuthClientID: "178c6fc778ccc68e1d6a"}, eventlog.ErrInvalid},
		{"the App's own token without its installation", "builder[bot]", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", ExpiresAt: &later}, eventlog.ErrInvalid},
		{"the App's own token without an expiry", "builder[bot]", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: builderInstallation}, eventlog.ErrInvalid},
		{"a token dead when issued", "builder[bot]", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: builderInstallation, ExpiresAt: &earlier}, eventlog.ErrInvalid},
		{"an installation that isn't there", orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: 999}, eventlog.ErrReference},
		{"a repository outside the selection", "builder[bot]", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: builderInstallation, ExpiresAt: &later, Repositories: []string{"web"}}, eventlog.ErrNotAllowed},
		{"a repository that isn't there", "builder[bot]", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: builderInstallation, ExpiresAt: &later, Repositories: []string{"nope"}}, eventlog.ErrReference},
		{"more than the installation holds", "builder[bot]", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: builderInstallation, ExpiresAt: &later, Permissions: map[string]string{"issues": "read"}}, eventlog.ErrNotAllowed},
		{"a write the installation only reads", "builder[bot]", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: builderInstallation, ExpiresAt: &later, Permissions: map[string]string{"metadata": "write"}}, eventlog.ErrNotAllowed},
		{"a user's token with an installation", "alice", orgdomain.TokenIssued{Token: "t", Login: "alice", Scopes: []string{}, Installation: builderInstallation}, eventlog.ErrInvalid},
		{"another bot issuing", "alice", orgdomain.TokenIssued{Token: "t", Login: "builder[bot]", Installation: builderInstallation, ExpiresAt: &later}, eventlog.ErrNotAllowed},
		{"revoking a token nobody issued", orgdomain.HarnessActor, orgdomain.TokenRevoked{Token: "nope"}, eventlog.ErrReference},
	}
}

// believed, from GitHub's docs: a scope includes the narrower ones beneath it.
func TestScopeGrants(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		granted []string
		need    orgdomain.Scope
		want    bool
	}{
		{[]string{"repo"}, "public_repo", true},
		{[]string{"public_repo"}, "repo", false},
		{[]string{"admin:org"}, "read:org", true},
		{[]string{"write:org"}, "read:org", true},
		{[]string{"read:org"}, "admin:org", false},
		{[]string{"user"}, "user:email", true},
		{[]string{"gist", "read:org", "repo"}, "read:user", false},
		{[]string{}, "repo", false},
	} {
		if got := orgdomain.Grants(tt.granted, tt.need); got != tt.want {
			t.Errorf("Grants(%v, %s) = %v, want %v", tt.granted, tt.need, got, tt.want)
		}
	}
	if orgdomain.Scope("admin").Valid() || !orgdomain.Scope("user:email").Valid() {
		t.Error("Valid: admin is not a scope, user:email is")
	}
}

func TestTokenRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	for _, tt := range tokenRejections() {
		if err := w.try(tt.actor, tt.p); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", tt.name, err, tt.want)
		}
	}
	w.do("alice", orgdomain.TokenIssued{Token: "alice-token", Login: "ALICE", Scopes: []string{"repo"}})
	if err := w.try("bob", orgdomain.TokenIssued{Token: "alice-token", Login: "bob", Scopes: []string{"repo"}}); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("a token held by someone else: error = %v, want ErrExists", err)
	}
	if err := w.try("alice", orgdomain.TokenIssued{Token: "Alice-Token", Login: "alice", Scopes: []string{"repo"}}); err != nil {
		t.Errorf("tokens are case-sensitive, so a different case is another token: %v", err)
	}
	w.do("alice", orgdomain.TokenIssued{Token: "second", Login: "alice", Scopes: []string{"repo"}})
	w.do("alice", orgdomain.TokenIssued{Token: "none", Login: "alice", Scopes: []string{}, OAuthClientID: "178c6fc778ccc68e1d6a"})
}

func TestRejectedEvents(t *testing.T) {
	t.Parallel()

	for _, tt := range rejections() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := base(t)
			before := w.log.Len()
			err := w.try(tt.actor, tt.p)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if w.log.Len() != before {
				t.Error("a rejected event was recorded")
			}
		})
	}
}

func TestCollaboratorRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Maintain})
	if err := w.try("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Read}); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("adding a collaborator twice: error = %v, want ErrExists", err)
	}

	// A user's own repository only has write collaborators, and the owner is
	// not one of them.
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Private})
	if err := w.try("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "carol", Permission: orgdomain.Admin}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("admin on a user's repo: error = %v, want ErrNotAllowed", err)
	}
	if err := w.try("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "dave", Permission: orgdomain.Write}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("owner as collaborator: error = %v, want ErrInvalid", err)
	}
	w.do("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "carol", Permission: orgdomain.Write})
	// GitHub's description lets a collaborator remove themselves (card 075),
	// but not another.
	w.do("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "bob", Permission: orgdomain.Write})
	if err := w.try("carol", orgdomain.CollaboratorRemoved{Repo: "dave/tools", User: "bob"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a collaborator removing another: error = %v, want ErrNotAllowed", err)
	}
	w.do("carol", orgdomain.CollaboratorRemoved{Repo: "dave/tools", User: "carol"})
}

func TestOrgSettingsGateWhatMembersMayDo(t *testing.T) {
	t.Parallel()

	w := base(t)
	// Members can create repositories by default, as on GitHub.
	w.do("bob", orgdomain.RepoCreated{Owner: "acme", Name: "bobs", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreateRepositories: new(false)})
	if err := w.try("bob", orgdomain.RepoCreated{Owner: "acme", Name: "more", Visibility: orgdomain.Private}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("create after the setting is off: error = %v, want ErrNotAllowed", err)
	}

	// bob administers his repo (its creator), but can't change its
	// visibility until allowed.
	vis := orgdomain.RepoVisibilityChanged{Repo: "acme/bobs", Visibility: orgdomain.Public}
	if err := w.try("bob", vis); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("visibility change by a repo admin: error = %v, want ErrNotAllowed", err)
	}
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanChangeRepoVisibility: new(true)})
	w.do("bob", vis)
}

// A member who creates an organisation's repository is its admin, through a
// direct grant (believed: GitHub lists the creator as a direct admin
// collaborator), whatever the base permission. An owner needs none and gets
// none (captured: org-reads 016, sandbox-a's direct collaborators leave out
// ghtwin-admin, who created it).
func TestCreatorAdministersTheirRepository(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.None)})
	w.do("bob", orgdomain.RepoCreated{Owner: "acme", Name: "bobs", Visibility: orgdomain.Private})
	if p, _ := w.org.Permission("bob", "acme/bobs"); p != orgdomain.Admin {
		t.Errorf("the creating member's permission = %q, want admin", p)
	}
	if err := w.try("alice", orgdomain.CollaboratorAdded{Repo: "acme/bobs", User: "bob", Permission: orgdomain.Write}); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("granting the creator again: %v, want ErrExists (a direct collaborator)", err)
	}
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "owned", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/owned", User: "alice", Permission: orgdomain.Read}) // no direct grant yet
	w.do("bob", orgdomain.RepoDeleted{Repo: "acme/bobs"})
}

// Card 066's settings: creation by visibility, deletion by repository
// admins, and the organisation's default branch for a new repository.
func TestOrgSettingsForRepositories(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreatePublicRepositories: new(false)})
	if err := w.try("bob", orgdomain.RepoCreated{Owner: "acme", Name: "pub", Visibility: orgdomain.Public}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("public create with public creation off: error = %v, want ErrNotAllowed", err)
	}
	w.do("bob", orgdomain.RepoCreated{Owner: "acme", Name: "priv", Visibility: orgdomain.Private})
	// members_can_create_repositories sets every visibility at once.
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreateRepositories: new(true)})
	w.do("bob", orgdomain.RepoCreated{Owner: "acme", Name: "pub", Visibility: orgdomain.Public})

	// A repository admin (bob, as their creator) may delete until the
	// organisation says only owners.
	w.do("bob", orgdomain.RepoDeleted{Repo: "acme/pub"})
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", MembersCanDeleteRepositories: new(false)})
	if err := w.try("bob", orgdomain.RepoDeleted{Repo: "acme/priv"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("delete by a repository admin with deletion off: error = %v, want ErrNotAllowed", err)
	}
	w.do("alice", orgdomain.RepoDeleted{Repo: "acme/priv"})

	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryBranch: new("trunk")})
	for _, c := range []struct {
		p    orgdomain.RepoCreated
		want string
	}{
		{orgdomain.RepoCreated{Owner: "acme", Name: "a", Visibility: orgdomain.Public}, "trunk"},
		{orgdomain.RepoCreated{Owner: "acme", Name: "b", Visibility: orgdomain.Public, DefaultBranch: "dev"}, "dev"},
		{orgdomain.RepoCreated{Owner: "carol", Name: "c", Visibility: orgdomain.Public}, orgdomain.DefaultBranchName},
	} {
		if got := w.org.NewRepoBranch(c.p); got != c.want {
			t.Errorf("%s/%s starts on %q, want %q", c.p.Owner, c.p.Name, got, c.want)
		}
	}
}

// What reads show of a repository's settings: forking follows the
// organisation for a private repository and is always allowed for a public
// one, and an organisation's sign-off requirement covers its repositories.
func TestEffectiveRepoSettings(t *testing.T) {
	t.Parallel()

	off := orgdomain.DefaultRepoSettings()
	off.AllowForking = false
	org := orgdomain.DefaultSettings()
	for _, c := range []struct {
		name string
		s    orgdomain.RepoSettings
		vis  orgdomain.Visibility
		org  *orgdomain.Settings
		want bool
	}{
		{"public, its own setting off", off, orgdomain.Public, &org, true},
		{"private in an org that doesn't let members fork", orgdomain.DefaultRepoSettings(), orgdomain.Private, &org, false},
		{"private in a user's account", orgdomain.DefaultRepoSettings(), orgdomain.Private, nil, true},
	} {
		if got := c.s.Effective(c.vis, c.org).AllowForking; got != c.want {
			t.Errorf("%s: allow_forking %t, want %t", c.name, got, c.want)
		}
	}
	org.MembersCanForkPrivateRepos, org.WebCommitSignoffRequired = true, true
	e := orgdomain.DefaultRepoSettings().Effective(orgdomain.Private, &org)
	if !e.AllowForking || !e.WebCommitSignoffRequired {
		t.Errorf("with the organisation's settings on: %+v", e)
	}
	if s := orgdomain.DefaultRepoSettings(); s.UseSquashPRTitleAsDefault() {
		t.Error("use_squash_pr_title_as_default is true for COMMIT_OR_PR_TITLE")
	}
}

func TestArchivedRepositoriesAreReadOnly(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("alice", orgdomain.RepoArchived{Repo: "acme/api"})
	if err := w.try("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", Description: new("x")}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("settings on an archived repo: error = %v, want ErrNotAllowed", err)
	}
	if err := w.try("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/api", Visibility: orgdomain.Public}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("visibility on an archived repo: error = %v, want ErrNotAllowed", err)
	}
	if err := w.try("alice", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"go"}}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("topics on an archived repo: error = %v, want ErrNotAllowed", err)
	}
	if err := w.try("alice", orgdomain.RepoArchived{Repo: "acme/api"}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("archiving twice: error = %v, want ErrInvalid", err)
	}
	w.do("alice", orgdomain.RepoUnarchived{Repo: "acme/api"})
}

func TestPermissionFollowsTheRulesInDomainMD(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Triage})
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleMember})

	tests := []struct {
		name  string
		actor string
		repo  string
		want  orgdomain.Permission
	}{
		{"owner is admin on private", "alice", "acme/api", orgdomain.Admin},
		{"member gets base read on private", "bob", "acme/api", orgdomain.Read},
		{"outside collaborator gets the grant", "carol", "acme/api", orgdomain.Triage},
		{"outside collaborator reads public", "carol", "acme/web", orgdomain.Read},
		{"pending invitee sees only public", "dave", "acme/api", orgdomain.None},
		{"pending invitee reads public", "dave", "acme/web", orgdomain.Read},
		{"case-insensitive", "ALICE", "ACME/Api", orgdomain.Admin},
		{"bot in the selection", "builder[bot]", "acme/api", orgdomain.Write},
		{"bot outside the selection, private", "builder[bot]", "acme/web", orgdomain.Read},
	}
	for _, tt := range tests {
		got, ok := w.org.Permission(tt.actor, tt.repo)
		if !ok || got != tt.want {
			t.Errorf("%s: Permission(%s, %s) = %q, %v; want %q", tt.name, tt.actor, tt.repo, got, ok, tt.want)
		}
	}
	if _, ok := w.org.Permission("alice", "acme/nope"); ok {
		t.Error("Permission reported a repository that doesn't exist")
	}

	// A non-member sees nothing of a private repo: the same answer as for
	// a repo that doesn't exist.
	w.do("dave", orgdomain.UserProfileChanged{Login: "dave", Name: new("Dave")})
	if w.org.CanRead("dave", "acme/api") || w.org.CanRead("dave", "acme/nope") {
		t.Error("a pending invitee can read a private repo")
	}

	// Base permission changes every member's effective permission, and
	// removing a member keeps nothing but their direct grants.
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.None)})
	if got, _ := w.org.Permission("bob", "acme/api"); got != orgdomain.None {
		t.Errorf("bob with base none = %q, want none", got)
	}
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "bob", Permission: orgdomain.Write})
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.Admin)})
	if got, _ := w.org.Permission("bob", "acme/api"); got != orgdomain.Admin {
		t.Errorf("bob with base admin = %q, want admin", got)
	}
	w.do("alice", orgdomain.MemberRemoved{Org: "acme", Member: "bob"})
	if got, _ := w.org.Permission("bob", "acme/api"); got != orgdomain.Write {
		t.Errorf("removed bob keeps his direct grant: got %q, want write", got)
	}

	// Going private hides a repo from non-members.
	w.do("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: orgdomain.Private})
	if w.org.CanRead("dave", "acme/web") {
		t.Error("a pending invitee can read a repo that went private")
	}
}

func TestForkRecordsItsParent(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	if got, ok := w.org.Parent("bob/api"); !ok || got != "acme/api" {
		t.Errorf("Parent(bob/api) = %q, %v; want acme/api", got, ok)
	}
	if _, ok := w.org.Parent("acme/api"); ok {
		t.Error("a repository that isn't a fork has a parent")
	}
}

func TestForkInheritsVisibility(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	if !w.org.CanRead("bob", "bob/api") || w.org.CanRead("carol", "bob/api") {
		t.Error("a fork of a private repo should be private to its owner")
	}
	w.do("carol", orgdomain.RepoForked{Source: "acme/web", Owner: "carol", Name: "web"})
	if !w.org.CanRead("dave", "carol/web") {
		t.Error("a fork of a public repo should be public")
	}
}

func TestSplitRepo(t *testing.T) {
	t.Parallel()

	owner, name, err := orgdomain.SplitRepo("acme/api.v2")
	if err != nil || owner != "acme" || name != "api.v2" {
		t.Errorf("SplitRepo = %q, %q, %v", owner, name, err)
	}
	for _, bad := range []string{"", "acme", "acme/", "/api", "a/b/c", "acme/..", "-x/api"} {
		if _, _, err := orgdomain.SplitRepo(bad); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("SplitRepo(%q) error = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestPermissionOrdering(t *testing.T) {
	t.Parallel()

	order := []orgdomain.Permission{orgdomain.None, orgdomain.Read, orgdomain.Triage, orgdomain.Write, orgdomain.Maintain, orgdomain.Admin}
	for i, p := range order {
		for j, q := range order {
			if p.AtLeast(q) != (i >= j) {
				t.Errorf("%s.AtLeast(%s) = %v", p, q, p.AtLeast(q))
			}
		}
	}
	if orgdomain.Permission("bogus").AtLeast(orgdomain.None) || orgdomain.Admin.AtLeast("bogus") {
		t.Error("an unknown permission must never satisfy AtLeast")
	}
}

// The facts a later domain asks of the index: account IDs (the sequence of the
// creating event), a repository's default branch, archived flag, and how its
// initial commit is made.
func TestFactsForLaterDomains(t *testing.T) {
	t.Parallel()

	w := base(t)
	alice, ok := w.org.AccountID("ALICE")
	if !ok || alice != 1 {
		t.Errorf("alice's ID = %d, %t; want 1 (the sequence of user_created)", alice, ok)
	}
	if acme, ok := w.org.AccountID("acme"); !ok || acme != 5 {
		t.Errorf("acme's ID = %d, %t; want 5", acme, ok)
	}
	if bot, ok := w.org.AccountID("builder[bot]"); !ok || bot <= 0 {
		t.Errorf("the bot's ID = %d, %t", bot, ok)
	}
	if _, ok := w.org.AccountID("twin"); ok {
		t.Error("the harness has no account")
	}
	if _, ok := w.org.AccountID("nobody"); ok {
		t.Error("an unknown login has an ID")
	}

	created := w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public, AutoInit: true, DefaultBranch: "trunk", Description: "Tools"})
	info, ok := w.org.Repo("Dave/Tools")
	if !ok || info.DefaultBranch != "trunk" || info.Archived || info.Origin == nil {
		t.Fatalf("dave/tools: %+v, %t", info, ok)
	}
	want := orgdomain.Origin{Name: "tools", Description: "Tools", Creator: "dave", CommittedAt: created.At.Add(orgdomain.SetupTime), Branch: "trunk"}
	if *info.Origin != want {
		t.Errorf("origin = %+v, want %+v", *info.Origin, want)
	}
	// A repository created empty has no initial commit; a fork starts from its source's.
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "empty", Visibility: orgdomain.Public})
	if info, _ := w.org.Repo("dave/empty"); info.Origin != nil || info.DefaultBranch != "main" {
		t.Errorf("an empty repository: %+v", info)
	}
	w.do("carol", orgdomain.RepoForked{Source: "dave/tools", Owner: "carol", Name: "tools"})
	if fork, _ := w.org.Repo("carol/tools"); fork.Origin == nil || *fork.Origin != want || fork.DefaultBranch != "trunk" {
		t.Errorf("a fork's initial commit and branch: %+v", fork)
	}
	// The default branch follows settings changes; archiving shows.
	w.do("dave", orgdomain.RepoSettingsChanged{Repo: "dave/tools", DefaultBranch: new("main")})
	w.do("dave", orgdomain.RepoArchived{Repo: "dave/tools"})
	if info, _ := w.org.Repo("dave/tools"); info.DefaultBranch != "main" || !info.Archived {
		t.Errorf("after a settings change and archiving: %+v", info)
	}
	if _, ok := w.org.Repo("dave/nope"); ok {
		t.Error("a repository that doesn't exist")
	}
}

func TestCollaboratorInvitationRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	// A member is added directly; only someone outside the organisation is
	// invited.
	if err := w.try("alice", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "bob", Permission: orgdomain.Read}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("inviting a member: error = %v, want ErrInvalid", err)
	}
	if err := w.try("bob", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "carol", Permission: orgdomain.Read}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a member inviting: error = %v, want ErrNotAllowed", err)
	}
	w.do("alice", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "carol", Permission: orgdomain.Triage})
	if err := w.try("alice", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "carol", Permission: orgdomain.Read}); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("inviting twice: error = %v, want ErrExists", err)
	}
	// Pending, the invitee can't also be added directly (accepting would
	// grant twice).
	if err := w.try("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Read}); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("adding a pending invitee: error = %v, want ErrExists", err)
	}
	// Pending, the invitee has no access.
	if p, _ := w.org.Permission("carol", "acme/api"); p != orgdomain.None {
		t.Errorf("pending invitee's permission = %q, want none", p)
	}
	if err := w.try("alice", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/api", User: "carol"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("someone else accepting: error = %v, want ErrNotAllowed", err)
	}
	if err := w.try("dave", orgdomain.CollaboratorInvitationRemoved{Repo: "acme/api", User: "carol"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a stranger removing it: error = %v, want ErrNotAllowed", err)
	}
	w.do("carol", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/api", User: "carol"})
	if p, _ := w.org.Permission("carol", "acme/api"); p != orgdomain.Triage {
		t.Errorf("after accepting, permission = %q, want triage", p)
	}
	if err := w.try("carol", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/api", User: "carol"}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("accepting again: error = %v, want ErrReference", err)
	}
	// And a collaborator can't be invited.
	if err := w.try("alice", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "carol", Permission: orgdomain.Read}); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("inviting a collaborator: error = %v, want ErrExists", err)
	}

	// An invitation can't be accepted once it has expired, but can be removed.
	invited := w.do("alice", orgdomain.CollaboratorInvited{Repo: "acme/web", User: "dave", Permission: orgdomain.Write})
	late := eventlog.Draft{Actor: "dave", At: invited.At.Add(orgdomain.InvitationLifetime), Payload: orgdomain.CollaboratorInvitationAccepted{Repo: "acme/web", User: "dave"}}
	if _, err := w.log.Append(late); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("accepting an expired invitation: error = %v, want ErrNotAllowed", err)
	}
	w.do("dave", orgdomain.CollaboratorInvitationDeclined{Repo: "acme/web", User: "dave"})
}

// TestCollaboratorInvitationChanges (card 075): an admin changes or cancels
// an invitation, only the invitee declines it, and removing a collaborator
// cancels the invitations they sent.
func TestCollaboratorInvitationChanges(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("alice", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "carol", Permission: orgdomain.Read})
	for _, c := range []struct {
		name  string
		actor string
		p     eventlog.Payload
		want  error
	}{
		{"the invitee cancelling", "carol", orgdomain.CollaboratorInvitationRemoved{Repo: "acme/api", User: "carol"}, eventlog.ErrNotAllowed},
		{"an admin declining", "alice", orgdomain.CollaboratorInvitationDeclined{Repo: "acme/api", User: "carol"}, eventlog.ErrNotAllowed},
		{"the invitee changing it", "carol", orgdomain.CollaboratorInvitationChanged{Repo: "acme/api", User: "carol", Permission: orgdomain.Admin}, eventlog.ErrNotAllowed},
		{"a permission that isn't one", "alice", orgdomain.CollaboratorInvitationChanged{Repo: "acme/api", User: "carol", Permission: orgdomain.None}, eventlog.ErrInvalid},
		{"changing one that isn't there", "alice", orgdomain.CollaboratorInvitationChanged{Repo: "acme/api", User: "dave", Permission: orgdomain.Write}, eventlog.ErrReference},
		{"declining one that isn't there", "dave", orgdomain.CollaboratorInvitationDeclined{Repo: "acme/api", User: "dave"}, eventlog.ErrReference},
	} {
		if err := w.try(c.actor, c.p); !errors.Is(err, c.want) {
			t.Errorf("%s: error = %v, want %v", c.name, err, c.want)
		}
	}
	w.do("alice", orgdomain.CollaboratorInvitationChanged{Repo: "acme/api", User: "carol", Permission: orgdomain.Maintain})
	w.do("carol", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/api", User: "carol"})
	if p, _ := w.org.Permission("carol", "acme/api"); p != orgdomain.Maintain {
		t.Errorf("after the change and accepting, permission = %q, want maintain", p)
	}

	// A collaborator may remove themselves, and the invitations they sent go
	// with them.
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/web", User: "dave", Permission: orgdomain.Admin})
	w.do("dave", orgdomain.CollaboratorInvited{Repo: "acme/web", User: "carol", Permission: orgdomain.Read})
	if err := w.try("carol", orgdomain.CollaboratorRemoved{Repo: "acme/web", User: "dave"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a stranger removing a collaborator: error = %v, want ErrNotAllowed", err)
	}
	w.do("dave", orgdomain.CollaboratorRemoved{Repo: "acme/web", User: "dave"})
	if err := w.try("carol", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/web", User: "carol"}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("accepting an invitation its inviter's removal cancelled: error = %v, want ErrReference", err)
	}
}

func TestRepoDeleted(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Public, AutoInit: true})
	w.do("bob", orgdomain.RepoForked{Source: "dave/tools", Owner: "bob", Name: "tools"})
	if err := w.try("dave", orgdomain.RepoDeleted{Repo: "dave/tools"}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("deleting a repository with a fork: %v, want ErrInvalid", err)
	}
	w.do("bob", orgdomain.RepoDeleted{Repo: "bob/tools"})
	w.do("dave", orgdomain.RepoDeleted{Repo: "dave/tools"})
	if w.org.RepoExists("dave/tools") || w.org.RepoExists("bob/tools") {
		t.Error("a deleted repository still exists")
	}
	if err := w.try("dave", orgdomain.RepoSettingsChanged{Repo: "dave/tools", Description: new("x")}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("changing a deleted repository: %v, want ErrReference", err)
	}

	// The name is free again, and the new repository is a new one: not in
	// the App installation the old one was selected for.
	if !w.org.CanRead("builder[bot]", "acme/api") {
		t.Fatal("the App can't read acme/api before the delete")
	}
	w.do("alice", orgdomain.RepoDeleted{Repo: "acme/api"})
	ev := w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private})
	if info, ok := w.org.Repo("acme/api"); !ok || info.ID != ev.Seq {
		t.Errorf("the recreated repository: %+v, %v; want ID %d", info, ok, ev.Seq)
	}
	if w.org.CanRead("builder[bot]", "acme/api") {
		t.Error("the App can read a recreated repository its installation never selected")
	}
}

// TestMemberGrantsStartAtTheBase (card 272): a member is given no less than
// the organisation's base permission, added or changed. One they already have
// stays when the base goes above it, and an outside collaborator has no floor.
func TestMemberGrantsStartAtTheBase(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "bob", Permission: orgdomain.Triage})
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "carol", Permission: orgdomain.Read})
	w.do("alice", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.Write)})
	for name, p := range map[string]eventlog.Payload{
		"changed": orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "bob", Permission: orgdomain.Read},
		"added":   orgdomain.CollaboratorAdded{Repo: "acme/web", User: "bob", Permission: orgdomain.Read},
	} {
		if _, err := w.log.Append(eventlog.Draft{Actor: "alice", Payload: p}); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s below the base: %v, want ErrInvalid", name, err)
		}
	}
	w.do("alice", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "bob", Permission: orgdomain.Write})
	w.do("alice", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "carol", Permission: orgdomain.Triage})
}

// TestTeamDefaultPermissionValues: a team's default is read unless it is made
// with another, and only pull, push and admin have one.
func TestTeamDefaultPermissionValues(t *testing.T) {
	t.Parallel()
	w := base(t)
	ev := w.do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Plain"})
	if p, _ := ev.Payload.(orgdomain.TeamCreated); p.Defaults().DefaultPermission != orgdomain.Read {
		t.Errorf("the default of a team made without one: %q", p.Defaults().DefaultPermission)
	}
	for _, p := range []orgdomain.Permission{orgdomain.Triage, orgdomain.Maintain, orgdomain.None} {
		if _, err := w.log.Append(eventlog.Draft{Actor: "alice", Payload: orgdomain.TeamChanged{Org: "acme", Team: "plain", DefaultPermission: new(p)}}); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("a default of %q: %v, want ErrInvalid", p, err)
		}
	}
	w.do("alice", orgdomain.TeamChanged{Org: "acme", Team: "plain", DefaultPermission: new(orgdomain.Admin)})
}
