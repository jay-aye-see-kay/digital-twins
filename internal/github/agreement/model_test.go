package agreement

import (
	"slices"
	"testing"
)

func TestGraphQLCoverageRoots(t *testing.T) {
	t.Parallel()
	cols := []column{
		{gql: "checkRuns(first: 1).totalCount"},
		{gql: "matchingPullRequests(first: 100).nodes.number"},
		{gql: "publicRepos: repositories(privacy: PUBLIC).totalCount"},
		{gql: "owner.login"},
		{gql: "edge.cursor"},
		{gql: "__typename"},
		{rest: "id"},
	}
	want := []string{"checkRuns", "matchingPullRequests", "repositories", "owner"}
	if got := gqlRoots(cols); !slices.Equal(got, want) {
		t.Errorf("GraphQL coverage roots = %q, want %q", got, want)
	}
}
