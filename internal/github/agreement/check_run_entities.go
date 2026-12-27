package agreement

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Keep the full REST fields, including nested objects and nulls, intact
// for version agreement and list/detail agreement.
func restColumns(keys ...string) []column {
	cols := make([]column, 0, len(keys))
	for _, k := range keys {
		cols = append(cols, column{name: k, rest: k})
	}
	return cols
}

var checkRunCols = restColumns(
	"id", "node_id", "head_sha", "name", "url", "html_url", "details_url",
	"status", "conclusion", "started_at", "completed_at", "external_id",
	"check_suite", "output", "app", "pull_requests",
)

var checkAnnotationCols = restColumns(
	"path", "blob_href", "start_line", "end_line", "start_column", "end_column",
	"annotation_level", "title", "message", "raw_details",
)

var checkRunAgreementCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "head_sha", rest: "head_sha", gql: "checkSuite.commit.oid"},
	{name: "name", rest: "name", gql: "name"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "permalink", rest: "html_url", gql: "permalink"},
	{name: "resource_path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	{name: "details_url", rest: "details_url", gql: "detailsUrl"},
	{name: "status", rest: "status", gql: "status", restMap: upper},
	{name: "conclusion", rest: "conclusion", gql: "conclusion", restMap: upper},
	{name: "started_at", rest: "started_at", gql: "startedAt"},
	{name: "completed_at", rest: "completed_at", gql: "completedAt"},
	{name: "external_id", rest: "external_id", gql: "externalId"},
	{name: "suite_id", rest: "check_suite.id", gql: "checkSuite.databaseId"},
	{name: "app_id", rest: "app.id", gql: "checkSuite.app.databaseId"},
	{name: "title", rest: "output.title", gql: "title"},
	{name: "summary", rest: "output.summary", gql: "summary"},
	{name: "text", rest: "output.text", gql: "text"},
}

var checkRunOnlyREST = []reasoned{
	{"url", "REST API URL; GraphQL's URL is the run's web page"},
	{"pull_requests", "GraphQL associates the matching pull requests with the suite, not the run"},
}

var checkAnnotationAgreementCols = []column{
	{name: "path", rest: "path", gql: "path"},
	{name: "start_line", rest: "start_line", gql: "location.start.line"},
	{name: "end_line", rest: "end_line", gql: "location.end.line"},
	{name: "start_column", rest: "start_column", gql: "location.start.column"},
	{name: "end_column", rest: "end_column", gql: "location.end.column"},
	{name: "annotation_level", rest: "annotation_level", gql: "annotationLevel", restMap: upper},
	{name: "title", rest: "title", gql: "title"},
	{name: "message", rest: "message", gql: "message"},
	{name: "raw_details", rest: "raw_details", gql: "rawDetails"},
}

var checkRunVariants = []variant{
	{name: "all", rest: "filter=all", gql: "filterBy: {checkType: ALL}"},
	{name: "default latest"},
	{name: "latest", rest: "filter=latest", gql: "filterBy: {checkType: LATEST}"},
	{name: "named", rest: "filter=all&check_name=build", gql: `filterBy: {checkType: ALL, checkName: "build"}`},
	{name: "queued", rest: "filter=all&status=queued", gql: "filterBy: {checkType: ALL, status: QUEUED}"},
}

func checkRefs(cast) []string {
	return []string{world.RepoAPI + "@" + checkBuildRef, actionsCheckRef, world.RepoAPI + "@main", world.RepoOps + "@main", missingRepo + "@main"}
}

func checkRuns(c cast) []string   { return c.checkRuns }
func checkSuites(c cast) []string { return c.checkSuites }

// Check reads follow repository visibility. The reader App, which lacks checks:read,
// is refused but in a public repository, and a visible repository may lack the ID.
func checkRunWant(c *client, v world.Viewer, subject string) outcome {
	c.t.Helper()
	base, id, _ := strings.Cut(subject, "#")
	repo, _, _ := strings.Cut(base, "@")
	if isBot(v) && restOutcome(c.t, c.get(viewerNamed(""), "/repos/"+repo)) != answered {
		return forbidden
	}
	got := restOutcome(c.t, c.get(v, "/repos/"+repo))
	if got == answered && id == missingCheckID {
		return notFound
	}
	return got
}

