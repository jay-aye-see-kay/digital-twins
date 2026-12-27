package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const flakyCI = `name: CI
on: pull_request
jobs:
  test:
    runs-on: ubuntu-latest
    strategy: {fail-fast: false, matrix: {go: ['1.25', '1.26']}}
    steps: [{run: make test}]
  deploy:
    needs: test
    runs-on: [self-hosted, prod]
    steps: [{run: make deploy}]
`

// flakyRules: the tests take a minute and a half, those of Go 1.26 fail the first time, and
// each leaves a report; what is left passes.
func flakyRules() []string {
	const steps = `"steps":[{"name":"Set up job","run_for":5,"log":"ready\n"},{"name":"Run make test"%s,"log":%q},{"name":"Upload report","always":true,"run_for":5,"log":"sent\n"}],` +
		`"artifacts":[{"name":"junit-*","files":{"junit.xml":%q}}]`
	return []string{
		`{"name":"test","labels":["matrix.go=1.26","attempt=1"],"start_after":10,"run_for":90,"outcome":{"conclusion":"failure",` +
			fmt.Sprintf(steps, `,"conclusion":"failure"`, "##[error]TestClock failed\n", junit(`<testcase name="Clock"><failure/></testcase>`)) +
			`,"output":{"summary":"","annotations":[{"path":".github/workflows/ci.yml","start_line":12,"end_line":12,"annotation_level":"failure","message":"too late"}]}}}`,
		`{"name":"test","start_after":10,"run_for":90,"outcome":{"conclusion":"success",` + fmt.Sprintf(steps, "", "ok\n", junit(`<testcase name="Clock"/>`)) + `}}`,
		`{"runner":"prod-1","run_for":30,"outcome":{"conclusion":"success","log":"deployed\n"}}`,
	}
}

