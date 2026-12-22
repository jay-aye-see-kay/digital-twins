package agreement

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Refs (card 107): REST's git/get-ref and git/list-matching-refs against
// GraphQL's Repository.ref and Repository.refs. The node ID names the full
// ref (REF_ is the repository's ID and the ref's name), so equal node IDs
// are equal names; the short name, the target and the repository are
// compared too.

// refCols are a ref's fields in both APIs. REST's ref is the full name,
// GraphQL's name is what follows the prefix it was asked under, so the column
// is the last segment of each.
var refCols = []column{
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "last segment", rest: "ref", gql: "name", restMap: refLeaf, gqlMap: func(v any) any {
		s, _ := refLeaf(v, true)
		return s
	}},
	{name: "target", rest: "object.sha", gql: "target.oid"},
	{name: "target type", rest: "object.type", gql: "target.__typename", gqlMap: lower},
	{name: "repository", rest: "url", gql: "repository.nameWithOwner", restMap: refURLRepo},
}

var refOnlyREST = []reasoned{
	{"object.url", "an API URL"},
}

// refLeaf is what follows a ref name's last slash.
func refLeaf(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	return s[strings.LastIndexByte(s, '/')+1:], present
}

// refURLRepo is the owner/name of a ref's API URL,
// https://api.github.com/repos/{owner}/{repo}/git/refs/....
func refURLRepo(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	_, after, _ := strings.Cut(s, "/repos/")
	repo, _, _ := strings.Cut(after, "/git/")
	return repo, present
}

// refSubjects are each repository's main branch and a branch that doesn't
// exist, "owner/name@heads/main".
func refSubjects(c cast) []string {
	out := make([]string, 0, 2*len(c.repos))
	for _, r := range c.repos {
		out = append(out, r+"@heads/main", r+"@heads/no-such-branch")
	}
	return out
}

// Branches (card 110): REST's repos/list-branches and repos/get-branch
// against the same refs under refs/heads/, by name and tip.
var branchCols = []column{
	{name: "name", rest: "name", gql: "name"},
	{name: "tip", rest: "commit.sha", gql: "target.oid"},
}

var branchProtectionCols = []column{
	{name: "name", rest: "name", gql: "name"},
	{name: "protected", rest: "protected", gql: "branchProtectionRule.id", gqlMap: func(v any) any { return v != nil }},
}

var branchSummaryOnlyREST = []reasoned{
	{"protection", "REST's embedded summary does not expose the seeded review or required-check configuration"},
	{"protection_url", "an API URL"},
}

var branchesOnlyREST = append(slices.Clone(branchSummaryOnlyREST),
	reasoned{"commit.url", "an API URL"},
	reasoned{"protected", "compared by the branch protection entity; the reader installation can read the branch, but not its GraphQL rule"},
)

var branchOnlyREST = append(slices.Clone(branchesOnlyREST),
	reasoned{"commit", "compared by its SHA; the rest is the commit, which the commit entity compares"},
	reasoned{"_links", "an API URL and a web URL"},
)

func refEntities() []entity {
	return []entity{
		{
			name: "repository refs", shard: shardComments, ops: []string{"git/list-matching-refs"}, nodeType: "Ref", gqlCovers: []string{"Repository.refs"},
			columns: refCols, restOnly: refOnlyREST, subjects: repos,
			variants: []variant{
				{name: "branches", rest: "heads/", gql: `refPrefix: "refs/heads/"`},
				{name: "tags, alphabetically", rest: "tags/", gql: `refPrefix: "refs/tags/", orderBy: {field: ALPHABETICAL, direction: ASC}`},
			},
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/repos/"+s+"/git/matching-refs/"+vr.rest, refCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "refs", args: vr.gql}, refCols)
			},
		},
		{
			name: "ref", shard: shardComments, ops: []string{"git/get-ref"}, nodeType: "Ref", gqlCovers: []string{"Repository.ref"},
			columns: refCols, restOnly: refOnlyREST, subjects: refSubjects,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, ref, _ := strings.Cut(s, "@")
				return restOne(c, v, "/repos/"+repo+"/git/ref/"+ref, refCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, ref, _ := strings.Cut(s, "@")
				r := gqlIn(c, v, gqlRepoRoot(repo), "ref(qualifiedName: "+strconv.Quote("refs/"+ref)+")", refCols)
				// GraphQL's ref that doesn't exist is null, REST's a 404
				// (GitHub's both: the schema's nullable ref, git-rest 044).
				if r.outcome == answered && strings.Contains(r.detail, `"ref":null`) {
					return result{outcome: notFound, detail: r.detail}
				}
				return r
			},
		},
	}
}

const branchesByName = `refPrefix: "refs/heads/", orderBy: {field: ALPHABETICAL, direction: ASC}`

// branchEntities are a repository's branches and one branch by name (card
// 110), against the refs under refs/heads/, plus their protection (144).
func branchEntities() []entity {
	return []entity{
		{
			name: "repository branches", shard: shardComments, ops: []string{"repos/list-branches"}, nodeType: "Ref",
			columns: branchCols, restOnly: branchesOnlyREST, subjects: repos,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/branches", branchCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "refs", args: branchesByName}, branchCols)
			},
		},
		{
			name: "branch protection", shard: shardComments, ops: []string{"repos/list-branches"}, nodeType: "Ref",
			columns: branchProtectionCols, subjects: repos,
			restOnly: append(slices.Clone(branchSummaryOnlyREST), reasoned{"commit", "compared by the repository branches entity"}),
			// The reader installation lacks administration:read. Keep its
			// branch name/tip reads in the repository branches entity above.
			viewers: func(v world.Viewer) bool { return !isBot(v) },
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/branches", branchProtectionCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "refs", args: branchesByName}, branchProtectionCols)
			},
		},
		{
			name: "branch", shard: shardComments, ops: []string{"repos/get-branch"}, nodeType: "Ref",
			columns: branchCols, restOnly: branchOnlyREST, subjects: refSubjects,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, ref, _ := strings.Cut(s, "@")
				r := c.get(v, "/repos/"+repo+"/branches/"+strings.TrimPrefix(ref, "heads/"))
				// A renamed branch's old name: REST redirects to the new
				// one, GraphQL's ref is null (GitHub's both: git-rest 657,
				// and a ref names one branch).
				if r.status == http.StatusMovedPermanently {
					return result{outcome: notFound, detail: r.raw}
				}
				return restOneOf(c, r, branchCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, ref, _ := strings.Cut(s, "@")
				r := gqlIn(c, v, gqlRepoRoot(repo), "ref(qualifiedName: "+strconv.Quote("refs/"+ref)+")", branchCols)
				if r.outcome == answered && strings.Contains(r.detail, `"ref":null`) {
					return result{outcome: notFound, detail: r.detail}
				}
				return r
			},
		},
	}
}
