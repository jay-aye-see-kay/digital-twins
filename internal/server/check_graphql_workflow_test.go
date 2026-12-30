package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReportsChecksOverGraphQL: a CI App reports a run through
// GraphQL's createCheckRun and updateCheckRun, as a GraphQL-first reporter
// does, and consumers read it as they would any App's run: REST's check
// runs for the ref and their annotations, the suite, and gh's rollup; a
// user asks for a re-run with rerequestCheckSuite. An offline contract from
// the pinned schema and GitHub's checks docs, not a recording: the user's
// refusal and the rerequest's reset are believed (docs/checks.md).
// https://docs.github.com/en/graphql/reference/mutations#createcheckrun
func TestConsumerReportsChecksOverGraphQL(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	ci := checkRunWriter(reader)
	_, branch := checkRunPRHead(reader)
	// A new head, so the rollup holds only this run, not the base world's
	// statuses on the old one.
	reader.object(reader.do(http.MethodPut, "/repos/"+world.RepoAPI+"/contents/graphql-checks.txt",
		fmt.Sprintf(`{"branch":%q,"message":"Advance the PR head","content":"Y2kK"}`, branch)), http.StatusCreated)
	head, _ := checkRunPRHead(reader)
	repo := graphqlRepoID(reader)
	var app struct{ ID int64 }
	readerDecode(t, reader.do(http.MethodGet, "/apps/"+world.CIApp, ""), http.StatusOK, &app)

	run := createGraphQLRun(reader, ci, repo, head)
	assertWorkflowRollup(reader, head, "queued over GraphQL", "PENDING", map[string]int{"QUEUED": 1}, nil)

	update := func(fields string) {
		t.Helper()
		var out struct {
			UpdateCheckRun struct{ CheckRun struct{ DatabaseID int64 } }
		}
		ci.graphql(fmt.Sprintf(`mutation { updateCheckRun(input: {repositoryId: %q, checkRunId: %q, %s}) { checkRun { databaseId } } }`,
			repo, run.ID, fields), &out)
		if out.UpdateCheckRun.CheckRun.DatabaseID != run.DatabaseID {
			t.Fatalf("updated %+v, want run %d", out, run.DatabaseID)
		}
	}
	annotation := `{path: "config.go", location: {startLine: %d, endLine: %d}, annotationLevel: %s, message: %q}`
	update(`status: IN_PROGRESS, output: {title: "build", summary: "", annotations: [` + fmt.Sprintf(annotation, 1, 1, "NOTICE", "Started") + `]}`)
	assertWorkflowRollup(reader, head, "running over GraphQL", "PENDING", map[string]int{"IN_PROGRESS": 1}, nil)
	update(`conclusion: SUCCESS, output: {title: "build", summary: "Finished", annotations: [` + fmt.Sprintf(annotation, 2, 2, "NOTICE", "success") + `]}`)
	assertWorkflowRollup(reader, head, "passed over GraphQL", "SUCCESS", map[string]int{"SUCCESS": 1}, nil,
		workflowRollupNode{Type: "CheckRun", DatabaseID: run.DatabaseID, Name: "build", Status: "COMPLETED", Conclusion: "SUCCESS"})

	suitePath := fmt.Sprintf("/repos/%s/check-suites/%d", world.RepoAPI, run.CheckSuite.DatabaseID)
	assertGraphQLRunOverREST(reader, head, app.ID, run.DatabaseID, run.CheckSuite.DatabaseID, suitePath)

	// A user with write asks for a re-run: the suite waits for CI again.
	var rerequested struct {
		RerequestCheckSuite struct{ CheckSuite struct{ Status string } }
	}
	reader.graphql(fmt.Sprintf(`mutation { rerequestCheckSuite(input: {repositoryId: %q, checkSuiteId: %q}) { checkSuite { status } } }`,
		repo, run.CheckSuite.ID), &rerequested)
	if rerequested.RerequestCheckSuite.CheckSuite.Status != "QUEUED" {
		t.Errorf("rerequested suite %+v", rerequested)
	}
	assertRESTSuite(reader, suitePath, "queued", "")
}

