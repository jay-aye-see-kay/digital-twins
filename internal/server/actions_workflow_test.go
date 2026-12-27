package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerSeesActionsChecks: a harness plays GitHub Actions on a pull
// request's new head through the control plane, as card 147's recorded runs
// will be replayed, and a consumer reads it the way gh and a REST client do.
// gh's queries are its own, pinned with its version in gh-queries.json. The
// Actions App, the job pages and the workflow run's fields are believed from
// GitHub's docs and pinned schema (docs/checks.md), not captured.
func TestConsumerSeesActionsChecks(t *testing.T) { //nolint:tparallel // All consumer reads must finish before the test completes the build.
	t.Parallel()
	alice := newLifecycleClient(t)
	var pr struct {
		Number int
		NodeID string `json:"node_id"`
		Head   struct{ Ref, SHA string }
	}
	readerDecode(t, alice.do(http.MethodGet, "/repos/"+world.RepoAPI+"/pulls/11", ""), http.StatusOK, &pr)
	alice.object(alice.do(http.MethodPut, "/repos/"+world.RepoAPI+"/contents/actions-workflow.txt",
		fmt.Sprintf(`{"branch":%q,"message":"Count requests by route","content":"Y2kK"}`, pr.Head.Ref)), http.StatusCreated)
	readerDecode(t, alice.do(http.MethodGet, "/repos/"+world.RepoAPI+"/pulls/11", ""), http.StatusOK, &pr)
	head := pr.Head.SHA

	// The harness says what Actions did: the CI workflow's third run, for
	// the pull request, with a build job running and a test job failed.
	suiteID := startActionsSuite(alice, head)
	step := func(n int, name, status, conclusion string) map[string]any {
		s := map[string]any{"number": n, "name": name, "status": status, "started_at": "2026-11-29T00:01:00Z"}
		if conclusion != "" {
			s["conclusion"], s["completed_at"] = conclusion, "2026-11-29T00:01:30Z"
		}
		return s
	}
	runner := map[string]any{"id": 7, "name": "GitHub Actions 7", "group_id": 0, "group_name": "GitHub Actions"}
	playActions(alice, map[string]any{"repo": world.RepoAPI, "run": actionsJobID(alice, head, "build"), "status": "in_progress", "runner": runner,
		"steps": []any{step(1, "Set up job", "completed", "success"), step(2, "Run go build", "in_progress", "")}})
	playActions(alice, map[string]any{"repo": world.RepoAPI, "run": actionsJobID(alice, head, "test"), "conclusion": "failure", "runner": runner,
		"steps": []any{step(1, "Set up job", "completed", "success"), step(2, "Run go test ./...", "completed", "failure")}})

	runID := actionsWorkflowRunID(alice, head)
	t.Run("rest", func(t *testing.T) { seeActionsOverREST(t, alice, head, runID, suiteID) })
	t.Run("gh-pr-view", func(t *testing.T) { seeActionsAsGhPrView(t, alice) })
	t.Run("gh-pr-checks", func(t *testing.T) { seeActionsAsGhPrChecks(t, alice, pr.NodeID) })

	// Actions finishes the build: the suite completes with the test's
	// failure, read over REST.
	playActions(alice, map[string]any{"repo": world.RepoAPI, "run": actionsJobID(alice, head, "build"), "conclusion": "success",
		"steps": []any{step(1, "Set up job", "completed", "success"), step(2, "Run go build", "completed", "success")}})
	var done struct {
		Status     string
		Conclusion string
	}
	readerDecode(t, alice.do(http.MethodGet, fmt.Sprintf("/repos/%s/check-suites/%d", world.RepoAPI, suiteID), ""), http.StatusOK, &done)
	if done.Status != "completed" || done.Conclusion != "failure" {
		t.Errorf("the finished suite: %+v", done)
	}
}

