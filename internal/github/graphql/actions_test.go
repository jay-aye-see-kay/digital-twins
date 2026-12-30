package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 146: GitHub Actions as a check source, in the base world: the CI
// workflow ran on acme/api#11's head on push (run 1) and for the pull
// request (run 2), each with a build and a lint job that pass. Every value
// is believed (docs/checks.md); none is captured.

// TestActionsGraphQL reads the pull request run's suite: its App, workflow
// run, workflow, jobs and steps.
func TestActionsGraphQL(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { commits(last: 1) { nodes { commit {
  checkSuites(first: 1) { totalCount nodes {
    id status conclusion creator { login }
    app { id databaseId slug name url description createdAt updatedAt }
    workflowRun { id databaseId runNumber runAttempt event displayTitle url resourcePath createdAt updatedAt
      checkSuite { id }
      workflow { id databaseId name state url resourcePath createdAt updatedAt } }
    checkRuns(first: 1) { nodes { databaseId name url permalink resourcePath detailsUrl
      steps(first: 2) { totalCount nodes { number name status conclusion startedAt completedAt secondsToCompletion } } } }
  } }
} } } } } }`
	r := f.ask("dana", q)
	suite := obj(arr(obj(headCommit(r)["checkSuites"])["nodes"])[0])
	run := obj(suite["workflowRun"])
	wf := obj(run["workflow"])
	job := obj(arr(obj(suite["checkRuns"])["nodes"])[0])
	if !strings.HasPrefix(str(suite["id"]), "CS_") || !strings.HasPrefix(str(run["id"]), "WFR_") || !strings.HasPrefix(str(wf["id"]), "W_") {
		t.Fatalf("node IDs: %s", r.Raw)
	}
	runID, jobID := int(num(run["databaseId"])), int(num(job["databaseId"]))
	jobPath := fmt.Sprintf("/acme/api/actions/runs/%d/job/%d", runID, jobID)
	r.want(t, fmt.Sprintf(`{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"checkSuites":{"totalCount":2,"nodes":[{
  "id":%[1]q,"status":"COMPLETED","conclusion":"SUCCESS","creator":{"login":"alice"},
  "app":{"id":"MDM6QXBwMTUzNjg=","databaseId":15368,"slug":"github-actions","name":"GitHub Actions","url":"https://help.github.com/en/actions",
    "description":"Automate your workflow from idea to production","createdAt":"2018-07-30T09:30:17Z","updatedAt":"2024-04-10T20:33:16Z"},
  "workflowRun":{"id":%[2]q,"databaseId":%[3]d,"runNumber":2,"runAttempt":1,"event":"pull_request","displayTitle":"Serve /metrics from the router",
    "url":"https://github.com/acme/api/actions/runs/%[3]d","resourcePath":"/acme/api/actions/runs/%[3]d",
    "createdAt":%[4]q,"updatedAt":%[5]q,"checkSuite":{"id":%[1]q},
    "workflow":{"id":%[6]q,"databaseId":%[7]d,"name":"CI","state":"ACTIVE","url":"https://github.com/acme/api/actions/workflows/ci.yml",
      "resourcePath":"/acme/api/actions/workflows/ci.yml","createdAt":%[8]q,"updatedAt":%[8]q}},
  "checkRuns":{"nodes":[{"databaseId":%[9]d,"name":"lint","url":"https://github.com%[10]s","permalink":"https://github.com%[10]s",
    "resourcePath":%[10]q,"detailsUrl":"https://github.com%[10]s",
    "steps":{"totalCount":3,"nodes":[
      {"number":1,"name":"Set up job","status":"COMPLETED","conclusion":"SUCCESS","startedAt":%[11]q,"completedAt":%[11]q,"secondsToCompletion":0},
      {"number":2,"name":"Run golangci-lint","status":"COMPLETED","conclusion":"SUCCESS","startedAt":%[11]q,"completedAt":%[11]q,"secondsToCompletion":0}]}}]}
}]}}}]}}}}`, str(suite["id"]), str(run["id"]), runID, str(run["createdAt"]), str(run["updatedAt"]), str(wf["id"]), int(num(wf["databaseId"])),
		str(wf["createdAt"]), jobID, jobPath, str(obj(arr(obj(job["steps"])["nodes"])[0])["startedAt"])))

	// The build job of the push run: a step that took a second, and
	// steps(number:).
	const build = `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { commits(last: 1) { nodes { commit {
  checkSuites(last: 1) { nodes { workflowRun { runNumber event displayTitle }
    checkRuns(first: 1, filterBy: {checkName: "build"}) { nodes { steps(first: 5, number: 1) { nodes { number name startedAt completedAt secondsToCompletion } } } } } }
} } } } } }`
	f.ask("dana", build).want(t, `{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"checkSuites":{"nodes":[{
  "workflowRun":{"runNumber":1,"event":"push","displayTitle":"Serve /metrics"},
  "checkRuns":{"nodes":[{"steps":{"nodes":[{"number":1,"name":"Set up job","startedAt":"2025-06-03T10:31:15Z","completedAt":"2025-06-03T10:31:16Z","secondsToCompletion":1}]}}]}}]}}}]}}}}`)

	// The public App's legacy ID from the suite round-trips through node.
	appID := str(obj(suite["app"])["id"])
	f.ask(world.Erin, fmt.Sprintf(`{ node(id: %q) { ... on App { id databaseId slug } } }`, appID)).
		want(t, fmt.Sprintf(`{"node":{"id":%q,"databaseId":15368,"slug":"github-actions"}}`, appID))

	// The workflow run and workflow by node ID.
	for _, id := range []string{str(run["id"]), str(wf["id"])} {
		f.ask("dana", fmt.Sprintf(`{ node(id: %q) { id ... on WorkflowRun { runNumber workflow { id } } ... on Workflow { name } } }`, id)).
			want(t, map[bool]string{
				true:  fmt.Sprintf(`{"node":{"id":%q,"runNumber":2,"workflow":{"id":%q}}}`, id, str(wf["id"])),
				false: fmt.Sprintf(`{"node":{"id":%q,"name":"CI"}}`, id),
			}[id == str(run["id"])])
	}
}

// TestActionsGraphQLGh reads the rollup of acme/api#11 as gh's pr checks
// selects it (without isRequired, card 144's): each job's workflow and
// event.
func TestActionsGraphQLGh(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("dana", `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { statusCheckRollup { state contexts(first: 100) { nodes {
  __typename ... on CheckRun { name status conclusion checkSuite { workflowRun { event workflow { name } } } } } } } } } }`)
	nodes := arr(obj(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["statusCheckRollup"])["contexts"])["nodes"])
	got := make([]string, 0, len(nodes))
	for _, n := range nodes {
		n := obj(n)
		wr := obj(obj(n["checkSuite"])["workflowRun"])
		got = append(got, fmt.Sprintf("%s/%s (%s) %s", str(obj(wr["workflow"])["name"]), n["name"], wr["event"], n["conclusion"]))
	}
	if want := "CI/lint (pull_request) SUCCESS CI/build (pull_request) SUCCESS CI/lint (push) SUCCESS CI/build (push) SUCCESS"; strings.Join(got, " ") != want {
		t.Errorf("rollup\n got %s\nwant %s\n%s", strings.Join(got, " "), want, r.Raw)
	}
}

// TestActionsAppUnknowns: the built-in App's client ID and badge colour
// aren't known, so they are refused for it alone; a registered App's
// answer as before.
func TestActionsAppUnknowns(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, field := range []string{"clientId", "logoBackgroundColor"} {
		f.ask("dana", `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { commits(last: 1) { nodes { commit { checkSuites(first: 1) { nodes { app { `+field+` } } } } } } } } }`).
			wantError(t, "NOT_IMPLEMENTED", `["repository","pullRequest","commits","nodes",0,"commit","checkSuites","nodes",0,"app","`+field+`"]`,
				"not implemented: App."+field+" of the built-in GitHub Actions App")
	}
	r := f.ask("dana", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { commits(last: 1) { nodes { commit { checkSuites(first: 1) { nodes { app { slug clientId logoBackgroundColor } workflowRun { id } } } } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("a registered App: %s", r.Raw)
	}
	for _, n := range arr(obj(headCommit(r)["checkSuites"])["nodes"]) {
		app := obj(obj(n)["app"])
		if str(app["clientId"]) == "" || app["logoBackgroundColor"] != "ffffff" || obj(n)["workflowRun"] != nil {
			t.Errorf("a registered App's suite: %v", n)
		}
	}
}

// TestActionsPrivateNodes distinguishes repository reach from checks:read.
func TestActionsPrivateNodes(t *testing.T) {
	t.Parallel()
	f := rollupPermissionsFixture(t)
	in := f.installationOn("rollup-reader")
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "ops-checks", Login: "rollup-reader[bot]", Installation: in, Repositories: []string{"ops"}, Permissions: map[string]string{"checks": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "ops-metadata", Login: "rollup-reader[bot]", Installation: in, Repositories: []string{"ops"}, Permissions: map[string]string{"metadata": "read"}}))
	const ops = `repository(owner: "acme", name: "ops")`
	ref := f.ask(world.Alice, `{ `+ops+` { ref(qualifiedName: "main") { target { oid } } } }`)
	sha := str(lookup(ref.Data, "repository", "ref", "target", "oid"))
	f.append(eventlog.By(world.Alice, prdomain.WorkflowRunRequested{Repo: "acme/ops", Path: ".github/workflows/ci #100%?.yaml", Name: "Operations CI", Event: "push", SHA: sha, Branch: "main", Title: "Initialize ops", Jobs: prdomain.Plan{{Key: "check", Name: "check", Labels: []string{"ubuntu-latest"}}}}))
	r := f.ask(world.Alice, fmt.Sprintf(`{ %s { object(oid: %q) { ... on Commit {
		checkSuites(first: 1) { nodes { workflowRun { id workflow { id } } } }
	} } } }`, ops, sha))
	run := lookup(r.Data, "repository", "object", "checkSuites", "nodes", 0, "workflowRun")
	runID, workflowID := str(lookup(run, "id")), str(lookup(run, "workflow", "id"))
	if runID == "" || workflowID == "" || len(r.Errors) != 0 {
		t.Fatalf("private workflow IDs: %s", r.Raw)
	}
	const resource = "/acme/ops/actions/workflows/ci%20%23100%25%3F.yaml"
	wantWorkflow := fmt.Sprintf(`{"id":%q,"resourcePath":%q,"url":%q}`, workflowID, resource, "https://github.com"+resource)
	for _, tc := range []struct{ id, selectFields, want string }{
		{runID, `... on WorkflowRun { workflow { id resourcePath url } }`, fmt.Sprintf(`{"id":%q,"workflow":%s}`, runID, wantWorkflow)},
		{workflowID, `... on Workflow { resourcePath url }`, wantWorkflow},
	} {
		query := fmt.Sprintf(`{ node(id: %q) { id %s } }`, tc.id, tc.selectFields)
		for _, v := range []string{world.Alice, "token:ops-checks"} {
			f.ask(v, query).want(t, fmt.Sprintf(`{"node":%s}`, tc.want))
		}
		for _, v := range []string{world.Erin, checksOnly} {
			r := f.ask(v, query)
			r.wantError(t, "NOT_FOUND", `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", tc.id))
			r.wantData(t, `{"node":null}`)
		}
		r := f.ask("token:ops-metadata", query)
		r.wantError(t, "FORBIDDEN", `["node"]`, integrationError)
		r.wantData(t, `{"node":null}`)
	}
}

