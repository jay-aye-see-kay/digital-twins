package gitmodel_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The merge oracle's cases of submodules. Their commits are in no repository
// here, as they are in no bare one: what git answers without them is
// the rule.

// pin is a commit a submodule can be at.
func pin(n int) string { return strings.Repeat(strconv.Itoa(1+n), 40) }

// randomPin is one of a few, so that sides agree and submodules look renamed.
func randomPin(r *rng.Source) string { return pin(r.IntN(4)) }

// edited is a path's content changed: a file's lines, or a submodule's commit.
func edited(r *rng.Source, content string, mode gitmodel.Mode) string {
	if mode == gitmodel.ModeGitlink {
		return randomPin(r)
	}
	return editFile(r, content)
}

// editSubmodule makes one change to a submodule: a new one, maybe where there
// was a file or a directory, or one moved to another commit, removed, renamed
// or made a file (maybe one that holds the commit's ID) or a directory.
func editSubmodule(r *rng.Source, hc *histCommit, path func(*rng.Source) string) {
	at := slices.DeleteFunc(slices.Sorted(maps.Keys(hc.Files)), func(p string) bool { return hc.Modes[p] != gitmodel.ModeGitlink })
	if len(at) == 0 || r.IntN(4) == 0 {
		put(hc, path(r), randomPin(r), gitmodel.ModeGitlink)
		return
	}
	p := at[r.IntN(len(at))]
	commit := hc.Files[p]
	switch k := r.IntN(10); {
	case k < 5:
		hc.Files[p] = randomPin(r)
	case k < 6:
		remove(hc, p)
	case k < 7:
		remove(hc, p)
		put(hc, path(r), commit, gitmodel.ModeGitlink)
	case k < 8:
		put(hc, p, randomFile(r), "")
	case k < 9:
		put(hc, p, commit, []gitmodel.Mode{gitmodel.ModeFile, gitmodel.ModeSymlink}[r.IntN(2)])
	default:
		put(hc, p+"/x", randomFile(r), "")
	}
}

// treeOf is a commit's tree: paths, and what each has.
func treeOf(at map[string]thing) histCommit {
	var hc histCommit
	for _, p := range slices.Sorted(maps.Keys(at)) {
		put(&hc, p, at[p].content, at[p].mode)
	}
	return hc
}

// thing is what a path has.
type thing struct {
	content string
	mode    gitmodel.Mode
}

func submoduleAt(n int) thing { return thing{pin(n), gitmodel.ModeGitlink} }
func aFile(s string) thing    { return thing{content: s} }

// threeWay is a merge of two children of one commit.
func threeWay(base, ours, theirs map[string]thing) mergeCase {
	c := mergeCase{Commits: []histCommit{treeOf(base), treeOf(ours), treeOf(theirs)}, Ours: 1, Theirs: 2}
	for i := 1; i < len(c.Commits); i++ {
		c.Commits[i].Parents, c.Commits[i].At = []int{0}, i
	}
	return c
}

