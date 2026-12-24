package gitmodel_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// gitMergeFile is `git merge-file -p ours base theirs` with the histogram
// diff, which ort merges with: the merged content, and whether it merged without conflicts (exit 0; the exit code is the
// number of conflicts).
func gitMergeFile(t *testing.T, dir, base, ours, theirs string) (string, bool) {
	t.Helper()
	for name, content := range map[string]string{"base": base, "ours": ours, "theirs": theirs} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "merge-file", "--diff-algorithm=histogram", "-p", "ours", "base", "theirs")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return string(out), true
	case errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128:
		return string(out), false
	}
	t.Fatalf("git merge-file: %v", err)
	return "", false
}

// The line merge of random edits to one file, against `git merge-file`
// (xdiff's merge, which git's merges use): whether it conflicts, and the
// result when it doesn't. Half of the files are full of repeated lines. Of the
// rest a quarter are added on both sides (an empty base), which conflicts
// unless the sides agree.
func TestLineMergeMatchesGit(t *testing.T) { //nolint:tparallel // inChunks runs the cases in parallel subtests under one group, which must finish before what they covered is counted
	t.Parallel()
	requireHistogram(t)
	r := rng.New(20261202)
	type mergeCase struct{ base, ours, theirs string }
	cases := make([]mergeCase, 600)
	for i := range cases {
		if i%2 == 1 {
			base := repetitive(r, 100)
			cases[i] = mergeCase{base, editFile(r, base), rework(r, base)}
			continue
		}
		base := randomFile(r)
		ours, theirs := editFile(r, base), editFile(r, base)
		if r.IntN(4) == 0 {
			ours, theirs, base = base, editFile(r, base), ""
		}
		cases[i] = mergeCase{base, ours, theirs}
	}
	clean := make([]bool, len(cases))
	inChunks(t, len(cases), func(t *testing.T, i int) {
		t.Helper()
		base, ours, theirs := cases[i].base, cases[i].ours, cases[i].theirs
		want, wantOK := gitMergeFile(t, t.TempDir(), base, ours, theirs)
		files, conflicts := gitmodel.MergeTrees(single(base), single(ours), single(theirs))
		gotOK := len(conflicts) == 0
		clean[i] = gotOK
		if gotOK != wantOK {
			t.Fatalf("case %d: twin merges %t, git %t\nbase %q\nours %q\ntheirs %q\ngit:\n%s", i, gotOK, wantOK, base, ours, theirs, want)
		}
		if gotOK && files["f"] != want {
			t.Fatalf("case %d: twin %q, git %q\nbase %q\nours %q\ntheirs %q", i, files["f"], want, base, ours, theirs)
		}
	})
	seen := map[bool]int{}
	for _, ok := range clean {
		seen[ok]++
	}
	if seen[true] < 150 || seen[false] < 150 {
		t.Errorf("too few clean or conflicting cases: %v", seen)
	}
}

// single is a tree of one file f, empty for no content (so an empty base is
// an added file).
func single(content string) map[string]string {
	if content == "" {
		return nil
	}
	return map[string]string{"f": content}
}

// TestMergeTrees: the whole-file rules, which need no line merge.
func TestMergeTrees(t *testing.T) {
	t.Parallel()

	base := map[string]string{"same": "s\n", "ours": "o\n", "theirs": "t\n", "both": "b\n", "del": "d\n", "moddel": "m\n", "bin": "x\x00\n"}
	ours := map[string]string{"same": "s\n", "ours": "O\n", "theirs": "t\n", "both": "B\n", "moddel": "M\n", "add": "a\n", "bin": "y\x00\n"}
	theirs := map[string]string{"same": "s\n", "ours": "o\n", "theirs": "T\n", "both": "B\n", "add": "a\n", "bin": "z\x00\n"}
	got, conflicts := gitmodel.MergeTrees(base, ours, theirs)
	want := map[string]string{"same": "s\n", "ours": "O\n", "theirs": "T\n", "both": "B\n", "moddel": "M\n", "add": "a\n", "bin": "y\x00\n"}
	if len(got) != len(want) {
		t.Errorf("merged %v, want %v", got, want)
	}
	for p, c := range want {
		if got[p] != c {
			t.Errorf("%s: %q, want %q", p, got[p], c)
		}
	}
	if len(conflicts) != 2 || conflicts[0] != "bin" || conflicts[1] != "moddel" {
		t.Errorf("conflicts %v, want bin and moddel", conflicts)
	}
}
