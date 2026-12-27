package gitmodel

import (
	"maps"
	"slices"
	"strings"
)

// Log lists the commits reachable from head, newest first, as `git log`
// walks them (card 109): a queue ordered by committer date, newest first,
// that starts with head and takes in each shown commit's parents; commits
// with the same date leave it in the order they joined (git's
// commit_list_insert_by_date). The tip comes first whatever its date
// (captured git-rest 309: a tip committed in 2021 over a parent of 2026).
//
// With a path, it is `git log -- path` under git's default history
// simplification: a commit is shown only if the path (a file, or a
// directory and everything under it) differs from every parent, a root
// commit only if it has the path, and a merge that leaves the path as one
// of its parents had it is followed down that parent alone.
func (s *Store) Log(head, path string) []string {
	if _, ok := s.Commit(head); !ok {
		return nil
	}
	var out []string
	seen := map[string]bool{head: true}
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
		c := s.at(sha)
		follow, shown := c.Parents, true
		if path != "" {
			follow, shown = s.simplify(c, path)
		}
		if shown {
			out = append(out, sha)
		}
		for _, p := range follow {
			if _, ok := s.Commit(p); ok && !seen[p] {
				seen[p] = true
				queue = append(queue, p)
			}
		}
	}
	return out
}

// simplify is git's default history simplification of a commit for a path:
// the parents to follow, and whether the commit is shown.
func (s *Store) simplify(c *Commit, path string) (follow []string, shown bool) {
	mine := pathEntries(c, path)
	if len(c.Parents) == 0 {
		return nil, len(mine) > 0
	}
	for _, p := range c.Parents {
		if pc, ok := s.Commit(p); ok && maps.Equal(mine, pathEntries(pc, path)) {
			return []string{p}, false
		}
	}
	return c.Parents, true
}

// pathEntries are the files of a commit's tree at a path, or under it as a
// directory, each with its mode and content.
func pathEntries(c *Commit, path string) map[string]string {
	path = strings.Trim(path, "/")
	out := map[string]string{}
	for p, content := range c.Files {
		if p == path || strings.HasPrefix(p, path+"/") {
			out[p] = string(c.ModeOf(p)) + "\x00" + content
		}
	}
	return out
}

// ShowDiff is the changes a commit makes to its first parent's tree, or to
// the empty tree for a root commit: `git show`'s files, which GitHub's
// commit lists (believed for a merge: git's combined diff is not what
// GitHub shows, and the first parent is).
func (s *Store) ShowDiff(sha string) []FileDiff {
	c, ok := s.Commit(sha)
	if !ok {
		return nil
	}
	return s.DiffRange(firstParent(c), sha)
}

// ShowText is a commit's diff as text against its first parent (`git diff
// parent sha`), and its patch (`git format-patch -1`).
func (s *Store) ShowText(sha string) string {
	c, ok := s.Commit(sha)
	if !ok {
		return ""
	}
	return s.Diff(firstParent(c), sha)
}

func firstParent(c *Commit) string {
	if len(c.Parents) == 0 {
		return ""
	}
	return c.Parents[0]
}

// Abbreviated is the commit a hexadecimal prefix of at least four digits
// names, as git reads an abbreviated SHA; false if none does or more than one
// does.
func (s *Store) Abbreviated(prefix string) (*Commit, bool) {
	if len(prefix) < 4 || len(prefix) >= 40 || strings.Trim(strings.ToLower(prefix), "0123456789abcdef") != "" {
		return nil, false
	}
	prefix = strings.ToLower(prefix)
	s.find(prefix)
	var found *Commit
	for sha, c := range s.commits.all {
		if strings.HasPrefix(sha, prefix) {
			if found != nil {
				return nil, false
			}
			found = c
		}
	}
	return found, found != nil
}
