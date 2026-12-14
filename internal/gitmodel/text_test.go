package gitmodel_test

import (
	"errors"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// A pull request's whole diff and patch are git's own output (text.go), so
// the git binary is their oracle: `git diff` and
// `git format-patch --always --no-signature`, which is what GitHub runs
// (observed on cli/cli, docs/diffs.md).

// textPaths are the files the random histories touch: names git quotes,
// names with spaces (a tab after the ---/+++ label), long ones the diffstat
// cuts, and directories renames move between.
func textPaths() []string {
	return []string{
		"a.txt", "b/c.go", "b/d.go", "docs/guide.md", "dir with space/a b.txt", "é.txt", `q"uote`, "tab\there", `back\slash`,
		"a/very/long/directory/name/that/goes/on/and/on/for/the/diffstat/to/cut/file.txt",
		"img/logo.png", "empty", "x/y/z/deep.txt", "b/e.go", "src/old/name.txt", "src/new/name.txt",
	}
}

// textMoves are moves within a directory, or between directories with the
// same name under them, which the diffstat writes with braces.
func textMoves() map[string]string {
	return map[string]string{
		"b/c.go": "b/e.go", "b/d.go": "b/e.go", "b/e.go": "b/c.go", "src/old/name.txt": "src/new/name.txt", "src/new/name.txt": "src/old/name.txt",
	}
}

// textNames are authors: plain, needing RFC 822 quotes, needing RFC 2047,
// and long enough to fold.
func textNames() []string {
	return []string{
		"Alice", "Babak K. Shandiz", "copilot-swe-agent[bot]", "Zoë Ünïcode", `Quote "Q" Person`,
		"A Person With A Very Long Name That Goes On And On Past The Width Of A Mail Header Line",
		"Ünïcode Person With A Name So Long That Its Encoded Words Must Break Across Lines Too",
	}
}

// textSubjects are first lines: short, long enough to fold, with an encoded
// word's "=?", not ASCII, with tabs and runs of spaces.
func textSubjects() []string {
	return []string{
		"Fix the thing",
		"Update licenses to generate for all GOOS/GOARCH combinations and then some more words",
		"Explain =?UTF-8?q?x?= in a subject",
		"Café au lait with a long subject that has to be encoded and broken across several lines",
		"Tabs\tand  two spaces",
		"averyveryveryveryveryveryveryveryveryveryveryveryveryveryveryveryverylongwordindeed",
		"Short",
		"a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb a bb",
	}
}

// randomMessage is a commit message: a subject (sometimes over two lines),
// sometimes leading blank lines, trailing spaces, a body of paragraphs, and
// blank lines at the end.
func randomMessage(r *rng.Source) string {
	var b strings.Builder
	if r.IntN(6) == 0 {
		b.WriteString("\n\n")
	}
	subjects := textSubjects()
	b.WriteString(subjects[r.IntN(len(subjects))])
	if r.IntN(4) == 0 {
		b.WriteString("  \n  continued on a second line")
	}
	if r.IntN(3) > 0 {
		b.WriteString("\n\n")
		for i := range 1 + r.IntN(3) {
			if i > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString([]string{"Some body text.  ", "Co-authored-by: someone <someone@example.com>", "\tindented line\nnext line", "Ünïcode in the body", "line one\n   \nline three"}[r.IntN(5)])
		}
	}
	if r.IntN(4) == 0 {
		b.WriteString("\n\n  \n")
	}
	return b.String()
}

// randomZone is UTC or a zone either side of it.
func randomZone(r *rng.Source) *time.Location {
	return []*time.Location{time.UTC, time.FixedZone("", 5*3600+1800), time.FixedZone("", -8*3600)}[r.IntN(3)]
}

// randomChanges edits files: adds, deletes, edits, moves (similar or not),
// binary files, empty files, and big additions for the diffstat's scale.
func randomChanges(r *rng.Source, files map[string]string) []gitmodel.Change {
	var changes []gitmodel.Change
	touched := map[string]bool{}
	change := func(c gitmodel.Change) {
		if !touched[c.Path] {
			touched[c.Path] = true
			changes = append(changes, c)
		}
	}
	paths, moves := textPaths(), textMoves()
	for range 1 + r.IntN(5) {
		p := paths[r.IntN(len(paths))]
		content, exists := files[p]
		switch k := r.IntN(10); {
		case strings.HasSuffix(p, ".png"):
			change(gitmodel.Change{Path: p, Content: "\x89PNG\x00" + strings.Repeat("x", r.IntN(3000))})
		case p == "empty":
			if exists {
				change(gitmodel.Change{Path: p, Delete: true})
			} else {
				change(gitmodel.Change{Path: p})
			}
		case !exists:
			change(gitmodel.Change{Path: p, Content: randomFile(r)})
		case k == 0:
			change(gitmodel.Change{Path: p, Delete: true})
		case k <= 2: // moved, edited or not
			dst := paths[r.IntN(len(paths))]
			if sibling, ok := moves[p]; ok && r.IntN(2) == 0 {
				dst = sibling
			}
			if _, taken := files[dst]; taken || touched[dst] || touched[p] || dst == "empty" || strings.HasSuffix(dst, ".png") {
				continue
			}
			for range r.IntN(4) {
				content = editFile(r, content)
			}
			change(gitmodel.Change{Path: p, Delete: true})
			change(gitmodel.Change{Path: dst, Content: content})
		case k == 3:
			change(gitmodel.Change{Path: p, Content: content + strings.Repeat("added line\n", 50+r.IntN(200))})
		default:
			change(gitmodel.Change{Path: p, Content: editFile(r, editFile(r, content))})
		}
	}
	return changes
}

// textHistory is a base commit and the commits on it, in a store.
type textHistory struct {
	s          *gitmodel.Store
	base, head string
	commits    []string
}

// randomHistory is a base of some of the paths and one to four commits of
// random changes (an eighth of them empty) by random authors, each later
// than the last by up to a day.
func randomHistory(t *testing.T, r *rng.Source, round int, at *time.Time) textHistory {
	t.Helper()
	s := gitmodel.NewStore()
	var baseChanges []gitmodel.Change
	files := map[string]string{}
	for _, p := range textPaths() {
		if r.IntN(2) == 0 && p != "empty" && !strings.HasSuffix(p, ".png") {
			files[p] = randomFile(r)
			baseChanges = append(baseChanges, gitmodel.Change{Path: p, Content: files[p]})
		}
	}
	names := textNames()
	who := func() gitmodel.Signature {
		*at = at.Add(time.Duration(r.IntN(100000)) * time.Second)
		return gitmodel.Signature{Name: names[r.IntN(len(names))], Email: strconv.Itoa(round) + "+person@users.noreply.github.com", When: at.In(randomZone(r))}
	}
	base := record(t, s, "main", "", false, gitmodel.CommitSpec{Message: "Base", Author: who(), Committer: who(), Changes: baseChanges})[0]
	for range 1 + r.IntN(4) {
		spec := gitmodel.CommitSpec{Message: randomMessage(r), Author: who(), Committer: who()}
		if r.IntN(8) > 0 {
			spec.Changes = randomChanges(r, files)
		}
		files = record(t, s, "main", "", false, spec)[0].Files
	}
	head, _ := s.Tip("main")
	return textHistory{s: s, base: base.SHA, head: head.SHA, commits: s.Between(base.SHA, head.SHA)}
}

// write makes the history's commits in git, checking git's SHAs are the
// twin's.
func (g *gitRepo) write(h textHistory) {
	g.t.Helper()
	for _, sha := range append([]string{h.base}, h.commits...) {
		c, _ := h.s.Commit(sha)
		if got := g.commit(c, c.Parents); got != sha {
			g.t.Fatalf("git made %s for the twin's %s (%q)", got, sha, c.Message)
		}
	}
}

func TestDiffAndPatchMatchGit(t *testing.T) { //nolint:tparallel // inChunks runs the cases in parallel subtests under one group, which must finish before what they covered is counted
	t.Parallel()
	gittest.Require(t)
	r := rng.New(20261202)
	at := time.Date(2026, 2, 3, 18, 26, 21, 0, time.UTC)
	const rounds = 80
	histories := make([]textHistory, rounds)
	for round := range histories {
		histories[round] = randomHistory(t, r, round, &at)
	}
	patches := make([]string, rounds) // git's output, to check the cases reach what they are for
	binary := make([]bool, rounds)
	inChunks(t, rounds, func(t *testing.T, round int) {
		t.Helper()
		h := histories[round]
		g := newGitRepo(t)
		g.write(h)
		if want, got := g.run(nil, "diff", h.base, h.head), h.s.Diff(h.base, h.head); got != want {
			t.Fatalf("round %d: diff differs at %s\ntwin:\n%s\ngit:\n%s", round, firstDifference(got, want), got, want)
		}
		want := g.run(nil, "format-patch", "--always", "--no-signature", "--stdout", h.base+".."+h.head)
		patches[round] = want
		got, err := h.s.FormatPatch(h.commits)
		switch {
		case strings.Contains(want, "\nGIT binary patch\n"):
			if !errors.Is(err, gitmodel.ErrBinaryPatch) {
				t.Fatalf("round %d: git wrote a binary patch, the twin: %v", round, err)
			}
			binary[round] = true
		case err != nil:
			t.Fatalf("round %d: %v", round, err)
		case got != want:
			t.Fatalf("round %d: patch differs at %s\ntwin:\n%s\ngit:\n%s", round, firstDifference(got, want), got, want)
		}
	})
	if n := len(slices.DeleteFunc(slices.Clone(binary), func(b bool) bool { return !b })); n == 0 || n > rounds/2 {
		t.Errorf("%d of %d rounds had a binary patch: the cases should cover both", n, rounds)
	}
	checkTextCoverage(t, strings.Join(patches, ""))
}

// checkTextCoverage fails if git's output for the random histories lacks a
// case they are meant to reach.
func checkTextCoverage(t *testing.T, all string) {
	t.Helper()
	for what, text := range map[string]string{
		"an exact rename": "\nsimilarity index 100%\n", "a rename in braces": " => ",
		"a deletion": "\ndeleted file mode", "a quoted path": `diff --git "a/`, "a label's tab": "\t\n+++ ", "a cut stat name": " ...",
		"a binary stat": "| Bin ", "a common directory": "/{", "a common tail": "}/name.txt", "no newline": "\n\\ No newline at end of file\n", "MIME headers": "\nMIME-Version: 1.0\n",
		"a folded subject": "\n combinations", "an encoded subject": "Subject: [PATCH 1/2] =?UTF-8?q?", "a folded encoded word": "?=\n =?UTF-8?q?",
		"a quoted name": `From: "`, "an address on its own line": ">\nDate: ", "an empty commit": "\n\n\nFrom ",
	} {
		if !strings.Contains(all, text) {
			t.Errorf("no round has %s (%q)", what, text)
		}
	}
	for what, re := range map[string]string{"an edited rename": `\nsimilarity index [5-9]\d%\n`, "a graph scaled to fit": `\| +\d{3} \++\n`} {
		if !regexp.MustCompile(re).MatchString(all) {
			t.Errorf("no round has %s", what)
		}
	}
}

// firstDifference says where two texts first differ.
func firstDifference(a, b string) string {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(la), len(lb)) {
		if la[i] != lb[i] {
			return "line " + strconv.Itoa(i+1) + ": twin " + strconv.Quote(la[i]) + ", git " + strconv.Quote(lb[i])
		}
	}
	return "the end: twin has " + strconv.Itoa(len(la)) + " lines, git " + strconv.Itoa(len(lb))
}

