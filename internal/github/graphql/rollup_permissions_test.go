package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

const (
	bothCheckReads     = "token:both"
	checksOnly         = "token:checks-only"
	statusesOnly       = "token:statuses-only"
	neitherCheckRead   = "token:neither"
	integrationError   = "Resource not accessible by integration"
	partialRollupError = " with only one of checks:read and statuses:read"
)

// rollupPermissionsFixture varies just the token grant, keeping the App,
// repository reach and the other permissions fixed.
func rollupPermissionsFixture(t *testing.T) *fixture {
	t.Helper()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "rollup-reader", Name: "Rollup Reader", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "rollup-reader", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": "read", "contents": "read", "metadata": "read", "pull_requests": "read", "statuses": "read"}}))
	f.makeAPIPrivate() // a public one asks for none of these (TestAppsReadPublicRepositories)
	in := f.installationOn("rollup-reader")
	for _, tc := range []struct {
		token       string
		permissions map[string]string
	}{
		{"both", map[string]string{"checks": "read", "contents": "read", "pull_requests": "read", "statuses": "read"}},
		{"checks-only", map[string]string{"checks": "read", "contents": "read", "pull_requests": "read"}},
		{"statuses-only", map[string]string{"contents": "read", "pull_requests": "read", "statuses": "read"}},
		{"neither", map[string]string{"contents": "read", "pull_requests": "read"}},
	} {
		f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: tc.token, Login: "rollup-reader[bot]", Installation: in, Repositories: []string{"api"}, Permissions: tc.permissions}))
	}
	return f
}

// Partial rollups are an explicit refusal, not a claim about GitHub's
// behaviour. The refusal precedes even an emptiness or aggregate-only read.
func TestInstallationRollupPermissions(t *testing.T) {
	t.Parallel()
	f := rollupPermissionsFixture(t)
	head, main := shaOf(f, "head"), shaOf(f, "main")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"success"`)
	const selection = `statusCheckRollup { state contexts(first: 10) { totalCount checkRunCount statusContextCount
		edges { cursor } nodes { ... on StatusContext { context } ... on CheckRun { name } } } }`
	for _, tc := range []struct{ query, coord, path, data string }{
		{`{ ` + rollupOf3 + selection + ` } } }`, "PullRequest.statusCheckRollup", `["repository","pullRequest","statusCheckRollup"]`,
			`{"repository":{"pullRequest":{"statusCheckRollup":null}}}`},
		{commitPermissionQuery(head, selection), "Commit.statusCheckRollup", `["repository","object","statusCheckRollup"]`,
			`{"repository":{"object":{"statusCheckRollup":null}}}`},
		{commitPermissionQuery(main, selection), "Commit.statusCheckRollup", `["repository","object","statusCheckRollup"]`,
			`{"repository":{"object":{"statusCheckRollup":null}}}`},
	} {
		for _, viewer := range []string{checksOnly, statusesOnly} {
			r := f.ask(viewer, tc.query)
			r.wantError(t, "NOT_IMPLEMENTED", tc.path, "not implemented: "+tc.coord+partialRollupError)
			r.wantData(t, tc.data)
		}
		f.ask(neitherCheckRead, tc.query).wantError(t, "FORBIDDEN", tc.path, integrationError)
	}
	query := `{ ` + rollupOf3 + `statusCheckRollup { contexts(first: 10) { totalCount nodes {
		... on StatusContext { context } ... on CheckRun { name } } } } } } }`
	f.ask(bothCheckReads, query).want(t, `{"repository":{"pullRequest":{"statusCheckRollup":{"contexts":{"totalCount":3,
		"nodes":[{"context":"ci/build"},{"context":"ci/lint"},{"name":"build"}]}}}}}`)

	// A run alone must not change what a statuses-only token sees, even
	// when its fragment only asks for StatusContext nodes.
	checkRun(f, "acme/api", main, "build", `,"conclusion":"success"`)
	r := f.ask(statusesOnly, commitPermissionQuery(main, `statusCheckRollup { contexts(first: 10) { nodes { ... on StatusContext { context } } } }`))
	r.wantError(t, "NOT_IMPLEMENTED", `["repository","object","statusCheckRollup"]`, "not implemented: Commit.statusCheckRollup"+partialRollupError)
	r.wantData(t, `{"repository":{"object":{"statusCheckRollup":null}}}`)
}

func TestInstallationCombinedContextsPermissions(t *testing.T) {
	t.Parallel()
	f := rollupPermissionsFixture(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"success"`)
	query := commitPermissionQuery(head, `status { combinedContexts(first: 10) { totalCount checkRunCount } }`)
	r := f.ask(statusesOnly, query)
	r.wantError(t, "NOT_IMPLEMENTED", `["repository","object","status","combinedContexts"]`,
		"not implemented: Status.combinedContexts"+partialRollupError)
	// combinedContexts is non-null, so its refusal nulls its Status parent.
	r.wantData(t, `{"repository":{"object":{"status":null}}}`)
	for _, viewer := range []string{checksOnly, neitherCheckRead} {
		f.ask(viewer, query).wantError(t, "FORBIDDEN", `["repository","object","status"]`, integrationError)
	}
	f.ask(bothCheckReads, query).want(t, `{"repository":{"object":{"status":{"combinedContexts":{"totalCount":3,"checkRunCount":1}}}}}`)
	f.ask(statusesOnly, commitPermissionQuery(head, `status { contexts { context } }`)).
		want(t, `{"repository":{"object":{"status":{"contexts":[{"context":"ci/build"},{"context":"ci/lint"}]}}}}`)
	f.ask(checksOnly, commitPermissionQuery(head, `checkSuites(first: 1) { nodes { checkRuns(first: 1) { nodes { name } } } }`)).
		want(t, `{"repository":{"object":{"checkSuites":{"nodes":[{"checkRuns":{"nodes":[{"name":"build"}]}}]}}}}`)
}

