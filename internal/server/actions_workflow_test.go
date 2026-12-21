package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
	playActions(alice, map[string]any{"repo": world.RepoAPI, "head_sha": head, "name": "build", "status": "in_progress", "check_suite_id": suiteID,
		"steps": []any{step(1, "Set up job", "completed", "success"), step(2, "Run go build", "in_progress", "")}}, "check_run_created")
	playActions(alice, map[string]any{"repo": world.RepoAPI, "head_sha": head, "name": "test", "conclusion": "failure", "check_suite_id": suiteID,
		"steps": []any{step(1, "Set up job", "completed", "success"), step(2, "Run go test ./...", "completed", "failure")}}, "check_run_created")

	runID := actionsWorkflowRunID(alice, head)
	t.Run("rest", func(t *testing.T) { seeActionsOverREST(t, alice, head, runID, suiteID) })
	t.Run("gh-pr-view", func(t *testing.T) { seeActionsAsGhPrView(t, alice) })
	t.Run("gh-pr-checks", func(t *testing.T) { seeActionsAsGhPrChecks(t, alice, pr.NodeID) })

	// Actions finishes the build: the suite completes with the test's
	// failure, read over REST.
	playActions(alice, map[string]any{"repo": world.RepoAPI, "run": actionsJobID(alice, head, "build"), "conclusion": "success",
		"steps": []any{step(1, "Set up job", "completed", "success"), step(2, "Run go build", "completed", "success")}}, "check_run_updated")
	var done struct {
		Status     string
		Conclusion string
	}
	readerDecode(t, alice.do(http.MethodGet, fmt.Sprintf("/repos/%s/check-suites/%d", world.RepoAPI, suiteID), ""), http.StatusOK, &done)
	if done.Status != "completed" || done.Conclusion != "failure" {
		t.Errorf("the finished suite: %+v", done)
	}
}

// startActionsSuite creates the workflow run and reads back its queued suite.
func startActionsSuite(c lifecycleClient, head string) int64 {
	c.t.Helper()
	playActions(c, map[string]any{"repo": world.RepoAPI, "head_sha": head, "workflow_run": map[string]any{
		"path": world.CIWorkflow, "name": "CI", "event": "pull_request", "run_number": 3, "run_attempt": 1,
		"display_title": "Serve /metrics from the router",
	}}, "check_suite_created")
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
	// order (ogen's maps, sorted by gen/sortmaps).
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

// playActions appends one event by GitHub Actions' bot through the control
// plane, as a harness playing CI does.
func playActions(c lifecycleClient, payload map[string]any, typ string) {
	c.t.Helper()
	line, err := json.Marshal(map[string]any{"actor": orgdomain.ActionsBot, "type": typ, "payload": payload})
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
