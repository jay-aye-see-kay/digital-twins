package prdomain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What the base branch's layers hold a merge for (cards 169 to 179 and 228,
// docs/domain-branch-protection.md#what-a-rule-does-to-a-merge,
// docs/rulesets.md#what-it-holds). Every other change of a branch is Violations'.

// errMergeUpdate is a merge into a branch that a ruleset lets nobody update. It
// is only ever one of mergeRules' violations.
var errMergeUpdate = errors.New("the base branch takes no updates")

// ErrMergeQueue is a merge by hand into a branch that has a merge queue. Where a
// ruleset is among what holds it, it is one of mergeRules' violations.
var ErrMergeQueue = errors.New("the base branch has a merge queue")

// mergeGate is one block of a layer, asked about a merge: refusal is why it holds
// the merge, whoever makes it, nil where it doesn't.
type mergeGate struct {
	block   Block
	refusal error
}

// mergeGates are a layer's blocks in the order it refuses a merge for them
// (believed, B7).
func (d *Domain) mergeGates(ev eventlog.Event, a access, pr *pull, l Layer, p PRMerged) []mergeGate {
	block, reviews := d.reviewRefusal(a.rs, pr, l, p.Repo)
	return []mergeGate{
		{BlockMergeQueue, queueRefusal(pr, l)},
		{BlockLock, lockRefusal(pr, l)},
		{BlockUpdate, updateRefusal(pr, l)},
		{BlockRestricted, restrictedRefusal(pr, l)},
		{block, reviews},
		{BlockConversations, a.rs.conversationsRefusal(pr, l)},
		{BlockChecks, d.checksRefusal(a.rs, pr, l, ev.At)},
		{BlockSignatures, d.signaturesRefusal(a.rs, pr, l, p.Method)},
		{BlockBehind, d.behindRefusal(a.rs, pr, l)},
		{BlockLinearHistory, linearRefusal(pr, l, p.Method)},
	}
}

// queueRefusal refuses any merge by hand into a branch the layer gives a merge queue
// (docs/merge-queue.md#what-the-rule-holds).
func queueRefusal(pr *pull, l Layer) error {
	if l.Rule.MergeQueue == nil {
		return nil
	}
	return fmt.Errorf("%w: %w: #%d into %q", eventlog.ErrNotAllowed, ErrMergeQueue, pr.number, pr.base)
}

// updateRefusal refuses any merge into a branch the layer lets nobody update.
func updateRefusal(pr *pull, l Layer) error {
	if l.Ruleset == nil || !l.Ruleset.Update {
		return nil
	}
	return fmt.Errorf("%w: %w: #%d into %q", eventlog.ErrNotAllowed, errMergeUpdate, pr.number, pr.base)
}

// reviewRefusal refuses a merge into a branch whose review rule isn't met: a
// standing change request, fewer approvals than it requires, or an approval
// missing from a code owner or since the last push, counted as reviewDecision
// counts them (decision). It names the first of those alone (R80). An admin may
// get past it (WhoPasses; captured: one squash-merged with no approval,
// enforce_admins false); the author doesn't (captured: refused alike). believed: a
// standing change request refuses with the same answer as a missing approval.
// Where the decision turns on something that isn't known, so does the merge.
func (d *Domain) reviewRefusal(rs *repoState, pr *pull, l Layer, repo string) (Block, error) {
	decision := d.decision(rs, pr, repo, []Layer{l})
	if !decision.Asked || decision.Value == DecisionApproved {
		return BlockReviews, nil
	}
	owner, _, _ := orgdomain.SplitRepo(rs.fullName)
	return decision.Unmet, fmt.Errorf("%w: %w", eventlog.ErrNotAllowed, decision.refusal(pr, owner))
}

