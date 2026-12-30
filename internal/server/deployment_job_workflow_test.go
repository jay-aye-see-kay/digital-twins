package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerDeploysByAWorkflow is an ordinary client workflow over the real HTTP server
// (not a fidelity recording): a repository deploys by a workflow whose job names an
// environment, as GitHub's documentation of deployment environments has it, and a
// dashboard reads what is deployed where. A push starts the run; the twin makes the job's
// deployment as it queues the job, by who pushed; a runner takes the job and ends it,
// saying what the environment's url came to; and the next push's success leaves the first
// deployment inactive. A webhook of the repository's hears each, with its run and its job.
//
// Source: "Deployment environments",
// https://docs.github.com/en/actions/concepts/workflows-and-actions/deployment-environments
// (believed, and for the statuses observed on public repositories: no capture has a job
// that deploys; docs/domain-deployments.md#a-jobs-environment).
func TestConsumerDeploysByAWorkflow(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	f := serveEvents(t, twintest.Base(t), time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC))
	d := deployTool{t: t, f: f}
	d.as(world.Owner, http.MethodPost, "/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["deployment","deployment_status"]}`, http.StatusCreated)
	const file = "name: Ship\non: push\njobs: {ship: {runs-on: x, environment: {name: staging, url: '${{ steps.a.outputs.page }}'}, steps: [{id: a, run: ship}]}}\n"
	// push commits a file to rework-routes as alice, and is the job that the run it starts queues.
	push := func(path, text string) (job float64, sha string) {
		t.Helper()
		made := d.as(world.Alice, http.MethodPut, "/contents/"+path, fmt.Sprintf(`{"message":"Add %s","branch":"rework-routes","content":%q}`, path, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
		sha = fmt.Sprint(asObject(made["commit"])["sha"])
		runs, _ := d.as(world.Alice, http.MethodGet, "/actions/runs?head_sha="+sha, "", http.StatusOK)["workflow_runs"].([]any)
		if len(runs) != 1 {
			t.Fatalf("the runs of %s: %v", sha, runs)
		}
		jobs, _ := d.as(world.Alice, http.MethodGet, fmt.Sprintf("/actions/runs/%.0f/jobs", asObject(runs[0])["id"]), "", http.StatusOK)["jobs"].([]any)
		if len(jobs) != 1 || asObject(jobs[0])["status"] != "queued" {
			t.Fatalf("the jobs of %s: %v", sha, jobs)
		}
		return asObject(jobs[0])["id"].(float64), sha //nolint:forcetypeassert // a job has an ID
	}
	report := func(job float64, what string) {
		t.Helper()
		f.report(world.RepoAPI, int64(job), what)
	}
	statuses := func(deployment any) string {
		t.Helper()
		var list []map[string]any
		readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/deployments/%.0f/statuses", deployment), world.Token(world.Dana), ""), http.StatusOK, &list)
		got := make([]string, 0, len(list))
		for _, st := range list {
			got = append(got, fmt.Sprintf("%v by %v at %q", st["state"], asObject(st["creator"])["login"], st["environment_url"]))
			if !strings.Contains(fmt.Sprint(st["log_url"]), "https://github.com/acme/api/actions/runs/") || st["description"] != "" {
				t.Errorf("a job's status: %v", st)
			}
		}
		return strings.Join(got, ", ")
	}

	var job float64
	var sha string
	if got := d.heardOf(func() { job, sha = push(".github/workflows/ship.yml", file) }); strings.Join(got, ", ") != "deployment created staging of Ship" {
		t.Errorf("as the job is queued: %q", got)
	}
	var list []map[string]any
	readerDecode(t, f.do(http.MethodGet, "/repos/acme/api/deployments", world.Token(world.Dana), ""), http.StatusOK, &list)
	if len(list) != 1 {
		t.Fatalf("deployments: %v", list)
	}
	first := list[0]
	if first["ref"] != "rework-routes" || first["sha"] != sha || first["environment"] != "staging" || first["task"] != "deploy" || first["description"] != nil ||
		first["production_environment"] != false || asObject(first["creator"])["login"] != world.Alice || statuses(first["id"]) != "" {
		t.Errorf("the job's deployment: %v", first)
	}
	if got := d.heardOf(func() {
		report(job, `"status":"in_progress","runner":{"id":1,"name":"runner 1","group_id":1,"group_name":"Default"}`)
	}); strings.Join(got, ", ") != "deployment_status created staging of Ship in_progress" {
		t.Errorf("as the job starts: %q", got)
	}
	if got := statuses(first["id"]); got != `in_progress by alice at ""` {
		t.Errorf("while it runs: %s", got)
	}
	if got := d.heardOf(func() { report(job, `"conclusion":"success","environment_url":"https://staging.acme.test/1"`) }); strings.Join(got, ", ") != "deployment_status created staging of Ship success" {
		t.Errorf("as the job ends: %q", got)
	}
	// Its latest status alone is shown, as GitHub shows of a job whose environment has no protection.
	if got := statuses(first["id"]); got != `success by alice at "https://staging.acme.test/1"` {
		t.Errorf("once it is over: %s", got)
	}
	if got := d.active("staging"); got.ID != first["id"] || got.State != "ACTIVE" || got.URL != "https://staging.acme.test/1" {
		t.Errorf("staging: %+v", got)
	}

	// The next push deploys again, and leaves the first inactive.
	job, _ = push("notes.txt", "more\n")
	report(job, `"status":"in_progress","runner":{"id":1,"name":"runner 1","group_id":1,"group_name":"Default"}`)
	if got := d.heardOf(func() { report(job, `"conclusion":"success"`) }); strings.Join(got, ", ") != "deployment_status created staging of Ship success, deployment_status created staging of Ship inactive" {
		t.Errorf("as the second ends: %q", got)
	}
	if got := statuses(first["id"]); got != `inactive by alice at ""` { // by who deployed it, with its own job's page
		t.Errorf("the first, once another is deployed: %s", got)
	}
	if got := d.active("staging"); got.ID == first["id"] || got.State != "ACTIVE" {
		t.Errorf("staging after the second: %+v", got)
	}

	// A run that is deleted leaves its deployment, whose next status can't say which job it is of.
	run := asObject(d.as(world.Alice, http.MethodGet, fmt.Sprintf("/actions/jobs/%.0f", job), "", http.StatusOK))["run_id"]
	d.as(world.Owner, http.MethodDelete, fmt.Sprintf("/actions/runs/%.0f", run), "", http.StatusNoContent)
	job, _ = push("more.txt", "more\n")
	report(job, `"status":"in_progress","runner":{"id":1,"name":"runner 1","group_id":1,"group_name":"Default"}`)
	seq := f.twin.Status().Seq
	report(job, `"conclusion":"success"`)
	owed := owedAfter(t, f, seq)
	if len(owed) != 2 || owed[0].State != "owed" || owed[1].State != "withheld" || !strings.Contains(owed[1].Reason, "DP20") {
		t.Errorf("once the second's run is deleted: %q, %+v", names(owed), owed)
	}
}

// heardOf are the deliveries a step made of a job's deployments, each as "event action
// environment of workflow", and for a status its state: each names its run, and a
// status the job too.
func (d deployTool) heardOf(step func()) []string {
	d.t.Helper()
	seq := d.f.twin.Status().Seq
	step()
	owed := owedAfter(d.t, d.f, seq)
	got := make([]string, 0, len(owed))
	for _, delivery := range owed {
		body := decodeBody(d.t, delivery)
		dep, run := asObject(body["deployment"]), asObject(body["workflow_run"])
		line := fmt.Sprintf("%s %s %v of %v", delivery.Event, delivery.Action, dep["environment"], asObject(body["workflow"])["name"])
		if run["head_sha"] != dep["sha"] || asObject(body["sender"])["login"] != asObject(dep["creator"])["login"] {
			d.t.Errorf("%s: %s", line, delivery.Body)
		}
		if st := asObject(body["deployment_status"]); st != nil {
			line += fmt.Sprintf(" %v", st["state"])
			if job := asObject(body["check_run"]); !strings.HasSuffix(fmt.Sprint(st["log_url"]), fmt.Sprintf("/job/%.0f", job["id"])) {
				d.t.Errorf("%s: %s", line, delivery.Body)
			}
		}
		got = append(got, line)
	}
	return got
}

// TestConsumerApprovesADeployment is an ordinary client workflow over the real HTTP server
// (not a fidelity recording): a job deploys to an environment that has a required
// reviewer, as GitHub's documentation of reviewing deployments has it. The job waits, and
// its run with it; a tool asks what waits and who may approve; the one who pushed may
// not; the reviewer approves over REST, and the job is queued and runs. The deployment
// has a status for each step, and all of them are shown.
//
// Source: "Reviewing deployments",
// https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/review-deployments,
// and the three operations under
// https://docs.github.com/en/rest/actions/workflow-runs (believed, and for the statuses
// observed on a public repository: docs/domain-deployments.md#a-jobs-environment).
func TestConsumerApprovesADeployment(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	f := serveEvents(t, twintest.Base(t), time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC))
	d := deployTool{t: t, f: f}
	d.as(world.Owner, http.MethodPost, "/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["workflow_job","deployment_review"]}`, http.StatusCreated)
	bob := d.as(world.Owner, http.MethodGet, "/collaborators/bob/permission", "", http.StatusOK)
	env := d.as(world.Owner, http.MethodPut, "/environments/production", fmt.Sprintf(`{"reviewers":[{"type":"User","id":%.0f}]}`, asObject(bob["user"])["id"]), http.StatusOK)
	heard := func(step func()) string {
		t.Helper()
		seq := f.twin.Status().Seq
		step()
		owed := owedAfter(t, f, seq)
		got := make([]string, 0, len(owed))
		for _, delivery := range owed {
			got = append(got, strings.TrimSpace(delivery.Event+" "+delivery.Action+" "+delivery.State))
		}
		return strings.Join(got, ", ")
	}
	const file = "name: Ship\non: push\njobs: {ship: {runs-on: x, environment: production, steps: [{run: ship}]}}\n"
	var run, job map[string]any
	read := func() {
		t.Helper()
		runs, _ := d.as(world.Alice, http.MethodGet, "/actions/workflows/ship.yml/runs", "", http.StatusOK)["workflow_runs"].([]any)
		if len(runs) != 1 {
			t.Fatalf("runs: %v", runs)
		}
		run = asObject(runs[0])
		jobs, _ := d.as(world.Alice, http.MethodGet, fmt.Sprintf("/actions/runs/%.0f/jobs", run["id"]), "", http.StatusOK)["jobs"].([]any)
		job = asObject(jobs[0])
	}
	if got := heard(func() {
		d.as(world.Alice, http.MethodPut, "/contents/.github/workflows/ship.yml", fmt.Sprintf(`{"message":"Ship","branch":"rework-routes","content":%q}`, base64.StdEncoding.EncodeToString([]byte(file))), http.StatusCreated)
	}); got != "workflow_job waiting owed" {
		t.Errorf("as the job is made: %q", got)
	}
	if read(); run["status"] != "waiting" || job["status"] != "waiting" || job["started_at"] == nil {
		t.Errorf("the run is %v and its job %v", run["status"], job["status"])
	}
	pending := fmt.Sprintf("/repos/acme/api/actions/runs/%.0f/pending_deployments", run["id"])
	waits := func(login string) map[string]any {
		t.Helper()
		var list []map[string]any
		readerDecode(t, f.do(http.MethodGet, pending, world.Token(login), ""), http.StatusOK, &list)
		if len(list) != 1 {
			t.Fatalf("pending deployments as %s: %v", login, list)
		}
		return list[0]
	}
	asBob := waits(world.Bob)
	reviewers, _ := asBob["reviewers"].([]any)
	if asBob["current_user_can_approve"] != true || waits(world.Alice)["current_user_can_approve"] != false || waits(world.Dana)["current_user_can_approve"] != false ||
		asBob["wait_timer"] != float64(0) || asBob["wait_timer_started_at"] != nil || asObject(asBob["environment"])["id"] != env["id"] ||
		len(reviewers) != 1 || asObject(asObject(reviewers[0])["reviewer"])["login"] != world.Bob {
		t.Errorf("what waits: %v", asBob)
	}
	var list []map[string]any
	readerDecode(t, f.do(http.MethodGet, "/repos/acme/api/deployments", world.Token(world.Dana), ""), http.StatusOK, &list)
	if len(list) != 1 {
		t.Fatalf("deployments: %v", list)
	}
	states := func() string {
		t.Helper()
		var sts []map[string]any
		readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/deployments/%.0f/statuses", list[0]["id"]), world.Token(world.Dana), ""), http.StatusOK, &sts)
		got := make([]string, 0, len(sts))
		for _, st := range sts {
			got = append(got, fmt.Sprint(st["state"]))
		}
		return strings.Join(got, " ")
	}
	if got := states(); got != "waiting" {
		t.Errorf("while it waits: %s", got)
	}

	// Who pushed is no reviewer, and a runner can't take a job that waits.
	review := fmt.Sprintf(`{"environment_ids":[%.0f],"state":"approved","comment":"Ship it"}`, env["id"])
	if r := f.do(http.MethodPost, pending, world.Token(world.Alice), review); r.status != http.StatusNotImplemented {
		t.Errorf("a review by who may not: %d %s", r.status, r.body)
	}
	f.refuses(eventlog.By("github-actions[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: numberOf(job["id"]), Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 4, Name: "arm-4", GroupID: 1, GroupName: "Default"}}), "is waiting")
	var approved []map[string]any
	if got := heard(func() {
		readerDecode(t, f.do(http.MethodPost, pending, world.Token(world.Bob), review), http.StatusOK, &approved)
	}); got != "deployment_review approved withheld, workflow_job queued owed" {
		t.Errorf("as it is approved: %q", got)
	}
	if len(approved) != 1 || approved[0]["id"] != list[0]["id"] {
		t.Errorf("the review's answer: %v", approved)
	}
	if read(); run["status"] != "queued" || job["status"] != "queued" {
		t.Errorf("once approved the run is %v and its job %v", run["status"], job["status"])
	}
	var none []map[string]any
	readerDecode(t, f.do(http.MethodGet, pending, world.Token(world.Bob), ""), http.StatusOK, &none)
	var reviews []map[string]any
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/actions/runs/%.0f/approvals", run["id"]), world.Token(world.Dana), ""), http.StatusOK, &reviews)
	if len(none) != 0 || len(reviews) != 1 || reviews[0]["state"] != "approved" || reviews[0]["comment"] != "Ship it" || asObject(reviews[0]["user"])["login"] != world.Bob {
		t.Errorf("after the review: pending %v, reviews %v", none, reviews)
	}
	f.tell(eventlog.By("github-actions[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: numberOf(job["id"]), Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 4, Name: "arm-4", GroupID: 1, GroupName: "Default"}}))
	f.tell(eventlog.By("github-actions[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: numberOf(job["id"]), Conclusion: prdomain.ConclusionSuccess}))
	if got := states(); got != "success in_progress queued waiting" {
		t.Errorf("once it is over: %s", got)
	}
}
