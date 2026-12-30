package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What a branch's layers do to a change of the branch that no pull request's
// merge makes (card 173, docs/domain-branch-protection.md#what-a-rule-does-to-a-branch).
// Violations is the one function that says so: the domain asks it for every
// event that moves, makes or deletes a branch, and an API to say beforehand
// what the domain would. The words are the same for every caller, and each
// API wraps them its own way.

// ErrBranchProtected means a branch's layers refuse a change to it. It is
// wrapped with eventlog.ErrNotAllowed and carries the violations
// (ProtectionWords).
var ErrBranchProtected = errors.New("the branch is protected")

// ChangeKind is what is asked of a branch.
type ChangeKind string

// The kinds of change.
const (
	BranchUpdate   ChangeKind = "update"
	BranchCreation ChangeKind = "creation"
	BranchDeletion ChangeKind = "deletion"
)

// BranchChange is a change asked of a branch, or of a tag (TagChange). A creation has the checks, the
// commits and the signatures, an update all of it and a deletion none.
type BranchChange struct {
	Kind ChangeKind
	// Commits are what the update brings in: those the new tip reaches and
	// the old one doesn't, oldest first. A creation's are Starts'.
	Commits []string
	// FastForward says the new tip has the old one in its history.
	FastForward bool
	// MaybeForced says that whether it is a fast-forward isn't known, with
	// FastForward false: an annotated tag moved forward (R153).
	MaybeForced bool
	// Checks is each layer's required checks on the new tip, or, for a creation,
	// on the commit the branch is made at.
	Checks map[RuleSource]ChecksGate
	// Pulls are the open pull requests into the branch, by their head.
	Pulls map[string]int
	// MergeCommit says one of the commits is a merge, and Signatures what they
	// are to a rule that asks for verified ones (Brings, Starts).
	MergeCommit bool
	Signatures  Signatures
}

// Brings is the change moving a branch from one commit of the store to
// another.
func (c BranchChange) Brings(store *gitmodel.Store, from, to string) BranchChange {
	c.Commits, c.FastForward = store.Between(from, to), store.IsAncestor(from, to)
	c.MergeCommit = slices.ContainsFunc(c.Commits, func(sha string) bool {
		commit, ok := store.Commit(sha)
		return ok && len(commit.Parents) > 1
	})
	c.Signatures = SignaturesOf(store, c.Commits)
	return c
}

// Starts is the change making a branch or a tag at a commit of the store, beside branches
// with these tips. Its commits are those none of them reaches, all that a ruleset
// asks the signatures of: "we check only the commits that aren't accessible from
// other branches" (docs/rulesets.md#what-it-holds).
func (c BranchChange) Starts(store *gitmodel.Store, at string, others []string) BranchChange {
	c.Commits = slices.DeleteFunc(store.Between("", at), func(sha string) bool {
		return slices.ContainsFunc(others, func(tip string) bool { return store.IsAncestor(sha, tip) })
	})
	c.Signatures = SignaturesOf(store, c.Commits)
	return c
}

// Violation is one thing a branch's layers refuse a change for, in GitHub's
// words.
type Violation struct {
	Block Block
	Words string
	// From are the layers that do, in their order.
	From []RuleSource
}

// GitHub's words for each violation; a required check's are ChecksBlocked's, or
// rulesetChecks', and those a merge is refused with too are in signatures.go.
// Captured: git-rest 255, 257 and 258. The last two are a ruleset's, from third
// parties' reports (docs/rulesets.md#the-words).
const (
	msgPullRequired = "Changes must be made through a pull request."
	msgNoForcePush  = "Cannot force-push to this branch"
	msgNoDeletion   = "Cannot delete this branch"
	msgNoUpdate     = "Cannot update this protected ref."
	msgNoCreation   = "Cannot create ref due to creations being restricted."
	// msgMergeQueue is a merge's words, from third parties; a push's are inferred
	// (docs/merge-queue.md#what-the-rule-holds).
	msgMergeQueue = "Changes must be made through the merge queue"
)

// Violations are what a branch's layers refuse the actor's change of it for,
// none where it is allowed, or ErrProtectionUnmodelled where GitHub's answer for
// one of them isn't known: what the others say would be part of the answer.
//
// They are in the layers' order, and in each layer's as GitHub names them. One
// block that several name is one violation, in the first's words, from each (R3);
// with a ruleset among them all, the checks are counted together (checksTogether).
func Violations(a RuleActor, layers []Layer, c BranchChange) ([]Violation, error) {
	var out []Violation
	for _, l := range layers {
		vs, err := c.refusedBy(a, l)
		if err != nil {
			return nil, err
		}
		out = withViolations(out, vs)
	}
	if !fromRuleset(out) {
		return out, nil
	}
	return out, c.countChecks(out, layers, func(l Layer) (bool, error) { return c.checksHold(a, l) })
}

