package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Representations of accounts: the simple-user a member, an owner and a
// collaborator are, the public-user of GET /user and /users/{user}, and an
// organisation as organization-simple (in lists) and organization-full.
// Each is built as an obj and decoded into the generated type by the
// operation (rep.go), so it can't hold a field fields.txt doesn't serve.

func timestamp(t time.Time) string { return projection.FormatTime(t) }

// zoneOf is the time zone of the few timestamps GitHub renders in local time
// rather than UTC: an organisation invitation's, an App installation's and a
// signing key's to who reads them, and a branch protection rule's in its
// webhook to who changed it. It is where GitHub last knew the user to be
// (Account.Zone), and UTC for whoever has no such place: nobody, an App, or a
// user GitHub knows none of.
//
// Every one captured is in +11:00 with milliseconds,
// "2026-11-28T23:54:52.000+11:00" (org-users 001, 015, 616; scopes 063), read
// by the lab's owner, in Melbourne, who had also made each; an App's JWT gets
// the same times in UTC (org-apps 003 and 004). Believed: so the zone is the
// reader's, not the maker's.
func (s *service) zoneOf(ctx context.Context, login auth.Viewer) (*time.Location, error) {
	if login == "" || strings.HasSuffix(string(login), orgdomain.BotSuffix) {
		return time.UTC, nil
	}
	a, err := s.reader.User(ctx, string(login))
	if errors.Is(err, orgproj.ErrNotFound) {
		return time.UTC, nil
	}
	if err != nil {
		return nil, fmt.Errorf("time zone of %s: %w", login, err)
	}
	return a.Zone(), nil
}

// localTimestamp is t in a zone (zoneOf) with milliseconds: an offset, or Z in
// UTC (captured: org-apps 003).
func localTimestamp(t time.Time, zone *time.Location) string {
	return t.In(zone).Format("2006-01-02T15:04:05.000Z07:00")
}

func avatar(id int64) string { return urls.Avatar(id, nil) }

func optString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// nextGlobalIDHeader asks for node IDs in the current format: GitHub's
// oldest accounts keep legacy IDs (MDQ6VXNlcjQ3Mzk0MjAw), and with it give
// the new form (observed, docs/domain-pull-requests.md; card 086).
const nextGlobalIDHeader = "X-Github-Next-Global-Id"

// accountNode is an account's node ID: its own (legacy for GitHub's oldest
// accounts, orgproj.LegacyNodesBefore), or the current format when the
// request asks with X-Github-Next-Global-ID.
func (x *exchange) accountNode(a orgproj.Actor) string {
	if x.nextGlobalID {
		return a.NextNodeID()
	}
	return a.NodeID()
}

// simpleUser is the simple-user of an account: a member, an owner, a
// collaborator's identity. type is "Organization" for an organisation (a
// repository's owner) and "Bot" for an App's bot.
//
// A bot's login ends "[bot]", escaped in its API URLs, and its page and
// avatar are its App's (observed 2026-11-29 on
// copilot-pull-request-reviewer[bot]: url /users/copilot-pull-request-reviewer%5Bbot%5D,
// html_url https://github.com/apps/copilot-pull-request-reviewer and avatar
// /in/<app id>). The twin gives a bot its App's ID, so the avatar is by ID.
func (x *exchange) simpleUser(a orgproj.Actor) *obj {
	html, av := accountPage(a)
	o := newObj().
		set("login", a.Login).set("id", a.ID).set("node_id", x.accountNode(a)).
		set("avatar_url", av).set("gravatar_id", gravatarID).
		set("url", x.userAPI(a)).set("html_url", html)
	for _, t := range accountTemplates() {
		o.set(t.field, x.userAPI(a)+t.suffix)
	}
	return o.set("type", a.Kind).set("user_view_type", userViewType).set("site_admin", siteAdmin(a))
}

// accountPage is an account's web page and avatar: a bot's are its App's.
func accountPage(a orgproj.Actor) (html, av string) {
	if slug, ok := strings.CutSuffix(a.Login, orgdomain.BotSuffix); ok && a.Kind == orgproj.KindBot {
		return webURL + "apps/" + slug, urls.AppAvatar(a.ID, nil)
	}
	return webURL + a.Login, avatar(a.ID)
}

// permissions is the permissions object of a permission: cumulative flags
// (believed from the docs, observed for write: push, triage and pull; and
// for read: pull only). None is all false.
func permissions(p orgdomain.Permission) *obj {
	return newObj().
		set("admin", p.AtLeast(orgdomain.Admin)).
		set("maintain", p.AtLeast(orgdomain.Maintain)).
		set("push", p.AtLeast(orgdomain.Write)).
		set("triage", p.AtLeast(orgdomain.Triage)).
		set("pull", p.AtLeast(orgdomain.Read))
}

// roleName is the role of a permission as REST names it, and "" for none
// (observed 2026-11-29: a user with no access has role_name "").
func roleName(p orgdomain.Permission) string {
	if p == orgdomain.None {
		return ""
	}
	return string(p)
}

