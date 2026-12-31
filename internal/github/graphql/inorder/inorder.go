// Package inorder has gqlgen's generated server resolve the fields of a selection, and the items of
// a list, one after the other, where gqlgen has a goroutine for each. The twin takes them one at a
// time in any case, so a goroutine only waited for its turn, and grew a stack of its own.
// Package gen puts these functions in place of gqlgen's (docs/graphql-codegen.md
// "The edits of the server").
package inorder

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
)

// Field is graphql.FieldSet.ResolveConcurrently of field i of out, done at once.
func Field(ctx context.Context, out *graphql.FieldSet, i int, nonNull bool, resolve func(context.Context) graphql.Marshaler) {
	put(out, i, nonNull, caught(ctx, resolve))
}

// Root is graphql.FieldSet.ResolveRootConcurrently, a query's own field, done at once.
func Root(ctx context.Context, out *graphql.FieldSet, oc *graphql.OperationContext, i int, nonNull bool, resolve func(context.Context) graphql.Marshaler) {
	put(out, i, nonNull, oc.RootResolverMiddleware(ctx, func(ctx context.Context) graphql.Marshaler { return caught(ctx, resolve) }))
}

// Slice is graphql.MarshalSliceConcurrently: every item is in it, null if it failed, and the caller
// makes a list null whose items can't be.
func Slice(ctx context.Context, length int, item func(context.Context, int) graphql.Marshaler) graphql.Array {
	out := make(graphql.Array, length)
	for i := range length {
		out[i] = caught(graphql.WithFieldContext(ctx, &graphql.FieldContext{Index: &i}), func(ctx context.Context) graphql.Marshaler { return item(ctx, i) })
	}
	return out
}

// put keeps a field's value, and counts it if it makes the object that the field is of null: Null
// where the schema has none, or RequiredNull, gqlgen's for a field that it was told of as it ran.
func put(out *graphql.FieldSet, i int, nonNull bool, v graphql.Marshaler) {
	out.Values[i] = v
	if nonNull && v == graphql.Null || !nonNull && v == graphql.RequiredNull {
		out.Invalids++
	}
}

// caught is what resolve gives, or null with an error at the field if it panics.
func caught(ctx context.Context, resolve func(context.Context) graphql.Marshaler) (v graphql.Marshaler) {
	defer func() {
		if r := recover(); r != nil {
			graphql.AddError(ctx, graphql.Recover(ctx, r))
			v = graphql.Null
		}
	}()
	return resolve(ctx)
}
