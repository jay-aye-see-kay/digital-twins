package fidelity

import (
	"os"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/validator"
)

func TestGraphQLSelections(t *testing.T) {
	t.Parallel()
	schema, err := validator.LoadSchema(validator.Prelude, &ast.Source{Input: `
 interface Node { id: ID! }
 type User implements Node { id: ID! name: String }
 type Repo implements Node { id: ID! name: String }
 type Query { node: Node user: User }
 type Mutation { update: User }
 `})
	if err != nil {
		t.Fatal(err)
	}
	c := &GraphQLCoverage{Seen: map[string]bool{}}
	query := `query One { a: user { ...Fields name @skip(if: true) } node { id ... on Repo { name } } } fragment Fields on User { id } query Two { user { name } }`
	if !c.add(schema, query, "One", nil) {
		t.Fatal("valid operation rejected")
	}
	for _, coord := range []string{"Query.user", "Query.node", "User.id", "Repo.name"} {
		if !c.Seen[coord] {
			t.Errorf("missing %s", coord)
		}
	}
	for _, coord := range []string{"User.name", "Repo.id", "Node.id"} {
		if c.Seen[coord] {
			t.Errorf("unexpected %s", coord)
		}
	}
	if c.add(schema, query, "", nil) || c.add(schema, query, "Absent", nil) {
		t.Error("ambiguous or missing operation accepted")
	}
	if c.add(schema, `query { user { id nonexistent } }`, "", nil) {
		t.Error("invalid query accepted")
	}
	if c.add(schema, `query { user { ...Loop } } fragment Loop on User { ...Loop }`, "", nil) {
		t.Error("cyclic fragment accepted")
	}
	if !c.add(schema, `mutation { update { name } }`, "", nil) || !c.Seen["Mutation.update"] {
		t.Error("mutation missing")
	}
}

func TestGraphQLNonNull(t *testing.T) {
	t.Parallel()
	schema, err := validator.LoadSchema(validator.Prelude, &ast.Source{Input: `
 interface Node { id: ID! }
 type User implements Node { id: ID! name: String hidden: Boolean }
 type Repo implements Node { id: ID! name: String }
 type Query { nodes: [Node] users: [User] }
 `})
	if err != nil {
		t.Fatal(err)
	}
	c := &GraphQLCoverage{Seen: map[string]bool{}}
	data := map[string]any{
		"users": []any{},
		"nodes": []any{nil, map[string]any{"__typename": "User", "label": "alice", "hidden": false, "name": nil}},
	}
	q := `{ users { id } nodes { __typename ... on Repo { label: name } ...U } } fragment U on User { label: name hidden name }`
	if !c.add(schema, q, "", data) {
		t.Fatal("valid operation rejected")
	}
	for k, want := range map[string]bool{"Query.users": true, "User.id": false, "User.name": true, "User.hidden": true, "Repo.name": false} {
		if !c.Seen[k] || c.NonNull[k] != want {
			t.Errorf("%s: selected %t, non-null %t, want true, %t", k, c.Seen[k], c.NonNull[k], want)
		}
	}
}

func TestMetadataCaptureQuery(t *testing.T) {
	t.Parallel()
	s, err := graphQLSchema(root)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(root + "/scripts/capture/pr-metadata.graphql")
	if err != nil {
		t.Fatal(err)
	}
	c := GraphQLCoverage{Seen: map[string]bool{}}
	if !c.add(s, string(raw), "PRMetadata", nil) {
		t.Fatal("the planned PRMetadata capture no longer validates against the pinned schema")
	}
}

func TestRecordedGraphQLRepository(t *testing.T) {
	t.Parallel()
	c, err := RecordedGraphQL(root)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Seen["Query.repository"] {
		t.Fatal("recorded repository query missing")
	}
	missing, err := MissingGraphQL(root, 1, c.Seen)
	if err != nil {
		t.Fatal(err)
	}
	for _, coord := range missing {
		if c.Seen[coord] {
			t.Errorf("listed a recorded coordinate as missing: %s", coord)
		}
	}
}