// assertGraphQLRunOverREST: a REST consumer finds the run reported over
// GraphQL as any App's run, by ref, name and App, with its annotations and
// its completed suite.
func assertGraphQLRunOverREST(reader lifecycleClient, head string, appID, runID, suiteID int64, suitePath string) {
	t := reader.t
	t.Helper()
	runs := readCheckRuns(reader, head, "build", appID)
	if len(runs) != 1 {
		t.Fatalf("REST runs for %s: %+v", head, runs)
	}
	got := runs[0]
	if got.ID != runID || got.HeadSHA != head || got.Status != "completed" || got.Conclusion != "success" ||
		got.App.Slug != world.CIApp || got.CheckSuite.ID != suiteID ||
		got.Output.Title != "build" || got.Output.Summary != "Finished" || got.Output.AnnotationsCount != 2 {
		t.Errorf("REST run %+v", got)
	}
	assertCheckRunAnnotations(reader, got)
	assertRESTSuite(reader, suitePath, "completed", "success")
}

// graphqlRun is what the workflow reads of a run createCheckRun made.
type graphqlRun struct {
	ID         string
	DatabaseID int64
	Status     string
	CheckSuite struct {
		ID         string
		DatabaseID int64
	}
}

// createGraphQLRun queues a run on head through createCheckRun as the CI
// App, after checking the reader's own attempt is refused.
func createGraphQLRun(reader, ci lifecycleClient, repo, head string) graphqlRun {
	reader.t.Helper()
	create := fmt.Sprintf(`mutation { createCheckRun(input: {repositoryId: %q, headSha: %q, name: "build", status: QUEUED}) {
		checkRun { id databaseId status checkSuite { id databaseId } } } }`, repo, head)
	if errs := graphqlErrors(reader, create); len(errs) != 1 || errs[0].Type != "FORBIDDEN" || errs[0].Message != "You must authenticate via a GitHub App." {
		reader.t.Errorf("a user's createCheckRun: %+v", errs)
	}
	var created struct{ CreateCheckRun struct{ CheckRun graphqlRun } }
	ci.graphql(create, &created)
	run := created.CreateCheckRun.CheckRun
	if run.DatabaseID <= 0 || run.Status != "QUEUED" || run.CheckSuite.DatabaseID <= 0 {
		reader.t.Fatalf("created run %+v", run)
	}
	return run
}

func assertRESTSuite(c lifecycleClient, path, status, conclusion string) {
	c.t.Helper()
	var suite struct{ Status, Conclusion string }
	readerDecode(c.t, c.do(http.MethodGet, path, ""), http.StatusOK, &suite)
	if suite.Status != status || suite.Conclusion != conclusion {
		c.t.Errorf("REST suite %s: %+v, want %s/%q", path, suite, status, conclusion)
	}
}

func graphqlRepoID(c lifecycleClient) string {
	c.t.Helper()
	var data struct{ Repository struct{ ID string } }
	c.graphql(`{ repository(owner: "acme", name: "api") { id } }`, &data)
	if data.Repository.ID == "" {
		c.t.Fatal("no repository ID")
	}
	return data.Repository.ID
}

type graphqlError struct{ Type, Message string }

// graphqlErrors runs a query expected to be refused and returns its errors.
func graphqlErrors(c lifecycleClient, query string) []graphqlError {
	c.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		c.t.Fatal(err)
	}
	var out struct{ Errors []graphqlError }
	readerDecode(c.t, c.do(http.MethodPost, "/graphql", string(body)), http.StatusOK, &out)
	return out.Errors
}