// startActionsSuite requests the workflow run, as alice's push does, and reads back its queued suite.
func startActionsSuite(c lifecycleClient, head string) int64 {
	c.t.Helper()
	job := func(name string) map[string]any {
		return map[string]any{"key": name, "name": name, "labels": []string{"ubuntu-latest"}}
	}
	tellEvent(c, world.Alice, "workflow_run_requested", map[string]any{
		"repo": world.RepoAPI, "path": world.CIWorkflow, "name": "CI", "event": "pull_request", "sha": head, "branch": "rework-routes",
		"title": "Serve /metrics from the router", "jobs": []any{job("build"), job("test")},
	})
	var suites struct {
		TotalCount  int `json:"total_count"`
		CheckSuites []struct {
			ID         int64
			Status     string
			Conclusion *string
			App        struct {
				ID    int64
				Slug  string
				Owner struct{ Login string }
			}
		} `json:"check_suites"`
	}
	readerDecode(c.t, c.do(http.MethodGet, fmt.Sprintf("/repos/%s/commits/%s/check-suites?app_id=%d", world.RepoAPI, head, orgdomain.ActionsAppID), ""), http.StatusOK, &suites)
	if suites.TotalCount != 1 || len(suites.CheckSuites) != 1 {
		c.t.Fatalf("Actions' suites on the new head: %+v", suites)
	}
	suite := suites.CheckSuites[0]
	if suite.App.Slug != orgdomain.ActionsApp || suite.App.ID != orgdomain.ActionsAppID || suite.App.Owner.Login != "github" || suite.Status != "queued" {
		c.t.Errorf("the queued Actions suite: %+v", suite)
	}
	return suite.ID
}

// seeActionsOverREST: the jobs over REST, with the App and their pages,
// and the built-in App itself.
func seeActionsOverREST(t *testing.T, c lifecycleClient, head string, runID, suiteID int64) {
	t.Helper()
	c.t = t
	var runs struct {
		TotalCount int `json:"total_count"`
		CheckRuns  []struct {
			ID           int64
			Name, Status string
			HTMLURL      string `json:"html_url"`
			DetailsURL   string `json:"details_url"`
			App          struct{ Slug string }
			CheckSuite   struct{ ID int64 }     `json:"check_suite"`
			PullRequests []struct{ Number int } `json:"pull_requests"`
		} `json:"check_runs"`
	}
	readerDecode(t, c.do(http.MethodGet, fmt.Sprintf("/repos/%s/commits/%s/check-runs", world.RepoAPI, head), ""), http.StatusOK, &runs)
	if runs.TotalCount != 2 {
		t.Fatalf("check runs: %+v", runs)
	}
	for _, r := range runs.CheckRuns {
		page := fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", world.RepoAPI, runID, r.ID)
		if r.App.Slug != orgdomain.ActionsApp || r.CheckSuite.ID != suiteID || r.HTMLURL != page || r.DetailsURL != page ||
			len(r.PullRequests) != 1 || r.PullRequests[0].Number != 11 {
			t.Errorf("job %s: %+v", r.Name, r)
		}
	}
	// The built-in App is public, and its many permissions encode in one
	// order (ogen's maps, sorted by genfile/sortmaps).
	first := c.do(http.MethodGet, "/apps/"+orgdomain.ActionsApp, "")
	var app struct {
		ID          int64
		ClientID    *string `json:"client_id"`
		Permissions map[string]string
	}
	readerDecode(t, first, http.StatusOK, &app)
	if app.ID != orgdomain.ActionsAppID || app.ClientID != nil || app.Permissions["checks"] != "write" || len(app.Permissions) < 10 {
		t.Errorf("GET /apps/github-actions: %s", first.body)
	}
	for range 5 {
		if again := c.do(http.MethodGet, "/apps/"+orgdomain.ActionsApp, ""); again.body != first.body {
			t.Fatalf("GET /apps/github-actions answers differently:\n%s\n%s", first.body, again.body)
		}
	}
}