// TestSubmoduleMerges is what a merge makes of a submodule, in the twin and in
// git: want is the merged tree, nil for one that conflicts.
func TestSubmoduleMerges(t *testing.T) {
	t.Parallel()
	type tree = map[string]thing
	at := func(n int) tree { return tree{"m": submoduleAt(n)} }
	file := func(s string) tree { return tree{"m": aFile(s)} }
	dir := func(s string) tree { return tree{"m/x": aFile(s)} }
	none := tree{}
	cases := []struct {
		name               string
		base, ours, theirs tree
		want               tree
		conflicts          []string
	}{
		{name: "pinned alike", base: at(0), ours: at(0), theirs: at(0), want: at(0)},
		{name: "moved by one side", base: at(0), ours: at(0), theirs: at(1), want: at(1)},
		{name: "moved by both alike", base: at(0), ours: at(1), theirs: at(1), want: at(1)},
		{name: "moved by both differently", base: at(0), ours: at(1), theirs: at(2), conflicts: []string{"m"}},
		{name: "added by one", base: none, ours: none, theirs: at(1), want: at(1)},
		{name: "added by both alike", base: none, ours: at(1), theirs: at(1), want: at(1)},
		{name: "added by both differently", base: none, ours: at(1), theirs: at(2), conflicts: []string{"m"}},
		{name: "removed by one and left by the other", base: at(0), ours: none, theirs: at(0), want: none},
		{name: "removed by one and moved by the other", base: at(0), ours: none, theirs: at(1), conflicts: []string{"m"}},
		{name: "turned into a file", base: at(0), ours: at(0), theirs: file("1\n"), want: file("1\n")},
		{name: "turned into a file and moved", base: at(0), ours: at(1), theirs: file("1\n"), conflicts: []string{"m"}},
		{name: "turned into two files", base: at(0), ours: file("1\n"), theirs: file("2\n"), conflicts: []string{"m"}},
		{name: "turned into a file that holds the commit's ID, and another", base: at(0), ours: file(pin(0)), theirs: file("2\n"), conflicts: []string{"m"}},
		{name: "turned into a directory", base: at(0), ours: at(0), theirs: dir("1\n"), want: dir("1\n")},
		{name: "turned into a directory and moved", base: at(0), ours: at(1), theirs: dir("1\n"), conflicts: []string{"m"}},
		{name: "turned from a file", base: file("1\n"), ours: file("1\n"), theirs: at(1), want: at(1)},
		{name: "turned from a file the other side changed", base: file("1\n"), ours: file("2\n"), theirs: at(1), conflicts: []string{"m"}},
		{name: "turned from a file by both, differently", base: file(pin(1)), ours: at(1), theirs: at(2), conflicts: []string{"m"}},
		{name: "turned from a directory", base: dir("1\n"), ours: dir("1\n"), theirs: at(1), want: at(1)},
		{name: "turned from a directory the other side changed", base: dir("1\n"), ours: dir("2\n"), theirs: at(1), conflicts: []string{"m", "m/x"}},
		{name: "added where the other side adds a file", base: none, ours: file("1\n"), theirs: at(1), conflicts: []string{"m"}},
		{name: "added where the other side adds a directory", base: none, ours: dir("1\n"), theirs: at(1), conflicts: []string{"m"}},
		{name: "renamed by one and moved by the other", base: at(0), ours: tree{"n": submoduleAt(0)}, theirs: at(1), want: tree{"n": submoduleAt(1)}},
	}
	merges := make([]mergeCase, 0, 2*len(cases))
	for _, c := range cases {
		merges = append(merges, threeWay(c.base, c.ours, c.theirs), threeWay(c.base, c.theirs, c.ours))
	}
	for i, v := range requireMergeTree(t).judge(t, merges) {
		c := cases[i/2]
		want := mergeAnswer{Conflicts: c.conflicts}
		if c.want != nil {
			_, merged := mergeCase{Commits: []histCommit{treeOf(c.want)}}.build()
			want.Tree = merged[0].Tree
		}
		if !v.twin.equal(want) || !v.git.equal(want) {
			t.Errorf("%s, sides swapped %t: want %s\n%s", c.name, i%2 == 1, want, v)
		}
	}
}

// TestSubmoduleMergesMatchGit is every merge of one path where the base and
// each side have a submodule at one of a few commits, a file or a symbolic
// link (two hold a commit's ID), a directory or nothing; and what an inner
// merge, a criss-cross's base, makes of the same.
func TestSubmoduleMergesMatchGit(t *testing.T) {
	t.Parallel()
	kinds := []map[string]thing{
		{"m": submoduleAt(0)}, {"m": submoduleAt(1)}, {"m": submoduleAt(2)},
		{"m": aFile(pin(0))}, {"m": aFile("")}, {"m": {pin(0), gitmodel.ModeSymlink}},
		{"m/x": aFile("")}, {},
	}
	var cases []mergeCase
	for _, base := range kinds {
		for _, ours := range kinds {
			for _, theirs := range kinds {
				if !hasSubmodule(base) && !hasSubmodule(ours) && !hasSubmodule(theirs) {
					continue // no submodule: the other cases' business
				}
				cases = append(cases, threeWay(base, ours, theirs), crossed(treeOf(base), treeOf(ours), treeOf(theirs)))
			}
		}
	}
	wrong := 0
	for i, v := range requireMergeTree(t).judge(t, cases) {
		if v.class == "" {
			continue
		}
		if wrong++; wrong <= 3 {
			t.Errorf("%s\n%s\n%s", v.class, cases[i].literal(), v)
		}
	}
	t.Logf("%d merges, %d wrong", len(cases), wrong)
}