// TestConsumerIsServedByRules is a pull request whose checks run by themselves, with nobody
// playing the runner: a harness has set rules. Its matrix fails by one test, so what needs it
// is skipped and the merge is refused; an analytics backend reads the failed step's log, its
// annotation and the test reports, and an App has heard of each job. The failed job is run
// again and passes, the deploy follows, and the pull request merges. The saved log loads as the
// same world, with the rules as they were. Offline: the rules are the twin's own, and what comes
// of their reports is as each rule of docs/actions.md says. No recording.
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs
func TestConsumerIsServedByRules(t *testing.T) { //nolint:funlen,gocognit // one story, step by step
	t.Parallel()
	app := newHookApp(t)
	w, err := world.AppReviewer(app.srv.URL + "/ci")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 0)
	if err != nil {
		t.Fatal(err)
	}
	blobs := newLogStore(t, t.TempDir())
	f := serveTwin(t, "", seed, twin.Config{Clock: clk, Blobs: blobs})
	covers(t, f, `"ledger"`, "actions")
	tell(t, f, ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["workflow_job","workflow_run"]}`))
	deliver(t, f, "")
	var heard []string
	app.on(func(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
		if job := p.WorkflowJob; job.Name != "" {
			name += " " + job.Name
		}
		if strings.HasPrefix(name, "workflow_") { // the check runs and suites come beside them
			heard = append(heard, name)
		}
	})
	ask := func(login, method, path, body string, want int, into any) {
		t.Helper()
		r := f.do(method, path, world.Token(login), body)
		if r.status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
		}
		if into != nil {
			readerDecode(t, r, want, into)
		}
	}
	later := func(d string) {
		t.Helper()
		ask("", http.MethodPost, "/_twin/clock", fmt.Sprintf(`{"advance":%q}`, d), http.StatusOK, nil)
	}
	for _, rule := range flakyRules() {
		ask("", http.MethodPost, control.RunnersPath, rule, http.StatusOK, nil)
	}
	ask(world.Owner, http.MethodPost, ledgerAPI+"/rulesets", `{"name":"ci","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"test (1.26)"},{"context":"deploy"}]}}]}`, http.StatusCreated, nil)
	var main struct{ Object struct{ SHA string } }
	ask(world.Alice, http.MethodGet, ledgerAPI+"/git/ref/heads/main", "", http.StatusOK, &main)
	ask(world.Alice, http.MethodPost, ledgerAPI+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/ci","sha":%q}`, main.Object.SHA), http.StatusCreated, nil)
	ask(world.Alice, http.MethodPut, ledgerAPI+"/contents/.github/workflows/ci.yml", fmt.Sprintf(`{"message":"Test","branch":"ci","content":%q}`, base64.StdEncoding.EncodeToString([]byte(flakyCI))), http.StatusCreated, nil)
	var pull struct{ Number int }
	ask(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Test every change","head":"ci","base":"main"}`, http.StatusCreated, &pull)
	merge := fmt.Sprintf("%s/pulls/%d/merge", ledgerAPI, pull.Number)

	type aJob struct {
		ID                 int64
		Name, Status       string
		Conclusion         *string
		RunnerName         string `json:"runner_name"`
		StartedAt, EndedAt time.Time
		CheckRunURL        string `json:"check_run_url"`
		Steps              []struct {
			Name, Status string
			Conclusion   *string
			StartedAt    *time.Time `json:"started_at"`
			CompletedAt  *time.Time `json:"completed_at"`
		}
	}
	var runs struct {
		WorkflowRuns []struct {
			ID         int64
			Status     string
			Conclusion *string
		} `json:"workflow_runs"`
	}
	state := func() string {
		t.Helper()
		ask(world.Alice, http.MethodGet, ledgerAPI+"/actions/runs", "", http.StatusOK, &runs)
		run := runs.WorkflowRuns[0]
		if run.Conclusion != nil {
			return *run.Conclusion
		}
		return run.Status
	}
	var jobs struct{ Jobs []aJob }
	listed := func() string {
		t.Helper()
		ask(world.Alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", ledgerAPI, runs.WorkflowRuns[0].ID), "", http.StatusOK, &jobs)
		out := make([]string, 0, len(jobs.Jobs))
		for _, j := range jobs.Jobs {
			state := j.Status
			if j.Conclusion != nil {
				state = *j.Conclusion
			}
			out = append(out, j.Name+" "+state)
		}
		return strings.Join(out, ", ")
	}
	is := func(when, run, jobs string) {
		t.Helper()
		if got := state() + ": " + listed(); got != run+": "+jobs {
			t.Fatalf("%s: %s, want %s: %s", when, got, run, jobs)
		}
	}
	is("opened", "queued", "test (1.25) queued, test (1.26) queued")
	later("10s")
	is("they start", "in_progress", "test (1.25) in_progress, test (1.26) in_progress")
	if j := jobs.Jobs[0]; len(j.Steps) != 3 || j.Steps[0].Status != "in_progress" || j.Steps[2].Status != "queued" || j.RunnerName != fmt.Sprintf("GitHub Actions %d", j.ID) {
		t.Errorf("a job that runs: %+v", j)
	}
	ask(world.Alice, http.MethodPut, merge, "", http.StatusMethodNotAllowed, nil)
	later("90s")
	is("they end", "failure", "test (1.25) success, test (1.26) failure, deploy skipped")
	ask(world.Alice, http.MethodPut, merge, "", http.StatusMethodNotAllowed, nil)
	failed := jobs.Jobs[1]
	if s := failed.Steps[1]; *s.Conclusion != "failure" || s.CompletedAt.Sub(*s.StartedAt) != 80*time.Second {
		t.Errorf("the failed step: %+v", s)
	}
	if r := f.do(http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", ledgerAPI, failed.ID), world.Token(world.Alice), ""); r.status != http.StatusOK || !strings.Contains(r.body, "Z ##[error]TestClock failed\n") {
		t.Errorf("its log: %d %q", r.status, r.body)
	}
	var notes []struct{ Path, Message string }
	ask(world.Alice, http.MethodGet, fmt.Sprintf("%s/check-runs/%d/annotations", ledgerAPI, failed.ID), "", http.StatusOK, &notes)
	if len(notes) != 1 || notes[0].Message != "too late" {
		t.Errorf("its annotations: %+v", notes)
	}
	reports := func(want ...string) {
		t.Helper()
		var page struct{ Artifacts []anArtifact }
		ask(world.Alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/artifacts", ledgerAPI, runs.WorkflowRuns[0].ID), "", http.StatusOK, &page)
		got := make([]string, 0, len(page.Artifacts))
		for _, a := range page.Artifacts {
			got = append(got, a.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("artifacts %q, want %q", got, want)
		}
	}
	reports("junit-test (1.26)", "junit-test (1.25)")

	ask(world.Alice, http.MethodPost, fmt.Sprintf("%s/actions/runs/%d/rerun-failed-jobs", ledgerAPI, runs.WorkflowRuns[0].ID), "", http.StatusCreated, nil)
	is("asked again", "queued", "test (1.25) success, test (1.26) queued")
	later("100s")
	is("passed", "in_progress", "test (1.25) success, test (1.26) success, deploy in_progress")
	later("30s")
	is("deployed", "success", "test (1.25) success, test (1.26) success, deploy success")
	if name := jobs.Jobs[2].RunnerName; name != "prod-1" {
		t.Errorf("it was deployed by %s", name)
	}
	reports("junit-test (1.26)", "junit-test (1.26)", "junit-test (1.25)")
	ask(world.Alice, http.MethodPut, merge, "", http.StatusOK, nil)

	deliver(t, f, "")
	want := []string{
		"workflow_run requested", "workflow_job queued test (1.25)", "workflow_job queued test (1.26)",
		"workflow_job in_progress test (1.25)", "workflow_run in_progress", "workflow_job in_progress test (1.26)",
		"workflow_job completed test (1.25)", "workflow_job completed test (1.26)", "workflow_job completed deploy", "workflow_run completed",
		"workflow_job queued test (1.26)", "workflow_job in_progress test (1.26)", "workflow_run in_progress", "workflow_job completed test (1.26)",
		"workflow_job queued deploy", "workflow_job in_progress deploy", "workflow_job completed deploy", "workflow_run completed",
	}
	if !slices.Equal(heard, want) {
		t.Errorf("the App heard\n%s\nwant\n%s", strings.Join(heard, "\n"), strings.Join(want, "\n"))
	}
	rules := f.do(http.MethodGet, control.RunnersPath, "", "").body
	for _, did := range []string{`"jobs":[]`, `"matched":1,"fired":1}`, `"matched":3,"fired":2}`, `"matched":4,"fired":1}`} {
		if !strings.Contains(rules, did) {
			t.Errorf("no %s in what the rules did: %s", did, rules)
		}
	}

	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	if clk, err = clock.NewStep(clk.Now(), 0); err != nil {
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

// TestRulesOverTheControlPlane: a rule is refused with what is wrong with it, a job that no
// rule is for is listed, and none is run once the rules are cleared.
func TestRulesOverTheControlPlane(t *testing.T) {
	t.Parallel()
	f := newLifecycleClient(t)
	send := func(method, body string, want int, words string) {
		t.Helper()
		if r := f.do(method, control.RunnersPath, body); r.status != want || !strings.Contains(r.body, words) {
			t.Errorf("%s %s: %d %s, want %d with %s", method, body, r.status, r.body, want, words)
		}
	}
	send(http.MethodPost, `{"run_for":1,"outcome":{"exit_status":0}}`, http.StatusBadRequest, `\"outcome\": {\"conclusion\": \"failure\"`)
	send(http.MethodPost, `{"run_for":1,"outcome":{"conclusion":"failed"}}`, http.StatusUnprocessableEntity, `no runner ends a job as \"failed\"`)
	send(http.MethodPost, `{"run_for":1,"outcome":{"conclusion":"success","log":{"digest":"sha256:`+strings.Repeat("0", 64)+`","size":70000}}}`, http.StatusUnprocessableEntity, "/_twin/blobs/")
	send(http.MethodPost, `{"name":"build","start_after":3600,"run_for":1,"outcome":{"conclusion":"success"}}`, http.StatusOK, "runner_scripted")
	sha := headOf(t, f, "main")
	tellEvent(f, world.Alice, "workflow_run_requested", map[string]any{
		"repo": world.RepoAPI, "path": ".github/workflows/x.yml", "name": "X", "event": "push", "sha": sha, "branch": "main", "title": "X",
		"jobs": []any{map[string]any{"key": "build", "name": "build", "labels": []string{"x"}}, map[string]any{"key": "lint", "name": "lint", "labels": []string{"x"}}},
	})
	send(http.MethodGet, "", http.StatusOK, `"names":["lint"],"labels":["x","repo=acme/api","workflow=.github/workflows/x.yml","workflow=x.yml","event=push","branch=main","attempt=1","workflow=X"],"state":"waiting"}`)
	send(http.MethodGet, "", http.StatusOK, `"state":"taken","rule":`)
	send(http.MethodDelete, "", http.StatusOK, "runners_cleared")
	send(http.MethodGet, "", http.StatusOK, `"rules":[]`)
	if r := f.do(http.MethodGet, control.RunnersPath, ""); strings.Count(r.body, `"state":"waiting"`) != 2 {
		t.Errorf("once cleared: %s", r.body)
	}
}

// TestRulesComeAfterTheAnswer: a rule that takes no time at all has done nothing in the answer
// to the write that brought its job on, and everything in the next.
func TestRulesComeAfterTheAnswer(t *testing.T) {
	t.Parallel()
	f := newLifecycleClient(t)
	if r := f.do(http.MethodPost, control.RunnersPath, `{"run_for":0,"outcome":{"conclusion":"success"}}`); r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	const ci = "on: push\njobs: {a: {runs-on: x, steps: [{run: a}]}, b: {needs: a, runs-on: x, steps: [{run: b}]}}\n"
	const rollup = `commit { oid statusCheckRollup { state } }`
	type commit struct {
		OID               string
		StatusCheckRollup struct{ State string }
	}
	send := func(query string, into any) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"query": query})
		if err != nil {
			t.Fatal(err)
		}
		readerDecode(t, f.do(http.MethodPost, "/graphql", string(body)), http.StatusOK, into)
	}
	var made struct {
		Data struct{ CreateCommitOnBranch struct{ Commit commit } }
	}
	send(fmt.Sprintf(`mutation { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/api", branchName: "rework-routes"}, expectedHeadOid: %q, message: {headline: "CI"},
		fileChanges: {additions: [{path: ".github/workflows/all.yml", contents: %q}]}}) { `+rollup+` } }`, headOf(t, f, "rework-routes"), base64.StdEncoding.EncodeToString([]byte(ci))), &made)
	if got := made.Data.CreateCommitOnBranch.Commit; got.StatusCheckRollup.State != "PENDING" {
		t.Errorf("in the answer the commit is %+v", got)
	}
	var after struct {
		Data struct {
			Repository struct{ Object commit }
		}
	}
	send(fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { oid statusCheckRollup { state } } } } }`, made.Data.CreateCommitOnBranch.Commit.OID), &after)
	if got := after.Data.Repository.Object; got.StatusCheckRollup.State != "SUCCESS" {
		t.Errorf("after it the commit is %+v", got)
	}
}

func headOf(t *testing.T, f lifecycleClient, branch string) string {
	t.Helper()
	var ref struct{ Object struct{ SHA string } }
	readerDecode(t, f.do(http.MethodGet, "/repos/"+world.RepoAPI+"/git/ref/heads/"+branch, ""), http.StatusOK, &ref)
	return ref.Object.SHA
}
