package agreement

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

var checkSuiteCols = restColumns(
	"id", "node_id", "head_sha", "head_branch", "before", "after", "head_commit",
	"status", "conclusion", "url", "check_runs_url", "latest_check_runs_count",
	"app", "pull_requests", "repository", "created_at", "updated_at",
)

var checkSuiteAgreementCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "head_sha", rest: "head_sha", gql: "commit.oid"},
	{name: "head_branch", rest: "head_branch", gql: "branch.name"},
	{name: "tree_sha", rest: "head_commit.tree_id", gql: "commit.tree.oid"},
	{name: "message", rest: "head_commit.message", gql: "commit.message"},
	{name: "committed_at", rest: "head_commit.timestamp", gql: "commit.committedDate"},
	{name: "author", rest: "head_commit.author.name", gql: "commit.author.name"},
	{name: "committer", rest: "head_commit.committer.name", gql: "commit.committer.name"},
	{name: "status", rest: "status", gql: "status", restMap: upper},
	{name: "conclusion", rest: "conclusion", gql: "conclusion", restMap: upper},
	{name: "latest_check_runs_count", rest: "latest_check_runs_count", gql: "checkRuns(first: 1).totalCount"},
	{name: "app_id", rest: "app.id", gql: "app.databaseId"},
	{name: "app_node_id", rest: "app.node_id", gql: "app.id"},
	{name: "app_slug", rest: "app.slug", gql: "app.slug"},
	{name: "app_name", rest: "app.name", gql: "app.name"},
	{name: "app_description", rest: "app.description", gql: "app.description"},
	{name: "app_url", rest: "app.external_url", gql: "app.url"},
	{name: "app_created_at", rest: "app.created_at", gql: "app.createdAt"},
	{name: "app_updated_at", rest: "app.updated_at", gql: "app.updatedAt"},
	{name: "pull_requests", rest: "pull_requests.number", gql: "matchingPullRequests(first: 100).nodes.number"},
	{name: "pull_requests_count", rest: "pull_requests", restMap: countItems, gql: "matchingPullRequests(first: 100).totalCount"},
	{name: "repository_id", rest: "repository.id", gql: "repository.databaseId"},
	{name: "repository_name", rest: "repository.full_name", gql: "repository.nameWithOwner"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
}

func countItems(v any, present bool) (any, bool) { return float64(len(list(v))), present }

var checkSuiteOnlyREST = []reasoned{
	{"before", "push metadata has no served GraphQL counterpart"},
	{"after", "push metadata has no served GraphQL counterpart"},
	{"url", "REST API URL"},
	{"check_runs_url", "REST API URL; the run rows agree via CheckSuite.checkRuns"},
	{"rerequestable", "REST-only capability, not populated until its semantics are known"},
	{"runs_rerequestable", "REST-only capability, not populated until its semantics are known"},
}

func checkSuiteEntities() []entity {
	return []entity{
		{
			name: "check suites for ref", shard: shardChecks, ops: []string{"checks/list-suites-for-ref"},
			nodeType: "CheckSuite", columns: checkSuiteAgreementCols, restOnly: checkSuiteOnlyREST,
			gqlCovers: append([]string{"Commit.checkSuites"}, checkConnectionCovers("CheckSuite")...),
			subjects:  checkRefs, rest: restCheckSuitesForRef, restWant: checkRunWant, restRaw: true,
			variants: []variant{
				{name: "all"},
				{name: "named", rest: "check_name=build", gql: `filterBy: {checkName: "build"}`},
				{name: "other App", rest: "app_id=1", gql: "filterBy: {appId: 1}"},
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				c.t.Helper()
				return gqlCheckList(c, v, checkCommitQuery(s, ""), "checkSuites", vr.gql, checkSuiteAgreementCols)
			},
			differences: []difference{checkAppMissingRepo},
		},
		{
			name: "check suite", shard: shardChecks, ops: []string{"checks/get-suite"},
			nodeType: "CheckSuite", columns: checkSuiteAgreementCols, restOnly: checkSuiteOnlyREST,
			subjects: checkSuites, rest: restCheckSuite, restWant: checkRunWant, restRaw: true,
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				return gqlCheckDetail(c, v, s, ids.CheckSuite, "CheckSuite", checkSuiteAgreementCols)
			},
		},
	}
}

func checkSuitePath(subject string) string {
	base, id, _ := strings.Cut(subject, "#")
	repo, _, _ := strings.Cut(base, "@")
	return "/repos/" + repo + "/check-suites/" + id
}

func restCheckSuite(c *client, v world.Viewer, subject string, _ variant) result {
	c.t.Helper()
	p := checkSuitePath(subject)
	got := restOne(c, v, p, checkSuiteCols)
	if got.outcome == answered && !strings.HasSuffix(p, fmt.Sprintf("/%.0f", num(got.rows[0]["id"]))) {
		c.t.Errorf("%s as %s returned the wrong suite: %s", p, v.Login, trim(got.detail))
	}
	return got
}

// Check each full REST row against GET-by-ID, across pages; REST version
// agreement keeps these full rows even where GraphQL serves fewer fields.
func restCheckSuitesForRef(c *client, v world.Viewer, subject string, vr variant) result {
	c.t.Helper()
	repo, ref, _ := strings.Cut(subject, "@")
	p := "/repos/" + repo + "/commits/" + url.PathEscape(ref) + "/check-suites?" + vr.rest
	first, items := c.getPages(v, p, "check_suites")
	if out := restOutcome(c.t, first); out != answered {
		return result{outcome: out, detail: first.raw}
	}
	if total := obj(first.body)["total_count"]; total != float64(len(items)) {
		c.t.Errorf("%s as %s: total_count %v, read %d suites", p, v.Login, total, len(items))
	}
	out := result{outcome: answered, rows: []fact{}, detail: first.raw}
	seen := map[float64]bool{}
	for _, item := range items {
		o := obj(item)
		row := restFact(checkSuiteCols, o)
		id := num(row["id"])
		if id <= 0 || seen[id] {
			c.t.Fatalf("%s as %s: missing or duplicate suite ID %v", p, v.Login, row["id"])
		}
		seen[id] = true
		detail := restCheckSuite(c, v, fmt.Sprintf("%s#%.0f", repo, id), variant{})
		if d := diffResults(result{outcome: answered, rows: []fact{row}}, detail); d != "" {
			c.t.Errorf("%s as %s disagrees with suite %.0f: %s", p, v.Login, id, d)
		}
		out.rows = append(out.rows, row)
		out.keys = append(out.keys, keysOf(o)...)
	}
	return out
}
