package gitserve

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewEnough(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]bool{
		"git version 2.56.1\n":               true,
		"git version 2.31.0":                 true,
		"git version 2.30.9":                 false,
		"git version 3.0.0":                  true,
		"git version 2.39.5 (Apple Git-154)": true,
		"git version 1.9.5.msysgit.0":        false,
		"":                                   false,
		"git version unknown":                false,
	} {
		if got := newEnough(v); got != want {
			t.Errorf("newEnough(%q) = %v, want %v", v, got, want)
		}
	}
}

// TestFastForwards: a ref's move is a fast-forward only from a commit to a
// commit that has it in its history, the pushed objects being beside the
// repository's and not in it. A tag object at either end is none, though git
// looks through it to its commit, and neither is an object that isn't there
// or isn't a commit.
func TestFastForwards(t *testing.T) {
	t.Parallel()
	h := &Handler{dir: t.TempDir(), git: gitPath()}
	if h.git == "" {
		t.Skip("no git on PATH")
	}
	repoDir := filepath.Join(h.dir, "repo.git")
	pushed := filepath.Join(h.pushDir(), "objects")
	if err := os.MkdirAll(pushed, 0o750); err != nil {
		t.Fatal(err)
	}
	git := func(objects, stdin string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), h.git, args...) //nolint:gosec // G204: the git binary found on PATH
		cmd.Env = append(gitEnv(h.dir), "GIT_DIR="+repoDir,
			"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z",
			"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z")
		if objects != "" {
			cmd.Env = append(cmd.Env, "GIT_OBJECT_DIRECTORY="+objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(repoDir, "objects"))
		}
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("", "", "init", "--quiet", "--bare", repoDir)
	blob := git("", "a file\n", "hash-object", "-w", "--stdin")
	tree := git("", "100644 blob "+blob+"\tfile\n", "mktree")
	first := git("", "", "commit-tree", "-m", "first", tree)
	// What a push brings is not in the repository yet.
	second := git(pushed, "", "commit-tree", "-m", "second", "-p", first, tree)
	aside := git(pushed, "", "commit-tree", "-m", "aside", tree)
	tagOf := func(sha, name string) string {
		return git(pushed, "object "+sha+"\ntype commit\ntag "+name+"\ntagger a <a@example.com> 1767225600 +0000\n\n"+name+"\n", "mktag")
	}
	tagFirst, tagSecond := tagOf(first, "v1"), tagOf(second, "v2")
	const missing = "1234567890123456789012345678901234567890"
	for name, tc := range map[string]struct {
		old, sha string
		want     bool
	}{
		"to a descendant":                   {first, second, true},
		"to itself":                         {first, first, true},
		"back to an ancestor":               {second, first, false},
		"to a commit of another history":    {first, aside, false},
		"to a tag of a descendant":          {first, tagSecond, false},
		"from a tag to its commit's child":  {tagFirst, second, false},
		"from a tag to a later tag":         {tagFirst, tagSecond, false},
		"to an object that isn't there":     {first, missing, false},
		"from an object that isn't there":   {missing, second, false},
		"to a tree":                         {first, tree, false},
		"from a blob":                       {blob, second, false},
		"from and to what isn't an object":  {"", "", false},
		"to a name that isn't an object ID": {first, "HEAD", false},
	} {
		if got := h.fastForwards(t.Context(), repoDir, tc.old, tc.sha); got != tc.want {
			t.Errorf("%s: fastForwards = %v, want %v", name, got, tc.want)
		}
	}
}
