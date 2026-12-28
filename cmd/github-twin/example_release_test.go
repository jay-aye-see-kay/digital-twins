package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// startRunner builds cmd/github-runner and runs it beside a twin, a process of its own,
// until it says that it is ready. stop interrupts it, and is everything it logged.
func startRunner(t *testing.T, api string) (stop func() string) {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "github-runner")
	const runner = "github.com/jay-aye-see-kay/digital-twins/cmd/github-runner"
	testinput.Built(t, runner)
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, runner).CombinedOutput(); err != nil { //nolint:gosec // G204: this repository's own command
		t.Fatalf("%v: %s", err, out)
	}
	cmd := exec.CommandContext(t.Context(), binary, "-twin", api, "-labels", "ubuntu-latest", "-work", t.TempDir()) //nolint:gosec // G204: what was just built
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	lines := bufio.NewReader(io.TeeReader(stderr, &log))
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			_ = cmd.Wait()
			t.Fatalf("the runner ended before it was ready: %v\n%s", err, &log)
		}
		if strings.Contains(line, "msg=ready") {
			break
		}
	}
	return func() string {
		t.Helper()
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, lines); err != nil {
			t.Error(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("the runner ended with %v", err)
		}
		return log.String()
	}
}

// TestTagPushReleases is examples/release as a developer has it: the real command on a
// wall clock, github-runner a process of its own beside it, and nothing else. A person
// pushes a tag with git. The twin starts the run of the workflow for tags, the runner
// checks the tag's commit out with the job's token, builds, and makes the release with gh
// and its files, and the run ends well. An App that listens hears of each of it. Nobody
// tells the twin of a run, a job, a step or a release. Offline and believed, no recording:
// https://docs.github.com/en/repositories/releasing-projects-on-github/automatically-generated-release-notes
func TestTagPushReleases(t *testing.T) { //nolint:funlen // one tag, step by step
	t.Parallel()
	gittest.Require(t)
	ghTools(t)
	testinput.Files(t, "../../examples/release")
	app := &reviewer{t: t, queue: make(chan event, 10)}
	hook := httptest.NewServer(app)
	defer hook.Close()
	addr, _, stopTwin := runInBackground(t, "-seed-file", reviewerSeed(t, hook.URL+"/webhook"), "-clock", "wall", "-blob-dir", t.TempDir())
	api := "http://" + addr
	app.api = api
	ledger := api + "/repos/" + world.RepoLedger
	alice := world.Token(world.Alice)

	// The App may read Actions, and listens for what a release by a tag sends.
	permissions := `{"actions":"read","checks":"write","contents":"write","issues":"read","metadata":"read","pull_requests":"write"}`
	request(t, http.MethodPost, api+"/_twin/events", "", strings.Join([]string{
		`{"actor":"owen","type":"app_permissions_changed","payload":{"app":"reviewer","permissions":` + permissions + `}}`,
		`{"actor":"owen","type":"app_installation_changed","payload":{"app":"reviewer","org":"acme","repository_selection":"selected","repositories":["ledger"],"permissions":` + permissions + `}}`,
		`{"actor":"owen","type":"app_webhook_changed","payload":{"app":"reviewer","events":["create","push","release","workflow_job","workflow_run"]}}`,
	}, "\n"), http.StatusOK, nil)
	stopRunner := startRunner(t, api)

	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // G204: the test's own git, against its own twin
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0",
			"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("clone", "--quiet", "http://x-access-token:"+alice+"@"+addr+"/"+world.RepoLedger+".git", ".")
	for from, to := range map[string]string{"release.yml": ".github/workflows/release.yml", "hello.sh": "hello.sh"} {
		data, err := os.ReadFile(filepath.Join("../../examples/release", from)) //nolint:gosec // G304: the example's own files
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, to)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, to), data, 0o755); err != nil { //nolint:gosec // G306: a script of the example
			t.Fatal(err)
		}
	}
	git("add", "--all")
	git("commit", "--quiet", "--message", "Release by a tag")
	git("tag", "v1.2.0")

	var status struct{ Seq int64 }
	request(t, http.MethodGet, api+"/_twin/status", "", "", http.StatusOK, &status)
	git("push", "--quiet", "origin", "main", "v1.2.0")

	// The run ends by itself: wait for its job's reports, with no sleep.
	type run struct {
		ID                 int64
		Event, Status      string
		Conclusion         string
		HeadBranch         string `json:"head_branch"`
		Actor              struct{ Login string }
		Path, DisplayTitle string
	}
	var runs struct {
		WorkflowRuns []run `json:"workflow_runs"`
	}
	for after := status.Seq; ; {
		var came struct{ Event struct{ Seq int64 } }
		request(t, http.MethodPost, api+"/_twin/webhooks/wait", "", fmt.Sprintf(`{"until":{"type":"check_run_updated","after":%d},"timeout":120}`, after), http.StatusOK, &came)
		request(t, http.MethodGet, ledger+"/actions/runs", alice, "", http.StatusOK, &runs)
		if t.Failed() || len(runs.WorkflowRuns) == 1 && runs.WorkflowRuns[0].Status == "completed" {
			break
		}
		after = came.Event.Seq
	}
	if t.Failed() {
		t.FailNow()
	}
	got := runs.WorkflowRuns[0]
	if got.Event != "push" || got.Conclusion != "success" || got.HeadBranch != "v1.2.0" || got.Actor.Login != world.Alice || got.Path != ".github/workflows/release.yml" {
		t.Errorf("the run is %+v", got)
	}
	var jobs struct {
		Jobs []struct {
			ID         int64
			Conclusion string
			RunnerName string `json:"runner_name"`
			Steps      []struct{ Name, Conclusion string }
		}
	}
	request(t, http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", ledger, got.ID), alice, "", http.StatusOK, &jobs)
	steps := make([]string, 0, len(jobs.Jobs[0].Steps))
	for _, s := range jobs.Jobs[0].Steps {
		steps = append(steps, s.Name+": "+s.Conclusion)
	}
	if want := []string{"Set up job: success", "Run actions/checkout@v4: success", "Build: success", "Release: success", "Complete job: success"}; !slices.Equal(steps, want) {
		t.Errorf("the steps are %q, want %q", steps, want)
	}
	wantRelease(t, ledger, alice)

	request(t, http.MethodPost, api+"/_twin/webhooks/wait", "", `{"settled":true,"timeout":60}`, http.StatusOK, nil)
	app.mu.Lock()
	heard := slices.Clone(app.heard)
	app.mu.Unlock()
	// gh saves a draft, uploads the files and publishes it: created, then published and released.
	for _, want := range []string{"push", "create", "workflow_run requested", "workflow_job queued", "workflow_job in_progress", "release created", "release published", "release released", "workflow_job completed", "workflow_run completed"} {
		if !slices.Contains(heard, want) {
			t.Errorf("the App didn't hear %q, of %q", want, heard)
		}
	}
	if said := stopRunner(); strings.Contains(said, "level=ERROR") || !strings.Contains(said, "name=Release outcome=success") { // it may be stopped before it says that the job ended
		t.Errorf("the runner logged\n%s", said)
	}
	if err := stopTwin(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
}

// wantRelease checks the release that the job made, and that its files are what was built.
func wantRelease(t *testing.T, ledger, token string) {
	t.Helper()
	var release struct {
		TagName string `json:"tag_name"`
		Name    string
		Body    string
		Draft   bool
		Author  struct{ Login string }
		Assets  []struct {
			Name string
			Size int
			URL  string
		}
	}
	request(t, http.MethodGet, ledger+"/releases/tags/v1.2.0", token, "", http.StatusOK, &release)
	names := make([]string, 0, len(release.Assets))
	for _, a := range release.Assets {
		names = append(names, a.Name)
	}
	slices.Sort(names) // gh uploads them together
	// The title is the one given, and the notes are generated: a first release's, of a
	// repository whose merged pull requests, if any, are named before the link.
	if release.Name != "Hello v1.2.0" || !strings.HasSuffix(release.Body, "**Full Changelog**: https://github.com/"+world.RepoLedger+"/commits/v1.2.0") {
		t.Errorf("the release is called %q, with the notes\n%s", release.Name, release.Body)
	}
	if release.TagName != "v1.2.0" || release.Draft || release.Author.Login != "github-actions[bot]" || !slices.Equal(names, []string{"hello-v1.2.0.tar.gz", "hello.sh"}) {
		t.Errorf("the release is %+v", release)
	}
}
