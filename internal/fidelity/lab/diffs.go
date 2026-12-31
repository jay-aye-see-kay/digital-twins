package lab

import (
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const diffsChapter = "diffs"

// dec1 is a moment in the hour of the diff captures, 08:00 UTC on
// 2026-12-01.
func dec1(minute, second int) time.Time {
	return time.Date(2026, time.December, 1, 8, minute, second, 0, time.UTC)
}

// diffFiles turn the before tree into after as the capture does: every file
// of after written (a blob each, changed or not), and each file only in
// before deleted, in path order.
func diffFiles(before, after map[string]string) (map[string][]byte, []string) {
	files := map[string][]byte{}
	for p, content := range after {
		files[p] = []byte(content)
	}
	var gone []string
	for _, p := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[p]; !ok {
			gone = append(gone, p)
		}
	}
	return files, gone
}

// diffTimes are when GitHub made each part of a diff capture: the base and
// head commits (their author dates), their branches, the pull request, and
// its closing. run is the capture's timestamp, in its branch names.
type diffTimes struct {
	run                                                      string
	baseCommit, baseRef, headCommit, headRef, opened, closed time.Time
}

// diffChapter is a diff capture's acts: alpha makes the base and the head
// as one commit each through the Git Data API (blobs, a tree, a commit, a
// branch: so the commit is dated before its branch exists, and in alpha's
// zone), opens a pull request between them, and closes it. Every write of
// those two acts is a Git Data write's, which the replay makes itself.
func diffChapter(scenario string, trees [2]map[string]string, number int, t diffTimes, extra ...act) []act {
	base := "capture/" + scenario + "-base-" + t.run
	head := "capture/" + scenario + "-head-" + t.run
	a := func(w *story.World) *story.RepoRef { return w.Repo(SandboxA) }
	acts := make([]act, 0, 5+len(extra))
	acts = append(acts, []act{
		{t.baseRef, func(w *story.World) {
			files, gone := diffFiles(nil, trees[0])
			a(w).By(Alpha).GitDataCommit(base, "main", "Add the "+scenario+" base", t.baseCommit.In(melbourne), files, gone)
		}},
		{t.headRef, func(w *story.World) {
			files, gone := diffFiles(trees[0], trees[1])
			a(w).By(Alpha).GitDataCommit(head, base, "Change the "+scenario, t.headCommit.In(melbourne), files, gone)
		}},
		{t.opened, func(w *story.World) {
			a(w).OpenPR(Alpha, "Capture: "+scenario).Head(head).Base(base).Body("Opened by the capture script.").Number()
		}},
		{t.closed, func(w *story.World) { a(w).PR(number).By(Alpha).Close() }},
	}...)
	return append(acts, extra...)
}

// diffs is captures/20261201T082010Z-diffs (sandbox-a #7): the changed files
// of DiffBase and DiffHead, then bravo's review with three comments.
func diffs() []act {
	review := act{dec1(21, 23), func(w *story.World) {
		w.Repo(SandboxA).PR(7).By(Bravo).ReviewComment("",
			story.Inline("diffs/code.go", 21, "On the first hunk."),
			story.Inline("diffs/code.go", 49, "On the last hunk."),
			story.Inline("diffs/crlf.txt", 4, "On a CRLF line."))
	}}
	return diffChapter("diffs", [2]map[string]string{DiffBase(), DiffHead()}, 7, diffTimes{
		run:        "20261201T082010Z",
		baseCommit: dec1(20, 26), baseRef: dec1(20, 28),
		headCommit: dec1(20, 55), headRef: dec1(20, 56),
		opened: dec1(20, 59), closed: dec1(21, 32),
	}, review)
}

// diffLines is captures/20261201T082222Z-diff-lines (sandbox-a #8): added and
// rewritten files either side of GitHub's 3000-line cap on patches.
func diffLines() []act {
	return diffChapter("diff-lines", [2]map[string]string{DiffLinesBase(), DiffLinesHead()}, 8, diffTimes{
		run:        "20261201T082222Z",
		baseCommit: dec1(22, 30), baseRef: dec1(22, 32),
		headCommit: dec1(22, 50), headRef: dec1(22, 52),
		opened: dec1(22, 55), closed: dec1(23, 18),
	})
}
