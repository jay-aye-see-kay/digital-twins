package gitmodel

// Directory renames in a merge: a file one side put in a directory the other
// side renamed goes to the directory's new name. By default git makes the
// move and calls it a conflict, to be confirmed.

// findDirRenames says which directories each side renamed: a directory the
// side removed went where most of its files did. If two places tie it went
// nowhere, a conflict in itself, and nowhere if both sides renamed it.
func (m *merger) findDirRenames() {
	for _, side := range []int{inOurs, inTheirs} {
		s := m.side[side]
		s.dirRenames = map[string]string{}
		for dir, c := range s.dirCounts {
			if first, second := c.top(); first > second {
				s.dirRenames[dir] = c.most()
			} else {
				m.unplaced = append(m.unplaced, dir)
			}
		}
	}
	ours, theirs := m.side[inOurs].dirRenames, m.side[inTheirs].dirRenames
	for dir := range ours {
		if _, both := theirs[dir]; both {
			delete(ours, dir)
			delete(theirs, dir)
		}
	}
	for _, side := range []int{inOurs, inTheirs} {
		s := m.side[side]
		s.arrivals = map[string]int{}
		for _, p := range s.added {
			if _, to, ok := renamedDir(p, m.side[otherSide(side)].dirRenames); ok {
				s.arrivals[to]++
			}
		}
	}
}

// renamedDir is the nearest directory above a path that was renamed, and the
// path under its new name.
func renamedDir(p string, dirRenames map[string]string) (newDir, newPath string, ok bool) {
	for dir := dirname(p); dir != ""; dir = dirname(dir) {
		to, renamed := dirRenames[dir]
		if !renamed {
			continue
		}
		if to == "" {
			return to, p[len(dir)+1:], true
		}
		return to, to + p[len(dir):], true
	}
	return "", "", false
}

// moves is a side's renames, with the files it added or renamed into a
// directory the other side renamed moved along with it.
func (m *merger) moves(side int) []move {
	s, dirRenames := m.side[side], m.side[otherSide(side)].dirRenames
	arrivals, returns := s.arrivals, m.side[otherSide(side)].arrivals
	var out []move
	for _, p := range s.added {
		from, renamed := s.renamedFrom[p]
		if !renamed {
			from = p
		}
		newDir, to, ok := renamedDir(p, dirRenames)
		if _, again := s.dirRenames[newDir]; ok && again {
			ok = false // this side renamed that directory in turn
		}
		if returns[p] > 0 {
			ok = false // the other side's files would come here: they swapped places
		}
		if ok && (arrivals[to] > 1 || m.inTheWay(to, side, from)) {
			m.unplaced = append(m.unplaced, to)
			ok = false
		}
		if ok {
			m.moveTo(p, to, side)
			p = to
		}
		if renamed || ok {
			out = append(out, move{side: side, from: from, to: p})
		}
	}
	return out
}

// inTheWay is whether a path can't take a file a side's directory rename
// brings: the merge has settled it, the side has something there, or the
// base had a file there other than the one that moves.
func (m *merger) inTheWay(p string, side int, from string) bool {
	at := m.paths[p]
	return at != nil && (at.settled || (at.files()|at.dirs)&maskOf(side) != 0 || at.files()&baseMask != 0 && from != p)
}

// moveTo puts a side's file at the path its directory's rename gives it.
func (m *merger) moveTo(p, to string, side int) {
	moved := m.paths[p]
	delete(m.paths, p)
	if at := m.paths[to]; at != nil {
		at.entries[side] = moved.entries[side]
		at.conflict = true
		return
	}
	moved.conflict = true
	m.paths[to] = moved
}
