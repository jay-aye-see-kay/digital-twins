package inorder_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/inorder"
)

var errResolver = errors.New("a resolver's error")

// asked is a context as gqlgen has it at an object, "at", of a query, and the errors put in it.
func asked(t *testing.T) (context.Context, *graphql.OperationContext, func() gqlerror.List) {
	t.Helper()
	recovers := func(_ context.Context, r any) error { return gqlerror.Errorf("panicked: %v", r) }
	oc := &graphql.OperationContext{
		RootResolverMiddleware: func(ctx context.Context, next graphql.RootResolver) graphql.Marshaler { return next(ctx) },
		RecoverFunc:            recovers,
	}
	ctx := graphql.WithResponseContext(graphql.WithOperationContext(t.Context(), oc), graphql.DefaultErrorPresenter, recovers)
	ctx = graphql.WithFieldContext(ctx, &graphql.FieldContext{Field: graphql.CollectedField{Field: &ast.Field{Alias: "at"}}})
	return ctx, oc, func() gqlerror.List { return graphql.GetErrors(ctx) }
}

func written(m graphql.Marshaler) string {
	var b bytes.Buffer
	m.MarshalGQL(&b)
	return b.String()
}

// said is the messages and paths of errors, in an order of their own: gqlgen's come as its
// goroutines end.
func said(errs gqlerror.List) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, e.Error())
	}
	slices.Sort(out)
	return out
}

// resolvers are what a field's or an item's resolver may do.
func resolvers() map[string]func(context.Context) graphql.Marshaler {
	return map[string]func(context.Context) graphql.Marshaler{
		"answers":           func(context.Context) graphql.Marshaler { return graphql.MarshalString("x") },
		"lists":             func(context.Context) graphql.Marshaler { return graphql.Array{graphql.Null, graphql.True} },
		"is null":           func(context.Context) graphql.Marshaler { return graphql.Null },
		"is refused a null": func(context.Context) graphql.Marshaler { return graphql.RequiredNull },
		"fails": func(ctx context.Context) graphql.Marshaler {
			graphql.AddError(ctx, errResolver)
			return graphql.Null
		},
		"panics": func(context.Context) graphql.Marshaler { panic("of its own") },
	}
}

// TestAnswersAsGqlgen: a field, a query's own field and a list come to what gqlgen's functions
// make of them, with the same errors and the same nulls, whatever their resolvers do.
func TestAnswersAsGqlgen(t *testing.T) {
	t.Parallel()
	fields := []graphql.CollectedField{{Field: &ast.Field{Alias: "a"}}, {Field: &ast.Field{Alias: "b"}}, {Field: &ast.Field{Alias: "c"}}}
	for name, resolve := range resolvers() {
		for _, c := range []struct{ nonNull, root bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
			ctx, oc, errs := asked(t)
			out := graphql.NewFieldSet(fields)
			theirs, theirOC, theirErrs := asked(t)
			want := graphql.NewFieldSet(fields)
			group := graphql.NewDeferredGroup(theirs)
			for i := range fields {
				if c.root {
					inorder.Root(ctx, out, oc, i, c.nonNull, resolve)
					want.ResolveRootConcurrently(theirs, theirOC, i, true, c.nonNull, resolve)
				} else {
					inorder.Field(ctx, out, i, c.nonNull, resolve)
					want.ResolveConcurrently(theirOC, &group, i, true, c.nonNull, resolve)
				}
			}
			want.Dispatch(theirs)
			if written(out) != written(want) || out.Invalids != want.Invalids || !slices.Equal(said(errs()), said(theirErrs())) {
				t.Errorf("a field that %s (%+v): %s, %d invalid, %q; gqlgen's %s, %d, %q",
					name, c, written(out), out.Invalids, said(errs()), written(want), want.Invalids, said(theirErrs()))
			}
		}
	}
}

func TestListsAsGqlgen(t *testing.T) {
	t.Parallel()
	for name, resolve := range resolvers() {
		item := func(ctx context.Context, i int) graphql.Marshaler {
			if at := graphql.GetFieldContext(ctx).Index; at == nil || *at != i {
				t.Errorf("item %d has the index %v", i, at)
			}
			if i == 1 {
				return graphql.True
			}
			return resolve(ctx)
		}
		for length := range 4 {
			ctx, _, errs := asked(t)
			theirs, _, theirErrs := asked(t)
			out, want := inorder.Slice(ctx, length, item), graphql.MarshalSliceConcurrently(theirs, length, 0, false, item)
			if written(out) != written(want) || !slices.Equal(said(errs()), said(theirErrs())) {
				t.Errorf("%d items that each %s: %s, %q; gqlgen's %s, %q", length, name, written(out), said(errs()), written(want), said(theirErrs()))
			}
		}
	}
}

// TestInOrder: each is done before the next begins.
func TestInOrder(t *testing.T) {
	t.Parallel()
	ctx, _, _ := asked(t)
	var order []int
	inorder.Slice(ctx, 50, func(_ context.Context, i int) graphql.Marshaler {
		order = append(order, i)
		return graphql.True
	})
	if len(order) != 50 || !slices.IsSorted(order) {
		t.Errorf("items resolved in the order %v", order)
	}
}
