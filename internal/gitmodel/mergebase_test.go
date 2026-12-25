package gitmodel_test

import (
	"bytes"
	"maps"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitrepo"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The merge oracle's cases of criss-crosses, whose merge base is a merge of
// its own, and the conflicts such a base holds.

// baseOnly is a merge that shows the merge base of Ours and Theirs. git never
// gives a virtual base, so: a child of Ours has the base the twin makes for
// its tree, and a child of Theirs shares nothing with it. If git's base is the
// same, byte for byte, only theirs changed anything and the merge is theirs.
// A file git's base has otherwise is changed on one side and deleted on the
// other, and one the twin's doesn't have meets a file put there for it.
func (c mergeCase) baseOnly() mergeCase {
	s, commits := c.build()
	files, modes := s.MergeBaseTree(commits[c.Ours], commits[c.Theirs])
	names := map[string]bool{}
	for _, hc := range c.Commits {
		for p := range hc.Files {
			for _, name := range []string{p, p + "~Temporary merge branch 1", p + "~Temporary merge branch 2"} {
				if _, ok := files[name]; !ok {
					names[name] = true
				}
			}
		}
	}
	var other histCommit
	for _, p := range slices.Sorted(maps.Keys(names)) {
		put(&other, p, "only at "+p+"\n", "")
	}
	out := c.clone()
	at := len(out.Commits)
	out.Commits = append(out.Commits,
		histCommit{Parents: []int{c.Ours}, Files: files, Modes: modes, At: at},
		histCommit{Parents: []int{c.Theirs}, Files: other.Files, At: at})
	out.Ours, out.Theirs, out.BaseOnly = at, at+1, false
	return out
}

// randomCrissCross is a history of two or three lines of work, each merged
// into every other in an order of its own, sometimes twice over, so that the
// last commits have several best common ancestors, whose own can be several
// too. Its cases are a merge of two of the lines, both ways round, and each
// one's base alone.
func randomCrissCross(r *rng.Source) []mergeCase {
	m := &historyMaker{r: r}
	path, edit := randomPath, editTree
	if r.IntN(2) == 0 {
		path, edit = movePath, moveFiles
	}
	var root histCommit
	for range 2 + r.IntN(6) {
		put(&root, path(r), randomFile(r), "")
	}
	m.h = []histCommit{root}
	work := func(on int) int {
		m.add([]int{on}, m.h[on].Files, m.h[on].Modes, 0)
		for range 1 + r.IntN(3) {
			edit(r, &m.h[len(m.h)-1])
		}
		return len(m.h) - 1
	}
	tips := make([]int, 2+r.IntN(4)/3)
	for i := range tips {
		tips[i] = work(0)
	}
	for range 1 + r.IntN(3) {
		merged := slices.Clone(tips)
		for i := range tips {
			for j := 1; j < len(tips); j++ {
				if m.merge(merged[i], tips[(i+j)%len(tips)]) {
					merged[i] = len(m.h) - 1
				}
			}
		}
		for i := range tips {
			if tips[i] = merged[i]; r.IntN(3) > 0 {
				tips[i] = work(tips[i])
			}
		}
	}
	coarse := []int{1, 1, 200, 10000}[r.IntN(4)]
	for i := range m.h {
		m.h[i].At /= coarse // often as old as each other
		if len(m.h[i].Modes) == 0 {
			m.h[i].Modes = nil
		}
	}
	pairs := [][2]int{{tips[0], tips[1]}, {tips[1], tips[0]}}
	out := make([]mergeCase, 0, 2*len(pairs))
	for _, pair := range pairs {
		c := mergeCase{Commits: m.h, Ours: pair[0], Theirs: pair[1]}
		out = append(out, c)
		c.BaseOnly = true
		out = append(out, c)
	}
	return out
}

// crossed is a history whose last two commits have the two before the merges
// for best common ancestors: a root, two children of it, and each merged into
// the other. Its case is the merge base alone.
func crossed(root, a, b histCommit) mergeCase { return crossedAt(2, root, a, b) }

// crossedAt is crossed with b made at a second of its own; a is made at 1.
func crossedAt(second int, root, a, b histCommit) mergeCase {
	a.Parents, a.At = []int{0}, 1
	b.Parents, b.At = []int{0}, second
	none := map[string]string{}
	return mergeCase{Ours: 3, Theirs: 4, BaseOnly: true, Commits: []histCommit{
		root, a, b,
		{Parents: []int{1, 2}, At: 3, Files: none},
		{Parents: []int{2, 1}, At: 4, Files: none},
	}}
}

// fixedCrissCrosses are what a merge base keeps of each kind of conflict.
func fixedCrissCrosses() []fixedMergeCase {
	tree := func(files ...string) histCommit {
		hc := histCommit{Files: map[string]string{}}
		for pair := range slices.Chunk(files, 2) {
			hc.Files[pair[0]] = pair[1]
		}
		return hc
	}
	link := func(hc histCommit, p string) histCommit {
		hc.Modes = map[string]gitmodel.Mode{p: gitmodel.ModeSymlink}
		return hc
	}
	at := func(second int, hc histCommit, parents ...int) histCommit {
		hc.At, hc.Parents = second, parents
		return hc
	}
	const inner = "<<<<<<<<<<< Temporary merge branch 1\n1\n===========\n2\n>>>>>>>>>>> Temporary merge branch 2\n"
	const long = "1\n2\n3\n4\n5\n6\n7\n8\n"
	return []fixedMergeCase{
		{name: "bases that merge cleanly", c: crossed(tree("f", long), tree("f", "a\n"+long), tree("f", long+"b\n"))},
		{name: "bases as old as each other", c: crossedAt(1, tree("f", "1\n"), tree("f", "2\n"), tree("f", "3\n"))},
		// The bases are 4, 3 and 2. The merge of the first two has a base of its
		// own with the third: 0 and 1 merged, in the order that makes inner.
		{name: "three bases as old as each other, and two below them", c: mergeCase{Ours: 5, Theirs: 6, BaseOnly: true, Commits: []histCommit{
			tree("f", "1\n"), tree("f", "2\n"),
			at(1, tree("f", "3\n"), 0, 1), at(1, tree("f", inner), 0), at(1, tree("f", inner), 1),
			at(2, tree(), 2, 3, 4), at(3, tree(), 2, 3, 4),
		}}},
		{name: "bases that change a line two ways", c: crossed(tree("f", "1\n"), tree("f", "2\n"), tree("f", "3\n"))},
		{name: "bases that add a file two ways", c: crossed(tree(), tree("f", "2\n"), tree("f", "3"))},
		{name: "a base that changes a file the other deletes", c: crossed(tree("f", "1\n"), tree("f", "2\n"), tree())},
		{name: "bases that change a binary file", c: crossed(tree("f", "\x001"), tree("f", "\x002"), tree("f", "\x003"))},
		{name: "bases that add a binary file two ways", c: crossed(tree(), tree("f", "\x002"), tree("f", "\x003"))},
		{name: "bases that add a symbolic link two ways", c: crossed(tree("g", ""), link(tree("f", "a", "g", ""), "f"), link(tree("f", "b", "g", ""), "f"))},
		{name: "bases that make a file and a symbolic link", c: crossed(tree("f", "1\n"), tree("f", "2\n"), link(tree("f", "b"), "f"))},
		{name: "a base with a file where the other has a directory", c: crossed(tree("g", ""), tree("d", "1\n", "g", ""), tree("d/x", "2\n", "g", ""))},
		{name: "a base with a directory where the other has a file", c: crossed(tree("g", ""), tree("d/x", "2\n", "g", ""), tree("d", "1\n", "g", ""))},
		{name: "a file moved out of a directory's way to a name that is taken", c: crossed(tree("g", ""),
			tree("d", "1\n", "d~Temporary merge branch 1", "2\n"), tree("d/x", "3\n", "g", ""))},
		{name: "a base that renames a file both change", c: crossed(tree("f", long), tree("g", "a\n"+long), tree("f", "b\n"+long))},
		{name: "bases that rename a file to two names and change it", c: crossed(tree("f", long), tree("g", "a\n"+long), tree("h", "b\n"+long))},
		{name: "a base that renames and changes a file, onto one the other adds", c: crossed(tree("f", long), tree("g", "a\n"+long), tree("f", "b\n"+long, "g", "c\n"))},
		{name: "a base that renames a directory the other adds a file in", c: crossed(tree("d/x", long), tree("n/x", long), tree("d/x", long, "d/y", "new\n"))},
	}
}

// gitConflicts merges many files at once, three versions of each (its base,
// ours, theirs): each as git leaves it in the tree of a merge with no
// worktree, and the names git put on the sides' markers, the two commits.
func (g gitMerger) gitConflicts(t *testing.T, versions [][3]string) (merged []string, ours, theirs string) {
	t.Helper()
	dir := t.TempDir()
	c := mergeCase{Commits: []histCommit{{}, {Parents: []int{0}, At: 1}, {Parents: []int{0}, At: 2}}}
	for side := range c.Commits {
		files := map[string]string{}
		for i, v := range versions {
			files[strconv.Itoa(i)] = v[side]
		}
		c.Commits[side].Files = files
	}
	_, commits := c.build()
	if err := gitrepo.Write(dir, gitrepo.Snapshot{Head: "main", Commits: commits}); err != nil {
		t.Fatal(err)
	}
	ours, theirs = commits[1].SHA, commits[2].SHA
	tree := g.mergeTrees(t, dir, [][2]string{{ours, theirs}})[0].written
	var wanted strings.Builder
	for i := range versions {
		wanted.WriteString(tree + ":" + strconv.Itoa(i) + "\n")
	}
	cmd := exec.CommandContext(t.Context(), "git", "--git-dir="+dir, "cat-file", "--batch") //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Env = gitEnv(dir)
	cmd.Stdin = strings.NewReader(wanted.String())
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git cat-file: %v", err)
	}
	for range versions {
		header, rest, _ := bytes.Cut(out, []byte("\n"))
		fields := strings.Fields(string(header))
		size, err := strconv.Atoi(fields[len(fields)-1])
		if err != nil {
			t.Fatalf("git cat-file: %q", header)
		}
		merged = append(merged, string(rest[:size]))
		out = rest[size+1:]
	}
	return merged, ours, theirs
}

