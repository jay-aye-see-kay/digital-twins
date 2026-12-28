package orgdomain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Domain is the organisation domain: it implements eventlog.Domain and keeps
// the index its rules read. Create one with New. Later domains hold a *Domain
// and use its read methods.
type Domain struct {
	setupDelay    time.Duration // SetSetupDelay
	runDelay      time.Duration // SetRunDelay
	users         map[string]*user
	orgs          map[string]*org
	repos         map[string]*repo // by lowercase "owner/name"
	apps          map[string]*app
	installations map[string]*installation              // by lowercase "org/slug"
	tokens        map[string]string                     // token to the holder's lowercase login
	jobTokens     map[int64]*jobToken                   // by job (job_token.go)
	forked        []func(RepoForked)                    // OnForked
	generated     []func(RepoGenerated, eventlog.Event) // OnGenerated
	unassign      []func(repo, user string)             // OnUnassigned
	deleted       []func(repo string)                   // OnRepoDeleted
	applied       []func(eventlog.Event)                // OnApplied
	teams         map[string]*team                      // by lowercase "org/slug" (events_team.go)
	social        social                                // follows, SSH keys and social accounts (card 068)
	primaries     map[string]string                     // a user's primary email address, folded (card 080)
	verified      map[string]map[string]bool            // an email address, folded, to the logins that verified it (card 178)
	hasBranch     func(repo, branch string) bool        // KnowBranches
	hasRules      func(repo string) bool                // KnowRules
	linear        func(repo string) bool                // KnowRules
	hasQueue      func(repo string) bool                // KnowQueues
	queueWaiting  func(repo, branch string) bool        // KnowQueues
	// strandsAutoMerge is KnowAutoMerges'.
	strandsAutoMerge func(repo string, s RepoSettings) bool

	// blocks is each blocker's blocked users, lowercase (card 078).
	blocks        map[string]map[string]bool
	stars         map[starKey]bool         // events_star.go
	subscriptions map[starKey]Subscription // events_star.go
	revoked       map[string]bool          // tokens revoked (card 081)
	issueTypes    map[int64]*issueType     // by ID (events_issue_type.go, card 090)

	// inviteLifetime is the invitation lifetime the harness set, nil for
	// GitHub's (InvitationLimitsSet, card 076).
	inviteLifetime *time.Duration
	// noRuns is that the harness said the twin starts no workflow runs (WorkflowRunsSet).
	noRuns bool
	// notStarted and dismissRuns are KnowRunsNotStarted's.
	notStarted  func(p WorkflowRunsDismissed) error
	dismissRuns func(ev eventlog.Event, p WorkflowRunsDismissed)
	last        time.Time // Last
}

type user struct {
	login   string
	id      int64
	flagged bool // UserFlagged
}

type member struct {
	role    Role
	pending bool
	public  bool
	// invitation is a pending member's invitation (card 076), nil once
	// active.
	invitation *orgInvitation
}

type org struct {
	login   string
	id      int64
	members map[string]*member
	// emailInvites are the invitations to email addresses, by lowercase
	// address (card 076).
	emailInvites map[string]*orgInvitation
	// plan is the plan's name, "" until the harness sets one (OrgPlanSet).
	plan string
	// webhooks are its own (events_org_webhook.go).
	webhooks ownWebhooks
	// workflows is what its workflows' token may do (events_workflow_permissions.go).
	workflows WorkflowPermissions
	// variables and secrets are those of GitHub Actions (actions_values.go).
	variables, secrets actionsValues
	// actionsRepos is which repositories may have Actions on, "" for all, and
	// actionsSelected those of "selected", by ID (events_actions_permissions.go).
	actionsRepos    string
	actionsSelected map[int64]bool
	// settingsHolder has its retention and fork approval (events_actions_settings.go).
	settingsHolder

	Settings
}

