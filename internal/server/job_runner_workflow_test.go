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
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/jobrunner"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const opsBuild = `name: Build
on:
  push:
    tags: ['v*']
env:
  PRODUCT: ops
defaults:
  run:
    working-directory: .
jobs:
  build:
    runs-on: ubuntu-latest
    env:
      VERSION: ${{ github.ref_name }}
    outputs:
      file: ${{ steps.pack.outputs.file }}
      notes: ${{ steps.pack.outputs.notes }}
    steps:
      - uses: actions/checkout@v4
      - name: Pack ${{ env.PRODUCT }}
        id: pack
        run: |
          test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
          test "$GITHUB_REF_TYPE/$GITHUB_REF" = tag/refs/tags/v1.0.0
          test "$GITHUB_REPOSITORY" = acme/ops && test "$GITHUB_ACTIONS$CI" = truetrue && test "$GITHUB_ACTION" = pack
          test "$GITHUB_JOB/$GITHUB_RUN_ATTEMPT/$GITHUB_EVENT_NAME" = build/1/push
          test "$PWD" = "$GITHUB_WORKSPACE" && test -d "$RUNNER_TEMP"
          grep -q '"ref":"refs/tags/v1.0.0"' "$GITHUB_EVENT_PATH"
          mkdir dist && tar czf "dist/$PRODUCT-$VERSION.tgz" notes.txt
          echo "file=$PRODUCT-$VERSION.tgz" >> "$GITHUB_OUTPUT"
          { echo 'notes<<EOF'; echo one; echo two; echo EOF; } >> "$GITHUB_OUTPUT"
          echo "BUILT=yes" >> "$GITHUB_ENV"
          mkdir "$RUNNER_TEMP/bin" && printf '#!/bin/sh\necho tool\n' > "$RUNNER_TEMP/bin/a-tool" && chmod +x "$RUNNER_TEMP/bin/a-tool"
          echo "$RUNNER_TEMP/bin" >> "$GITHUB_PATH"
          echo "::group::Packed"; ls dist; echo "::endgroup::"
      - id: flaky
        continue-on-error: true
        run: exit 3
      - if: steps.flaky.outcome == 'failure' && steps.flaky.conclusion == 'success' && env.BUILT == 'yes'
        shell: bash
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          test "$(a-tool)" = tool
          echo "::add-mask::hunter2" && echo "the password is hunter2"
          test "$GH_TOKEN" = "${{ github.token }}" && echo "the token is $GH_TOKEN"
          test "$(curl -s -H "Authorization: Bearer $GH_TOKEN" "$GITHUB_API_URL/repos/$GITHUB_REPOSITORY" | jq -r .full_name)" = acme/ops
      - if: failure()
        run: echo never
  verify:
    needs: build
    runs-on: ubuntu-latest
    permissions: {}
    steps:
      - env:
          NOTES: ${{ needs.build.outputs.notes }}
        run: test "${{ needs.build.outputs.file }}" = "ops-v1.0.0.tgz" && test "$NOTES" = "$(printf 'one\ntwo')"
      - uses: softprops/action-gh-release@v2
        with:
          files: dist/*
      - if: always()
        run: echo "after ${{ job.status }}"
      - run: echo skipped
      - if: ${{ !cancelled() }}
        env:
          KEY: ${{ secrets.DEPLOY_KEY }}
        run: test "$KEY" = open-sesame && test "${{ vars.REGION }}/${{ vars.NONE }}/${{ secrets.NONE }}" = "eu-west//" && echo "the key is $KEY"
      - if: ${{ !cancelled() }}
        run: echo "${{ secrets.SEALED }}"
  elsewhere:
    runs-on: [self-hosted, windows]
    steps:
      - run: echo never
`

// TestRunnerRunsTheSteps: the twin's runner, the program beside it, takes the jobs of a
// pushed tag's run and really runs their steps on this machine: a checkout with git and the
// job's token, scripts with GitHub's variables and environment files, a step that may fail,
// conditions, and outputs that the next job reads. What it doesn't run is refused by name,
// in the job's log, and fails the job: an action that the twin hasn't got, a secret that
// nobody can read. The repository's variables and secrets are the job's, a secret hidden in its log. A job for labels that it hasn't stays queued. What a runner does with a step
// is documented; the words of its log are remembered. Offline, no recording.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idsteps
func TestRunnerRunsTheSteps(t *testing.T) { //nolint:funlen,gocognit // one run, step by step
	t.Parallel()
	gittest.Require(t)
	for _, tool := range []string{"bash", "curl", "jq", "tar"} {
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
	for path, text := range map[string]string{".github/workflows/build.yml": opsBuild, "notes.txt": "Notes\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "--all")
	git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--message", "Build by tag")
	// A variable and two secrets of the repository, one of them that nobody can read.
	f.tell(eventlog.By("alice", orgdomain.ActionsVariableCreated{Repo: "acme/ops", Name: "REGION", Value: "eu-west"}),
		eventlog.By("alice", orgdomain.ActionsSecretSet{Repo: "acme/ops", Name: "DEPLOY_KEY", Value: "open-sesame"}),
		eventlog.By("alice", orgdomain.ActionsSecretSet{Repo: "acme/ops", Name: "SEALED", Sealed: true}))
	git("tag", "v1.0.0")
	git("push", "--quiet", "origin", "main", "v1.0.0")

	var said strings.Builder
	runner := &jobrunner.Runner{
		Twin: f.srv.URL, Name: "r-1", Labels: []string{"ubuntu-latest"}, Work: t.TempDir(), Environ: os.Environ(), HTTPSProxy: "http://127.0.0.1:9",
		Log: slog.New(slog.NewTextHandler(&said, nil)),
	}
	ran, err := runner.RunWaiting(t.Context())
	if err != nil || ran != 2 {
		t.Fatalf("it ran %d jobs (%v):\n%s", ran, err, &said)
	}

	var runs struct {
		WorkflowRuns []struct {
			ID                 int64
			Status, Conclusion string
		} `json:"workflow_runs"`
	}
	readerDecode(t, f.do(http.MethodGet, ops+"/actions/runs", alice, ""), http.StatusOK, &runs)
	if len(runs.WorkflowRuns) != 1 || runs.WorkflowRuns[0].Status != "queued" {
		t.Fatalf("the run is %+v: one job of it is for another runner", runs.WorkflowRuns)
	}
	var page struct {
		Jobs []struct {
			ID                       int64
			Name, Status, Conclusion string
			RunnerName               string `json:"runner_name"`
			Steps                    []struct{ Name, Conclusion string }
		}
	}
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", ops, runs.WorkflowRuns[0].ID), alice, ""), http.StatusOK, &page)
	logs := map[string]string{}
	for _, j := range page.Jobs {
		var steps []string
		for _, s := range j.Steps {
			steps = append(steps, s.Name+": "+s.Conclusion)
		}
		want := map[string][]string{
			"build": {
				"Set up job: success", "Run actions/checkout@v4: success", "Pack ops: success", "Run exit 3: success",
				`Run test "$(a-tool)" = tool: success`, "Run echo never: skipped", "Complete job: success",
			},
			"verify": {
				"Set up job: success", `Run test "${{ needs.build.outputs.file }}" = "ops-v1.0.0.tgz" && test "$NOTES" = "$(printf 'one\ntwo')": success`, "Run softprops/action-gh-release@v2: failure",
				"Run echo \"after ${{ job.status }}\": success", "Run echo skipped: skipped", `Run test "$KEY" = open-sesame && test "${{ vars.REGION }}/${{ vars.NONE }}/${{ secrets.NONE }}" = "eu-west//" && echo "the key is $KEY": success`,
				`Run echo "${{ secrets.SEALED }}": failure`, "Complete job: success",
			},
			"elsewhere": nil,
		}[j.Name]
		if !slices.Equal(steps, want) {
			t.Errorf("the steps of %s are %q, want %q", j.Name, steps, want)
		}
		state := map[string]string{"build": "completed success r-1", "verify": "completed failure r-1", "elsewhere": "queued  "}[j.Name]
		if got := j.Status + " " + j.Conclusion + " " + j.RunnerName; got != state {
			t.Errorf("%s is %q, want %q", j.Name, got, state)
		}
		if j.Status != "completed" {
			continue
		}
		r := f.do(http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", ops, j.ID), alice, "") // which follows the link
		if r.status != http.StatusOK {
			t.Fatalf("the logs of %s: %d %s", j.Name, r.status, r.body)
		}
		logs[j.Name] = r.body
	}
	for job, lines := range map[string][]string{
		"build": {
			"##[group]GITHUB_TOKEN Permissions", "contents: read", "The runner's own checkout, in place of actions/checkout@v4 (docs/actions-runner.md#uses)", "[command]git init --quiet .",
			"##[group]Run test \"$(git rev-parse HEAD)\" = \"$GITHUB_SHA\"", "shell: bash -e {0}", "  VERSION: v1.0.0", "##[group]Packed", "ops-v1.0.0.tgz", "##[endgroup]",
			"##[error]Process completed with exit code 3.", "shell: bash --noprofile --norc -eo pipefail {0}", "the token is ***", "the password is ***", "  GH_TOKEN: ***",
		},
		"verify": {
			"##[error]not implemented by this runner: the twin has no such action `softprops/action-gh-release@v2`. A runner of GitHub's fetches an action from GitHub", "after failure",
			"the key is ***", "  KEY: ***",
			"##[error]not implemented by this runner: an expression of the script: value-unknown: the twin doesn't know `secrets.SEALED`",
		},
	} {
		for _, line := range lines {
			if !strings.Contains(logs[job], "Z "+line) {
				t.Errorf("the log of %s lacks %q:\n%s", job, line, logs[job])
			}
		}
	}
	if strings.Contains(logs["verify"], "open-sesame") {
		t.Errorf("the log of verify has a secret:\n%s", logs["verify"])
	}
	if strings.Contains(logs["build"], "ghs_") || strings.Contains(logs["build"], "never") || strings.Contains(logs["build"], "hunter2\n") {
		t.Errorf("the log of build has its token, or a step that was skipped:\n%s", logs["build"])
	}
	if again, err := runner.RunWaiting(t.Context()); err != nil || again != 0 {
		t.Errorf("it ran %d more (%v)", again, err)
	}
}
