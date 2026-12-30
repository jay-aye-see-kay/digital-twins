package graphql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 143: the check mutations over GraphQL, on the events REST's check
// writes append (cards 140 and 141). Every answer is believed: no capture
// sends them (card 147).

const ciTok = "token:" + world.CIAppToken

// addGraphQLCheckApp registers and installs an App on acme with checks at
// permission, and issues it the token "token:<slug>-token".
func addGraphQLCheckApp(f *fixture, slug, permission string) string {
	f.t.Helper()
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://checks.example.test/", Permissions: map[string]string{"checks": permission, "contents": "read", "metadata": "read"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": permission, "contents": "read", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: slug + "-token", Login: slug + "[bot]"}))
	return "token:" + slug + "-token"
}

// repoNodeID is acme/<name>'s node ID.
func repoNodeID(f *fixture, name string) string {
	f.t.Helper()
	r := f.ask(world.Owner, fmt.Sprintf(`{ repository(owner: "acme", name: %q) { id } }`, name))
	return str(lookup(r.Data, "repository", "id"))
}

// mutate runs a mutation and returns its payload, failing on any error.
func mutate(f *fixture, viewer, field, input, selection string) map[string]any {
	f.t.Helper()
	r := f.ask(viewer, fmt.Sprintf(`mutation { %s(input: {%s}) { %s } }`, field, input, selection))
	if len(r.Errors) != 0 {
		f.t.Fatalf("%s: %s", field, r.Raw)
	}
	return obj(obj(r.Data)[field])
}

// wantRefused asserts a mutation's one error, of the type, at its path,
// whose message starts with message, with nothing appended.
func wantRefused(t *testing.T, f *fixture, viewer, field, input, typ, message string) {
	t.Helper()
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(viewer, fmt.Sprintf(`mutation { %s(input: {%s}) { clientMutationId } }`, field, input))
	})
	if len(r.Errors) != 1 {
		t.Errorf("%s(%s): want one %s error, got %s", field, input, typ, r.Raw)
		return
	}
	e := r.Errors[0]
	if str(e["type"]) != typ || !strings.HasPrefix(str(e["message"]), message) || jsonString(t, e["path"]) != `["`+field+`"]` {
		t.Errorf("%s(%s): got %s, want %s %q", field, input, r.Raw, typ, message)
	}
}

