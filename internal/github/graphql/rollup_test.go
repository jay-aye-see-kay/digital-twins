package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 142's reads: the status check rollup, check runs and suites, in the
// base world, with acme-ci's runs on acme/api#3's head beside Bob's
// statuses (ci/build success, ci/lint failure).

// checkRun appends acme-ci's check run on a commit of acme/api; extra is
// more of the payload (`,"conclusion":"success"`).
func checkRun(f *fixture, repo, sha, name, extra string) {
	f.t.Helper()
	run := twintest.JSON[prdomain.CheckRunCreated](f.t, `{"name":"`+name+`"`+extra+`}`)
	run.Repo, run.HeadSHA = repo, sha
	f.append(eventlog.By(world.CIAppBot, run))
}

// checkRunDone completes acme-ci's run with the database ID.
func checkRunDone(f *fixture, id int64, conclusion string) {
	f.t.Helper()
	f.append(eventlog.By("acme-ci[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Conclusion: prdomain.CheckConclusion(conclusion)}))
}

// postStatus appends Bob's status on a commit of acme/api.
func postStatus(f *fixture, sha, context, state string) {
	f.t.Helper()
	f.append(eventlog.By("bob", prdomain.StatusPosted{Repo: "acme/api", SHA: sha, State: prdomain.StatusState(state), Context: context}))
}

// shaOf is the head of acme/api#3, or main's.
func shaOf(f *fixture, what string) string {
	f.t.Helper()
	q := `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { headRefOid } } }`
	if what == "main" {
		q = `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { oid } } } }`
	}
	r := f.ask("alice", q)
	repo := obj(obj(r.Data)["repository"])
	if what == "main" {
		return str(obj(obj(repo["ref"])["target"])["oid"])
	}
	return str(obj(repo["pullRequest"])["headRefOid"])
}

// buildRunID is the database ID of the latest build run on acme/api#3's
// head, read through the rollup.
func buildRunID(f *fixture) int64 {
	f.t.Helper()
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun { name databaseId } } } } } } }`)
	for _, n := range arr(obj(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["statusCheckRollup"])["contexts"])["nodes"]) {
		if str(obj(n)["name"]) == "build" {
			return int64(num(obj(n)["databaseId"]))
		}
	}
	f.t.Fatalf("no build run: %s", r.Raw)
	return 0
}

const rollupOf3 = `repository(owner: "acme", name: "api") { pullRequest(number: 3) { `

// TestStatusCheckRollup: gh's default query (the counts of the last
// commit's rollup), the contexts (statuses, then the latest run of each
// name in each suite, newest first), the pull request's
// and its head commit's rollups alike, Status.combinedContexts, and a null
// rollup for a commit with nothing reported.
func TestStatusCheckRollup(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"failure"`)
	checkRun(f, "acme/api", head, "test", `,"status":"in_progress"`)
	checkRun(f, "acme/api", head, "build", `,"status":"queued"`) // a rerun hides the failure
	checkRun(f, "acme/api", head, "docs", `,"conclusion":"skipped"`)

	// gh pr view's default query (strings in gh 2.106.1).
	gh := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup: commits(last: 1) { nodes { commit { statusCheckRollup { contexts {
		checkRunCount, checkRunCountsByState { state, count }, statusContextCount, statusContextCountsByState { state, count } } } } } } } } }`)
	gh.want(t, `{"repository":{"pullRequest":{"statusCheckRollup":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{
		"checkRunCount":3,"checkRunCountsByState":[{"state":"IN_PROGRESS","count":1},{"state":"QUEUED","count":1},{"state":"SKIPPED","count":1}],
		"statusContextCount":2,"statusContextCountsByState":[{"state":"FAILURE","count":1},{"state":"SUCCESS","count":1}]}}}}]}}}}`)

	r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { id state commit { oid }
		contexts(first: 100) { totalCount pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
			edges { cursor }
			nodes { __typename
				... on StatusContext { context state }
				... on CheckRun { name status conclusion checkSuite { workflowRun { event workflow { name } } } } } } }
		commits(last: 1) { nodes { commit { oid statusCheckRollup { id state } status { combinedContexts { totalCount checkRunCount } } } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	pull := obj(obj(r.Data)["repository"])["pullRequest"]
	ru := obj(obj(pull)["statusCheckRollup"])
	if !strings.HasPrefix(str(ru["id"]), "SCR_") || ru["state"] != "FAILURE" || str(obj(ru["commit"])["oid"]) != head {
		t.Errorf("rollup %v", ru)
	}
	contexts := obj(ru["contexts"])
	var got []string
	for _, n := range arr(contexts["nodes"]) {
		n := obj(n)
		if n["__typename"] == "StatusContext" {
			got = append(got, fmt.Sprintf("%s=%s", n["context"], n["state"]))
			continue
		}
		got = append(got, fmt.Sprintf("%s:%s/%v", n["name"], n["status"], n["conclusion"]))
		if wr := obj(n["checkSuite"]); wr == nil || wr["workflowRun"] != nil {
			t.Errorf("an App's suite has no workflow run: %v", n["checkSuite"])
		}
	}
	want := "ci/build=SUCCESS ci/lint=FAILURE docs:COMPLETED/SKIPPED build:QUEUED/<nil> test:IN_PROGRESS/<nil>"
	if strings.Join(got, " ") != want {
		t.Errorf("contexts\n got %s\nwant %s", strings.Join(got, " "), want)
	}
	if contexts["totalCount"] != float64(5) || len(arr(contexts["edges"])) != 5 || flag(obj(contexts["pageInfo"])["hasNextPage"]) {
		t.Errorf("connection %v", contexts)
	}
	last := obj(arr(obj(obj(pull)["commits"])["nodes"])[0])
	commit := obj(last["commit"])
	if obj(commit["statusCheckRollup"])["id"] != ru["id"] || obj(commit["statusCheckRollup"])["state"] != "FAILURE" {
		t.Errorf("the last commit's rollup %v, the pull request's %v", commit["statusCheckRollup"], ru)
	}
	if cc := obj(obj(commit["status"])["combinedContexts"]); cc["totalCount"] != float64(5) || cc["checkRunCount"] != float64(3) {
		t.Errorf("Status.combinedContexts %v", cc)
	}

	// main has neither a status nor a run.
	f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { ... on Commit { statusCheckRollup { state } } } } } }`).
		want(t, `{"repository":{"ref":{"target":{"statusCheckRollup":null}}}}`)
}

