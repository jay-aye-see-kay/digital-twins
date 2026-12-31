package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerChecksOutTestMerge is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): what a CI runner does for a
// pull request (actions/checkout's default ref for pull_request events).
// alice opens a pull request adding a file while main gains another; the
// runner reads merge_commit_sha, fetches refs/pull/N/merge with git, and
// checks out the merged tree: both files, the commit REST and GraphQL name,
// parents main's tip and the head. Once the pull request is closed, the ref
// is gone from a fresh fetch.
//
// Sources: "Get a pull request" (merge_commit_sha),
// https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request;
// "Checking out pull requests locally",
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/reviewing-changes-in-pull-requests/checking-out-pull-requests-locally;
// GITHUB_REF for pull_request events (refs/pull/N/merge),
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request.
// The ref's lifetime (open and clean only, gone on a close) is believed, not
// captured; the commit's SHA is the twin's own, as for merge_commit_sha.
func TestConsumerChecksOutTestMerge(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)

	number := openBehindBase(t, alice)

	p := alice.object(alice.do(http.MethodGet, "/repos/acme/api/pulls/"+number, ""), http.StatusOK)
	merge, head := fmt.Sprint(p["merge_commit_sha"]), fmt.Sprint(field(t, p, "head")["sha"])
	main := fmt.Sprint(field(t, alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK), "object")["sha"])
	var data struct {
		Repository struct {
			PullRequest struct{ PotentialMergeCommit struct{ Oid string } }
		}
	}
	alice.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:`+number+`) { potentialMergeCommit { oid } } } }`, &data)
	if p["mergeable"] != true || len(merge) != 40 || data.Repository.PullRequest.PotentialMergeCommit.Oid != merge {
		t.Fatalf("mergeable %v, merge_commit_sha %v, potentialMergeCommit %q", p["mergeable"], p["merge_commit_sha"], data.Repository.PullRequest.PotentialMergeCommit.Oid)
	}

	// The runner: init, fetch the merge ref, check it out.
	remote := strings.Replace(alice.srv.URL, "://", "://x-access-token:"+alice.token+"@", 1) + "/acme/api.git"
	dir := t.TempDir()
	runner := func(args ...string) string { t.Helper(); return runGit(t, dir, args...) }
	runner("init", "--quiet")
	runner("fetch", "--quiet", "--no-tags", remote, "+refs/pull/"+number+"/merge:refs/remotes/pull/"+number+"/merge")
	runner("checkout", "--quiet", "--detach", "refs/remotes/pull/"+number+"/merge")
	if got := runner("rev-parse", "HEAD"); got != merge {
		t.Errorf("checked out %s, merge_commit_sha %s", got, merge)
	}
	if got := runner("rev-parse", "HEAD^1", "HEAD^2"); got != main+"\n"+head {
		t.Errorf("parents %q, want main %s and head %s", got, main, head)
	}
	for _, f := range []string{"ci-head.txt", "ci-base.txt"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("the merged tree has no %s: %v", f, err)
		}
	}

	// Closed: the ref is gone.
	alice.object(alice.do(http.MethodPatch, "/repos/acme/api/pulls/"+number, `{"state":"closed"}`), http.StatusOK)
	if out := runner("ls-remote", remote, "refs/pull/"+number+"/*"); strings.Contains(out, "/merge") || !strings.Contains(out, "/head") {
		t.Errorf("after the close, ls-remote says:\n%s", out)
	}
}

// TestConsumerReportsOnTestMerge is an ordinary client workflow over the real HTTP server (not a
// fidelity recording): a CI system that builds refs/pull/N/merge reports on the commit that it built,
// with a status, a check suite and a check run, and deploys it for a preview, whose auto_merge finds
// main in it. REST and GraphQL read the reports back, the repository's webhook hears of each, and the
// pull request's own rollup, of its head, doesn't have them. A test merge takes them once the pull
// request is closed too, when merge_commit_sha still names it.
//
// Sources: the same, and "Create a commit status",
// https://docs.github.com/en/rest/commits/statuses#create-a-commit-status. That GitHub takes a report
// on a test merge is believed: nothing says that it has to be on a branch.
func TestConsumerReportsOnTestMerge(t *testing.T) {
	t.Parallel()
	f := serveImage(t, twintest.Base(t), time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC))
	call := func(token, method, path, body string, want int) map[string]any {
		t.Helper()
		var out map[string]any
		readerDecode(t, f.do(method, "/repos/acme/api"+path, token, body), want, &out)
		return out
	}
	alice := world.Token(world.Alice)
	call(world.Token(world.Owner), http.MethodPost, "/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["status","check_suite","check_run","deployment"]}`, http.StatusCreated)
	const pull = "/pulls/3"
	p := call(alice, http.MethodGet, pull, "", http.StatusOK)
	merge := fmt.Sprint(p["merge_commit_sha"])
	if p["state"] != "open" || len(merge) != 40 || merge == field(t, p, "head")["sha"] {
		t.Fatalf("state %v, merge_commit_sha %v", p["state"], p["merge_commit_sha"])
	}

	seq := f.twin.Status().Seq
	call(alice, http.MethodPost, "/statuses/"+merge, `{"state":"success","context":"ci/merge"}`, http.StatusCreated)
	call(world.CIAppToken, http.MethodPost, "/check-suites", `{"head_sha":"`+merge+`"}`, http.StatusCreated)
	call(world.CIAppToken, http.MethodPost, "/check-runs", `{"name":"build","head_sha":"`+merge+`","status":"completed","conclusion":"failure"}`, http.StatusCreated)
	call(alice, http.MethodPost, "/deployments", `{"ref":"`+merge+`","environment":"preview","required_contexts":["ci/merge"]}`, http.StatusCreated)
	heard := map[string]bool{}
	for _, d := range owedAfter(t, f, seq) {
		if d.State == "withheld" || !strings.Contains(d.Body, merge) {
			t.Errorf("%s %s, %s %s: %s", d.Event, d.Action, d.State, d.Reason, d.Body)
		}
		heard[d.Event] = true
	}
	for _, event := range []string{"status", "check_run", "deployment"} {
		if !heard[event] {
			t.Errorf("no webhook of a %s: %v", event, heard)
		}
	}

	if got := call(alice, http.MethodGet, "/commits/"+merge+"/status", "", http.StatusOK); got["state"] != "success" || got["sha"] != merge {
		t.Errorf("combined status: %v", got)
	}
	if got := call(alice, http.MethodGet, "/commits/"+merge+"/check-runs", "", http.StatusOK); got["total_count"] != float64(1) {
		t.Errorf("check runs: %v", got)
	}
	r := f.query(alice, `{ repository(owner: "acme", name: "api") { object(oid: "`+merge+`") { ... on Commit { status { state } statusCheckRollup { state } } }
		pullRequest(number: 3) { potentialMergeCommit { oid } statusCheckRollup { contexts(first: 100) { nodes { ... on StatusContext { context } } } } } } }`)
	if !strings.Contains(r.body, `"object":{"status":{"state":"SUCCESS"},"statusCheckRollup":{"state":"FAILURE"}}`) ||
		!strings.Contains(r.body, `"potentialMergeCommit":{"oid":"`+merge+`"}`) || strings.Contains(r.body, "ci/merge") {
		t.Errorf("GraphQL: %s", r.body)
	}

	call(alice, http.MethodPatch, pull, `{"state":"closed"}`, http.StatusOK)
	call(alice, http.MethodPost, "/statuses/"+merge, `{"state":"failure","context":"ci/merge"}`, http.StatusCreated)
	call(alice, http.MethodPost, "/statuses/"+strings.Repeat("0", 40), `{"state":"failure"}`, http.StatusUnprocessableEntity)
}