// Settings are an organisation's settings: those the rules read, and those
// only reads show (REST's organization-full, GraphQL's Organization). The
// projection stores the same struct (as JSON), starting from DefaultSettings,
// so the two can't disagree about a new organisation. OrgSettingChanged
// changes them, through Change, which both apply.
type Settings struct {
	BasePermission    Permission `json:"base_permission"`
	TwoFactorRequired bool       `json:"two_factor_required"`
	// Which repositories a member who isn't an owner may create (REST's
	// members_can_create_*_repositories). members_can_create_repositories
	// and members_allowed_repository_creation_type are derived from them.
	MembersCanCreatePublicRepos   bool `json:"members_can_create_public_repositories"`
	MembersCanCreatePrivateRepos  bool `json:"members_can_create_private_repositories"`
	MembersCanCreateInternalRepos bool `json:"members_can_create_internal_repositories"`
	MembersCanForkPrivateRepos    bool `json:"members_can_fork_private_repositories"`
	// MembersCanChangeRepoVisibility lets a repository admin change its
	// visibility; MembersCanDeleteRepos lets one delete it.
	MembersCanChangeRepoVisibility bool `json:"members_can_change_repo_visibility"`
	MembersCanDeleteRepos          bool `json:"members_can_delete_repositories"`
	// WebCommitSignoffRequired makes every repository's
	// web_commit_signoff_required true (Repo's).
	WebCommitSignoffRequired bool `json:"web_commit_signoff_required"`
	// DefaultRepositoryBranch is the default branch of a repository created
	// in the organisation without one.
	DefaultRepositoryBranch string `json:"default_repository_branch"`
	// BillingEmail is empty until set (REST's null).
	BillingEmail string `json:"billing_email,omitempty"`
	// MembersCanCreateTeams lets a member who isn't an owner create a team
	// (TeamCreated, card 070).
	MembersCanCreateTeams bool `json:"members_can_create_teams"`

	// Settings no rule of the twin reads yet: reads show them as set.
	HasOrganizationProjects                       bool   `json:"has_organization_projects"`
	HasRepositoryProjects                         bool   `json:"has_repository_projects"`
	MembersCanCreatePages                         bool   `json:"members_can_create_pages"`
	MembersCanCreatePublicPages                   bool   `json:"members_can_create_public_pages"`
	MembersCanCreatePrivatePages                  bool   `json:"members_can_create_private_pages"`
	MembersCanInviteOutsideCollaborators          bool   `json:"members_can_invite_outside_collaborators"`
	MembersCanDeleteIssues                        bool   `json:"members_can_delete_issues"`
	MembersCanViewDependencyInsights              bool   `json:"members_can_view_dependency_insights"`
	ReadersCanCreateDiscussions                   bool   `json:"readers_can_create_discussions"`
	DisplayCommenterFullName                      bool   `json:"display_commenter_full_name_setting_enabled"`
	DeployKeysEnabled                             bool   `json:"deploy_keys_enabled_for_repositories"`
	AdvancedSecurityForNewRepos                   bool   `json:"advanced_security_enabled_for_new_repositories"`
	DependabotAlertsForNewRepos                   bool   `json:"dependabot_alerts_enabled_for_new_repositories"`
	DependabotSecurityUpdatesForNewRepos          bool   `json:"dependabot_security_updates_enabled_for_new_repositories"`
	DependencyGraphForNewRepos                    bool   `json:"dependency_graph_enabled_for_new_repositories"`
	SecretScanningForNewRepos                     bool   `json:"secret_scanning_enabled_for_new_repositories"`
	SecretScanningPushProtectionForNewRepos       bool   `json:"secret_scanning_push_protection_enabled_for_new_repositories"`
	SecretScanningPushProtectionCustomLinkEnabled bool   `json:"secret_scanning_push_protection_custom_link_enabled"`
	SecretScanningPushProtectionCustomLink        string `json:"secret_scanning_push_protection_custom_link,omitempty"`
}

// MembersCanCreateRepos is REST's members_can_create_repositories: whether a
// member may create a repository of any visibility.
func (s Settings) MembersCanCreateRepos() bool {
	return s.MembersCanCreatePublicRepos || s.MembersCanCreatePrivateRepos || s.MembersCanCreateInternalRepos
}

// MembersCanCreate reports whether a member may create a repository with the
// visibility.
func (s Settings) MembersCanCreate(v Visibility) bool {
	if v == Public {
		return s.MembersCanCreatePublicRepos
	}
	return s.MembersCanCreatePrivateRepos
}

