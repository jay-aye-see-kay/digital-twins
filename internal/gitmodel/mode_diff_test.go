package gitmodel_test

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// modePaths are the paths the mode histories use: a few in directories, so
// trees nest, and a pair of basenames, so renames are tempted across types.
func modePaths() []string {
	return []string{"run.sh", "link", "lib/sub", "a.txt", "b/a.txt", "b/c.txt", "d"}
}

// randomModeFile is a file of a random type: a regular file (executable or
// not), a symlink to a short target, or a submodule at a random commit,
// drawn from few values so exact renames across types happen.
func randomModeFile(r *rng.Source) (string, gitmodel.Mode) {
	targets := []string{"run.sh", "a.txt", "../elsewhere"}
	shas := []string{strings.Repeat("1", 40), strings.Repeat("2", 40), "0123456789abcdef0123456789abcdef01234567"}
	switch r.IntN(6) {
	case 0:
		return targets[r.IntN(len(targets))], gitmodel.ModeSymlink
	case 1:
		return shas[r.IntN(len(shas))], gitmodel.ModeGitlink
	case 2:
		return targets[r.IntN(len(targets))], gitmodel.ModeFile // a regular file a symlink's target could be renamed from
	case 3:
		return randomFile(r), gitmodel.ModeExec
	}
	return randomFile(r), gitmodel.ModeFile
}

// randomModeChanges changes a few paths: a new file of any type, a mode
// flip, a type change, a delete, or a move that may change the mode too.
func randomModeChanges(r *rng.Source, files map[string]string, modes func(string) gitmodel.Mode) []gitmodel.Change {
	var changes []gitmodel.Change
	touched := map[string]bool{}
	paths := modePaths()
	for range 1 + r.IntN(4) {
		p := paths[r.IntN(len(paths))]
		if touched[p] {
			continue
		}
		content, exists := files[p]
		switch k := r.IntN(6); {
		case !exists || k == 0: // new, or a whole new file of any type
			c, m := randomModeFile(r)
			changes = append(changes, gitmodel.Change{Path: p, Content: c, Mode: m})
		case k == 1:
			changes = append(changes, gitmodel.Change{Path: p, Delete: true})
		case k == 2 && (modes(p) == gitmodel.ModeFile || modes(p) == gitmodel.ModeExec): // a mode flip, the content kept or edited
			m := gitmodel.ModeExec
			if modes(p) == gitmodel.ModeExec {
				m = gitmodel.ModeFile
			}
			if r.IntN(2) == 0 {
				content = editFile(r, content)
			}
			changes = append(changes, gitmodel.Change{Path: p, Content: content, Mode: m})
		case k == 3: // moved, perhaps with a new mode of the same type, or a new type
			dst := paths[r.IntN(len(paths))]
			if _, taken := files[dst]; taken || touched[dst] || strings.HasPrefix(dst, p+"/") || strings.HasPrefix(p, dst+"/") {
				continue
			}
			m := modes(p)
			if r.IntN(3) == 0 {
				_, m = randomModeFile(r)
				if m == gitmodel.ModeGitlink && !isSHA(content) {
					m = gitmodel.ModeFile
				}
			}
			changes = append(changes, gitmodel.Change{Path: p, Delete: true}, gitmodel.Change{Path: dst, Content: content, Mode: m})
			touched[dst] = true
		default: // the same type, new content
			c, m := randomModeFile(r)
			if modes(p) == gitmodel.ModeFile || modes(p) == gitmodel.ModeExec {
				c, m = editFile(r, content), ""
			}
			changes = append(changes, gitmodel.Change{Path: p, Content: c, Mode: m})
		}
		touched[p] = true
	}
	return changes
}

func isSHA(s string) bool { return gitmodel.ValidSHA(s) }

