package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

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
	f := serveEvents(t, world.BaseJSONL(), time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC))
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
		tell(t, f, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%.0f,%s}}`, job, what))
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
	checkWebhookReplay(t, f)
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