// seeActionsAsGhPrView: gh pr view's own query shows each job's workflow.
func seeActionsAsGhPrView(t *testing.T, c lifecycleClient) {
	t.Helper()
	c.t = t
	q := ghQuery(t, "gh pr view 1 -R acme/api --json statusCheckRollup", "PullRequestByNumber")
	data, errs := c.graphqlVars(q, map[string]any{"owner": "acme", "repo": "api", "pr_number": 11})
	if len(errs) != 0 {
		t.Fatalf("gh's pr view query: %s", errs)
	}
	var got struct {
		Repository struct {
			PullRequest struct{ StatusCheckRollup ghRollup }
		}
	}
	decodeJSON(t, data, &got)
	if jobs := got.Repository.PullRequest.StatusCheckRollup.jobs(false); jobs != "CI/build IN_PROGRESS CI/test FAILURE" {
		t.Errorf("gh pr view's checks: %s\n%s", jobs, data)
	}
}

// seeActionsAsGhPrChecks: gh pr checks' own queries show each job's
// workflow and event.
func seeActionsAsGhPrChecks(t *testing.T, c lifecycleClient, nodeID string) {
	t.Helper()
	c.t = t
	data, errs := c.graphqlVars(ghQuery(t, "gh pr checks 1 -R acme/api", "PullRequestByNumber"),
		map[string]any{"owner": "acme", "repo": "api", "pr_number": 11})
	var byNumber struct {
		Repository struct{ PullRequest struct{ ID string } }
	}
	decodeJSON(t, data, &byNumber)
	if len(errs) != 0 || byNumber.Repository.PullRequest.ID != nodeID {
		t.Fatalf("gh's pull request lookup: %s %s", data, errs)
	}
	data, errs = c.graphqlVars(ghQuery(t, "gh pr checks 1 -R acme/api", "PullRequestStatusChecks"), map[string]any{"id": nodeID})
	if len(errs) != 0 {
		t.Fatalf("gh's pr checks query: %s", errs)
	}
	var got struct {
		Node struct{ StatusCheckRollup ghRollup }
	}
	decodeJSON(t, data, &got)
	if jobs := got.Node.StatusCheckRollup.jobs(true); jobs != "CI/build (pull_request) IN_PROGRESS CI/test (pull_request) FAILURE" {
		t.Errorf("gh pr checks: %s\n%s", jobs, data)
	}
}

// playActions appends a report on a job by GitHub Actions' bot through the control
// plane, as a harness playing CI does.
func playActions(c lifecycleClient, payload map[string]any) {
	c.t.Helper()
	tellEvent(c, orgdomain.ActionsBot, "check_run_updated", payload)
}

// tellEvent appends one event by an actor through the control plane.
func tellEvent(c lifecycleClient, actor, typ string, payload map[string]any) {
	c.t.Helper()
	line, err := json.Marshal(map[string]any{"actor": actor, "type": typ, "payload": payload})
	if err != nil {
		c.t.Fatal(err)
	}
	if r := c.do(http.MethodPost, "/_twin/events", string(line)); r.status != http.StatusOK {
		c.t.Fatalf("/_twin/events %s: %d %s", typ, r.status, r.body)
	}
}