// TestCreateCheckRunGraphQL: acme-ci reports a completed run with every
// input field, appending the event REST's checks/create would, and reads it
// back in the payload.
func TestCreateCheckRunGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo, head := repoNodeID(f, "api"), shaOf(f, "head")
	input := fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "build", clientMutationId: "c1",
		status: COMPLETED, conclusion: ACTION_REQUIRED, startedAt: "2026-01-01T09:00:00+10:00", completedAt: "2026-01-01T00:05:00Z",
		detailsUrl: "https://ci.example.test/1", externalId: "ext-1",
		output: {title: "Build", summary: "Needs a look", text: "Details",
			annotations: [{path: "config.go", location: {startLine: 1, endLine: 1, startColumn: 2, endColumn: 4}, annotationLevel: WARNING, message: "Look", title: "Here", rawDetails: "raw"}],
			images: [{alt: "graph", imageUrl: "https://ci.example.test/g.png", caption: "Graph"}]},
		actions: [{label: "Fix", description: "Fix it", identifier: "fix"}]`, repo, head)
	var payload map[string]any
	at := func(s string) *time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return &v
	}
	sp := func(s string) *string { return &s }
	twintest.WantAppended(t, f.tw, func() {
		payload = mutate(f, ciTok, "createCheckRun", input, `clientMutationId checkRun { name status conclusion startedAt completedAt detailsUrl externalId title summary text
			annotations(first: 5) { nodes { path message title rawDetails annotationLevel location { start { line column } end { line column } } } }
			checkSuite { status conclusion app { slug } } }`)
	}, twintest.Want{Actor: world.CIAppBot, Payload: prdomain.CheckRunCreated{
		Repo: "acme/api", HeadSHA: head, Name: "build", Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionActionRequired,
		StartedAt: at("2025-12-31T23:00:00Z"), CompletedAt: at("2026-01-01T00:05:00Z"),
		DetailsURL: sp("https://ci.example.test/1"), ExternalID: sp("ext-1"),
		Output: &prdomain.CheckOutput{Title: sp("Build"), Summary: sp("Needs a look"), Text: sp("Details"),
			Annotations: []prdomain.CheckAnnotation{{Path: "config.go", StartLine: 1, EndLine: 1, StartColumn: new(2), EndColumn: new(4),
				Level: prdomain.AnnotationWarning, Message: "Look", Title: sp("Here"), RawDetails: sp("raw")}},
			Images: []prdomain.CheckImage{{Alt: "graph", ImageURL: "https://ci.example.test/g.png", Caption: sp("Graph")}}},
		Actions: []prdomain.CheckAction{{Label: "Fix", Description: "Fix it", Identifier: "fix"}},
	}})
	reply{Data: payload}.wantData(t, `{"clientMutationId":"c1","checkRun":{"name":"build","status":"COMPLETED","conclusion":"ACTION_REQUIRED",
		"startedAt":"2025-12-31T23:00:00Z","completedAt":"2026-01-01T00:05:00Z","detailsUrl":"https://ci.example.test/1","externalId":"ext-1",
		"title":"Build","summary":"Needs a look","text":"Details",
		"annotations":{"nodes":[{"path":"config.go","message":"Look","title":"Here","rawDetails":"raw","annotationLevel":"WARNING",
			"location":{"start":{"line":1,"column":2},"end":{"line":1,"column":4}}}]},
		"checkSuite":{"status":"COMPLETED","conclusion":"ACTION_REQUIRED","app":{"slug":"acme-ci"}}}}`)
}

// TestUpdateCheckRunGraphQL: the App that made a run starts and completes
// it, appending annotations, renaming it, and keeping what it doesn't send.
func TestUpdateCheckRunGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo, head := repoNodeID(f, "api"), shaOf(f, "head")
	created := mutate(f, ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "build", externalId: "e"`, repo, head),
		`checkRun { id databaseId status }`)
	run := obj(created["checkRun"])
	if run["status"] != "QUEUED" {
		t.Fatalf("created %v", run)
	}
	annotation := `annotations: [{path: "config.go", location: {startLine: %d, endLine: %d}, annotationLevel: NOTICE, message: %q}]`
	update := func(rest string) map[string]any {
		t.Helper()
		return obj(mutate(f, ciTok, "updateCheckRun", fmt.Sprintf(`repositoryId: %q, checkRunId: %q, clientMutationId: "u", %s`, repo, run["id"], rest),
			`clientMutationId checkRun { databaseId name status conclusion externalId title summary annotations(first: 5) { totalCount nodes { message } } }`)["checkRun"])
	}
	started := update(`status: IN_PROGRESS, output: {title: "Build", summary: "", ` + fmt.Sprintf(annotation, 1, 1, "Started") + `}`)
	reply{Data: started}.wantData(t, fmt.Sprintf(`{"databaseId":%v,"name":"build","status":"IN_PROGRESS","conclusion":null,"externalId":"e","title":"Build","summary":"",
		"annotations":{"totalCount":1,"nodes":[{"message":"Started"}]}}`, run["databaseId"]))
	done := update(`name: "compile", conclusion: SUCCESS, output: {title: "Built", summary: "Done", ` + fmt.Sprintf(annotation, 2, 3, "Finished") + `}`)
	reply{Data: done}.wantData(t, fmt.Sprintf(`{"databaseId":%v,"name":"compile","status":"COMPLETED","conclusion":"SUCCESS","externalId":"e","title":"Built","summary":"Done",
		"annotations":{"totalCount":2,"nodes":[{"message":"Started"},{"message":"Finished"}]}}`, run["databaseId"]))
}

