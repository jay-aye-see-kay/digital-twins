package rest

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Re-running a workflow run over REST (card 313, docs/actions.md#re-running).

// rerunWorld is an actionsWorld in which a run of lint, docs (never), build and ship, which
// needs build, has failed at its build: again is its path and its ID.
type rerunWorld struct {
	actionsWorld

	again string
	id    int64
}

func newRerunWorld(t *testing.T) rerunWorld {
	t.Helper()
	f := newActionsWorld(t)
	sha := str(t, f.read(t, f.runPath("failed")), "head_sha")
	hosted := []string{"ubuntu-latest"}
	own := []string{"self-hosted"}
	w := rerunWorld{actionsWorld: f}
	w.id = f.event("alice", prdomain.WorkflowRunRequested{
		Repo: "acme/api", Path: ".github/workflows/ci.yml", Name: "CI & tests", Event: "push", SHA: sha, Branch: "feature", Title: "Again",
		Jobs: prdomain.Plan{
			{Key: "lint", Name: "lint", Labels: hosted}, {Key: "docs", Name: "docs", When: prdomain.WhenNever, Labels: hosted}, {Key: "unit", Name: "unit", Labels: own},
			{Key: "build", Name: "build", Labels: own}, {Key: "ship", Name: "ship", Labels: own, Needs: []string{"build"}},
		},
	})*1000 + 2
	w.again = fmt.Sprintf("/repos/acme/api/actions/runs/%d", w.id)
	w.ran(t, "lint", prdomain.ConclusionSuccess, prdomain.JobRunner{ID: 7, Name: "GitHub Actions 7", GroupName: "GitHub Actions"})
	w.ran(t, "unit", prdomain.ConclusionSuccess, prdomain.JobRunner{ID: 9, Name: "arm-9", GroupID: 1, GroupName: "Default"})
	w.ran(t, "build", prdomain.ConclusionFailure, prdomain.JobRunner{ID: 9, Name: "arm-9", GroupID: 1, GroupName: "Default"})
	return w
}

// jobs are the jobs that a query of the run's lists, by name.
func (w rerunWorld) jobs(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, j := range subs(t, w.read(t, path), "jobs") {
		j, _ := j.(map[string]any)
		out[str(t, j, "name")] = j
	}
	return out
}

// ran has a runner take a job of the latest attempt and end it, with a step.
func (w rerunWorld) ran(t *testing.T, name string, conclusion prdomain.CheckConclusion, on prdomain.JobRunner) {
	t.Helper()
	id := int64(num(t, w.jobs(t, w.again+"/jobs")[name], "id"))
	w.event(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Status: prdomain.CheckInProgress, Runner: &on})
	at := w.tw.Clock().Now().Truncate(time.Second)
	w.event(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Conclusion: conclusion, Steps: []prdomain.CheckStep{
		{Name: "Set up job", Number: 1, Status: prdomain.CheckCompleted, Conclusion: conclusion, StartedAt: &at, CompletedAt: &at},
	}})
}