// TestCheckWritesAreTheSameEvent (card 143): each check write, sent over
// REST to one twin and as its GraphQL mutation to another from the same
// seed and clock, appends the same event: the same type, actor, payload and
// time. Between them they turn acme-ci's automatic suites off, push, create
// a suite, create a run with every field, update it twice, and rerequest the
// suite.
func TestCheckWritesAreTheSameEvent(t *testing.T) {
	t.Parallel()
	rest, restTwin := newLifecycleTwin(t)
	gql, gqlTwin := newLifecycleTwin(t)
	before := restTwin.Status().Seq
	if gqlTwin.Status().Seq != before {
		t.Fatal("the twins start apart")
	}
	as := func(c lifecycleClient, token string) lifecycleClient { c.token = token; return c }
	owner, ci := world.Token(world.Owner), world.CIAppToken
	var app struct{ ID int64 }
	readerDecode(t, rest.do(http.MethodGet, "/apps/"+world.CIApp, ""), http.StatusOK, &app)
	repo := graphqlRepoID(gql)
	mutate := func(token, query string) map[string]any {
		t.Helper()
		var out map[string]any
		as(gql, token).graphql(query, &out)
		return out
	}
	send := func(token, method, path, body string, status int) map[string]any {
		t.Helper()
		c := as(rest, token)
		return c.object(c.do(method, path, body), status)
	}

	send(owner, http.MethodPatch, "/repos/acme/api/check-suites/preferences", fmt.Sprintf(`{"auto_trigger_checks":[{"app_id":%d,"setting":false}]}`, app.ID), http.StatusOK)
	mutate(owner, fmt.Sprintf(`mutation { updateCheckSuitePreferences(input: {repositoryId: %q, autoTriggerPreferences: [{appId: %q, setting: false}]}) { clientMutationId } }`,
		repo, ids.Node(ids.App, app.ID)))

	const file = "same-event.txt"
	var head string
	for _, c := range []lifecycleClient{as(rest, owner), as(gql, owner)} {
		pushed := c.object(c.do(http.MethodPut, "/repos/acme/api/contents/"+file, `{"message":"Add a file to annotate","content":"b25lCnR3bwo="}`), http.StatusCreated)
		sha, _ := pushed["commit"].(map[string]any)["sha"].(string)
		if head != "" && sha != head {
			t.Fatalf("the pushes made %s and %s", head, sha)
		}
		head = sha
	}

	suite := send(ci, http.MethodPost, "/repos/acme/api/check-suites", fmt.Sprintf(`{"head_sha":%q}`, head), http.StatusCreated)
	gqlSuite := mutate(ci, fmt.Sprintf(`mutation { createCheckSuite(input: {repositoryId: %q, headSha: %q}) { checkSuite { id databaseId } } }`, repo, head))
	suiteNode := lookupString(t, gqlSuite, "createCheckSuite", "checkSuite", "id")

	sameRunWrites(t, send, mutate, repo, head, file)

	send(world.Token(world.Alice), http.MethodPost, fmt.Sprintf("/repos/acme/api/check-suites/%.0f/rerequest", suite["id"]), "", http.StatusCreated)
	mutate(world.Token(world.Alice), fmt.Sprintf(`mutation { rerequestCheckSuite(input: {repositoryId: %q, checkSuiteId: %q}) { clientMutationId } }`, repo, suiteNode))

	assertSameEvents(t, restTwin, gqlTwin, before, 7)
}