// RepoCreationType is REST's members_allowed_repository_creation_type, the
// closing-down summary of the members_can_create_* flags: all, private or
// none (observed: none with every flag off). believed: "all" whenever public
// repositories are allowed, as GitHub's description has no value for public
// only.
func (s Settings) RepoCreationType() string {
	switch {
	case s.MembersCanCreatePublicRepos:
		return "all"
	case s.MembersCanCreatePrivateRepos:
		return "private"
	}
	return "none"
}

// DefaultSettings are a new organisation's settings.
//
// believed: the defaults GitHub gives a new organisation (base permission
// read, members can create repositories, repository admins can't change
// visibility, no 2FA requirement, members can't fork private repositories),
// from GitHub's organisation settings docs. The rest are what the test org
// showed for every setting it never changed (captured 2026-12-02 and
// 2026-12-03, org-reads and org-users: an owner's GET /orgs/{org}); it
// turned member repository creation off and required 2FA.
func DefaultSettings() Settings {
	return Settings{
		BasePermission:              Read,
		MembersCanCreatePublicRepos: true, MembersCanCreatePrivateRepos: true, MembersCanCreateInternalRepos: true,
		MembersCanDeleteRepos:   true,
		DefaultRepositoryBranch: DefaultBranchName,
		HasOrganizationProjects: true, HasRepositoryProjects: true,
		MembersCanCreatePages: true, MembersCanCreatePublicPages: true, MembersCanCreatePrivatePages: true,
		MembersCanInviteOutsideCollaborators: true,
		MembersCanCreateTeams:                true,
		MembersCanViewDependencyInsights:     true,
		ReadersCanCreateDiscussions:          true,
	}
}

type repo struct {
	id            int64 // the sequence of the event that created it
	owner         string
	ownerIsOrg    bool
	name          string
	visibility    Visibility
	archived      bool
	collaborators map[string]Permission
	invitations   map[string]invitation // pending repository invitations, by invitee
	parent        string                // the source's full name, for a fork
	defaultBranch string
	origin        *Origin   // the initial commit's facts, nil if the repository is empty
	setUpAt       time.Time // when GitHub finished creating it (SetSetupDelay); zero for a fork
	settings      RepoSettings
	isTemplate    bool        // a template repository (is_template), which RepoGenerated copies
	webhooks      ownWebhooks // its own (events_repo_webhook.go)
	startsRuns    *bool       // what the harness said of it (WorkflowRunsSet), nil for nothing
	// workflows is what its workflows' token may do, nil until somebody sets it.
	workflows *WorkflowPermissions
	// variables and secrets are those of GitHub Actions (actions_values.go).
	variables, secrets actionsValues
	// actionsOff is that somebody turned Actions off here (events_actions_permissions.go).
	actionsOff bool
	// settingsHolder has its retention and fork approval (events_actions_settings.go).
	settingsHolder
}

type app struct {
	slug        string
	owner       string
	id          int64
	clientID    string
	permissions map[string]string // nil if not told
	public      bool
	builtin     bool // GitHub Actions (builtinApps): in every world, never registered
	hasWebhook  bool
	subscribed  []string // webhook events (AppWebhookChanged)
}

// Origin is what the initial commit of an auto-initialised repository is made
// from: the creator and the time, the repository's first name and
// description, and the branch it started on. A fork has the same initial
// commit as its source, so it copies the source's.
//
// CommittedAt is the commit's date: when GitHub finished creating the
// repository.
type Origin struct {
	Name        string
	Description string
	Creator     string
	CommittedAt time.Time
	Branch      string
}

// SetupTime is how long after a repository's created_at GitHub finishes
// creating it, unless the harness sets another delay (SetSetupDelay). Its
// updated_at and pushed_at are then, whether it is empty or not, and so is an auto_init repository's initial commit: captured on six
// repositories of ghtwin-lab (2026-11-28 and 2026-12-02), 1 to 3 s, two of
// them empty. The twin takes the middle, 2 s, which keeps GitHub's order
// (created_at, then updated_at and pushed_at, then the default labels).
const SetupTime = 2 * time.Second