// noConflicts drops a change whose path is a directory of another file, or
// whose directory is a file: git can't have both.
func noConflicts(files map[string]string, changes []gitmodel.Change) []gitmodel.Change {
	after := map[string]bool{}
	for p := range files {
		after[p] = true
	}
	var out []gitmodel.Change
	for _, c := range changes {
		if c.Delete {
			delete(after, c.Path)
			out = append(out, c)
			continue
		}
		clash := false
		for p := range after {
			if p != c.Path && (strings.HasPrefix(p, c.Path+"/") || strings.HasPrefix(c.Path, p+"/")) {
				clash = true
			}
		}
		if !clash {
			after[c.Path] = true
			out = append(out, c)
		}
	}
	return out
}

// TestModeDiffsMatchGit checks the diff and patch of histories with
// executables, symlinks and submodules, mode flips, type changes and
// renames across them, against git's, byte for byte.
func TestModeDiffsMatchGit(t *testing.T) { //nolint:tparallel // inChunks runs the cases in parallel subtests under one group, which must finish before what they covered is counted
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	r := rng.New(20261214)
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	const rounds = 60
	histories := make([]textHistory, rounds)
	for round := range histories {
		s := gitmodel.NewStore()
		who := func() gitmodel.Signature {
			at = at.Add(time.Duration(1+r.IntN(1000)) * time.Second)
			return gitmodel.Signature{Name: "Alice", Email: "alice@example.com", When: at}
		}
		var base []gitmodel.Change
		for _, p := range modePaths() {
			if r.IntN(2) == 0 {
				c, m := randomModeFile(r)
				base = append(base, gitmodel.Change{Path: p, Content: c, Mode: m})
			}
		}
		first := record(t, s, "main", "", false, gitmodel.CommitSpec{Message: "Base", Author: who(), Committer: who(), Changes: noConflicts(nil, base)})[0]
		tip := first
		for range 1 + r.IntN(3) {
			changes := noConflicts(tip.Files, randomModeChanges(r, tip.Files, tip.ModeOf))
			tip = record(t, s, "main", "", false, gitmodel.CommitSpec{Message: "Change", Author: who(), Committer: who(), Changes: changes})[0]
		}
		histories[round] = textHistory{s: s, base: first.SHA, head: tip.SHA, commits: s.Between(first.SHA, tip.SHA)}
	}
	outputs := make([]string, rounds)
	inChunks(t, rounds, func(t *testing.T, round int) {
		t.Helper()
		h := histories[round]
		g := newGitRepo(t)
		g.write(h)
		want := g.run(nil, "diff", h.base, h.head)
		if got := h.s.Diff(h.base, h.head); got != want {
			t.Fatalf("round %d: diff differs at %s\ntwin:\n%s\ngit:\n%s", round, firstDifference(got, want), got, want)
		}
		patch := g.run(nil, "format-patch", "--always", "--no-signature", "--stdout", h.base+".."+h.head)
		outputs[round] = want + patch
		got, err := h.s.FormatPatch(h.commits)
		switch {
		case strings.Contains(patch, "\nGIT binary patch\n"):
			if !errors.Is(err, gitmodel.ErrBinaryPatch) {
				t.Fatalf("round %d: git wrote a binary patch, the twin: %v", round, err)
			}
		case err != nil:
			t.Fatalf("round %d: %v", round, err)
		case got != patch:
			t.Fatalf("round %d: patch differs at %s\ntwin:\n%s\ngit:\n%s", round, firstDifference(got, patch), got, patch)
		}
	})
	checkModeCoverage(t, strings.Join(outputs, ""))
}

// checkModeCoverage fails if no history's output had each kind of change.
func checkModeCoverage(t *testing.T, all string) {
	t.Helper()
	for what, text := range map[string]string{
		"a mode flip":                "\nold mode 100644\nnew mode 100755\n",
		"a new symlink":              "\nnew file mode 120000\n",
		"a submodule's change":       "+Subproject commit ",
		"a deleted submodule":        "\ndeleted file mode 160000\n",
		"a type change":              " mode change 100644 => 120000 ",
		"a rename with a mode flip":  "%)\n mode change ",
		"an exact rename of a link":  "\nsimilarity index 100%\n",
		"a symlink's unchanged mode": " 120000\n--- a/",
	} {
		if !strings.Contains(all, text) {
			t.Errorf("no round had %s (%q)", what, text)
		}
	}
}
