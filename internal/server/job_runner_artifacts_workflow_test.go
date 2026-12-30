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
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/jobrunner"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const opsPipeline = `name: Pipeline
on:
  push:
    tags: ['p*']
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: mkdir -p dist/bin dist/.cache && echo binary > dist/bin/tool && echo notes > dist/NOTES.md && echo x > dist/.cache/x && echo log > build.log
      - id: up
        uses: actions/upload-artifact@v4
        with:
          name: dist
          path: dist/
          retention-days: 3
      - uses: actions/upload-artifact@v4
        with:
          name: logs
          path: |
            *.log
            dist/**/*.md
      - uses: actions/upload-artifact@v4
        with:
          name: nothing
          path: nowhere/
      - run: test -n "${{ steps.up.outputs.artifact-id }}" && test ${#DIGEST} = 64
        env:
          DIGEST: ${{ steps.up.outputs.artifact-digest }}
      - name: A name that is taken
        continue-on-error: true
        uses: actions/upload-artifact@v4
        with:
          name: dist
          path: build.log
  release:
    needs: build
    runs-on: ubuntu-latest
    steps:
      - uses: actions/download-artifact@v4
        with:
          name: dist
          path: out
      - run: test "$(cat out/bin/tool)" = binary && test -f out/NOTES.md && test ! -e out/.cache
      - id: all
        uses: actions/download-artifact@v4
        with:
          path: all
      - run: test -f all/dist/bin/tool && test -f all/logs/build.log && test -f all/logs/dist/NOTES.md && test "${{ steps.all.outputs.download-path }}" = "$PWD/all"
      - uses: actions/download-artifact@v4
        with:
          pattern: lo*
          merge-multiple: true
          path: merged
      - run: test -f merged/build.log && test ! -e merged/bin
      - name: Overwrite
        if: always()
        continue-on-error: true
        uses: actions/upload-artifact@v4
        with:
          path: out
          overwrite: true
      - uses: actions/download-artifact@v4
        with:
          name: missing
`

// TestRunnerPassesArtifacts: a job builds and leaves artifacts, and the job that needs it
// downloads them, by the twin's runner's own upload and download in place of GitHub's two
// actions, which speak to a service that no page describes. What the first job left is in
// GitHub's API as any artifact is. A name that is taken, an input that isn't done and an
// artifact that isn't there fail their step by name. The inputs and what they mean are the
// actions' own, read in their repositories; nothing is recorded. Offline.
// https://docs.github.com/en/actions/tutorials/store-and-share-data
func TestRunnerPassesArtifacts(t *testing.T) { //nolint:funlen // one run, step by step
	t.Parallel()
	gittest.Require(t)
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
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
	file := filepath.Join(dir, ".github", "workflows", "pipeline.yml")
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(opsPipeline), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "--all")
	git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--message", "Build, then release")
	git("tag", "p1")
	git("push", "--quiet", "origin", "main", "p1")

	var said strings.Builder
	runner := &jobrunner.Runner{
		Twin: f.srv.URL, Name: "r-1", Labels: []string{"ubuntu-latest"}, Work: t.TempDir(), Environ: os.Environ(), HTTPSProxy: "http://127.0.0.1:9",
		Log: slog.New(slog.NewTextHandler(&said, nil)),
	}
	if ran, err := runner.RunWaiting(t.Context()); err != nil || ran != 2 {
		t.Fatalf("it ran %d jobs (%v):\n%s", ran, err, &said)
	}
	var runs struct {
		WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
	}
	readerDecode(t, f.do(http.MethodGet, ops+"/actions/runs", alice, ""), http.StatusOK, &runs)
	run := runs.WorkflowRuns[0].ID
	var page struct {
		Jobs []struct {
			ID               int64
			Name, Conclusion string
			Steps            []struct{ Name, Conclusion string }
		}
	}
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", ops, run), alice, ""), http.StatusOK, &page)
	logs := map[string]string{}
	for _, j := range page.Jobs {
		var failed []string
		for _, s := range j.Steps {
			if s.Conclusion != "success" {
				failed = append(failed, s.Name+": "+s.Conclusion)
			}
		}
		want := map[string][]string{"build": nil, "release": {"Run actions/download-artifact@v4: failure"}}[j.Name]
		if !slices.Equal(failed, want) {
			t.Errorf("of %s, %q didn't pass, want %q", j.Name, failed, want)
		}
		logs[j.Name] = f.do(http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", ops, j.ID), alice, "").body
	}
	for job, lines := range map[string][]string{
		"build": {
			"The runner's own upload, in place of actions/upload-artifact@v4 (docs/actions-runner.md#uses)", "With the provided path, there will be 2 file(s) uploaded",
			"##[warning]No files were found with the provided path: nowhere/. No artifacts will be uploaded.",
			"##[error]the twin: the artifact `dist` isn't taken:",
		},
		"release": {
			"The runner's own download, in place of actions/download-artifact@v4 (docs/actions-runner.md#uses)", "Total of 2 artifact(s) downloaded",
			"##[error]not implemented by this runner: `overwrite: true` of actions/upload-artifact", "##[error]the workflow file: the run has no artifact `missing`",
		},
	} {
		for _, line := range lines {
			if !strings.Contains(logs[job], "Z "+line) {
				t.Errorf("the log of %s lacks %q:\n%s", job, line, logs[job])
			}
		}
	}

	// What was left is GitHub's to list, as any artifact.
	var left struct {
		Artifacts []struct {
			Name      string
			Size      int    `json:"size_in_bytes"`
			CreatedAt string `json:"created_at"`
			ExpiresAt string `json:"expires_at"`
		}
	}
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/artifacts", ops, run), alice, ""), http.StatusOK, &left)
	names := make([]string, 0, len(left.Artifacts))
	for _, a := range left.Artifacts {
		names = append(names, a.Name)
		made, _ := time.Parse(time.RFC3339, a.CreatedAt)
		ends, _ := time.Parse(time.RFC3339, a.ExpiresAt)
		if days := map[string]int{"dist": 3, "logs": 90}[a.Name]; a.Size == 0 || ends.Sub(made) != time.Duration(days)*24*time.Hour {
			t.Errorf("%s has %d bytes, from %s to %s, want %d days", a.Name, a.Size, a.CreatedAt, a.ExpiresAt, days)
		}
	}
	if want := []string{"logs", "dist"}; !slices.Equal(names, want) {
		t.Errorf("the run has the artifacts %q, want %q", names, want)
	}

	// What a runner is told of them, and isn't.
	for what, c := range map[string]struct {
		query string
		want  int
		says  string
	}{
		"the run's":        {fmt.Sprintf("?job=%d", page.Jobs[0].ID), http.StatusOK, `"name":"logs"`},
		"no job":           {"", http.StatusBadRequest, "?job=292"},
		"a job that isn't": {"?job=999999", http.StatusUnprocessableEntity, "job 999999"},
	} {
		if r := f.do(http.MethodGet, "/__control/actions/artifacts"+c.query, "", ""); r.status != c.want || !strings.Contains(r.body, c.says) {
			t.Errorf("%s: %d %s", what, r.status, r.body)
		}
	}
}
