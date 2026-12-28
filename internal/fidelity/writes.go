package fidelity

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// ErrWriteEffects means the table of what the twin's write operations cause
// disagrees with the operations the twin implements.
var ErrWriteEffects = errors.New("write effects")

// RefusingWrites are implemented writes that never append: they answer
// only refusals (GitHub's words where the docs settle them, NOT_IMPLEMENTED
// otherwise), so they have no row in the operations table (optable): there is
// no event of theirs for the lab to leave out. Each says why.
var RefusingWrites = map[string]string{ //nolint:gochecknoglobals // a constant table
	// Card 125: nothing reads a pull request's archive (no schema field).
	"Mutation.archivePullRequest":   "refuses below triage (documented); archiving isn't modelled",
	"Mutation.unarchivePullRequest": "refuses below triage (documented); no pull request is ever archived",
}

// ComputingWrites are implemented operations that aren't a GET and append
// nothing because there is nothing to append: they compute an answer. Their
// rows in the operations table say "none" for their events (optable.NoEvents),
// and the lab has no act of theirs to leave out. Each says why.
var ComputingWrites = map[string]string{ //nolint:gochecknoglobals // a constant table
	"repos/generate-release-notes": "the notes \"are not saved anywhere\" (docs/domain-releases.md#generated-notes)",
}

// RefusedWrites are the recorded writes that an implemented operation refuses
// by name for something in the request the twin doesn't model yet, by scenario
// and step, with why. Any other "not implemented" from an implemented write
// fails the replay (World.Implements), and so does a step here that the twin
// has come to answer, so the card that builds it takes the line out.
var RefusedWrites = map[string]map[int]string{} //nolint:gochecknoglobals // a constant table, empty while no step needs it

// sent is effects narrowed to the write operations a recording sends: a REST
// write by its operation, a GraphQL write by its mutations' root fields. A
// GraphQL write whose query doesn't parse keeps every mutation's line, as
// before the narrowing (card 092: an event type a mutation makes, like
// issue_locked, is also told by captures that lock with REST, which the twin
// may not implement). A registry's write is no operation of the table, so what it
// causes is beside it (protocolRequests).
func sent(rec *Recording, effects map[string][]eventlog.Type, m *scope.Matcher) map[string][]eventlog.Type {
	out := map[string][]eventlog.Type{}
	keep := func(op string) {
		if types, ok := effects[op]; ok {
			out[op] = types
		}
	}
	for _, st := range rec.Steps {
		if st.Kind != KindWrite {
			continue
		}
		if st.Origin != OriginAPI {
			if p, ok := protocolRequestOf(rec, st); ok && len(p.appends) > 0 {
				out[p.origin+"/"+p.id] = p.appends
			}
			continue
		}
		if !strings.HasPrefix(st.Request.Path, "/graphql") {
			if o, ok := m.Match(st.Request.Method, st.Request.Path); ok {
				keep(o.ID)
			}
			continue
		}
		fields, ok := mutationFields(st.Request.Body)
		if !ok {
			for op := range effects {
				if strings.HasPrefix(op, "Mutation.") {
					keep(op)
				}
			}
			continue
		}
		for _, f := range fields {
			keep("Mutation." + f)
		}
	}
	return out
}

// mutationFields is the root fields of a GraphQL request body's mutations.
func mutationFields(body any) ([]string, bool) {
	b, ok := body.(map[string]any)
	if !ok {
		return nil, false
	}
	q, ok := b["query"].(string)
	if !ok {
		return nil, false
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: q})
	if err != nil {
		return nil, false
	}
	var out []string
	for _, op := range doc.Operations {
		if op.Operation != ast.Mutation {
			continue
		}
		for _, sel := range op.SelectionSet {
			if f, ok := sel.(*ast.Field); ok {
				out = append(out, f.Name)
			}
		}
	}
	return out, true
}

// claimed uses explicit provenance for shared review submissions. Other event
// types retain their existing type-wide ownership until they need attribution.
func claimed(effects map[string][]eventlog.Type) func(eventlog.Type, string) bool {
	set := map[eventlog.Type]bool{}
	for _, types := range effects {
		for _, t := range types {
			set[t] = true
		}
	}
	return func(t eventlog.Type, source string) bool {
		if t == prdomain.TypeReviewSubmitted {
			return source != "" && slices.Contains(effects[source], t)
		}
		return set[t]
	}
}

// CheckWriteEffects fails if effects and the implemented write operations
// (the table's non-GET operations and the Mutation lines of fields.txt)
// aren't the same set, or an operation lists no event.
func CheckWriteEffects(root string, effects map[string][]eventlog.Type) error {
	sf, err := loadScope(root)
	if err != nil {
		return err
	}
	implemented := map[string]bool{}
	for _, o := range sf.ops {
		if o.Method != http.MethodGet && sf.opsDone[o.ID] {
			implemented[o.ID] = true
		}
	}
	for coord := range sf.fieldsDone {
		if strings.HasPrefix(coord, "Mutation.") {
			implemented[coord] = true
		}
	}
	var errs []error
	for op := range implemented {
		if _, ok := RefusingWrites[op]; ok {
			if len(effects[op]) != 0 {
				errs = append(errs, fmt.Errorf("%w: %s lists events but is a refusing write", ErrWriteEffects, op))
			}
			continue
		}
		if _, ok := ComputingWrites[op]; ok {
			if len(effects[op]) != 0 {
				errs = append(errs, fmt.Errorf("%w: %s lists events but only computes its answer", ErrWriteEffects, op))
			}
			continue
		}
		if len(effects[op]) == 0 {
			errs = append(errs, fmt.Errorf("%w: %s is implemented but lists no event it appends, so the lab would tell it as well (doubling it)", ErrWriteEffects, op))
		}
	}
	for op, types := range effects {
		if !implemented[op] {
			errs = append(errs, fmt.Errorf("%w: %s lists events but isn't an implemented write operation, so the lab would leave out acts nothing replaces", ErrWriteEffects, op))
		}
		if len(types) == 0 {
			errs = append(errs, fmt.Errorf("%w: %s lists no event", ErrWriteEffects, op))
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}
