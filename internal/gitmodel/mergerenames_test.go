package gitmodel_test

import (
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The merge oracle's cases of renames: trees whose sides move files and
// directories about, and the fixed cases.

// movePath is a path for the trees that move files about: few directories,
// some inside others, and few names in each.
func movePath(r *rng.Source) string {
	dirs := []string{"", "d/", "d/s/", "d/s/t/", "n/", "n/s/", "m/", "m/d/s/", "s/"}
	return dirs[r.IntN(len(dirs))] + []string{"v", "w", "x", "y", "z"}[r.IntN(5)]
}

// moveFiles makes one change of the kind rename detection turns on: a whole
// directory moved, or part of it, a file moved, a file added or edited.
func moveFiles(r *rng.Source, hc *histCommit) {
	existing := slices.Sorted(maps.Keys(hc.Files))
	if len(existing) == 0 {
		put(hc, movePath(r), randomFile(r), "")
		return
	}
	from := existing[r.IntN(len(existing))]
	move := func(from, to string, edits int) {
		content, mode := hc.Files[from], hc.Modes[from]
		for range edits {
			content = edited(r, content, mode)
		}
		remove(hc, from)
		put(hc, to, content, mode)
	}
	dirOf := func(p string) string { return p[:strings.LastIndexByte(p, '/')+1] }
	switch k := r.IntN(12); {
	case k < 5 && dirOf(from) != "":
		dir, to, all := dirOf(from), dirOf(movePath(r)), r.IntN(3) > 0
		for _, p := range existing {
			if rest, ok := strings.CutPrefix(p, dir); ok && (all || r.IntN(3) > 0) {
				move(p, to+rest, r.IntN(2))
			}
		}
	case k < 7:
		move(from, movePath(r), r.IntN(3))
	case k < 8:
		remove(hc, from)
	case k < 9:
		hc.Files[from] = edited(r, hc.Files[from], hc.Modes[from])
	case k < 10: // a file the tree has already, or nearly
		put(hc, movePath(r), editFile(r, hc.Files[from]), "")
	default: // a file beside another, or in a new directory
		put(hc, dirOf(from)+movePath(r), randomFile(r), "")
	}
}

// randomMoveCase is a base with many files and two sides that move them.
func randomMoveCase(r *rng.Source, pins bool) mergeCase {
	m := &historyMaker{r: r, pins: pins}
	var root histCommit
	for range 3 + r.IntN(9) {
		content := randomFile(r)
		if existing := slices.Sorted(maps.Keys(root.Files)); len(existing) > 0 && r.IntN(5) == 0 {
			content = root.Files[existing[r.IntN(len(existing))]]
		}
		put(&root, movePath(r), content, "")
	}
	if pins {
		for range 1 + r.IntN(3) {
			put(&root, movePath(r), randomPin(r), gitmodel.ModeGitlink)
		}
	}
	m.h = []histCommit{root}
	for range 2 {
		m.add([]int{0}, root.Files, root.Modes, 0)
		hc := &m.h[len(m.h)-1]
		for range 1 + r.IntN(4) {
			m.edit(hc, moveFiles, movePath)
		}
	}
	return mergeCase{Commits: m.h, Ours: 1, Theirs: 2}
}

// fixedRenameCases are fixedMergeCases that renames decide.
func fixedRenameCases() []fixedMergeCase {
	long := strings.Repeat("long ", 24) + "8\n"
	return []fixedMergeCase{
		{name: "a file renamed on one side and changed on the other", c: mergeCase{Ours: 2, Theirs: 1, Commits: []histCommit{
			{At: 0, Files: map[string]string{"n/x": "moved\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"d": "moved\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"n/x": ""}},
		}}},
		{name: "a file renamed into a directory where the other side deleted it and has a file", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"n/x": "moved\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"d/x": "moved\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d": ""}},
		}}},
		{name: "a file renamed on one side and made a symbolic link on the other", c: mergeCase{Ours: 2, Theirs: 1, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": "moved\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"f": "x"}, Modes: map[string]gitmodel.Mode{"f": gitmodel.ModeSymlink}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"g": "moved\n"}},
		}}},
		{name: "one file renamed to two names", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": "moved\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"g": "moved\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"h": "moved\n"}},
		}}},
		{name: "two files renamed to one name", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": "one\n", "g": "two\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"g": "two\n", "h": "one\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"f": "one\n", "h": "two\n"}},
		}}},
		{name: "a symbolic link renamed onto a file of a side that made the old name a file", c: mergeCase{Ours: 2, Theirs: 1, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": "b"}, Modes: map[string]gitmodel.Mode{"f": gitmodel.ModeSymlink}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"g": "b", "h": ""}, Modes: map[string]gitmodel.Mode{"g": gitmodel.ModeSymlink}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"f": "", "g": "", "h": "\x00bin\n"}},
		}}},
		// z goes to s/y, not to the t/z of its own name: the other z removed,
		// which no rename matters to, makes the name not unique.
		{name: "a name that an unwanted source shares", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/z": "a\nb\nc one\nd two\ne three\n", "z": "other\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"s/y": "a\nb\nd two\ne three\nc one\n", "t/z": "a\nb\nc one\nd two\nx\ne three\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d/z": "a\nb\nc one\nd two\ne four\n", "z": "other\n"}},
		}}},
		{name: "a file renamed and changed on one side, emptied on the other, and added alike by both at its new name", class: classMarkers, c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d": "one\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"e": "}\none\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d": "", "e": "}\none\n"}},
		}}},
		{name: "the same, in a merge with a conflict of its own", class: classMarkers, c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"a": "1\n", "d": "one\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"a": "2\n", "e": "}\none\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"a": "3\n", "d": "", "e": "}\none\n"}},
		}}},
		{name: "a file renamed and changed on one side, changed on the other, which added an empty file at its new name", class: classMarkers, c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"x": "}\n" + long + "}\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"d/s/x": "", "x": "}\n}\n}\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d/s/x": long}},
		}}},
	}
}

