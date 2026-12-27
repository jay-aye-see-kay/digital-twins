package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRunsActionsWithGh drives the real CLI against a local twin: `gh run
// cancel` stops a run nobody has reported on, after which `gh run list` has it cancelled
// and a second cancel is refused; `--force` stops the job that runs always() too; `gh
// run delete` takes the runs out of the list; and `gh workflow disable` and `enable` turn
// their workflow off, by its name, and on, by its file. `gh run rerun` runs a run again
// (rerunsWithGh).
//
// Source: https://cli.github.com/manual/gh_run_cancel, gh_run_delete and
// gh_workflow_disable beside it. Nothing is captured.
func TestConsumerRunsActionsWithGh(t *testing.T) {
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "-seed-file", "../../internal/world/base.jsonl", "-clock", "manual")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	g := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Alice})
	var main struct{ Object struct{ SHA string } }
	g.restJSON("/repos/"+world.RepoAPI+"/git/ref/heads/main", &main)
	run := func(jobs string) string {
		t.Helper()
		g.postFixture("/_twin/events", http.StatusOK, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":%q,"path":%q,"name":"CI","event":"push","sha":%q,"branch":"main","title":"Nightly","jobs":[%s]}}`,
			world.RepoAPI, world.CIWorkflow, main.Object.SHA, jobs))
		var runs struct {
			WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
		}
		g.restJSON("/repos/"+world.RepoAPI+"/actions/runs", &runs)
		return strconv.FormatInt(runs.WorkflowRuns[0].ID, 10)
	}
	in := func(args ...string) []string { return append(args, "-R", world.RepoAPI) }
	latest := func(want string) {
		t.Helper()
		ghCase{args: in("run", "list", "--limit", "1", "--json", "status,conclusion"), check: func(g *ghViewer, out string) {
			got := decode[[]ghRun](g, out)
			equal(g, "the latest run", strings.TrimSpace(got[0].Status+" "+got[0].Conclusion), want)
		}}.verify(g)
	}
	const build, report = `{"key":"build","name":"build","labels":["ubuntu-latest"]}`, `{"key":"report","name":"report","labels":["ubuntu-latest"],"when":"always"}`

	id := run(build)
	ghCase{args: in("run", "cancel", id)}.verify(g)
	latest("completed cancelled")
	ghCase{args: in("run", "cancel", id), fails: "Cannot cancel a workflow run that is completed"}.verify(g)

	id = run(build + "," + report)
	ghCase{args: in("run", "cancel", id)}.verify(g)
	latest("queued")
	ghCase{args: in("run", "cancel", id, "--force")}.verify(g)
	latest("completed cancelled")

	ghCase{args: in("run", "delete", id)}.verify(g)
	ghCase{args: in("run", "delete", id), fails: "could not find any workflow run with ID"}.verify(g)
	ghCase{args: in("run", "list", "--json", "databaseId"), check: func(g *ghViewer, out string) {
		if strings.Contains(out, id) {
			g.t.Errorf("run %s, deleted, is listed: %s", id, out)
		}
	}}.verify(g)

	rerunsWithGh(g, run(build+","+`{"key":"ship","name":"ship","labels":["ubuntu-latest"],"needs":["build"]}`), in, latest)

	state := func(want string) ghCase {
		return ghCase{args: in("workflow", "list", "--all"), check: func(g *ghViewer, out string) { wantGhOutput(g, out, "CI", want) }}
	}
	ghCase{args: in("workflow", "disable", "CI")}.verify(g)
	state("disabled_manually").verify(g)
	ghCase{args: in("workflow", "enable", "ci.yml")}.verify(g)
	state("active").verify(g)
}

