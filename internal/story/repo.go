package story

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// Repo is a repository in the story. Until the next step it is only being
// described (Private, AutoInit, ...); after that it exists, and changes are
// writes (Collaborator, SetVisibility, Archive).
type Repo struct {
	w       *World
	actor   string
	created orgdomain.RepoCreated
}

func newRepo(w *World, owner, name, actor string) *Repo {
	r := &Repo{w: w, actor: actor, created: orgdomain.RepoCreated{Owner: owner, Name: name, Visibility: orgdomain.Public}}
	w.stage(r)
	return r
}

func (r *Repo) create() { r.w.emit(r.actor, r.created) }

// FullName is "owner/name".
func (r *Repo) FullName() string { return r.created.Owner + "/" + r.created.Name }

// Private creates the repository private. It must come before anything else
// happens after the repository is made; to change an existing repository, use
// SetVisibility.
func (r *Repo) Private() *Repo {
	if r.w.staged(r, "Repo.Private (use SetVisibility to change an existing repository)") {
		r.created.Visibility = orgdomain.Private
	}
	return r
}

// Public creates the repository public, which is the default.
func (r *Repo) Public() *Repo {
	if r.w.staged(r, "Repo.Public (use SetVisibility to change an existing repository)") {
		r.created.Visibility = orgdomain.Public
	}
	return r
}

// AutoInit creates the repository with an initial commit, as ticking "add a
// README" does, so it isn't empty.
func (r *Repo) AutoInit() *Repo {
	if r.w.staged(r, "Repo.AutoInit") {
		r.created.AutoInit = true
	}
	return r
}

// Branch sets the default branch the repository is created with.
func (r *Repo) Branch(name string) *Repo {
	if r.w.staged(r, "Repo.Branch") {
		r.created.DefaultBranch = name
	}
	return r
}

// Describe sets the description the repository is created with.
func (r *Repo) Describe(description string) *Repo {
	if r.w.staged(r, "Repo.Describe") {
		r.created.Description = description
	}
	return r
}

// By sets who acts for the repository's writes from now on, including its
// creation if that is still waiting: an organisation owner or a repository
// admin, for most.
func (r *Repo) By(actor string) *Repo {
	r.actor = actor
	return r
}

// At sets the time of the next write, the creation if it is still waiting.
func (r *Repo) At(t time.Time) *Repo {
	r.w.setCursor(t)
	return r
}

// Collaborator grants login a direct permission on the repository. On a
// user's repository only write is allowed (believed, see orgdomain).
func (r *Repo) Collaborator(login string, p orgdomain.Permission) *Repo {
	r.w.settle()
	r.w.emit(r.actor, orgdomain.CollaboratorAdded{Repo: r.FullName(), User: login, Permission: p})
	return r
}

// SetCollaborator changes an existing collaborator's permission.
func (r *Repo) SetCollaborator(login string, p orgdomain.Permission) *Repo {
	r.w.settle()
	r.w.emit(r.actor, orgdomain.CollaboratorPermissionChanged{Repo: r.FullName(), User: login, Permission: p})
	return r
}

// RemoveCollaborator removes a collaborator's direct grant.
func (r *Repo) RemoveCollaborator(login string) *Repo {
	r.w.settle()
	r.w.emit(r.actor, orgdomain.CollaboratorRemoved{Repo: r.FullName(), User: login})
	return r
}

// SetVisibility makes the existing repository public or private.
func (r *Repo) SetVisibility(v orgdomain.Visibility) *Repo {
	r.w.settle()
	r.w.emit(r.actor, orgdomain.RepoVisibilityChanged{Repo: r.FullName(), Visibility: v})
	return r
}

// Archive archives the repository, which makes it read-only.
func (r *Repo) Archive() *Repo {
	r.w.settle()
	r.w.emit(r.actor, orgdomain.RepoArchived{Repo: r.FullName()})
	return r
}

// Unarchive unarchives the repository.
func (r *Repo) Unarchive() *Repo {
	r.w.settle()
	r.w.emit(r.actor, orgdomain.RepoUnarchived{Repo: r.FullName()})
	return r
}
