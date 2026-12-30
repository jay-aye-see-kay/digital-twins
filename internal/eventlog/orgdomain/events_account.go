package orgdomain

import (
	"errors"
	"fmt"
	"reflect"
	"time"
	_ "time/tzdata" // a user's time zone is found the same on every machine

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for accounts: users, and organisations with their profile,
// settings and plan.
const (
	TypeUserCreated        eventlog.Type = "user_created"
	TypeUserProfileChanged eventlog.Type = "user_profile_changed"
	TypeUserTwoFactorSet   eventlog.Type = "user_two_factor_set"
	TypeUserFlagged        eventlog.Type = "user_flagged"
	TypeOrgCreated         eventlog.Type = "org_created"
	TypeOrgProfileChanged  eventlog.Type = "org_profile_changed"
	TypeOrgSettingChanged  eventlog.Type = "org_setting_changed"
	TypeOrgPlanSet         eventlog.Type = "org_plan_set"
)

func accountPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		UserCreated{}, UserProfileChanged{}, UserTwoFactorSet{}, UserFlagged{}, OrgCreated{}, OrgProfileChanged{}, OrgSettingChanged{},
		OrgPlanSet{},
	}
}

// UserCreated is a user signing up. The actor is the new user. The user's
// database ID is the event's.
type UserCreated struct {
	Login string `json:"login"`
	Name  string `json:"name,omitempty"`
	// Email is the public email, empty if private.
	Email string `json:"email,omitempty"`
	Bio   string `json:"bio,omitempty"`
	// TimeZone is the IANA zone GitHub last knew the user in, empty for
	// none: a commit or tag the API makes for them without a date is dated
	// in it (card 108, captured), and the few times REST renders in local
	// time are in it for them (docs/rest-organisation.md). It isn't shown
	// itself.
	TimeZone string `json:"time_zone,omitempty"`
}

// EventType implements eventlog.Payload.
func (UserCreated) EventType() eventlog.Type { return TypeUserCreated }

func (p UserCreated) check(d *Domain, ev eventlog.Event) error {
	if err := validLogin(p.Login); err != nil {
		return err
	}
	if p.TimeZone != "" {
		if _, err := time.LoadLocation(p.TimeZone); err != nil || p.TimeZone == "Local" {
			return fmt.Errorf("%w: time zone %q", eventlog.ErrInvalid, p.TimeZone)
		}
	}
	if ev.Actor != p.Login {
		return fmt.Errorf("%w: a user is created by themselves, not %q", eventlog.ErrNotAllowed, ev.Actor)
	}
	if d.accountTaken(p.Login) {
		return fmt.Errorf("%w: login %q", eventlog.ErrExists, p.Login)
	}
	return nil
}

func (p UserCreated) apply(d *Domain, ev eventlog.Event) {
	d.users[fold(p.Login)] = &user{login: p.Login, id: ev.Seq}
}

// UserProfileChanged is a user editing their own profile. Only the fields
// that are set change; an empty string clears one (card 067: the fields
// GET /users/{username} and GraphQL's User show).
type UserProfileChanged struct {
	Login string  `json:"login"`
	Name  *string `json:"name,omitempty"`
	Email *string `json:"email,omitempty"`
	Bio   *string `json:"bio,omitempty"`
	// The rest of the profile (card 067). Blog is the website, REST's blog
	// and GraphQL's websiteUrl. Hireable is "Available for hire", null on
	// REST until set. Pronouns are GraphQL's alone.
	Company         *string `json:"company,omitempty"`
	Location        *string `json:"location,omitempty"`
	Blog            *string `json:"blog,omitempty"`
	TwitterUsername *string `json:"twitter_username,omitempty"`
	Hireable        *bool   `json:"hireable,omitempty"`
	Pronouns        *string `json:"pronouns,omitempty"`
}

// changesNothing says whether the event sets no field.
func (p UserProfileChanged) changesNothing() bool {
	return p.Name == nil && p.Email == nil && p.Bio == nil && p.Company == nil && p.Location == nil &&
		p.Blog == nil && p.TwitterUsername == nil && p.Hireable == nil && p.Pronouns == nil
}