func hasSubmodule(tree map[string]thing) bool { return tree["m"].mode == gitmodel.ModeGitlink }

// fixedSubmoduleCases are fixedMergeCases of a submodule renamed, and the
// differences its random cases found.
func fixedSubmoduleCases() []fixedMergeCase {
	type tree = map[string]thing
	link := thing{"a", gitmodel.ModeSymlink}
	return []fixedMergeCase{
		{name: "a submodule renamed on one side, moved on the other, which has one at its new name", c: threeWay(
			tree{"m": submoduleAt(0)}, tree{"n": submoduleAt(0)}, tree{"m": submoduleAt(1), "n": submoduleAt(2)})},
		{name: "a submodule renamed to two names", c: threeWay(
			tree{"m": submoduleAt(0)}, tree{"n": submoduleAt(0)}, tree{"o": submoduleAt(0)})},
		{name: "a submodule renamed on one side and made a symbolic link on the other", c: threeWay(
			tree{"m": submoduleAt(0)}, tree{"n": submoduleAt(0)}, tree{"m": link})},
		{name: "a submodule renamed on one side, and made a symbolic link on the other, which has the same one at its new name", class: classAborts, c: threeWay(
			tree{"m": submoduleAt(0)}, tree{"n": submoduleAt(0)}, tree{"m": link, "n": submoduleAt(0)})},
		{name: "a symbolic link renamed on one side, and made a submodule on the other, which has the same link at its new name", class: classAborts, c: threeWay(
			tree{"m": link}, tree{"m": submoduleAt(0), "n": link}, tree{"n": link})},
		{name: "the first of those two, in a criss-cross's base", class: classAborts, c: crossed(
			treeOf(tree{"m": submoduleAt(0)}), treeOf(tree{"n": submoduleAt(0)}), treeOf(tree{"m": link, "n": submoduleAt(0)}))},
		{name: "a directory rename that moves a file into a directory of another file's name", class: classUnlisted, c: threeWay(
			tree{"d/y": aFile("one\n")},
			tree{"d/y": aFile("one\n"), "d/z": aFile(""), "d/w/x": aFile("")},
			tree{"n/y": aFile("one\n"), "n/w": aFile("")})},
		{name: "the same, where git loses the other file, which every commit has", class: classUnlisted, c: threeWay(
			tree{"n/s/z": aFile("one\n"), "n/w": submoduleAt(0), "s/w": aFile("")},
			tree{"s/s/z": aFile("one\n"), "s/w": aFile("")},
			tree{"n/s/z": aFile("one\n"), "n/w/x": aFile(""), "n/z": submoduleAt(0), "s/w": aFile("")})},
		{name: "a submodule in the way of a directory, renamed from a path the other side made a symbolic link", c: threeWay(
			tree{"d/x": submoduleAt(0), "d/y": aFile("one\n")},
			tree{"d/x": link, "d/y": aFile("two\n")},
			tree{"d": submoduleAt(0)})},
	}
}

// checkSubmoduleCoverage fails if the random cases of submodules don't merge
// enough of them. Which cases there are is TestSubmoduleMergesMatchGit's.
func checkSubmoduleCoverage(t *testing.T, seen map[string]int) {
	t.Helper()
	checkFloors(t, seen, map[string]int{
		"clean": 40, "conflict": 10, crissCrosses: 20, renamesMatter: 10,
		"CONFLICT (submodule not initialized)": 2, "CONFLICT (distinct modes)": 3, "CONFLICT (modify/delete)": 5,
	})
}