// legacyPermission is the permission attribute of the collaborator
// permission endpoint: admin, write, read or none, with maintain as write
// and triage as read (from the spec's description).
func legacyPermission(p orgdomain.Permission) string {
	switch p {
	case orgdomain.Admin:
		return "admin"
	case orgdomain.Maintain, orgdomain.Write:
		return "write"
	case orgdomain.Triage, orgdomain.Read:
		return "read"
	case orgdomain.None:
	}
	return "none"
}

// collaborator is a collaborator: the simple-user fields with the
// collaborator's permissions and role.
func (x *exchange) collaborator(a orgproj.Account, p orgdomain.Permission) *obj {
	return x.simpleUser(a.Actor).set("permissions", permissions(p)).set("role_name", roleName(p))
}

// publicUser is the public-user of GET /users/{user}. publicRepos is the
// number of public repositories the account owns. withNotificationEmail adds
// the field GET /user has beyond it (observed 2026-11-29: always null). The
// profile's unset fields are null, but blog, which is "" (observed; card 067
// for the rest). followers and following are counted from the follows
// (card 068).
func (x *exchange) publicUser(a orgproj.Account, p orgproj.Profile, publicRepos int, f follows, withNotificationEmail bool) *obj {
	blog := any(userBlog)
	if p.Blog != nil {
		blog = *p.Blog
	}
	var hireable any
	if p.Hireable != nil {
		hireable = *p.Hireable
	}
	o := x.simpleUser(a.Actor).
		set("name", optString(a.Name)).set("company", optString(p.Company)).set("blog", blog).
		set("location", optString(a.Location)).set("email", optString(a.Email)).
		set("hireable", hireable).set("bio", optString(a.Description)).set("twitter_username", optString(p.TwitterUsername)).
		set("public_repos", publicRepos).set("public_gists", accountCount(a.Actor)).
		set("followers", f.followers).set("following", f.following).
		set("created_at", timestamp(a.CreatedAt)).set("updated_at", timestamp(a.UpdatedAt))
	return o.setIf(withNotificationEmail, "notification_email", nil)
}

// privateView is whether the viewer's own account is shown to them in
// private: to a classic token with the user scope (captured: org-writes
// profile-1, alpha's GET /user with it; every other capture's GET /user,
// without it, is public).
func (x *exchange) privateView() bool {
	return x.cred.OAuth && orgdomain.Grants(x.cred.Scopes, scopeUser)
}

// User's plan as GitHub shows it to the user: GitHub Free's (captured:
// alpha, org-writes profile-1). The twin doesn't model a user's plan, and
// every persona is on Free.
const (
	userPlanName          = "free"
	userPlanSpace         = 976562499
	userPlanCollaborators = 0
	userPlanPrivateRepos  = 10000
)

// privateUser adds what a user sees of their own account to its
// public-user o: user_view_type "private", the private counts, two-factor
// authentication and the plan (captured: org-writes profile-1).
func (x *exchange) privateUser(o *obj, p orgproj.UserPrivate) {
	o.set("user_view_type", "private").
		set("private_gists", 0). // nothing makes a gist
		set("total_private_repos", p.PrivateRepos).set("owned_private_repos", p.PrivateRepos).
		set(keyDiskUsage, p.DiskUsage).set(keyCollaborators, p.Collaborators).
		set("two_factor_authentication", p.TwoFactor).
		set("plan", newObj().set("collaborators", userPlanCollaborators).set("name", userPlanName).
			set("space", userPlanSpace).set("private_repos", userPlanPrivateRepos))
}

// orgSimple is organization-simple: an organisation in a list or inside a
// membership.
func (x *exchange) orgSimple(a orgproj.Account) *obj {
	o := newObj().
		set("login", a.Login).set("id", a.ID).set("node_id", x.accountNode(a.Actor)).
		set("url", x.orgAPI(a.Actor))
	for _, t := range orgTemplates() {
		o.set(t.field, x.orgAPI(a.Actor)+t.suffix)
	}
	return o.set("avatar_url", avatar(a.ID)).set("description", optString(a.Description))
}

