package gitmodel

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// A push brings objects as the client made them (card 114): blobs, trees,
// commits and tags, in whatever order git listed them. PutObjects takes them
// whole, so a commit's SHA is the client's, and a domain's check can try them
// on a Clone first.

// Clone returns a store that can be changed without changing s, nor sees what
// s gets later. Commits are shared: a commit never changes once made.
func (s *Store) Clone() *Store {
	return &Store{
		commits: s.commits.share(), branches: maps.Clone(s.branches), refs: maps.Clone(s.refs),
		loose: s.loose.share(), derived: s.derived.share(), unindexed: slices.Clone(s.unindexed), early: slices.Clone(s.early), more: s.more, pulls: s.pulls,
	}
}

// PutObjects records a push's objects: every blob, tree and tag as it is
// (PutObject), then each commit once its parents are there, parents first,
// made from its bytes (CommitFromObject) and added. An object already in the
// store is left alone. It returns the commits added, parents first, and
// fails, part way, on an object that isn't what it claims or a commit whose
// tree or parents are missing: try it on a Clone to check without changing
// anything.
func (s *Store) PutObjects(objs []Object) ([]*Commit, error) {
	var pending []Object
	for _, o := range objs {
		if o.Kind != KindCommit {
			if err := s.putNonCommit(o); err != nil {
				return nil, err
			}
			continue
		}
		if HashObject(o.Kind, o.Body) != o.SHA {
			return nil, fmt.Errorf("%w: commit %s doesn't hash to its ID", ErrObject, o.SHA)
		}
		if _, ok := s.Commit(o.SHA); !ok {
			pending = append(pending, o)
		}
	}
	slices.SortFunc(pending, func(a, b Object) int { return strings.Compare(a.SHA, b.SHA) })
	return s.addInOrder(pending)
}

// putNonCommit checks a blob, tree or tag's form and stores it.
func (s *Store) putNonCommit(o Object) error {
	switch o.Kind {
	case KindTree:
		if _, err := ParseTree(o.Body); err != nil {
			return fmt.Errorf("tree %s: %w", o.SHA, err)
		}
	case KindTag:
		if _, err := ParseTag(o.Body); err != nil {
			return fmt.Errorf("tag %s: %w", o.SHA, err)
		}
	case KindBlob:
	default:
		return fmt.Errorf("%w: kind %q", ErrObject, o.Kind)
	}
	return s.PutObject(o)
}

// addInOrder adds commits each once its parents are in the store, in
// rounds, and fails when a round adds none.
func (s *Store) addInOrder(pending []Object) ([]*Commit, error) {
	var added []*Commit
	for len(pending) > 0 {
		var waiting []Object
		for _, o := range pending {
			co, err := ParseCommit(o.Body)
			if err != nil {
				return added, fmt.Errorf("commit %s: %w", o.SHA, err)
			}
			if !s.haveAll(co.Parents) {
				waiting = append(waiting, o)
				continue
			}
			c, err := s.CommitFromObject(o.Body)
			if err != nil {
				return added, fmt.Errorf("commit %s: %w", o.SHA, err)
			}
			s.Add(c)
			added = append(added, c)
		}
		if len(waiting) == len(pending) {
			co, _ := ParseCommit(waiting[0].Body)
			return added, fmt.Errorf("%w: commit %s: parent missing (of %s)", ErrCommit, waiting[0].SHA, strings.Join(co.Parents, ", "))
		}
		pending = waiting
	}
	return added, nil
}

func (s *Store) haveAll(shas []string) bool {
	for _, sha := range shas {
		if _, ok := s.Commit(sha); !ok {
			return false
		}
	}
	return true
}