// SetSetupDelay sets how long after its created_at GitHub finishes creating
// each repository made from now on, SetupTime until it is called. The
// consistency domain calls it (repo_setup_delay, docs/consistency.md).
func (d *Domain) SetSetupDelay(delay time.Duration) { d.setupDelay = delay }

// SetRunDelay sets how long after an event the workflow runs come that it starts, from the next
// event on. The consistency domain calls it (workflow_run_delay).
func (d *Domain) SetRunDelay(delay time.Duration) { d.runDelay = delay }

// RunDelay is how long after an event the workflow runs come that it starts.
func (d *Domain) RunDelay() time.Duration { return d.runDelay }

type installation struct {
	id          int64  // the sequence of its app_installed
	org, app    string // as told
	selection   Selection
	repos       map[int64]bool // repository IDs, when selected
	permissions map[string]string
	suspended   suspender // who has it suspended (events_app_suspend.go)
}

// New returns an empty organisation domain.
func New() *Domain {
	return &Domain{
		setupDelay:    SetupTime,
		users:         map[string]*user{},
		orgs:          map[string]*org{},
		repos:         map[string]*repo{},
		apps:          builtinApps(),
		installations: map[string]*installation{},
		tokens:        map[string]string{},
		jobTokens:     map[int64]*jobToken{},
		teams:         map[string]*team{},
		blocks:        map[string]map[string]bool{},
		stars:         map[starKey]bool{},
		subscriptions: map[starKey]Subscription{},
		revoked:       map[string]bool{},
		primaries:     map[string]string{},
		verified:      map[string]map[string]bool{},
		issueTypes:    map[int64]*issueType{},
	}
}

var _ eventlog.Domain = (*Domain)(nil)

// payload is an organisation-domain payload: an event type that validates
// and applies itself.
type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain, ev eventlog.Event)
}

// Payloads implements eventlog.Domain. Each list is beside its event types.
func (*Domain) Payloads() []eventlog.Payload {
	return slices.Concat(
		accountPayloads(),
		userPayloads(),
		membershipPayloads(),
		repoPayloads(),
		topicsPayloads(),
		invitationPayloads(),
		appPayloads(),
		appWebhookPayloads(),
		repoWebhookPayloads(),
		orgWebhookPayloads(),
		tokenPayloads(),
		workflowPermissionsPayloads(),
		actionsVariablePayloads(),
		actionsSecretPayloads(),
		actionsPermissionsPayloads(),
		actionsSettingsPayloads(),
		teamPayloads(),
		blockPayloads(),
		socialPayloads(),
		starPayloads(),
		profilePayloads(),
		issueTypePayloads(),
		workflowRunsPayloads(),
	)
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	p, ok := ev.Payload.(payload)
	if !ok {
		return fmt.Errorf("%w: %T is not an organisation event", eventlog.ErrInvalid, ev.Payload)
	}
	if err := d.CheckActing(ev); err != nil {
		return err
	}
	if err := reservedActorID(ev); err != nil {
		return err
	}
	return p.check(d, ev)
}

// CheckActing validates an event's Installation: none, or an installation of
// the App whose bot is the actor, not suspended. Every domain whose events a bot may cause
// calls it (prdomain too), so a write can't claim another App's reach. An event made with
// a job's token (Event.Job) needs one that was good then.
func (d *Domain) CheckActing(ev eventlog.Event) error {
	if ev.Job != 0 {
		return d.checkJob(ev)
	}
	if ev.Installation == 0 {
		return nil
	}
	in := d.installationByID(ev.Installation)
	if in == nil {
		return fmt.Errorf("%w: installation %d", eventlog.ErrReference, ev.Installation)
	}
	if fold(in.app+BotSuffix) != fold(ev.Actor) {
		return fmt.Errorf("%w: %q can't act through installation %d, which is %s's", eventlog.ErrInvalid, ev.Actor, ev.Installation, in.app)
	}
	if in.suspended != nobody {
		return fmt.Errorf("%w: %q can't act through installation %d, which is suspended", eventlog.ErrNotAllowed, ev.Actor, ev.Installation)
	}
	return nil
}

// Apply implements eventlog.Domain.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(payload); ok {
		d.last = ev.At
		p.apply(d, ev)
		for _, f := range d.applied {
			f(ev)
		}
	}
}

