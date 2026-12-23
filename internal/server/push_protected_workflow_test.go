package server

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ghPush is what git prints for a push to main its rule refuses.
const ghPush = `remote: error: GH006: Protected branch update failed for refs/heads/main.
remote: error: Changes must be made through a pull request.
! [remote rejected] main -> main (protected branch hook declined)`

// TestConsumerPushIsProtected is a person at a terminal, on a repository whose
// main an admin has protected: they clone it, commit, and push main, which is
// refused in GitHub's words; so is an App's push of the same commit with its
// installation token. They push the commit to a branch instead, open a pull
// request, have it approved and merge it, and pull main, which has their
// commit.
//
// Source: https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks.
// Offline: the GH006 line is documented, the violation's words are captured
// for the refs API (git-rest 255), and the reason beside the ref is a guess.
func TestConsumerPushIsProtected(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	f, apps := newMarkerWriters(t, WithGitDir(t.TempDir()))
	const repo = "/repos/" + world.RepoShop
	alice, bob, owner := world.Token(world.Alice), world.Token(world.Bob), world.Token(world.Owner)
	const rule = `{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`
	if r := f.do(http.MethodPut, repo+"/branches/main/protection", owner, rule); r.status != http.StatusOK {
		t.Fatalf("the rule: %d %s", r.status, r.body)
	}

	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	git := func(args ...string) string { t.Helper(); return runGitEnv(t, dir, env, args...) }
	remote := func(token string) string {
		return strings.Replace(f.srv.URL, "://", "://x-access-token:"+token+"@", 1) + "/" + world.RepoShop + ".git"
	}
	git("clone", "--quiet", "--branch", "main", remote(alice), ".")
	was := git("rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(dir, "ROUNDING.md"), []byte("Round half to even.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "ROUNDING.md")
	git("commit", "--quiet", "--message", "Say how prices round")
	fix := git("rev-parse", "HEAD")

	for who, token := range map[string]string{"alice": alice, "an App": apps.Token(world.Mender, world.Org, apptest.Ask{}).Token} {
		twintest.WantNothingAppended(t, f.twin, func() {
			if got := refusedPush(t, dir, env, remote(token), "main"); got != ghPush {
				t.Errorf("%s's push says\n%s\nwant\n%s", who, got, ghPush)
			}
		})
	}
	if at := git("ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(at, was) {
		t.Fatalf("main is at %s, want %s", at, was)
	}

	git("push", "--quiet", "origin", "main:rounding")
	var pull struct{ Number int }
	readerDecode(t, f.do(http.MethodPost, repo+"/pulls", alice, `{"title":"Say how prices round","head":"rounding","base":"main"}`), http.StatusCreated, &pull)
	path := fmt.Sprintf("%s/pulls/%d", repo, pull.Number)
	if r := f.do(http.MethodPost, path+"/reviews", bob, `{"event":"APPROVE"}`); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.body)
	}
	var merged struct{ Sha string }
	readerDecode(t, f.do(http.MethodPut, path+"/merge", alice, `{}`), http.StatusOK, &merged)
	git("pull", "--quiet", "--ff-only", "origin", "main")
	if at, second := git("rev-parse", "HEAD"), git("rev-parse", "HEAD^2"); at != merged.Sha || second != fix {
		t.Errorf("main is %s merging %s, want %s merging %s", at, second, merged.Sha, fix)
	}
}

// refusedPush is what git tells the pusher of a push the remote refuses: the
// remote's own lines and each ref's, trimmed.
func refusedPush(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"push"}, args...)...) //nolint:gosec // the test's own git arguments, not user input.
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir), env...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("git push %v was taken: %s", args, out)
	}
	var said []string
	for line := range strings.Lines(string(out)) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "remote:") || strings.HasPrefix(line, "!") {
			said = append(said, line)
		}
	}
	return strings.Join(said, "\n")
}
