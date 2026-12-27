package agreement

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A repository's commits (card 109): REST's repos/list-commits against
// GraphQL's Commit.history from the default branch's tip, the same walk
// (git log) both ways, compared commit by commit in order.

var historyCols = []column{
	{name: "sha", rest: "sha", gql: "oid"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "message", rest: "commit.message", gql: "message"},
	{name: "author_name", rest: "commit.author.name", gql: "author.name"},
	{name: "author_email", rest: "commit.author.email", gql: "author.email"},
	{name: "author_date", rest: "commit.author.date", gql: "author.date"},
	{name: "committer_name", rest: "commit.committer.name", gql: "committer.name"},
	{name: "committer_email", rest: "commit.committer.email", gql: "committer.email"},
	{name: "committer_date", rest: "commit.committer.date", gql: "committer.date"},
	{name: "author", rest: "author.login", gql: "author.user.login"},
	{name: "committer", rest: "committer.login", gql: "committer.user.login"},
	{name: "tree", rest: "commit.tree.sha", gql: "tree.oid"},
	{name: "parents", rest: "parents.sha", gql: "parents(first: 100).nodes.oid"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "commit url", rest: "html_url", gql: "commitUrl"},
	{name: "commit path", rest: "html_url", gql: "commitResourcePath", restMap: webPath},
	{name: "authored date", rest: "commit.author.date", gql: "authoredDate"},
	{name: "committed date", rest: "commit.committer.date", gql: "committedDate"},
	{name: "headline", rest: "commit.message", gql: "messageHeadline", restMap: headline},
}

// headline is a commit message's first line, which is GraphQL's messageHeadline while it is
// short enough to be given whole.
func headline(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	first, _, _ := strings.Cut(s, "\n")
	return first, present
}

var historyOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"comments_url", "an API URL"},
	{"commit", "its message, git identities and tree are compared; url, comment_count and verification are REST-only"},
	{"parents.url", "an API URL"},
	{"parents.html_url", "a web URL"},
}

// oneCommitCols are a commit read alone, which adds its stats to the
// history's columns.
var oneCommitCols = append(slices.Clone(historyCols),
	column{name: "additions", rest: "stats.additions", gql: "additions"},
	column{name: "deletions", rest: "stats.deletions", gql: "deletions"},
	column{name: "changed files", rest: "files", gql: "changedFilesIfAvailable", restMap: count},
)

var oneCommitOnlyREST = append(slices.Clone(historyOnlyREST),
	reasoned{"stats.total", "additions and deletions are compared; GraphQL has no sum"},
	reasoned{"files", "compared as a count (changedFilesIfAvailable); each file's patch and blob are REST-only"},
)

// comparisonCols are a comparison of two branches.
var comparisonCols = []column{
	{name: "status", rest: "status", gql: "status", restMap: upper},
	{name: "ahead by", rest: "ahead_by", gql: "aheadBy"},
	{name: "behind by", rest: "behind_by", gql: "behindBy"},
	{name: "base", rest: "base_commit.sha", gql: "baseTarget.oid"},
	{name: "commits", rest: "commits.sha", gql: "commits(first: 100).nodes.oid"},
}

var comparisonOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"html_url", "a web URL"},
	{"permalink_url", "a web URL"},
	{"diff_url", "a web URL"},
	{"patch_url", "a web URL"},
	{"base_commit", "compared by its SHA (baseTarget); the rest is the commit, which the commit entity compares"},
	{"merge_base_commit", "GraphQL's Comparison has no merge base"},
	{"total_commits", "the commits, compared one by one"},
	{"commits", "compared by their SHAs; each is the commit the repository commits entity compares"},
	{"files", "GraphQL's Comparison has no files"},
}

// comparisonSubjects are "owner/name@base...head": a branch against itself,
// a pull request's branch both ways round, and a branch that isn't there.
func comparisonSubjects(cast) []string {
	return []string{
		world.Org + "/api@main...main",
		world.Org + "/api@main...fix-typo",
		world.Org + "/api@fix-typo...main",
		world.Org + "/billing@main...invoice-export",
		world.Org + "/api@main...no-such-branch",
		world.Org + "/api@no-such-branch...main",
	}
}

