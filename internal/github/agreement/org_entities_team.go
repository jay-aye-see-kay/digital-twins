package agreement

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The teams' entities (card 070): an organisation's teams, one team, its
// members, repositories and child teams, the viewer's teams and a
// repository's. GraphQL has no list of the viewer's teams nor of a
// repository's, so those are read as what the organisations' teams say;
// docs/api-agreement.md.

func teams(c cast) []string { return c.teams }

// teamPrivacy reads REST's privacy as GraphQL's TeamPrivacy.
func teamPrivacy(v any, present bool) (any, bool) {
	switch v {
	case "closed":
		return "VISIBLE", present
	case "secret":
		return "SECRET", present
	}
	return v, present
}

// legacyTeamLevel reads a team's REST permission (pull, triage, push,
// maintain, admin) as GraphQL's RepositoryPermission.
func legacyTeamLevel(v any, present bool) (any, bool) {
	switch v {
	case "pull":
		return "READ", present
	case "push":
		return "WRITE", present
	}
	return upper(v, present)
}

// teamCols are what both APIs say of a team in a list.
var teamCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "slug", rest: "slug", gql: "slug"},
	{name: "description", rest: "description", gql: "description"},
	{name: "privacy", rest: "privacy", gql: "privacy", restMap: teamPrivacy},
	{name: "notification_setting", rest: "notification_setting", gql: "notificationSetting", restMap: upper},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "organization_id", rest: "organization_id", gql: "organization.databaseId"},
	{name: "parent", rest: "parent.id", gql: "parentTeam.databaseId", absentIsNull: true},
}

// teamFullCols are team-full's: a team on its own and in the viewer's list.
var teamFullCols = append(append([]column{}, teamCols...),
	column{name: "created_at", rest: "created_at", gql: "createdAt"},
	column{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	column{name: "members_count", rest: "members_count", gql: "membersCount:members(membership: IMMEDIATE).totalCount"},
	column{name: "organization", rest: "organization.login", gql: "organization.login"},
)

var teamOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"*_url", "API URL templates"},
	{"permission", "outside a repository's teams, the team's default for repositories given without one; GraphQL has no such field"},
	{"type", "REST-only: every team is an organisation's"},
	{"repos_count", "REST counts every repository given to the team; GraphQL lists those the viewer can see, compared by the team repositories entity"},
}

// teamRoot is GraphQL's team(slug:) under its organisation, for gqlIn and
// gqlManyIn.
func teamRoot(s string) (root, inner string) {
	org, slug, _ := strings.Cut(s, "/")
	return gqlOrg(org), fmt.Sprintf("team(slug: %q)", slug)
}

// gqlTeam reads one team. GraphQL's team(slug:) is null, without an error,
// for a team that doesn't exist or the viewer can't see, where REST answers
// 404: read as not found.
func gqlTeam(c *client, v world.Viewer, s string, cols []column) result {
	root, inner := teamRoot(s)
	res := gqlIn(c, v, root, inner, cols)
	if res.outcome == answered && res.rows[0]["id"] == nil {
		return result{outcome: notFound, detail: res.detail}
	}
	return res
}

// gqlTeamMany reads a connection of a team, not found as gqlTeam's.
func gqlTeamMany(c *client, v world.Viewer, s, field, args string, cols []column) result {
	root, inner := teamRoot(s)
	res := gqlManyIn(c, v, connection{root, field, args}, inner, cols)
	if res.outcome == answered && len(res.rows) == 0 {
		if t := gqlTeam(c, v, s, []column{{name: "id", gql: "databaseId"}}); t.outcome != answered {
			return t
		}
	}
	return res
}

// nonMembersSeeNoTeams: REST refuses an organisation's teams to a
// non-member (captured: org-users 124, a 403); GraphQL's teams is empty for
// them, without an error (captured: org-users 1255). Only where GraphQL
// answered with no team and REST refused or asked to authenticate.
var nonMembersSeeNoTeams = difference{
	reason: "REST's teams/list is 403 for a non-member (captured); GraphQL's Organization.teams is an empty list for them (captured). Only where GraphQL lists none and REST refused or asked to authenticate.",
	reconcile: func(_ situation, rest, gql *result) bool {
		if (rest.outcome != forbidden && rest.outcome != unauthenticated) || gql.outcome != answered || len(gql.rows) != 0 {
			return false
		}
		*gql = result{outcome: forbidden, detail: gql.detail}
		return true
	},
}

func teamEntities() []entity {
	return []entity{orgTeams(), oneTeam(), teamMembers(), teamRepos(), childTeams(), viewerTeams(), repoTeams(), teamInvitations()}
}