// TestRollupContextsPaging: the contexts paged by position, and the page
// size capped at 100.
func TestRollupContextsPaging(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"failure"`)
	checkRun(f, "acme/api", head, "test", `,"status":"in_progress"`)
	checkRun(f, "acme/api", head, "docs", `,"conclusion":"skipped"`)
	// Paging by position: two, then the rest after the second's cursor.
	page := func(args string) map[string]any {
		r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(`+args+`) { pageInfo { hasNextPage hasPreviousPage endCursor }
			nodes { ... on StatusContext { context } ... on CheckRun { name } } } } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("errors: %s", r.Raw)
		}
		return obj(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["statusCheckRollup"])["contexts"])
	}
	first := page("first: 2")
	if len(arr(first["nodes"])) != 2 || !flag(obj(first["pageInfo"])["hasNextPage"]) {
		t.Errorf("first page %v", first)
	}
	rest := page(fmt.Sprintf("first: 10, after: %q", obj(first["pageInfo"])["endCursor"]))
	if n := arr(rest["nodes"]); len(n) != 3 || obj(n[0])["name"] != "docs" || flag(obj(rest["pageInfo"])["hasNextPage"]) || !flag(obj(rest["pageInfo"])["hasPreviousPage"]) {
		t.Errorf("second page %v", rest)
	}
	f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 101) { totalCount } } } } }`).
		wantError(t, "EXCESSIVE_PAGINATION", `["repository","pullRequest","statusCheckRollup","contexts"]`,
			"Requesting 101 records on the `contexts` connection exceeds the `first` limit of 100 records.")

}