func checkRunEntities() []entity {
	return []entity{
		{
			name: "check runs for ref", shard: shardChecks, ops: []string{"checks/list-for-ref"},
			columns: checkRunCols, subjects: checkRefs, rest: restCheckRunsForRef, restWant: checkRunWant,
			variants: append(append([]variant{}, checkRunVariants...), variant{name: "other App", rest: "filter=all&app_id=1"}),
		},
		{
			name: "check runs for suite", shard: shardChecks, ops: []string{"checks/list-for-suite"},
			nodeType: "CheckRun", columns: checkRunAgreementCols, restOnly: checkRunOnlyREST,
			gqlCovers: append([]string{"CheckSuite.checkRuns"}, checkConnectionCovers("CheckRun")...),
			subjects:  checkSuites, rest: restCheckRunsForSuite, restWant: checkRunWant, restRaw: true, variants: checkRunVariants,
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				c.t.Helper()
				return gqlCheckList(c, v, checkNodeQuery(c, s, ids.CheckSuite, "CheckSuite"), "checkRuns", vr.gql, checkRunAgreementCols)
			},
		},
		{
			name: "check run", shard: shardChecks, ops: []string{"checks/get"},
			nodeType: "CheckRun", columns: checkRunAgreementCols, restOnly: checkRunOnlyREST,
			subjects: checkRuns, rest: restCheckRun, restWant: checkRunWant, restRaw: true,
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				return gqlCheckDetail(c, v, s, ids.CheckRun, "CheckRun", checkRunAgreementCols)
			},
		},
		{
			name: "check run annotations", shard: shardChecks, ops: []string{"checks/list-annotations"},
			nodeType: "CheckAnnotation", columns: checkAnnotationAgreementCols,
			restOnly:  []reasoned{{"blob_href", "REST links to the git blob API, not the file's web page (GraphQL blobUrl)"}},
			gqlCovers: append([]string{"CheckRun.annotations", "CheckAnnotationSpan.start", "CheckAnnotationSpan.end", "CheckAnnotationPosition.line", "CheckAnnotationPosition.column"}, checkConnectionCovers("CheckAnnotation")...),
			subjects:  checkRuns, rest: restCheckRunAnnotations, restWant: checkRunWant, restRaw: true,
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				return gqlCheckList(c, v, checkNodeQuery(c, s, ids.CheckRun, "CheckRun"), "annotations", "", checkAnnotationAgreementCols)
			},
		},
	}
}

// checkRunPath builds a path from the cast's "owner/name#id" subject.
func checkRunPath(subject string) string {
	repo, id, _ := strings.Cut(subject, "#")
	return "/repos/" + repo + "/check-runs/" + id
}

func restCheckRun(c *client, v world.Viewer, s string, _ variant) result {
	c.t.Helper()
	p := checkRunPath(s)
	got := restOne(c, v, p, checkRunCols)
	if got.outcome == answered && !strings.HasSuffix(p, fmt.Sprintf("/%.0f", num(got.rows[0]["id"]))) {
		c.t.Errorf("%s as %s returned the wrong run: %s", p, v.Login, trim(got.detail))
	}
	return got
}

func restCheckRunAnnotations(c *client, v world.Viewer, s string, _ variant) result {
	c.t.Helper()
	run := restCheckRun(c, v, s, variant{})
	out := restMany(c, v, checkRunPath(s)+"/annotations", checkAnnotationCols)
	if out.outcome != run.outcome {
		c.t.Errorf("%s as %s: annotations %s, run %s", s, v.Login, out.outcome, run.outcome)
	}
	if out.outcome == answered && run.outcome == answered {
		if want := obj(run.rows[0]["output"])["annotations_count"]; want != float64(len(out.rows)) {
			c.t.Errorf("%s as %s: got %d annotations, run output names %v", s, v.Login, len(out.rows), want)
		}
	}
	return out
}

func restCheckRunsForRef(c *client, v world.Viewer, s string, vr variant) result {
	c.t.Helper()
	repo, ref, _ := strings.Cut(s, "@")
	return restCheckRunList(c, v, repo, "/repos/"+repo+"/commits/"+url.PathEscape(ref)+"/check-runs?"+vr.rest)
}

// Read the suite directly from its fixture ID, even when the viewer gets
// nothing from the ref. A visible suite gives the same rows as its slice
// of the ref list, in the same order, under a shared query.
func restCheckRunsForSuite(c *client, v world.Viewer, s string, vr variant) result {
	c.t.Helper()
	ref, id, _ := strings.Cut(s, "#")
	repo, _, hasRef := strings.Cut(ref, "@")
	p := "/repos/" + repo + "/check-suites/" + id + "/check-runs?" + vr.rest
	got := restCheckRunList(c, v, repo, p)
	if got.outcome != answered || !hasRef {
		return got
	}
	fromRef := restCheckRunsForRef(c, v, ref, vr)
	want := result{outcome: fromRef.outcome}
	for _, row := range fromRef.rows {
		if fmt.Sprintf("%.0f", num(obj(row["check_suite"])["id"])) == id {
			want.rows = append(want.rows, row)
		}
	}
	if d := diffResults(want, got); d != "" {
		c.t.Errorf("%s as %s disagrees with ref %s: %s", p, v.Login, ref, d)
	}
	return got
}

// Compare each list item with GET-by-ID (including on later pages) and
// check that the paginated list accounts for the advertised total.
func restCheckRunList(c *client, v world.Viewer, repo, p string) result {
	c.t.Helper()
	first, items := c.getPages(v, p, "check_runs")
	if out := restOutcome(c.t, first); out != answered {
		return result{outcome: out, detail: first.raw}
	}
	if total := obj(first.body)["total_count"]; total != float64(len(items)) {
		c.t.Errorf("%s as %s: total_count %v, read %d runs", p, v.Login, total, len(items))
	}
	out := result{outcome: answered, rows: []fact{}, detail: first.raw}
	seen := map[float64]bool{}
	for _, item := range items {
		o := obj(item)
		row := restFact(checkRunCols, o)
		id := num(row["id"])
		if id == 0 || seen[id] {
			c.t.Fatalf("%s as %s: missing or duplicate run ID %v", p, v.Login, row["id"])
		}
		seen[id] = true
		detail := restCheckRun(c, v, fmt.Sprintf("%s#%.0f", repo, id), variant{})
		if d := diffResults(result{outcome: answered, rows: []fact{row}}, detail); d != "" {
			c.t.Errorf("%s as %s disagrees with run %.0f: %s", p, v.Login, id, d)
		}
		out.rows = append(out.rows, row)
		out.keys = append(out.keys, keysOf(o)...)
	}
	return out
}