func orgTeams() entity {
	return entity{
		name: "teams", shard: shardTeams, ops: []string{"teams/list"}, nodeType: "Team", gqlCovers: []string{"Organization.teams"},
		columns: teamCols, restOnly: teamOnlyREST, subjects: orgs,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/orgs/"+s+"/teams", teamCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			// REST lists teams by name (believed from org-writes teams-1 and
			// teams-2), GraphQL by ID unless asked: compared by name.
			return gqlMany(c, v, connection{gqlOrg(s), "teams", "orderBy: {field: NAME, direction: ASC}"}, teamCols)
		},
		differences: []difference{nonMembersSeeNoTeams},
	}
}

func oneTeam() entity {
	return entity{
		name: "team", shard: shardTeams, ops: []string{"teams/get-by-name"}, nodeType: "Team", gqlCovers: []string{"Organization.team"},
		columns: teamFullCols, restOnly: teamOnlyREST, subjects: teams,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			org, slug, _ := strings.Cut(s, "/")
			return restOne(c, v, "/orgs/"+org+"/teams/"+slug, teamFullCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlTeam(c, v, s, teamFullCols)
		},
	}
}

func teamMembers() entity {
	cols := append(append([]column{}, simpleUserCols...), column{name: "role", rest: "role", gql: "edge.role", restMap: upper})
	only := append(slices.Clone(userOnlyREST), reasoned{"inherited", "whether only a child team holds the member; GraphQL's TeamMemberEdge has no such field"})
	return entity{
		name: "team members", shard: shardTeams, ops: []string{"teams/list-members-in-org"}, nodeType: "User",
		columns: cols, restOnly: only, subjects: teams,
		variants: []variant{
			{name: "all"},
			{name: "maintainers", rest: "role=maintainer", gql: "role: MAINTAINER"},
			{name: "members", rest: "role=member", gql: "role: MEMBER"},
		},
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			org, slug, _ := strings.Cut(s, "/")
			return restMany(c, v, "/orgs/"+org+"/teams/"+slug+"/members?"+vr.rest, cols)
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			return gqlTeamMany(c, v, s, "members", vr.gql, cols)
		},
	}
}

// teamRepoCols are a team's repository: the repository, and the team's
// permission on it, from REST's role_name and permissions flags. REST's list
// leaves out has_discussions, has_pull_requests, is_template,
// pull_request_creation_policy and web_commit_signoff_required (captured:
// org-writes teams-1 027), which the repository entities compare.
var teamRepoCols = append(slices.DeleteFunc(append([]column{}, repoCols...), func(c column) bool {
	switch c.name {
	case "permission", "can_administer", "has_discussions", "has_pull_requests", "is_template", "pull_request_creation_policy", "web_commit_signoff_required":
		return true
	}
	return false
}),
	column{name: "permission", rest: "role_name", gql: "edge.permission", restMap: upper},
	column{name: "permission_flags", rest: "permissions", gql: "edge.permission", restMap: level},
)

func teamRepos() entity {
	return entity{
		name: "team repositories", shard: shardTeams, ops: []string{"teams/list-repos-in-org"}, nodeType: "Repository", gqlCovers: []string{"Team.repositories"},
		columns: teamRepoCols, restOnly: repoOnlyREST, subjects: teams,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			org, slug, _ := strings.Cut(s, "/")
			return restMany(c, v, "/orgs/"+org+"/teams/"+slug+"/repos", teamRepoCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlTeamMany(c, v, s, "repositories", "", teamRepoCols)
		},
	}
}

func childTeams() entity {
	return entity{
		name: "child teams", shard: shardTeams, ops: []string{"teams/list-child-in-org"}, nodeType: "Team", gqlCovers: []string{"Team.childTeams"},
		columns: teamCols, restOnly: teamOnlyREST, subjects: teams,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			org, slug, _ := strings.Cut(s, "/")
			return restMany(c, v, "/orgs/"+org+"/teams/"+slug+"/teams", teamCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlTeamMany(c, v, s, "childTeams", "", teamCols)
		},
	}
}

func viewerTeams() entity {
	return entity{
		name: "viewer's teams", shard: shardTeams, ops: []string{"teams/list-for-authenticated-user"}, nodeType: "Team",
		columns: teamFullCols, restOnly: teamOnlyREST, subjects: none, anonymous: mustAuthenticate,
		// An App's bot is refused GET /user/teams as an integration, and has
		// no organisations of its own on GraphQL.
		viewers: func(v world.Viewer) bool { return !isBot(v) },
		rest: func(c *client, v world.Viewer, _ string, _ variant) result {
			return restMany(c, v, "/user/teams", teamFullCols)
		},
		// GraphQL has no list of the viewer's teams: it is, over the
		// viewer's organisations, the teams the viewer is in (userLogins).
		graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
			orgsRes := gqlMany(c, v, connection{"viewer", "organizations", ""}, []column{{name: "login", gql: "login"}})
			if orgsRes.outcome != answered {
				return orgsRes
			}
			out := result{outcome: answered, rows: []fact{}, detail: orgsRes.detail}
			for _, o := range orgsRes.rows {
				res := gqlMany(c, v, connection{gqlOrg(str(o["login"])), "teams", fmt.Sprintf("userLogins: [%q]", v.Login)}, teamFullCols)
				if res.outcome != answered {
					return res
				}
				out.rows = append(out.rows, res.rows...)
			}
			byID(out.rows, false) // as REST lists them
			return out
		},
	}
}