// TestRollupStateChanges: a gate reading the rollup's state through each
// change on main, and the state refused, not guessed, where the documented
// rule doesn't settle it, the counts still answering.
func TestRollupStateChanges(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := shaOf(f, "main")
	read := func() string {
		t.Helper()
		r := f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { ... on Commit { statusCheckRollup { state } } } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("errors: %s", r.Raw)
		}
		return str(obj(obj(obj(obj(obj(r.Data)["repository"])["ref"])["target"])["statusCheckRollup"])["state"])
	}
	steps := []struct {
		do   func()
		want string
	}{
		{func() { postStatus(f, main, "ci/build", "pending") }, "PENDING"},
		{func() { postStatus(f, main, "ci/build", "success") }, "SUCCESS"},
		{func() { checkRun(f, "acme/api", main, "test", `,"status":"queued"`) }, "PENDING"},
		{func() { checkRunDone(f, runIDOnMain(f, main, "test"), "neutral") }, "SUCCESS"},
		{func() { checkRun(f, "acme/api", main, "lint", `,"conclusion":"timed_out"`) }, "FAILURE"},
		{func() { checkRun(f, "acme/api", main, "lint", `,"conclusion":"success"`) }, "SUCCESS"},
		{func() { postStatus(f, main, "ci/deploy", "error") }, "ERROR"},
	}
	for i, s := range steps {
		s.do()
		if got := read(); got != s.want {
			t.Errorf("step %d: %s, want %s", i, got, s.want)
		}
	}
	// An error status beside a failing run: which wins isn't known.
	checkRun(f, "acme/api", main, "e2e", `,"conclusion":"failure"`)
	q := `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { ... on Commit { statusCheckRollup { state } } } } } }`
	r := f.ask("dana", q)
	if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" || !strings.HasPrefix(str(r.Errors[0]["message"]), "not implemented: StatusCheckRollup.state") ||
		jsonString(t, r.Errors[0]["path"]) != `["repository","ref","target","statusCheckRollup","state"]` {
		t.Errorf("an unsettled state: %s", r.Raw)
	}
	f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { ... on Commit { statusCheckRollup { contexts { checkRunCount statusContextCount } } } } } } }`).
		want(t, `{"repository":{"ref":{"target":{"statusCheckRollup":{"contexts":{"checkRunCount":3,"statusContextCount":2}}}}}}`)
}

// runIDOnMain is the newest run of the name on main.
func runIDOnMain(f *fixture, main, name string) int64 {
	f.t.Helper()
	r := f.ask("alice", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun { name databaseId } } } } } } } }`, main))
	for _, n := range arr(obj(obj(obj(obj(obj(r.Data)["repository"])["object"])["statusCheckRollup"])["contexts"])["nodes"]) {
		if str(obj(n)["name"]) == name {
			return int64(num(obj(n)["databaseId"]))
		}
	}
	f.t.Fatalf("no run %q on main: %s", name, r.Raw)
	return 0
}