func commitEntities() []entity {
	return []entity{
		{
			name: "repository commits", shard: shardComments, ops: []string{"repos/list-commits"}, nodeType: "Commit", gqlCovers: []string{"Commit.history"},
			columns: historyCols, restOnly: historyOnlyREST, subjects: repos,
			variants: []variant{
				{name: "all"},
				{name: "touching README.md", rest: "?path=README.md", gql: `path: "README.md"`},
			},
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/repos/"+s+"/commits"+vr.rest, historyCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlManyIn(c, v, connection{root: gqlRepoRoot(s), field: "history", args: vr.gql}, `object(expression: "HEAD") { ... on Commit`, historyCols)
			},
		},
		{
			// By the SHA a branch names over REST, since REST's answer for a
			// ref that names nothing (422) is no 404; the replay checks it.
			name: "commit", shard: shardComments, ops: []string{"repos/get-commit"}, nodeType: "Commit",
			gqlCovers: []string{"Commit.additions", "Commit.deletions", "Commit.changedFilesIfAvailable"},
			columns:   oneCommitCols, restOnly: oneCommitOnlyREST, subjects: gitSubjects("main", "fix-typo", "no-such-branch"),
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, rev, _ := strings.Cut(s, "@")
				sha, failed := restRev(c, v, repo, rev)
				if failed != nil {
					return *failed
				}
				return restOne(c, v, "/repos/"+repo+"/commits/"+sha, oneCommitCols)
			},
			graphql: gqlObject("Commit", "", oneCommitCols),
		},
		commitPullsEntity(),
		{
			name: "commit comparison", shard: shardComments, ops: []string{"repos/compare-commits"}, nodeType: "Comparison",
			gqlCovers: []string{"Ref.compare"},
			columns:   comparisonCols, restOnly: comparisonOnlyREST, subjects: comparisonSubjects,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, span, _ := strings.Cut(s, "@")
				return restOne(c, v, "/repos/"+repo+"/compare/"+span, comparisonCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, span, _ := strings.Cut(s, "@")
				base, head, _ := strings.Cut(span, "...")
				r := c.graphql(v, fmt.Sprintf(`{ %s { ref(qualifiedName: %q) { compare(headRef: %q) { %s } } } }`,
					gqlRepoRoot(repo), "refs/heads/"+base, head, selection(comparisonCols, false)))
				if out := gqlOutcome(c.t, r); out != answered {
					return result{outcome: out, detail: r.raw}
				}
				o := obj(obj(obj(r.data["repository"])["ref"])["compare"])
				if o == nil {
					return result{outcome: notFound, detail: r.raw}
				}
				return result{outcome: answered, rows: []fact{gqlFact(comparisonCols, o, nil)}, detail: r.raw}
			},
		},
	}
}

// commitPullsEntity is a commit's pull requests (card 130): REST's
// commits/{sha}/pulls against Commit.associatedPullRequests, one rule both
// ways (prproj.Reader.AssociatedPulls), by ID.
func commitPullsEntity() entity {
	return entity{
		name: "commit pull requests", shard: shardPulls, ops: []string{"repos/list-pull-requests-associated-with-commit"}, nodeType: "PullRequest",
		gqlCovers: []string{"Commit.associatedPullRequests"},
		columns:   pullCols, restOnly: pullOnlyREST, subjects: gitSubjects("main", "fix-typo", "rework-config", "no-such-branch"),
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			c.t.Helper()
			repo, rev, _ := strings.Cut(s, "@")
			sha, failed := restRev(c, v, repo, rev)
			if failed != nil {
				return *failed
			}
			return restMany(c, v, "/repos/"+repo+"/commits/"+sha+"/pulls", pullCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			c.t.Helper()
			repo, rev, _ := strings.Cut(s, "@")
			inner := fmt.Sprintf(`object(expression: %q) { ... on Commit`, "refs/heads/"+rev)
			r := c.graphql(v, fmt.Sprintf(`{ %s { %s { oid } } } }`, gqlRepoRoot(repo), inner))
			if out := gqlOutcome(c.t, r); out != answered {
				return result{outcome: out, detail: r.raw}
			}
			if obj(obj(r.data["repository"])["object"]) == nil {
				return result{outcome: notFound, detail: r.raw}
			}
			return gqlManyIn(c, v, connection{root: gqlRepoRoot(repo), field: "associatedPullRequests"}, inner, pullCols)
		},
		differences: append([]difference{listWithoutCounts}, pullDifferences...),
	}
}
