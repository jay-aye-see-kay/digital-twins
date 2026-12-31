package graphql

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
)

// maxNodes is the most nodes a query may ask for (observed: "the maximum
// limit of 500,000").
const maxNodes = 500_000

// rateLimitField is Query.rateLimit, which a query's cost treats apart.
const rateLimitField = "rateLimit"

// typeMaxNodeLimit is the error a query over maxNodes gets, before it runs.
const typeMaxNodeLimit = "MAX_NODE_LIMIT_EXCEEDED"

// cost is what a query costs, worked out from the document before it runs,
// by GitHub's documented rule (all of it observed in
// captures/20261201T083900Z-limits; docs/rate-limits.md):
//
//   - Every connection (a field with first or last) is one request for each
//     item its parent connections can return, and returns up to its page
//     size times that many nodes. A query with no connection makes none.
//   - The cost is the requests divided by 100, rounded half up, and at least
//     1 (150 requests cost 2, 149 cost 1).
//   - nodeCount is the nodes, summed over the connections. Fragments count
//     each time they're spread.
//   - Over 500,000 nodes, the query is refused: naming the first connection
//     that is over by itself, or else the total.
type cost struct {
	requests, nodes int64
	// dryRun is rateLimit(dryRun: true): the query is costed, and refused if
	// it's too big, but nothing is spent.
	dryRun bool
	// free is a query of rateLimit alone, which spends nothing though its
	// cost reads 1.
	free bool
	// tooBig is the node limit's error, if the query is over it.
	tooBig *gqlerror.Error
}

// points is what the query costs.
func (c cost) points() int { return int(max(1, (c.requests+50)/100)) }

// charge is what running the query spends: nothing for a dry run or a query
// of rateLimit alone, and 1 for one over the node limit, which doesn't run.
func (c cost) charge() int {
	switch {
	case c.dryRun || c.free:
		return 0
	case c.tooBig != nil:
		return 1
	}
	return c.points()
}

// queryCost costs an operation that has passed validation.
func queryCost(oc *gqlgen.OperationContext) cost {
	var c cost
	c.free = true
	root := fields(oc.Operation.SelectionSet)
	for _, f := range root {
		if f.Name != rateLimitField && f.Name != "__typename" {
			c.free = false
		}
		if f.Name == rateLimitField {
			if dry, ok := f.ArgumentMap(oc.Variables)["dryRun"].(bool); ok && dry {
				c.dryRun = true
			}
		}
	}
	walk(&c, oc.Operation.SelectionSet, 1, oc.Variables)
	if c.tooBig == nil && c.nodes > maxNodes {
		c.tooBig = &gqlerror.Error{
			Message:    fmt.Sprintf("This query requests up to %s possible nodes which exceeds the maximum limit of %s.", thousands(c.nodes), thousands(maxNodes)),
			Extensions: map[string]any{extType: typeMaxNodeLimit},
		}
	}
	return c
}

// walk adds up, into c, a selection's connections, each of its items multiplying
// what's under it by mult.
func walk(c *cost, set ast.SelectionSet, mult int64, vars map[string]any) {
	for _, f := range fields(set) {
		if !isConnection(f) {
			walk(c, f.SelectionSet, mult, vars)
			continue
		}
		n := mult * pageSize(f, vars)
		c.requests += mult
		c.nodes += n
		if n > maxNodes && c.tooBig == nil {
			c.tooBig = &gqlerror.Error{
				Message: fmt.Sprintf("By the time this query traverses to the %s connection, it is requesting up to %s possible nodes which exceeds the maximum limit of %s.",
					f.Name, thousands(n), thousands(maxNodes)),
				Locations:  []gqlerror.Location{{Line: f.Position.Line, Column: f.Position.Column}},
				Extensions: map[string]any{extType: typeMaxNodeLimit},
			}
		}
		walk(c, f.SelectionSet, n, vars)
	}
}

