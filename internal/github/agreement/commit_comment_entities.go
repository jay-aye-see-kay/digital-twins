package agreement

import (
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Commit comments (card 354): REST's two lists against GraphQL's
// Repository.commitComments and Commit.comments, comment by comment in
// order, by ID both ways.

var commitCommentCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "body", rest: "body", gql: "body"},
	{name: "user", rest: "user.login", gql: "author.login"},
	{name: "author_association", rest: "author_association", gql: "authorAssociation"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path of the page", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "commit", rest: "commit_id", gql: "commit.oid"},
	{name: "repo", rest: "url", gql: "repository.nameWithOwner", restMap: repoOfURL},
	{name: "path", rest: "path", gql: "path"},
	{name: "position", rest: "position", gql: "position"},
}

var commitCommentOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"line", "REST alone has it: null, as the twin has no comment on a line"},
	{"reactions", "a rollup of zeros: nothing reacts to a commit comment yet (card 355)"},
}

func commitCommentEntities() []entity {
	return []entity{
		{
			name: "repository commit comments", shard: shardComments, ops: []string{"repos/list-commit-comments-for-repo"}, nodeType: "CommitComment",
			gqlCovers: []string{"Repository.commitComments"},
			columns:   commitCommentCols, restOnly: commitCommentOnlyREST, subjects: repos,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/comments", commitCommentCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "commitComments"}, commitCommentCols)
			},
		},
		{
			// By the SHA a branch names over REST: the twin lists a commit's
			// comments by its full SHA alone.
			name: "commit comments", shard: shardComments, ops: []string{"repos/list-comments-for-commit"}, nodeType: "CommitComment",
			gqlCovers: []string{"Commit.comments"},
			columns:   commitCommentCols, restOnly: commitCommentOnlyREST, subjects: gitSubjects("main"),
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, rev, _ := strings.Cut(s, "@")
				sha, failed := restRev(c, v, repo, rev)
				if failed != nil {
					return *failed
				}
				return restMany(c, v, "/repos/"+repo+"/commits/"+sha+"/comments", commitCommentCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, rev, _ := strings.Cut(s, "@")
				return gqlManyIn(c, v, connection{root: gqlRepoRoot(repo), field: "comments"}, `object(expression: "refs/heads/`+rev+`") { ... on Commit`, commitCommentCols)
			},
		},
	}
}