// actionsWorkflowRunID is the database ID of the workflow run on a commit
// of acme/api, read over GraphQL.
func actionsWorkflowRunID(c lifecycleClient, sha string) int64 {
	c.t.Helper()
	var data struct {
		Repository struct {
			Object struct {
				CheckSuites struct {
					Nodes []struct{ WorkflowRun *struct{ DatabaseID int64 } }
				}
			}
		}
	}
	c.graphql(fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit {
  checkSuites(first: 5, filterBy: {appId: %d}) { nodes { workflowRun { databaseId } } } } } } }`, sha, orgdomain.ActionsAppID), &data)
	nodes := data.Repository.Object.CheckSuites.Nodes
	if len(nodes) != 1 || nodes[0].WorkflowRun == nil {
		c.t.Fatalf("the commit's workflow runs: %+v", nodes)
	}
	return nodes[0].WorkflowRun.DatabaseID
}

// actionsJobID is the ID of the Actions job of the name on a commit.
func actionsJobID(c lifecycleClient, sha, name string) int64 {
	c.t.Helper()
	var runs struct {
		CheckRuns []struct{ ID int64 } `json:"check_runs"`
	}
	readerDecode(c.t, c.do(http.MethodGet, fmt.Sprintf("/repos/%s/commits/%s/check-runs?check_name=%s&app_id=%d", world.RepoAPI, sha, name, orgdomain.ActionsAppID), ""), http.StatusOK, &runs)
	if len(runs.CheckRuns) != 1 {
		c.t.Fatalf("job %s: %+v", name, runs)
	}
	return runs.CheckRuns[0].ID
}

// ghRollup is the rollup as gh's pr view and pr checks select it.
type ghRollup struct {
	Nodes []struct {
		Commit struct {
			StatusCheckRollup struct {
				Contexts struct {
					Nodes []struct {
						Typename   string `json:"__typename"`
						Name       string
						Status     string
						Conclusion *string
						CheckSuite struct {
							WorkflowRun *struct {
								Event    string
								Workflow struct{ Name string }
							}
						}
					}
				}
			}
		}
	}
}

// jobs is each check run as "workflow/name (event) state", the event only
// if asked (gh's pr checks selects it, pr view doesn't), in the rollup's
// order.
func (r ghRollup) jobs(event bool) string {
	var out []string
	for _, c := range r.Nodes {
		for _, n := range c.Commit.StatusCheckRollup.Contexts.Nodes {
			if n.Typename != "CheckRun" || n.CheckSuite.WorkflowRun == nil {
				out = append(out, n.Typename+" "+n.Name+" with no workflow run")
				continue
			}
			s := n.CheckSuite.WorkflowRun.Workflow.Name + "/" + n.Name
			if event {
				s += " (" + n.CheckSuite.WorkflowRun.Event + ")"
			}
			state := n.Status
			if n.Conclusion != nil {
				state = *n.Conclusion
			}
			out = append(out, s+" "+state)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// ghQuery is the GraphQL query gh (at ghPin) sends for a command, by its
// operation name, from internal/github/graphql/testdata/gh-queries.json.
func ghQuery(t *testing.T, command, operation string) string {
	t.Helper()
	b, err := os.ReadFile("../github/graphql/testdata/gh-queries.json")
	if err != nil {
		t.Fatal(err)
	}
	var queries []struct {
		Commands []string `json:"commands"`
		Query    string   `json:"query"`
	}
	if err := json.Unmarshal(b, &queries); err != nil {
		t.Fatal(err)
	}
	for _, q := range queries {
		if slices.Contains(q.Commands, command) && strings.Contains(q.Query, "query "+operation+"(") {
			return q.Query
		}
	}
	t.Fatalf("gh-queries.json has no %s for %q", operation, command)
	return ""
}

// graphqlVars sends a query with variables and returns its data and each
// error as JSON.
func (c lifecycleClient) graphqlVars(query string, vars map[string]any) (json.RawMessage, []string) {
	c.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		c.t.Fatal(err)
	}
	r := c.do(http.MethodPost, "/graphql", string(body))
	var out struct {
		Data   json.RawMessage   `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || r.status != http.StatusOK {
		c.t.Fatalf("GraphQL %d: %s", r.status, r.body)
	}
	errs := make([]string, len(out.Errors))
	for i, e := range out.Errors {
		errs[i] = string(e)
	}
	return out.Data, errs
}

func decodeJSON(t *testing.T, data json.RawMessage, v any) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
}