// A workflow object is independently gated even if its resolver already
// checks installation permissions before fetching it.
func TestActionsTypePermissions(t *testing.T) {
	t.Parallel()
	for _, node := range []model.Node{&model.Workflow{}, &model.WorkflowRun{}} {
		if !deniedType(node, map[string]string{"metadata": "read", "statuses": "read"}) {
			t.Errorf("%T is reachable without checks:read", node)
		}
		if deniedType(node, map[string]string{"checks": "read"}) {
			t.Errorf("%T is denied with checks:read", node)
		}
	}
}

// headCommit is the commit of pullRequest { commits(last: 1) } in a reply.
func headCommit(r reply) map[string]any {
	commits := obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["commits"])
	return obj(obj(arr(commits["nodes"])[0])["commit"])
}

// TestWorkflowRuns: Workflow.runs is newest first, and oldest first when asked, with
// cursors that page both ways and a count of them all.
func TestWorkflowRuns(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("dana", `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { commits(last: 1) { nodes { commit {
  checkSuites(first: 1) { nodes { workflowRun { workflow { id } } } } } } } } } }`)
	workflow := str(lookup(headCommit(r), "checkSuites", "nodes", 0, "workflowRun", "workflow", "id"))
	runs := func(args string) (numbers string, page any) {
		t.Helper()
		r := f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Workflow { runs(%s) { totalCount
			pageInfo { hasNextPage hasPreviousPage endCursor startCursor } edges { cursor node { runNumber } } nodes { runNumber checkSuite { conclusion } workflow { id } } } } } }`, workflow, args))
		if len(r.Errors) != 0 {
			t.Fatalf("%s: %s", args, r.Raw)
		}
		conn := lookup(r.Data, "node", "runs")
		if num(lookup(conn, "totalCount")) != 2 {
			t.Errorf("%s: %s", args, r.Raw)
		}
		nodes := arr(lookup(conn, "nodes"))
		got := make([]string, 0, len(nodes))
		for _, n := range nodes {
			if str(lookup(n, "checkSuite", "conclusion")) != "SUCCESS" || str(lookup(n, "workflow", "id")) != workflow {
				t.Errorf("%s: %v", args, n)
			}
			got = append(got, fmt.Sprint(num(lookup(n, "runNumber"))))
		}
		return strings.Join(got, " "), lookup(conn, "pageInfo")
	}
	for args, want := range map[string]string{
		"first: 5": "2 1", "last: 1": "1",
		"first: 5, orderBy: {field: CREATED_AT, direction: ASC}":  "1 2",
		"first: 5, orderBy: {field: CREATED_AT, direction: DESC}": "2 1",
	} {
		if got, _ := runs(args); got != want {
			t.Errorf("%s: %s, want %s", args, got, want)
		}
	}
	first, page := runs("first: 1")
	if first != "2" || !flag(lookup(page, "hasNextPage")) {
		t.Errorf("the first page: %s %v", first, page)
	}
	second, page := runs(fmt.Sprintf("first: 1, after: %q", str(lookup(page, "endCursor"))))
	if second != "1" || flag(lookup(page, "hasNextPage")) || !flag(lookup(page, "hasPreviousPage")) {
		t.Errorf("the second page: %s %v", second, page)
	}
	if back, _ := runs(fmt.Sprintf("last: 1, before: %q", str(lookup(page, "startCursor")))); back != "2" {
		t.Errorf("back: %s", back)
	}
}

// TestActionsRerequestSuite: rerequestCheckSuite of a suite of GitHub Actions' runs its
// workflow run again (believed, docs/actions.md#re-running): the same suite and run, in a
// second attempt. An App, whose suite it isn't, is refused, and one that is going on is
// refused by name.
func TestActionsRerequestSuite(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const api = `repository(owner: "acme", name: "api")`
	main := str(lookup(f.ask(world.Alice, `{ `+api+` { ref(qualifiedName: "main") { target { oid } } } }`).Data, "repository", "ref", "target", "oid"))
	f.append(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: "acme/api", Path: ".github/workflows/ci.yml", Name: "CI", Event: "push", SHA: main, Branch: "main", Title: "CI", Jobs: prdomain.Plan{{Key: "build", Name: "build", Labels: []string{"ubuntu-latest"}}, {Key: "lint", Name: "lint", Labels: []string{"ubuntu-latest"}}}}))
	r := f.ask(world.Alice, fmt.Sprintf(`{ %s { id object(oid: %q) { ... on Commit { checkSuites(first: 1) { nodes { id workflowRun { databaseId } } } } } } }`, api, main))
	node := lookup(r.Data, "repository", "object", "checkSuites", "nodes", 0)
	suite := str(lookup(node, "id"))
	f.append(eventlog.By("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: int64(num(lookup(node, "workflowRun", "databaseId")))}))
	input := fmt.Sprintf(`repositoryId: %q, checkSuiteId: %q`, str(lookup(r.Data, "repository", "id")), suite)
	got := mutate(f, world.Alice, "rerequestCheckSuite", input, `checkSuite { id status conclusion checkRuns(first: 5) { totalCount } workflowRun { runAttempt } }`)
	reply{Data: got}.wantData(t, fmt.Sprintf(`{"checkSuite":{"id":%q,"status":"QUEUED","conclusion":null,"checkRuns":{"totalCount":2},"workflowRun":{"runAttempt":2}}}`, suite))
	wantRefused(t, f, world.Alice, "rerequestCheckSuite", input, "NOT_IMPLEMENTED", "not implemented: Mutation.rerequestCheckSuite: GitHub's answer to re-running a workflow run that it refuses")
	wantRefused(t, f, world.Dana, "rerequestCheckSuite", input, "FORBIDDEN", "dana does not have the correct permissions to execute `RerequestCheckSuite`")
}
