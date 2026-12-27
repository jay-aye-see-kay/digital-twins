package agreement

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestCheckRunWritesReadBackOverREST: the REST writes read back through the
// same entities as the matrix, with fixture expectations to catch two routes
// agreeing on an empty or otherwise wrong answer.
func TestCheckRunWritesReadBackOverREST(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	f := tellCheckRuns(t, en)
	cl := en.client(t, "2022-11-28", 1)
	f.checkLists(t, cl)
	f.checkOutput(t, cl)
	f.checkVisibility(t, cl)
}

func (f checkRunFixture) checkLists(t *testing.T, cl *client) {
	t.Helper()
	anon := viewerNamed("")
	apiRef := world.RepoAPI + "@" + checkBuildRef

	subjects := readCast(cl.env).checkRuns
	for _, s := range []string{f.build, f.retry, f.ops} {
		if !slices.Contains(subjects, s) {
			t.Errorf("fixture run %s absent from the agreement cast", s)
		}
	}
	for _, tc := range []struct {
		ref, query string
		want       []string
	}{
		{apiRef, "filter=all", []string{f.retry, f.build}},
		{world.RepoAPI + "@" + f.head, "filter=all", []string{f.retry, f.build}},
		{apiRef, "", []string{f.retry}},
		{apiRef, "filter=latest", []string{f.retry}},
		{apiRef, "filter=all&status=queued", []string{f.retry}},
		{apiRef, "filter=all&status=completed", []string{f.build}},
		{apiRef, "filter=all&check_name=build", []string{f.retry, f.build}},
		{apiRef, "filter=all&check_name=not-reported", nil},
		{apiRef, fmt.Sprintf("filter=all&app_id=%.0f", f.appID), []string{f.retry, f.build}},
		{apiRef, fmt.Sprintf("filter=all&app_id=%.0f", f.appID+1), nil},
	} {
		got := restCheckRunsForRef(cl, anon, tc.ref, variant{rest: tc.query})
		wantCheckRunIDs(t, tc.ref+"?"+tc.query, got, tc.want...)
	}
	suitePath := fmt.Sprintf("/repos/%s/check-suites/%.0f/check-runs?filter=all", world.RepoAPI, f.suiteID)
	wantCheckRunIDs(t, "suite", restCheckRunList(cl, anon, world.RepoAPI, suitePath), f.retry, f.build)
}

func (f checkRunFixture) checkOutput(t *testing.T, cl *client) {
	t.Helper()
	anon := viewerNamed("")
	completed := restCheckRun(cl, anon, f.build, variant{})
	if completed.outcome != answered {
		t.Fatalf("completed run: %s (%s)", completed.outcome, completed.detail)
	}
	row := completed.rows[0]
	output := obj(row["output"])
	if row["name"] != "build" || row["head_sha"] != f.head || row["status"] != "completed" ||
		row["conclusion"] != "failure" || obj(row["app"])["slug"] != world.CIApp ||
		output["title"] != "Build failed" || output["summary"] != "Config invalid" {
		t.Errorf("completed run did not read back its writes: %s", completed.detail)
	}
	if pulls := list(row["pull_requests"]); len(pulls) != 1 || obj(pulls[0])["number"] != float64(3) {
		t.Errorf("check run on the head of acme/api#3: got pull_requests %v", pulls)
	}
	annotations := restCheckRunAnnotations(cl, anon, f.build, variant{})
	messages := make([]string, 0, len(annotations.rows))
	for _, a := range annotations.rows {
		messages = append(messages, str(a["message"]))
	}
	// The requests deliberately write one annotation at a time; don't tie
	// the fixture oracle to an annotation order not yet recorded.
	slices.Sort(messages)
	if annotations.outcome != answered || !slices.Equal(messages, []string{"invalid config", "queued"}) {
		t.Errorf("appended annotations: %s %v", annotations.outcome, messages)
	}

}

