package orgdomain

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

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
// creating it, unless the harness sets another delay (consistdomain.ConsistencySet). Its updated_at
// and pushed_at are then, whether it is empty or not, and so is an auto_init repository's initial
// commit: captured on six repositories of ghtwin-lab (2026-11-28 and 2026-12-02), 1 to 3 s, two of
// them empty. The twin takes the middle, 2 s, which keeps GitHub's order (created_at, then
// updated_at and pushed_at, then the default labels).
const SetupTime = 2 * time.Second

// Payloads are the content of every type of write of the organisation domain. Each list is beside its
// types.
func Payloads() []eventlog.Payload {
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

// Access is everything the effective-permission rule reads about one actor and
// one repository.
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
