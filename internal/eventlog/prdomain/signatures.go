package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// The lock, signatures and linear history blocks at a merge (card 174,
// docs/domain-branch-protection.md#what-a-rule-does-to-a-merge). At any other
// update of a branch they are Violations'. All of it is believed: no capture
// has such a rule.

var (
	// ErrBaseLocked means the base branch's rule locks it.
	ErrBaseLocked = errors.New("the base branch is locked")
	// ErrUnsignedCommits means the base branch's rule asks for verified
	// signatures and the merge would bring in a commit without one.
	ErrUnsignedCommits = errors.New("a commit is not signed")
	// ErrMergeCommitRefused means the base branch's rule asks for a linear
	// history and the merge would make a merge commit.
	ErrMergeCommitRefused = errors.New("the base branch takes no merge commits")
)

// GitHub's words for the three, at a merge, a push and an API write alike. The
// first is from a third party's tests of pushes; the other two are guesses
// (B1).
const (
	MsgLocked         = "Cannot change this locked branch"
	MsgUnsigned       = "Commits must have verified signatures."
	MsgNoMergeCommits = "This branch must not contain merge commits."
)

// Signatures is what a set of commits is to a rule that asks for verified
// signatures.
type Signatures string

// The answers.
const (
	// SignaturesVerified is commits GitHub made and signed, or no commits.
	SignaturesVerified Signatures = ""
	// SignaturesUnsigned is at least one commit without a signature.
	SignaturesUnsigned Signatures = "unsigned"
	// SignaturesUnverifiable is none of those, and at least one commit the
	// twin can't answer for: it holds no keys to check a signature with.
	SignaturesUnverifiable Signatures = "unverifiable"
)

// SignaturesOf is what the commits are. A commit the twin made as GitHub's
// (committed by GitHubIdentity: a merge, a squash, createCommitOnBranch, the
// web's) is verified, since GitHub signs those (captured for the first commit,
// merges and squashes: git-rest 660, merge-ok 055), though the twin serves them
// unsigned, having no key. One that came as bytes and says GitHub committed it
// is not the twin's to vouch for.
func SignaturesOf(store *gitmodel.Store, shas []string) Signatures {
	out := SignaturesVerified
	for _, sha := range shas {
		c, ok := store.Commit(sha)
		if !ok {
			continue
		}
		switch github := c.Committer.Identity == GitHubIdentity(); {
		case c.HasSignature(), github && c.FromObject():
			out = SignaturesUnverifiable
		case !github:
			return SignaturesUnsigned
		}
	}
	return out
}

// SignaturesHold says whether a rule that asks for verified signatures holds a
// merge by the method of commits like these, or may: a rebase makes commits
// GitHub doesn't sign ("About commit signature verification").
func SignaturesHold(s Signatures, method gitmodel.MergeMethod) bool {
	return s != SignaturesVerified || method == gitmodel.Rebase
}

// unverifiable refuses by name what turns on a signature.
func unverifiable() error {
	return unmodelledRule("a signed commit where signatures are required, as the twin can't verify it")
}

// lockGate refuses a merge into a locked branch, unless the merger gets past
// the lock (held).
func (d *Domain) lockGate(ev eventlog.Event, a access, pr *pull, layers []Layer) error {
	return d.heldIf(ev, a, layers, BlockLock, func(asks Asks) bool { return asks.Lock }, fmt.Errorf("%w: %w: #%d into %q", eventlog.ErrNotAllowed, ErrBaseLocked, pr.number, pr.base))
}

// pullSignatures is what the pull request's commits are to its base's layers,
// verified where that asks for no signatures.
func (d *Domain) pullSignatures(rs *repoState, pr *pull, layers []Layer) Signatures {
	head, mergeBase, ok := d.span(rs, pr)
	if !AsksOf(layers).Signatures || !ok {
		return SignaturesVerified
	}
	g := d.git(rs)
	return SignaturesOf(g, g.Between(mergeBase, head))
}

// signaturesGate refuses a merge that would bring in an unsigned commit where
// the base's rule asks for signatures, whatever the method: GitHub checks the
// head's own commits, though it would sign a squash of them. One that turns on
// a signature the twin can't check, or that rebases commits which are all
// verified, is refused by name (B26).
func (d *Domain) signaturesGate(ev eventlog.Event, a access, pr *pull, layers []Layer, method gitmodel.MergeMethod) error {
	if !AsksOf(layers).Signatures {
		return nil
	}
	s := d.pullSignatures(a.rs, pr, layers)
	if !SignaturesHold(s, method) {
		return nil
	}
	var refusal error
	switch s {
	case SignaturesUnsigned:
		refusal = fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrUnsignedCommits, pr.number)
	case SignaturesUnverifiable:
		refusal = unverifiable()
	case SignaturesVerified:
		refusal = unmodelledRule("a rebase merge where signatures are required, as GitHub can't sign the commits it makes")
	}
	return d.heldIf(ev, a, layers, BlockSignatures, func(asks Asks) bool { return asks.Signatures }, refusal)
}

// linearGate refuses a merge that makes a merge commit where the base's rule
// asks for a linear history. A squash and a rebase make none.
func (d *Domain) linearGate(ev eventlog.Event, a access, pr *pull, layers []Layer, method gitmodel.MergeMethod) error {
	if method != gitmodel.MergeCommit {
		return nil
	}
	return d.heldIf(ev, a, layers, BlockLinearHistory, func(asks Asks) bool { return asks.LinearHistory }, fmt.Errorf("%w: %w: #%d into %q", eventlog.ErrNotAllowed, ErrMergeCommitRefused, pr.number, pr.base))
}
