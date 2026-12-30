package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// testOnPush is a workflow of one job, which main asks for.
const testOnPush = `name: CI
on: push
jobs:
  test:
    runs-on: self-hosted
    steps: [{run: make test}]
`

// TestPushToMerge is the way of a change through the twin, over HTTP alone, with what each step is
// refused on the way: git pushes a branch, its workflow starts, a runner's check passes,
// auto-merge merges, the head is deleted, a runner rule runs what the merge started, and a webhook
// is told of it all, in order. Offline and believed, not a recording; each rule's own test has its
// source.
func TestPushToMerge(t *testing.T) { //nolint:funlen,gocognit // one change, step by step
	t.Parallel()
	gittest.Require(t)
	h := newOrgHooks(t, newHookApp(t), `"push","workflow_job","pull_request"`)
	owner := func(method, path, body string, status int) {
		t.Helper()
		if r := h.f.do(method, ledgerAPI+path, world.Token(world.Owner), body); r.status != status {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}
	owner(http.MethodPatch, "", `{"allow_auto_merge":true,"delete_branch_on_merge":true}`, http.StatusOK)
	owner(http.MethodPut, "/branches/main/protection", `{"required_status_checks":{"strict":false,"contexts":["test"]},"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null}`, http.StatusOK)
	deliver(t, h.f, "")
	h.all.received()
	start := h.f.twin.Status().Seq
	// refused is a write that isn't taken: it changes nothing, and nothing follows from it.
	refused := func(what string, status int, says string, r reply) {
		t.Helper()
		if r.status != status || !strings.Contains(r.body, says) {
			t.Errorf("%s: %d %s, want %d with %q", what, r.status, r.body, status, says)
		}
	}

	dir := t.TempDir()
	git := func(as string, args ...string) (string, error) {
		t.Helper()
		if args[0] == "push" {
			args = slices.Insert(args, 1, strings.Replace(h.f.srv.URL, "://", "://x-access-token:"+world.Token(as)+"@", 1)+"/"+world.RepoLedger+".git")
		}
		cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // the test's own git
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	runGit(t, dir, "clone", "--quiet", strings.Replace(h.f.srv.URL, "://", "://x-access-token:"+world.Token(world.Alice)+"@", 1)+"/"+world.RepoLedger+".git", ".")
	if err := os.MkdirAll(filepath.Join(dir, ".github/workflows"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".github/workflows/ci.yml"), []byte(testOnPush), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "-c", "user.name=Alice", "-c", "user.email=alice@acme.test", "commit", "--quiet", "--message", "Test every push")
	sha := strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))
	for _, no := range []struct{ who, as, to, says string }{
		{"a reader", world.Dana, "HEAD:refs/heads/ci", "403"},
		{"a writer past the check", world.Alice, "HEAD:refs/heads/main", `Required status check "test" is expected.`},
	} {
		if out, err := git(no.as, "push", no.to); err == nil || !strings.Contains(out, no.says) {
			t.Errorf("a push by %s: %v\n%s", no.who, err, out)
		}
	}
	if out, err := git(world.Alice, "push", "HEAD:refs/heads/ci"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	var pull struct {
		Number int    `json:"number"`
		NodeID string `json:"node_id"`
	}
	r := h.f.do(http.MethodPost, ledgerAPI+"/pulls", world.Token(world.Alice), `{"title":"Test every push","head":"ci","base":"main"}`)
	if err := json.Unmarshal([]byte(r.body), &pull); err != nil || r.status != http.StatusCreated {
		t.Fatalf("%d %s", r.status, r.body)
	}
	path := fmt.Sprintf("%s/pulls/%d", ledgerAPI, pull.Number)
	enable := func(as string) reply {
		t.Helper()
		return h.f.query(world.Token(as), fmt.Sprintf(`mutation { enablePullRequestAutoMerge(input: {pullRequestId: %q, mergeMethod: SQUASH}) { pullRequest { state } } }`, pull.NodeID))
	}
	refused("a merge before its check", http.StatusMethodNotAllowed, `Required status check \"test\" is in progress.`, h.f.do(http.MethodPut, path+"/merge", world.Token(world.Alice), ""))
	refused("auto-merge by a reader", http.StatusOK, `"errors"`, enable(world.Dana))
	if r := enable(world.Alice); strings.Contains(r.body, `"errors"`) {
		t.Fatalf("auto-merge: %s", r.body)
	}

	var runs struct {
		CheckRuns []struct {
			ID int64 `json:"id"`
		} `json:"check_runs"`
	}
	r = h.f.do(http.MethodGet, ledgerAPI+"/commits/"+sha+"/check-runs", world.Token(world.Alice), "")
	if err := json.Unmarshal([]byte(r.body), &runs); err != nil || len(runs.CheckRuns) != 1 {
		t.Fatalf("the push's jobs: %s", r.body)
	}
	report := func(as, members string) reply {
		t.Helper()
		return h.f.do(http.MethodPost, "/__control/events", "", fmt.Sprintf(`{"actor":%q,"type":"check_run_updated","payload":{"repo":"acme/ledger","run":%d,%s}}`, as, runs.CheckRuns[0].ID, members))
	}
	const actions = "github-actions[bot]"
	refused("a report by a person", http.StatusUnprocessableEntity, "is not an App", report(world.Alice, `"conclusion":"success"`))
	refused("a job that ends before it starts", http.StatusUnprocessableEntity, "started without saying on which runner", report(actions, `"conclusion":"success"`))
	refused("a job that ends as none does", http.StatusUnprocessableEntity, "conclusion", report(actions, `"conclusion":"neutral",`+jobRunner))
	for _, step := range []string{`"status":"in_progress",` + jobRunner, `"conclusion":"success"`} {
		if r := report(actions, step); r.status != http.StatusOK {
			t.Fatalf("%s: %d %s", step, r.status, r.body)
		}
	}
	refused("a second end", http.StatusUnprocessableEntity, "which has finished", report(actions, `"conclusion":"failure"`))

	var after struct {
		Merged   bool `json:"merged"`
		MergedBy struct {
			Login string `json:"login"`
		} `json:"merged_by"`
	}
	if err := json.Unmarshal([]byte(h.f.do(http.MethodGet, path, world.Token(world.Alice), "").body), &after); err != nil || !after.Merged || after.MergedBy.Login != world.Alice {
		t.Errorf("once its check passed: %+v, %v", after, err)
	}
	refused("the head, deleted", http.StatusNotFound, "", h.f.do(http.MethodGet, ledgerAPI+"/branches/ci", world.Token(world.Alice), ""))

	// The merge's own run, on main, has nobody to run it until a rule does, once time gets there.
	refused("a rule for an end that no job has", http.StatusUnprocessableEntity, `no runner ends a job as \"neutral\"`,
		h.f.do(http.MethodPost, "/__control/runners", "", `{"run_for":5,"outcome":{"conclusion":"neutral"}}`))
	for _, ask := range [][2]string{{"/__control/runners", `{"name":"test","start_after":1,"run_for":5,"outcome":{"conclusion":"success","log":"ok\n"}}`}, {"/__control/clock", `{"advance":"1m"}`}} {
		if r := h.f.do(http.MethodPost, ask[0], "", ask[1]); r.status != http.StatusOK {
			t.Fatalf("%s: %d %s", ask[0], r.status, r.body)
		}
	}
	if r := h.f.do(http.MethodGet, ledgerAPI+"/commits/main/check-runs", world.Token(world.Alice), ""); !strings.Contains(r.body, `"conclusion":"success"`) {
		t.Errorf("the merge's run, by a rule: %s", r.body)
	}

	events := h.f.twin.EventsAfter(start)
	made := make([]string, 0, len(events))
	for _, ev := range events {
		made = append(made, fmt.Sprintf("%s by %s", ev.Type(), ev.Actor))
	}
	if want := []string{
		"commits_pushed by alice", "workflow_run_requested by alice", "check_run_created by " + actions,
		"pr_opened by alice", "auto_merge_enabled by alice",
		"check_run_updated by " + actions, "check_run_updated by " + actions,
		"pr_merged by alice", "workflow_run_requested by alice", "head_ref_deleted by alice", "check_run_created by " + actions,
		"runner_scripted by twin", "check_run_updated by " + actions, "check_run_updated by " + actions,
	}; !slices.Equal(made, want) {
		t.Errorf("written:\n%q\nwant\n%q", made, want)
	}
	deliver(t, h.f, "")
	if got, want := h.all.received(), []string{
		"push", "workflow_job queued", "pull_request opened", "pull_request auto_merge_enabled", "workflow_job in_progress", "workflow_job completed",
		"push", "pull_request closed", "push", "workflow_job queued",
		"workflow_job in_progress", "workflow_job completed",
	}; !slices.Equal(got, want) {
		t.Errorf("the webhook heard\n%q\nwant\n%q", got, want)
	}
}
