package gitmodel_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// histogramPairs is how many pairs of files TestHistogramDiffMatchesGit
// compares. TWIN_HISTOGRAM_PAIRS sets another number for a longer hunt.
const histogramPairs = 1500

// repetitive is up to n lines from a vocabulary of a few words, so that most
// lines repeat, some past the limit where histogram gives a region to Myers.
func repetitive(r *rng.Source, n int) string {
	words := 1 + r.IntN(12)
	var b strings.Builder
	for range r.IntN(n + 1) {
		switch r.IntN(10) {
		case 0:
			b.WriteString(randomLine(r))
		case 1, 2, 3, 4: // one word commoner than the rest
			b.WriteString("w0\n")
		default:
			b.WriteString("w" + strconv.Itoa(r.IntN(words)) + "\n")
		}
	}
	return b.String()
}

// rework is content after a few rounds of edits, with a block of it moved,
// repeated or dropped in some.
func rework(r *rng.Source, content string) string {
	for range 1 + r.IntN(8) {
		content = editFile(r, content)
		if lines := gitmodel.Lines(content); r.IntN(3) == 0 && len(lines) > 0 {
			from := r.IntN(len(lines))
			to := from + r.IntN(min(len(lines)-from, 20)+1)
			block := slices.Clone(lines[from:to])
			if r.IntN(2) == 0 {
				lines = slices.Delete(lines, from, to)
			}
			if r.IntN(3) > 0 {
				lines = slices.Insert(lines, r.IntN(len(lines)+1), block...)
			}
			content = strings.Join(lines, "")
		}
	}
	return content
}

// tooCommon are two files whose shared lines each repeat about as often as
// histogram allows, among lines of each side's own.
func tooCommon(r *rng.Source) (a, b string) {
	repeats := 58 + r.IntN(20)
	side := func(own string) string {
		var s strings.Builder
		for i := range repeats {
			s.WriteString("}\n")
			if r.IntN(3) == 0 {
				s.WriteString("\n")
			}
			if r.IntN(3) == 0 {
				s.WriteString(own + strconv.Itoa(i) + "\n")
			}
		}
		return s.String()
	}
	return side("old "), side("new ")
}

// histogramPair is two versions of a file whose histogram diff has work to do.
func histogramPair(r *rng.Source) (a, b string) {
	switch r.IntN(8) {
	case 0:
		return tooCommon(r)
	case 1: // nothing to do with each other but their words
		return repetitive(r, 40), repetitive(r, 40)
	case 2:
		a = randomFile(r)
	case 3:
		a = repetitive(r, 300)
	default:
		a = repetitive(r, 60)
	}
	return a, rework(r, a)
}

// fullDiff is a diff of a and b with every line in it, as git writes a hunk's
// body.
func fullDiff(a, b string, edits []gitmodel.Edit) string {
	var out strings.Builder
	write := func(sign string, lines []string) {
		for _, l := range lines {
			out.WriteString(sign + strings.TrimSuffix(l, "\n") + "\n")
		}
	}
	old, pos := gitmodel.Lines(a), 0
	for _, e := range edits {
		write(" ", old[pos:e.OldAt])
		write("-", old[e.OldAt:e.OldAt+e.Old])
		write("+", gitmodel.Lines(b)[e.NewAt:e.NewAt+e.New])
		pos = e.OldAt + e.Old
	}
	write(" ", old[pos:])
	return out.String()
}

// requireHistogram skips, by name, where git is missing or its histogram diff
// is an older one, which doesn't diff again two groups of changes it slid into
// line and so leaves a line changed that both sides have. (git merge-file has
// taken --diff-algorithm for longer than that.)
func requireHistogram(t *testing.T) {
	t.Helper()
	gittest.Require(t)
	three := strings.Repeat("x\n", 3)
	got := gitFullDiffs(t, [][2]string{{three, "x\ny\n" + three[2:]}})
	if got[0] != " x\n+y\n"+strings.Repeat(" x\n", 2) {
		t.Skipf("the merge diff needs a git whose histogram diff goes over slid changes again; this one answers\n%s", got[0])
	}
}

// gitFullDiffs is `git diff --histogram` of many pairs of files, every line of
// each, in one process: by pair, and none for a pair that doesn't differ. The
// indent heuristic is off, as in a merge.
func gitFullDiffs(t *testing.T, pairs [][2]string) map[int]string {
	t.Helper()
	dir := t.TempDir()
	for side, name := range []string{"o", "n"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o750); err != nil {
			t.Fatal(err)
		}
		for i, p := range pairs {
			if err := os.WriteFile(filepath.Join(dir, name, strconv.Itoa(i)), []byte(p[side]), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "diff", "--no-index", "--no-renames", "--text", "--histogram", "--no-indent-heuristic", "-U1000000", "o", "n")
	cmd.Dir = dir
	cmd.Env = gitEnv(dir)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) { // 1: they differ
		t.Fatalf("git diff --no-index: %v", err)
	}
	diffs := map[int]string{}
	for file := range strings.SplitSeq("\n"+string(out), "\ndiff --git a/o/") {
		header, body, ok := strings.Cut(file, "\n@@ ")
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(header, " ")
		i, err := strconv.Atoi(name)
		if err != nil {
			t.Fatalf("git diff: a file named %q", name)
		}
		_, body, _ = strings.Cut(body, "\n") // the rest of the @@ line
		body = strings.ReplaceAll("\n"+strings.TrimSuffix(body, "\n")+"\n", "\n\\ No newline at end of file\n", "\n")
		diffs[i] = body[1:]
	}
	return diffs
}

// The diff a merge makes, against `git diff --histogram` on random files, most
// of them full of repeated lines: the same lines changed.
func TestHistogramDiffMatchesGit(t *testing.T) {
	t.Parallel()
	requireHistogram(t)
	n := envNumber(t, "TWIN_HISTOGRAM_PAIRS", histogramPairs)
	r := rng.New(20261224)
	pairs := make([][2]string, n)
	for i := range pairs {
		a, b := histogramPair(r)
		pairs[i] = [2]string{a, b}
	}
	want := gitFullDiffs(t, pairs)
	wrong, notDefault := 0, 0
	for i, p := range pairs {
		if p[0] == p[1] {
			continue
		}
		got := fullDiff(p[0], p[1], gitmodel.MergeDiff(p[0], p[1]))
		if got != fullDiff(p[0], p[1], gitmodel.DefaultDiff(p[0], p[1])) {
			notDefault++
		}
		if got == want[i] {
			continue
		}
		if wrong++; wrong <= 3 {
			t.Errorf("pair %d:\nold %q\nnew %q\ntwin:\n%s\ngit:\n%s", i, p[0], p[1], got, want[i])
		}
	}
	msg := fmt.Sprintf("%d pairs, %d differ, %d of them diffed another way by default; %d wrong", n, len(want), notDefault, wrong)
	t.Log(msg)
	if wrong > 0 || len(want) < n*3/4 || notDefault < n/4 {
		t.Error(msg)
	}
}