var _ eventlog.Taker = (*Domain)(nil)

// TakesUntil implements eventlog.Taker: a repository's creation is answered once GitHub has
// set it up (captured, new-repos; SetSetupDelay).
func (d *Domain) TakesUntil(ev eventlog.Event) time.Time {
	p, ok := ev.Payload.(RepoCreated)
	if !ok {
		return time.Time{}
	}
	if r := d.repos[fold(p.Owner+"/"+p.Name)]; r != nil {
		return r.setUpAt
	}
	return time.Time{}
}

// OnApplied registers f to run once each of the domain's events is applied, for a domain
// built on this one (prdomain.New) that something of it brings on.
func (d *Domain) OnApplied(f func(eventlog.Event)) { d.applied = append(d.applied, f) }

// Last is when the domain's last event was.
func (d *Domain) Last() time.Time { return d.last }

// AccountID is the database ID of a user, organisation or App's bot: the
// sequence of the event that created it (internal/ids). The second result is
// false for the harness actor and for logins that don't exist.
func (d *Domain) AccountID(login string) (int64, bool) {
	if slug, ok := strings.CutSuffix(login, BotSuffix); ok {
		if a := d.apps[fold(slug)]; a != nil {
			return a.id, true
		}
		return 0, false
	}
	if u := d.users[fold(login)]; u != nil {
		return u.id, true
	}
	if o := d.orgs[fold(login)]; o != nil {
		return o.id, true
	}
	return 0, false
}

// RepoInfo is what a later domain needs to know about a repository.
type RepoInfo struct {
	// ID is the repository's database ID: the sequence of the event that
	// created it. A repository deleted and created again under the same name
	// has a new one.
	ID int64
	// FullName is "owner/name" as the repository spells it.
	FullName string
	// OwnerIsOrg is true for an organisation's repository, false for a
	// user's.
	OwnerIsOrg bool
	// Private is true for a private repository.
	Private bool
	// Plan is the name of the owning organisation's plan (OrgPlanSet), "" for
	// one never set and for a user's repository.
	Plan string
	// Fork is true for a fork.
	Fork bool
	// DefaultBranch is the repository's current default branch.
	DefaultBranch string
	// Archived repositories are read-only.
	Archived bool
	// Origin is the facts of the initial commit, nil if the repository was
	// created empty.
	Origin *Origin
	// SetUpAt is when GitHub finished creating the repository, the set-up
	// delay after its creation: before then nothing can push to it. Zero for a
	// fork, which has no set-up time.
	SetUpAt time.Time
	// Settings are the repository's settings (RepoSettings), as set: the
	// merge methods and commit message defaults a merge follows.
	Settings RepoSettings
}

// Repo returns facts about a repository, and false if it doesn't exist.
func (d *Domain) Repo(fullName string) (RepoInfo, bool) {
	r, ok := d.repos[fold(fullName)]
	if !ok {
		return RepoInfo{}, false
	}
	plan := ""
	if o := d.orgs[fold(r.owner)]; o != nil && r.ownerIsOrg {
		plan = o.plan
	}
	return RepoInfo{ID: r.id, FullName: r.fullName(), OwnerIsOrg: r.ownerIsOrg, Private: r.visibility == Private, Plan: plan, Fork: r.parent != "", DefaultBranch: r.defaultBranch, Archived: r.archived, Origin: r.origin, SetUpAt: r.setUpAt, Settings: r.settings}, true
}

// ActorExists reports whether login is something that can act: a user, an
// App's bot, or the harness.
func (d *Domain) ActorExists(login string) bool {
	if login == HarnessActor {
		return true
	}
	if slug, ok := strings.CutSuffix(login, BotSuffix); ok {
		_, found := d.apps[fold(slug)]
		return found
	}
	_, found := d.users[fold(login)]
	return found
}

// isBot reports whether login is the bot of a registered App.
func (d *Domain) isBot(login string) bool {
	slug, ok := strings.CutSuffix(login, BotSuffix)
	return ok && d.apps[fold(slug)] != nil
}

// IsBot reports whether login is the bot of a registered App.
func (d *Domain) IsBot(login string) bool { return d.isBot(login) }