// TestCheckRunAndSuiteFields: a run's fields, annotations and (empty)
// steps, and its suite's, with the suite's runs filtered.
func TestCheckRunAndSuiteFields(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"failure","started_at":"2025-12-31T23:00:00Z","details_url":"https://ci.acme.test/1","external_id":"job-1",
		"output":{"title":"Build failed","summary":"2 problems","text":"See below","annotations":[
			{"path":"config/app.yml","start_line":3,"end_line":3,"start_column":5,"end_column":9,"annotation_level":"failure","message":"bad key","title":"Key","raw_details":"key: x"},
			{"path":"a b.txt","start_line":1,"end_line":4,"annotation_level":"notice","message":"long"}]}`)
	checkRun(f, "acme/api", head, "lint", `,"status":"queued"`)
	build := buildRunID(f)
	r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun {
		id databaseId name status conclusion startedAt completedAt detailsUrl externalId title summary text url permalink resourcePath
		repository { nameWithOwner }
		annotations(first: 10) { totalCount nodes { annotationLevel blobUrl path message title rawDetails location { start { line column } end { line column } } } }
		steps(first: 10) { totalCount nodes { name } }
		checkSuite { id databaseId createdAt updatedAt status conclusion app { slug name } commit { oid } repository { nameWithOwner } workflowRun { id }
			all: checkRuns(first: 10) { totalCount nodes { name } }
			lint: checkRuns(first: 10, filterBy: {checkName: "lint"}) { nodes { name } }
			done: checkRuns(first: 10, filterBy: {status: COMPLETED}) { nodes { name } }
			override: checkRuns(first: 10, filterBy: {status: QUEUED, statuses: [COMPLETED, IN_PROGRESS]}) { nodes { name } }
			failed: checkRuns(first: 10, filterBy: {conclusions: [FAILURE, SKIPPED]}) { nodes { name } }
			other: checkRuns(first: 10, filterBy: {appId: 1}) { totalCount } } } } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	var run map[string]any
	for _, n := range arr(obj(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["statusCheckRollup"])["contexts"])["nodes"]) {
		if obj(n)["name"] == "build" {
			run = obj(n)
		}
	}
	path := fmt.Sprintf("/acme/api/runs/%d", build)
	if !strings.HasPrefix(str(run["id"]), "CR_") || run["databaseId"] != float64(build) || run["status"] != "COMPLETED" || run["conclusion"] != "FAILURE" ||
		run["startedAt"] != "2025-12-31T23:00:00Z" || str(run["completedAt"]) == "" || run["detailsUrl"] != "https://ci.acme.test/1" || run["externalId"] != "job-1" ||
		run["title"] != "Build failed" || run["summary"] != "2 problems" || run["text"] != "See below" ||
		run["url"] != "https://github.com"+path || run["permalink"] != run["url"] || run["resourcePath"] != path ||
		obj(run["repository"])["nameWithOwner"] != "acme/api" {
		t.Errorf("run %v", run)
	}
	notes := obj(run["annotations"])
	wantNotes := fmt.Sprintf(`{"totalCount":2,"nodes":[
		{"annotationLevel":"FAILURE","blobUrl":"https://github.com/acme/api/blob/%[1]s/config%%2Fapp.yml","path":"config/app.yml","message":"bad key","title":"Key","rawDetails":"key: x","location":{"start":{"line":3,"column":5},"end":{"line":3,"column":9}}},
		{"annotationLevel":"NOTICE","blobUrl":"https://github.com/acme/api/blob/%[1]s/a%%20b.txt","path":"a b.txt","message":"long","title":null,"rawDetails":null,"location":{"start":{"line":1,"column":null},"end":{"line":4,"column":null}}}]}`, head)
	reply{Data: notes}.wantData(t, wantNotes)
	reply{Data: run["steps"]}.wantData(t, `{"totalCount":0,"nodes":[]}`)
	wantSuiteFields(t, obj(run["checkSuite"]), head, build)
}

// wantSuiteFields checks TestCheckRunAndSuiteFields's suite.
func wantSuiteFields(t *testing.T, suite map[string]any, head string, build int64) {
	t.Helper()
	if !strings.HasPrefix(str(suite["id"]), "CS_") || num(suite["databaseId"]) <= float64(build) || suite["createdAt"] == nil || suite["updatedAt"] == nil ||
		suite["status"] != "IN_PROGRESS" || suite["conclusion"] != nil ||
		obj(suite["app"])["slug"] != "acme-ci" || obj(suite["commit"])["oid"] != head || obj(suite["repository"])["nameWithOwner"] != "acme/api" ||
		suite["workflowRun"] != nil {
		t.Errorf("suite %v", suite)
	}
	names := func(key string) string {
		nodes := arr(obj(suite[key])["nodes"])
		out := make([]string, 0, len(nodes))
		for _, n := range nodes {
			out = append(out, str(obj(n)["name"]))
		}
		return strings.Join(out, " ")
	}
	for key, want := range map[string]string{"all": "lint build", "lint": "lint", "done": "build", "override": "build", "failed": "build"} {
		if got := names(key); got != want {
			t.Errorf("checkRuns %s: %q, want %q", key, got, want)
		}
	}
	if obj(suite["other"])["totalCount"] != float64(0) {
		t.Errorf("another App's runs: %v", suite["other"])
	}

}

func TestRefusedCheckFilters(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	checkRun(f, "acme/api", shaOf(f, "head"), "build", `,"conclusion":"success"`)
	for _, tc := range []struct{ path, reason string }{
		{"commit { checkSuites(first: 1, filterBy: {appId: 0}) { totalCount } }", "CheckSuiteFilter.appId"},
		{"checkRuns(first: 1, filterBy: {appId: -1}) { totalCount }", "CheckRunFilter.appId"},
		{"checkRuns(first: 1, filterBy: {statuses: []}) { totalCount }", "CheckRunFilter.statuses"},
	} {
		r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun { checkSuite { `+tc.path+` } } } } } } } }`)
		if !strings.Contains(r.Raw, "not implemented: "+tc.reason) {
			t.Errorf("%s: %s", tc.path, r.Raw)
		}
	}
}

