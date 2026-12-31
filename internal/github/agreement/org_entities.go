package agreement

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// orgEntities are the organisation domain's entities, one per thing both
// APIs serve. A domain's entities are listed here and added to allEntities
// (registry.go); each entity names its shard (shards.go).

func users(c cast) []string  { return c.users }
func orgs(c cast) []string   { return c.orgs }
func repos(c cast) []string  { return c.repos }
func none(cast) []string     { return []string{""} }
func acmeOnly(cast) []string { return []string{world.Org} }

// orgUserPairs is every organisation with every user, as "org/user".
func orgUserPairs(c cast) []string {
	out := make([]string, 0, len(c.orgs)*len(c.users))
	for _, o := range c.orgs {
		for _, u := range c.users {
			out = append(out, o+"/"+u)
		}
	}
	return out
}

func gqlRepoRoot(full string) string {
	owner, name, _ := strings.Cut(full, "/")
	return fmt.Sprintf("repository(owner: %q, name: %q)", owner, name)
}

func gqlOrg(login string) string { return fmt.Sprintf("organization(login: %q)", login) }

// differences by name, declared once and used where they apply.

var emailIsEmpty = difference{
	reason: "User.email is non-null in GraphQL and an empty string when the email is private; REST says null (domain.md, Actor). The condition is the pair itself: null on REST and \"\" on GraphQL is how each says there is no public email.",
	reconcile: func(_ situation, rest, gql *result) bool {
		fired := false
		for i := range rest.rows {
			if i < len(gql.rows) && rest.rows[i]["email"] == nil && gql.rows[i]["email"] == "" {
				rest.rows[i]["email"] = ""
				fired = true
			}
		}
		return fired
	},
}

var restAccountsSpanOrgs = difference{
	reason: "REST GET /users/{user} also answers for an organisation's login; GraphQL's user(login:) does not. Organisation facts are compared by the organization entity. Only for a subject that is an organisation in the log.",
	reconcile: func(x situation, rest, gql *result) bool {
		if !slices.Contains(x.cast.orgs, x.subject) || x.subject == missingOrg {
			return false
		}
		if gql.outcome != notFound || rest.outcome != answered || len(rest.rows) != 1 || rest.rows[0]["type"] != "Organization" {
			return false
		}
		*rest = result{outcome: notFound}
		gql.rows = nil
		return true
	},
}

func orgEntities() []entity {
	return append([]entity{
		{
			name: "user", shard: shardOrg, ops: []string{"users/get-by-username"}, nodeType: "User", gqlCovers: []string{"Query.user"},
			columns: userCols, restOnly: userOnlyREST, subjects: func(c cast) []string { return append(append([]string{}, c.users...), c.orgs...) },
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, "/users/"+s, userCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlOne(c, v, fmt.Sprintf("user(login: %q)", s), userCols)
			},
			differences: []difference{emailIsEmpty, restAccountsSpanOrgs},
		},
		{
			name: "viewer", shard: shardOrg, ops: []string{"users/get-authenticated"}, nodeType: "User", gqlCovers: []string{"Query.viewer"},
			columns: userCols, restOnly: userOnlyREST, subjects: none, anonymous: mustAuthenticate,
			rest: func(c *client, v world.Viewer, _ string, _ variant) result {
				return restOne(c, v, "/user", userCols)
			},
			graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
				return gqlOne(c, v, "viewer", userCols)
			},
			differences: []difference{emailIsEmpty},
		},
		{
			name: "organization", shard: shardOrg, ops: []string{"orgs/get"}, nodeType: "Organization", gqlCovers: []string{"Query.organization"},
			columns: orgCols, restOnly: orgOnlyREST, subjects: orgs,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, "/orgs/"+s, orgCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlOne(c, v, gqlOrg(s), orgCols)
			},
		},
		orgSettings(), orgPrivateRepos(), viewerMembership(),
		repository(), repositoryTopics(), orgRepositories(), userRepositories(), repositoryForks(),
		members(), publicMembers(), memberCheck(), pendingMembers(),
		collaborators(), outsideCollaborators(), collaboratorPermission(),
		viewerOrganisations(), viewerMemberships(), installationRepositories(),
		viewerRepositories(), membershipRole(),
	}, append(starEntities(), watchEntities()...)...)
}