// RepoExists reports whether the repository "owner/name" exists.
func (d *Domain) RepoExists(fullName string) bool {
	_, ok := d.repos[fold(fullName)]
	return ok
}

// Permission is the actor's effective permission on a repository, by the rule
// in docs/domain.md: the highest of organisation ownership, base permission
// for members, a direct collaboration, and read on a public repository. An
// App's bot gets what its installation gives (believed: a coarse
// approximation of GitHub's per-resource permissions, invented for the twin:
// write if any permission is write or admin, else read; see card 081,
// which models them). The result is None when the
// actor can't see the repository, and ok is false if there is no such
// repository. A member's teams count, with their parents' grants (card 070).
func (d *Domain) Permission(actor, fullName string) (p Permission, ok bool) {
	r, ok := d.repos[fold(fullName)]
	if !ok {
		return None, false
	}
	return d.effective(actor, through{}, r), true
}

// PermissionOf is Permission for the event's actor, through the
// installation it acted with (Event.Installation), if any: what a write's
// check asks.
func (d *Domain) PermissionOf(ev eventlog.Event, fullName string) (p Permission, ok bool) {
	r, ok := d.repos[fold(fullName)]
	if !ok {
		return None, false
	}
	return d.acting(ev, r), true
}

// BotGrant is the level ("read", "write", "admin") of one of the App
// permissions (such as "statuses") that the event's actor, an App's bot,
// holds on a repository through its installation, and "" if the actor isn't
// a bot, its installation doesn't cover the repository, or it lacks the
// permission. A write whose resource has its own App permission (a commit
// status, card 139) checks it in place of BotLevel's coarse role.
func (d *Domain) BotGrant(ev eventlog.Event, fullName, permission string) string {
	r, ok := d.repos[fold(fullName)]
	if ok && ev.Job != 0 {
		return d.jobGrant(ev.Job, r)[permission]
	}
	if !ok || !r.ownerIsOrg {
		return ""
	}
	slug, ok := strings.CutSuffix(ev.Actor, BotSuffix)
	if !ok {
		return ""
	}
	inst := d.installations[installKey(r.owner, slug)]
	if inst == nil || (ev.Installation != 0 && inst.id != ev.Installation) ||
		(inst.selection == SelectionSelected && !inst.repos[r.id]) {
		return ""
	}
	return inst.permissions[permission]
}

// acting is the event's actor's effective permission on r, through its
// installation if it acted with one.
func (d *Domain) acting(ev eventlog.Event, r *repo) Permission {
	return d.effective(ev.Actor, through{ev.Installation, ev.Job}, r)
}

// Network is the root of a repository's fork network: the repository its
// chain of parents starts from, itself if it isn't a fork, as "owner/name".
// Repositories with the same root are one network, which shares its commits
// on GitHub (a pull request's head may be in any fork of its base's
// network). ok is false if there is no such repository.
func (d *Domain) Network(fullName string) (root string, ok bool) {
	r, found := d.repos[fold(fullName)]
	if !found {
		return "", false
	}
	for r.parent != "" {
		p := d.repos[fold(r.parent)]
		if p == nil {
			break // a source can't be deleted while it has forks, so this doesn't happen
		}
		r = p
	}
	return r.fullName(), true
}

// Parent returns the full name of the repository this one was forked from.
func (d *Domain) Parent(fullName string) (parent string, ok bool) {
	r, found := d.repos[fold(fullName)]
	if !found || r.parent == "" {
		return "", false
	}
	return r.parent, true
}

// CanRead reports whether the actor can see the repository, which is the rule
// behind a 404 on REST and NOT_FOUND on GraphQL for private repositories.
func (d *Domain) CanRead(actor, fullName string) bool {
	p, ok := d.Permission(actor, fullName)
	return ok && p.AtLeast(Read)
}

// CanReadOf is CanRead for the event's actor, through its installation
// (Event.Installation), if it acted with one.
func (d *Domain) CanReadOf(ev eventlog.Event, fullName string) bool {
	p, ok := d.PermissionOf(ev, fullName)
	return ok && p.AtLeast(Read)
}

// through is what a bot acted through: an installation, a job's token, or neither.
type through struct{ installation, job int64 }