// TestActionsRunGatesAutoMerge: a workflow run is told with its plan, a build, a
// deploy that needs it and a report that always runs, and the twin plays GitHub's
// half. Main requires the deploy, and alice asks for auto-merge. A runner that finds
// its jobs through REST reports on them, and the pull request merges on the
// deploy's success and not before. Then a build that fails has another pull
// request's deploy skipped, which passes as a required check. The saved log loads as
// the same world. Offline and believed, not a recording:
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idneeds
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks
func TestActionsRunGatesAutoMerge(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_auto_merge":true}`), http.StatusOK)
	tellEvent(owen, world.Owner, "branch_protection_rule_edited", map[string]any{
		"repo": world.RepoAPI, "pattern": "main", "rule": map[string]any{"checks": map[string]any{"required": []any{map[string]any{"context": "deploy"}}}},
	})
	open := func(branch string) checksMergeGate {
		id, number, head := openApproved(alice, bob, branch)
		alice.autoMerge(fmt.Sprintf(`mutation { answer: enablePullRequestAutoMerge(input: {pullRequestId: %q}) { pullRequest { ...auto } } }`, id))
		job := func(name string, more map[string]any) map[string]any {
			j := map[string]any{"key": name, "name": name, "labels": []string{"self-hosted"}}
			maps.Copy(j, more)
			return j
		}
		tellEvent(alice, world.Alice, "workflow_run_requested", map[string]any{
			"repo": world.RepoAPI, "path": world.CIWorkflow, "name": "CI", "event": "pull_request", "sha": head, "branch": branch, "title": "Add gh.txt",
			"jobs": []any{job("build", nil), job("deploy", map[string]any{"needs": []string{"build"}}), job("report", map[string]any{"needs": []string{"deploy"}, "when": "always"})},
		})
		return checksMergeGate{client: alice, id: id, number: number, head: head}
	}
	report := func(g checksMergeGate, job, conclusion string) {
		playActions(alice, map[string]any{
			"repo": world.RepoAPI, "run": actionsJobID(alice, g.head, job), "conclusion": conclusion,
			"runner": map[string]any{"id": 1, "name": "runner-1", "group_id": 1, "group_name": "Default"},
		})
	}
	suite := func(g checksMergeGate) string {
		var out struct {
			CheckSuites []struct{ Status, Conclusion string } `json:"check_suites"`
		}
		readerDecode(t, alice.do(http.MethodGet, fmt.Sprintf("/repos/%s/commits/%s/check-suites?app_id=%d", world.RepoAPI, g.head, orgdomain.ActionsAppID), ""), http.StatusOK, &out)
		if len(out.CheckSuites) != 1 {
			t.Fatalf("suites on %s: %+v", g.head, out)
		}
		return out.CheckSuites[0].Status + " " + out.CheckSuites[0].Conclusion
	}
	merged := func(g checksMergeGate) any {
		return alice.object(alice.do(http.MethodGet, g.pullPath(), ""), http.StatusOK)["merged"]
	}

	good, bad := open("actions-good"), open("actions-bad")
	good.refusesMerge(`Required status check "deploy" is expected.`)
	report(good, "build", "success")
	good.refusesMerge(`Required status check "deploy" is in progress.`)
	if s := suite(good); strings.HasPrefix(s, "completed") {
		t.Errorf("the suite between two jobs: %s", s)
	}
	report(good, "deploy", "success")
	if merged(good) != true {
		t.Error("not merged with its deploy done")
	}
	report(good, "report", "success")
	if s := suite(good); s != "completed success" {
		t.Errorf("the suite of a run that passed: %s", s)
	}

	report(bad, "build", "failure")
	if merged(bad) != true {
		t.Error("not merged with its deploy skipped, which counts as a success")
	}
	report(bad, "report", "success")
	if s := suite(bad); s != "completed failure" {
		t.Errorf("the suite of a run that failed: %s", s)
	}

	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	now, err := time.Parse(time.RFC3339, fmt.Sprint(alice.object(alice.do(http.MethodGet, "/_twin/clock", ""), http.StatusOK)["now"]))
	if err != nil {
		t.Fatal(err)
	}
	again := serveEventsAs(t, alice.srv.URL, []byte(saved), now)
	if again.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}
}

