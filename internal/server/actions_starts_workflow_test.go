package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const ledgerCI = `name: CI
run-name: "${{ github.event_name }} #${{ github.run_number }}"
on:
  push:
    branches-ignore: ['gh-readonly-queue/**', main]
  pull_request:
  merge_group:
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.ref }}
  cancel-in-progress: true
jobs:
  build:
    runs-on: [self-hosted, arm64]
    steps:
      - run: make build
  test:
    needs: build
    runs-on: [self-hosted, arm64]
    steps:
      - run: make test
`

// TestRunnerRunsAPushedWorkflow: a person pushes a workflow with git and opens a pull
// request, and nobody tells the twin of a run: GitHub's service half starts one for each
// event, and a runner that is a program of its own hears of their jobs and runs them. Main
// has a merge queue that requires test. The pull request is queued once its test passed, its
// group's run is started, and it lands on that. The log saved then loads as the same world.
// Offline: what starts a run, and whose file it is, are documented; the rest is as each rule
// of docs/actions.md says. No recording.
// https://docs.github.com/en/actions/concepts/workflows-and-actions/workflows#workflow-triggers
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#merge_group
func TestRunnerRunsAPushedWorkflow(t *testing.T) { //nolint:funlen,gocognit // one story, step by step
	t.Parallel()
	gittest.Require(t)
	app := newHookApp(t)
	w, err := world.AppReviewer(app.srv.URL + "/runner")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	blobs := newLogStore(t, t.TempDir())
	f := serveTwin(t, "", seed, twin.Config{Clock: clk, Blobs: blobs}, WithGitDir(t.TempDir()))
	covers(t, f, `"ledger"`, "actions")
	tell(t, f, ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["workflow_job","workflow_run"]}`))
	runner := &aRunner{app: app, origin: f.srv.URL, token: issuerOn(t, f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token, labels: []string{"self-hosted", "arm64"}}
	deliver(t, f, "")
	app.on(runner.hears)
	alice := func(method, path, body string, want int, into any) {
		t.Helper()
		r := f.do(method, path, world.Token(world.Alice), body)
		if r.status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
		}
		if into != nil {
			readerDecode(t, r, want, into)
		}
	}
	if r := f.do(http.MethodPatch, ledgerAPI, world.Token(world.Owner), `{"private":false}`); r.status != http.StatusOK { // for a merge queue
		t.Fatalf("%d %s", r.status, r.body)
	}
	owner := f.do(http.MethodPost, ledgerAPI+"/rulesets", world.Token(world.Owner), `{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"test"}]}},
		{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":5,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":5}}]}`)
	if owner.status != http.StatusCreated {
		t.Fatalf("%d %s", owner.status, owner.body)
	}

	dir := t.TempDir()
	git := func(args ...string) { t.Helper(); runGit(t, dir, args...) }
	git("clone", "--quiet", strings.Replace(f.srv.URL, "://", "://x-access-token:"+world.Token(world.Alice)+"@", 1)+"/"+world.RepoLedger+".git", ".")
	git("config", "user.name", "Alice")
	git("config", "user.email", "alice@acme.test")
	git("checkout", "--quiet", "-b", "ci")
	for path, text := range map[string]string{".github/workflows/ci.yml": ledgerCI, "fix.txt": "x\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "--quiet", "--message", "Test every change")
	git("push", "--quiet", "origin", "ci")
	type run struct {
		ID                               int64
		Name, Event, Status, Path, Title string
		DisplayTitle                     string `json:"display_title"`
		Conclusion                       *string
		HeadSHA                          string `json:"head_sha"`
		HeadBranch                       string `json:"head_branch"`
		Actor                            struct{ Login string }
	}
	runs := func() []string {
		t.Helper()
		var page struct {
			WorkflowRuns []run `json:"workflow_runs"`
		}
		alice(http.MethodGet, ledgerAPI+"/actions/runs", "", http.StatusOK, &page)
		out := []string{}
		for _, r := range slices.Backward(page.WorkflowRuns) {
			state := r.Status
			if r.Conclusion != nil {
				state = *r.Conclusion
			}
			branch, _, _ := strings.Cut(r.HeadBranch, "/pr-")
			out = append(out, fmt.Sprintf("%s by %s on %s: %s", r.DisplayTitle, r.Actor.Login, branch, state))
		}
		return out
	}
	want := func(what string, want ...string) {
		t.Helper()
		if got := runs(); !slices.Equal(got, want) {
			t.Fatalf("%s: %q, want %q", what, got, want)
		}
	}
	want("pushed", "push #1 by alice on ci: queued")
	deliver(t, f, "")
	want("run", "push #1 by alice on ci: success")
	alice(http.MethodGet, ledgerAPI+"/actions/workflows/ci.yml", "", http.StatusOK, nil) // though main hasn't the file yet
	var pull struct {
		Number int
		NodeID string `json:"node_id"`
	}
	alice(http.MethodPost, ledgerAPI+"/pulls", `{"title":"Test every change","head":"ci","base":"main"}`, http.StatusCreated, &pull)
	want("opened", "push #1 by alice on ci: success", "pull_request #2 by alice on ci: queued")
	alice(http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge", ledgerAPI, pull.Number), "", http.StatusMethodNotAllowed, nil)
	deliver(t, f, "")
	var queued struct{ Errors []json.RawMessage }
	alice(http.MethodPost, "/graphql", fmt.Sprintf(`{"query":"mutation { enqueuePullRequest(input: {pullRequestId: \"%s\"}) { mergeQueueEntry { position } } }"}`, pull.NodeID), http.StatusOK, &queued)
	if len(queued.Errors) > 0 {
		t.Fatalf("%s", queued.Errors)
	}
	want("queued", "push #1 by alice on ci: success", "pull_request #2 by alice on ci: success", "merge_group #3 by github-merge-queue[bot] on gh-readonly-queue/main: queued")
	deliver(t, f, "")
	var after struct{ Merged bool }
	alice(http.MethodGet, fmt.Sprintf("%s/pulls/%d", ledgerAPI, pull.Number), "", http.StatusOK, &after)
	if !after.Merged {
		t.Error("it didn't land on its group's test")
	}
	if want := slices.Repeat([]string{"build success", "test success"}, 3); !slices.Equal(runner.took, want) {
		t.Errorf("the runner ran %q", runner.took)
	}
	d := deliver(t, f, "")
	for _, w := range d.Withheld {
		if strings.HasPrefix(w.Event, "workflow_") {
			t.Errorf("withheld: %+v", w)
		}
	}
	if !d.Settled {
		t.Error("deliveries are left")
	}

	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	clk, err = clock.NewStep(clk.Now(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	again, err := twintest.Seeded(twin.Config{Clock: clk, Rand: rng.New(1), Blobs: blobs}, []byte(saved))
	if err != nil {
		t.Fatal(err)
	}
	var same strings.Builder
	if err := errors.Join(again.Save(&same), again.Close()); err != nil || same.String() != saved {
		t.Errorf("the saved log loads as another (%v)", err)
	}
}

// TestRunsThatArentStarted: what the twin can't start from a workflow file is no secret. The
// push goes through; the lists that would lack the run are refused, with its file and the
// reason, and no other; and a harness that tells of the run, dismisses it or turns starting
// off has them back.
func TestRunsThatArentStarted(t *testing.T) { //nolint:funlen // one repository, step by step
	t.Parallel()
	alice := newLifecycleClient(t)
	ask := func(method, path, body string, want int) reply {
		t.Helper()
		r := alice.do(method, path, body)
		if r.status != want {
			t.Errorf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
		}
		return r
	}
	const repo = "/repos/" + world.RepoAPI
	put := func(file, text string) reply {
		t.Helper()
		return ask(http.MethodPut, repo+"/contents/.github/workflows/"+file, fmt.Sprintf(`{"message":"Add %s","branch":"rework-routes","content":%q}`, file, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	}
	job := "jobs: {a: {runs-on: x, steps: [{run: a}]}}\n"
	var made struct{ Commit struct{ SHA string } }
	readerDecode(t, put("deploy.yml", "name: Deploy\non: push\njobs: {ship: {runs-on: x, environment: prod, steps: [{run: ship}]}}\n"), http.StatusCreated, &made)
	sha := made.Commit.SHA

	type listed struct {
		StartRuns    bool            `json:"start_runs"`
		Repositories map[string]bool `json:"repositories"`
		NotStarted   []struct {
			Repo, Path, Event, SHA, Branch, Actor string
			RefusedBy                             string `json:"refused_by"`
			Reasons                               []string
		} `json:"not_started"`
	}
	actions := func() (out listed) {
		t.Helper()
		readerDecode(t, alice.do(http.MethodGet, "/_twin/actions", ""), http.StatusOK, &out)
		return out
	}
	is := actions()
	if len(is.NotStarted) != 1 || !is.StartRuns || len(is.Repositories) != 0 {
		t.Fatalf("%+v", is)
	}
	if n := is.NotStarted[0]; n.Repo != world.RepoAPI || n.Path != ".github/workflows/deploy.yml" || n.Event != "push" || n.SHA != sha || n.Branch != "rework-routes" ||
		n.Actor != world.Alice || n.RefusedBy != "twin" || len(n.Reasons) != 1 || !strings.HasPrefix(n.Reasons[0], "jobs.ship.environment: unplanned-environment: ") {
		t.Errorf("%+v", n)
	}
	const name = ".github/workflows/deploy.yml, for push at "
	for _, path := range []string{"/runs", "/runs?branch=rework-routes", "/runs?head_sha=" + sha, "/runs?event=push&actor=ALICE", "/workflows", "/workflows/deploy.yml", "/workflows/deploy.yml/runs"} {
		if r := ask(http.MethodGet, repo+"/actions"+path, "", http.StatusNotImplemented); !strings.Contains(r.body, name) || !strings.Contains(r.body, "unplanned-environment") {
			t.Errorf("%s: %s", path, r.body)
		}
	}
	for _, path := range []string{"/runs?event=pull_request", "/runs?branch=main", "/runs?actor=bob", "/runs?created=<2026-01-01", "/workflows/ci.yml", "/workflows/ci.yml/runs"} {
		ask(http.MethodGet, repo+"/actions"+strings.ReplaceAll(path, "<", "%3C"), "", http.StatusOK)
	}

	tellEvent(alice, world.Alice, "workflow_run_requested", map[string]any{
		"repo": world.RepoAPI, "path": ".github/workflows/deploy.yml", "name": "Deploy", "event": "push", "sha": sha, "branch": "rework-routes", "title": "Deploy",
		"jobs": []any{map[string]any{"key": "ship", "name": "ship", "labels": []string{"x"}}},
	})
	ask(http.MethodGet, repo+"/actions/runs", "", http.StatusOK)
	if is := actions(); len(is.NotStarted) != 0 {
		t.Errorf("told, and still there: %+v", is.NotStarted)
	}

	if r := ask(http.MethodPost, "/_twin/actions", `{"repo":"acme/none","start_runs":false}`, http.StatusUnprocessableEntity); !strings.Contains(r.body, "acme/none") {
		t.Errorf("%s", r.body)
	}
	ask(http.MethodPost, "/_twin/actions", `{"repo":"acme/api"}`, http.StatusBadRequest)
	ask(http.MethodPost, "/_twin/actions", `{"repo":"acme/api","start_runs":false}`, http.StatusOK)
	count := func() int {
		t.Helper()
		var page struct {
			TotalCount int `json:"total_count"`
		}
		readerDecode(t, alice.do(http.MethodGet, repo+"/actions/runs?event=pull_request", ""), http.StatusOK, &page)
		return page.TotalCount
	}
	was := count()
	ask(http.MethodPost, "/_twin/actions", `{"repo":"acme/api","start_runs":true}`, http.StatusOK)
	bad := func(file string) { put(file, "on: push\nnope: 1\n") }
	lists := func(want int) { t.Helper(); ask(http.MethodGet, repo+"/actions/runs", "", want) }
	bad("bad1.yml") // and deploy.yml again
	bad("bad2.yml")
	lists(http.StatusNotImplemented)
	ask(http.MethodPost, "/_twin/actions/dismiss", `{"repo":"acme/api","path":".github/workflows/bad1.yml"}`, http.StatusOK)
	left := actions().NotStarted
	if len(left) != 3 || left[0].Path != ".github/workflows/deploy.yml" { // of two pushes, and bad2.yml of the second
		t.Errorf("one dismissed: %+v", left)
	}
	ask(http.MethodPost, "/_twin/actions/dismiss", `{"repo":"acme/api","path":".github/workflows/bad1.yml"}`, http.StatusUnprocessableEntity)
	ask(http.MethodPost, "/_twin/actions/dismiss", `{"repo":"acme/api"}`, http.StatusOK)
	lists(http.StatusOK)
	bad("bad3.yml")
	lists(http.StatusNotImplemented)
	ask(http.MethodPost, "/_twin/actions", `{"repo":"acme/api","start_runs":false}`, http.StatusOK)
	lists(http.StatusOK)
	put("one.yml", "on: pull_request\n"+job)
	if count() != was || !maps.Equal(actions().Repositories, map[string]bool{world.RepoAPI: false}) {
		t.Error("turned off, a push starts a run")
	}
	ask(http.MethodPost, "/_twin/actions", `{"repo":"acme/api","start_runs":true}`, http.StatusOK)
	put("two.yml", "on: pull_request\n"+job)
	if got := count(); got != was+2 { // of both files
		t.Errorf("%d runs, want %d", got, was+2)
	}
}

// TestMissingRunsAreSaid: a second push to a pull request whose workflow cancels its older
// runs, which the twin can't do yet, leaves a commit without its checks. Whoever reads those
// is told what is missing: in a header over REST, in the answer's extensions over GraphQL.
func TestMissingRunsAreSaid(t *testing.T) { //nolint:funlen // one commit, read each way
	t.Parallel()
	alice := newLifecycleClient(t)
	const repo = "/repos/" + world.RepoAPI
	var sha string
	put := func(file, text string) {
		t.Helper()
		var made struct{ Commit struct{ SHA string } }
		readerDecode(t, alice.do(http.MethodPut, repo+"/contents/"+file, fmt.Sprintf(`{"message":"Add","branch":"rework-routes","content":%q}`, base64.StdEncoding.EncodeToString([]byte(text)))), http.StatusCreated, &made)
		sha = made.Commit.SHA
	}
	paths := func() []string {
		return []string{"/commits/" + sha + "/check-runs", "/commits/" + sha + "/check-suites", "/commits/" + sha + "/status", "/pulls/11"}
	}
	says := func(path, want string) {
		t.Helper()
		if r := alice.do(http.MethodGet, repo+path, ""); r.status != http.StatusOK || r.header.Get("X-Twin-Missing-Runs") != want {
			t.Errorf("%s: %d, %q, want %q", path, r.status, r.header.Get("X-Twin-Missing-Runs"), want)
		}
	}
	extensions := func(selection string) string {
		t.Helper()
		var out struct{ Extensions json.RawMessage }
		body, err := json.Marshal(map[string]string{"query": `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { ` + selection + ` } } }`})
		if err != nil {
			t.Fatal(err)
		}
		readerDecode(t, alice.do(http.MethodPost, "/graphql", string(body)), http.StatusOK, &out)
		return string(out.Extensions)
	}
	const rollup, state = `commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }`, `...on PullRequest { mergeStateStatus }`
	put(".github/workflows/ci.yml", "name: CI\non: pull_request\nconcurrency: {group: '${{ github.workflow }}-${{ github.ref }}', cancel-in-progress: true}\njobs: {build: {runs-on: x, steps: [{run: a}]}}\n")
	for _, path := range paths() {
		says(path, "")
	}
	put("next.txt", "x")
	missing := ".github/workflows/ci.yml for pull_request at " + sha + "; see GET /_twin/actions"
	for _, path := range paths() {
		says(path, missing)
	}
	says("/pulls", "")
	for _, selection := range []string{rollup, state} {
		if got := extensions(selection); !strings.Contains(got, `"twin":{"missing_runs":[{"repo":"acme/api","path":".github/workflows/ci.yml","event":"pull_request","sha":"`+sha+`","reasons":["unplanned-concurrency: `) ||
			!strings.Contains(got, `"see":"GET /_twin/actions"`) {
			t.Errorf("%s: %s", selection, got)
		}
	}
	if got := extensions("title"); got != "" {
		t.Errorf("a title: %s", got)
	}
	ask := alice.do(http.MethodPost, "/_twin/actions/dismiss", `{"repo":"acme/api"}`)
	if ask.status != http.StatusOK {
		t.Fatal(ask.body)
	}
	for _, path := range paths() {
		says(path, "")
	}
	if got := extensions(rollup + " mergeStateStatus"); got != "" {
		t.Errorf("dismissed: %s", got)
	}

	// A check that the missing run would have holds the merge state of both APIs, though a
	// status of its name passed.
	if r := alice.do(http.MethodPost, "/_twin/events", `{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"checks":{"required":[{"context":"build"}]}}}}`); r.status != http.StatusOK {
		t.Fatal(r.body)
	}
	put("last.txt", "x")
	merge := func(rest, graphql string) {
		t.Helper()
		var pull struct {
			State string `json:"mergeable_state"`
		}
		readerDecode(t, alice.do(http.MethodGet, repo+"/pulls/11", ""), http.StatusOK, &pull)
		var data struct {
			Repository struct {
				PullRequest struct{ MergeStateStatus string }
			}
		}
		alice.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { mergeStateStatus } } }`, &data)
		if got := data.Repository.PullRequest.MergeStateStatus; pull.State != rest || got != graphql {
			t.Errorf("%s and %s, want %s and %s", pull.State, got, rest, graphql)
		}
	}
	if r := alice.do(http.MethodPost, repo+"/statuses/"+sha, `{"state":"success","context":"build"}`); r.status != http.StatusCreated {
		t.Fatal(r.body)
	}
	merge("blocked", "BLOCKED")
	if r := alice.do(http.MethodPut, repo+"/pulls/11/merge", ""); r.status != http.StatusMethodNotAllowed || !strings.Contains(r.body, `\"build\" is expected`) {
		t.Errorf("%d %s", r.status, r.body)
	}
	alice.do(http.MethodPost, "/_twin/actions/dismiss", `{"repo":"acme/api"}`)
	merge("clean", "CLEAN")
}

