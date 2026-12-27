package agreement

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
)

// selects are the fields that a selection set (without braces) asks of a type, at every
// depth, each as Type.field: how the coverage checks know what a column or a query reads. A
// field asked of an interface is counted for none of its types, as which of them answers
// isn't known.
func selects(typ, selection string) (map[string]bool, error) {
	doc, err := parser.ParseQuery(&ast.Source{Input: "{ " + selection + " }"})
	if err != nil {
		return nil, fmt.Errorf("selection on %s: %w", typ, err)
	}
	s := selector{schema: exec.NewExecutableSchema(exec.Config{}).Schema(), fragments: doc.Fragments, out: map[string]bool{}}
	for _, op := range doc.Operations {
		s.of(typ, op.SelectionSet)
	}
	return s.out, nil
}

// covers are what selects finds, for an entity whose own query isn't made of its columns.
func covers(typ, selection string) []string {
	fields, err := selects(typ, selection)
	if err != nil {
		panic(err)
	}
	return slices.Sorted(maps.Keys(fields))
}

// asked is what an entity says it asks, REST's operations and GraphQL's fields, that no
// request of its comparison has asked yet: what it declares counts as compared for the
// coverage checks, which can't see what is sent.
type asked struct {
	sync.Mutex

	left    map[string]bool
	queries map[string]bool // that were looked into
}

func newAsked(e entity) *asked {
	a := &asked{left: map[string]bool{}, queries: map[string]bool{}}
	for _, name := range slices.Concat(e.ops, e.gqlCovers) {
		a.left[name] = true
	}
	return a
}

// rest and graphql note what a request asks. A nil asked notes nothing.
func (a *asked) rest(method, path string) {
	if a == nil {
		return
	}
	a.Lock()
	defer a.Unlock()
	if len(a.left) == 0 {
		return
	}
	path, _, _ = strings.Cut(path, "?")
	if op, ok := rest.OperationID(method, path); ok {
		delete(a.left, op)
	}
}

func (a *asked) graphql(t *testing.T, query string) {
	t.Helper()
	if a == nil {
		return
	}
	a.Lock()
	defer a.Unlock()
	if len(a.left) == 0 || a.queries[query] {
		return
	}
	a.queries[query] = true
	fields, err := selects("Query", strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(query), "{"), "}"))
	if err != nil {
		t.Fatal(err)
	}
	for name := range fields {
		delete(a.left, name)
	}
}

// check fails on what nothing asked.
func (a *asked) check(t *testing.T, name string) {
	t.Helper()
	for _, what := range slices.Sorted(maps.Keys(a.left)) {
		t.Errorf("%s says that it compares %s, which none of its requests asked for", name, what)
	}
}

type selector struct {
	schema    *ast.Schema
	fragments ast.FragmentDefinitionList
	out       map[string]bool
}

func (s selector) of(typ string, set ast.SelectionSet) {
	def := s.schema.Types[typ]
	if def == nil {
		return
	}
	for _, sel := range set {
		switch x := sel.(type) {
		case *ast.Field:
			f := def.Fields.ForName(x.Name)
			if f == nil {
				continue // __typename
			}
			if def.Kind == ast.Object {
				s.out[typ+"."+x.Name] = true
			}
			s.of(f.Type.Name(), x.SelectionSet)
		case *ast.InlineFragment:
			on := x.TypeCondition
			if on == "" {
				on = typ
			}
			s.of(on, x.SelectionSet)
		case *ast.FragmentSpread:
			if f := s.fragments.ForName(x.Name); f != nil {
				s.of(f.TypeCondition, f.SelectionSet)
			}
		}
	}
}
