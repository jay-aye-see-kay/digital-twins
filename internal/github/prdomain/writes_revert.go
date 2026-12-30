package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A commit reverted onto a new branch (card 124, docs/domain-git.md#branches):
// what GitHub's "Revert" button on a merged pull request does before it
// opens the revert's pull request (GraphQL's revertPullRequest, which
// writes this and then pr_opened). The cause is the revert; the commit it
// makes, git's revert of the commit on the tip of Onto, is PlanRevert's.

// TypeCommitReverted is CommitReverted's type.
const TypeCommitReverted write.Type = "commit_reverted"

func revertPayloads() []write.Payload {
	return []write.Payload{CommitReverted{}}
}

// Revert refusals, each wrapped beside package write's sentinel that
// classifies it.
var (
	// ErrRevertConflict is a revert whose three-way merge conflicts with
	// what the branch it goes on holds now.
	ErrRevertConflict = errors.New("revert conflict")
	// ErrNothingToRevert is a revert that would change nothing: the
	// commit's changes are already undone on the branch.
	ErrNothingToRevert = errors.New("nothing to revert")
)

// CommitReverted is someone with write reverting Commit, a commit of the
// repository, onto the tip of the branch Onto, on a new branch Branch: one
// commit, parent Onto's tip, that undoes Commit's changes against its first
// parent (git revert, -m 1 for a merge commit), with git's message
// (gitmodel.RevertMessage), authored by the reverter and committed by
// GitHub at the write's time (believed: as GitHub's other web commits).
// Onto doesn't move.
type CommitReverted struct {
	Repo   string `json:"repo"`
	Commit string `json:"commit"`
	Onto   string `json:"onto"`
	Branch string `json:"branch"`
}

// WriteType implements write.Payload.
func (CommitReverted) WriteType() write.Type { return TypeCommitReverted }

// Fits refuses a new branch whose name is none, or that is there or can't be beside one that is.
func (p CommitReverted) Fits(store *gitmodel.Store) error {
	if err := validBranch(p.Branch); err != nil {
		return err
	}
	if _, ok := store.Tip(p.Branch); ok {
		return fmt.Errorf("%w: branch %q in %s", write.ErrExists, p.Branch, p.Repo)
	}
	if other, ok := store.RefConflict(gitmodel.HeadsPrefix + p.Branch); ok {
		return fmt.Errorf("%w: %w: %s beside %s", write.ErrInvalid, ErrRefConflict, p.Branch, other)
	}
	return nil
}

// PlanRevert is the commit reverting p.Commit onto p.Onto makes, or the
// refusal: a branch or commit that isn't there (ErrReference), a root
// commit or nothing to revert (ErrInvalid), or a conflict (ErrNotAllowed
// with ErrRevertConflict). The check and the change both call it.
func PlanRevert(g *gitmodel.Store, p CommitReverted, reverter gitmodel.Identity, w write.Write) (*gitmodel.Commit, error) {
	onto, ok := g.Tip(p.Onto)
	if !ok {
		return nil, fmt.Errorf("%w: %w: %q in %s", write.ErrReference, ErrBaseMissing, p.Onto, p.Repo)
	}
	c, ok := g.Commit(p.Commit)
	if !ok {
		return nil, fmt.Errorf("%w: commit %s in %s", write.ErrReference, p.Commit, p.Repo)
	}
	rev, err := g.PlanRevert(gitmodel.RevertSpec{
		Commit: c.SHA, Onto: onto.SHA, Message: gitmodel.RevertMessage(c),
		Author:    gitmodel.Signature{Identity: reverter, When: w.At},
		Committer: gitmodel.Signature{Identity: GitHubIdentity(), When: w.At},
	})
	switch {
	case errors.Is(err, gitmodel.ErrConflict):
		return nil, fmt.Errorf("%w: %w: %w", write.ErrNotAllowed, ErrRevertConflict, err)
	case errors.Is(err, gitmodel.ErrNothingToRevert):
		return nil, fmt.Errorf("%w: %w: %w", write.ErrInvalid, ErrNothingToRevert, err)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", write.ErrInvalid, err)
	}
	return rev, nil
}