// rerunsWithGh runs a run of a build and a ship that needs it again, all of it, the jobs
// that failed and one job, and is told why it can't. Source:
// https://cli.github.com/manual/gh_run_rerun
func rerunsWithGh(g *ghViewer, id string, in func(...string) []string, latest func(string)) {
	g.t.Helper()
	path := "/repos/" + world.RepoAPI + "/actions/runs/" + id
	job := func(name string) string {
		g.t.Helper()
		var list struct {
			Jobs []struct {
				ID   int64
				Name string
			}
		}
		g.restJSON(path+"/jobs", &list)
		for _, j := range list.Jobs {
			if j.Name == name {
				return strconv.FormatInt(j.ID, 10)
			}
		}
		g.t.Fatalf("no job %s", name)
		return ""
	}
	ends := func(name, conclusion string) {
		g.t.Helper()
		g.postFixture("/_twin/events", http.StatusOK, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":%q,"run":%s,"conclusion":%q,"runner":{"id":1,"name":"GitHub Actions 1","group_id":0,"group_name":"GitHub Actions"}}}`,
			world.RepoAPI, job(name), conclusion))
	}
	attempt := func(want int, args ...string) {
		g.t.Helper()
		ghCase{args: in(append([]string{"run", "view", id, "--json", "attempt,jobs"}, args...)...), check: func(g *ghViewer, out string) {
			if got := decode[ghRun](g, out); got.Attempt != want || len(got.Jobs) == 0 {
				g.t.Errorf("gh shows attempt %d with %d jobs, want %d", got.Attempt, len(got.Jobs), want)
			}
		}}.verify(g)
	}
	ghCase{args: in("run", "rerun", id), fails: "cannot be rerun"}.verify(g)
	ends("build", "failure")
	latest("completed failure")
	ghCase{args: in("run", "rerun", id, "--failed")}.verify(g)
	latest("queued")
	ends("build", "success")
	ends("ship", "success")
	latest("completed success")
	attempt(2)
	attempt(1, "--attempt", "1")
	ghCase{args: in("run", "rerun", id, "--failed"), fails: "cannot be rerun"}.verify(g)
	ghCase{args: in("run", "rerun", "--job", job("ship"))}.verify(g)
	latest("queued")
	ends("ship", "success")
	ghCase{args: in("run", "rerun", id)}.verify(g)
	latest("queued")
	attempt(4)
	ghCase{args: in("run", "cancel", id, "--force")}.verify(g)
}

// TestConsumerDispatchesWithGh drives the real CLI against a local twin: `gh workflow run`
// starts a workflow by its name, its file and its ID, with fields and with JSON, on the
// default branch and on another, and prints where the run is; and says why it can't.
//
// Source: https://cli.github.com/manual/gh_workflow_run. Nothing is captured.
func TestConsumerDispatchesWithGh(t *testing.T) { //nolint:funlen // one repository, command by command
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "-seed-file", "../../internal/world/base.jsonl", "-clock", "manual")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	g := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Alice})
	const file = `name: Greet
run-name: ${{ inputs.greeting }}, ${{ inputs.name }}${{ inputs.loud && '!' || '' }}
on:
  workflow_dispatch:
    inputs:
      name: {required: true}
      greeting: {type: choice, options: [hello, bye], default: hello}
      loud: {type: boolean}
jobs: {greet: {runs-on: ubuntu-latest, steps: [{run: make}]}}
`
	for path, text := range map[string]string{"greet.yml": file, "push.yml": "name: Push\non: push\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n"} {
		g.postFixture("/_twin/events", http.StatusOK, fmt.Sprintf(`{"actor":"owen","type":"file_committed","payload":{"repo":%q,"branch":"main","path":%q,"message":"Add","content_base64":%q}}`,
			world.RepoAPI, ".github/workflows/"+path, base64.StdEncoding.EncodeToString([]byte(text))))
	}
	var main struct{ Object struct{ SHA string } }
	g.restJSON("/repos/"+world.RepoAPI+"/git/ref/heads/main", &main)
	g.postFixture("/_twin/events", http.StatusOK, fmt.Sprintf(`{"actor":"alice","type":"ref_created","payload":{"repo":%q,"ref":"refs/heads/greetings","sha":%q}}`, world.RepoAPI, main.Object.SHA))
	var workflow struct{ ID int64 }
	g.restJSON("/repos/"+world.RepoAPI+"/actions/workflows/greet.yml", &workflow)
	g.stdin = `{"name":"json","greeting":"bye","loud":"true"}` // for --json, which reads it
	in := func(args ...string) []string {
		return append(append([]string{"workflow", "run"}, args...), "-R", world.RepoAPI)
	}
	for _, c := range []struct {
		args          []string
		title, branch string
	}{
		{[]string{"Greet", "-f", "name=mona"}, "hello, mona", "main"},
		{[]string{"greet.yml", "-f", "name=mona", "-F", "greeting=bye", "-f", "loud=true"}, "bye, mona!", "main"},
		{[]string{"greet.yml", "--json"}, "bye, json!", "main"},
		{[]string{strconv.FormatInt(workflow.ID, 10), "-f", "name=hubot", "--ref", "greetings"}, "hello, hubot", "greetings"},
	} {
		ghCase{args: in(c.args...), check: func(g *ghViewer, out string) {
			ghCase{args: []string{"run", "list", "-R", world.RepoAPI, "--limit", "1", "--json", "databaseId,displayTitle,event,headBranch,status,url,workflowName"}, check: func(g *ghViewer, list string) {
				got := decode[[]struct {
					DatabaseID                                                 int64
					DisplayTitle, Event, HeadBranch, Status, URL, WorkflowName string
				}](g, list)[0]
				if got.DisplayTitle != c.title || got.HeadBranch != c.branch || got.Event != "workflow_dispatch" || got.Status != "queued" || got.WorkflowName != "Greet" {
					g.t.Errorf("gh workflow run %v started %+v", c.args, got)
				}
				if url := strings.TrimSpace(out); url != got.URL {
					g.t.Errorf("gh workflow run %v prints %q, and the run is at %s", c.args, url, got.URL)
				}
			}}.verify(g)
		}}.verify(g)
	}
	ghCase{args: in("greet.yml"), fails: "Required input 'name' not provided"}.verify(g)
	ghCase{args: in("greet.yml", "-f", "name=x", "-f", "nam=x"), fails: `Unexpected inputs provided: ["nam"]`}.verify(g)
	ghCase{args: in("greet.yml", "-f", "name=x", "--ref", "nope"), fails: "No ref found for: nope"}.verify(g)
	ghCase{args: in("push.yml"), fails: "Workflow does not have 'workflow_dispatch' trigger"}.verify(g)
	ghCase{args: in("none.yml"), fails: "workflow none.yml not found on the default branch"}.verify(g)
	ghCase{args: []string{"workflow", "disable", "greet.yml", "-R", world.RepoAPI}}.verify(g)
	ghCase{args: in("Greet", "-f", "name=x"), fails: "could not find any workflows named Greet"}.verify(g)
	ghCase{args: in("greet.yml", "-f", "name=x"), fails: "Cannot trigger a 'workflow_dispatch' on a disabled workflow"}.verify(g)
}

