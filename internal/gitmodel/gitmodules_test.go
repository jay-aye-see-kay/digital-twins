package gitmodel_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TestGitmodulesMatchGit checks ParseGitmodules against `git config --file
// .gitmodules --list` on a file with comments, quoting, escapes, case, a
// section given twice and sections that aren't submodules.
func TestGitmodulesMatchGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	content := strings.Join([]string{
		"# a comment",
		`[submodule "lib"]`,
		"\tpath = vendor/lib",
		"\turl = https://github.com/acme/lib.git ; trailing comment",
		`[core]`,
		"\tpath = not/a/submodule",
		`[submodule "with \"quotes\""]`,
		`	PATH = "spaced path" # comment`,
		`	Url = ../sibling.git`,
		`	branch = main`,
		`[submodule "nourl"]`,
		"\tpath = only/path",
		`[submodule "lib"]`,
		"\turl = git@github.com:acme/lib2.git",
	}, "\n") + "\n"
	file := filepath.Join(t.TempDir(), "gitmodules")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(g.run(nil, "config", "--file", file, "--list")), "\n") {
		key, value, _ := strings.Cut(line, "=")
		if rest, ok := strings.CutPrefix(key, "submodule."); ok {
			want[rest] = value
		}
	}
	got := map[string]string{}
	subs := gitmodel.ParseGitmodules(content)
	for _, s := range subs {
		got[s.Name+".path"] = s.Path
		got[s.Name+".url"] = s.URL
		if s.Branch != "" {
			got[s.Name+".branch"] = s.Branch
		}
	}
	// The section with no url is left out of the list, though git reads it.
	delete(want, "nourl.path")
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: twin %q, git %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("twin %v, git %v", got, want)
	}
	if len(subs) != 2 || subs[0].Name != "lib" {
		t.Errorf("order: %+v", subs)
	}
}
