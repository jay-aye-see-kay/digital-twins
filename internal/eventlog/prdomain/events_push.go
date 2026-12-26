package prdomain

import (
	"encoding/base64"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A git push (card 114, docs/git.md#pushes) is one event per ref it moves,
// holding the objects the client sent, byte for byte: a branch's
// CommitsPushed in its verbatim form (SHA and Objects), a tag's or any other
// ref's RefCreated or RefUpdated with Objects, and a deletion's RefDeleted.
// The objects are the cause ("these objects were pushed to this ref"), so a
// commit's SHA is the client's by construction: signed commits, any message
// bytes, modes and binary files included. A push's objects ride on its first
// event; the later ones find them in the store.

// PushedObject is one object a push brought: its kind and its body, in
// standard base64. Its ID is the body's hash.
type PushedObject struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

// NewPushedObject is an object as a push event holds it.
func NewPushedObject(o gitmodel.Object) PushedObject {
	return PushedObject{Type: o.Kind, Data: base64.StdEncoding.EncodeToString(o.Body)}
}

// PushedObjects decodes a push's objects, hashing each.
func PushedObjects(objs []PushedObject) ([]gitmodel.Object, error) {
	out := make([]gitmodel.Object, len(objs))
	for i, o := range objs {
		body, err := base64.StdEncoding.DecodeString(o.Data)
		if err != nil {
			return nil, fmt.Errorf("%w: pushed object %d: %w", eventlog.ErrInvalid, i+1, err)
		}
		out[i] = gitmodel.NewObject(o.Type, body)
	}
	return out, nil
}

// putPushed records a push's objects in store (gitmodel.Store.PutObjects).
func putPushed(store *gitmodel.Store, objs []PushedObject) error {
	if len(objs) == 0 {
		return nil
	}
	decoded, err := PushedObjects(objs)
	if err != nil {
		return err
	}
	if _, err := store.PutObjects(decoded); err != nil {
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	return nil
}

// withPushed is the store a ref event's check reads: the repository's, or a
// clone of it holding the objects the event brings.
func withPushed(store *gitmodel.Store, objs []PushedObject) (*gitmodel.Store, error) {
	if len(objs) == 0 {
		return store, nil
	}
	store = store.Clone()
	if err := putPushed(store, objs); err != nil {
		return nil, err
	}
	return store, nil
}

// checkPushed is the verbatim form's check: the objects make a commit at
// SHA, and the branch moves to it as git and the branch's rule would let it.
func (p CommitsPushed) checkPushed(d *Domain, ev eventlog.Event, a access) error {
	if p.From != "" || len(p.Commits) > 0 {
		return fmt.Errorf("%w: a push of objects names its tip (sha), not commits or a from branch", eventlog.ErrInvalid)
	}
	store, err := withPushed(d.git(a.rs), p.Objects)
	if err != nil {
		return err
	}
	ref := gitmodel.HeadsPrefix + p.Branch
	if err := refTarget(store, ref, p.SHA, ErrNotCommit); err != nil {
		return err
	}
	old, exists := store.Ref(ref)
	switch {
	case exists && old == p.SHA:
		return fmt.Errorf("%w: %s already points at %s", eventlog.ErrInvalid, ref, p.SHA)
	case exists && !p.Force && !store.IsAncestor(old, p.SHA):
		return fmt.Errorf("%w: %w: %s from %s to %s", eventlog.ErrNotAllowed, ErrNotFastForward, ref, old, p.SHA)
	case !exists:
		if other, ok := store.RefConflict(ref); ok {
			return fmt.Errorf("%w: %w: %s beside %s", eventlog.ErrInvalid, ErrRefConflict, ref, other)
		}
	}
	if ev.Job != 0 {
		if path := workflowChanged(d.git(a.rs), store, p.SHA); path != "" {
			return fmt.Errorf("%w: %w: refusing to allow a GitHub App to create or update workflow `%s` without `workflows` permission", eventlog.ErrNotAllowed, ErrWorkflowFiles, path)
		}
	}
	return d.checkMove(ev, a, store, p.Branch, p.SHA)
}

// applyPushed is the verbatim form's apply.
func (p CommitsPushed) applyPushed(d *Domain, ev eventlog.Event) {
	store := d.git(d.state(p.Repo))
	_ = putPushed(store, p.Objects) // Check passed, so they fit
	store.SetBranch(p.Branch, p.SHA)
	d.moveHead(ev, p.Repo, p.Branch)
}