// withViolations adds a layer's violations to those of the layers before it.
func withViolations(out, vs []Violation) []Violation {
	for _, v := range vs {
		if i := slices.IndexFunc(out, func(was Violation) bool { return was.Block == v.Block }); i >= 0 {
			out[i].From = append(out[i].From, v.From...)
			continue
		}
		out = append(out, v)
	}
	return out
}

// countChecks words the violation about checks, if there is one, for all the
// layers whose checks count (checksTogether).
func (c BranchChange) countChecks(vs []Violation, layers []Layer, counts func(Layer) (bool, error)) error {
	i := slices.IndexFunc(vs, func(v Violation) bool { return v.Block == BlockChecks })
	if i < 0 {
		return nil
	}
	var err error
	vs[i].Words, err = checksTogether(layers, c.Checks, counts)
	return err
}

// Bypassed are what an actor's change of a branch goes against in the rulesets
// that let them past, which someone who pushes is told of once it is made. One
// protection lets past isn't there: what GitHub says of it isn't known (R11). Nor is
// one they are exempt from, whose rules aren't run; where that isn't known, nothing
// is, and the error is ErrExemptUnknown.
// Beside them the error is ErrProtectionUnmodelled where whether the change also goes
// against another rule isn't known (doubt), so whether it is told of that isn't
// either (R131).
func Bypassed(a RuleActor, layers []Layer, c BranchChange) ([]Violation, error) {
	past := func(l Layer) (bool, error) {
		return l.Ruleset != nil && WhoPasses(a, l, BlockUpdate, false) == Skipped, nil
	}
	layers, _, _ = Evaluated(a, layers)
	var out []Violation
	for _, l := range layers {
		if on, _ := past(l); !on {
			continue
		}
		vs := c.against(l)
		if _, doubt := l.exempts(a); doubt != nil && len(vs) > 0 {
			return nil, doubt
		}
		out = withViolations(out, vs)
	}
	if err := c.countChecks(out, layers, past); err != nil {
		return nil, err
	}
	var unknown error
	out = slices.DeleteFunc(out, func(v Violation) bool {
		err := c.doubt(v.Block)
		if unknown == nil {
			unknown = err
		}
		return err != nil
	})
	return out, unknown
}

// doubt refuses by name a block that the change goes against as far as is known,
// where GitHub's answer turns on what the twin can't tell.
func (c BranchChange) doubt(b Block) error {
	switch {
	case b == BlockSignatures && c.Signatures == SignaturesUnverifiable:
		return unverifiable()
	case b == BlockForcePush && c.MaybeForced:
		return unmodelledRule("an annotated tag moved forward where force pushes are forbidden (R153)")
	}
	return nil
}

// checksHold says whether the layer's required checks, met or not, are asked of
// the actor's change.
func (c BranchChange) checksHold(a RuleActor, l Layer) (bool, error) {
	if c.Kind == BranchCreation && (l.Ruleset == nil || l.Ruleset.ChecksNotOnCreate) {
		return false, nil
	}
	if l.Ruleset == nil && l.Rule.Reviews != nil && WhoPasses(a, l, BlockReviews, false) == Applies {
		return false, nil // they need a pull request (refusedBy)
	}
	p := WhoPasses(a, l, BlockChecks, false)
	return p == Applies, p.unknown(BlockChecks)
}

