package gitmodel

import (
	"fmt"
	"slices"
	"strings"
)

// TreeChange is one entry of a tree a client asks for (the Git Data API's
// create-tree): a path, and what it holds. A change names an object by SHA,
// gives a file's Content (a new blob), or deletes the path.
type TreeChange struct {
	Path    string
	Mode    Mode
	SHA     string
	Content *string
	Delete  bool
}

// buildNode is a tree being built: its entries by name, and the subtrees a
// change went into, read from the base or made new.
type buildNode struct {
	entries map[string]TreeEntry
	subs    map[string]*buildNode
}

// BuildTree makes the tree base (a tree's SHA, or "" for none) with the
// changes applied in order, and returns its SHA and the objects it made: the
// trees that changed and the blobs of each Content, children before their
// tree. A path's directories are made as needed; a directory a deletion
// empties is dropped, as git's index drops it (believed). Every object a
// change names must be checked by the caller: BuildTree writes its SHA into
// the tree as given.
func (s *Store) BuildTree(base string, changes []TreeChange) (string, []Object, error) {
	root, err := s.readNode(base)
	if err != nil {
		return "", nil, err
	}
	var objs []Object
	for _, ch := range changes {
		if !ValidPath(ch.Path) {
			return "", nil, fmt.Errorf("%w: path %q", ErrObject, ch.Path)
		}
		e := TreeEntry{Mode: ch.Mode, SHA: ch.SHA}
		if ch.Content != nil {
			b := NewObject(KindBlob, []byte(*ch.Content))
			objs = append(objs, b)
			e.SHA = b.SHA
		}
		if err := s.place(root, strings.Split(ch.Path, "/"), e, ch.Delete); err != nil {
			return "", nil, err
		}
	}
	sha, err := writeNode(root, &objs)
	if err != nil {
		return "", nil, err
	}
	if sha == "" { // every entry deleted
		empty := NewObject(KindTree, nil)
		return empty.SHA, append(objs, empty), nil
	}
	return sha, objs, nil
}

// EmptyTreeSHA is the ID of the tree with no entries.
const EmptyTreeSHA = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// readNode is the tree sha as a node to change, or an empty one for "".
func (s *Store) readNode(sha string) (*buildNode, error) {
	n := &buildNode{entries: map[string]TreeEntry{}, subs: map[string]*buildNode{}}
	if sha == "" {
		return n, nil
	}
	o, ok := s.Object(sha)
	if !ok || o.Kind != KindTree {
		return nil, fmt.Errorf("%w: tree %s", ErrObject, sha)
	}
	entries, err := ParseTree(o.Body)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		n.entries[e.Name] = e
	}
	return n, nil
}

// place puts e at the path segs under n, or removes what is there.
func (s *Store) place(n *buildNode, segs []string, e TreeEntry, del bool) error {
	name := segs[0]
	if len(segs) == 1 {
		delete(n.subs, name)
		if del {
			delete(n.entries, name)
			return nil
		}
		e.Name = name
		n.entries[name] = e
		return nil
	}
	sub, ok := n.subs[name]
	if !ok {
		cur, there := n.entries[name]
		switch {
		case !there:
			if del {
				return nil // nothing to delete
			}
			sub, _ = s.readNode("")
		case cur.Mode == ModeTree:
			var err error
			if sub, err = s.readNode(cur.SHA); err != nil {
				return err
			}
		default: // a file where a directory is asked for: git replaces it
			sub, _ = s.readNode("")
		}
		n.subs[name] = sub
		n.entries[name] = TreeEntry{Mode: ModeTree, Name: name}
	}
	return s.place(sub, segs[1:], e, del)
}

// writeNode encodes n and the subtrees that changed under it, appending each
// tree it makes to objs, and returns n's SHA: "" when n is empty.
func writeNode(n *buildNode, objs *[]Object) (string, error) {
	names := slices.Sorted(func(yield func(string) bool) {
		for name := range n.subs {
			if !yield(name) {
				return
			}
		}
	})
	for _, name := range names {
		sha, err := writeNode(n.subs[name], objs)
		if err != nil {
			return "", err
		}
		if sha == "" {
			delete(n.entries, name)
			continue
		}
		n.entries[name] = TreeEntry{Mode: ModeTree, Name: name, SHA: sha}
	}
	if len(n.entries) == 0 {
		return "", nil
	}
	entries := make([]TreeEntry, 0, len(n.entries))
	for _, e := range n.entries {
		entries = append(entries, e)
	}
	body, err := EncodeTree(entries)
	if err != nil {
		return "", err
	}
	t := NewObject(KindTree, body)
	*objs = append(*objs, t)
	return t.SHA, nil
}
