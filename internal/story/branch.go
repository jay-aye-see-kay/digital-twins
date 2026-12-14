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