// sameRunWrites creates a run with every field and updates it twice, over
// REST (send) and over GraphQL (mutate).
func sameRunWrites(t *testing.T, send func(token, method, path, body string, status int) map[string]any,
	mutate func(token, query string) map[string]any, repo, head, file string) {
	t.Helper()
	ci := world.CIAppToken
	run := send(ci, http.MethodPost, "/repos/acme/api/check-runs", fmt.Sprintf(`{"name":"build","head_sha":%q,"status":"in_progress",
		"started_at":"2026-11-29T01:00:00Z","details_url":"https://ci.example.test/1","external_id":"e1",
		"output":{"title":"Build","summary":"Running","text":"Details",
			"annotations":[{"path":%q,"start_line":1,"end_line":1,"start_column":1,"end_column":2,"annotation_level":"warning","message":"Look","title":"Here","raw_details":"raw"}],
			"images":[{"alt":"graph","image_url":"https://ci.example.test/g.png","caption":"Graph"}]},
		"actions":[{"label":"Fix","description":"Fix it","identifier":"fix"}]}`, head, file), http.StatusCreated)
	gqlRun := mutate(ci, fmt.Sprintf(`mutation { createCheckRun(input: {repositoryId: %q, headSha: %q, name: "build", status: IN_PROGRESS,
		startedAt: "2026-11-29T01:00:00Z", detailsUrl: "https://ci.example.test/1", externalId: "e1",
		output: {title: "Build", summary: "Running", text: "Details",
			annotations: [{path: %q, location: {startLine: 1, endLine: 1, startColumn: 1, endColumn: 2}, annotationLevel: WARNING, message: "Look", title: "Here", rawDetails: "raw"}],
			images: [{alt: "graph", imageUrl: "https://ci.example.test/g.png", caption: "Graph"}]},
		actions: [{label: "Fix", description: "Fix it", identifier: "fix"}]}) { checkRun { id } } }`, repo, head, file))
	runPath := fmt.Sprintf("/repos/acme/api/check-runs/%.0f", run["id"])
	runNode := lookupString(t, gqlRun, "createCheckRun", "checkRun", "id")
	updateRun := func(body, input string) {
		t.Helper()
		send(ci, http.MethodPatch, runPath, body, http.StatusOK)
		mutate(ci, fmt.Sprintf(`mutation { updateCheckRun(input: {repositoryId: %q, checkRunId: %q, %s}) { clientMutationId } }`, repo, runNode, input))
	}
	updateRun(fmt.Sprintf(`{"output":{"title":"Build","summary":"More","annotations":[{"path":%q,"start_line":2,"end_line":2,"annotation_level":"notice","message":"Two"}]}}`, file),
		fmt.Sprintf(`output: {title: "Build", summary: "More", annotations: [{path: %q, location: {startLine: 2, endLine: 2}, annotationLevel: NOTICE, message: "Two"}]}`, file))
	updateRun(`{"name":"compile","conclusion":"failure","completed_at":"2026-11-29T02:00:00Z","details_url":"https://ci.example.test/2"}`,
		`name: "compile", conclusion: FAILURE, completedAt: "2026-11-29T02:00:00Z", detailsUrl: "https://ci.example.test/2"`)

}

// assertSameEvents fails unless both twins appended the same n events after
// seq.
func assertSameEvents(t *testing.T, a, b *twintest.Twin, seq int64, n int) {
	t.Helper()
	got, want := b.EventsAfter(seq), a.EventsAfter(seq)
	if len(want) != n || len(got) != len(want) {
		t.Fatalf("REST appended %d events, GraphQL %d; want %d each", len(want), len(got), n)
	}
	for i := range want {
		if d := eventDiff(want[i], got[i]); d != "" {
			t.Errorf("event %d: %s", i+1, d)
		}
	}
}

func eventDiff(rest, gql eventlog.Event) string {
	rp, err := json.Marshal(rest.Payload)
	if err != nil {
		return err.Error()
	}
	gp, err := json.Marshal(gql.Payload)
	if err != nil {
		return err.Error()
	}
	if rest.Type() != gql.Type() || rest.Actor != gql.Actor || !rest.At.Equal(gql.At) || rest.Seq != gql.Seq ||
		!reflect.DeepEqual(rest.Payload, gql.Payload) {
		return fmt.Sprintf("REST %s by %s at %s: %s\nGraphQL %s by %s at %s: %s", rest.Type(), rest.Actor, rest.At, rp, gql.Type(), gql.Actor, gql.At, gp)
	}
	return ""
}

func lookupString(t *testing.T, v map[string]any, path ...string) string {
	t.Helper()
	var cur any = v
	for _, k := range path {
		m, _ := cur.(map[string]any)
		cur = m[k]
	}
	s, _ := cur.(string)
	if s == "" {
		t.Fatalf("no %v in %v", path, v)
	}
	return s
}