// fields are a selection's fields, with fragments spread in place: once for
// each spread.
func fields(set ast.SelectionSet) []*ast.Field {
	var out []*ast.Field
	for _, s := range set {
		switch s := s.(type) {
		case *ast.Field:
			out = append(out, s)
		case *ast.InlineFragment:
			out = append(out, fields(s.SelectionSet)...)
		case *ast.FragmentSpread:
			if s.Definition != nil {
				out = append(out, fields(s.Definition.SelectionSet)...)
			}
		}
	}
	return out
}

// isConnection is a field that pages: a *Connection with first and last.
func isConnection(f *ast.Field) bool {
	d := f.Definition
	return d != nil && d.Type != nil && strings.HasSuffix(d.Type.Name(), "Connection") &&
		d.Arguments.ForName("first") != nil && d.Arguments.ForName("last") != nil
}

// pageSize is a connection's first, or else its last. Without either, the
// query fails as it runs (MISSING_PAGINATION_BOUNDARIES), and the twin
// counts no nodes for it (believed: not recorded).
func pageSize(f *ast.Field, vars map[string]any) int64 {
	args := f.ArgumentMap(vars)
	for _, name := range []string{"first", "last"} {
		if n, ok := toInt(args[name]); ok {
			return max(0, n)
		}
	}
	return 0
}

func toInt(v any) (int64, bool) {
	switch v := v.(type) {
	case int64:
		return v, true
	case int:
		return int64(v), true
	case float64:
		return int64(v), true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	}
	return 0, false
}

// thousands writes n with commas, as GitHub's messages do.
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// spent is what a query spent and what its budget is now, for rateLimit.
type spent struct {
	cost   cost
	budget ratelimit.Budget
}

type spentKey struct{}

func withSpent(ctx context.Context, s spent) context.Context {
	return context.WithValue(ctx, spentKey{}, s)
}

// RateLimit is Query.rateLimit: the query's cost and the viewer's GraphQL
// budget after it (observed: used includes this query's points, and a dry
// run's budget is untouched). dryRun is read when the query is costed.
func (queryResolver) RateLimit(ctx context.Context, _ *bool) (*model.RateLimit, error) {
	s, ok := ctx.Value(spentKey{}).(spent)
	if !ok {
		return nil, fmt.Errorf("%w: the query wasn't costed", ErrUnexpected)
	}
	b := s.budget
	return &model.RateLimit{
		Cost: s.cost.points(), Limit: b.Limit, NodeCount: int(s.cost.nodes),
		Remaining: b.Remaining(), Used: b.Used, ResetAt: b.Reset.UTC().Format(time.RFC3339),
	}, nil
}

// rateLimitOnly is a dry run's answer: GitHub costs the query but runs only
// rateLimit, so the data has nothing else (observed). The twin runs the
// whole query and keeps the rateLimit fields and their errors.
func rateLimitOnly(resp *gqlgen.Response, oc *gqlgen.OperationContext) *gqlgen.Response {
	keep := map[string]bool{}
	for _, f := range fields(oc.Operation.SelectionSet) {
		if f.Name == rateLimitField {
			keep[f.Alias] = true
		}
	}
	var data map[string]json.RawMessage
	if len(resp.Data) == 0 || json.Unmarshal(resp.Data, &data) != nil {
		return resp
	}
	for k := range data {
		if !keep[k] {
			delete(data, k)
		}
	}
	out, err := json.Marshal(data)
	if err != nil {
		return resp
	}
	errs := gqlerror.List{}
	for _, e := range resp.Errors {
		if len(e.Path) > 0 {
			if name, ok := e.Path[0].(ast.PathName); ok && !keep[string(name)] {
				continue
			}
		}
		errs = append(errs, e)
	}
	if len(errs) == 0 {
		errs = nil
	}
	return &gqlgen.Response{Data: out, Errors: errs, Extensions: resp.Extensions}
}
