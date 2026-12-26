package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRunsActionsWithGh drives the real CLI against a local twin: `gh run
// cancel` stops a run nobody has reported on, after which `gh run list` has it cancelled
// and a second cancel is refused; `--force` stops the job that runs always() too; `gh
// run delete` takes the runs out of the list; and `gh workflow disable` and `enable` turn
// their workflow off, by its name, and on, by its file.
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

	state := func(want string) ghCase {
		return ghCase{args: in("workflow", "list", "--all"), check: func(g *ghViewer, out string) { wantGhOutput(g, out, "CI", want) }}
	}
	ghCase{args: in("workflow", "disable", "CI")}.verify(g)
	state("disabled_manually").verify(g)
	ghCase{args: in("workflow", "enable", "ci.yml")}.verify(g)
	state("active").verify(g)
}
