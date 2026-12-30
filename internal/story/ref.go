package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Refs made, moved and deleted directly (card 107). A target names what the
// ref is to point at, as another ref does now: a branch by its short name
// ("main"), or any ref in full ("refs/tags/v1").

// CreateRef makes a ref, full name and all, pointing where target does.
func (r *RepoRef) CreateRef(full, target string) *RepoRef {
	if sha, ok := r.w.refSHA(r.name, target); ok {
		r.w.emit(r.actor, prdomain.RefCreated{Repo: r.name, Ref: full, SHA: sha})
	}
	return r
}

// Tag makes a lightweight tag: refs/tags/name, pointing where target does.
func (r *RepoRef) Tag(name, target string) *RepoRef {
	return r.CreateRef("refs/tags/"+name, target)
}

// MoveRef moves a ref to where target points, a fast-forward unless force.
func (r *RepoRef) MoveRef(full, target string, force bool) *RepoRef {
	if sha, ok := r.w.refSHA(r.name, target); ok {
		r.w.emit(r.actor, prdomain.RefUpdated{Repo: r.name, Ref: full, SHA: sha, Force: force})
	}
	return r
}

// DeleteRef deletes a ref.
func (r *RepoRef) DeleteRef(full string) *RepoRef {
	r.w.settle()
	r.w.emit(r.actor, prdomain.RefDeleted{Repo: r.name, Ref: full})
	return r
}