// The text of a conflict, against the one git writes in a merge's tree, on
// random versions of a file: half of them full of repeated lines, and a
// quarter of the rest with nothing for a base, or all with CRLF line ends.
func TestConflictMarkersMatchGit(t *testing.T) {
	t.Parallel()
	g := requireMergeTree(t)
	requireHistogram(t)
	r := rng.New(20261225)
	versions := make([][3]string, envNumber(t, "TWIN_CONFLICTS", 400))
	for i := range versions {
		base := randomFile(r)
		if i%2 == 1 {
			base = repetitive(r, 60)
		}
		v := [3]string{base, rework(r, base), rework(r, base)}
		switch r.IntN(8) {
		case 0:
			v[0] = ""
		case 1:
			for j := range v {
				if r.IntN(4) > 0 {
					v[j] = strings.ReplaceAll(strings.ReplaceAll(v[j], "\r\n", "\n"), "\n", "\r\n")
				}
			}
		}
		versions[i] = v
	}
	merged, ours, theirs := g.gitConflicts(t, versions)
	conflicts, wrong := 0, 0
	for i, v := range versions {
		if v[0] == v[1] || v[0] == v[2] {
			continue // no line merge
		}
		got, clean := gitmodel.MergeMarked(v[0], v[1], v[2], 7, ours, theirs)
		if !clean {
			conflicts++
		}
		if got == merged[i] {
			continue
		}
		if wrong++; wrong <= 3 {
			t.Errorf("case %d:\nbase %q\nours %q\ntheirs %q\ntwin:\n%q\ngit:\n%q", i, v[0], v[1], v[2], got, merged[i])
		}
	}
	t.Logf("%d merges, %d conflicts, %d wrong", len(versions), conflicts, wrong)
	if conflicts < len(versions)/2 {
		t.Errorf("too few conflicts: %d of %d", conflicts, len(versions))
	}
}
