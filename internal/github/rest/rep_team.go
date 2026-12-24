package rest

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// A team's representations (card 070): team in a list, team-full on its own
// and in the viewer's list, nullable-team-simple as a team's parent. The
// shape is captured (20261203T121125Z-graphql-shape 002, a new team's
// team-full); docs/rest-organisation.md "Teams" says what is believed.

// teamAPI is a team's API URL, by the organisation's and the team's IDs
// (captured: /organizations/{org id}/team/{team id}).
func (x *exchange) teamAPI(t orgproj.Team) string {
	return fmt.Sprintf("%s/organizations/%d/team/%d", x.api, t.Org.ID, t.ID)
}

// teamPath is a team listing's path for its Link header, under the team's
// API URL (believed, as an organisation's listings use its ID).
func teamPath(t orgproj.Team, suffix string) string {
	return fmt.Sprintf("/organizations/%d/team/%d%s", t.Org.ID, t.ID, suffix)
}

// teamSimple is the fields every team representation starts with, and a
// team's parent (nullable-team-simple).
//
// Its permission is the team's own attribute, what a repository is given to
// it at when none is said (captured: pull on a new team), except beside a
// repository (team).
func (x *exchange) teamSimple(t orgproj.Team) *obj {
	api := x.teamAPI(t)
	return newObj().
		set("id", t.ID).set("node_id", t.NodeID()).set("url", api).
		set("members_url", api+"/members{/member}").
		set("name", t.Name).set("description", optString(t.Description)).
		set("permission", legacyTeamPermission(t.DefaultPermission)).
		set("privacy", string(t.Privacy)).set("notification_setting", string(t.Notifications)).
		set("html_url", webURL+"orgs/"+t.Org.Login+"/teams/"+t.Slug).
		set("repositories_url", api+"/repos").set("slug", t.Slug).
		set("type", "organization").set("organization_id", t.Org.ID)
}

// team is a team in a list, with its parent. perm is the team's permission on
// a repository, for a repository's teams (with the permissions flags,
// believed from the description's example), or "" for its own.
func (x *exchange) team(t orgproj.Team, parent *orgproj.Team, perm orgdomain.Permission) *obj {
	o := x.teamSimple(t)
	if perm != "" {
		o.set("permission", legacyTeamPermission(perm)).set("permissions", permissions(perm))
	}
	return o.set("parent", x.teamParent(parent))
}

// teamParent is a team's parent, or null.
func (x *exchange) teamParent(parent *orgproj.Team) any {
	if parent == nil {
		return nil
	}
	return x.teamSimple(*parent)
}

// teamFull is team-full: the team, its counts and timestamps, and its
// organisation (team-organization).
func (x *exchange) teamFull(t orgproj.Team, parent *orgproj.Team, org orgproj.Org, f follows) *obj {
	return x.teamSimple(t).
		set("created_at", timestamp(t.CreatedAt)).set("updated_at", timestamp(t.UpdatedAt)).
		set("members_count", t.MembersCount).set("repos_count", t.ReposCount).
		set("organization", x.teamOrg(org, f)).
		set("parent", x.teamParent(parent))
}

// teamOrg is team-organization: organization-full's profile, as everyone
// sees it, and has_organization_projects and has_repository_projects
// (captured: both true, for an owner, without the member or owner fields
// organization-full would give them). No event turns either off (the GitHub
// default; TestConstantsNameTheirLimit). Its followers are counted, as
// organization-full's (card 068).
func (x *exchange) teamOrg(o orgproj.Org, f follows) *obj {
	o.Member, o.Settings = nil, nil
	return x.orgFull(o, f).set("has_organization_projects", true).set("has_repository_projects", true)
}

// legacyTeamPermission is a team's grant as REST's team permission names it:
// pull, triage, push, maintain or admin (teams/add-or-update-repo-permissions-in-org).
func legacyTeamPermission(p orgdomain.Permission) string {
	switch p {
	case orgdomain.Read:
		return permPull
	case orgdomain.Write:
		return permPush
	case orgdomain.Admin, orgdomain.Maintain, orgdomain.Triage, orgdomain.None:
	}
	return string(p)
}