// TestRepairOfWhatV008Saved runs the release notes' jq on a log that v0.0.8's own binary
// saved, of its example world and what a harness did there: runs of Actions told the old way,
// an App's check, a webhook's deliveries, a merge that a run of Actions' let through, a
// workflow file, and what came after. It stops as the notes say; repaired it loads, with
// every number as it was.
func TestRepairOfWhatV008Saved(t *testing.T) {
	t.Parallel()
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq isn't installed, and the release notes' repair needs it")
	}
	saved, err := os.ReadFile("testdata/saved-by-v0.0.8.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2025, 6, 5, 0, 0, 0, 0, time.UTC)
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	notes, err := os.ReadFile("../../docs/releases/v0.0.9.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(saved)}); err == nil || !strings.Contains(string(notes), "github-twin: start the twin: "+err.Error()+"\n") {
		t.Errorf("the notes don't say %v", err)
	}
	cmd := exec.CommandContext(t.Context(), jq, "-nc", publishedRepair(t)) //nolint:gosec // the command under test
	cmd.Stdin = bytes.NewReader(saved)
	repaired, err := cmd.Output()
	if err != nil {
		t.Fatalf("jq: %v", err)
	}
	f := serveEventsAs(t, "", repaired, now)
	if got, want := f.twin.Status().Seq, int64(bytes.Count(saved, []byte("\n"))); got != want {
		t.Errorf("%d events of %d lines", got, want)
	}
	for path, want := range map[string]string{
		"/repos/acme/web/pulls/1":            `"merged":true`,
		"/repos/acme/web/issues/2":           `"title":"After the workflow"`,
		"/repos/acme/web/commits/two/status": `"context":"build"`,
	} {
		if r := f.do(http.MethodGet, path, "fake-token-owen", ""); r.status != http.StatusOK || !strings.Contains(r.body, want) {
			t.Errorf("%s: %d, no %s in %s", path, r.status, want, r.body)
		}
	}
}

// TestLogsWithActionsBefore checks what docs/releases/v0.0.9.md says of a log saved by
// v0.0.8 from the base world: it stops at the first check of GitHub Actions', and with a
// harmless event in place of each it loads with every line's number, and takes a run told
// the new way.
func TestLogsWithActionsBefore(t *testing.T) {
	t.Parallel()
	base := strings.SplitAfter(string(world.BaseJSONL()), "\n")
	first := slices.IndexFunc(base, func(l string) bool { return strings.Contains(l, `"type":"workflow_run_requested"`) })
	now := time.Date(2025, 6, 4, 0, 0, 0, 0, time.UTC)
	const at, sha = "2025-06-03T10:31:13Z", "81f247fffe28f6494c643e17bcad14d14fc88a81"
	load := func(lines ...string) error {
		clk, err := clock.NewStep(now, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(strings.Join(base[:first], "") + strings.Join(lines, "\n"))})
		if err != nil {
			return err //nolint:wrapcheck // the error is what is tested
		}
		return tw.Close()
	}
	line := func(i int, format string, args ...any) string {
		return fmt.Sprintf(`{"seq":%d,"at":%q,`, first+1+i, at) + fmt.Sprintf(format, args...) + "}"
	}
	harmless := func(i int) string {
		return line(i, `"actor":"twin","type":"token_issued","payload":{"token":"in-place-of-%d","login":"alice","scopes":[]}`, first+1+i)
	}
	suite := line(0, `"actor":"github-actions[bot]","type":"check_suite_created","payload":{"repo":"acme/api","head_sha":%q,"workflow_run":{"path":".github/workflows/ci.yml","name":"CI","event":"push","run_number":1,"run_attempt":1,"display_title":"Serve /metrics"}}`, sha)
	job := line(1, `"actor":"github-actions[bot]","type":"check_run_created","payload":{"repo":"acme/api","head_sha":%q,"name":"build","status":"completed","conclusion":"success","check_suite_id":%d001,"steps":[{"name":"Set up job","number":1,"status":"completed","conclusion":"success"}]}`, sha, first+1)
	run := line(2, `"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/api","path":".github/workflows/ci.yml","name":"CI","event":"push","sha":%q,"branch":"rework-routes","title":"Serve /metrics","jobs":[{"key":"build","name":"build","labels":["ubuntu-latest"]}]}`, sha)
	want := fmt.Sprintf(`line %d: cannot decode event: payload of check_suite_created: decode: json: unknown field "workflow_run"`, first+1)
	if err := load(suite, job, run); err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("a log saved by v0.0.8: %v, want %s", err, want)
	}
	if err := load(harmless(0), harmless(1), run); err != nil {
		t.Errorf("repaired: %v", err)
	}
}

