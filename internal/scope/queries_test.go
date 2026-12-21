package scope

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

// TestFieldQueriesAreValid checks each prepared milestone's field-by-field
// reads against GitHub's pinned schema: no type is left unreached, and
// nothing is skipped.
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
	t.Run("issues", func(t *testing.T) {
		t.Parallel()
		validateFieldQueries(t, schema, 2, 70)
	})
	t.Run("checks", func(t *testing.T) {
		t.Parallel()
		validateFieldQueries(t, schema, 5, 31)
	})
	t.Run("checks capture documents", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"checks.graphql", "check-create-refusal.graphql"} {
			raw, err := os.ReadFile(filepath.Join(root, "scripts", "capture", name)) //nolint:gosec // G304: name comes only from the fixed capture document list above
			if err != nil {
				t.Fatal(err)
			}
			validateQuery(t, schema, name, string(raw))
		}
	})
}

func validateFieldQueries(t *testing.T, schema *ast.Schema, milestone, minQueries int) {
	t.Helper()
	qs, unreached, err := FieldQueries(root, milestone)
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) < minQueries {
		t.Errorf("%d field queries, want one per type", len(qs))
	}
	for _, typ := range unreached {
		t.Errorf("no read reaches %s", typ)
	}
	for _, q := range qs {
		if milestone == 5 && (len(q.Personas) == 0 || slices.Contains(q.Personas, "admin")) {
			t.Errorf("%s names unusable capture personas: %v", q.Type, q.Personas)
		}
		for _, s := range q.Skipped {
			t.Errorf("%s skips %s", q.Type, s)
		}
		validateQuery(t, schema, q.Type, q.Query)
	}
}

func validateQuery(t *testing.T, schema *ast.Schema, name, query string) {
	t.Helper()
	doc, perr := parser.ParseQuery(&ast.Source{Name: name, Input: query})
	if perr != nil {
		t.Errorf("%s: %v\n%s", name, perr, query)
		return
	}
	for _, e := range validator.ValidateWithRules(schema, doc, nil) {
		t.Errorf("%s: %v\n%s", name, e, query)
	}
}

func TestCheckFieldQueryFixtures(t *testing.T) {
	t.Parallel()
	qs, _, err := FieldQueries(root, 5)
	if err != nil {
		t.Fatal(err)
	}
	wants := map[string][]string{
		"Status":                         {"object(oid: $sha)", "status {", "context(name: $ctx)"},
		"StatusContextStateCount":        {"statusCheckRollup {", "contexts(first: 10)", "statusContextCountsByState {"},
		"CheckRunStateCount":             {"statusCheckRollup {", "contexts(first: 10)", "checkRunCountsByState {"},
		"CheckAnnotationPosition":        {"checkSuites(first: 3)", "annotations(first: 2)", "location { start {"},
		"CheckStepEdge":                  {"checkRuns(first: 10)", "steps(first: 5) { edges {"},
		"WorkflowRun":                    {"checkSuites(first: 3)", "workflowRun {"},
		"RequiredStatusCheckDescription": {"ref(qualifiedName: $ref) { branchProtectionRule { requiredStatusChecks {"},
		"PullRequest":                    {"pullRequest(number: $num) { statusCheckRollup {"},
	}
	for _, q := range qs {
		for _, part := range wants[q.Type] {
			if !strings.Contains(q.Query, part) {
				t.Errorf("%s missing fixture path %q: %s", q.Type, part, q.Query)
			}
		}
		delete(wants, q.Type)
	}
	if len(wants) > 0 {
		t.Errorf("missing fixture queries: %v", wants)
	}
}
