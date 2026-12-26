package agreement

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Guard against a passing agreement matrix that never selects the Actions
// commit or PR. The checks shard exercises all viewers, filters and page sizes;
// here the base-world counts ensure those subjects actually give it work.
func TestActionsCheckSelection(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	c := readCast(en)
	cl := en.client(t, "", 100)
	viewer := viewerNamed(world.Owner)
	const ref = "acme/api@rework-routes"

	selected := func(name, subject string) entity {
		t.Helper()
		e := entityNamed(t, name)
		if e.shard != shardChecks || !slices.Contains(e.subjects(c), subject) {
			t.Errorf("checks shard does not select %s for %s", name, subject)
		}
		return e
	}
	for _, tc := range []struct {
		entity, subject string
		wantRows        int
	}{
		{"check runs for ref", ref, 4},
		{"check suites for ref", ref, 2},
		{"commit check rollup", ref, 5},                 // summary + jobs
		{"pull request check rollup", "acme/api#11", 5}, // summary + jobs
		{"workflow run", c.workflowRuns[len(c.workflowRuns)-1], 1},
		{"workflow job", c.jobs[len(c.jobs)-1], 1},
		{"workflow", c.workflows[len(c.workflows)-1], 1},
		{"workflow's runs", c.workflows[len(c.workflows)-1], 2},
		{"workflow run's jobs", c.workflowRuns[len(c.workflowRuns)-1], 2},
	} {
		e := selected(tc.entity, tc.subject)
		got := e.rest(cl, viewer, tc.subject, e.parts(false)[0].variant)
		if got.outcome != answered || len(got.rows) != tc.wantRows {
			t.Errorf("%s for %s: got %s with %d rows, want %d rows", tc.entity, tc.subject, got.outcome, len(got.rows), tc.wantRows)
		}
		for _, row := range got.rows {
			switch tc.entity {
			case "check runs for ref":
				selected("check run", fmt.Sprintf("%s#%.0f", world.RepoAPI, num(row["id"])))
			case "check suites for ref":
				suite := fmt.Sprintf("%s@%s#%.0f", world.RepoAPI, str(row["head_sha"]), num(row["id"]))
				selected("check suite", suite)
				selected("check runs for suite", suite)
			}
		}
	}
}
