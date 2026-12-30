package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newCancelHook is newActionsHook whose App may write to Actions.
func newCancelHook(t *testing.T) *actionsHook {
	t.Helper()
	h := newActionsHook(t)
	all := world.ReviewerPermissions()
	all["actions"] = "write"
	permissions, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	h.f.tell(eventlog.By("owen", orgdomain.AppPermissionsChanged{App: "reviewer", Permissions: RAW(string(permissions))}))
	h.f.tell(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: RAW(string(permissions))}))
	h.token = issuerOn(t, h.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	h.settle()
	return h
}

func (h *actionsHook) advance(d time.Duration) {
	h.t.Helper()
	if r := h.f.do(http.MethodPost, "/__control/clock", "", fmt.Sprintf(`{"advance":%q}`, d)); r.status != http.StatusOK {
		h.t.Fatalf("the clock: %d %s", r.status, r.body)
	}
}

// ciTimes is what TestConsumerCancelsSupersededRuns reads of a run or a job.
type ciTimes struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  *string    `json:"conclusion"`
	JobsURL     string     `json:"jobs_url"`
	CancelURL   string     `json:"cancel_url"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	RunnerName  *string    `json:"runner_name"`
}

func (c ciTimes) ended() string {
	if c.Conclusion == nil {
		return c.Name + " " + c.Status
	}
	return c.Name + " " + *c.Conclusion
}

// TestConsumerCancelsSupersededRuns is an App that saves runners: told that a run is
// requested, it cancels the older runs of its branch that aren't over, by each one's
// cancel_url, from inside its handler. The old run's queued job ends at once; the one a
// runner has goes on until the runner hears of it, and as none does here, for five
// minutes; the report that runs always() is then taken. A backend that keeps CI's times
// reads what each job cost. Every delivery comes once. Offline: the rules are
// documented, but for which waiting jobs are cancelled and which skipped (A6), and no
// recording.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-cancellation
// https://docs.github.com/en/rest/actions/workflow-runs#cancel-a-workflow-run
func TestConsumerCancelsSupersededRuns(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	h := newCancelHook(t)
	const branch = "skip-voided"
	h.app.on(func(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
		if name != "workflow_run requested" {
			return
		}
		for _, status := range []string{"queued", "in_progress"} {
			var older struct {
				Runs []ciTimes `json:"workflow_runs"`
			}
			h.app.call(http.MethodGet, h.f.srv.URL+ledgerAPI+"/actions/runs?branch="+p.WorkflowRun.HeadBranch+"&status="+status, h.token, "", http.StatusOK, &older)
			for _, run := range older.Runs {
				if run.ID < p.WorkflowRun.ID {
					h.app.call(http.MethodPost, run.CancelURL, h.token, "", http.StatusAccepted, nil)
				}
			}
		}
	})
	jobs := job("build", "") + "," + job("lint", "") + "," + job("test", `,"needs":["build"]`) + "," +
		job("alert", `,"needs":["build"],"when":"failure"`) + "," + job("report", `,"needs":["test"],"when":"always"`)
	old := h.tip(branch)
	h.plan(world.RepoLedger, "push", old, branch, jobs)
	h.report(old, "build", `"status":"in_progress",`+jobRunner)
	h.report(old, "build", `"steps":[{"name":"make","number":1,"status":"in_progress"},{"name":"tidy","number":2,"status":"queued"}]`)
	h.settle()
	h.advance(10 * time.Minute)
	h.put(world.Alice, branch, "again.txt")
	h.settle()

	start := h.f.twin.Status().Seq
	h.plan(world.RepoLedger, "push", h.tip(branch), branch, jobs)
	deliver(t, h.f, "")
	of := func(sha string) (ciTimes, []ciTimes) {
		t.Helper()
		var runs struct {
			Runs []ciTimes `json:"workflow_runs"`
		}
		readerDecode(t, h.f.do(http.MethodGet, ledgerAPI+"/actions/runs?head_sha="+sha, h.token, ""), http.StatusOK, &runs)
		if len(runs.Runs) != 1 {
			t.Fatalf("%d runs of %s", len(runs.Runs), sha)
		}
		var list struct{ Jobs []ciTimes }
		readerDecode(t, h.f.do(http.MethodGet, strings.TrimPrefix(runs.Runs[0].JobsURL, h.f.srv.URL), h.token, ""), http.StatusOK, &list)
		return runs.Runs[0], list.Jobs
	}
	want := func(when, sha, wantRun string, wantJobs ...string) []ciTimes {
		t.Helper()
		run, list := of(sha)
		got := make([]string, len(list))
		for i, j := range list {
			got[i] = j.ended()
		}
		if run.ended() != wantRun || !slices.Equal(got, wantJobs) {
			t.Errorf("%s: %s of %q\nwant %s of %q", when, run.ended(), got, wantRun, wantJobs)
		}
		return list
	}
	want("asked to stop", old, "CI in_progress", "build in_progress", "lint cancelled")
	want("the new run", h.tip(branch), "CI queued", "build queued", "lint queued")

	h.advance(4 * time.Minute)
	want("four minutes on", old, "CI in_progress", "build in_progress", "lint cancelled")
	h.advance(time.Minute)
	want("five minutes on", old, "CI queued", "build cancelled", "lint cancelled", "test cancelled", "alert skipped", "report queued")
	h.report(old, "report", `"status":"in_progress",`+jobRunner)
	h.advance(time.Minute)
	h.report(old, "report", `"conclusion":"failure"`)
	list := want("at the end", old, "CI cancelled", "build cancelled", "lint cancelled", "test cancelled", "alert skipped", "report failure")
	if ran := list[0].CompletedAt.Sub(list[0].StartedAt).Round(time.Minute); ran != 15*time.Minute || list[0].RunnerName == nil {
		t.Errorf("the build held its runner for %s: %+v", ran, list[0])
	}
	if test := list[2]; test.RunnerName != nil || !test.CompletedAt.Equal(test.StartedAt) || !test.StartedAt.Equal(*list[0].CompletedAt) {
		t.Errorf("a job made as the run stopped: %+v, after %+v", test, list[0])
	}

	// What was sent of the old run after the request: each end once, the run's last.
	deliver(t, h.f, "")
	run, _ := of(old)
	var sent []string
	for _, d := range ofEvents(owedAfter(t, h.f, start), eventSet("workflow_run", "workflow_job")) {
		o := asObject(decodeBody(t, d)[d.Event])
		if h.recipient(d) != world.Reviewer || idOf(o) != strconv.FormatInt(run.ID, 10) && fmt.Sprintf("%.0f", o["run_id"]) != strconv.FormatInt(run.ID, 10) {
			continue
		}
		sent = append(sent, fmt.Sprintf("%v %s: %v", o["name"], d.Action, o["conclusion"]))
	}
	if want := []string{
		"lint completed: cancelled", "build completed: cancelled", "test completed: cancelled", "alert completed: skipped", "report queued: <nil>",
		"report in_progress: <nil>", "report completed: failure", "CI completed: cancelled",
	}; !slices.Equal(sent, want) {
		t.Errorf("sent %q\nwant %q", sent, want)
	}
}

// TestActionsLimitsWebhooks: a harness whose runner never reports moves the clock by a
// month and more, in one jump or in steps: the same deliveries are owed, for the same
// moments, of the self-hosted job cancelled after a day, the hosted one with its run
// after 35, and the run, once. Documented:
// https://docs.github.com/en/actions/reference/limits
func TestActionsLimitsWebhooks(t *testing.T) {
	t.Parallel()
	var logs [2][]string
	for i, step := range []time.Duration{36 * 24 * time.Hour, 9 * time.Hour} {
		h := newActionsHook(t)
		start := h.f.twin.Status().Seq
		h.plan(world.RepoLedger, "push", h.tip("skip-voided"), "skip-voided", job("own", "")+`,{"key":"theirs","name":"theirs","labels":["ubuntu-latest"]}`)
		for left := 36 * 24 * time.Hour; left > 0; left -= step {
			h.advance(min(step, left))
		}
		var began time.Time
		for _, d := range owedAfter(t, h.f, start) {
			due, err := time.Parse(time.RFC3339, d.Due)
			if err != nil {
				t.Fatal(err)
			}
			if began.IsZero() {
				began = due
			}
			if h.recipient(d) == world.Reviewer && strings.HasPrefix(d.Event, "workflow_") {
				o := asObject(decodeBody(t, d)[d.Event])
				logs[i] = append(logs[i], fmt.Sprintf("%v %s %v after %s", o["name"], d.Action, o["conclusion"], due.Sub(began).Round(time.Hour)))
			}
		}
	}
	want := []string{
		"CI requested <nil> after 0s", "own queued <nil> after 0s", "theirs queued <nil> after 0s",
		"own completed cancelled after 24h0m0s", "theirs completed cancelled after 840h0m0s", "CI completed cancelled after 840h0m0s",
	}
	if !slices.Equal(logs[0], want) || !slices.Equal(logs[1], want) {
		t.Errorf("in one jump %q\nin steps %q\nwant %q", logs[0], logs[1], want)
	}
}