// TestCheckFieldsNotImplemented: what isn't modelled, or is another
// card's, says so by name.
func TestCheckFieldsNotImplemented(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	checkRun(f, "acme/api", shaOf(f, "head"), "build", `,"conclusion":"success","output":{"title":"t","summary":"s","annotations":[{"path":"a","start_line":1,"end_line":1,"annotation_level":"notice","message":"m"}]}`)
	// Not modelled, or another card's, and said so.
	for _, tc := range []struct{ field, path string }{
		{"CheckRun.deployment", "deployment { id }"},
		{"CheckSuite.push", "checkSuite { push { id } }"},
		{"CheckAnnotation.databaseId", "annotations(first: 1) { nodes { databaseId } }"},
	} {
		r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun { `+tc.path+` } } } } } } }`)
		if !strings.Contains(r.Raw, `"not implemented: `+tc.field+`"`) {
			t.Errorf("%s: %s", tc.field, r.Raw)
		}
	}
	r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 100) { nodes { ... on CheckRun { checkSuite { checkRuns(first: 1, filterBy: {checkName: ""}) { totalCount } } } } } } } } }`)
	if !strings.Contains(r.Raw, `not implemented: CheckRunFilter.checkName: \"\"`) {
		t.Errorf("an empty checkName: %s", r.Raw)
	}
}

