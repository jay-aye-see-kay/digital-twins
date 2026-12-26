package story

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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

// refSHA is where a ref points after every event so far, from a domain
// replaying the story's log; it fails the story for a ref that isn't there.
func (w *World) refSHA(repo, ref string) (string, bool) {
	pd, ok := w.replayed("find " + ref + " of " + repo + " in")
	if !ok {
		return "", false
	}
	sha, ok := pd.RefSHA(repo, ref)
	if !ok {
		w.fail(fmt.Errorf("%w: %s has no ref %s", ErrStory, repo, ref))
	}
	return sha, ok
}

// replayed is a pull request domain with every event so far applied, for a
// step that needs what they made; it fails the story if there is none.
func (w *World) replayed(what string) (*prdomain.Domain, bool) {
	w.settle()
	if !w.ok() {
		return nil, false
	}
	doms := w.factory()
	var pd *prdomain.Domain
	owner := map[eventlog.Type]eventlog.Domain{} // each type's domain, as the log routes it
	for _, d := range doms {
		if p, ok := d.(*prdomain.Domain); ok {
			pd = p
		}
		for _, p := range d.Payloads() {
			owner[p.EventType()] = d
		}
	}
	if pd == nil {
		w.fail(fmt.Errorf("%w: no pull request domain to %s", ErrStory, what))
		return nil, false
	}
	for _, ev := range w.line.Events() {
		if d, ok := owner[ev.Type()]; ok {
			d.Apply(ev)
		}
	}
	return pd, true
}
