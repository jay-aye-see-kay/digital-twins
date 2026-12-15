package fidelity

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

// typeNotImplemented is the error type the twin answers what it doesn't
// implement with.
const typeNotImplemented = "NOT_IMPLEMENTED"

// served is the twin's schema and the fields it implements, loaded once.
var served = sync.OnceValues(func() (servedFields, error) { //nolint:gochecknoglobals // read-only once loaded
	schema, implemented, err := graphql.Served()
	if err != nil {
		return servedFields{}, fmt.Errorf("the twin's schema: %w", err)
	}
	return servedFields{schema: schema, implemented: implemented}, nil
})

type servedFields struct {
	schema      *ast.Schema
	implemented map[string]bool
}

// unimplementedField is a field a query asks for that the twin doesn't
// implement: its response keys from the root, and its coordinate.
type unimplementedField struct {
	keys  []string
	coord string
}

// prunedWrite is a GraphQL write's query without the fields the twin doesn't
// implement, and a stand-in for the answer the twin would have given with
// them: their NOT_IMPLEMENTED errors, at the paths GitHub's response has them
// (list indices included), so the comparison counts them as not implemented.
//
// A read the twin answers NOT_IMPLEMENTED is asked again without the fields
// (pruneQuery), but a write can only be sent once, and a non-null field the
// twin doesn't implement (Issue.viewerCanUpdate) nulls the payload around it,
// with the IDs later steps need (the created issue's). So a write leaves them
// out before it is sent. It answers false for a query that doesn't parse or
// validate, a write whose mutation the twin doesn't implement (its answer
// says so), and one with nothing to leave out.
func prunedWrite(query string, rec any) (pruned string, first []byte, ok bool) {
	sf, err := served()
	if err != nil {
		return "", nil, false
	}
	doc, perr := parser.ParseQuery(&ast.Source{Input: query})
	if perr != nil {
		return "", nil, false
	}
	validator.Walk(sf.schema, doc, &validator.Events{})
	var missing []unimplementedField
	for _, op := range doc.Operations {
		if op.Operation != ast.Mutation {
			return "", nil, false
		}
		for _, sel := range op.SelectionSet {
			f, isField := sel.(*ast.Field)
			if !isField || !sf.implemented["Mutation."+f.Name] {
				return "", nil, false
			}
			missing = append(missing, sf.unimplemented(doc, f.SelectionSet, []string{responseKey(f)}, nil)...)
		}
	}
	if len(missing) == 0 {
		return "", nil, false
	}
	paths := make([][]any, 0, len(missing))
	var errs []map[string]any
	for _, m := range missing {
		p := make([]any, len(m.keys))
		for i, k := range m.keys {
			p[i] = k
		}
		paths = append(paths, p)
		for _, at := range recordedPaths(rec, m.keys) {
			errs = append(errs, map[string]any{"type": typeNotImplemented, "path": at, "message": "not implemented: " + m.coord})
		}
	}
	if pruned, ok = pruneQuery(query, paths); !ok {
		return "", nil, false
	}
	first, err = json.Marshal(map[string]any{"errors": errs})
	if err != nil {
		return "", nil, false
	}
	return pruned, first, true
}

// unimplemented walks a selection set, typed by validator.Walk, for the
// fields the twin doesn't implement. A field asked for through an interface
// or a union is implemented if any of its object types implements it, as
// the gate decides on the concrete type.
func (sf servedFields) unimplemented(doc *ast.QueryDocument, set ast.SelectionSet, keys []string, seen map[string]bool) []unimplementedField {
	var out []unimplementedField
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if s.Name == "__typename" || s.ObjectDefinition == nil {
				continue
			}
			at := append(append([]string{}, keys...), responseKey(s))
			if !sf.implements(s.ObjectDefinition, s.Name) {
				out = append(out, unimplementedField{keys: at, coord: s.ObjectDefinition.Name + "." + s.Name})
				continue
			}
			out = append(out, sf.unimplemented(doc, s.SelectionSet, at, seen)...)
		case *ast.InlineFragment:
			out = append(out, sf.unimplemented(doc, s.SelectionSet, keys, seen)...)
		case *ast.FragmentSpread:
			f := doc.Fragments.ForName(s.Name)
			if f == nil || seen[s.Name] {
				continue
			}
			inner := map[string]bool{s.Name: true}
			for k := range seen {
				inner[k] = true
			}
			out = append(out, sf.unimplemented(doc, f.SelectionSet, keys, inner)...)
		}
	}
	return out
}

func (sf servedFields) implements(def *ast.Definition, field string) bool {
	if def.Kind == ast.Object {
		return sf.implemented[def.Name+"."+field]
	}
	for _, t := range sf.schema.GetPossibleTypes(def) {
		if sf.implemented[t.Name+"."+field] {
			return true
		}
	}
	return false
}

func responseKey(f *ast.Field) string {
	if f.Alias != "" {
		return f.Alias
	}
	return f.Name
}

// recordedPaths is where GitHub's response has the field at keys: each list
// on the way multiplies it by the list's indices. A field GitHub's response
// doesn't reach (a null on the way) has none.
func recordedPaths(rec any, keys []string) [][]any {
	body, _ := rec.(map[string]any)
	var out [][]any
	var walk func(v any, rest []string, at []any)
	walk = func(v any, rest []string, at []any) {
		switch x := v.(type) {
		case []any:
			for i, e := range x {
				walk(e, rest, append(append([]any{}, at...), i))
			}
		case map[string]any:
			if len(rest) == 0 {
				return
			}
			c, ok := x[rest[0]]
			if !ok {
				return
			}
			next := append(append([]any{}, at...), rest[0])
			if len(rest) == 1 {
				out = append(out, next)
				return
			}
			walk(c, rest[1:], next)
		}
	}
	walk(body["data"], keys, nil)
	return out
}

// withoutUnimplemented is a GraphQL write's request without the fields the
// twin doesn't implement, and the stand-in answer that says which they were
// (prunedWrite); any other request comes back as it is, with no stand-in.
func (r *replayer) withoutUnimplemented(req *http.Request, s Step) (*http.Request, []byte, error) {
	if s.Kind != KindWrite || req.URL.Path != graphQLPath || req.GetBody == nil {
		return req, nil, nil
	}
	rc, err := req.GetBody()
	if err != nil {
		return nil, nil, fmt.Errorf("the request's body again: %w", err)
	}
	var body map[string]any
	if derr := json.NewDecoder(rc).Decode(&body); derr != nil {
		return req, nil, nil //nolint:nilerr // a body that isn't JSON is sent as it is
	}
	q, _ := body["query"].(string)
	pruned, first, ok := prunedWrite(q, s.Response.Body)
	if !ok {
		return req, nil, nil
	}
	body["query"] = pruned
	again, err := r.retarget(req, body)
	if err != nil {
		return nil, nil, err
	}
	return again, first, nil
}
