package gitmodel

import (
	"maps"
	"slices"
	"strings"
)

// sourceUse is why a merge wants to know where a removed file went.
type sourceUse int

const (
	// forDirectory: only to tell where its directory went.
	forDirectory sourceUse = iota + 1
	// forContent: the other side changed it, or removed it too.
	forContent
)

// dirUse is why a merge wants to know where a removed directory went.
type dirUse int

const (
	// noUse: nothing to move.
	noUse dirUse = iota
	// forParent: only to tell where a directory above it went.
	forParent
	// forItself: the other side added a file in it.
	forItself
)

// treeNode is one name in the three trees of a merge: a file or a directory
// in each.
type treeNode struct {
	path     string
	files    [3]entry
	dirs     treeMask
	children map[string]*treeNode
	// same is whether two trees have the same thing here, by the pair's mask.
	same map[treeMask]bool
}

func newTreeNode(path string) *treeNode {
	return &treeNode{path: path, children: map[string]*treeNode{}, same: map[treeMask]bool{}}
}

// nest builds the three trees as one.
func nest(sides [3]treeSide) *treeNode {
	root := newTreeNode("")
	for tree, side := range sides {
		for p := range side.files {
			n := root
			n.dirs |= maskOf(tree)
			for start := 0; ; {
				end := strings.IndexByte(p[start:], '/')
				name := p[start:]
				if end >= 0 {
					name = p[start : start+end]
				}
				child := n.children[name]
				if child == nil {
					child = newTreeNode(p[:start+len(name)])
					n.children[name] = child
				}
				n = child
				if end < 0 {
					break
				}
				n.dirs |= maskOf(tree)
				start += end + 1
			}
			n.files[tree] = side.entry(p)
		}
	}
	root.compare()
	return root
}

// pairMasks are the pairs of trees compared.
func pairMasks() [3][2]int {
	return [3][2]int{{inBase, inOurs}, {inBase, inTheirs}, {inOurs, inTheirs}}
}

// compare works out same for a node and all below it.
func (n *treeNode) compare() {
	for _, c := range n.children {
		c.compare()
	}
	for _, pair := range pairMasks() {
		a, b := pair[0], pair[1]
		both := maskOf(a) | maskOf(b)
		if n.dirs&both != both {
			n.same[both] = n.files[a].mode != "" && n.files[a] == n.files[b]
			continue
		}
		n.same[both] = true
		for _, c := range n.children {
			if (c.fileMask()|c.dirs)&both != 0 && !c.same[both] {
				n.same[both] = false
				break
			}
		}
	}
}

// fileMask is the trees with a file at the node.
func (n *treeNode) fileMask() treeMask {
	var m treeMask
	for i, e := range n.files {
		if e.mode != "" {
			m |= maskOf(i)
		}
	}
	return m
}

// match is the trees that have the same thing here: two, all three or none.
func (n *treeNode) match() treeMask {
	switch ours, theirs := n.same[baseMask|maskOf(inOurs)], n.same[baseMask|maskOf(inTheirs)]; {
	case ours && theirs:
		return allTrees
	case ours:
		return baseMask | maskOf(inOurs)
	case theirs:
		return baseMask | maskOf(inTheirs)
	case n.same[maskOf(inOurs)|maskOf(inTheirs)]:
		return maskOf(inOurs) | maskOf(inTheirs)
	}
	return 0
}

// inOrder is a directory's names in a git tree's order, where a directory
// sorts as if its name ended in a slash.
func (n *treeNode) inOrder() []*treeNode {
	key := func(c *treeNode) string {
		if c.fileMask() != 0 {
			return c.path
		}
		return c.path + "/"
	}
	return slices.SortedFunc(maps.Values(n.children), func(a, b *treeNode) int { return strings.Compare(key(a), key(b)) })
}

// each calls f with the files one tree has at or below the node.
func (n *treeNode) each(tree int, f func(path string, e entry)) {
	if e := n.files[tree]; e.mode != "" {
		f(n.path, e)
	}
	for _, c := range n.children {
		c.each(tree, f)
	}
}