// newGitClient is newLifecycleClient's twin, serving clones too.
func newGitClient(t *testing.T) lifecycleClient {
	t.Helper()
	c, _ := newLifecycleTwin(t, WithGitDir(t.TempDir()))
	return c
}

// runGit runs git in dir, as a consumer's runner would, and is its output.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return runGitEnv(t, dir, nil, args...)
}

// runGitEnv is runGit with more environment.
func runGitEnv(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// openBehindBase has alice open a pull request adding a file from a new
// branch, then the owner adds another to protected main. The test merge
// holds both files. Returns the pull request number.
func openBehindBase(t *testing.T, alice lifecycleClient) string {
	t.Helper()
	tip := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	sha := fmt.Sprint(field(t, tip, "object")["sha"])
	alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/ci-merge","sha":"`+sha+`"}`), http.StatusCreated)
	put := func(c lifecycleClient, path, branch string) {
		t.Helper()
		content := base64.StdEncoding.EncodeToString([]byte(path + "\n"))
		c.object(c.do(http.MethodPut, "/repos/acme/api/contents/"+path, `{"message":"Add `+path+`","content":"`+content+`","branch":"`+branch+`"}`), http.StatusCreated)
	}
	put(alice, "ci-head.txt", "ci-merge")
	opened := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"CI","head":"ci-merge","base":"main"}`), http.StatusCreated)
	owner := alice
	owner.token = world.Token(world.Owner)
	put(owner, "ci-base.txt", "main")
	return fmt.Sprint(opened["number"])

}
