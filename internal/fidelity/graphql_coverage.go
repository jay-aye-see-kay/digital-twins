package fidelity

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

const graphQLPath = "/graphql"

// GraphQLCoverage measures selections and non-null evidence, not correctness.
type GraphQLCoverage struct {
	Seen    map[string]bool
	NonNull map[string]bool // returned at least once by GitHub, not merely requested
	Ignored int             // GraphQL requests that cannot safely be attributed
}

func graphQLSchema(root string) (*ast.Schema, error) {
	raw, err := os.ReadFile(filepath.Join(root, "specs/github/schema.docs.graphql")) //nolint:gosec // pinned repository schema
	if err != nil {
		return nil, fmt.Errorf("graphql coverage: %w", err)
	}
	s, err := validator.LoadSchema(validator.Prelude, &ast.Source{Input: string(raw)})
	if err != nil {
		return nil, fmt.Errorf("graphql coverage: %w", err)
	}
	return s, nil
}

// RecordedGraphQL reads the same recordings as REST coverage, including writes
// and steps skipped by replay. Invalid or ambiguous requests contribute nothing.
func RecordedGraphQL(root string) (*GraphQLCoverage, error) {
	schema, err := graphQLSchema(root)
	if err != nil {
		return nil, err
	}
	c := &GraphQLCoverage{Seen: map[string]bool{}}
	for _, s := range Scenarios() {
		if s.Skip != "" {
			continue
		}
		f, err := os.Open(s.RecordingPath(root))
		if err != nil {
			return nil, fmt.Errorf("graphql coverage: %w", err)
		}
		rec, err := ReadRecording(f)
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		for _, st := range rec.Steps {
			if st.Request.Method != http.MethodPost || strings.SplitN(st.Request.Path, "?", 2)[0] != graphQLPath {
				continue
			}
			body, ok := st.Request.Body.(map[string]any)
			if !ok {
				c.Ignored++
				continue
			}
			q, _ := body["query"].(string)
			name, ok := body["operationName"].(string)
			if value, exists := body["operationName"]; exists && value != nil && !ok {
				c.Ignored++
				continue
			}
			response, _ := st.Response.Body.(map[string]any)
			if !c.add(schema, q, name, response["data"]) {
				c.Ignored++
			}
		}
	}
	return c, nil
}

func (c *GraphQLCoverage) add(schema *ast.Schema, query, name string, data any) bool {
	doc, err := parser.ParseQuery(&ast.Source{Input: query})
	if err != nil || len(validator.ValidateWithRules(schema, doc, rules.NewDefaultRules())) != 0 {
		return false
	}
	var op *ast.OperationDefinition
	if name != "" {
		op = doc.Operations.ForName(name)
	} else if len(doc.Operations) == 1 {
		op = doc.Operations[0]
	}
	if op == nil {
		return false
	}
	c.selectFields(op.SelectionSet)
	if c.NonNull == nil {
		c.NonNull = map[string]bool{}
	}
	c.observe(op.SelectionSet, data, "")
	return true
}

// Conditional selections are not guaranteed to execute. The validator has
// resolved fragments and field parents; only concrete object coordinates can
// count, never all possible implementations of an interface or union.
func (c *GraphQLCoverage) selectFields(set ast.SelectionSet) {
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if conditional(s.Directives) {
				continue
			}
			if s.ObjectDefinition != nil && s.ObjectDefinition.Kind == ast.Object && !strings.HasPrefix(s.Name, "__") {
				c.Seen[s.ObjectDefinition.Name+"."+s.Name] = true
			}
			c.selectFields(s.SelectionSet)
		case *ast.InlineFragment:
			if !conditional(s.Directives) {
				c.selectFields(s.SelectionSet)
			}
		case *ast.FragmentSpread:
			if !conditional(s.Directives) && s.Definition != nil && !conditional(s.Definition.Directives) {
				c.selectFields(s.Definition.SelectionSet)
			}
		}
	}
}

func conditional(ds ast.DirectiveList) bool {
	return ds.ForName("skip") != nil || ds.ForName("include") != nil
}

// observe walks the response alongside the validated document. An empty
// connection is evidence for its own fields, not the shape of unseen nodes.
// On abstract results require a concrete __typename to disambiguate aliases
// shared by mutually exclusive fragments. Conservative undercounts are fine.
func (c *GraphQLCoverage) observe(set ast.SelectionSet, value any, parent string) {
	if list, ok := value.([]any); ok {
		for _, item := range list {
			c.observe(set, item, parent)
		}
		return
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return
	}
	if actual, ok := obj["__typename"].(string); ok {
		parent = actual
	}
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if conditional(s.Directives) || obj[s.Alias] == nil || s.ObjectDefinition == nil {
				continue
			}
			if s.ObjectDefinition.Kind == ast.Object && !strings.HasPrefix(s.Name, "__") {
				c.NonNull[s.ObjectDefinition.Name+"."+s.Name] = true
			}
			c.observe(s.SelectionSet, obj[s.Alias], s.Definition.Type.Name())
		case *ast.InlineFragment:
			if !conditional(s.Directives) && (s.TypeCondition == "" || s.TypeCondition == parent) {
				c.observe(s.SelectionSet, obj, parent)
			}
		case *ast.FragmentSpread:
			f := s.Definition
			if !conditional(s.Directives) && f != nil && !conditional(f.Directives) && f.TypeCondition == parent {
				c.observe(f.SelectionSet, obj, parent)
			}
		}
	}
}

// MissingGraphQL returns sorted in-scope coordinates absent from recordings.
func MissingGraphQL(root string, milestone int, seen map[string]bool) ([]string, error) {
	fields, err := scope.LoadFields(root)
	if err != nil {
		return nil, fmt.Errorf("graphql coverage: %w", err)
	}
	var missing []string
	for _, f := range fields {
		if f.Milestone == milestone && f.Status == scope.In && !seen[f.Coord] {
			missing = append(missing, f.Coord)
		}
	}
	slices.Sort(missing)
	return missing, nil
}
