package gitmodel

import (
	"fmt"
	"maps"
	"slices"
)

// Objects a client makes directly (the Git Data API's blobs, trees, commits
// and tags, and a push's objects) are stored as given, so their IDs are the
// hashes of the bytes the client sent. A commit made from an object joins the
// store's commits like any other, with Files and Modes read from its tree, so
// history, diffs and merges treat it like a commit built from a spec.

// PutObject records an object no commit of the store yields: a blob, tree or
// tag made directly. Its SHA must be its body's hash; an object already
// there (the same SHA is the same bytes) is left alone.
func (s *Store) PutObject(o Object) error {
	if o.SHA != HashObject(o.Kind, o.Body) {
		return fmt.Errorf("%w: %s %s doesn't hash to its ID", ErrObject, o.Kind, o.SHA)
	}
	if _, ok := s.Object(o.SHA); ok {
		return nil
	}
	if s.loose == nil {
		s.loose = map[string]Object{}
	}
	s.loose[o.SHA] = o
	return nil
}

// LooseObjects lists the objects PutObject recorded, by SHA: what a store
// must keep that its commits don't yield.
func (s *Store) LooseObjects() []Object {
	out := make([]Object, 0, len(s.loose))
	for _, sha := range slices.Sorted(maps.Keys(s.loose)) {
		out = append(out, s.loose[sha])
	}
	return out
}

// Object finds any object of the store by SHA: a loose object, a commit, or
// a tree or blob one of its commits holds.
func (s *Store) Object(sha string) (Object, bool) {
	if o, ok := s.loose[sha]; ok {
		return o, true
	}
	if c, ok := s.commits[sha]; ok {
		return Object{Kind: KindCommit, SHA: sha, Body: c.body()}, true
	}
	if s.derived == nil {
		s.derived = map[string]Object{}
		for _, sha := range slices.Sorted(maps.Keys(s.commits)) {
			for o := range s.commits[sha].Objects {
				if o.Kind != KindCommit {
					s.derived[o.SHA] = o
				}
			}
		}
	}
	o, ok := s.derived[sha]
	return o, ok
}

// CommitFromObject makes a commit from a commit object's bytes, which must
// name a tree and parents the store has. Its SHA is the bytes' hash, and its
// Files and Modes are read from the tree, so a diff or merge sees the files
// the object holds. The store isn't changed: Add records the commit.
func (s *Store) CommitFromObject(body []byte) (*Commit, error) {
	co, err := ParseCommit(body)
	if err != nil {
		return nil, err
	}
	for _, p := range co.Parents {
		if _, ok := s.commits[p]; !ok {
			return nil, fmt.Errorf("%w: parent %s", ErrCommit, p)
		}
	}
	files, modes := map[string]string{}, map[string]Mode{}
	var objs []Object
	seen := map[string]bool{}
	if err := s.flatten(co.Tree, "", files, modes, &objs, seen); err != nil {
		return nil, err
	}
	if len(modes) == 0 {
		modes = nil
	}
	c := &Commit{
		SHA: HashObject(KindCommit, body), Tree: co.Tree, Parents: co.Parents,
		Author: co.Author, Committer: co.Committer, Message: trimNewlines(co.Message),
		Files: files, Modes: modes, raw: slices.Clone(body), rawObjects: objs,
	}
	return c, nil
}

func trimNewlines(m string) string {
	for m != "" && m[len(m)-1] == '\n' {
		m = m[:len(m)-1]
	}
	return m
}

// flatten reads the tree sha into files and modes under prefix, appending
// each tree and blob it reads to objs (children before their tree, each
// once).
func (s *Store) flatten(sha, prefix string, files map[string]string, modes map[string]Mode, objs *[]Object, seen map[string]bool) error {
	t, ok := s.Object(sha)
	if !ok || t.Kind != KindTree {
		return fmt.Errorf("%w: tree %s", ErrObject, sha)
	}
	entries, err := ParseTree(t.Body)
	if err != nil {
		return err
	}
	for _, e := range entries {
		path := prefix + e.Name
		switch e.Mode {
		case ModeTree:
			if err := s.flatten(e.SHA, path+"/", files, modes, objs, seen); err != nil {
				return err
			}
			continue
		case ModeGitlink:
			files[path] = e.SHA
			modes[path] = e.Mode
			continue
		case ModeFile, ModeExec, ModeSymlink:
		}
		b, ok := s.Object(e.SHA)
		if !ok || b.Kind != KindBlob {
			return fmt.Errorf("%w: blob %s at %s", ErrObject, e.SHA, path)
		}
		files[path] = string(b.Body)
		if e.Mode != ModeFile {
			modes[path] = e.Mode
		}
		if !seen[b.SHA] {
			seen[b.SHA] = true
			*objs = append(*objs, b)
		}
	}
	if !seen[t.SHA] {
		seen[t.SHA] = true
		*objs = append(*objs, t)
	}
	return nil
}