func repoTeams() entity {
	// The team's permission is read on GraphQL from its repositories' edges
	// (below), so these columns have no GraphQL path of their own.
	cols := append(append([]column{}, teamCols...),
		column{name: "permission", rest: "permission", restMap: legacyTeamLevel},
		column{name: "permission_flags", rest: "permissions", restMap: level},
	)
	only := append(slices.DeleteFunc(slices.Clone(teamOnlyREST), func(r reasoned) bool { return r.name == "permission" }),
		reasoned{"access_source", "how the team got the repository, always direct here; GraphQL has no such field"})
	return entity{
		name: "repository teams", shard: shardTeams, ops: []string{"repos/list-teams"}, nodeType: "Team",
		columns: cols, restOnly: only, subjects: repos,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/repos/"+s+"/teams", cols)
		},
		// GraphQL has no list of a repository's teams: it is the owning
		// organisation's teams that have the repository themselves, with
		// their permission on it, for a viewer who administers it (REST's
		// 404 otherwise, captured: org-users 486 to 561).
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			repo := gqlOne(c, v, gqlRepoRoot(s), []column{{name: "admin", gql: "viewerCanAdminister"}, {name: "owner_type", gql: "owner.__typename"}})
			if repo.outcome != answered {
				return repo
			}
			if repo.rows[0]["admin"] != true {
				return result{outcome: notFound, detail: repo.detail}
			}
			out := result{outcome: answered, rows: []fact{}, detail: repo.detail}
			if repo.rows[0]["owner_type"] != "Organization" {
				return out
			}
			owner, _, _ := strings.Cut(s, "/")
			ts := gqlMany(c, v, connection{gqlOrg(owner), "teams", ""}, cols)
			if ts.outcome != answered {
				return ts
			}
			for _, t := range ts.rows {
				res := gqlTeamMany(c, v, owner+"/"+str(t["slug"]), "repositories", "",
					[]column{{name: "full_name", gql: "nameWithOwner"}, {name: "permission", gql: "edge.permission"}})
				for _, r := range res.rows {
					if r["full_name"] == s {
						t["permission"], t["permission_flags"] = r["permission"], r["permission"]
						out.rows = append(out.rows, t)
					}
				}
			}
			return out
		},
	}
}

// instantUTC reads REST's local timestamp with milliseconds (an
// organisation invitation's created_at, "2025-04-07T20:00:00.000+10:00", or
// "Z" for a reader with no time zone) as
// GraphQL's DateTime, the same instant in UTC.
func instantUTC(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	t, err := time.Parse("2006-01-02T15:04:05.000Z07:00", s)
	if err != nil {
		return v, present
	}
	return t.UTC().Format(time.RFC3339), present
}

// teamInvitations (card 085): the pending invitations to the organisation
// that add their invitee to the team, REST's
// teams/list-pending-invitations-in-org against GraphQL's Team.invitations.
func teamInvitations() entity {
	cols := []column{
		{name: "node_id", rest: "node_id", gql: "id"},
		{name: "login", rest: "login", gql: "invitee.login"},
		{name: "email", rest: "email", gql: "email"},
		{name: "role", rest: "role", gql: "role", restMap: upper},
		{name: "created_at", rest: "created_at", gql: "createdAt", restMap: instantUTC},
		{name: "inviter", rest: "inviter.login", gql: "inviterActor.login"},
		{name: "invitation_source", rest: "invitation_source", gql: "invitationSource", restMap: upper},
	}
	return entity{
		name: "team invitations", shard: shardTeams, ops: []string{"teams/list-pending-invitations-in-org"}, nodeType: "OrganizationInvitation",
		gqlCovers: []string{"Team.invitations"}, columns: cols, subjects: teams,
		restOnly: []reasoned{
			{"id", "the invitation's database ID, which GraphQL's OrganizationInvitation doesn't have"},
			{"inviter", "a simple user; its login is compared"},
			{"team_count", "GraphQL has no count of an invitation's teams"},
			{"invitation_teams_url", "an API URL"},
			{"failed_at", "a pending invitation's, always null; GraphQL lists pending ones only"},
			{"failed_reason", "as failed_at"},
		},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			org, slug, _ := strings.Cut(s, "/")
			return restMany(c, v, "/orgs/"+org+"/teams/"+slug+"/invitations", cols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlTeamMany(c, v, s, "invitations", "", cols)
		},
	}
}