func (d *Domain) effective(actor string, by through, r *repo) Permission {
	return d.access(actor, by, r).Permission()
}

// access is what the permission rule reads about the actor and the repository.
func (d *Domain) access(actor string, by through, r *repo) Access {
	a := Access{Public: r.visibility == Public}
	if by.job != 0 {
		if perms := d.jobGrant(by.job, r); perms != nil {
			a.Bot = BotLevel(perms)
		}
		return a
	}
	if p, ok := r.collaborators[fold(actor)]; ok {
		a.Direct = p
	}
	if !r.ownerIsOrg {
		a.UserOwner = fold(actor) == fold(r.owner)
		return a
	}
	o := d.orgs[fold(r.owner)]
	m := o.members[fold(actor)]
	a.OrgMember = m != nil && !m.pending
	a.OrgOwner = o.isOwner(actor)
	a.Base = o.BasePermission
	a.Bot = d.botPermission(actor, by.installation, o, r)
	a.Team = d.teamGrant(o, actor, r)
	return a
}

// Access is everything the effective-permission rule reads about one actor and
// one repository. Domain computes it from its index and the projection from
// its tables, and both ask Permission, so the rule exists once.
type Access struct {
	// Public is true if the repository is public.
	Public bool
	// Direct is the actor's direct collaboration, or None.
	Direct Permission
	// UserOwner is true if the repository is a user's own and the actor is
	// that user.
	UserOwner bool
	// OrgOwner is true if the repository belongs to an organisation the actor
	// owns (an active owner).
	OrgOwner bool
	// OrgMember is true if the repository belongs to an organisation the actor
	// is an active member of (owners included).
	OrgMember bool
	// Base is the organisation's base permission; it only counts for members.
	Base Permission
	// Bot is what the actor's App installation grants on this repository, or
	// None (see BotLevel).
	Bot Permission
	// Team is the highest grant of the actor's teams in the organisation,
	// their parents' included (a child team inherits its parent's
	// repositories), or None. It only counts for a member.
	Team Permission
}

// Permission is the highest of the grants in docs/domain.md "Effective
// permission": read on a public repository, a direct collaboration, admin for
// the owner, the organisation's base permission for a member, and an App
// installation's grant, and for a member their teams' grants.
func (a Access) Permission() Permission {
	best := None
	raise := func(p Permission) {
		if p.Rank() > best.Rank() {
			best = p
		}
	}
	if a.Public {
		raise(Read)
	}
	raise(a.Direct)
	if a.UserOwner {
		raise(Admin)
	}
	if a.OrgOwner {
		raise(Admin)
	}
	if a.OrgMember {
		raise(a.Base)
		raise(a.Team)
	}
	raise(a.Bot)
	return best
}

// Granted is Permission without what the repository's visibility gives anyone:
// what the actor has been given there. A package linked to a repository inherits
// this (docs/packages.md), as a public repository's package may be private.
func (a Access) Granted() Permission {
	a.Public = false
	return a.Permission()
}

// mayCreateRepos reports whether login can create a repository with the
// visibility in the org.
func (o *org) mayCreateRepos(login string, vis Visibility) bool {
	if o.isOwner(login) {
		return true
	}
	m := o.members[fold(login)]
	return o.MembersCanCreate(vis) && m != nil && !m.pending
}

// botPermission is a bot's role on an organisation's repository from its
// App's installation there. An event made with an installation token names
// its installation (Event.Installation), and reaches only that
// installation's organisation: the bot is one actor for every installation
// of its App, but a token is one installation's (H2 of the security review;
// believed, GitHub's docs: an installation token reaches the repositories
// of the installation it was made for). A selected installation covers the
// repositories selected by ID, so one deleted and made again under the same
// name isn't covered.
//
// believed: the levels are invented, as the doc on Permission says.
func (d *Domain) botPermission(actor string, installation int64, o *org, r *repo) Permission {
	slug, ok := strings.CutSuffix(actor, BotSuffix)
	if !ok {
		return None
	}
	inst := d.installations[installKey(o.login, slug)]
	if inst == nil || (installation != 0 && inst.id != installation) ||
		(inst.selection == SelectionSelected && !inst.repos[r.id]) {
		return None
	}
	return BotLevel(inst.permissions)
}

