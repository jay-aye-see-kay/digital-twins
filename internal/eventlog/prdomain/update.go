package prdomain

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What a branch's rule does to a change of the branch that no pull request's
// merge makes (card 173, docs/domain-branch-protection.md#what-a-rule-does-to-a-branch).
// Violations is the one function that says so: the domain asks it for every
// event that moves, makes or deletes a branch, and an API to say beforehand
// what the domain would. The words are the same for every caller, and each
// API wraps them its own way.

// ErrBranchProtected means a branch's rule refuses a change to it. It is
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

// BranchChange is a change asked of a branch. An update alone has the rest.
type BranchChange struct {
	Kind ChangeKind
	// Commits are what the update brings in: those the new tip reaches and
	// the old one doesn't, oldest first.
	Commits []string
	// FastForward says the new tip has the old one in its history.
	FastForward bool
	// Checks is the rule's required checks on the new tip.
	Checks ChecksGate
	// Pulls are the open pull requests into the branch, by their head.
	Pulls map[string]int
}

// Violation is one thing a rule refuses a change for, in GitHub's words.
type Violation struct {
	Block Block
	Words string
}

// GitHub's words for each violation; a required check's are ChecksBlocked's.
// Captured: git-rest 255, 257 and 258.
const (
	msgPullRequired = "Changes must be made through a pull request."
	msgNoForcePush  = "Cannot force-push to this branch"
	msgNoDeletion   = "Cannot delete this branch"
)

// Violations are what a rule refuses the actor's change of a branch for, in
// the order GitHub names them, none where it is allowed, or
// ErrProtectionUnmodelled where GitHub's answer isn't known.
//
// Required checks are named only to someone the rule doesn't send to a pull
// request, where they would be asked again. Nothing refuses a creation yet
// (block_creations is card 175's).
func Violations(a RuleActor, r ProtectionRule, c BranchChange) ([]Violation, error) {
	var out []Violation
	// hold adds a block that holds, unless the actor gets past it.
	hold := func(b Block, words string) error {
		p := WhoPasses(a, r, b)
		if err := p.unknown(b); err != nil {
			return err
		}
		if p == Applies {
			out = append(out, Violation{Block: b, Words: words})
		}
		return nil
	}
	switch c.Kind {
	case BranchCreation:
		return nil, nil
	case BranchDeletion:
		if r.Deletions {
			return nil, nil
		}
		err := hold(BlockDeletion, msgNoDeletion)
		return out, err
	case BranchUpdate:
	}
	if r.Reviews != nil {
		if err := hold(BlockReviews, msgPullRequired); err != nil {
			return nil, err
		}
	}
	if len(out) > 0 {
		for _, sha := range c.Commits {
			if n, ok := c.Pulls[sha]; ok {
				// GitHub takes it when the pull request meets the rule (B14).
				return nil, unmodelledRule("an update that brings in the head of open pull request #%d", n)
			}
		}
	} else if words, blocked := ChecksBlocked(c.Checks); blocked {
		if err := hold(BlockChecks, words); err != nil {
			return nil, err
		}
	}
	if !c.FastForward && !r.ForcePushes {
		if err := hold(BlockForcePush, msgNoForcePush); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// NewCommit is the update that puts a commit made now on a branch under the
// rule: nothing has reported on it yet.
func NewCommit(r ProtectionRule) BranchChange {
	var required []GateRequirement
	if r.Checks != nil {
		for _, c := range r.Checks.Required {
			required = append(required, GateRequirement{Context: c.Context})
		}
	}
	return BranchChange{Kind: BranchUpdate, FastForward: true, Checks: Gate(required, nil)}
}

// protectedError is a change refused, with every violation: the answer an API
// gives is made of them, and a later read could find others.
type protectedError struct{ violations []Violation }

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

// refuseChange refuses the event's change of a branch if the branch's rule
// does.
func (d *Domain) refuseChange(ev eventlog.Event, a access, branch string, r *protection, c BranchChange) error {
	vs, err := Violations(d.ruleActor(ev, a), d.ruleInfo(r).Rule, c)
	if err != nil || len(vs) == 0 {
		return err
	}
	return fmt.Errorf("%w: %s of %q in %s: %w", eventlog.ErrNotAllowed, c.Kind, branch, a.rs.fullName, &protectedError{violations: vs})
}

// checkUpdate refuses a move of a branch to a commit its rule doesn't let the
// event's actor make. store has the commit, or planned does: those the event
// would make. A branch that isn't there yet is created.
func (d *Domain) checkUpdate(ev eventlog.Event, a access, store *gitmodel.Store, branch, tip string, planned ...*gitmodel.Commit) error {
	r := a.rs.effectiveRule(branch)
	if r == nil {
		return nil
	}
	old, ok := store.Tip(branch)
	if !ok {
		return d.refuseChange(ev, a, branch, r, BranchChange{Kind: BranchCreation})
	}
	if len(planned) > 0 {
		store = store.Clone()
		for _, c := range planned {
			store.Add(c)
		}
	}
	c := BranchChange{
		Kind: BranchUpdate, Commits: store.Between(old.SHA, tip), FastForward: store.IsAncestor(old.SHA, tip),
		Checks: Gate(d.gateRequirements(a.rs, branch), a.rs.gateReports(tip, ev.At)), Pulls: map[string]int{},
	}
	for n, pr := range a.rs.prs {
		if head, _, ok := d.span(a.rs, pr); ok && pr.state == Open && pr.base == branch {
			if other, taken := c.Pulls[head]; !taken || n < other {
				c.Pulls[head] = n
			}
		}
	}
	return d.refuseChange(ev, a, branch, r, c)
}

// checkDeletion refuses the deletion of a branch whose rule doesn't allow it.
func (d *Domain) checkDeletion(ev eventlog.Event, a access, branch string) error {
	r := a.rs.effectiveRule(branch)
	if r == nil {
		return nil
	}
	return d.refuseChange(ev, a, branch, r, BranchChange{Kind: BranchDeletion})
}
