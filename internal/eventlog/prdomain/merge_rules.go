package prdomain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What the base branch's layers hold a merge for (cards 169 to 179 and 228,
// docs/domain-branch-protection.md#what-a-rule-does-to-a-merge,
// docs/rulesets.md#what-it-holds). Every other change of a branch is Violations'.

// errMergeUpdate is a merge into a branch that a ruleset lets nobody update. It
// is only ever one of LayersRefuse's violations.
var errMergeUpdate = errors.New("the base branch takes no updates")

// ErrMergeQueue is a merge by hand into a branch that has a merge queue. Where a
// ruleset is among what holds it, it is one of LayersRefuse's violations.
var ErrMergeQueue = errors.New("the base branch has a merge queue")

// Merging is a pull request as somebody's merge into its base finds it: all that the base's
// layers are asked of it.
type Merging struct {
	Repo   string
	Number int
	Base   string
	Method gitmodel.MergeMethod
	By     RuleActor
	// Auto is that GitHub makes the merge, as auto-merge. It gets its enabler past nothing but
	// the list of who may push: it waits for every requirement ("when all merge requirements
	// are met", GitHub's docs).
	Auto bool
	// Queued is that the pull request is in the base's merge queue already.
	Queued bool
	// Behind is that the head doesn't have the base's tip.
	Behind bool
	// Unresolved is that a review thread is.
	Unresolved bool
	// Signatures are what its commits are (SignaturesOf), if a layer asks.
	Signatures Signatures
	// Decisions are what its reviews are to each layer, and Checks what the head's reports are.
	Decisions map[RuleSource]Decision
	Checks    map[RuleSource]ChecksGate
}

// mergeGate is one block of a layer, asked about a merge: refusal is why it holds
// the merge, whoever makes it, nil where it doesn't.
type mergeGate struct {
	block   Block
	refusal error
}

// gates are a layer's blocks in the order it refuses a merge for them (believed, B7).
//
//   - The review rule names the first alone of a standing change request, fewer approvals than
//     it requires, or an approval missing from a code owner or since the last push, counted as
//     reviewDecision counts them (R80). An admin may get past it (WhoPasses; captured: one
//     squash-merged with no approval, enforce_admins false); the author doesn't (captured:
//     refused alike). believed: a standing change request refuses with the same answer as a
//     missing approval. Where the decision turns on something that isn't known, so does the merge.
//   - Signatures are asked of the head's own commits, whatever the method, though GitHub would
//     sign a squash of them. What turns on a signature the twin can't check, or rebases
//     commits which are all verified, is refused by name (B26).
//   - Only a merge commit is against a linear history. A squash and a rebase make none.
func (m Merging) gates(l Layer) []mergeGate {
	into := func(holds bool, why error) error {
		if !holds {
			return nil
		}
		return fmt.Errorf("%w: %w: #%d into %q", eventlog.ErrNotAllowed, why, m.Number, m.Base)
	}
	of := func(holds bool, why error) error {
		if !holds {
			return nil
		}
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, why, m.Number)
	}
	reviews := mergeGate{block: BlockReviews}
	if d := m.Decisions[l.Source]; d.Asked && d.Value != DecisionApproved {
		reviews = mergeGate{d.Unmet, fmt.Errorf("%w: %w", eventlog.ErrNotAllowed, d.refusal(m))}
	}
	var checks error
	if message, blocked := ChecksBlocked(m.Checks[l.Source]); blocked {
		checks = fmt.Errorf("%w: #%d: %w", eventlog.ErrNotAllowed, m.Number, &requiredCheckError{message: message})
	}
	return []mergeGate{
		{BlockMergeQueue, into(l.Rule.MergeQueue != nil, ErrMergeQueue)},
		{BlockLock, into(l.Rule.Lock, ErrBaseLocked)},
		{BlockUpdate, into(l.Ruleset != nil && l.Ruleset.Update, errMergeUpdate)},
		{BlockRestricted, m.restricted(l)},
		reviews,
		{BlockConversations, of(l.Rule.Conversations && m.Unresolved, ErrConversationsOpen)},
		{BlockChecks, checks},
		{BlockSignatures, m.signaturesRefusal(l)},
		{BlockBehind, of(l.strict() && m.Behind, ErrBehind)},
		{BlockLinearHistory, into(l.Rule.LinearHistory && m.Method == gitmodel.MergeCommit, ErrMergeCommitRefused)},
	}
}

// restricted refuses a merge into a branch whose rule says who may push: a merge pushes to the
// base. It says nothing of the pull request, so it moves no merge state (B6).
func (m Merging) restricted(l Layer) error {
	if l.Rule.Pushers == nil {
		return nil
	}
	return fmt.Errorf("%w: %w: #%d into %q", eventlog.ErrNotAllowed, ErrMergeRestricted, m.Number, m.Base)
}