// TestActionsRerunsMatchPublic compares a re-run of the twin's with those of public
// repositories (docs/public-ci.md, observed): the run in its second attempt, its first
// asked for as one, the jobs that were run again and those copied; and then, field by
// field, what a run and a job differ in between the two attempts.
func TestActionsRerunsMatchPublic(t *testing.T) { //nolint:gocognit,funlen // one comparison, in its parts
	t.Parallel()
	runs, attempts, jobs := publicBodies(t)
	w := newRerunWorld(t)
	was := w.asPublic(t, w.again)
	wantStatus(t, w.send(http.MethodPost, "token:dave-token", w.again+"/rerun-failed-jobs", ""), http.StatusForbidden, "")
	w.append(`{"actor":"alice","type":"collaborator_added","payload":{"repo":"acme/api","user":"erin","permission":"write"}}`)
	wantStatus(t, w.send(http.MethodPost, "token:erin-token", w.again+"/rerun-failed-jobs", ""), http.StatusCreated, "")
	arm := prdomain.JobRunner{ID: 10, Name: "arm-10", GroupID: 1, GroupName: "Default"}
	w.ran(t, "build", prdomain.ConclusionSuccess, arm)
	w.ran(t, "ship", prdomain.ConclusionSuccess, arm)
	now, first := w.asPublic(t, w.again), w.asPublic(t, w.again+"/attempts/1")

	attemptFacts := func(run map[string]any) map[string]bool { // an attempt's number isn't an ID's
		out := map[string]bool{}
		for fact := range runFacts(run) {
			out[strings.ReplaceAll(fact, "/attempts/{}", "/attempts/{n}")] = true
		}
		return out
	}
	compareFacts(t, "run", ofAttempt(runs, 2), []map[string]any{now}, attemptFacts, 1)
	compareFacts(t, "run", attempts, []map[string]any{first}, attemptFacts, 1)

	// A copy ended before it was made.
	copied := func(j map[string]any) bool {
		return instant(t, j, "completed_at").Before(instant(t, j, "created_at").Add(-2 * time.Second))
	}
	split := func(jobs []map[string]any) (copies, ran []map[string]any) {
		for _, j := range jobs {
			if copied(j) {
				copies = append(copies, j)
			} else {
				ran = append(ran, j)
			}
		}
		return copies, ran
	}
	theirs, theirsRan := split(ofAttempt(jobs, 2))
	ours, oursRan := split(slices.Collect(maps.Values(w.publicJobs(t, w.again+"/jobs"))))
	if len(theirs) != 41 || len(ours) != 3 || len(oursRan) != 2 {
		t.Fatalf("%d copies of theirs; %d of ours and %d run", len(theirs), len(ours), len(oursRan))
	}
	compareFacts(t, "job", theirs, ours, jobFacts, 2)
	compareFacts(t, "job", theirsRan, oursRan, jobFacts, 1)

	differ := func(a, b map[string]any) string {
		var out []string
		for k := range a {
			// The workflows a run calls, which a plan has none of, and what the reduction left out.
			if fmt.Sprint(a[k]) != fmt.Sprint(b[k]) && k != "referenced_workflows" && k != "logs_url" {
				out = append(out, k)
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	for _, a := range attempts {
		i := slices.IndexFunc(runs, func(r map[string]any) bool { return r["id"] == a["id"] })
		public, twins := differ(a, runs[i]), differ(first, now)
		if a["conclusion"] == "failure" && public != twins {
			t.Errorf("between two attempts of run %s, on GitHub\n%s\ndiffer, and the twin's\n%s", number(a["id"]), public, twins)
		}
	}
	if d := differ(was, first); d != "jobs_url" {
		t.Errorf("the first attempt now differs from what it was in %s", d)
	}
	kind := func(j map[string]any) string {
		if number(j["runner_id"]) != "0" && j["runner_group_name"] == "GitHub Actions" {
			return "on GitHub's own runner"
		}
		return fmt.Sprint(j["conclusion"])
	}
	public := map[string]string{} // what a copy differs in from the job, by its kind
	for _, c := range theirs {
		for _, j := range ofAttempt(jobs, 1) {
			if j["run_id"] != c["run_id"] || j["name"] != c["name"] || fmt.Sprint(j["runner_id"], j["completed_at"]) != fmt.Sprint(c["runner_id"], c["completed_at"]) {
				continue
			}
			if d := differ(j, c); public[kind(c)] != "" && public[kind(c)] != d {
				t.Errorf("a copy %s differs in %s, and another in %s", kind(c), d, public[kind(c)])
			} else {
				public[kind(c)] = d
			}
		}
	}
	before := w.publicJobs(t, w.again+"/attempts/1/jobs")
	for _, c := range ours {
		if d := differ(before[str(t, c, "name")], c); public[kind(c)] == "" || d != public[kind(c)] {
			t.Errorf("a copy %s differs in\n%s, and on GitHub in\n%s", kind(c), d, public[kind(c)])
		}
	}
	if len(public) != 3 {
		t.Errorf("copies of %d kinds: %v", len(public), public)
	}
}

func (w rerunWorld) publicJobs(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, j := range subs(t, w.asPublic(t, path), "jobs") {
		j, _ := j.(map[string]any)
		out[str(t, j, "name")] = j
	}
	return out
}

// TestActionsRerun: who may run a run, its failed jobs or one job again, with which
// answers, in both versions. The 201 is documented, the 403s are what gh takes a refusal
// for, and their words are believed (A16):
// https://docs.github.com/en/rest/actions/workflow-runs#re-run-a-workflow
func TestActionsRerun(t *testing.T) { //nolint:gocognit,funlen // the three operations, one after another
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			w := newRerunWorld(t)
			w.append(actionsApps)
			post := func(viewer, path, body string) reply {
				return w.send(http.MethodPost, viewer, path, body, "X-GitHub-Api-Version", version)
			}
			job := func(name string) string {
				return fmt.Sprintf("/repos/acme/api/actions/jobs/%d/rerun", num(t, w.jobs(t, w.again+"/jobs")[name], "id"))
			}
			build := job("build")
			for _, path := range []string{fmt.Sprintf("runs/%d/rerun", w.id), fmt.Sprintf("runs/%d/rerun-failed-jobs", w.id), strings.TrimPrefix(build, "/repos/acme/api/actions/")} {
				w.actionsRefused(t, http.MethodPost, version, path)
				wantStatus(t, post("token:alice-public", "/repos/acme/api/actions/"+path, ""), http.StatusForbidden, "Must have admin rights to Repository.")
			}
			for _, path := range []string{"runs/1/rerun", "runs/1/rerun-failed-jobs", "jobs/1/rerun", fmt.Sprintf("jobs/%d/rerun", w.job["another App's"]), fmt.Sprintf("runs/%d/rerun", w.run["vault"])} {
				wantStatus(t, post("token:alice-token", "/repos/acme/api/actions/"+path, ""), http.StatusNotFound, "Not Found")
			}
			seq := w.tw.Status().Seq
			for _, body := range []string{`{"enable_debug_logging":true}`, `{"enable_debug_logging":true,"enable_debugger":false}`} {
				if r := post("token:alice-token", build, body); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "enable_debug_logging") {
					t.Errorf("%s: %d %s", body, r.Status, r.Raw)
				}
			}
			if r := post("token:alice-token", build, `{"enable_debugger":true}`); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "enable_debugger") {
				t.Errorf("a debugger: %d %s", r.Status, r.Raw)
			}
			if w.tw.Status().Seq != seq {
				t.Error("a refusal recorded something")
			}
			runner := prdomain.JobRunner{ID: 1, Name: "r", GroupID: 1, GroupName: "g"}
			state := func() string {
				run := w.read(t, w.again)
				made := make([]string, 0, 5)
				for name, j := range w.jobs(t, w.again+"/jobs") {
					made = append(made, fmt.Sprint(name, " ", j["run_attempt"], " ", j["status"]))
				}
				slices.Sort(made)
				return fmt.Sprint(run["run_attempt"], " ", run["status"], ": ", strings.Join(made, ", "))
			}
			for _, step := range []struct {
				viewer, path, body, want string
				then                     []string // jobs that pass, but for one named last
			}{
				{"token:writer-token", w.again + "/rerun-failed-jobs", "", "2 queued: build 2 queued, docs 2 completed, lint 2 completed, unit 2 completed", []string{"build", "ship"}},
				{"token:alice-token", "ship", `{"enable_debug_logging":false,"enable_debugger":false}`, "3 queued: build 3 completed, docs 3 completed, lint 3 completed, ship 3 queued, unit 3 completed", []string{"ship"}},
				{"token:alice-token", w.again + "/rerun", `null`, "4 queued: build 4 queued, docs 4 completed, lint 4 queued, unit 4 queued", []string{"lint", "unit", "build", "ship"}},
				{"token:alice-token", w.again + "/rerun", `{}`, "5 queued: build 5 queued, docs 5 completed, lint 5 queued, unit 5 queued", nil},
			} {
				if step.path == "ship" {
					step.path = job("ship")
				}
				r := post(step.viewer, step.path, step.body)
				wantStatus(t, r, http.StatusCreated, "")
				if strings.TrimSpace(r.Raw) != "{}" {
					t.Errorf("%s answered %q", step.path, r.Raw)
				}
				if got := state(); got != step.want {
					t.Errorf("after %s\n got %s\nwant %s", step.path, got, step.want)
				}
				for _, name := range step.then {
					w.ran(t, name, prdomain.ConclusionSuccess, runner)
				}
				if step.then != nil {
					wantStatus(t, post("token:alice-token", w.again+"/rerun-failed-jobs", ""), http.StatusForbidden, msgNoneFailed)
				}
			}
			for _, path := range []string{w.again + "/rerun", w.again + "/rerun-failed-jobs", job("docs")} {
				wantStatus(t, post("token:alice-token", path, ""), http.StatusForbidden, msgRunGoing)
			}
			if r := post("token:alice-token", build, ""); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "an attempt of its run before the latest") {
				t.Errorf("a job of the first attempt: %d %s", r.Status, r.Raw)
			}
			wantStatus(t, post("token:alice-token", w.again+"/force-cancel", ""), http.StatusAccepted, "")
			wantStatus(t, w.send(http.MethodPut, "token:alice-token", workflowPath+"/disable", ""), http.StatusNoContent, "")
			wantStatus(t, post("token:alice-token", w.again+"/rerun", ""), http.StatusForbidden, msgWorkflowOff)
			wantStatus(t, w.send(http.MethodPut, "token:alice-token", workflowPath+"/enable", ""), http.StatusNoContent, "")
			if _, _, err := w.tw.AdvanceClock(31 * 24 * time.Hour); err != nil {
				t.Fatal(err)
			}
			wantStatus(t, post("token:alice-token", w.again+"/rerun", ""), http.StatusForbidden, msgRunOld)
		})
	}
}