// postponedDir is a directory left for later, with the additions state it
// was met in (mergeWalk.visit).
type postponedDir struct {
	node  *treeNode
	added treeMask
}

// walk goes through the three trees. A directory only one side changed is
// postponed: if no file that side removed is wanted, it is taken whole, and
// its files take no part in the renames.
func (m *merger) walk() {
	root := nest(m.sides)
	m.visitAll(root, 0)
	for _, side := range []int{inOurs, inTheirs} {
		s := m.side[side]
		s.takeWhole = len(s.wanted) == 0
		dirs := s.postponed
		s.postponed = nil
		for _, d := range hashOrder(dirs, func(d postponedDir) string { return d.node.path }) {
			if s.takeWhole {
				m.takeWhole(d.node, side)
			} else {
				m.visitAll(d.node, d.added)
			}
		}
		for _, d := range s.postponed {
			m.takeWhole(d.node, side)
		}
	}
}

func (m *merger) takeWhole(n *treeNode, side int) {
	m.paths[n.path].settled = true
	n.each(side, func(path string, e entry) { m.whole[path] = e })
}

// visitAll visits a directory's names. added says whether files were added
// to a directory the other side removed: 0 outside such a directory, the
// side that has it in one, and allTrees once that side is seen to have
// added a file, there or in a directory above.
func (m *merger) visitAll(n *treeNode, added treeMask) {
	children := n.inOrder()
	if added != 0 && slices.ContainsFunc(children, func(c *treeNode) bool { return c.fileMask() == added }) {
		added = allTrees
	}
	for _, c := range children {
		m.visit(n.path, c, added)
	}
}

func (m *merger) visit(dir string, n *treeNode, added treeMask) {
	files, match := n.fileMask(), n.match()
	p := &mergePath{entries: n.files, dirs: n.dirs}
	m.paths[n.path] = p
	if match == allTrees {
		m.takeWhole(n, inBase)
		return
	}
	if files&match == match {
		p.match = match
	}
	if match != 0 && files == allTrees {
		p.settled = true
		return
	}
	added = m.note(dir, n, added)
	if n.dirs == 0 {
		return
	}
	// The one side that changed the directory, if only one did.
	only := inBase
	switch {
	case files == 0 && n.dirs == maskOf(inOurs), match == baseMask|maskOf(inTheirs):
		only = inOurs
	case files == 0 && n.dirs == maskOf(inTheirs), match == baseMask|maskOf(inOurs):
		only = inTheirs
	}
	if added != allTrees && only != inBase && m.side[only].takeWhole {
		m.side[only].postponed = append(m.side[only].postponed, postponedDir{n, added})
		return
	}
	m.visitAll(n, added)
}

// note records what each side did to a name, and what a rename of it would
// be for.
func (m *merger) note(dir string, n *treeNode, added treeMask) treeMask {
	files := n.fileMask()
	if n.dirs&baseMask != 0 && n.dirs != allTrees {
		if n.dirs != baseMask && added != allTrees {
			added = n.dirs &^ baseMask
		}
		use := noUse
		if added == allTrees {
			use = forParent
		}
		for _, side := range []int{inOurs, inTheirs} {
			if n.dirs&maskOf(side) == 0 {
				m.side[side].removedDirs[n.path] = use
			}
		}
	}
	for _, side := range []int{inOurs, inTheirs} {
		if added == allTrees && files == maskOf(side) {
			m.side[otherSide(side)].removedDirs[dir] = forItself
		}
	}
	if files == 0 || files == allTrees {
		return added
	}
	for _, side := range []int{inOurs, inTheirs} {
		s := m.side[side]
		switch has := files&maskOf(side) != 0; {
		case files&baseMask != 0 && !has:
			s.removed = append(s.removed, n.path)
			if n.match()&files == 0 {
				s.wanted[n.path] = forContent
			} else if added == allTrees {
				s.wanted[n.path] = forDirectory
			}
		case files&baseMask == 0 && has:
			s.added = append(s.added, n.path)
		}
	}
	return added
}