func (m Merging) signaturesRefusal(l Layer) error {
	if !l.Rule.Signatures || !SignaturesHold(m.Signatures, m.Method) {
		return nil
	}
	switch m.Signatures {
	case SignaturesUnverifiable:
		return unverifiable()
	case SignaturesVerified:
		return UnmodelledRule("a rebase merge where signatures are required, as GitHub can't sign the commits it makes")
	case SignaturesUnsigned:
	}
	return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrUnsignedCommits, m.Number)
}

// held is what a block of a layer does to the merge by who makes it. refusal
// is what the block refuses it with, nil where it doesn't hold. The answer is
// that refusal, nil for one who gets past the layer, or
// ErrProtectionUnmodelled where that isn't known.
func (m Merging) held(l Layer, b Block, refusal error) error {
	if refusal == nil || m.Auto && b != BlockRestricted {
		return refusal
	}
	switch p := WhoPasses(m.By, l, b, true); p {
	case Skipped:
		return nil
	case AdminApp, EnforcedBypasser, HigherRole, RoleApp:
		return p.unknown(b)
	case Applies:
	}
	return refusal
}

// PushersRefuse refuses who isn't on the list of who may push to the base, if a layer has one.
func (m Merging) PushersRefuse(layers []Layer) error {
	for _, l := range layers {
		if err := m.held(l, BlockRestricted, m.restricted(l)); err != nil {
			return err
		}
	}
	return nil
}

// LayersRefuse refuses a merge that the base branch's layers hold. Protection alone names
// the first block in its order, which is that it is queued already where it is and the
// queue holds the merger. Where a ruleset is among what holds it, the refusal
// is ErrBranchProtected with every violation in the layers' order, protection's
// first (R10), as any other update's is (RulesetWords); and by name where one of
// them isn't known.
func (m Merging) LayersRefuse(layers []Layer) error {
	var held []heldLayer
	ruleset := false
	for _, l := range layers {
		var gates []mergeGate
		for _, g := range m.gates(l) {
			if err := m.held(l, g.block, g.refusal); err != nil {
				gates = append(gates, mergeGate{g.block, err})
			}
		}
		if len(gates) > 0 {
			held = append(held, heldLayer{l, gates})
			ruleset = ruleset || l.Ruleset != nil
		}
	}
	inQueue := fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrInMergeQueue, m.Number)
	if !ruleset {
		if len(held) == 0 {
			return nil
		}
		if first := held[0].gates[0]; !m.Queued || !errors.Is(first.refusal, ErrMergeQueue) {
			return first.refusal
		}
		return inQueue
	}
	out, err := mergeViolations(held, m.Method, func() (string, error) {
		// What a ruleset's refusal says of the checks that hold who merges, where one hasn't passed.
		return checksTogether(layers, m.Checks, func(l Layer) (bool, error) {
			err := m.held(l, BlockChecks, ErrChecksRequired)
			if errors.Is(err, ErrChecksRequired) {
				return true, nil
			}
			return false, err
		})
	})
	if err != nil {
		return err
	}
	if m.Queued && slices.ContainsFunc(out, func(v Violation) bool { return v.Block == BlockMergeQueue }) {
		return inQueue
	}
	return fmt.Errorf("%w: #%d into %q in %s: %w", eventlog.ErrNotAllowed, m.Number, m.Base, m.Repo, &protectedError{kind: BranchUpdate, violations: out})
}

// QueueRefuses refuses to add the pull request to its base's merge queue for all that the base's
// layers hold a merge for, whoever asks: nobody gets past a layer, exempt or not. The list of who
// may push alone is asked of who does (Q44). It may be behind, as its group won't be.
func (m Merging) QueueRefuses(layers []Layer) error {
	var held []heldLayer
	for _, l := range layers {
		gates := slices.DeleteFunc(m.gates(l), func(g mergeGate) bool {
			if g.block == BlockRestricted {
				return m.held(l, g.block, g.refusal) == nil
			}
			return g.refusal == nil || g.block == BlockBehind || g.block == BlockMergeQueue
		})
		if len(gates) > 0 {
			held = append(held, heldLayer{l, gates})
		}
	}
	if len(held) == 0 {
		return nil
	}
	violations, err := mergeViolations(held, m.Method, func() (string, error) {
		return checksTogether(layers, m.Checks, func(Layer) (bool, error) { return true, nil })
	})
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: #%d into the queue of %q in %s: %w", eventlog.ErrNotAllowed, m.Number, m.Base, m.Repo, &protectedError{kind: BranchUpdate, violations: violations})
}

// StillMet asks a queued pull request's own requirements once more as the queue comes to land it,
// of nobody in particular: every layer's, but for the head's checks and its being up to date,
// which its group stands for (Q53). A restriction of who may push keeps the queue out. known is
// false where the answer isn't.
func (m Merging) StillMet(layers []Layer) (met, known bool) {
	unknown := false
	for _, l := range layers {
		for _, g := range m.gates(l) {
			if g.refusal == nil || g.block == BlockMergeQueue || g.block == BlockChecks || g.block == BlockBehind {
				continue
			}
			if _, _, words := MergeRefusal(g.refusal, m.Method, 1); words {
				return false, true
			}
			unknown = true
		}
	}
	return !unknown, !unknown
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
