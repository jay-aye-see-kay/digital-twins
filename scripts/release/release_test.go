package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-faster/yaml"

	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// title is what a release of the three twins is called.
const title = "github-twin, buildkite-twin and npm-twin v0.0.9"

// run is a command's output, in a directory, with git's settings its own.
func run(t *testing.T, dir string, env []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...) //nolint:gosec // G204: the scripts under test, and git
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@x.test", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@x.test",
	}, env...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err //nolint:wrapcheck // for the test to see
}

// TestTag runs tag.sh in a repository with a remote of its own: the tag's message names
// every twin, and the version is the one after the latest.
func TestTag(t *testing.T) {
	t.Parallel()
	testinput.Files(t, "tag.sh", "title.sh", "twins.txt")
	dir := t.TempDir()
	repo, remote := filepath.Join(dir, "repo"), filepath.Join(dir, "remote")
	must := func(out string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return strings.TrimSpace(out)
	}
	if err := os.MkdirAll(filepath.Join(repo, "scripts/release"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tag.sh", "title.sh", "twins.txt"} {
		text, err := os.ReadFile(name) //nolint:gosec // G304: the scripts under test
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "scripts/release", name), text, 0o700); err != nil { //nolint:gosec // G306: a script
			t.Fatal(err)
		}
	}
	git := func(args ...string) string { return must(run(t, repo, nil, "git", args...)) }
	must(run(t, dir, nil, "git", "init", "-q", "--bare", remote))
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "Release me")
	git("tag", "v0.0.8")
	git("remote", "add", "origin", remote)
	if out, err := run(t, repo, []string{"SKIP_GATE=1"}, "scripts/release/tag.sh"); err == nil {
		t.Errorf("it tagged what isn't pushed:\n%s", out)
	}
	git("push", "-q", "origin", "main")
	must(run(t, repo, []string{"SKIP_GATE=1"}, "scripts/release/tag.sh"))
	if got := must(run(t, remote, nil, "git", "tag", "-l", "--format=%(contents)", "v0.0.9")); got != title {
		t.Errorf("the tag that was pushed says %q", got)
	}
}

// TestPublish runs the workflow's publishing step as GitHub's runner does, against a nix
// that writes down what it is asked: the page's title names every twin, and the version's
// upgrade note is on it.
func TestPublish(t *testing.T) {
	t.Parallel()
	const workflow = "../../.github/workflows/release.yml"
	testinput.Files(t, "title.sh", "twins.txt", "../../docs/releases")
	text, err := os.ReadFile(workflow)
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string `yaml:"name"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(text, &w); err != nil {
		t.Fatal(err)
	}
	steps := w.Jobs["publish"].Steps
	if len(steps) == 0 || steps[len(steps)-1].Name != "publish" {
		t.Fatalf("the workflow's last step isn't publish: %+v", steps)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "nix"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil { //nolint:gosec // G306: a program
		t.Fatal(err)
	}
	for tag, want := range map[string]string{
		"v0.0.9":   "--title\n" + title + "\n--notes-file\ndocs/releases/v0.0.9.md\n--generate-notes\n--verify-tag\n--prerelease\n",
		"v1.999.0": "--title\ngithub-twin, buildkite-twin and npm-twin v1.999.0\n--generate-notes\n--verify-tag\n", // no note, and no alpha
	} {
		out, err := run(t, "../..", []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "GITHUB_REF_NAME=" + tag}, "bash", "-e", "-c", steps[len(steps)-1].Run)
		if _, asked, _ := strings.Cut(out, "SHA256SUMS\n"); err != nil || asked != want {
			t.Errorf("%s: %v\n%s\nwant\n%s", tag, err, out, want)
		}
	}
}