// TestCheckNodes: node(id:) finds a run, a suite, a status (superseded or
// not), a commit's Status and its rollup; another repository's ID for one,
// or one the viewer can't see, is NOT_FOUND.
func TestCheckNodes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"status":"queued"`)
	r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { id contexts(first: 100) { nodes {
		... on CheckRun { id name checkSuite { id } } ... on StatusContext { id context } } } }
		commits(last: 1) { nodes { commit { status { id } } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	pull := obj(obj(obj(r.Data)["repository"])["pullRequest"])
	ru := obj(pull["statusCheckRollup"])
	var runID, suiteID, statusID string
	for _, n := range arr(obj(ru["contexts"])["nodes"]) {
		n := obj(n)
		switch {
		case n["name"] == "build":
			runID, suiteID = str(n["id"]), str(obj(n["checkSuite"])["id"])
		case n["context"] == "ci/build":
			statusID = str(n["id"])
		}
	}
	commitStatusID := str(obj(obj(obj(arr(obj(pull["commits"])["nodes"])[0])["commit"])["status"])["id"])
	for _, tc := range []struct{ id, fragment, want string }{
		{runID, `... on CheckRun { name }`, `{"name":"build"}`},
		{suiteID, `... on CheckSuite { app { slug } }`, `{"app":{"slug":"acme-ci"}}`},
		{statusID, `... on StatusContext { context state }`, `{"context":"ci/build","state":"SUCCESS"}`},
		{commitStatusID, `... on Status { state }`, `{"state":"FAILURE"}`},
		{str(ru["id"]), `... on StatusCheckRollup { state contexts { checkRunCount } }`, `{"state":"FAILURE","contexts":{"checkRunCount":1}}`},
	} {
		f.ask("dana", fmt.Sprintf(`{ node(id: %q) { id %s } }`, tc.id, tc.fragment)).
			want(t, fmt.Sprintf(`{"node":%s}`, strings.Replace(tc.want, "{", fmt.Sprintf(`{"id":%q,`, tc.id), 1)))
	}
	// A private repository's run, for a viewer who can't see it.
	ops := f.ask("alice", `{ repository(owner: "acme", name: "ops") { ref(qualifiedName: "main") { target { oid } } } }`)
	opsSHA := str(obj(obj(obj(obj(ops.Data)["repository"])["ref"])["target"])["oid"])
	checkRun(f, "acme/ops", opsSHA, "secret", `,"status":"queued"`)
	secret := f.ask("alice", fmt.Sprintf(`{ repository(owner: "acme", name: "ops") { object(oid: %q) { ... on Commit { statusCheckRollup { id contexts(first: 1) { nodes { ... on CheckRun { id checkSuite { id } } } } } } } } }`, opsSHA))
	sru := obj(obj(obj(obj(secret.Data)["repository"])["object"])["statusCheckRollup"])
	srun := obj(arr(obj(sru["contexts"])["nodes"])[0])
	for _, id := range []string{str(sru["id"]), str(srun["id"]), str(obj(srun["checkSuite"])["id"])} {
		if id == "" {
			t.Fatalf("ops: %s", secret.Raw)
		}
		f.ask("alice", fmt.Sprintf(`{ node(id: %q) { id } }`, id)).want(t, fmt.Sprintf(`{"node":{"id":%q}}`, id))
		f.ask("erin", fmt.Sprintf(`{ node(id: %q) { id } }`, id)).
			wantError(t, "NOT_FOUND", `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", id))
	}
	// Another repository's ID for the run, and main's rollup and Status,
	// which don't exist, find nothing.
	repos := f.ask("alice", `{ api: repository(owner: "acme", name: "api") { databaseId } ops: repository(owner: "acme", name: "ops") { databaseId } }`)
	apiID, opsID := int64(num(obj(obj(repos.Data)["api"])["databaseId"])), int64(num(obj(obj(repos.Data)["ops"])["databaseId"]))
	_, _, n, err := ids.ParseRepoNode(runID)
	if err != nil {
		t.Fatal(err)
	}
	main := shaOf(f, "main")
	for _, id := range []string{ids.NodeInRepo(ids.CheckRun, opsID, n), ids.NodeStatusCheckRollup(apiID, main), ids.NodeStatus(apiID, main)} {
		f.ask("alice", fmt.Sprintf(`{ node(id: %q) { id } }`, id)).
			wantError(t, "NOT_FOUND", `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", id))
	}
}

// TestCheckInstallationPermissions: an installation reads the rollup with
// checks or statuses read, and check runs and suites with checks read: the
// reader App has neither, acme-ci both.
func TestCheckInstallationPermissions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"status":"queued"`)
	q := fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit {
		statusCheckRollup { state contexts(first: 100) { checkRunCount nodes { ... on CheckRun { name } } } } } } } }`, head)
	f.ask("token:"+world.CIAppToken, q).want(t, `{"repository":{"object":{"statusCheckRollup":{"state":"FAILURE","contexts":{"checkRunCount":1,"nodes":[{},{},{"name":"build"}]}}}}}`)
	f.makeAPIPrivate() // a public one asks for none of these (TestAppsReadPublicRepositories)
	f.ask(world.AppBot, q).wantError(t, "FORBIDDEN", `["repository","object","statusCheckRollup"]`, "Resource not accessible by integration")
}

// TestCheckSuites (with card 141's suites): a commit's suites and their
// derived status and conclusion, branch and matching pull requests,
// filtered as REST's list is.
func TestCheckSuites(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"status":"queued"`)
	q := fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit {
		checkSuites(first: 10) { totalCount nodes { status conclusion branch { name } app { slug }
			matchingPullRequests(first: 10) { totalCount nodes { number } }
			closed: matchingPullRequests(first: 10, states: [CLOSED]) { totalCount }
			based: matchingPullRequests(first: 10, baseRefName: "main") { totalCount } } }
		named: checkSuites(first: 10, filterBy: {checkName: "build"}) { totalCount }
		unnamed: checkSuites(first: 10, filterBy: {checkName: "lint"}) { totalCount }
		other: checkSuites(first: 10, filterBy: {appId: 1}) { totalCount } } } } }`, head)
	r := f.ask("dana", q)
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	c := obj(obj(obj(r.Data)["repository"])["object"])
	suites := obj(c["checkSuites"])
	if suites["totalCount"] != float64(1) {
		t.Fatalf("suites %v", suites)
	}
	s := obj(arr(suites["nodes"])[0])
	if s["status"] != "QUEUED" || s["conclusion"] != nil || obj(s["app"])["slug"] != "acme-ci" {
		t.Errorf("queued suite %v", s)
	}
	if obj(s["branch"])["name"] != "rework-config" {
		t.Errorf("branch %v", s["branch"])
	}
	reply{Data: s["matchingPullRequests"]}.wantData(t, `{"totalCount":1,"nodes":[{"number":3}]}`)
	if obj(s["closed"])["totalCount"] != float64(0) || obj(s["based"])["totalCount"] != float64(1) {
		t.Errorf("filtered pull requests %v, %v", s["closed"], s["based"])
	}
	for key, want := range map[string]float64{"named": 1, "unnamed": 0, "other": 0} {
		if obj(c[key])["totalCount"] != want {
			t.Errorf("%s: %v, want %v", key, c[key], want)
		}
	}
	// Its runs complete it with the most severe conclusion.
	checkRunDone(f, buildRunID(f), "success")
	checkRun(f, "acme/api", head, "lint", `,"conclusion":"failure"`)
	r = f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { checkSuites(first: 10) { nodes { status conclusion } } } } } }`, head))
	r.want(t, `{"repository":{"object":{"checkSuites":{"nodes":[{"status":"COMPLETED","conclusion":"FAILURE"}]}}}}`)
	for _, arg := range []string{`labels: ["bug"]`, `orderBy: {field: CREATED_AT, direction: ASC}`} {
		r := f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { checkSuites(first: 1) { nodes { matchingPullRequests(first: 1, %s) { totalCount } } } } } } }`, head, arg))
		if !strings.Contains(r.Raw, "not implemented: CheckSuite.matchingPullRequests(") {
			t.Errorf("%s: %s", arg, r.Raw)
		}
	}
}
