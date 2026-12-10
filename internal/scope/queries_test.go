package scope

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

// TestFieldQueriesAreValid checks every field-by-field read of milestone 2
// against GitHub's schema (the capture sends them to GitHub, where a document
// that doesn't validate wastes the sitting), and that each reads a type's
// fields: no type is left unreached, and nothing is skipped.
func TestFieldQueriesAreValid(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(root, "specs", "github", "schema.docs.graphql"))
	if err != nil {
		t.Fatal(err)
	}
	schema, serr := validator.LoadSchema(validator.Prelude, &ast.Source{Name: "schema.docs.graphql", Input: string(raw)})
	if serr != nil {
		t.Fatal(serr)
	}
	qs, unreached, err := FieldQueries(root, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) < 70 {
		t.Errorf("%d field queries, want one per type", len(qs))
	}
	for _, typ := range unreached {
		t.Errorf("no read reaches %s", typ)
	}
	for _, q := range qs {
		for _, s := range q.Skipped {
			t.Errorf("%s skips %s", q.Type, s)
		}
		doc, perr := parser.ParseQuery(&ast.Source{Name: q.Type, Input: q.Query})
		if perr != nil {
			t.Errorf("%s: %v\n%s", q.Type, perr, q.Query)
			continue
		}
		for _, e := range validator.ValidateWithRules(schema, doc, nil) {
			t.Errorf("%s: %v\n%s", q.Type, e, q.Query)
		}
	}
}
