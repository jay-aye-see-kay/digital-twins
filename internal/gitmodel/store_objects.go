package gitmodel

import (
	"fmt"
	"slices"
	"strings"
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
	s.loose.set(o.SHA, o)
	return nil
}

// LooseObjects lists the objects PutObject recorded that no commit yields, by
// SHA: what a store must keep beside its commits.
func (s *Store) LooseObjects() []Object {
	s.find("")
	s.Index()
	var out []Object
	for sha, o := range s.loose.all {
		if _, ok := s.derived.get(sha); !ok {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b Object) int { return strings.Compare(a.SHA, b.SHA) })
	return out
}

// Object finds any object of the store by SHA: a loose object, a commit, or
// a tree or blob one of its commits holds.
func (s *Store) Object(sha string) (Object, bool) {
	o, ok := s.held(sha)
	for _, prefix := range []string{sha, ""} { // a tree or a blob that only one of them has is found last
		if ok || s.more == nil || !ValidSHA(sha) {
			break
		}
		s.find(prefix)
		o, ok = s.held(sha)
	}
	return o, ok
}

// held is Object, of what the store holds.
func (s *Store) held(sha string) (Object, bool) {
	if o, ok := s.loose.get(sha); ok {
		return o, true
	}
	if c, ok := s.commits.get(sha); ok {
		return Object{Kind: KindCommit, SHA: sha, Body: c.body()}, true
	}
	s.Index()
	return s.derived.get(sha)
}

// Index works out what Object and the walks back need of the commits added since the last
// time, which they do by themselves: a store does it before it is cloned, so that its
// clones needn't each.
func (s *Store) Index() {
	early := s.early
	s.early = nil
	for _, c := range append(early, s.unindexed...) {
		if s.generation(c.SHA); c.generation == 0 {
			s.early = append(s.early, c)
		}
	}
	for _, c := range s.unindexed {
		for o := range c.Objects {
			if o.Kind == KindCommit {
				continue
			}
			if _, ok := s.derived.get(o.SHA); !ok {
				s.derived.set(o.SHA, o)
			}
		}
	}
	s.unindexed = nil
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
		if _, ok := s.Commit(p); !ok {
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
