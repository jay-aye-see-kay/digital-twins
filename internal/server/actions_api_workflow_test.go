package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ciJob and ciRun are what an analytics backend keeps of a job and of its run.
type ciJob struct {
	ID          int64
	Name        string
	Status      string
	Conclusion  *string
	CreatedAt   time.Time  `json:"created_at"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Labels      []string
	RunnerName  *string `json:"runner_name"`
	RunnerGroup *string `json:"runner_group_name"`
	RunURL      string  `json:"run_url"`
	Attempt     int     `json:"run_attempt"`
	Steps       []struct {
		Name        string
		Conclusion  *string
		StartedAt   *time.Time `json:"started_at"`
		CompletedAt *time.Time `json:"completed_at"`
	}
}

type ciRun struct {
	ID           int64
	Status       string
	Conclusion   *string
	Event        string
	Number       int                    `json:"run_number"`
	Actor        struct{ Login string } `json:"triggering_actor"`
	StartedAt    time.Time              `json:"run_started_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
	WorkflowURL  string                 `json:"workflow_url"`
	PullRequests []struct{ Number int } `json:"pull_requests"`
}

// TestConsumerMeasuresARun: a backend that keeps CI's times starts from the checks of
// a pull request's head, and follows each job's links to its run and its workflow. It
// learns how long a job waited for a runner and ran, on what, which step took the
// time, how the run ended and for which pull request. Offline and believed:
// https://docs.github.com/en/rest/actions/workflow-jobs
func TestConsumerMeasuresARun(t *testing.T) { //nolint:funlen // one run, step by step
	t.Parallel()
	c := newLifecycleClient(t)
	get := func(url string, into any) {
		t.Helper()
		readerDecode(t, c.do(http.MethodGet, strings.TrimPrefix(url, c.srv.URL), ""), http.StatusOK, into)
	}
	wait := func(d string) {
		t.Helper()
		c.object(c.do(http.MethodPost, "/__control/clock", fmt.Sprintf(`{"advance":%q}`, d)), http.StatusOK)
	}
	var pr struct{ Head struct{ SHA string } }
	get("/repos/"+world.RepoAPI+"/pulls/11", &pr)
	c.object(c.do(http.MethodPut, "/repos/"+world.RepoAPI+"/contents/measured.txt", `{"branch":"rework-routes","message":"Measure","content":"Y2kK"}`), http.StatusCreated)
	get("/repos/"+world.RepoAPI+"/pulls/11", &pr)
	head := pr.Head.SHA
	tellEvent(c, world.Alice, "workflow_run_requested", map[string]any{
		"repo": world.RepoAPI, "path": world.CIWorkflow, "name": "CI", "event": "pull_request", "sha": head, "branch": "rework-routes", "title": "Measure",
		"jobs": []any{
			map[string]any{"key": "build", "name": "build", "labels": []string{"self-hosted", "arm64"}},
			map[string]any{"key": "deploy", "name": "deploy", "needs": []string{"build"}, "labels": []string{"ubuntu-latest"}},
		},
	})
	job := func(name string) (ciJob, ciRun) {
		t.Helper()
		var j ciJob
		var r ciRun
		get(fmt.Sprintf("/repos/%s/actions/jobs/%d", world.RepoAPI, actionsJobID(c, head, name)), &j)
		get(j.RunURL, &r)
		return j, r
	}

	j, r := job("build")
	if j.Status != "queued" || j.RunnerName != nil || !j.StartedAt.Equal(j.CreatedAt) || j.CompletedAt != nil || r.Status != "queued" || r.Conclusion != nil {
		t.Errorf("queued: %+v of %+v", j, r)
	}
	wait("90s")
	runner := map[string]any{"id": 4, "name": "arm-4", "group_id": 1, "group_name": "Default"}
	playActions(c, map[string]any{"repo": world.RepoAPI, "run": j.ID, "status": "in_progress", "runner": runner})
	if _, r = job("build"); r.Status != "in_progress" {
		t.Errorf("the run of a running job: %+v", r)
	}
	wait("10m")
	started := j.CreatedAt.Add(2 * time.Minute)
	playActions(c, map[string]any{"repo": world.RepoAPI, "run": j.ID, "conclusion": "failure", "steps": []any{
		map[string]any{"number": 1, "name": "checkout", "status": "completed", "conclusion": "success", "started_at": started, "completed_at": started.Add(5 * time.Second)},
		map[string]any{"number": 2, "name": "make", "status": "completed", "conclusion": "failure", "started_at": started.Add(5 * time.Second), "completed_at": started.Add(8 * time.Minute)},
	}})

	j, r = job("build")
	if waited, ran := j.StartedAt.Sub(j.CreatedAt).Round(time.Minute), j.CompletedAt.Sub(j.StartedAt).Round(time.Minute); waited != 2*time.Minute || ran != 10*time.Minute {
		t.Errorf("waited %s and ran %s: %+v", waited, ran, j)
	}
	if *j.Conclusion != "failure" || *j.RunnerName != "arm-4" || *j.RunnerGroup != "Default" || strings.Join(j.Labels, ",") != "self-hosted,arm64" || j.Attempt != 1 {
		t.Errorf("the job: %+v", j)
	}
	if len(j.Steps) != 2 || *j.Steps[1].Conclusion != "failure" || j.Steps[1].CompletedAt.Sub(*j.Steps[1].StartedAt) != 7*time.Minute+55*time.Second {
		t.Errorf("its steps: %+v", j.Steps)
	}
	deploy, _ := job("deploy")
	if *deploy.Conclusion != "skipped" || deploy.RunnerName != nil || !deploy.CompletedAt.Equal(deploy.CreatedAt) || deploy.CreatedAt.Before(*j.CompletedAt) || len(deploy.Steps) != 0 {
		t.Errorf("the job that needed it: %+v", deploy)
	}
	if r.Status != "completed" || *r.Conclusion != "failure" || r.Event != "pull_request" || r.Number != 3 || r.Actor.Login != world.Alice ||
		len(r.PullRequests) != 1 || r.PullRequests[0].Number != 11 || r.UpdatedAt.Before(*j.CompletedAt) || !r.StartedAt.Before(j.StartedAt) {
		t.Errorf("the run: %+v", r)
	}
	var byID, byFile struct {
		ID         int64
		Name, Path string
	}
	get(r.WorkflowURL, &byID)
	get("/repos/"+world.RepoAPI+"/actions/workflows/ci.yml", &byFile)
	if byID != byFile || byID.Name != "CI" || byID.Path != world.CIWorkflow {
		t.Errorf("the workflow: %+v by ID, %+v by its file", byID, byFile)
	}
}