func commitPermissionQuery(sha, projection string) string {
	return fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit { %s } } } }`, sha, projection)
}

func TestInstallationCheckNodePermissions(t *testing.T) {
	t.Parallel()
	f := rollupPermissionsFixture(t)
	repo := f.ask(bothCheckReads, `{ repository(owner: "acme", name: "api") { databaseId } }`)
	repoID := int64(num(lookup(repo.Data, "repository", "databaseId")))
	head, main := shaOf(f, "head"), shaOf(f, "main")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"failure"`)
	postStatus(f, head, "ci/deploy", "error") // competing error and failure
	for _, sha := range []string{head, main} {
		status := fmt.Sprintf(`{ node(id: %q) { ... on Status { state } } }`, ids.NodeStatus(repoID, sha))
		for _, viewer := range []string{neitherCheckRead, checksOnly} {
			f.ask(viewer, status).wantError(t, "FORBIDDEN", `["node"]`, integrationError)
		}
		rollup := fmt.Sprintf(`{ node(id: %q) { ... on StatusCheckRollup { state } } }`, ids.NodeStatusCheckRollup(repoID, sha))
		f.ask(neitherCheckRead, rollup).wantError(t, "FORBIDDEN", `["node"]`, integrationError)
		for _, viewer := range []string{checksOnly, statusesOnly} {
			f.ask(viewer, rollup).wantError(t, "NOT_IMPLEMENTED", `["node"]`, "not implemented: StatusCheckRollup"+partialRollupError)
		}
	}
	for _, id := range []string{ids.NodeStatus(repoID, main), ids.NodeStatusCheckRollup(repoID, main)} {
		f.ask(bothCheckReads, fmt.Sprintf(`{ node(id: %q) { id } }`, id)).
			wantError(t, "NOT_FOUND", `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", id))
	}
	f.ask(bothCheckReads, fmt.Sprintf(`{ node(id: %q) { ... on StatusCheckRollup { contexts { totalCount } } } }`, ids.NodeStatusCheckRollup(repoID, head))).
		want(t, `{"node":{"contexts":{"totalCount":4}}}`)
	f.ask(statusesOnly, fmt.Sprintf(`{ node(id: %q) { ... on Status { state } } }`, ids.NodeStatus(repoID, head))).
		want(t, `{"node":{"state":"FAILURE"}}`)
}

// A forbidden check node should not deny the entire top-level nodes list,
// including entries the token was allowed to read.
func TestInstallationCheckNodesPreservePermittedEntries(t *testing.T) {
	t.Parallel()
	f := rollupPermissionsFixture(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"success"`)
	q := commitPermissionQuery(head, `status { id } checkSuites(first: 1) { nodes { checkRuns(first: 1) { nodes { id } } } }`)
	data := lookup(f.ask(bothCheckReads, q).Data, "repository", "object")
	status, run := str(lookup(data, "status", "id")), str(lookup(data, "checkSuites", "nodes", 0, "checkRuns", "nodes", 0, "id"))
	for _, tc := range []struct{ viewer, denied, allowed string }{
		{statusesOnly, run, status},
		{checksOnly, status, run},
	} {
		r := f.ask(tc.viewer, fmt.Sprintf(`{ selected: nodes(ids: [%q, %q]) { id } }`, tc.denied, tc.allowed))
		r.wantError(t, "FORBIDDEN", `["selected",0]`, integrationError)
		r.wantData(t, fmt.Sprintf(`{"selected":[null,{"id":%q}]}`, tc.allowed))
	}
}
