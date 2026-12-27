package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const opsRelease = `name: Release
on:
  push:
    tags: ['v*']
permissions:
  contents: read
jobs:
  build:
    strategy:
      matrix:
        os: [linux, darwin]
    runs-on: ubuntu-latest
    outputs:
      file: ${{ steps.pack.outputs.file }}
    steps:
      - id: pack
        run: echo "file=ops-${{ matrix.os }}.tgz" >> "$GITHUB_OUTPUT"
  release:
    needs: build
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - run: gh release create "$GITHUB_REF_NAME" --generate-notes
`

type handedJob struct {
	Job, Key, Name, Status, Repository any
	Labels                             []string
	TimeoutMinutes                     int `json:"timeout_minutes"`
	Run                                struct{ ID, Number, Attempt int64 }
	Workflow                           struct{ Path, SHA, Text string }
	Contexts                           json.RawMessage
	Unknown                            []string
}

// TestJobIsHandedToARunner: a tag pushed with git starts the run of a workflow for tags,
// and whoever plays a runner is handed each job as GitHub hands one: the workflow file, and
// the contexts that GitHub works out, with what the twin doesn't know of them named. That
// the twin gives them at /_twin/actions/job is its own way (docs/actions.md#handing-a-job-to-a-runner);
// what `github` has for a tag is documented. Offline, no recording.
// https://docs.github.com/en/actions/reference/workflows-and-actions/contexts#github-context
func TestJobIsHandedToARunner(t *testing.T) { //nolint:funlen,gocognit // one run, step by step
	t.Parallel()
	gittest.Require(t)
	clk, err := clock.NewStep(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	f := serveTwin(t, "", world.BaseJSONL(), twin.Config{Clock: clk}, WithGitDir(t.TempDir()))
	const ops = "/repos/" + world.RepoOps
	alice := world.Token(world.Alice)
	dir := t.TempDir()
	git := func(args ...string) string { t.Helper(); return strings.TrimSpace(runGit(t, dir, args...)) }
	git("clone", "--quiet", "--branch", "main", strings.Replace(f.srv.URL, "://", "://x-access-token:"+alice+"@", 1)+"/"+world.RepoOps+".git", ".")
	path := filepath.Join(dir, ".github", "workflows", "release.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(opsRelease), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "--all")
	git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--message", "Release by tag")
	sha := git("rev-parse", "HEAD")
	git("push", "--quiet", "origin", "main")
	var runs struct {
		TotalCount   int `json:"total_count"`
		WorkflowRuns []struct {
			ID            int64
			Event, Status string
			HeadBranch    string `json:"head_branch"`
			HeadSHA       string `json:"head_sha"`
		} `json:"workflow_runs"`
	}
	readerDecode(t, f.do(http.MethodGet, ops+"/actions/runs", alice, ""), http.StatusOK, &runs)
	if runs.TotalCount != 0 {
		t.Fatalf("a push of a branch started %+v, of a workflow for tags alone", runs.WorkflowRuns)
	}
	git("tag", "v1.2.0")
	git("push", "--quiet", "origin", "v1.2.0")
	readerDecode(t, f.do(http.MethodGet, ops+"/actions/runs", alice, ""), http.StatusOK, &runs)
	if runs.TotalCount != 1 || runs.WorkflowRuns[0].Event != "push" || runs.WorkflowRuns[0].HeadBranch != "v1.2.0" || runs.WorkflowRuns[0].HeadSHA != sha {
		t.Fatalf("the tag's push started %+v", runs.WorkflowRuns)
	}
	run := runs.WorkflowRuns[0].ID
	jobs := func() map[string]int64 {
		t.Helper()
		var page struct {
			Jobs []struct {
				ID   int64
				Name string
			}
		}
		readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", ops, run), alice, ""), http.StatusOK, &page)
		out := map[string]int64{}
		for _, j := range page.Jobs {
			out[j.Name] = j.ID
		}
		return out
	}
	handed := func(job int64) (handedJob, workflowplan.Scope) {
		t.Helper()
		var h handedJob
		var said string
		twintest.WantNothingAppended(t, f.twin, func() {
			r := f.do(http.MethodGet, fmt.Sprintf("/_twin/actions/job?job=%d", job), "", "")
			said = r.body
			readerDecode(t, r, http.StatusOK, &h)
		})
		contexts, ok := workflowplan.Retold(string(h.Contexts), h.Unknown)
		if !ok {
			t.Fatalf("the contexts aren't read back: %s", said)
		}
		scope := workflowplan.Scope{Contexts: map[string]workflowplan.Value{}}
		for _, name := range []string{"github", "inputs", "needs", "matrix", "strategy"} {
			scope.Contexts[name] = contexts.Property(name)
		}
		return h, scope
	}
	is := func(s workflowplan.Scope, expression, want string) {
		t.Helper()
		if got, why := s.Text(expression); why != nil || got != want {
			t.Errorf("%s is %q (%v), want %q", expression, got, why, want)
		}
	}
	unknown := func(s workflowplan.Scope, expression string) {
		t.Helper()
		if got, why := s.Text(expression); why == nil {
			t.Errorf("%s is %q, which the twin can't know", expression, got)
		}
	}

	ids := jobs()
	h, s := handed(ids["build (darwin)"])
	if h.Key != "build" || h.Name != "build (darwin)" || h.Status != "queued" || h.Repository != world.RepoOps || !slices.Equal(h.Labels, []string{"ubuntu-latest"}) ||
		h.TimeoutMinutes != 360 || h.Run.ID != run || h.Run.Number != 1 || h.Run.Attempt != 1 ||
		h.Workflow.Path != ".github/workflows/release.yml" || h.Workflow.SHA != sha || h.Workflow.Text != opsRelease {
		t.Errorf("handed %+v", h)
	}
	for expression, want := range map[string]string{
		"${{ github.ref }}": "refs/tags/v1.2.0", "${{ github.ref_name }}": "v1.2.0", "${{ github.ref_type }}": "tag", "${{ github.sha }}": sha,
		"${{ github.event_name }}": "push", "${{ github.repository }}": world.RepoOps, "${{ github.actor }}": world.Alice,
		"${{ github.triggering_actor }}": world.Alice, "${{ github.run_attempt }}": "1", "${{ github.run_number }}": "1",
		"${{ github.run_id }}": strconv.FormatInt(run, 10), "${{ github.job }}": "build", "${{ github.workflow }}": "Release",
		"${{ github.workflow_ref }}": world.RepoOps + "/.github/workflows/release.yml@refs/tags/v1.2.0",
		"${{ github.event.ref }}":    "refs/tags/v1.2.0", "${{ github.event.created }}": "true", "${{ github.event.head_commit.id }}": sha,
		"${{ github.event.head_commit.message }}": "Release by tag", "${{ github.event.repository.full_name }}": world.RepoOps,
		"${{ github.head_ref }}": "", "${{ matrix.os }}": "darwin", "${{ strategy.job-index }}": "1", "${{ strategy.job-total }}": "2",
		"${{ strategy.fail-fast }}": "true", "${{ toJSON(needs) }}": "{}", "${{ toJSON(inputs) }}": "{}",
	} {
		is(s, expression, want)
	}
	for _, expression := range []string{"${{ github.token }}", "${{ github.event.compare }}", "${{ github.api_url }}", "${{ github.event.repository.html_url }}"} {
		unknown(s, expression)
	}

	// The builds end, one with an output and one that nobody tells of its own.
	bot := func(job int64, more string) {
		t.Helper()
		tell(t, f, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":%q,"run":%d,%s}}`, world.RepoOps, job, more))
	}
	runner := `"runner":{"id":1,"name":"r-1","group_id":1,"group_name":"Default"}`
	bot(ids["build (linux)"], `"status":"in_progress",`+runner)
	bot(ids["build (linux)"], `"conclusion":"success","outputs":{"file":"ops-linux.tgz"}`)
	bot(ids["build (darwin)"], `"status":"in_progress",`+runner)
	bot(ids["build (darwin)"], `"conclusion":"success","outputs":{"file":"ops-darwin.tgz"}`)
	ids = jobs()
	h, s = handed(ids["release"])
	if h.Key != "release" || h.Status != "queued" {
		t.Errorf("handed %+v", h)
	}
	is(s, "${{ needs.build.result }}", "success")
	is(s, "${{ needs.build.outputs.file }}", "ops-darwin.tgz")
	is(s, "${{ matrix.os }}", "")
	unknown(s, "${{ strategy.job-total }}")
	bot(ids["release"], `"status":"in_progress",`+runner)
	if h, _ = handed(ids["release"]); h.Status != "in_progress" {
		t.Errorf("handed %+v", h)
	}

	// A saved log hands the same: the twin works the contexts out again as it loads.
	before, err := f.twin.JobHandOff(t.Context(), ids["release"])
	if err != nil {
		t.Fatal(err)
	}
	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	again, err := clock.NewStep(clk.Now(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := twintest.Seeded(twin.Config{Clock: again, Rand: rng.New(1)}, []byte(saved))
	if err != nil {
		t.Fatal(err)
	}
	after, err := loaded.JobHandOff(t.Context(), ids["release"])
	if err := errors.Join(err, loaded.Close()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("a saved log hands %+v, and the twin that saved it %+v", after, before)
	}

	// What isn't handed.
	twintest.WantNothingAppended(t, f.twin, func() {
		for what, c := range map[string]struct {
			query string
			want  int
			says  string
		}{
			"no job":           {"", http.StatusBadRequest, "?job=292"},
			"a word":           {"?job=build", http.StatusBadRequest, "?job=292"},
			"a job and more":   {fmt.Sprintf("?job=%d&run=1", ids["release"]), http.StatusBadRequest, "?job=292"},
			"a job that isn't": {"?job=999999", http.StatusUnprocessableEntity, "job 999999"},
		} {
			if r := f.do(http.MethodGet, "/_twin/actions/job"+c.query, "", ""); r.status != c.want || !strings.Contains(r.body, c.says) {
				t.Errorf("%s: %d %s", what, r.status, r.body)
			}
		}
	})

	// A run that somebody told, with its plan: nobody worked its contexts out.
	tell(t, f, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":%q,"path":".github/workflows/told.yml","name":"Told","event":"push","sha":%q,"branch":"main","title":"Told","jobs":[{"key":"a","name":"a","labels":["x"]}]}}`, world.RepoOps, sha))
	readerDecode(t, f.do(http.MethodGet, ops+"/actions/runs", alice, ""), http.StatusOK, &runs)
	run = runs.WorkflowRuns[0].ID
	twintest.WantNothingAppended(t, f.twin, func() {
		r := f.do(http.MethodGet, fmt.Sprintf("/_twin/actions/job?job=%d", jobs()["a"]), "", "")
		if r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "didn't start the run from a workflow file") {
			t.Errorf("a told run's job: %d %s", r.status, r.body)
		}
	})
}