// TestActionsRerunTooOften: "a maximum of 50 times".
func TestActionsRerunTooOften(t *testing.T) {
	t.Parallel()
	w := newRerunWorld(t)
	for range prdomain.MaxReruns {
		wantStatus(t, w.send(http.MethodPost, "token:alice-token", w.again+"/rerun", ""), http.StatusCreated, "")
		wantStatus(t, w.send(http.MethodPost, "token:alice-token", w.again+"/force-cancel", ""), http.StatusAccepted, "")
	}
	wantStatus(t, w.send(http.MethodPost, "token:alice-token", w.again+"/rerun", ""), http.StatusForbidden, msgRunReruns)
}

// TestActionsAttempts: the reads of a run in one of its attempts, and the lists of its jobs
// by filter, over pages, for each kind of viewer.
func TestActionsAttempts(t *testing.T) { //nolint:gocognit,funlen // one run, read every way
	t.Parallel()
	w := newRerunWorld(t)
	first := w.get("", w.again).Raw
	old := w.jobs(t, w.again+"/jobs")
	wantStatus(t, w.send(http.MethodPost, "token:alice-token", w.again+"/rerun", ""), http.StatusCreated, "")

	want := strings.NewReplacer(w.again+`/jobs"`, w.again+`/attempts/1/jobs"`, w.again+`/logs"`, w.again+`/attempts/1/logs"`).Replace(first)
	if got := w.get("", w.again+"/attempts/1").Raw; got != want {
		t.Errorf("the first attempt reads\n%s\nwant\n%s", got, want)
	}
	now, second := w.read(t, w.again), w.read(t, w.again+"/attempts/2")
	if checkPath(t, now, "previous_attempt_url") != w.again+"/attempts/1" || now["run_started_at"] == now["created_at"] || now["updated_at"] != now["run_started_at"] {
		t.Errorf("the second: %v", now)
	}
	for k := range now {
		if fmt.Sprint(now[k]) != fmt.Sprint(second[k]) && k != "jobs_url" && k != "logs_url" {
			t.Errorf("asked for as an attempt, the latest's %s is %v, and else %v", k, second[k], now[k])
		}
	}
	if without := w.read(t, w.again+"/attempts/1?exclude_pull_requests=true"); len(subs(t, without, "pull_requests")) != 0 || len(subs(t, now, "pull_requests")) == 0 {
		t.Errorf("pull requests: %v, and %v left out", now["pull_requests"], without["pull_requests"])
	}

	for query, attempts := range map[string]string{
		"/jobs": "2 2 2 2", "/jobs?filter=latest": "2 2 2 2", "/jobs?filter=all": "1 1 1 1 1 2 2 2 2", "/attempts/1/jobs": "1 1 1 1 1", "/attempts/2/jobs": "2 2 2 2",
	} {
		list := w.read(t, w.again+query)
		var got []string
		last := 0.0
		for _, j := range subs(t, list, "jobs") {
			j, _ := j.(map[string]any)
			got = append(got, fmt.Sprint(j["run_attempt"]))
			if id, _ := j["id"].(float64); id <= last {
				t.Errorf("%s: job %.0f after %.0f", query, id, last)
			} else {
				last = id
			}
		}
		if strings.Join(got, " ") != attempts || num(t, list, "total_count") != len(got) {
			t.Errorf("%s lists %v of %v, want %s", query, got, list["total_count"], attempts)
		}
	}
	for name, j := range w.jobs(t, w.again+"/attempts/1/jobs") {
		if fmt.Sprint(j) != fmt.Sprint(old[name]) {
			t.Errorf("%s was %v, and is %v", name, old[name], j)
		}
		if one := w.read(t, checkPath(t, j, "url")); fmt.Sprint(one) != fmt.Sprint(j) {
			t.Errorf("%s by its ID is %v", name, one)
		}
	}
	page := w.get("", w.again+"/attempts/1/jobs?per_page=2&page=2")
	if link := page.Header.Get("Link"); !strings.Contains(link, fmt.Sprintf(`/actions/runs/%d/attempts/1/jobs?per_page=2&page=3>; rel="next"`, w.id)) || len(subs(t, page.object(t), "jobs")) != 2 {
		t.Errorf("a page: %s, %s", link, page.Raw)
	}

	// Its suite's checks are the latest attempt's, unless all are asked for.
	suite := checkPath(t, now, "check_suite_url")
	for path, n := range map[string]int{suite + "/check-runs": 4, suite + "/check-runs?filter=all": 9} {
		if got := num(t, w.read(t, path), "total_count"); got != n {
			t.Errorf("%s: %d, want %d", path, got, n)
		}
	}
	if got := w.read(t, suite); got["latest_check_runs_count"] != 4.0 || got["status"] != "queued" || got["created_at"] != now["created_at"] || got["updated_at"] != now["updated_at"] {
		t.Errorf("the suite: %v", got)
	}

	for path, status := range map[string]int{
		w.again + "/attempts/0": 404, w.again + "/attempts/3": 404, w.again + "/attempts/0/jobs": 404, w.again + "/attempts/3/jobs": 404, w.again + "/attempts/x": 404,
		"/repos/acme/api/actions/runs/1/attempts/1": 404, "/repos/acme/api/actions/runs/1/attempts/1/jobs": 404,
	} {
		if r := w.get("", path); r.Status != status {
			t.Errorf("%s: %d %s", path, r.Status, r.Raw)
		}
	}
	w.append(actionsApps)
	vault := "/repos/acme/vault/actions/runs/" + strconv.FormatInt(w.run["vault"], 10) + "/attempts/1"
	for viewer, status := range map[string]int{"": 404, "token:erin-token": 404, "token:rita-token": 200, "token:watcher-token": 200, "token:alice-public": 404} {
		for _, path := range []string{vault, vault + "/jobs"} {
			if r := w.get(viewer, path); r.Status != status {
				t.Errorf("%s as %q: %d %s", path, viewer, r.Status, r.Raw)
			}
		}
	}

	wantStatus(t, w.send(http.MethodPost, "token:alice-token", w.again+"/force-cancel", ""), http.StatusAccepted, "")
	wantStatus(t, w.send(http.MethodDelete, "token:alice-token", w.again, ""), http.StatusNoContent, "")
	for _, path := range []string{w.again + "/attempts/1", w.again + "/attempts/2/jobs", checkPath(t, old["lint"], "url")} {
		wantStatus(t, w.get("", path), http.StatusNotFound, "Not Found")
	}
}

