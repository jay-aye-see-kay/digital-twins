package agreement

import (
	"maps"
	"slices"
	"testing"
)

// TestSelects: what the coverage checks take a selection to ask, whatever its fields' aliases
// and arguments, through lists and unions, and of an interface only what is on a type of it.
func TestSelects(t *testing.T) {
	t.Parallel()
	got, err := selects("PullRequest", selection([]column{
		{gql: "checksUrl"},
		{gql: "thumbsUp:reactions(content: THUMBS_UP).totalCount"},
		{gql: "mergeCommit.tree.oid"},
		{gql: "author.login"},
		{gql: "edge.cursor"},
		{gql: "__typename"},
		{rest: "id"},
	}, false)+" author { ... on User { name } }")
	want := []string{"Commit.tree", "PullRequest.author", "PullRequest.checksUrl", "PullRequest.mergeCommit", "PullRequest.reactions", "ReactionConnection.totalCount", "Tree.oid", "User.name"}
	if names := slices.Sorted(maps.Keys(got)); err != nil || !slices.Equal(names, want) {
		t.Errorf("%q, %v, want %q", names, err, want)
	}
}

// TestAsked: an entity that says it compares what none of its requests asks for is found, and
// one that asks for it isn't.
func TestAsked(t *testing.T) {
	t.Parallel()
	a := newAsked(entity{ops: []string{"repos/get", "repos/list-tags"}, gqlCovers: []string{"Query.repository", "Repository.name", "Repository.url"}})
	a.rest("GET", "/repos/acme/api?per_page=1")
	a.graphql(t, `{ repository(owner: "acme", name: "api") { name } }`)
	if left := slices.Sorted(maps.Keys(a.left)); !slices.Equal(left, []string{"Repository.url", "repos/list-tags"}) {
		t.Errorf("left %q", left)
	}
}