// TestFormatPatchLeavesOutMerges: format-patch mails no merge commit, and
// numbers the rest without it.
func TestFormatPatchLeavesOutMerges(t *testing.T) {
	t.Parallel()
	w := newMergeWorld(t)
	merge := w.plan(t, gitmodel.MergeCommit)[0]
	w.s.Add(merge)
	if !slices.Contains(merge.Parents, w.topic[1].SHA) {
		t.Fatalf("the merge should have the topic as a parent")
	}
	got, err := w.s.FormatPatch([]string{w.topic[0].SHA, w.topic[1].SHA, merge.SHA})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, "\nFrom: ") != 2 || !strings.Contains(got, "Subject: [PATCH 2/2] t2") || strings.Contains(got, merge.SHA) {
		t.Errorf("want the two topic commits, numbered of 2:\n%s", got)
	}
}

// TestDiffWithoutMergeBase: no merge base is the empty tree, and an unknown
// head has no diff.
func TestDiffWithoutMergeBase(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	c := record(t, s, "main", "", false, spec("Alice", day(1), "first", "a.txt", "one\n"))[0]
	want := "diff --git a/a.txt b/a.txt\nnew file mode 100644\nindex 0000000..5626abf\n--- /dev/null\n+++ b/a.txt\n@@ -0,0 +1 @@\n+one\n"
	if got := s.Diff("", c.SHA); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := s.Diff("", strings.Repeat("0", 40)); got != "" {
		t.Errorf("unknown head: got %q", got)
	}
}