// fixedDirRenameCases are fixedMergeCases that directory renames decide.
func fixedDirRenameCases() []fixedMergeCase {
	return []fixedMergeCase{
		{name: "two files a directory rename would put at one path", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/s/x": "one\n", "d/v": "two\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"d/s/x": "one\n", "d/s/y": "", "d/v": "two\n", "d/y": ""}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"n/v": "two\n", "n/x": "one\n"}},
		}}},
		{name: "a file added in a directory the other side renamed", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/x": "moved\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"n/x": "moved\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d/x": "moved\n", "d/y": "new\n"}},
		}}},
		{name: "a directory rename onto the same file the other side has", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/x": "moved\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"n/x": "moved\n", "n/y": "new\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d/x": "moved\n", "d/y": "new\n"}},
		}}},
		{name: "a directory rename of a file to where the other side's directory rename came from", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"m/x": "one\ntwo\n", "n/s/w": "three\n", "n/z": "four\nfive\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"n/s/d/s/w": "", "n/s/w": "three\n", "n/s/x": "one\ntwo\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"m/d/s/w": "three\n", "m/x": "one\ntwo\n", "m/z": "four\nfive\n"}},
		}}},
		{name: "a directory whose files went to two places, one each, with a file added in it", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/s/x": "one\n", "d/s/y": "two\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"n/y": "two\n", "x": "one\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d/s/w": "", "d/s/x": "one\n", "d/s/y": "two\n"}},
		}}},
		// git asks where a directory went only if a file was added in it, not
		// in a new directory below: d/s/y stays.
		{name: "a new directory in a directory the other side renamed", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/x": "one\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"d/s/y": "new\n", "d/x": "one\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"n/x": "one\n"}},
		}}},
		// z has two new names. d's other files went to p and to q, one each:
		// git's hash map gives q first, so z went there too, though p/z is
		// more alike.
		{name: "a name that isn't unique follows its directory, a tie by git's hash order", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"p/k": "", "q/k": "", "d/x": "one\n", "d/y": "two\n", "d/z": "1\n2\n3\n4\n5\n6\n7\n8\n9\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"p/k": "", "q/k": "", "p/x": "one\n", "p/z": "1\n2\n3\n4\n5\n6\n7\n8\n9\n0\n", "q/y": "two\n", "q/z": "1\n2\n3\n4\n5\n6\n7\n8\n9\n0\n0\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"p/k": "k\n", "q/k": "k\n", "d/x": "one\n", "d/y": "two\n", "d/z": "first\n2\n3\n4\n5\n6\n7\n8\n9\n"}},
		}}},
	}
}