func (f checkRunFixture) checkVisibility(t *testing.T, cl *client) {
	t.Helper()
	anon := viewerNamed("")
	owner := viewerNamed(world.Owner)
	private := restCheckRunsForRef(cl, owner, world.RepoOps+"@main", variant{})
	wantCheckRunIDs(t, "private ref as owner", private, f.ops)
	suite := fmt.Sprintf("%s@main#%.0f", world.RepoOps, f.opsSuiteID)
	wantCheckRunIDs(t, "private suite as owner", restCheckRunsForSuite(cl, owner, suite, variant{}), f.ops)
	if got := restCheckRunsForSuite(cl, anon, suite, variant{}); got.outcome != notFound {
		t.Errorf("private suite as anonymous: %s, want not found", got.outcome)
	}
	if got := restCheckRunsForRef(cl, anon, world.RepoOps+"@main", variant{}); got.outcome != notFound {
		t.Errorf("private ref as anonymous: %s, want not found", got.outcome)
	}
	if got := restCheckRun(cl, viewerNamed(world.AppBot), f.ops, variant{}); got.outcome != forbidden {
		t.Errorf("reader App without checks permission: %s, want forbidden", got.outcome)
	}
	if got := restCheckRun(cl, viewerNamed(world.AppBot), f.build, variant{}); got.outcome != answered {
		t.Errorf("reader App without checks permission, a public repository's: %s, want answered", got.outcome)
	}
	if got := restCheckRun(cl, anon, f.ops, variant{}); got.outcome != notFound {
		t.Errorf("private run as anonymous: %s, want not found", got.outcome)
	}
	if got := restCheckRunAnnotations(cl, anon, f.ops, variant{}); got.outcome != notFound {
		t.Errorf("private run annotations as anonymous: %s, want not found", got.outcome)
	}
	if got := restCheckRun(cl, anon, missingCheckRun, variant{}); got.outcome != notFound {
		t.Errorf("missing run: %s, want not found", got.outcome)
	}
	r := cl.get(anon, "/repos/"+world.RepoAPI+"/check-suites/999999999/check-runs")
	if r.status != http.StatusNotFound {
		t.Errorf("missing suite: got %d, want 404: %s", r.status, trim(r.raw))
	}
}

func TestCheckRunStalesOnTheSimulatedClock(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	f := tellCheckRuns(t, en)
	cl := en.client(t, "", 100)
	owner := viewerNamed(world.Owner)

	en.advance(checkRunStaleAge - time.Second)
	wantCheckRunState(t, restCheckRun(cl, owner, f.retry, variant{}), "queued", nil)
	en.advance(time.Second)
	wantCheckRunState(t, restCheckRun(cl, owner, f.retry, variant{}), "completed", "stale")
	wantCheckRunState(t, restCheckRun(cl, owner, f.build, variant{}), "completed", "failure")
}

func TestCheckRunRESTVersionFixture(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	en.checks = tellCheckRuns(t, en)
	fresh := en.prepareRESTVersions()
	if !slices.Contains(readCast(en).checkRuns, fresh) {
		t.Fatalf("fresh run %q absent from the version comparison cast", fresh)
	}
	ref := world.RepoAPI + "@" + checkBuildRef
	suite := fmt.Sprintf("%s#%.0f", ref, en.checks.suiteID)
	anon := viewerNamed("")
	queued := variant{rest: "filter=all&status=queued"}
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			cl := en.client(t, version, 100)
			wantCheckRunState(t, restCheckRun(cl, anon, en.checks.retry, variant{}), "completed", "stale")
			run := restCheckRun(cl, anon, fresh, variant{})
			wantCheckRunState(t, run, "queued", nil)
			if run.outcome == answered {
				for _, field := range []string{"conclusion", "completed_at"} {
					if value, present := run.rows[0][field]; !present || value != nil {
						t.Errorf("queued run %s: %s is %s, want null", fresh, field, showValue(value, present))
					}
				}
			}
			wantCheckRunIDs(t, "queued runs for ref", restCheckRunsForRef(cl, anon, ref, queued), fresh)
			wantCheckRunIDs(t, "queued runs for suite", restCheckRunsForSuite(cl, anon, suite, queued), fresh)
		})
	}
}

func wantCheckRunState(t *testing.T, run result, status string, conclusion any) {
	t.Helper()
	if run.outcome != answered || run.rows[0]["status"] != status || run.rows[0]["conclusion"] != conclusion {
		t.Errorf("want %s/%v, got %s: %s", status, conclusion, run.outcome, trim(run.detail))
	}
}

func wantCheckRunIDs(t *testing.T, label string, got result, subjects ...string) {
	t.Helper()
	ids := make([]string, 0, len(got.rows))
	want := make([]string, 0, len(subjects))
	for _, row := range got.rows {
		ids = append(ids, fmt.Sprintf("%.0f", num(row["id"])))
	}
	for _, s := range subjects {
		_, id, _ := strings.Cut(s, "#")
		want = append(want, id)
	}
	if got.outcome != answered || !slices.Equal(ids, want) {
		t.Errorf("%s: got %s %v, want %v", label, got.outcome, ids, want)
	}
}
