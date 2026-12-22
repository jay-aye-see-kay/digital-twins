package agreement

import "github.com/jay-aye-see-kay/digital-twins/internal/world"

// Issue types (card 090): an organisation's, and a repository's (its
// owner's enabled ones). GraphQL's IssueType has no database ID or times,
// so those are REST's alone; its colour is REST's in upper case.
var issueTypeCols = []column{
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "description", rest: "description", gql: "description"},
	{name: "color", rest: "color", gql: "color", restMap: upper},
	{name: "is_enabled", rest: "is_enabled", gql: "isEnabled"},
}

var issueTypeOnlyREST = []reasoned{
	{"id", "GraphQL's IssueType has no databaseId"},
	{"created_at", "GraphQL's IssueType has no createdAt"},
	{"updated_at", "GraphQL's IssueType has no updatedAt"},
}

func issueTypeEntities() []entity { return []entity{orgIssueTypes(), repoIssueTypes()} }

// nonMembersIssueTypes: REST's list is a 404 to a non-member (captured:
// charlie), and GraphQL's answer to one wasn't recorded, so the twin
// doesn't implement it.
var nonMembersIssueTypes = difference{
	reason: "REST's orgs/list-issue-types is 404 to a non-member (captured) and 401 anonymously; GraphQL's Organization.issueTypes is not implemented for a non-member (not recorded). Only for a viewer who isn't an active member, where GraphQL said not implemented.",
	reconcile: func(x situation, rest, gql *result) bool {
		if gql.outcome != notImplemented || x.isMember(x.subject) || isBot(x.viewer) ||
			(rest.outcome != notFound && rest.outcome != unauthenticated) {
			return false
		}
		*gql = result{outcome: rest.outcome, detail: gql.detail}
		return true
	},
}

// botLacksIssueTypes: the App holds no issue_types permission, so REST's
// installation gate refuses it before the organisation is looked up, and
// GraphQL resolves the organisation (none) before the field's permission.
// Believed: which GitHub answers first for an organisation that doesn't
// exist wasn't recorded.
var botLacksIssueTypes = difference{
	reason: "The App has no issue_types permission: REST's installation gate refuses it (403) before looking the organisation up, GraphQL finds no organisation first (believed). Only for the bot, an organisation that doesn't exist, REST forbidden and GraphQL not found.",
	reconcile: func(x situation, rest, gql *result) bool {
		if _, exists := x.roles(x.subject); exists || !isBot(x.viewer) || rest.outcome != forbidden || gql.outcome != notFound {
			return false
		}
		*rest = result{outcome: notFound, detail: rest.detail}
		return true
	},
}

func orgIssueTypes() entity {
	return entity{
		name: "organization issue types", shard: shardTeams, ops: []string{"orgs/list-issue-types"}, nodeType: "IssueType", gqlCovers: []string{"Organization.issueTypes"},
		columns: issueTypeCols, restOnly: issueTypeOnlyREST, subjects: orgs,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/orgs/"+s+"/issue-types", issueTypeCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlMany(c, v, connection{gqlOrg(s), "issueTypes", ""}, issueTypeCols)
		},
		differences: []difference{nonMembersIssueTypes, botLacksIssueTypes},
	}
}

// anonymousRepoIssueTypes: REST's repos/list-issue-types is 404 to an
// anonymous caller even on a public repository (captured); GraphQL asks a
// non-member in its place, who reads it.
var anonymousRepoIssueTypes = difference{
	reason: "REST's repos/list-issue-types is 404 anonymously, a public repository's too (captured); GraphQL's stand-in for anonymous is a non-member, who reads a public repository's. Only for the anonymous viewer, where REST said not found.",
	reconcile: func(x situation, rest, gql *result) bool {
		if x.viewer.Login != "" || rest.outcome != notFound || gql.outcome != answered {
			return false
		}
		*gql = result{outcome: notFound, detail: gql.detail}
		return true
	},
}

func repoIssueTypes() entity {
	return entity{
		name: "repository issue types", shard: shardTeams, ops: []string{"repos/list-issue-types"}, nodeType: "IssueType", gqlCovers: []string{"Repository.issueTypes"},
		columns: issueTypeCols, restOnly: issueTypeOnlyREST, subjects: repos,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, "/repos/"+s+"/issue-types", issueTypeCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlMany(c, v, connection{gqlRepoRoot(s), "issueTypes", ""}, issueTypeCols)
		},
		differences: []difference{anonymousRepoIssueTypes},
	}
}
