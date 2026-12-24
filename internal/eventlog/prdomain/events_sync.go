package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TypeForkSynced is a fork's branch synced (card 274,
// docs/domain-git.md#syncing-a-fork).
const TypeForkSynced eventlog.Type = "fork_synced"

func syncPayloads() []eventlog.Payload { return []eventlog.Payload{ForkSynced{}} }

// Sync refusals, each beside the eventlog sentinel that classifies it. One
// already up to date is ErrNothingToMerge, and one that conflicts
// ErrBranchConflict.
var (
	// ErrNoUpstream is a sync of a repository that is no fork, or of a branch
	// its upstream hasn't got.
	ErrNoUpstream = errors.New("no upstream branch")
	// ErrSyncUnmodelled is a sync whose outcome isn't known.
	ErrSyncUnmodelled = errors.New("a sync the twin doesn't model")
)

// ForkSynced is someone with write bringing a fork's branch up to the branch of
// the same name in the repository it was forked from (GitHub's "Sync fork").
// Only a fast-forward is modelled: the message of the merge commit GitHub makes
// when both have moved isn't documented.
type ForkSynced struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// EventType implements eventlog.Payload.
func (ForkSynced) EventType() eventlog.Type { return TypeForkSynced }

// MovedBranch implements BranchMove: the fork's branch, at the upstream's tip.
func (p ForkSynced) MovedBranch() (repo, branch string) { return p.Repo, p.Branch }

func (p ForkSynced) check(d *Domain, ev eventlog.Event) error {
	a, err := d.pushAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	parent, ok := d.org.Parent(p.Repo)
	if !ok {
		return fmt.Errorf("%w: %w: %s is no fork", eventlog.ErrInvalid, ErrNoUpstream, p.Repo)
	}
	if !d.org.CanReadOf(ev, parent) {
		return fmt.Errorf("%w: %w: %q can't read its upstream", eventlog.ErrInvalid, ErrSyncUnmodelled, ev.Actor)
	}
	store := d.git(a.rs).Clone()
	tip, err := PlanSync(store, d.git(d.state(parent)), p.Branch)
	if err != nil {
		return err
	}
	return d.checkMove(ev, a, store, p.Branch, tip)
}

func (p ForkSynced) apply(d *Domain, ev eventlog.Event) {
	parent, _ := d.org.Parent(p.Repo)
	g := d.git(d.state(p.Repo))
	tip, err := PlanSync(g, d.git(d.state(parent)), p.Branch)
	if err != nil {
		return // Check passed, so this does not happen
	}
	g.SetBranch(p.Branch, tip)
	d.moveHead(ev, p.Repo, p.Branch)
}

// PlanSync fetches a branch of the upstream into the fork's store and returns
// the commit the fork's branch of that name moves to, or the refusal.
func PlanSync(fork, upstream *gitmodel.Store, branch string) (string, error) {
	to, ok := upstream.Tip(branch)
	if !ok {
		return "", fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrNoUpstream, branch)
	}
	from, ok := fork.Tip(branch)
	if !ok {
		return "", fmt.Errorf("%w: %w: the fork has no branch %q", eventlog.ErrInvalid, ErrSyncUnmodelled, branch)
	}
	fork.Fetch(upstream, to.SHA)
	if from.SHA == to.SHA || fork.IsAncestor(to.SHA, from.SHA) {
		return "", fmt.Errorf("%w: %w: %q is not behind its upstream", eventlog.ErrInvalid, ErrNothingToMerge, branch)
	}
	if fork.IsAncestor(from.SHA, to.SHA) {
		return to.SHA, nil
	}
	// Whether they conflict doesn't turn on who merges, when or in what words.
	_, err := fork.PlanMerge(gitmodel.MergeSpec{
		Method: gitmodel.MergeCommit, Base: from.SHA, Head: to.SHA, Message: branch,
		Author: GitHubIdentity(), Committer: GitHubIdentity(), Merger: from.Committer,
	})
	if errors.Is(err, gitmodel.ErrConflict) {
		return "", fmt.Errorf("%w: %w: %q and its upstream: %w", eventlog.ErrNotAllowed, ErrBranchConflict, branch, err)
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w: %w", eventlog.ErrInvalid, ErrSyncUnmodelled, err)
	}
	return "", fmt.Errorf("%w: %w: %q and its upstream have both moved, which takes a merge commit", eventlog.ErrInvalid, ErrSyncUnmodelled, branch)
}

// syncedLayers are a branch's layers as a sync from upstream meets them: a lock
// that allows fork syncing doesn't hold it ("Whether users can pull changes from
// upstream when the branch is locked"), nor a ruleset's update rule that allows
// it ("Branch can pull changes from its upstream repository"). Every other rule
// does, as for any update.
func syncedLayers(ev eventlog.Event, layers []Layer) []Layer {
	if _, ok := ev.Payload.(ForkSynced); !ok {
		return layers
	}
	out := make([]Layer, len(layers))
	for i, l := range layers {
		l.Rule.Lock = l.Rule.Lock && !l.Rule.ForkSyncing
		if l.Ruleset != nil && l.Ruleset.FetchAndMerge {
			extras := *l.Ruleset
			extras.Update = false
			l.Ruleset = &extras
		}
		out[i] = l
	}
	return out
}