// orgFull is organization-full, in the three tiers GitHub shows (observed
// 2026-11-29 for an owner, a plain member, a non-member and an anonymous
// caller; every field of them captured 2026-12-02 and 2026-12-03, org-reads
// and org-users):
//
//   - everyone gets the profile, the public repository count and
//     has_organization_projects and has_repository_projects;
//   - a member also gets the plan, the private repository counts, the
//     members_can_* flags and the other settings members see, and the
//     owner-only values (default_repository_permission,
//     two_factor_requirement_enabled, billing_email, collaborators,
//     disk_usage, private_gists) as null;
//   - an owner gets those values, and the *_enabled_for_new_repositories and
//     secret scanning settings, which no one else gets at all
//     (secret_scanning_validity_checks_enabled is an overlay field:
//     overlay.txt; secret_scanning_push_protection_custom_link_enabled is
//     not in 2026-03-10's description, nor sent).
//
// An organisation with no name has no name key at all (observed).
//
// followers is counted from the follows (card 068); following is 0, as an
// organisation follows no one.
func (x *exchange) orgFull(o orgproj.Org, f follows) *obj {
	r := x.orgSimple(o.Account)
	r.setIf(o.Name != nil, "name", optString(o.Name))
	r.set("company", nil).set("blog", nil).set("location", optString(o.Location)).
		set("email", optString(o.Email)).set("twitter_username", nil).set("is_verified", verified(o.Account)).
		set("has_organization_projects", o.Public.HasOrganizationProjects).
		set("has_repository_projects", o.Public.HasRepositoryProjects).
		set("public_repos", o.PublicRepos).set("public_gists", accountCount(o.Actor)).
		set("followers", f.followers).set("following", f.following).
		set("html_url", webURL+o.Login).
		set("created_at", timestamp(o.CreatedAt)).set("updated_at", timestamp(o.UpdatedAt)).
		set("archived_at", nil).set("type", o.Kind)
	m := o.Member
	if m == nil {
		return r
	}
	r.set("total_private_repos", m.PrivateRepos).set("owned_private_repos", m.PrivateRepos)
	if m.Plan != nil {
		r.set("plan", newObj().set("name", m.Plan.Name).set("space", m.Plan.Space).
			set("private_repos", m.Plan.PrivateRepos).set("filled_seats", m.FilledSeats).set("seats", m.Plan.Seats))
	}
	memberSettings(r, m.Settings)
	if o.Settings == nil {
		for _, k := range []string{"default_repository_permission", "two_factor_requirement_enabled", "billing_email", keyCollaborators, keyDiskUsage, keyPrivateGists} {
			r.set(k, nil)
		}
		return r
	}
	return x.ownerSettings(r, o)
}

// The owner-only counts, which the generated omitted-field lists also name.
const (
	keyCollaborators = "collaborators"
	keyDiskUsage     = "disk_usage"
	keyPrivateGists  = "private_gists"
)

// memberSettings sets the settings an organisation's members see.
func memberSettings(r *obj, ms orgdomain.Settings) {
	r.set("default_repository_branch", ms.DefaultRepositoryBranch).
		set("members_can_create_repositories", ms.MembersCanCreateRepos()).
		set("members_allowed_repository_creation_type", ms.RepoCreationType()).
		set("members_can_create_public_repositories", ms.MembersCanCreatePublicRepos).
		set("members_can_create_private_repositories", ms.MembersCanCreatePrivateRepos).
		set("members_can_create_internal_repositories", ms.MembersCanCreateInternalRepos).
		set("members_can_create_pages", ms.MembersCanCreatePages).
		set("members_can_create_public_pages", ms.MembersCanCreatePublicPages).
		set("members_can_create_private_pages", ms.MembersCanCreatePrivatePages).
		set("members_can_fork_private_repositories", ms.MembersCanForkPrivateRepos).
		set("members_can_change_repo_visibility", ms.MembersCanChangeRepoVisibility).
		set("members_can_delete_repositories", ms.MembersCanDeleteRepos).
		set("members_can_delete_issues", ms.MembersCanDeleteIssues).
		set("members_can_invite_outside_collaborators", ms.MembersCanInviteOutsideCollaborators).
		set("members_can_create_teams", ms.MembersCanCreateTeams).
		set("members_can_view_dependency_insights", ms.MembersCanViewDependencyInsights).
		set("readers_can_create_discussions", ms.ReadersCanCreateDiscussions).
		set("display_commenter_full_name_setting_enabled", ms.DisplayCommenterFullName).
		set("deploy_keys_enabled_for_repositories", ms.DeployKeysEnabled).
		set("web_commit_signoff_required", ms.WebCommitSignoffRequired)
}

// ownerSettings sets the values only an owner sees.
func (x *exchange) ownerSettings(r *obj, o orgproj.Org) *obj {
	s := o.Settings
	link := any(nil)
	if s.SecretScanningPushProtectionCustomLink != "" {
		link = s.SecretScanningPushProtectionCustomLink
	}
	billing := any(nil)
	if s.BillingEmail != "" {
		billing = s.BillingEmail
	}
	return r.set("default_repository_permission", string(s.BasePermission)).
		set("two_factor_requirement_enabled", s.TwoFactorRequired).
		set("billing_email", billing).set(keyCollaborators, s.Collaborators).
		set(keyDiskUsage, s.DiskUsage).set(keyPrivateGists, s.PrivateGists()).
		set("advanced_security_enabled_for_new_repositories", s.AdvancedSecurityForNewRepos).
		set("dependabot_alerts_enabled_for_new_repositories", s.DependabotAlertsForNewRepos).
		set("dependabot_security_updates_enabled_for_new_repositories", s.DependabotSecurityUpdatesForNewRepos).
		set("dependency_graph_enabled_for_new_repositories", s.DependencyGraphForNewRepos).
		set("secret_scanning_enabled_for_new_repositories", s.SecretScanningForNewRepos).
		set("secret_scanning_push_protection_enabled_for_new_repositories", s.SecretScanningPushProtectionForNewRepos).
		setIf(x.version == Version20221128, "secret_scanning_push_protection_custom_link_enabled", s.SecretScanningPushProtectionCustomLinkEnabled).
		set("secret_scanning_push_protection_custom_link", link).
		set("secret_scanning_validity_checks_enabled", validityChecks(o))
}