// TestActionsRerequested: a person's rerequest of a suite of GitHub Actions' re-runs all of
// its run (believed; public suites say they are rerequestable), an App's is refused, and
// one of a job is refused by name, as the same suites say that their runs aren't.
func TestActionsRerequested(t *testing.T) {
	t.Parallel()
	w := newRerunWorld(t)
	perms := `{"actions":"write","checks":"write","metadata":"read"}`
	w.append(fmt.Sprintf(`{"actor":"alice","type":"app_registered","payload":{"slug":"both","name":"both","owner":"acme","url":"https://acme.test/","permissions":%[1]s}}
{"actor":"alice","type":"app_installed","payload":{"app":"both","org":"acme","repository_selection":"all","permissions":%[1]s}}
{"actor":"twin","type":"token_issued","payload":{"token":"both-token","login":"both[bot]"}}`, perms))
	run := w.read(t, w.again)
	suite := checkPath(t, run, "check_suite_url") + "/rerequest"
	job := checkPath(t, w.jobs(t, w.again+"/jobs")["build"], "check_run_url") + "/rerequest"
	post := func(viewer, path string) reply { return w.send(http.MethodPost, viewer, path, "") }
	for _, path := range []string{suite, job} {
		wantStatus(t, post("token:both-token", path), http.StatusForbidden, "Resource not accessible by integration")
		wantStatus(t, post("token:erin-token", path), http.StatusNotFound, "Not Found")
	}
	if r := post("token:alice-token", job); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "Re-run the job") {
		t.Errorf("a job rerequested: %d %s", r.Status, r.Raw)
	}
	asked := twintest.Appended(t, w.tw, func() { wantStatus(t, post("token:alice-token", suite), http.StatusCreated, "") })[0]
	if want := (prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: w.id}); asked.Actor != "alice" || asked.Payload != any(want) {
		t.Errorf("recorded %+v by %s", asked.Payload, asked.Actor)
	}
	if now := w.read(t, w.again); now["run_attempt"] != 2.0 || now["status"] != "queued" || now["id"] != run["id"] {
		t.Errorf("the run after: %v", now)
	}
	wantStatus(t, post("token:alice-token", suite), http.StatusForbidden, msgRunGoing)
	wantStatus(t, post("token:alice-token", "/repos/acme/api/check-suites/1/rerequest"), http.StatusNotFound, "Not Found")
}