// EventType implements eventlog.Payload.
func (UserProfileChanged) EventType() eventlog.Type { return TypeUserProfileChanged }

func (p UserProfileChanged) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.user(p.Login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.Login) {
		return fmt.Errorf("%w: only %q can edit their profile, not %q", eventlog.ErrNotAllowed, p.Login, ev.Actor)
	}
	if p.changesNothing() {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	return nil
}

func (UserProfileChanged) apply(*Domain, eventlog.Event) {}

// TwoFactor is how a user signs in with a second factor, as far as GitHub's
// member filters tell them apart: not at all, by SMS (which GitHub calls
// insecure: GET /orgs/{org}/members?filter=2fa_insecure), or by a method it
// doesn't (an authenticator app, a security key or a passkey).
type TwoFactor string

// Two-factor states. A new user has TwoFactorOff.
const (
	TwoFactorOff    TwoFactor = "off"
	TwoFactorSMS    TwoFactor = "sms"
	TwoFactorSecure TwoFactor = "secure"
)

// UserTwoFactorSet is a user turning two-factor authentication on or off, or
// changing its method.
//
// Not modelled: what an organisation that requires two-factor
// authentication does about it (GitHub removes a member or outside
// collaborator who turns it off, and refuses to let anyone in without it).
// The story keeps such an organisation's people enabled.
type UserTwoFactorSet struct {
	Login  string    `json:"login"`
	Method TwoFactor `json:"method"`
}

// EventType implements eventlog.Payload.
func (UserTwoFactorSet) EventType() eventlog.Type { return TypeUserTwoFactorSet }

func (p UserTwoFactorSet) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.user(p.Login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.Login) {
		return fmt.Errorf("%w: only %q can set their two-factor authentication, not %q", eventlog.ErrNotAllowed, p.Login, ev.Actor)
	}
	switch p.Method {
	case TwoFactorOff, TwoFactorSMS, TwoFactorSecure:
		return nil
	default:
		return fmt.Errorf("%w: two-factor method %q", eventlog.ErrInvalid, p.Method)
	}
}

func (UserTwoFactorSet) apply(*Domain, eventlog.Event) {}

// ErrFlagged is a refusal because the acting account is flagged
// (UserFlagged). It is wrapped beside eventlog.ErrNotAllowed, so an
// operation that maps ErrNotAllowed answers it, and one that has GitHub's
// own wording for a flagged account can tell it apart with errors.Is.
var ErrFlagged = errors.New("flagged")

// UserFlagged is GitHub flagging an account as spam, which the harness
// tells: GitHub's decision, not the user's, and nothing the API does.
//
// Modelled: a flagged user can't accept an organisation invitation, 422
// (captured: org-lifecycle, ghtwin-charlie, flagged since signing up on
// 2026-11-28); user search never finds it, and its repository searches are
// a 422 (captured: org-users, charlie; search, ghtwin-admin, flagged on
// 2026-12-13). Not modelled yet, and declared: GitHub hides a flagged
// account's profile (GET /users/{username} is 404 to everyone, its
// hovercard 422, docs/test-org.md), its comments and reactions, though its
// own token, GET /user and invitations to it all work.
type UserFlagged struct {
	Login string `json:"login"`
}

// EventType implements eventlog.Payload.
func (UserFlagged) EventType() eventlog.Type { return TypeUserFlagged }

func (p UserFlagged) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) flags an account, not %q", eventlog.ErrNotAllowed, HarnessActor, ev.Actor)
	}
	_, err := d.user(p.Login)
	return err
}

func (p UserFlagged) apply(d *Domain, _ eventlog.Event) { d.users[fold(p.Login)].flagged = true }

// OrgCreated is a user creating an organisation, and becoming its first
// owner. A new organisation has DefaultSettings.
//
// The harness may create one too: an organisation the world holds only as
// GitHub's record of it, with no members, such as GitHub's first
// organisations that GET /organizations pages through (the fidelity lab
// tells them). Nobody owns it, so nobody can change it.
type OrgCreated struct {
	Login string `json:"login"`
	Name  string `json:"name,omitempty"`
	// Description is the profile's description: nil for none, which GitHub
	// shows as null, and "" for an empty one, which it shows as "" (observed
	// 2026-12-03, org-users: both among its first organisations).
	Description *string `json:"description,omitempty"`
	Email       string  `json:"email,omitempty"`
	Location    string  `json:"location,omitempty"`
}

