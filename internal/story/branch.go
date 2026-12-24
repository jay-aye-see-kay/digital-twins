package story

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"

// Branches renamed and merged (card 110).

// RenameBranch renames a branch, as GitHub's rename-branch does.
func (r *RepoRef) RenameBranch(branch, newName string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.BranchRenamed{Repo: r.name, Branch: branch, NewName: newName})
	return r
}

// MergeBranch merges head (a branch or a SHA) into base with a merge commit,
// as GitHub's merges endpoint does; message "" is GitHub's own.
func (r *RepoRef) MergeBranch(base, head, message string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.BranchesMerged{Repo: r.name, Base: base, Head: head, CommitMessage: message})
	return r
}

// SyncFork brings a fork's branch up to its upstream's (card 274), as GitHub's
// "Sync fork" does.
func (r *RepoRef) SyncFork(branch string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.ForkSynced{Repo: r.name, Branch: branch})
	return r
}

// Revert reverts the commit target points at (a branch, a ref in full) onto
// the tip of onto, on the new branch branch, as GitHub's revert of a merged
// pull request does before it opens the revert's pull request (card 124).
func (r *RepoRef) Revert(target, onto, branch string) *RepoRef {
	r.w.settle()
	if sha, ok := r.w.refSHA(r.name, target); ok {
		r.w.emit(r.actor, prdomain.CommitReverted{Repo: r.name, Commit: sha, Onto: onto, Branch: branch})
	}
	return r
}
