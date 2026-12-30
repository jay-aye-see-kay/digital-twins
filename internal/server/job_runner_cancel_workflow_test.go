package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/jobrunner"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A step that cancels its own run, as somebody who can write, and then goes on.
const cancelsItself = `curl -s -o /dev/null -X POST -H "Authorization: Bearer $A_WRITER" "$GITHUB_API_URL/repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/cancel"`

const opsStopped = `name: Stopped
on:
  push:
    tags: ['k*']
jobs:
  long:
    runs-on: ubuntu-latest
    steps:
      - name: Work
        run: |
          ` + cancelsItself + `
          exec sleep 60
      - run: echo never
      - name: Clean up
        if: always()
        run: echo "cleaned up, the job is ${{ job.status }}"
      - if: cancelled()
        run: echo it was cancelled
      - if: failure()
        run: echo never
`

const opsSpared = `name: Spared
on:
  push:
    tags: ['s*']
jobs:
  long:
    runs-on: ubuntu-latest
    steps:
      - name: Work
        if: always()
        run: |
          ` + cancelsItself + `
          echo survived
      - run: echo never
`

// TestRunnerStopsACancelledJob: a run is cancelled while the twin's runner has its job. The
// step that runs is interrupted, those after it are skipped but for the ones whose `if`
// holds even so, and the job and its run end cancelled. A running step whose own `if` holds
// though the run is cancelled goes on to its end. The steps are in the API as each starts.
// What a runner does with a cancel is documented; the line it writes is remembered. Offline,
// no recording.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-cancellation
func TestRunnerStopsACancelledJob(t *testing.T) { //nolint:funlen // two runs, step by step
	t.Parallel()
	gittest.Require(t)
	for _, tool := range []string{"bash", "curl", "sleep"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	clk, err := clock.NewStep(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	f := serveTwin(t, "", twintest.Base(t), twin.Config{Clock: clk}, WithGitDir(t.TempDir()))
	const ops = "/repos/" + world.RepoOps
	alice := world.Token(world.Alice)
	dir := t.TempDir()
	git := func(args ...string) { t.Helper(); runGit(t, dir, args...) }
	git("clone", "--quiet", "--branch", "main", strings.Replace(f.srv.URL, "://", "://x-access-token:"+alice+"@", 1)+"/"+world.RepoOps+".git", ".")
	for path, text := range map[string]string{".github/workflows/stopped.yml": opsStopped, ".github/workflows/spared.yml": opsSpared} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "--all")
	git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--message", "Stop a job")
	git("push", "--quiet", "origin", "main")

	var said strings.Builder
	runner := &jobrunner.Runner{
		Twin: f.srv.URL, Name: "r-1", Labels: []string{"ubuntu-latest"}, Work: t.TempDir(), HTTPSProxy: "http://127.0.0.1:9",
		Environ: append(os.Environ(), "A_WRITER="+alice), Log: slog.New(slog.NewTextHandler(&said, nil)),
	}
	ranFor := func(tag string) (conclusion string, steps []string, log string) {
		t.Helper()
		git("tag", tag)
		git("push", "--quiet", "origin", tag)
		if ran, err := runner.RunWaiting(t.Context()); err != nil || ran != 1 {
			t.Fatalf("it ran %d jobs (%v):\n%s", ran, err, &said)
		}
		var runs struct {
			WorkflowRuns []struct {
				ID         int64
				Conclusion string
			} `json:"workflow_runs"`
		}
		readerDecode(t, f.do(http.MethodGet, ops+"/actions/runs", alice, ""), http.StatusOK, &runs)
		var page struct {
			Jobs []struct {
				ID         int64
				Conclusion string
				Steps      []struct{ Name, Conclusion string }
			}
		}
		readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", ops, runs.WorkflowRuns[0].ID), alice, ""), http.StatusOK, &page)
		for _, s := range page.Jobs[0].Steps {
			steps = append(steps, s.Name+": "+s.Conclusion)
		}
		log = f.do(http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", ops, page.Jobs[0].ID), alice, "").body
		return runs.WorkflowRuns[0].Conclusion + ", its job " + page.Jobs[0].Conclusion, steps, log
	}

	conclusion, steps, log := ranFor("k1")
	want := []string{
		"Set up job: success", "Work: cancelled", "Run echo never: skipped", "Clean up: success", "Run echo it was cancelled: success",
		"Run echo never: skipped", "Complete job: success",
	}
	if conclusion != "cancelled, its job cancelled" || !slices.Equal(steps, want) {
		t.Errorf("the run is %s, with the steps %q, want %q\n%s", conclusion, steps, want, &said)
	}
	for _, line := range []string{"##[error]The operation was canceled.", "cleaned up, the job is cancelled", "it was cancelled"} {
		if !strings.Contains(log, "Z "+line+"\n") {
			t.Errorf("the log lacks %q:\n%s", line, log)
		}
	}

	conclusion, steps, log = ranFor("s1")
	want = []string{"Set up job: success", "Work: success", "Run echo never: skipped", "Complete job: success"}
	if conclusion != "cancelled, its job cancelled" || !slices.Equal(steps, want) || !strings.Contains(log, "Z survived\n") {
		t.Errorf("the run is %s, with the steps %q, want %q\n%s", conclusion, steps, want, log)
	}

	// Each step was told as it started: the log has a report for each.
	n := 0
	for _, ev := range f.wrote("check_run_updated") {
		if p, ok := ev.Payload.(prdomain.CheckRunUpdated); ok && len(p.Steps) > 0 && p.Steps[len(p.Steps)-1].Status == prdomain.CheckInProgress {
			n++
		}
	}
	if n != 7 {
		t.Errorf("%d reports have a step in progress, want one for each step that was begun, 7", n)
	}
}