// heldBy are the layer's blocks that hold the event's actor, each with the answer
// to them (held), which may be a refusal by name.
func (d *Domain) heldBy(ev eventlog.Event, a access, pr *pull, l Layer, p PRMerged) []mergeGate {
	var out []mergeGate
	for _, g := range d.mergeGates(ev, a, pr, l, p) {
		if err := d.held(ev, a, l, g.block, g.refusal); err != nil {
			out = append(out, mergeGate{g.block, err})
		}
	}
	return out
}

// mergeRules refuses a merge the base branch's layers hold. Protection alone names
// the first block in its order, which is that it is queued already where it is and the
// queue holds the merger. Where a ruleset is among what holds it, the refusal
// is ErrBranchProtected with every violation in the layers' order, protection's
// first (R10), as any other update's is (RulesetWords); and by name where one of
// them isn't known.
func (d *Domain) mergeRules(ev eventlog.Event, a access, pr *pull, layers []Layer, p PRMerged) error {
	var held []heldLayer
	ruleset := false
	for _, l := range layers {
		if gates := d.heldBy(ev, a, pr, l, p); len(gates) > 0 {
			held = append(held, heldLayer{l, gates})
			ruleset = ruleset || l.Ruleset != nil
		}
	}
	if !ruleset {
		if len(held) == 0 {
			return nil
		}
		if first := held[0].gates[0]; pr.queued == nil || !errors.Is(first.refusal, ErrMergeQueue) {
			return first.refusal
		}
		return inMergeQueue(pr)
	}
	out, err := mergeViolations(held, p.Method, func() (string, error) { return d.mergeChecksWords(ev, a, pr, layers) })
	if err != nil {
		return err
	}
	if pr.queued != nil && slices.ContainsFunc(out, func(v Violation) bool { return v.Block == BlockMergeQueue }) {
		return inMergeQueue(pr)
	}
	return fmt.Errorf("%w: #%d into %q in %s: %w", eventlog.ErrNotAllowed, pr.number, pr.base, a.rs.fullName, &protectedError{kind: BranchUpdate, violations: out})
}

func inMergeQueue(pr *pull) error {
	return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrInMergeQueue, pr.number)
}

// mergeChecksWords is what a ruleset's refusal of a merge says of the checks the
// layers that hold the event's actor require, where one hasn't passed.
func (d *Domain) mergeChecksWords(ev eventlog.Event, a access, pr *pull, layers []Layer) (string, error) {
	head, _, _ := d.span(a.rs, pr) // there is one: a check of it hasn't passed
	return checksTogether(layers, d.layerChecks(layers, a.rs.gateReports(head, ev.At)), func(l Layer) (bool, error) {
		err := d.held(ev, a, l, BlockChecks, ErrChecksRequired)
		if errors.Is(err, ErrChecksRequired) {
			return true, nil
		}
		return false, err
	})
}

// heldLayer is a layer and what of it holds a merge.
type heldLayer struct {
	Layer

	gates []mergeGate
}

// mergeViolations are what holds a merge by method, each block once, with its
// words: checks says those of the checks. The error is the refusal of the first
// that has none, being the twin's own.
func mergeViolations(held []heldLayer, method gitmodel.MergeMethod, checks func() (string, error)) ([]Violation, error) {
	var out []Violation
	approvals := 0 // the most that a layer whose number isn't met asks for
	for _, l := range held {
		for _, g := range l.gates {
			if g.block == BlockReviews {
				approvals = max(approvals, l.Rule.reviews().Approvals)
			}
			_, words, known := MergeRefusal(g.refusal, method, approvals)
			if !known {
				return nil, g.refusal
			}
			i := slices.IndexFunc(out, func(was Violation) bool { return was.Block == g.block })
			if i < 0 {
				out = append(out, Violation{Block: g.block, Words: words, From: []RuleSource{l.Source}})
				continue
			}
			out[i].From = append(out[i].From, l.Source)
			if g.block == BlockReviews {
				out[i].Words = words
			}
		}
	}
	if i := slices.IndexFunc(out, func(v Violation) bool { return v.Block == BlockChecks }); i >= 0 {
		var err error
		if out[i].Words, err = checks(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