// refusedBy is Violations for one layer. Protection names its required checks
// only to someone it doesn't send to a pull request, where they would be asked
// again; a ruleset names both.
func (c BranchChange) refusedBy(a RuleActor, l Layer) ([]Violation, error) {
	var out []Violation
	needsPull := false
	for _, v := range c.against(l) {
		if v.Block == BlockChecks && needsPull {
			continue
		}
		p := WhoPasses(a, l, v.Block, false)
		if err := p.unknown(v.Block); err != nil {
			return nil, err
		}
		if p != Applies {
			continue
		}
		if v.Block == BlockReviews {
			needsPull = l.Ruleset == nil
			if err := c.landsPull(); err != nil {
				return nil, err
			}
		}
		if v.Block == BlockMergeQueue && c.Kind == BranchCreation && l.Ruleset == nil {
			return nil, unmodelledRule("making a branch whose own rule has a merge queue (Q110)")
		}
		if err := c.doubt(v.Block); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// against is what the change goes against in the layer, whoever makes it, in
// GitHub's order, which has a force push last for protection and near the front
// for a ruleset. A lock holds a deletion that the rule allows, too; a
// restriction of who may push doesn't, since anyone with write may delete then
// ("About protected branches"). Of protection, only block_creations is known to go
// against a creation, and only with a restriction: its signatures don't, where a
// ruleset's do, and its merge queue may (Q110, refusedBy).
func (c BranchChange) against(l Layer) []Violation {
	var (
		out []Violation
		r   = l.Rule
		x   RulesetExtras
	)
	ruleset := l.Ruleset != nil
	if ruleset {
		x = *l.Ruleset
	}
	add := func(on bool, b Block, words string) {
		if on {
			out = append(out, Violation{Block: b, Words: words, From: []RuleSource{l.Source}})
		}
	}
	words, blocked := ChecksBlocked(c.Checks[l.Source])
	if c.Kind != BranchDeletion {
		add(r.MergeQueue != nil, BlockMergeQueue, msgMergeQueue)
	}
	if c.Kind == BranchCreation {
		add(x.Creation, BlockCreation, msgNoCreation)
		add(r.Kept().BlockCreations, BlockRestricted, MsgRestricted)
		add(ruleset && blocked && !x.ChecksNotOnCreate, BlockChecks, words)
		add(ruleset && r.Signatures && c.Signatures != SignaturesVerified, BlockSignatures, MsgUnsigned)
		return out
	}
	add(r.Lock, BlockLock, MsgLocked)
	if c.Kind == BranchDeletion {
		add(!r.Deletions, BlockDeletion, msgNoDeletion)
		return out
	}
	forced := !c.FastForward && !r.ForcePushes
	add(x.Update, BlockUpdate, msgNoUpdate)
	add(ruleset && forced, BlockForcePush, msgNoForcePush)
	add(r.Pushers != nil, BlockRestricted, MsgRestricted)
	add(r.Reviews != nil, BlockReviews, msgPullRequired)
	add(blocked, BlockChecks, words)
	add(r.LinearHistory && c.MergeCommit, BlockLinearHistory, MsgNoMergeCommits)
	add(r.Signatures && c.Signatures != SignaturesVerified, BlockSignatures, MsgUnsigned)
	add(!ruleset && forced, BlockForcePush, msgNoForcePush)
	return out
}

// landsPull refuses by name an update that brings in an open pull request's
// head: GitHub takes it when the pull request meets the rule (B14).
func (c BranchChange) landsPull() error {
	for _, sha := range c.Commits {
		if n, ok := c.Pulls[sha]; ok {
			return unmodelledRule("an update that brings in the head of open pull request #%d", n)
		}
	}
	return nil
}

// NewCommit is the update that puts a commit GitHub makes now on a branch under
// the layers: nothing has reported on it yet, it has one parent, and GitHub signs
// it.
func NewCommit(layers []Layer) BranchChange {
	checks := map[RuleSource]ChecksGate{}
	for _, l := range layers {
		var required []GateRequirement
		if l.Rule.Checks != nil {
			for _, c := range l.Rule.Checks.Required {
				q := GateRequirement{Context: c.Context}
				if c.AppID != nil {
					q.App = strconv.FormatInt(*c.AppID, 10) // nothing has reported, so any name for it does
				}
				required = append(required, q)
			}
		}
		checks[l.Source] = Gate(required, nil)
	}
	return BranchChange{Kind: BranchUpdate, FastForward: true, Checks: checks}
}

// protectedError is a change refused, with every violation: the answer an API
// gives is made of them, and a later read could find others.
type protectedError struct {
	kind       ChangeKind
	violations []Violation
}

// Error is GitHub's message for the violations together: joined by a space
// (captured: git-rest 257).
func (e *protectedError) Error() string {
	words := make([]string, len(e.violations))
	for i, v := range e.violations {
		words[i] = v.Words
	}
	return strings.Join(words, " ")
}

func (*protectedError) Unwrap() error { return ErrBranchProtected }

// ProtectionWords is GitHub's message for a change refused with
// ErrBranchProtected, before what an API puts around it.
func ProtectionWords(err error) string {
	if e, ok := errors.AsType[*protectedError](err); ok {
		return e.Error()
	}
	return ErrBranchProtected.Error()
}

// RulesetRefused says whether a ruleset is among what refused a change with
// ErrBranchProtected. The answer then has a ruleset's shape at every door, with
// every violation, protection's too (R10).
func RulesetRefused(err error) bool {
	return fromRuleset(ProtectionViolations(err))
}

func fromRuleset(violations []Violation) bool {
	return slices.ContainsFunc(violations, func(v Violation) bool {
		return slices.ContainsFunc(v.From, func(s RuleSource) bool { return s.Kind == SourceRuleset })
	})
}

// RulesetWords is GitHub's message for such a change, over both APIs: a header,
// then each violation after a blank line. What parts several isn't known (R3).
func RulesetWords(err error) string {
	violations := ProtectionViolations(err)
	words := append(make([]string, 0, 1+len(violations)), "Repository rule violations found")
	for _, v := range violations {
		words = append(words, v.Words)
	}
	return strings.Join(words, "\n\n")
}

// ProtectionViolations are the violations of a change refused with
// ErrBranchProtected, for an API that answers with one at a time.
func ProtectionViolations(err error) []Violation {
	if e, ok := errors.AsType[*protectedError](err); ok {
		return e.violations
	}
	return nil
}

// CreationRefused says whether a change refused with ErrBranchProtected was the
// making of a branch: what an API answers to that isn't documented, though the
// words of a push are (B15).
func CreationRefused(err error) bool {
	e, ok := errors.AsType[*protectedError](err)
	return ok && e.kind == BranchCreation
}

// refuseChange refuses the event's change of a branch, or of a tag, if its layers
// do.
func (d *Domain) refuseChange(ev eventlog.Event, a access, ref string, layers []Layer, c BranchChange) error {
	return RefuseChange(d.ruleActor(ev, a), layers, c, ref, a.rs.fullName)
}

// RefuseChange refuses somebody's change of a branch, or of a tag, of a repository if its layers
// do.
func RefuseChange(by RuleActor, layers []Layer, c BranchChange, ref, repo string) error {
	vs, err := Violations(by, layers, c)
	if err != nil || len(vs) == 0 {
		return err
	}
	return fmt.Errorf("%w: %s of %q in %s: %w", eventlog.ErrNotAllowed, c.Kind, ref, repo, &protectedError{kind: c.Kind, violations: vs})
}

// checkUpdate refuses a move of a branch to a commit its layers don't let the
// event's actor make. store has the commit, or planned does: those the event
// would make. A branch that isn't there yet is created.
func (d *Domain) checkUpdate(ev eventlog.Event, a access, store *gitmodel.Store, branch, tip string, planned ...*gitmodel.Commit) error {
	if err := d.queueHolds(a, branch); err != nil {
		return err
	}
	layers := SyncedLayers(ev.Payload, d.layers(a.rs, branch))
	if len(layers) == 0 {
		return nil
	}
	old, ok := store.Tip(branch)
	if !ok {
		return d.checkCreation(ev, a, store, branch, tip, planned...)
	}
	store = WithPlanned(store, planned)
	c := BranchChange{
		Kind: BranchUpdate, Checks: d.layerChecks(layers, a.rs.gateReports(tip, ev.At)), Pulls: map[string]int{},
	}.Brings(store, old.SHA, tip)
	for n, pr := range a.rs.prs {
		if head, _, ok := d.span(a.rs, pr); ok && pr.state == Open && pr.base == branch {
			if other, taken := c.Pulls[head]; !taken || n < other {
				c.Pulls[head] = n
			}
		}
	}
	return d.refuseChange(ev, a, branch, layers, c)
}

// checkCreation refuses the making of a branch at a commit that a layer of its
// name keeps the event's actor from making, by whatever event makes it: a push, a
// ref, a revert's branch or a branch renamed to it. store and planned are
// checkUpdate's. A commit the event itself makes has no reports.
func (d *Domain) checkCreation(ev eventlog.Event, a access, store *gitmodel.Store, branch, tip string, planned ...*gitmodel.Commit) error {
	if err := QueueBranchRefused(branch); err != nil {
		return err
	}
	layers := d.layers(a.rs, branch)
	c := BranchChange{Kind: BranchCreation, Checks: d.layerChecks(layers, a.rs.gateReports(tip, ev.At))}
	if AsksOf(layers).Signatures {
		c = c.Starts(WithPlanned(store, planned), tip, a.rs.tipsBefore(ev, store))
	}
	return d.refuseChange(ev, a, branch, layers, c)
}

// WithPlanned is the store, or a clone of it with the commits an event would make.
func WithPlanned(store *gitmodel.Store, planned []*gitmodel.Commit) *gitmodel.Store {
	if len(planned) == 0 {
		return store
	}
	store = store.Clone()
	for _, c := range planned {
		store.Add(c)
	}
	return store
}

// checkDeletion refuses the deletion of a branch whose layers don't allow it.
func (d *Domain) checkDeletion(ev eventlog.Event, a access, branch string) error {
	if err := d.queueHoldsDeletion(a, branch, "deleting"); err != nil {
		return err
	}
	return d.refuseChange(ev, a, branch, d.layers(a.rs, branch), BranchChange{Kind: BranchDeletion})
}
