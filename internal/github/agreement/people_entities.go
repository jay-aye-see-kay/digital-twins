package agreement

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Assignees and reactions on plain issues (card 096): who can be assigned
// (REST's list against Repository.assignableUsers), an issue's assignees and
// the reactions on it (REST's lists against Issue.assignees and
// Issue.reactions), and the reaction rollup of an issue, which the plain
// issue columns now compare (plainIssueCols).

// assignableViewers leaves out the anonymous caller on GraphQL's side, which
// has none: the stand-in for it there is a non-member, who is assignable to
// nothing and sees the same list on a public repository (REST's anonymous
// list is the same one, captured: issues-rest 169 and 170).
func assignableViewers(world.Viewer) bool { return true }

func peopleEntities() []entity {
	return []entity{
		{
			name: "assignable users", shard: shardIssues, ops: []string{"issues/list-assignees"}, nodeType: "User", gqlCovers: []string{"Repository.assignableUsers"},
			columns: simpleUserCols, restOnly: userOnlyREST, subjects: repos, viewers: assignableViewers,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/assignees", simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "assignableUsers"}, simpleUserCols)
			},
		},
		{
			name: "issue assignees", shard: shardIssues, ops: []string{"issues/get"}, nodeType: "User", gqlCovers: []string{"Issue.assignees"},
			columns: assigneeCols, restOnly: simpleUserOnlyREST, subjects: issues,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restList(c, v, issueREST(s, ""), "assignees", assigneeCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				root, inner := issueRoots(s)
				return gqlManyIn(c, v, connection{root: root, field: "assignees"}, inner, assigneeCols)
			},
		},
		{
			name: "issue reactions", shard: shardIssues, ops: []string{"reactions/list-for-issue"}, nodeType: "Reaction", gqlCovers: []string{"Issue.reactions"},
			columns: reactionCols, subjects: issues,
			restOnly: []reasoned{{"url", "the API URL"}},
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, issueREST(s, "/reactions"), reactionCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				root, inner := issueRoots(s)
				return gqlManyIn(c, v, connection{root: root, field: "reactions"}, inner, reactionCols)
			},
		},
	}
}
