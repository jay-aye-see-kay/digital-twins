package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReadsLogsWithGh drives the real CLI against a local twin: `gh run view
// --log` prints each line of a finished run under its job and step, and `--log-failed`
// those of the steps that failed, for a run, an attempt and a job. A job whose runner told
// its log whole is under UNKNOWN STEP, as gh has it for GitHub's jobs without files of
// their steps. `gh run rerun --debug` starts
// another attempt, whose log is the run's from then on. A run that goes on, and one whose
// logs were deleted, have none.
//
// Source: https://cli.github.com/manual/gh_run_view, and gh's own search of the archive
// (pkg/cmd/run/view/logs.go). Nothing is captured.
func TestConsumerReadsLogsWithGh(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "--seed-file", "../../internal/world/base.jsonl", "--clock-step", "0")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	g := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Alice})
	var main struct{ Object struct{ SHA string } }
	g.restJSON("/repos/"+world.RepoAPI+"/git/ref/heads/main", &main)
	g.tell(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: world.RepoAPI, Path: world.CIWorkflow, Name: "CI", Event: "push", SHA: main.Object.SHA, Branch: "main", Title: "Nightly", Jobs: prdomain.Plan{{Key: "test", Name: "unit / linux (1)", Labels: []string{"x"}}, {Key: "lint", Name: "lint", Labels: []string{"x"}}, {Key: "ship", Name: "ship", Labels: []string{"x"}, Needs: []string{"test"}}}}))
	var runs struct {
		WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
	}
	g.restJSON("/repos/"+world.RepoAPI+"/actions/runs", &runs)
	id := strconv.FormatInt(runs.WorkflowRuns[0].ID, 10)
	jobs := map[string]string{}
	for _, name := range []string{"unit / linux (1)", "lint"} {
		var list struct {
			Jobs []struct {
				ID   int64
				Name string
			}
		}
		g.restJSON("/repos/"+world.RepoAPI+"/actions/runs/"+id+"/jobs", &list)
		for _, j := range list.Jobs {
			if j.Name == name {
				jobs[name] = strconv.FormatInt(j.ID, 10)
			}
		}
	}
	report := func(job, members string) {
		t.Helper()
		g.postFixture("/__control/events", http.StatusOK, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":%q,"run":%s,"conclusion":"failure","runner":{"id":1,"name":"r","group_id":1,"group_name":"g"},%s}}`, world.RepoAPI, job, members))
	}
	in := func(args ...string) []string {
		return append(append([]string{"run", "view"}, args...), "-R", world.RepoAPI)
	}
	prints := func(lines string, args ...string) {
		t.Helper()
		ghCase{args: in(args...), check: func(g *ghViewer, out string) {
			var got []string
			for line := range strings.Lines(out) {
				// a job, a step, and a line with its time
				parts := strings.SplitN(strings.TrimSuffix(line, "\n"), "\t", 3)
				_, text, _ := strings.Cut(parts[2], "Z ")
				got = append(got, parts[0]+"|"+parts[1]+"|"+text)
			}
			equal(g, strings.Join(args, " "), strings.Join(got, "\n"), lines)
		}}.verify(g)
	}

	report(jobs["unit / linux (1)"], `"steps":[{"name":"Set up job","number":1,"status":"completed","conclusion":"success","log":"ready\n"},{"name":"Run go/test","number":2,"status":"completed","conclusion":"failure","log":"##[group]go test\n##[endgroup]\nFAIL\n"}]`)
	ghCase{args: in(id, "--log"), fails: "run " + id + " is still in progress; logs will be available when it is complete"}.verify(g)
	report(jobs["lint"], `"log":"2 issues\n"`)

	const setUp, failed, lint = "unit / linux (1)|Set up job|ready\n",
		"unit / linux (1)|Run go/test|##[group]go test\nunit / linux (1)|Run go/test|##[endgroup]\nunit / linux (1)|Run go/test|FAIL", "\nlint|UNKNOWN STEP|2 issues"
	prints(setUp+failed+lint, id, "--log")
	prints(failed+lint, id, "--log-failed")
	prints(failed, "--job", jobs["unit / linux (1)"], "--log-failed")
	prints(strings.TrimPrefix(lint, "\n"), "--job", jobs["lint"], "--log")

	// All of it is run again, later: gh keeps an archive by when its attempt started.
	g.postFixture("/__control/clock", http.StatusOK, `{"advance":"1m"}`)
	ghCase{args: []string{"run", "rerun", id, "--debug", "-R", world.RepoAPI}}.verify(g)
	prints(setUp+failed+lint, id, "--log", "--attempt", "1")
	var again struct {
		Jobs []struct {
			ID   int64
			Name string
		}
	}
	g.restJSON("/repos/"+world.RepoAPI+"/actions/runs/"+id+"/jobs", &again)
	for _, j := range again.Jobs {
		report(strconv.FormatInt(j.ID, 10), fmt.Sprintf(`"log":"##[debug]%s\n"`, j.Name))
	}
	const debugged = "unit / linux (1)|UNKNOWN STEP|##[debug]unit / linux (1)\nlint|UNKNOWN STEP|##[debug]lint"
	prints(debugged, id, "--log", "--attempt", "2")
	prints(debugged, id, "--log")

	g.tell(eventlog.By("alice", prdomain.WorkflowRunLogsDeleted{Repo: world.RepoAPI, Run: RAW(id)}))
	other := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Bob}) // whose gh has kept no archive
	ghCase{args: in(id, "--log"), fails: "failed to get run log: log not found"}.verify(other)
}
