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

// opsActions are the files of a repository with a workflow that uses three actions of its
// own: a composite one by its path, and a JavaScript one and one of an image by the
// repository and a ref.
func opsActions() map[string]string { //nolint:funlen // files, as they are written
	return map[string]string{
		".github/workflows/actions.yml": `name: Actions
on:
  push:
    tags: ['a*']
jobs:
  use:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - id: greet
        uses: ./.github/actions/greet
        with:
          who: World
        env:
          PUNCTUATION: "!"
      - run: test "${{ steps.greet.outputs.greeting }}" = "Hello, World!"
      - name: Stamp it
        id: stamp
        uses: acme/ops/tools/stamp@a1
        with:
          text: stamped
          extra: more
      - run: test "${{ steps.stamp.outputs.stamped }}" = "STAMPED" && test "$STAMP" = on
      - uses: acme/ops/tools/image@a1
      - uses: acme/nothing@v1
        if: always()
`,
		".github/actions/greet/action.yml": `name: Greet
inputs:
  who:
    required: true
  greeting:
    default: Hello
  unused:
    required: true
outputs:
  greeting:
    value: ${{ steps.say.outputs.text }}
runs:
  using: composite
  steps:
    - id: say
      shell: bash
      run: |
        test -f "$GITHUB_ACTION_PATH/action.yml" && test "${{ github.action_path }}" = "$GITHUB_ACTION_PATH"
        echo "text=${{ inputs.greeting }}, ${{ inputs.who }}$PUNCTUATION" >> "$GITHUB_OUTPUT"
    - if: failure()
      shell: bash
      run: echo never
    - uses: ./.github/actions/inner
`,
		".github/actions/inner/action.yml": "name: Inner\nruns:\n  using: composite\n  steps:\n    - shell: sh\n      run: echo \"inner of $GITHUB_ACTION_PATH\"\n",
		"tools/stamp/action.yml":           "name: Stamp\ninputs:\n  text:\n    required: true\nruns:\n  using: node24\n  main: main.js\n  post: post.js\n",
		"tools/stamp/main.js": `const fs = require('fs');
fs.appendFileSync(process.env.GITHUB_OUTPUT, 'stamped=' + process.env.INPUT_TEXT.toUpperCase() + '\n');
fs.appendFileSync(process.env.GITHUB_ENV, 'STAMP=on\n');
fs.appendFileSync(process.env.GITHUB_STATE, 'began=yes\n');
console.log('::notice::stamping ' + process.env.INPUT_EXTRA + ' for ' + process.env.GITHUB_ACTION_REPOSITORY);
`,
		"tools/stamp/post.js":    "if (process.env.STATE_began !== 'yes') process.exit(1);\nconsole.log('cleaned up after ' + process.env.GITHUB_JOB);\n",
		"tools/image/action.yml": "name: Image\nruns:\n  using: docker\n  image: Dockerfile\n",
	}
}

// TestRunnerUsesActions: the twin's runner fetches the actions that a step uses as GitHub's
// runner does, from the workspace or as an archive of a repository of the twin's with the
// job's token, and runs them by their action.yml: a composite action's steps, with its
// inputs, its own steps and its outputs, and a JavaScript action's main and post with node.
// An action that runs by an image, and one whose repository the twin hasn't got, fail their
// step by name. What an action's metadata means is documented; that it is fetched from the
// twin is the runner's own. Offline, no recording.
// https://docs.github.com/en/actions/reference/workflows-and-actions/metadata-syntax
func TestRunnerUsesActions(t *testing.T) { //nolint:funlen // one run, step by step
	t.Parallel()
	gittest.Require(t)
	for _, tool := range []string{"bash", "node"} {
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
	for path, text := range opsActions() {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "--all")
	git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--message", "Use actions")
	git("tag", "a1")
	git("push", "--quiet", "origin", "main", "a1")

	var said strings.Builder
	runner := &jobrunner.Runner{
		Twin: f.srv.URL, Name: "r-1", Labels: []string{"ubuntu-latest"}, Work: t.TempDir(), Environ: os.Environ(), HTTPSProxy: "http://127.0.0.1:9",
		Log: slog.New(slog.NewTextHandler(&said, nil)),
	}
	if ran, err := runner.RunWaiting(t.Context()); err != nil || ran != 1 {
		t.Fatalf("it ran %d jobs (%v):\n%s", ran, err, &said)
	}
	var runs struct {
		WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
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
	steps := make([]string, 0, len(page.Jobs[0].Steps))
	for _, s := range page.Jobs[0].Steps {
		steps = append(steps, s.Name+": "+s.Conclusion)
	}
	want := []string{
		"Set up job: success", "Run actions/checkout@v4: success", "Run ./.github/actions/greet: success",
		`Run test "${{ steps.greet.outputs.greeting }}" = "Hello, World!": success`, "Stamp it: success",
		`Run test "${{ steps.stamp.outputs.stamped }}" = "STAMPED" && test "$STAMP" = on: success`,
		"Run acme/ops/tools/image@a1: failure", "Run acme/nothing@v1: failure", "Post Stamp it: success", "Complete job: success",
	}
	if !slices.Equal(steps, want) || page.Jobs[0].Conclusion != "failure" {
		t.Errorf("the job is %s, its steps %q, want %q", page.Jobs[0].Conclusion, steps, want)
	}
	log := f.do(http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", ops, page.Jobs[0].ID), alice, "").body
	for _, line := range []string{
		"##[group]Run ./.github/actions/greet", "  who: World", "inner of ", "##[notice]stamping more for acme/ops", "##[warning]Unexpected input(s) 'extra'",
		"acme/ops/tools/stamp@a1, by the machine's own node, where GitHub's runner has node24", "cleaned up after use",
		"##[error]not implemented by this runner: `acme/ops/tools/image@a1`, an action that runs by `docker`: composite, node20 and node24 are run",
		"##[error]not implemented by this runner: the twin has no such action `acme/nothing@v1`. A runner of GitHub's fetches an action from GitHub, and this one from the twin: push a copy of acme/nothing to the twin, public, with the ref v1",
	} {
		if !strings.Contains(log, "Z "+line) {
			t.Errorf("the log lacks %q:\n%s", line, log)
		}
	}
	if strings.Contains(log, "never") {
		t.Errorf("a step of the composite action ran that was to be skipped:\n%s", log)
	}
}