// TestRepairOfALogWithActions runs the jq command that docs/releases/v0.0.9.md gives on
// a log as v0.0.8 saved it, with an App that heard of GitHub Actions' checks: attempts
// at those deliveries, one of them sent again, and an attempt at another delivery, which
// stays.
func TestRepairOfALogWithActions(t *testing.T) { //nolint:funlen // one log, step by step
	t.Parallel()
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq isn't installed, and the release notes' repair needs it")
	}
	h := newCheckHooks(t, "http://127.0.0.1:1/hook")
	const branch = "skip-voided"
	h.put(world.Alice, branch, "a.go")
	from := h.f.twin.Status().Seq
	tell(t, h.f, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/ledger","path":".github/workflows/ci.yml","name":"CI","event":"push","sha":%q,"branch":%q,"title":"CI","jobs":[{"key":"build","name":"build","labels":["ubuntu-latest"]}]}}`, h.tip(branch), branch))
	tell(t, h.f, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/ledger","run":%d,"conclusion":"success","runner":{"id":1,"name":"r","group_id":1,"group_name":"g"}}}`, h.f.twin.Status().Seq))
	actions := slices.DeleteFunc(owedAfter(t, h.f, from), func(d deliveryJSON) bool { return d.App != world.Reviewer })
	h.put(world.Alice, branch, "b.go")
	others := slices.DeleteFunc(owedAfter(t, h.f, actions[len(actions)-1].Seq), func(d deliveryJSON) bool { return d.App != world.Reviewer })
	if len(actions) < 2 || len(others) == 0 {
		t.Fatalf("deliveries: %d of Actions' checks, %d after", len(actions), len(others))
	}

	now := h.f.twin.ReadClock().Now
	lines := strings.Split(strings.TrimSpace(asV008(t, controltest.Events(h.f.do(http.MethodGet, "/_twin/events", "", "").body))), "\n")
	add := func(actor, typ string, delivery int64, more string) int64 {
		seq := int64(len(lines) + 1)
		lines = append(lines, fmt.Sprintf(`{"seq":%d,"at":%q,"actor":%q,"type":%q,"payload":{"delivery":%d%s}}`, seq, now.Format(time.RFC3339), actor, typ, delivery, more))
		return seq
	}
	attempt := func(delivery int64) {
		add("twin", "webhook_delivery_attempted", delivery, `,"status":"OK","status_code":200,"duration":0,"response":{}`)
	}
	for _, d := range actions {
		attempt(d.ID)
	}
	again := ids.Child(add(world.Reviewer+"[bot]", "webhook_redelivery_requested", actions[0].ID, ""), 1)
	attempt(again)
	attempt(ids.Child(add(world.Reviewer+"[bot]", "webhook_redelivery_requested", again, ""), 1))
	attempt(others[0].ID)
	kept := lines[len(lines)-1]

	saved := strings.Join(lines, "\n") + "\n"
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(saved)}); err == nil || !strings.Contains(err.Error(), `unknown field "workflow_run"`) {
		t.Fatalf("the log as v0.0.8 saved it: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), jq, "-nc", publishedRepair(t)) //nolint:gosec // the command under test
	cmd.Stdin = strings.NewReader(saved)
	repaired, err := cmd.Output()
	if err != nil {
		t.Fatalf("jq: %v", err)
	}
	f := serveEventsAs(t, h.f.srv.URL, repaired, now) // fails the test if it doesn't load
	if again := controltest.Events(f.do(http.MethodGet, "/_twin/events", "", "").body); strings.Count(again, "\n") != len(lines) || !strings.HasSuffix(again, kept+"\n") {
		t.Errorf("%d events of %d lines, or the last isn't %s", strings.Count(again, "\n"), len(lines), kept)
	}
}

// publishedRepair is the jq program in the release notes.
func publishedRepair(t *testing.T) string {
	t.Helper()
	notes, err := os.ReadFile("../../docs/releases/v0.0.9.md")
	if err != nil {
		t.Fatal(err)
	}
	_, program, found := strings.Cut(string(notes), "jq -nc '")
	program, _, ends := strings.Cut(program, "' saved.jsonl > repaired.jsonl")
	if !found || !ends {
		t.Fatal("the release notes have no repair")
	}
	return program
}

// asV008 is a saved log with GitHub Actions' runs told as v0.0.8 had them.
func asV008(t *testing.T, log string) string {
	t.Helper()
	var out strings.Builder
	for line := range strings.Lines(log) {
		var ev struct {
			Seq     int64          `json:"seq"`
			At      string         `json:"at"`
			Actor   string         `json:"actor"`
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		switch p := ev.Payload; {
		case ev.Type == "workflow_run_requested":
			ev.Actor, ev.Type = orgdomain.ActionsBot, "check_suite_created"
			ev.Payload = map[string]any{"repo": p["repo"], "head_sha": p["sha"], "workflow_run": map[string]any{
				"path": p["path"], "name": p["name"], "event": p["event"], "run_number": 1, "run_attempt": 1, "display_title": p["title"],
			}}
		case ev.Actor != orgdomain.ActionsBot:
			out.WriteString(line)
			continue
		default:
			delete(p, "job")
			delete(p, "runner")
		}
		old, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(append(old, '\n'))
	}
	return out.String()
}

// TestHarnessCantActOnGitHub: the harness can read a public repository, as anyone, but
// is no account, so an event that shows who did it is refused with nothing recorded, and
// the twin goes on.
func TestHarnessCantActOnGitHub(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	head := alice.object(alice.do(http.MethodGet, "/repos/acme/api/commits/rework-routes", ""), http.StatusOK)["sha"]
	seq := func() any {
		return alice.object(alice.do(http.MethodGet, "/_twin/status", ""), http.StatusOK)["seq"]
	}
	before := seq()
	for typ, payload := range map[string]string{
		"workflow_run_requested": fmt.Sprintf(`{"repo":"acme/api","path":".github/workflows/ci.yml","name":"CI","event":"push","sha":%q,"branch":"rework-routes","title":"CI","jobs":[{"key":"a","name":"a","labels":["x"]}]}`, head),
		"issue_opened":           `{"repo":"acme/api","title":"Hello"}`,
		"issue_comment_posted":   `{"repo":"acme/api","number":11,"body":"Hello"}`,
		"review_submitted":       `{"repo":"acme/api","number":11,"state":"commented","body":"Hello"}`,
		"reaction_added":         `{"repo":"acme/api","number":11,"content":"+1"}`,
		"repo_starred":           `{"repo":"acme/api"}`,
		"repo_forked":            `{"source":"acme/api","owner":"twin","name":"api"}`,
		"commits_pushed":         `{"repo":"acme/api","branch":"x","from":"main","commits":[{"message":"m","files":[{"path":"x","content":"x"}]}]}`,
	} {
		if r := alice.do(http.MethodPost, "/_twin/events", fmt.Sprintf(`{"actor":"twin","type":%q,"payload":%s}`, typ, payload)); r.status != http.StatusUnprocessableEntity {
			t.Errorf("%s by the harness: %d %s", typ, r.status, r.body)
		}
	}
	if now := seq(); now != before {
		t.Errorf("events recorded: %v, was %v", now, before)
	}
	alice.object(alice.do(http.MethodGet, "/repos/acme/api/pulls/11", ""), http.StatusOK)
	tellEvent(alice, world.Alice, "issue_opened", map[string]any{"repo": world.RepoAPI, "title": "Still here"})
}