// TestPushedPermissionsReachTheToken: a workflow file that is pushed says what its jobs'
// tokens may do, and what one of them pushes starts nothing.
// https://docs.github.com/en/actions/concepts/security/github_token#when-github_token-triggers-workflow-runs
func TestPushedPermissionsReachTheToken(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart(), WithGitDir(t.TempDir()))
	const repo = "/repos/" + world.RepoAPI
	alice := world.Token(world.Alice)
	text := "on: push\npermissions: {issues: write}\njobs:\n  bot:\n    runs-on: x\n    permissions: {contents: write, pull-requests: read}\n    steps: [{run: a}]\n  other: {runs-on: x, steps: [{run: a}]}\n"
	j.call(alice, http.MethodPut, repo+"/contents/.github/workflows/bot.yml", fmt.Sprintf(`{"message":"Add","branch":"rework-routes","content":%q}`, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	runs := func() []any {
		t.Helper()
		list, _ := j.call(alice, http.MethodGet, repo+"/actions/runs?event=push&branch=rework-routes", "", http.StatusOK)["workflow_runs"].([]any)
		return list
	}
	before := len(runs())
	run := child(t, j.call(alice, http.MethodGet, repo+"/actions/runs", "", http.StatusOK), "workflow_runs")
	jobs, _ := j.call(alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%.0f/jobs", repo, run["id"]), "", http.StatusOK)["jobs"].([]any)
	tokens := map[string]issuedJobToken{}
	for _, job := range jobs {
		job, _ := job.(map[string]any)
		id, _ := job["id"].(float64)
		tokens[fmt.Sprint(job["name"])] = j.starts(world.RepoAPI, int64(id))
	}
	if want := map[string]string{"contents": "write", "pull_requests": "read", "metadata": "read"}; !maps.Equal(tokens["bot"].Permissions, want) {
		t.Errorf("the job's own: %v", tokens["bot"].Permissions)
	}
	if want := map[string]string{"issues": "write", "metadata": "read"}; !maps.Equal(tokens["other"].Permissions, want) {
		t.Errorf("the workflow's: %v", tokens["other"].Permissions)
	}
	dir := t.TempDir()
	git := func(args ...string) { t.Helper(); runGit(t, dir, args...) }
	git("clone", "--quiet", "--branch", "rework-routes", strings.Replace(j.f.srv.URL, "://", "://x-access-token:"+tokens["bot"].Token+"@", 1)+"/"+world.RepoAPI+".git", ".")
	git("-c", "user.name=bot", "-c", "user.email=bot@acme.test", "commit", "--quiet", "--allow-empty", "--message", "By a job")
	was := j.head(world.RepoAPI, "rework-routes")
	git("push", "--quiet", "origin", "rework-routes")
	if j.head(world.RepoAPI, "rework-routes") == was {
		t.Error("the job's push moved nothing")
	}
	var is struct {
		NotStarted []any `json:"not_started"`
	}
	readerDecode(t, j.f.do(http.MethodGet, "/_twin/actions", "", ""), http.StatusOK, &is)
	if now := len(runs()); now != before || len(is.NotStarted) != 0 {
		t.Errorf("%d runs, and were %d; missing %v", now, before, is.NotStarted)
	}
}

// TestRepairOfALogWithWorkflowFiles: a log that v0.0.8 saved of a repository with a workflow
// file, where no push started a run, has runs put in as it loads, which moves the IDs of what
// comes after. The release notes' jq gives the log as it was.
func TestRepairOfALogWithWorkflowFiles(t *testing.T) {
	t.Parallel()
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq isn't installed, and the release notes' repair needs it")
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w := story.New(start)
	w.User("alice")
	w.User("bob")
	w.Do("alice", orgdomain.RepoCreated{Owner: "alice", Name: "site", Visibility: orgdomain.Public, AutoInit: true, NoWorkflowRuns: true})
	w.Wait(orgdomain.SetupTime)
	site := w.Repo("alice/site").By("alice")
	site.Branch("main").Push(story.Commit("Add CI").File(".github/workflows/ci.yml", "on: push\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"))
	site.OpenIssue("bob", "It is down")
	site.Issue(1).By("alice").Comment("Still").Pin()
	site.Issue(1).By("alice").React(prdomain.Heart)
	want, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	saved := strings.ReplaceAll(string(want), `,"no_workflow_runs":true`, "")
	load := func(log []byte) error {
		_, err := eventlog.Load(bytes.NewReader(log), nil, domains.All)
		return err //nolint:wrapcheck // for the test to see
	}
	if err := load([]byte(saved)); saved == string(want) || err == nil {
		t.Errorf("the log as v0.0.8 saved it: %v", err)
	}
	notes, err := os.ReadFile("../../docs/releases/v0.0.9.md")
	if err != nil {
		t.Fatal(err)
	}
	_, program, found := strings.Cut(string(notes), "jq -c '")
	program, _, ends := strings.Cut(program, "' saved.jsonl > repaired.jsonl")
	if !found || !ends {
		t.Fatal("the release notes have no repair")
	}
	cmd := exec.CommandContext(t.Context(), jq, "-c", program) //nolint:gosec // the command under test
	cmd.Stdin = strings.NewReader(saved)
	repaired, err := cmd.Output()
	if err != nil {
		t.Fatalf("jq: %v", err)
	}
	if err := load(repaired); err != nil || string(repaired) != string(want) {
		t.Errorf("%v\n%s\nwant\n%s", err, repaired, want)
	}
}
