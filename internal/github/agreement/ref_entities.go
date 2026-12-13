package agreement

import (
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

func refEntities() []entity {
	return []entity{
		{
			name: "repository refs", ops: []string{"git/list-matching-refs"}, nodeType: "Ref", gqlCovers: []string{"Repository.refs"},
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
			name: "ref", ops: []string{"git/get-ref"}, nodeType: "Ref", gqlCovers: []string{"Repository.ref"},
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
