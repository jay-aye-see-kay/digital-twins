package gitmodel

import "slices"

// BlameRange is a run of a file's lines that one commit last changed, as
// `git blame --porcelain` groups them: StartingLine and EndingLine are the
// file's lines at the blamed commit (1-based, inclusive), and the run is in
// one piece in Commit's version of the file too.
type BlameRange struct {
	Commit                   string
	StartingLine, EndingLine int
}

// blameLine is a line of the blamed file, and where it is in its suspect's
// version of the file: the commit blamed so far, the path the file had
// there, and the line (0-based).
type blameLine struct {
	suspect, path string
	line          int
}

// Blame is `git blame` of the file at path as of commit head, without -M or
// -C (card 113): each line goes to the newest commit that changed it. A
// commit passes to a parent the lines the parent has unchanged, by git's
// default diff of the parent's file against its own; a parent with the very
// same file takes every line, and a merge offers its lines to each parent
// in turn. A file that isn't at the path in a parent is followed through a
// rename, as git's find_rename does. Commits are taken newest committer
// date first, as git's queue takes them. It is nil if the commit or the
// file isn't there.
func (s *Store) Blame(head, path string) []BlameRange {
	c, ok := s.commits[head]
	if !ok {
		return nil
	}
	content, ok := c.Files[path]
	if !ok {
		return nil
	}
	lines := make([]blameLine, len(Lines(content)))
	for i := range lines {
		lines[i] = blameLine{suspect: head, path: path, line: i}
	}
	queue := []string{head}
	for len(queue) > 0 {
		next := 0
		for i := 1; i < len(queue); i++ {
			if s.when(queue[i]).After(s.when(queue[next])) {
				next = i
			}
		}
		sha := queue[next]
		queue = slices.Delete(queue, next, next+1)
		for _, p := range s.passBlame(sha, lines) {
			if !slices.Contains(queue, p) {
				queue = append(queue, p)
			}
		}
	}
	return blameRanges(lines)
}

// passBlame passes the lines a commit is suspected of to its parents, and
// names the parents that took any.
func (s *Store) passBlame(sha string, lines []blameLine) []string {
	c := s.commits[sha]
	byPath := map[string][]int{}
	var paths []string
	for i, l := range lines {
		if l.suspect == sha {
			if _, ok := byPath[l.path]; !ok {
				paths = append(paths, l.path)
			}
			byPath[l.path] = append(byPath[l.path], i)
		}
	}
	var took []string
	for _, path := range paths {
		for _, p := range s.passPath(c, path, byPath[path], lines) {
			if !slices.Contains(took, p) {
				took = append(took, p)
			}
		}
	}
	return took
}

// passPath passes the pending lines of one of a commit's files to the
// parents that have them, and names the parents that took any.
func (s *Store) passPath(c *Commit, path string, pending []int, lines []blameLine) []string {
	origins := s.origins(c, path)
	// A parent with the same file takes the whole of it.
	for _, o := range origins {
		if o.content == c.Files[path] {
			for _, i := range pending {
				lines[i].suspect, lines[i].path = o.sha, o.path
			}
			return []string{o.sha}
		}
	}
	mine := Lines(c.Files[path])
	var took []string
	for _, o := range origins {
		if len(pending) == 0 {
			break
		}
		moved := unchangedLines(Lines(o.content), mine)
		var left []int
		for _, i := range pending {
			if to, ok := moved[lines[i].line]; ok {
				lines[i] = blameLine{suspect: o.sha, path: o.path, line: to}
			} else {
				left = append(left, i)
			}
		}
		if len(left) < len(pending) {
			took = append(took, o.sha)
		}
		pending = left
	}
	return took
}

// origin is a parent's version of a file a commit has.
type origin struct{ sha, path, content string }

// origins are a commit's parents that have its file at path, or had it at
// another path that the commit renamed, in the parents' order.
func (s *Store) origins(c *Commit, path string) []origin {
	var out []origin
	for _, p := range c.Parents {
		pc, ok := s.commits[p]
		if !ok {
			continue
		}
		if content, ok := pc.Files[path]; ok {
			out = append(out, origin{sha: p, path: path, content: content})
			continue
		}
		for _, d := range diffTrees(sideOf(pc), sideOf(c), 0) {
			if d.Status == Renamed && d.Path == path {
				out = append(out, origin{sha: p, path: d.PreviousPath, content: pc.Files[d.PreviousPath]})
				break
			}
		}
	}
	return out
}

// unchangedLines maps each line of b that the diff from a leaves alone to
// its line in a.
func unchangedLines(a, b []string) map[int]int {
	out := map[int]int{}
	i, j := 0, 0
	for _, ch := range xdiff(a, b) {
		for ; j < ch.i2; i, j = i+1, j+1 {
			out[j] = i
		}
		i, j = ch.i1+ch.chg1, ch.i2+ch.chg2
	}
	for ; j < len(b); i, j = i+1, j+1 {
		out[j] = i
	}
	return out
}

// blameRanges groups the blamed lines into runs that one commit has, one
// after another, in its own version too.
func blameRanges(lines []blameLine) []BlameRange {
	var out []BlameRange
	for i, l := range lines {
		if n := len(out); n > 0 {
			prev := lines[i-1]
			if prev.suspect == l.suspect && prev.path == l.path && prev.line+1 == l.line {
				out[n-1].EndingLine = i + 1
				continue
			}
		}
		out = append(out, BlameRange{Commit: l.suspect, StartingLine: i + 1, EndingLine: i + 1})
	}
	return out
}
