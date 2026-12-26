package agreement

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// GitHub Actions' runs, jobs and workflows (card 300): REST's own resources, against
// a check suite's workflowRun, a check run and its steps, and a Workflow.

var workflowRunCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "run_number", rest: "run_number", gql: "runNumber"},
	{name: "run_attempt", rest: "run_attempt", gql: "runAttempt"},
	{name: "event", rest: "event", gql: "event"},
	{name: "display_title", rest: "display_title", gql: "displayTitle"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "resource_path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "name", rest: "name", gql: "workflow.name"},
	{name: "workflow_id", rest: "workflow_id", gql: "workflow.databaseId"},
	{name: "check_suite_id", rest: "check_suite_id", gql: "checkSuite.databaseId"},
	{name: "check_suite_node_id", rest: "check_suite_node_id", gql: "checkSuite.id"},
	{name: "status", rest: "status", gql: "checkSuite.status", restMap: upper},
	{name: "conclusion", rest: "conclusion", gql: "checkSuite.conclusion", restMap: upper},
	{name: "head_sha", rest: "head_sha", gql: "checkSuite.commit.oid"},
	{name: "head_branch", rest: "head_branch", gql: "checkSuite.branch.name"},
	{name: "actor", rest: "actor.login", gql: "checkSuite.creator.login"},
	{name: "repository", rest: "repository.full_name", gql: "checkSuite.repository.nameWithOwner"},
}

var workflowRunOnlyREST = []reasoned{
	{"path", "GraphQL has a workflow's file name, in its resourcePath"},
	{"pull_requests", "a run's are found by its branch too, a suite's matchingPullRequests by its commit; TestActionsRun"},
	{"triggering_actor", "GraphQL has who triggered the first attempt alone"},
	{"run_started_at", "GraphQL has no start of an attempt"},
	{"previous_attempt_url", "REST API URL"},
	{"referenced_workflows", "GraphQL has no such field"},
	{"head_commit", "the suite's commit, which the check suite entity compares"},
	{"head_repository", "GraphQL has no such field"},
	{"url", "REST API URL"},
	{"jobs_url", "REST API URL"},
	{"logs_url", "REST API URL"},
	{"check_suite_url", "REST API URL"},
	{"artifacts_url", "REST API URL"},
	{"cancel_url", "REST API URL"},
	{"rerun_url", "REST API URL"},
	{"workflow_url", "REST API URL"},
}

var workflowJobCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "status", rest: "status", gql: "status", restMap: upper},
	{name: "conclusion", rest: "conclusion", gql: "conclusion", restMap: upper},
	{name: "started_at", rest: "started_at", gql: "startedAt"},
	{name: "completed_at", rest: "completed_at", gql: "completedAt"},
	{name: "run_id", rest: "run_id", gql: "checkSuite.workflowRun.databaseId"},
	{name: "run_attempt", rest: "run_attempt", gql: "checkSuite.workflowRun.runAttempt"},
	{name: "workflow_name", rest: "workflow_name", gql: "checkSuite.workflowRun.workflow.name"},
	{name: "head_sha", rest: "head_sha", gql: "checkSuite.commit.oid"},
	{name: "head_branch", rest: "head_branch", gql: "checkSuite.branch.name"},
	{name: "step_names", rest: "steps.name", gql: "steps(first: 100).nodes.name"},
	{name: "step_numbers", rest: "steps.number", gql: "steps(first: 100).nodes.number"},
	{name: "step_starts", rest: "steps.started_at", gql: "steps(first: 100).nodes.startedAt"},
	{name: "step_ends", rest: "steps.completed_at", gql: "steps(first: 100).nodes.completedAt"},
}

var workflowJobOnlyREST = []reasoned{
	{"created_at", "GraphQL's check run has no creation"},
	{"labels", "GraphQL has no such field"},
	{"runner_id", "GraphQL has no such field"},
	{"runner_name", "GraphQL has no such field"},
	{"runner_group_id", "GraphQL has no such field"},
	{"runner_group_name", "GraphQL has no such field"},
	{"url", "REST API URL"},
	{"run_url", "REST API URL"},
	{"check_run_url", "REST API URL"},
}

var workflowCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "created_at", rest: "created_at", gql: "createdAt", restMap: inUTC},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt", restMap: inUTC},
}

var workflowOnlyREST = []reasoned{
	{"path", "GraphQL has only the file's name, in resourcePath"},
	{"html_url", "the page of the file, as the description's example, not GraphQL's page of the workflow's runs"},
	{"badge_url", "GraphQL has no such field"},
	{"deleted_at", "GraphQL has no such field; the base world has no deleted workflow (TestWorkflowFiles)"},
	{"url", "REST API URL"},
}

// inUTC reads a time REST writes in the reader's zone, with milliseconds.
func inUTC(v any, present bool) (any, bool) {
	s, _ := v.(string)
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return v, present
	}
	return at.UTC().Format(time.RFC3339), present
}

// suiteOfRun is the check suite a "owner/name#id" workflow run is.
func suiteOfRun(c *client, run string) string {
	c.t.Helper()
	repo, id, _ := strings.Cut(run, "#")
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		c.t.Fatal(err)
	}
	return fmt.Sprintf("%s#%d", repo, n-1)
}

func actionsEntities() []entity {
	one := func(name, op, path, typename string, kind ids.Kind, cols []column, only []reasoned, subjects func(cast) []string) entity {
		return entity{
			name: name, shard: shardChecks, ops: []string{op}, nodeType: typename, columns: cols, restOnly: only,
			subjects: subjects, restWant: checkRunWant,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, id, _ := strings.Cut(s, "#")
				return restOne(c, v, "/repos/"+repo+"/actions/"+path+"/"+id, cols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				return gqlCheckDetail(c, v, s, kind, typename, cols)
			},
		}
	}
	// The lists (card 305). A repository's runs and workflows are lists GraphQL has none
	// of (checkRESTUnmatched).
	list := func(name, op, under, key string, covers []string, cols []column, only []reasoned, typename string, subjects func(cast) []string,
		graphql func(*client, world.Viewer, string, variant) result) entity {
		return entity{
			name: name, shard: shardChecks, ops: []string{op}, nodeType: typename, columns: cols, restOnly: only, gqlCovers: covers,
			subjects: subjects, restWant: checkRunWant, graphql: graphql,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, id, _ := strings.Cut(s, "#")
				return restList(c, v, "/repos/"+repo+"/actions/"+strings.Replace(under, "{id}", id, 1), key, cols)
			},
		}
	}
	return []entity{
		list("workflow's runs", "actions/list-workflow-runs", "workflows/{id}/runs", "workflow_runs",
			append([]string{"Workflow.runs"}, checkConnectionCovers("WorkflowRun")...), workflowRunCols, workflowRunOnlyREST, "WorkflowRun",
			func(c cast) []string { return c.workflows },
			func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				return gqlCheckList(c, v, checkNodeQuery(c, s, ids.Workflow, "Workflow"), "runs", "", workflowRunCols)
			}),
		list("workflow run's jobs", "actions/list-jobs-for-workflow-run", "runs/{id}/jobs", "jobs", nil, workflowJobCols, workflowJobOnlyREST, "CheckRun",
			func(c cast) []string { return c.workflowRuns },
			func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				// They are the check runs of the run's suite, the ID before its own, which
				// GraphQL lists newest first and REST's jobs oldest first (observed).
				out := gqlCheckList(c, v, checkNodeQuery(c, suiteOfRun(c, s), ids.CheckSuite, "CheckSuite"), "checkRuns", "", workflowJobCols)
				slices.Reverse(out.rows)
				return out
			}),
		one("workflow run", "actions/get-workflow-run", "runs", "WorkflowRun", ids.WorkflowRun, workflowRunCols, workflowRunOnlyREST,
			func(c cast) []string { return c.workflowRuns }),
		one("workflow job", "actions/get-job-for-workflow-run", "jobs", "CheckRun", ids.CheckRun, workflowJobCols, workflowJobOnlyREST,
			func(c cast) []string { return c.jobs }),
		one("workflow", "actions/get-workflow", "workflows", "Workflow", ids.Workflow, workflowCols, workflowOnlyREST,
			func(c cast) []string { return c.workflows }),
	}
}
