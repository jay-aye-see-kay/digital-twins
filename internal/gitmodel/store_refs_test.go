package gitmodel_test

import (
	"errors"
	"os/exec"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TestRefNamesMatchGit checks CheckRefName against git check-ref-format on
// the names GitHub was sent (git-rest 163 to 174) and git's own cases.
func TestRefNamesMatchGit(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	names := []string{
		"refs/heads/api-a", "refs/tags/light-a", "refs/heads/feature/nested-a", "refs/notes/n-a", "refs/custom/c-a",
		"heads/no-prefix-a", "refs/heads/bad name", "refs/heads/bad..name", "refs/", "refs", "refs/heads/",
		"refs/heads/.hidden", "refs/heads/x.lock", "refs/heads/x.lock/y", "refs/heads/a//b", "refs/heads/end.",
		"refs/heads/a@{b", "refs/heads/@", "@", "refs/heads/a~1", "refs/heads/a^", "refs/heads/a:b", "refs/heads/a?",
		"refs/heads/a*", "refs/heads/a[b", "refs/heads/a\\b", "refs/heads/tab\tx", "refs/heads/del\x7f",
		"refs/heads/ünïcode", "refs/heads/a.b", "refs/heads/-dash", "refs/heads/a/.b", "refs/x",
		"refs/heads/a@b", "refs/heads/@{", "refs/heads/trailing/",
	}
	for _, n := range names {
		gitOK := exec.CommandContext(t.Context(), "git", "check-ref-format", n).Run() == nil //nolint:gosec // G204: a test running git with names it chose
		err := gitmodel.CheckRefName(n)
		if (err == nil) != gitOK {
			t.Errorf("%q: CheckRefName %v, git says valid=%v", n, err, gitOK)
		}
		if err != nil && !errors.Is(err, gitmodel.ErrRefName) {
			t.Errorf("%q: %v doesn't wrap ErrRefName", n, err)
		}
	}
}

func TestRefsBesideBranches(t *testing.T) {
	t.Parallel()
	s := gitmodel.NewStore()
	s.SetBranch("main", "a")
	s.SetRef("refs/heads/feature/x", "b")
	s.SetRef("refs/tags/v1", "c")
	s.SetRef("refs/notes/n", "d")
	if got, want := s.Refs(), []string{"refs/heads/feature/x", "refs/heads/main", "refs/notes/n", "refs/tags/v1"}; !slices.Equal(got, want) {
		t.Errorf("Refs = %q, want %q", got, want)
	}
	if got := s.Branches(); !slices.Equal(got, []string{"feature/x", "main"}) {
		t.Errorf("Branches = %q", got)
	}
	if sha, ok := s.Ref("refs/heads/main"); !ok || sha != "a" {
		t.Errorf("Ref(main) = %q %v", sha, ok)
	}
	for full, want := range map[string]string{"refs/heads/feature": "refs/heads/feature/x", "refs/tags/v1/x": "refs/tags/v1"} {
		if got, ok := s.RefConflict(full); !ok || got != want {
			t.Errorf("RefConflict(%q) = %q %v, want %q", full, got, ok, want)
		}
	}
	if got, ok := s.RefConflict("refs/heads/feature/y"); ok {
		t.Errorf("RefConflict(feature/y) = %q", got)
	}
	s.DeleteRef("refs/heads/feature/x")
	s.DeleteRef("refs/tags/v1")
	if got := s.Refs(); !slices.Equal(got, []string{"refs/heads/main", "refs/notes/n"}) {
		t.Errorf("after deletes: %q", got)
	}
}