// EventType implements eventlog.Payload.
func (OrgCreated) EventType() eventlog.Type { return TypeOrgCreated }

func (p OrgCreated) check(d *Domain, ev eventlog.Event) error {
	if err := validLogin(p.Login); err != nil {
		return err
	}
	if ev.Actor != HarnessActor {
		if err := d.requireUserActor(ev); err != nil {
			return err
		}
	}
	if d.accountTaken(p.Login) {
		return fmt.Errorf("%w: login %q", eventlog.ErrExists, p.Login)
	}
	return nil
}

func (p OrgCreated) apply(d *Domain, ev eventlog.Event) {
	members := map[string]*member{}
	if ev.Actor != HarnessActor {
		members[fold(ev.Actor)] = &member{role: RoleAdmin}
	}
	d.orgs[fold(p.Login)] = &org{
		login:    p.Login,
		id:       ev.Seq,
		members:  members,
		Settings: DefaultSettings(),
	}
	d.addDefaultIssueTypes(p.Login, ev.Seq) // card 090
}

// OrgProfileChanged is an owner editing the profile. Only set fields change.
type OrgProfileChanged struct {
	Org         string  `json:"org"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Email       *string `json:"email,omitempty"`
	Location    *string `json:"location,omitempty"`
}

// EventType implements eventlog.Payload.
func (OrgProfileChanged) EventType() eventlog.Type { return TypeOrgProfileChanged }

func (p OrgProfileChanged) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.requireOwner(p.Org, ev); err != nil {
		return err
	}
	if p.Name == nil && p.Description == nil && p.Email == nil && p.Location == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	return nil
}

func (OrgProfileChanged) apply(*Domain, eventlog.Event) {}

// OrgSettingChanged is an owner changing the organisation's settings. Only
// set fields change. members_can_create_repositories sets the public,
// private and internal flags together, as GitHub's closing-down setting
// does (believed: GitHub's description of PATCH /orgs/{org}); a flag set
// alongside it wins.
type OrgSettingChanged struct {
	Org                                           string      `json:"org"`
	DefaultRepositoryPermission                   *Permission `json:"default_repository_permission,omitempty"`
	TwoFactorRequired                             *bool       `json:"two_factor_required,omitempty"`
	MembersCanCreateRepositories                  *bool       `json:"members_can_create_repositories,omitempty"`
	MembersCanCreatePublicRepositories            *bool       `json:"members_can_create_public_repositories,omitempty"`
	MembersCanCreatePrivateRepositories           *bool       `json:"members_can_create_private_repositories,omitempty"`
	MembersCanCreateInternalRepositories          *bool       `json:"members_can_create_internal_repositories,omitempty"`
	MembersCanForkPrivateRepos                    *bool       `json:"members_can_fork_private_repositories,omitempty"`
	MembersCanChangeRepoVisibility                *bool       `json:"members_can_change_repo_visibility,omitempty"`
	MembersCanDeleteRepositories                  *bool       `json:"members_can_delete_repositories,omitempty"`
	WebCommitSignoffRequired                      *bool       `json:"web_commit_signoff_required,omitempty"`
	DefaultRepositoryBranch                       *string     `json:"default_repository_branch,omitempty"`
	BillingEmail                                  *string     `json:"billing_email,omitempty"`
	HasOrganizationProjects                       *bool       `json:"has_organization_projects,omitempty"`
	HasRepositoryProjects                         *bool       `json:"has_repository_projects,omitempty"`
	MembersCanCreatePages                         *bool       `json:"members_can_create_pages,omitempty"`
	MembersCanCreatePublicPages                   *bool       `json:"members_can_create_public_pages,omitempty"`
	MembersCanCreatePrivatePages                  *bool       `json:"members_can_create_private_pages,omitempty"`
	MembersCanInviteOutsideCollaborators          *bool       `json:"members_can_invite_outside_collaborators,omitempty"`
	MembersCanDeleteIssues                        *bool       `json:"members_can_delete_issues,omitempty"`
	MembersCanCreateTeams                         *bool       `json:"members_can_create_teams,omitempty"`
	MembersCanViewDependencyInsights              *bool       `json:"members_can_view_dependency_insights,omitempty"`
	ReadersCanCreateDiscussions                   *bool       `json:"readers_can_create_discussions,omitempty"`
	DisplayCommenterFullName                      *bool       `json:"display_commenter_full_name_setting_enabled,omitempty"`
	DeployKeysEnabled                             *bool       `json:"deploy_keys_enabled_for_repositories,omitempty"`
	AdvancedSecurityForNewRepos                   *bool       `json:"advanced_security_enabled_for_new_repositories,omitempty"`
	DependabotAlertsForNewRepos                   *bool       `json:"dependabot_alerts_enabled_for_new_repositories,omitempty"`
	DependabotSecurityUpdatesForNewRepos          *bool       `json:"dependabot_security_updates_enabled_for_new_repositories,omitempty"`
	DependencyGraphForNewRepos                    *bool       `json:"dependency_graph_enabled_for_new_repositories,omitempty"`
	SecretScanningForNewRepos                     *bool       `json:"secret_scanning_enabled_for_new_repositories,omitempty"`
	SecretScanningPushProtectionForNewRepos       *bool       `json:"secret_scanning_push_protection_enabled_for_new_repositories,omitempty"`
	SecretScanningPushProtectionCustomLinkEnabled *bool       `json:"secret_scanning_push_protection_custom_link_enabled,omitempty"`
	SecretScanningPushProtectionCustomLink        *string     `json:"secret_scanning_push_protection_custom_link,omitempty"`
}

// EventType implements eventlog.Payload.
func (OrgSettingChanged) EventType() eventlog.Type { return TypeOrgSettingChanged }

func (p OrgSettingChanged) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.requireOwner(p.Org, ev); err != nil {
		return err
	}
	if !anySet(p) {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if bp := p.DefaultRepositoryPermission; bp != nil && !bp.validBase() {
		return fmt.Errorf("%w: base permission %q (want none, read, write or admin)", eventlog.ErrInvalid, *bp)
	}
	if b := p.DefaultRepositoryBranch; b != nil && *b == "" {
		return fmt.Errorf("%w: empty default repository branch", eventlog.ErrInvalid)
	}
	return nil
}

func (p OrgSettingChanged) apply(d *Domain, _ eventlog.Event) {
	p.Change(&d.orgs[fold(p.Org)].Settings)
}

// Change applies the event to settings: the domain's index and the
// projection both apply it through here.
func (p OrgSettingChanged) Change(s *Settings) {
	if p.DefaultRepositoryPermission != nil {
		s.BasePermission = *p.DefaultRepositoryPermission
	}
	if c := p.MembersCanCreateRepositories; c != nil {
		s.MembersCanCreatePublicRepos, s.MembersCanCreatePrivateRepos, s.MembersCanCreateInternalRepos = *c, *c, *c
	}
	setTo(&s.TwoFactorRequired, p.TwoFactorRequired)
	setTo(&s.MembersCanCreatePublicRepos, p.MembersCanCreatePublicRepositories)
	setTo(&s.MembersCanCreatePrivateRepos, p.MembersCanCreatePrivateRepositories)
	setTo(&s.MembersCanCreateInternalRepos, p.MembersCanCreateInternalRepositories)
	setTo(&s.MembersCanForkPrivateRepos, p.MembersCanForkPrivateRepos)
	setTo(&s.MembersCanChangeRepoVisibility, p.MembersCanChangeRepoVisibility)
	setTo(&s.MembersCanDeleteRepos, p.MembersCanDeleteRepositories)
	setTo(&s.WebCommitSignoffRequired, p.WebCommitSignoffRequired)
	setTo(&s.DefaultRepositoryBranch, p.DefaultRepositoryBranch)
	setTo(&s.BillingEmail, p.BillingEmail)
	setTo(&s.HasOrganizationProjects, p.HasOrganizationProjects)
	setTo(&s.HasRepositoryProjects, p.HasRepositoryProjects)
	setTo(&s.MembersCanCreatePages, p.MembersCanCreatePages)
	setTo(&s.MembersCanCreatePublicPages, p.MembersCanCreatePublicPages)
	setTo(&s.MembersCanCreatePrivatePages, p.MembersCanCreatePrivatePages)
	setTo(&s.MembersCanInviteOutsideCollaborators, p.MembersCanInviteOutsideCollaborators)
	setTo(&s.MembersCanDeleteIssues, p.MembersCanDeleteIssues)
	setTo(&s.MembersCanCreateTeams, p.MembersCanCreateTeams)
	setTo(&s.MembersCanViewDependencyInsights, p.MembersCanViewDependencyInsights)
	setTo(&s.ReadersCanCreateDiscussions, p.ReadersCanCreateDiscussions)
	setTo(&s.DisplayCommenterFullName, p.DisplayCommenterFullName)
	setTo(&s.DeployKeysEnabled, p.DeployKeysEnabled)
	setTo(&s.AdvancedSecurityForNewRepos, p.AdvancedSecurityForNewRepos)
	setTo(&s.DependabotAlertsForNewRepos, p.DependabotAlertsForNewRepos)
	setTo(&s.DependabotSecurityUpdatesForNewRepos, p.DependabotSecurityUpdatesForNewRepos)
	setTo(&s.DependencyGraphForNewRepos, p.DependencyGraphForNewRepos)
	setTo(&s.SecretScanningForNewRepos, p.SecretScanningForNewRepos)
	setTo(&s.SecretScanningPushProtectionForNewRepos, p.SecretScanningPushProtectionForNewRepos)
	setTo(&s.SecretScanningPushProtectionCustomLinkEnabled, p.SecretScanningPushProtectionCustomLinkEnabled)
	setTo(&s.SecretScanningPushProtectionCustomLink, p.SecretScanningPushProtectionCustomLink)
}

// setTo sets *dst to *v when v is set.
func setTo[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// AnySet reports whether a settings event (RepoSettingsChanged,
// OrgSettingChanged, OrgProfileChanged) sets any field, so changes something:
// the domain refuses one that doesn't, and a handler appends none.
func AnySet(p any) bool { return anySet(p) }

// anySet reports whether a settings event sets any field: every pointer
// field of the struct p, and of the structs it embeds.
func anySet(p any) bool {
	v := reflect.ValueOf(p)
	for sf, f := range v.Fields() {
		switch {
		case f.Kind() == reflect.Pointer && !f.IsNil():
			return true
		case sf.Anonymous && f.Kind() == reflect.Struct && anySet(f.Interface()):
			return true
		}
	}
	return false
}

// OrgPlanSet is the harness setting an organisation's plan, which GitHub's
// billing does in reality. Seats filled are derived by the projection.
type OrgPlanSet struct {
	Org          string `json:"org"`
	Name         string `json:"name"`
	Space        int    `json:"space"`
	PrivateRepos int    `json:"private_repos"`
	Seats        int    `json:"seats"`
}

// EventType implements eventlog.Payload.
func (OrgPlanSet) EventType() eventlog.Type { return TypeOrgPlanSet }

func (p OrgPlanSet) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != HarnessActor {
		return fmt.Errorf("%w: only the harness sets a plan, not %q", eventlog.ErrNotAllowed, ev.Actor)
	}
	if _, err := d.org(p.Org); err != nil {
		return err
	}
	if p.Name == "" || p.Space < 0 || p.PrivateRepos < 0 || p.Seats < 0 {
		return fmt.Errorf("%w: plan needs a name and non-negative numbers", eventlog.ErrInvalid)
	}
	return nil // but for prproj's Objects
}

func (p OrgPlanSet) apply(d *Domain, _ eventlog.Event) { d.orgs[fold(p.Org)].plan = p.Name }