// TestCheckRunMutationRefusals: who may not, what isn't there, and the
// inputs the domain refuses, each with nothing appended.
func TestCheckRunMutationRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	other := addGraphQLCheckApp(f, "gql-other-checks", "write")
	reader := addGraphQLCheckApp(f, "gql-read-checks", "read")
	repo, ops, head := repoNodeID(f, "api"), repoNodeID(f, "ops"), shaOf(f, "head")
	run := obj(mutate(f, ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "build"`, repo, head), `checkRun { id }`)["checkRun"])
	create := func(rest string) string {
		return fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "x"%s`, repo, head, rest)
	}
	update := func(rest string) string {
		return fmt.Sprintf(`repositoryId: %q, checkRunId: %q%s`, repo, run["id"], rest)
	}
	annotation := `{path: %q, location: {startLine: 1, endLine: 1}, annotationLevel: FAILURE, message: "m"}`
	many := strings.TrimSuffix(strings.Repeat(fmt.Sprintf(annotation, "config.go")+",", prdomain.MaxAnnotationsPerRequest+1), ",")
	zeros := strings.Repeat("0", 40)
	const refusedInput = "not implemented: Mutation.createCheckRun: GitHub's answer to an input the domain refuses"
	for _, c := range []struct{ viewer, field, input, typ, message string }{
		{world.Alice, "createCheckRun", create(""), "FORBIDDEN", "You must authenticate via a GitHub App."},
		{world.AppBot, "createCheckRun", create(""), "FORBIDDEN", "Resource not accessible by integration"},
		{reader, "createCheckRun", create(""), "FORBIDDEN", "Resource not accessible by integration"},
		{ciTok, "createCheckRun", `repositoryId: "R_nope", headSha: "` + head + `", name: "x"`, "NOT_FOUND", "Could not resolve to a node with the global id of 'R_nope'"},
		{ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "x"`, repo, zeros), "UNPROCESSABLE", "No commit found for SHA: " + zeros},
		{ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "x"`, repo, head[:7]), "UNPROCESSABLE", "No commit found for SHA: " + head[:7]},
		{ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "x"`, ops, head), "UNPROCESSABLE", "No commit found for SHA: " + head},
		{ciTok, "createCheckRun", create(`, status: WAITING`), "NOT_IMPLEMENTED", `not implemented: Mutation.createCheckRun: status "waiting" is GitHub Actions' own`},
		{ciTok, "createCheckRun", create(`, conclusion: STALE`), "UNPROCESSABLE", "Only GitHub can set a check run's conclusion to stale."},
		{ciTok, "createCheckRun", create(`, conclusion: STARTUP_FAILURE`), "NOT_IMPLEMENTED", refusedInput},
		{ciTok, "createCheckRun", create(`, status: COMPLETED`), "UNPROCESSABLE", "A conclusion is required for a completed check run."},
		{ciTok, "createCheckRun", create(`, startedAt: "yesterday"`), "NOT_IMPLEMENTED", "not implemented: Mutation.createCheckRun(input: {startedAt}) not in ISO 8601"},
		{ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: ""`, repo, head), "NOT_IMPLEMENTED", refusedInput},
		{ciTok, "createCheckRun", create(`, output: {title: "t", summary: "s", annotations: [` + many + `]}`), "UNPROCESSABLE", "At most 50 annotations are allowed per request."},
		{ciTok, "createCheckRun", create(`, output: {title: "t", summary: "s", annotations: [` + fmt.Sprintf(annotation, "no/such/file.go") + `]}`), "NOT_IMPLEMENTED", "not implemented: Mutation.createCheckRun with an annotation whose path isn't a file"},
		{world.Alice, "updateCheckRun", update(`, status: IN_PROGRESS`), "FORBIDDEN", "You must authenticate via a GitHub App."},
		{reader, "updateCheckRun", update(`, status: IN_PROGRESS`), "FORBIDDEN", "Resource not accessible by integration"},
		{other, "updateCheckRun", update(`, status: IN_PROGRESS`), "NOT_FOUND", fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", run["id"])},
		{ciTok, "updateCheckRun", fmt.Sprintf(`repositoryId: %q, checkRunId: %q`, ops, run["id"]), "NOT_FOUND", "Could not resolve to a node with the global id of"},
		{ciTok, "updateCheckRun", update(`, status: COMPLETED`), "UNPROCESSABLE", "A conclusion is required for a completed check run."},
		{ciTok, "updateCheckRun", update(`, actions: []`), "NOT_IMPLEMENTED", "not implemented: Mutation.updateCheckRun clearing a check run's actions"},
	} {
		wantRefused(t, f, c.viewer, c.field, c.input, c.typ, c.message)
	}
	missing := ids.NodeInRepo(ids.CheckRun, repoDatabaseID(f, "api"), 999999)
	wantRefused(t, f, ciTok, "updateCheckRun", fmt.Sprintf(`repositoryId: %q, checkRunId: %q`, repo, missing), "NOT_FOUND",
		fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", missing))
}

// repoDatabaseID is acme/<name>'s database ID.
func repoDatabaseID(f *fixture, name string) int64 {
	f.t.Helper()
	r := f.ask(world.Owner, fmt.Sprintf(`{ repository(owner: "acme", name: %q) { databaseId } }`, name))
	return int64(num(lookup(r.Data, "repository", "databaseId")))
}

// TestCheckSuiteMutationsGraphQL: acme-ci creates its suite on main's head
// (a second create answers the same suite, appending nothing), a run
// completes it, and a user with write rerequests it; the refusals.
func TestCheckSuiteMutationsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	other := addGraphQLCheckApp(f, "gql-other-checks", "write")
	repo, main := repoNodeID(f, "api"), shaOf(f, "main")
	const sel = `clientMutationId checkSuite { id status conclusion app { slug } commit { oid } }`
	suite := obj(mutate(f, ciTok, "createCheckSuite", fmt.Sprintf(`repositoryId: %q, headSha: %q, clientMutationId: "s"`, repo, main), sel)["checkSuite"])
	reply{Data: suite}.wantData(t, fmt.Sprintf(`{"id":%q,"status":"QUEUED","conclusion":null,"app":{"slug":"acme-ci"},"commit":{"oid":%q}}`, suite["id"], main))
	twintest.WantNothingAppended(t, f.tw, func() {
		again := obj(mutate(f, ciTok, "createCheckSuite", fmt.Sprintf(`repositoryId: %q, headSha: %q`, repo, main), sel)["checkSuite"])
		if again["id"] != suite["id"] {
			t.Errorf("second create: %v, want suite %v", again, suite["id"])
		}
	})
	suiteInput := fmt.Sprintf(`repositoryId: %q, checkSuiteId: %q`, repo, suite["id"])
	// A queued suite can't be rerequested (the twin's limit, not GitHub's).
	wantRefused(t, f, world.Alice, "rerequestCheckSuite", suiteInput, "NOT_IMPLEMENTED", "not implemented: Mutation.rerequestCheckSuite: rerequesting suite")
	mutate(f, ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "build", conclusion: FAILURE`, repo, main), `checkRun { id }`)

	zeros := strings.Repeat("0", 40)
	for _, c := range []struct{ viewer, field, input, typ, message string }{
		{world.Alice, "createCheckSuite", fmt.Sprintf(`repositoryId: %q, headSha: %q`, repo, main), "FORBIDDEN", "You must authenticate via a GitHub App."},
		{world.AppBot, "createCheckSuite", fmt.Sprintf(`repositoryId: %q, headSha: %q`, repo, main), "FORBIDDEN", "Resource not accessible by integration"},
		{ciTok, "createCheckSuite", fmt.Sprintf(`repositoryId: %q, headSha: %q`, repo, zeros), "UNPROCESSABLE", "No commit found for SHA: " + zeros},
		{ciTok, "createCheckSuite", fmt.Sprintf(`repositoryId: %q, headSha: "main"`, repo), "NOT_IMPLEMENTED", "not implemented: Mutation.createCheckSuite without its head's full SHA"},
		{world.Dana, "rerequestCheckSuite", suiteInput, "FORBIDDEN", "dana does not have the correct permissions to execute `RerequestCheckSuite`"},
		{other, "rerequestCheckSuite", suiteInput, "FORBIDDEN", "Resource not accessible by integration"},
		{world.AppBot, "rerequestCheckSuite", suiteInput, "FORBIDDEN", "Resource not accessible by integration"},
		{world.Owner, "rerequestCheckSuite", fmt.Sprintf(`repositoryId: %q, checkSuiteId: %q`, repoNodeID(f, "ops"), suite["id"]), "NOT_FOUND", "Could not resolve to a node with the global id of"},
		{world.Alice, "rerequestCheckSuite", fmt.Sprintf(`repositoryId: %q, checkSuiteId: "CS_nope"`, repo), "NOT_FOUND", "Could not resolve to a node with the global id of 'CS_nope'"},
	} {
		wantRefused(t, f, c.viewer, c.field, c.input, c.typ, c.message)
	}

	complete := `{ node(id: "%s") { ... on CheckSuite { status conclusion } } }`
	f.ask(world.Alice, fmt.Sprintf(complete, suite["id"])).want(t, `{"node":{"status":"COMPLETED","conclusion":"FAILURE"}}`)
	var rerequested map[string]any
	twintest.WantAppended(t, f.tw, func() {
		rerequested = mutate(f, world.Alice, "rerequestCheckSuite", suiteInput+`, clientMutationId: "r"`, `clientMutationId checkSuite { id status conclusion }`)
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.CheckSuiteRerequested{Repo: "acme/api", Suite: suiteDatabaseID(t, str(suite["id"]))}})
	reply{Data: rerequested}.wantData(t, fmt.Sprintf(`{"clientMutationId":"r","checkSuite":{"id":%q,"status":"QUEUED","conclusion":null}}`, suite["id"]))
	// The suite's App may rerequest it too, once a run has changed it.
	mutate(f, ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "build", conclusion: SUCCESS`, repo, main), `checkRun { id }`)
	got := obj(mutate(f, ciTok, "rerequestCheckSuite", suiteInput, `checkSuite { status }`)["checkSuite"])
	if got["status"] != "QUEUED" {
		t.Errorf("App's rerequest: %v", got)
	}
}

func suiteDatabaseID(t *testing.T, id string) int64 {
	t.Helper()
	_, _, n, err := ids.ParseRepoNode(id)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestUpdateCheckSuitePreferencesGraphQL: the owner turns acme-ci's
// automatic suites off, so the next push makes none, then on again; who
// may not, and an App ID that names no App.
func TestUpdateCheckSuitePreferencesGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo := repoNodeID(f, "api")
	app, err := f.tw.Reader().AppBySlug(t.Context(), world.CIApp)
	if err != nil {
		t.Fatal(err)
	}
	appNode := ids.Node(ids.App, app.ID)
	prefs := func(setting bool) string {
		return fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: [{appId: %q, setting: %t}]`, repo, appNode, setting)
	}
	push := func(file string) int {
		t.Helper()
		f.append(eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Add " + file, Files: []prdomain.File{{Path: file, Content: "x"}}}}}))
		r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { ... on Commit { checkSuites(first: 5) { totalCount } } } } } }`)
		return int(num(lookup(r.Data, "repository", "ref", "target", "checkSuites", "totalCount")))
	}
	for _, c := range []struct{ viewer, input, typ, message string }{
		{world.Alice, prefs(false), "FORBIDDEN", "alice does not have the correct permissions to execute `UpdateCheckSuitePreferences`"},
		{ciTok, prefs(false), "FORBIDDEN", "Resource not accessible by integration"},
		{world.Owner, fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: [{appId: "A_nope", setting: false}]`, repo), "NOT_FOUND", "Could not resolve to a node with the global id of 'A_nope'"},
		{world.Owner, fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: [{appId: %q, setting: false}]`, repo, ids.Node(ids.App, 999999)), "NOT_FOUND", "Could not resolve to a node with the global id of"},
		{world.Owner, fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: [{appId: %q, setting: false}, {appId: %q, setting: true}]`, repo, appNode, appNode), "NOT_IMPLEMENTED", "not implemented: Mutation.updateCheckSuitePreferences: App"},
	} {
		wantRefused(t, f, c.viewer, "updateCheckSuitePreferences", c.input, c.typ, c.message)
	}
	var out map[string]any
	twintest.WantAppended(t, f.tw, func() {
		out = mutate(f, world.Owner, "updateCheckSuitePreferences", prefs(false)+`, clientMutationId: "p"`, `clientMutationId repository { nameWithOwner }`)
	}, twintest.Want{Actor: world.Owner, Payload: prdomain.CheckSuitePreferencesSet{Repo: "acme/api", AutoTriggerChecks: []prdomain.AutoTrigger{{AppID: app.ID, Setting: false}}}})
	reply{Data: out}.wantData(t, `{"clientMutationId":"p","repository":{"nameWithOwner":"acme/api"}}`)
	if n := push("off.txt"); n != 0 {
		t.Errorf("a push with acme-ci's suites off made %d suites", n)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		mutate(f, world.Owner, "updateCheckSuitePreferences", fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: []`, repo), `repository { nameWithOwner }`)
	})
	mutate(f, world.Owner, "updateCheckSuitePreferences", prefs(true), `repository { nameWithOwner }`)
	if n := push("on.txt"); n != 1 {
		t.Errorf("a push with acme-ci's suites on made %d suites, want 1", n)
	}
}
