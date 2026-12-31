package twin

import (
	"context"
	"math"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// FaultRule is a rule in force and what it has done.
type FaultRule struct {
	faults.InForce
	faults.Hits
}

// FaultMatcher is what an origin needs of the twin for its fault rules.
type FaultMatcher interface {
	MatchFault(ctx context.Context, req faults.Request) *faults.InForce
}

var _ FaultMatcher = (*Twin)(nil)

// MatchFault counts a call against the fault rules in force and returns the
// rule that faults it, if any (faults.Count). Only call it inside Exclusive,
// once per request, the API's or a registry's, before the handler: the counts are in the order the twin
// serialises requests, which is what makes the same script give the same answers.
func (t *Twin) MatchFault(ctx context.Context, req faults.Request) *faults.InForce {
	return t.countFault(faults.Rules(t.state.Read(ctx)), req)
}

// QueryFaults is MatchFault for a GraphQL query. bySize, to be called once the
// query has run, counts it against the size rules by how many nodes its answer
// has, and returns the one that faults it, if any; it is nil if no such rule
// could match the query, so that nobody need count its nodes.
func (t *Twin) QueryFaults(ctx context.Context, req faults.Request) (fired *faults.InForce, bySize func(nodes int64) *faults.InForce) {
	rules := faults.Rules(t.state.Read(ctx))
	fired = t.countFault(rules, req)
	most := int64(math.MaxInt64)
	sized := req
	sized.Nodes = &most
	if !slices.ContainsFunc(rules, func(r faults.InForce) bool { return r.Matches(sized) }) {
		return fired, nil
	}
	return fired, func(nodes int64) *faults.InForce {
		sized.Nodes = &nodes
		return t.countFault(rules, sized)
	}
}

// FaultFired counts a call that a graphql_error rule faulted: its error is in
// the answer. Only call it inside Exclusive.
func (t *Twin) FaultFired(id int64) { t.useUp(func(tx statedb.Tx) { faults.Fire(tx, id) }) }

// useUp is UseUp for what can't fail but by a fault of the state's, which is a panic in a request
// as any query's that fails is.
func (t *Twin) useUp(fn func(tx statedb.Tx)) {
	if err := t.UseUp(func(tx statedb.Tx) error { fn(tx); return nil }); err != nil {
		panic(err)
	}
}

func (t *Twin) countFault(rules []faults.InForce, req faults.Request) (fired *faults.InForce) {
	t.useUp(func(tx statedb.Tx) {
		fired = faults.Count(tx, rules, func(r faults.InForce) bool { return r.Matches(req) })
	})
	return fired
}

// Faults lists the fault rules in force, oldest first, with what each has
// done. Only use it inside Exclusive.
func (t *Twin) Faults(ctx context.Context) []FaultRule {
	db := t.state.Read(ctx)
	rules := faults.Rules(db)
	out := make([]FaultRule, len(rules))
	for i, r := range rules {
		out[i] = FaultRule{InForce: r, Hits: faults.HitsOf(db, r.ID)}
	}
	return out
}
