package twin

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
)

// FaultRule is a rule in force and what it has done.
type FaultRule struct {
	faultproj.Rule
	faultproj.Hits
}

// FaultMatcher is what an origin needs of the twin for its fault rules.
type FaultMatcher interface {
	MatchFault(ctx context.Context, req faultdomain.Request) (*faultproj.Rule, error)
}

var _ FaultMatcher = (*Twin)(nil)

// MatchFault counts a call against the fault rules in force and returns the
// rule that faults it, if any (faultproj.Counts). Only call it inside Exclusive,
// once per request, the API's or a registry's, before the handler: the counts are in the order the twin
// serialises requests, which is what makes a run replay exactly.
func (t *Twin) MatchFault(ctx context.Context, req faultdomain.Request) (*faultproj.Rule, error) {
	rules, err := t.faults.Rules(ctx)
	if err != nil {
		return nil, fmt.Errorf("match faults: %w", err)
	}
	return t.countFault(rules, req), nil
}

// QueryFaults is MatchFault for a GraphQL query. bySize, to be called once the
// query has run, counts it against the size rules by how many nodes its answer
// has, and returns the one that faults it, if any; it is nil if no such rule
// could match the query, so that nobody need count its nodes.
func (t *Twin) QueryFaults(ctx context.Context, req faultdomain.Request) (fired *faultproj.Rule, bySize func(nodes int64) *faultproj.Rule, err error) {
	rules, err := t.faults.Rules(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("match faults: %w", err)
	}
	fired = t.countFault(rules, req)
	most := int64(math.MaxInt64)
	sized := req
	sized.Nodes = &most
	if !slices.ContainsFunc(rules, func(r faultproj.Rule) bool { return r.Matches(sized) }) {
		return fired, nil, nil
	}
	return fired, func(nodes int64) *faultproj.Rule {
		sized.Nodes = &nodes
		return t.countFault(rules, sized)
	}, nil
}

// FaultFired counts a call that a graphql_error rule faulted: its error is in
// the answer. Only call it inside Exclusive.
func (t *Twin) FaultFired(id int64) {
	h := t.hits[id]
	h.Fired++
	t.hits[id] = h
}

func (t *Twin) countFault(rules []faultproj.Rule, req faultdomain.Request) *faultproj.Rule {
	return t.hits.Count(rules, func(r faultproj.Rule) bool {
		if !r.Matches(req) {
			return false
		}
		if tr := t.held.Trace(); tr != nil {
			// A matched rule's count is the twin's, not the log's.
			tr.Incomplete(fmt.Sprintf("fault rule %d matched the request", r.ID))
		}
		return true
	})
}

// Faults lists the fault rules in force, oldest first, with what each has
// done. Scheduled rules aren't listed until the clock reaches them (they are
// in Status's pending count and in Save).
func (t *Twin) Faults(ctx context.Context) ([]FaultRule, error) {
	t.held.Lock()
	defer t.held.Unlock()
	if err := t.healthy(); err != nil {
		return nil, err
	}
	rules, err := t.faults.Rules(ctx)
	if err != nil {
		return nil, fmt.Errorf("list faults: %w", err)
	}
	out := make([]FaultRule, 0, len(rules))
	for _, r := range rules {
		hits := t.hits[r.ID]
		if r.Webhook != nil && t.outbox != nil {
			hits = t.outbox.FaultHits(r.ID)
		}
		out = append(out, FaultRule{Rule: r, Hits: hits})
	}
	return out, nil
}
