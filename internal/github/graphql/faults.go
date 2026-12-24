package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
)

// scriptedError is the error a graphql_error rule puts at the field being
// resolved, or nil. It comes before the resolver, so a mutation's own field
// writes nothing. gqlgen adds the path and locations, and nulls the nearest
// nullable parent of a field that can't be null.
func scriptedError(ctx context.Context, fc *gqlgen.FieldContext) error {
	rule, ok := faults.Deferred(ctx)
	if !ok || rule.Effect != faultdomain.GraphQLError || rule.Error.Path != fc.Path().String() {
		return nil
	}
	var caller faults.Caller
	if m := budget.From(ctx); m != nil {
		caller = m.Caller()
	}
	return newError(ErrScripted, rule.Error.Type, "%s", faults.FieldMessage(*rule.Error, caller, budget.RequestID(ctx)))
}

// timedOut answers a query with the timeout if a size rule says that resp is
// too big, and reports whether it did. Otherwise a scripted error that is in
// resp is counted as put.
func timedOut(ctx context.Context, w http.ResponseWriter, resp *gqlgen.Response, oc *gqlgen.OperationContext) bool {
	if match := faults.BySize(ctx); match != nil {
		n, err := returnedNodes(resp.Data, oc.Operation.SelectionSet)
		if err != nil {
			http.Error(w, "twin error: "+err.Error(), http.StatusInternalServerError)
			return true
		}
		if rule := match(n); rule != nil {
			faults.WriteQueryTimeout(w, rule.StatusOr(), budget.RequestID(ctx))
			return true
		}
	}
	if hasScripted(resp.Errors) {
		faults.Put(ctx)
	}
	return false
}

func hasScripted(errs gqlerror.List) bool {
	for _, e := range errs {
		if errors.Is(e, ErrScripted) {
			return true
		}
	}
	return false
}

// returnedNodes is how many nodes an answer has: the items of its connections,
// as rateLimit's nodeCount counts them (cost.go), but those that came back
// rather than those asked for.
func returnedNodes(data json.RawMessage, set ast.SelectionSet) (int64, error) {
	if len(data) == 0 {
		return 0, nil
	}
	var v any
	if err := decodeNumbers(data, &v); err != nil {
		return 0, err
	}
	return countNodes(v, fields(set)), nil
}

// countNodes counts the nodes under v, which selected answers: an object, or a
// list of them.
func countNodes(v any, selected []*ast.Field) int64 {
	var n int64
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			n += countNodes(item, selected)
		}
	case map[string]any:
		// A name selected more than once is one field, with all their selections.
		connection := map[string]bool{}
		under := map[string][]*ast.Field{}
		for _, f := range selected {
			connection[f.Alias] = connection[f.Alias] || isConnection(f)
			under[f.Alias] = append(under[f.Alias], fields(f.SelectionSet)...)
		}
		for name, sub := range under {
			if connection[name] {
				n += itemCount(v[name], sub)
			}
			n += countNodes(v[name], sub)
		}
	}
	return n
}

// itemCount is how many items a connection's answer has. Its nodes and its edges are
// the same items, so they count once.
func itemCount(connection any, selected []*ast.Field) int64 {
	object, _ := connection.(map[string]any)
	var most int64
	for _, f := range selected {
		if f.Name != "nodes" && f.Name != "edges" {
			continue
		}
		list, _ := object[f.Alias].([]any)
		var n int64
		for _, item := range list {
			if item != nil {
				n++
			}
		}
		most = max(most, n)
	}
	return most
}