// BotLevel is the role an installation's permissions give its bot on a
// repository the installation covers: what a repository's permissions object
// and the collaborator reads show, and what a write's domain rule checks.
// What each operation may do is decided per resource instead (card 081: the
// operation's accepted permissions, internal/github/rest
// internal/github/optable). Believed, from what each permission allows:
// administration at write or above is admin, contents at write or above is
// write, and anything else is read, which metadata (every App's) gives.
func BotLevel(permissions map[string]string) Permission {
	switch {
	case LevelRank(permissions["administration"]) >= LevelRank("write"):
		return Admin
	case LevelRank(permissions["contents"]) >= LevelRank("write"):
		return Write
	}
	return Read
}

func installKey(orgLogin, slug string) string { return fold(orgLogin) + "/" + fold(slug) }

// accountTaken reports whether a login is in use by a user or organisation, or
// is GitHub's own.
func (d *Domain) accountTaken(login string) bool {
	return d.users[fold(login)] != nil || d.orgs[fold(login)] != nil || login == HarnessActor || IsWebFlow(login)
}

// requireActor returns an error unless ev's actor can act.
func (d *Domain) requireActor(ev eventlog.Event) error {
	if !d.ActorExists(ev.Actor) {
		return fmt.Errorf("%w: actor %q", eventlog.ErrReference, ev.Actor)
	}
	return nil
}

// requireUserActor returns an error unless ev's actor is a user (not a bot or
// the harness).
func (d *Domain) requireUserActor(ev eventlog.Event) error {
	if d.users[fold(ev.Actor)] == nil {
		return fmt.Errorf("%w: user actor %q", eventlog.ErrReference, ev.Actor)
	}
	return nil
}

func (d *Domain) org(login string) (*org, error) {
	o := d.orgs[fold(login)]
	if o == nil {
		return nil, fmt.Errorf("%w: organisation %q", eventlog.ErrReference, login)
	}
	return o, nil
}

func (d *Domain) user(login string) (*user, error) {
	u := d.users[fold(login)]
	if u == nil {
		return nil, fmt.Errorf("%w: user %q", eventlog.ErrReference, login)
	}
	return u, nil
}

func (d *Domain) repo(fullName string) (*repo, error) {
	r := d.repos[fold(fullName)]
	if r == nil {
		return nil, fmt.Errorf("%w: repository %q", eventlog.ErrReference, fullName)
	}
	return r, nil
}

// requireOwner returns the organisation, if ev's actor is an active owner.
func (d *Domain) requireOwner(orgLogin string, ev eventlog.Event) (*org, error) {
	if err := d.requireActor(ev); err != nil {
		return nil, err
	}
	o, err := d.org(orgLogin)
	if err != nil {
		return nil, err
	}
	if !o.isOwner(ev.Actor) {
		return nil, fmt.Errorf("%w: %q is not an owner of %s", eventlog.ErrNotAllowed, ev.Actor, o.login)
	}
	return o, nil
}

// requireRepoAdmin returns the repository, if ev's actor has admin on it.
func (d *Domain) requireRepoAdmin(fullName string, ev eventlog.Event) (*repo, error) {
	if err := d.requireActor(ev); err != nil {
		return nil, err
	}
	r, err := d.repo(fullName)
	if err != nil {
		return nil, err
	}
	if !d.acting(ev, r).AtLeast(Admin) {
		return nil, fmt.Errorf("%w: %q is not an admin of %s/%s", eventlog.ErrNotAllowed, ev.Actor, r.owner, r.name)
	}
	return r, nil
}

func (o *org) isOwner(login string) bool {
	m := o.members[fold(login)]
	return m != nil && !m.pending && m.role == RoleAdmin
}

// ownerCount counts active owners. believed: GitHub requires an organisation
// to keep at least one owner (its docs on removing owners), so callers refuse
// to remove or demote the last.
func (o *org) ownerCount() int {
	n := 0
	for _, m := range o.members {
		if !m.pending && m.role == RoleAdmin {
			n++
		}
	}
	return n
}

func (r *repo) fullName() string { return r.owner + "/" + r.name }
