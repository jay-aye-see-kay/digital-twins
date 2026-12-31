package gitserve_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// pushEnv is a git client with a fixed identity and dates, so a commit
// carries an old author date and a zone the twin keeps exactly.
func pushEnv(dir string) []string {
	return append(gitEnv(dir),
		"GIT_AUTHOR_NAME=Alice Example", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_AUTHOR_DATE=2019-03-04T05:06:07+0930",
		"GIT_COMMITTER_NAME=Alice Example", "GIT_COMMITTER_EMAIL=alice@example.com", "GIT_COMMITTER_DATE=2026-01-02T03:04:05-0500")
}

func gitWith(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	return runGitEnv(t, dir, env, args...)
}

// work clones a repository as a viewer into a working tree.
func (g *gitTwin) work(repo, token string) string {
	g.t.Helper()
	dir := g.t.TempDir()
	mustGit(g.t, dir, "clone", "--quiet", g.remote(repo, token), "w")
	return filepath.Join(dir, "w")
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// TestPushAgreesWithAPIs pushes with the git binary what a spec can't say
// (an executable, a symlink, binary bytes, a message with its own spacing,
// an old author date in a zone, an annotated tag), then reads the commit
// back through REST, GraphQL and a fresh clone: all three agree with what
// was pushed, SHA for SHA.
func TestPushAgreesWithAPIs(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice := world.Token(world.Alice)
	w := g.work("acme/api", alice)
	env := pushEnv(w)
	writeFile(t, filepath.Join(w, "bin", "run"), "#!/bin/sh\necho run\n", 0o755)
	writeFile(t, filepath.Join(w, "data.bin"), "\x00\xff\xfe binary \x80", 0o644)
	if err := os.Symlink("bin/run", filepath.Join(w, "run")); err != nil {
		t.Fatal(err)
	}
	mustGitEnv(t, w, env, "checkout", "--quiet", "-b", "pushed/one")
	mustGitEnv(t, w, env, "add", "-A")
	mustGitEnv(t, w, env, "commit", "--quiet", "--cleanup=verbatim", "-m", "Pushed by git\n\n  indented body\n\n\n")
	first := strings.TrimSpace(mustGit(t, w, "rev-parse", "HEAD"))
	mustGitEnv(t, w, env, "push", "--quiet", "origin", "pushed/one")

	// A fast-forward, a forced rewrite and an annotated tag.
	writeFile(t, filepath.Join(w, "more.txt"), "more\n", 0o644)
	mustGitEnv(t, w, env, "add", "-A")
	mustGitEnv(t, w, env, "commit", "--quiet", "-m", "More")
	mustGitEnv(t, w, env, "push", "--quiet", "origin", "pushed/one")
	mustGitEnv(t, w, env, "commit", "--quiet", "--amend", "-m", "More, amended")
	if out, err := gitWith(t, w, env, "push", "origin", "pushed/one"); err == nil {
		t.Fatalf("a non-fast-forward without --force was taken: %s", out)
	}
	mustGitEnv(t, w, env, "push", "--quiet", "--force", "origin", "pushed/one")
	mustGitEnv(t, w, env, "tag", "-a", "v9.9.9", "-m", "A pushed tag")
	mustGitEnv(t, w, env, "push", "--quiet", "origin", "v9.9.9")
	head := strings.TrimSpace(mustGit(t, w, "rev-parse", "HEAD"))
	tag := strings.TrimSpace(mustGit(t, w, "rev-parse", "v9.9.9"))

	g.pushedREST(w, first, head, tag)
	want := readCommit(t, w, first)

	// GraphQL.
	data := g.gql(`{ repository(owner: "acme", name: "api") {
		ref(qualifiedName: "refs/heads/pushed/one") { target { oid } }
		object(oid: "`+first+`") { ... on Commit { message authoredDate } } } }`, alice)
	if got := str(data, "repository", "ref", "target", "oid"); got != head {
		t.Errorf("GraphQL branch at %s, pushed %s", got, head)
	}
	if got := str(data, "repository", "object", "message"); got != want.message {
		t.Errorf("GraphQL message %q, git %q", got, want.message)
	}

	// A fresh clone.
	got := refs(t, g.mirror("acme/api", alice))
	if got["refs/heads/pushed/one"] != head || got["refs/tags/v9.9.9"] != tag {
		t.Errorf("clone refs %v, want pushed/one at %s and v9.9.9 at %s", got, head, tag)
	}
}

// TestPushInChunks pushes more than git's http.postBuffer (1 MiB), which git sends
// chunked, with no length, and which net/http/cgi answers with a 400.
func TestPushInChunks(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice := world.Token(world.Alice)
	w := g.work("acme/api", alice)
	env := pushEnv(w)
	const size = 2 << 20
	writeFile(t, filepath.Join(w, "large.txt"), strings.Repeat("x", size), 0o644)
	mustGitEnv(t, w, env, "checkout", "--quiet", "-b", "large")
	mustGitEnv(t, w, env, "add", "-A")
	mustGitEnv(t, w, env, "commit", "--quiet", "-m", "Large")
	mustGitEnv(t, w, env, "-c", "core.compression=0", "-c", "pack.compression=0", "push", "--quiet", "origin", "large") // or it is a small pack
	head := strings.TrimSpace(mustGit(t, w, "rev-parse", "HEAD"))

	clone := g.mirror("acme/api", alice)
	if got := refs(t, clone)["refs/heads/large"]; got != head {
		t.Errorf("large at %s, pushed %s", got, head)
	}
	if got := strings.TrimSpace(mustGit(t, clone, "cat-file", "-s", "refs/heads/large:large.txt")); got != strconv.Itoa(size) {
		t.Errorf("large.txt has %s bytes, pushed %d", got, size)
	}
}

// TestPushRefusals: a viewer without write is refused before receive-pack
// runs, and an update the check refuses comes back as git's remote error,
// with nothing moved.
func TestPushRefusals(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice := world.Token(world.Alice)
	w := g.work("acme/api", alice)
	env := pushEnv(w)
	writeFile(t, filepath.Join(w, "x.txt"), "x\n", 0o644)
	mustGitEnv(t, w, env, "checkout", "--quiet", "-b", "erins")
	mustGitEnv(t, w, env, "add", "-A")
	mustGitEnv(t, w, env, "commit", "--quiet", "-m", "x")

	out, err := gitWith(t, w, env, "push", g.remote("acme/api", world.Token(world.Erin)), "erins")
	if err == nil || !strings.Contains(out, "Permission to acme/api.git denied to erin.") {
		t.Errorf("erin's push: %v\n%s", err, out)
	}
	before := refs(t, g.mirror("acme/api", alice))
	out, err = gitWith(t, w, env, "push", "origin", ":main")
	if err == nil || !strings.Contains(out, "remote: error:") || !strings.Contains(out, "pre-receive hook declined") {
		t.Errorf("deleting the default branch: %v\n%s", err, out)
	}
	if after := refs(t, g.mirror("acme/api", alice)); after["refs/heads/main"] != before["refs/heads/main"] || after["refs/heads/erins"] != "" {
		t.Errorf("refs moved: %v", after)
	}
}

// pushedREST reads TestPushAgreesWithAPIs's push back through REST.
func (g *gitTwin) pushedREST(w, first, head, tag string) {
	t := g.t
	t.Helper()
	alice := world.Token(world.Alice)
	if got := str(g.rest("/repos/acme/api/branches/pushed/one", alice), "commit", "sha"); got != head {
		t.Errorf("REST branch at %s, pushed %s", got, head)
	}
	c := g.rest("/repos/acme/api/commits/"+first, alice)
	want := readCommit(t, w, first)
	if got := str(c, "commit", "message"); got != want.message {
		t.Errorf("REST message %q, git %q", got, want.message)
	}
	if got := parseTime(t, str(c, "commit", "author", "date")); !got.Equal(want.authored) {
		t.Errorf("REST author date %s, git %s", got, want.authored)
	}
	modes := map[string]string{}
	for _, e := range list(g.rest("/repos/acme/api/git/trees/"+first+"?recursive=1", alice), "tree") {
		modes[str(e, "path")] = str(e, "mode")
	}
	for path, mode := range map[string]string{"bin/run": "100755", "run": "120000", "data.bin": "100644"} {
		if modes[path] != mode {
			t.Errorf("REST %s mode %q, want %s", path, modes[path], mode)
		}
	}
	if got := str(g.rest("/repos/acme/api/git/ref/tags/v9.9.9", alice), "object", "sha"); got != tag {
		t.Errorf("REST tag ref at %s, pushed %s", got, tag)
	}

}

// TestPushFaultLeavesNothing: a push of a branch and a tag, of which the second fails for a
// fault of the twin's.
func TestPushFaultLeavesNothing(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	w := g.work("acme/api", world.Token(world.Alice))
	mustGitEnv(t, w, pushEnv(w), "commit", "--quiet", "--allow-empty", "-m", "Empty")
	g.twin.LeavesNothing(t, 2, func() (int, string) {
		out, err := gitWith(t, w, pushEnv(w), "-c", "http.proactiveAuth=basic", "push", "origin", "HEAD:refs/heads/both", "HEAD:refs/tags/both")
		if err != nil {
			return http.StatusInternalServerError, out
		}
		return http.StatusOK, out
	})
}