// TestConsumerWatchesARunWithGh: `gh run watch` on a run that nobody plays the runner of ends
// once the harness has set a rule, on a wall clock, with the exit status of the run's end; and
// `gh run view --log-failed` prints the log the rule left. Source:
// https://cli.github.com/manual/gh_run_watch. Nothing is captured.
func TestConsumerWatchesARunWithGh(t *testing.T) {
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "-seed-file", "../../internal/world/base.jsonl", "-clock", "wall")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	g := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Alice})
	var main struct{ Object struct{ SHA string } }
	g.restJSON("/repos/"+world.RepoAPI+"/git/ref/heads/main", &main)
	g.postFixture(control.RunnersPath, http.StatusOK, `{"name":"ship","run_for":1,"outcome":{"conclusion":"failure","steps":[{"name":"Set up job","log":"ready\n"},{"name":"Run make ship","conclusion":"failure","log":"##[error]no space left\n"}]}}`)
	g.postFixture(control.RunnersPath, http.StatusOK, `{"start_after":1,"run_for":1,"outcome":{"conclusion":"success","steps":[{"name":"Set up job","log":""}]}}`)
	g.postFixture("/_twin/events", http.StatusOK, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":%q,"path":%q,"name":"CI","event":"push","sha":%q,"branch":"main","title":"Ship",`+
		`"jobs":[{"key":"build","name":"build","labels":["ubuntu-latest"]},{"key":"ship","name":"ship","labels":["ubuntu-latest"],"needs":["build"]}]}}`,
		world.RepoAPI, world.CIWorkflow, main.Object.SHA))
	var runs struct {
		WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
	}
	g.restJSON("/repos/"+world.RepoAPI+"/actions/runs", &runs)
	id := strconv.FormatInt(runs.WorkflowRuns[0].ID, 10)
	in := func(args ...string) []string { return append(args, "-R", world.RepoAPI) }
	ghCase{args: in("run", "watch", id, "--interval", "1"), check: func(g *ghViewer, out string) {
		wantGhOutput(g, out, "* build (ID ", "✓ build in 1s", "X ship in 1s", "X Run make ship")
	}}.verify(g)
	ghCase{args: in("run", "watch", id, "--exit-status"), fails: "has already completed with 'failure'"}.verify(g)
	ghCase{args: in("run", "view", id, "--log-failed"), check: func(g *ghViewer, out string) {
		wantGhOutput(g, out, "ship\tRun make ship\t", "Z ##[error]no space left")
	}}.verify(g)
}
