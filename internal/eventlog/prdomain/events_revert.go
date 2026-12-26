package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A commit reverted onto a new branch (card 124, docs/domain-git.md#branches):
// what GitHub's "Revert" button on a merged pull request does before it
// opens the revert's pull request (GraphQL's revertPullRequest, which
// appends this and then pr_opened). The cause is the revert; the commit it
// makes, git's revert of the commit on the tip of Onto, is derived the same
// way in the domain and the projection (PlanRevert).

// TypeCommitReverted is CommitReverted's type.
const TypeCommitReverted eventlog.Type = "commit_reverted"

func revertPayloads() []eventlog.Payload {
	return []eventlog.Payload{CommitReverted{}}
}

// Revert refusals, each wrapped beside the eventlog sentinel that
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
// GitHub at the event's time (believed: as GitHub's other web commits).
// Onto doesn't move.
type CommitReverted struct {
	Repo   string `json:"repo"`
	Commit string `json:"commit"`
	Onto   string `json:"onto"`
	Branch string `json:"branch"`
}

// EventType implements eventlog.Payload.
func (CommitReverted) EventType() eventlog.Type { return TypeCommitReverted }

func (p CommitReverted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if err := validBranch(p.Branch); err != nil {
		return err
	}
	store := d.git(a.rs)
	if _, ok := store.Tip(p.Branch); ok {
		return fmt.Errorf("%w: branch %q in %s", eventlog.ErrExists, p.Branch, p.Repo)
	}
	if other, ok := store.RefConflict(gitmodel.HeadsPrefix + p.Branch); ok {
		return fmt.Errorf("%w: %w: %s beside %s", eventlog.ErrInvalid, ErrRefConflict, p.Branch, other)
	}
	if err := d.unmodelledBranch(a, p.Branch); err != nil {
		return err
	}
	c, err := d.planRevert(a.rs, p, ev)
	if err != nil {
		return err
	}
	if err := d.checkJobRef(ev, a, store, gitmodel.HeadsPrefix+p.Branch, c.SHA, c); err != nil {
		return err
	}
	return d.checkCreation(ev, a, store, p.Branch, c.SHA, c)
}

func (p CommitReverted) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	c, err := d.planRevert(rs, p, ev)
	if err != nil {
		return // Check passed, so this does not happen
	}
	g := d.git(rs)
	g.Add(c)
	g.SetBranch(p.Branch, c.SHA)
	rs.movedBy(ev, p.Branch)
}

// planRevert is the commit a revert makes, for check and apply.
func (d *Domain) planRevert(rs *repoState, p CommitReverted, ev eventlog.Event) (*gitmodel.Commit, error) {
	reverter, ok := d.org.AccountID(ev.Actor)
	if !ok {
		return nil, fmt.Errorf("%w: %q has no account to revert as", eventlog.ErrNotAllowed, ev.Actor)
	}
	return PlanRevert(d.git(rs), p, ActorIdentity(ev.Actor, reverter), ev)
}

// PlanRevert is the commit reverting p.Commit onto p.Onto makes, or the
// refusal: a branch or commit that isn't there (ErrReference), a root
// commit or nothing to revert (ErrInvalid), or a conflict (ErrNotAllowed
// with ErrRevertConflict). The domain and the projection both call it, so
// the revert makes the same commit in each.
func PlanRevert(g *gitmodel.Store, p CommitReverted, reverter gitmodel.Identity, ev eventlog.Event) (*gitmodel.Commit, error) {
	onto, ok := g.Tip(p.Onto)
	if !ok {
		return nil, fmt.Errorf("%w: %w: %q in %s", eventlog.ErrReference, ErrBaseMissing, p.Onto, p.Repo)
	}
	c, ok := g.Commit(p.Commit)
	if !ok {
		return nil, fmt.Errorf("%w: commit %s in %s", eventlog.ErrReference, p.Commit, p.Repo)
	}
	rev, err := g.PlanRevert(gitmodel.RevertSpec{
		Commit: c.SHA, Onto: onto.SHA, Message: gitmodel.RevertMessage(c),
		Author:    gitmodel.Signature{Identity: reverter, When: ev.At},
		Committer: gitmodel.Signature{Identity: GitHubIdentity(), When: ev.At},
	})
	switch {
	case errors.Is(err, gitmodel.ErrConflict):
		return nil, fmt.Errorf("%w: %w: %w", eventlog.ErrNotAllowed, ErrRevertConflict, err)
	case errors.Is(err, gitmodel.ErrNothingToRevert):
		return nil, fmt.Errorf("%w: %w: %w", eventlog.ErrInvalid, ErrNothingToRevert, err)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	return rev, nil
}
