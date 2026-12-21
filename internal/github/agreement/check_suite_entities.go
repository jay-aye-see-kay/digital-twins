package agreement

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

var checkSuiteCols = restColumns(
	"id", "node_id", "head_sha", "head_branch", "before", "after", "head_commit",
	"status", "conclusion", "url", "check_runs_url", "latest_check_runs_count",
	"app", "pull_requests", "repository", "created_at", "updated_at",
)

func checkSuiteEntities() []entity {
	return []entity{
		{
			name: "check suites for ref", ops: []string{"checks/list-suites-for-ref"},
			columns: checkSuiteCols, subjects: checkRefs, rest: restCheckSuitesForRef, restWant: checkRunWant,
			variants: []variant{
				{name: "all"},
				{name: "named", rest: "check_name=build"},
				{name: "other App", rest: "app_id=1"},
			},
		},
		{
			name: "check suite", ops: []string{"checks/get-suite"},
			columns: checkSuiteCols, subjects: checkSuites, rest: restCheckSuite, restWant: checkRunWant,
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

// There is no GraphQL suite view until card 142. Check each row against
// GET-by-ID, across pages, and have the matrix compare both REST versions.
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
