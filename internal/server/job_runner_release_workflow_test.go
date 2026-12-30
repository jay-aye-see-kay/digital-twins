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

const opsReleases = `name: Release
on:
  push:
    tags: ['v*']
permissions:
  contents: read
env:
  RELEASES: ${{ github.api_url }}/repos/${{ github.repository }}/releases
jobs:
  denied:
    runs-on: ubuntu-latest
    steps:
      - env:
          GH_TOKEN: ${{ github.token }}
        run: |
          code=$(curl -s -o answer.json -w '%{http_code}' -H "Authorization: Bearer $GH_TOKEN" "$RELEASES" -d "{\"tag_name\":\"$GITHUB_REF_NAME\"}")
          test "$code" = 403 && grep -q 'Resource not accessible by integration' answer.json
  release:
    needs: denied
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - env:
          GH_TOKEN: ${{ github.token }}
        run: |
          curl -sf -H "Authorization: Bearer $GH_TOKEN" "$RELEASES" -d "{\"tag_name\":\"$GITHUB_REF_NAME\",\"name\":\"By a job\"}" > release.json
          echo binary > tool
          curl -sf -H "Authorization: Bearer $GH_TOKEN" -H 'Content-Type: application/octet-stream' --data-binary @tool \
            "$(jq -r .upload_url release.json | sed 's/{.*//')?name=tool" | jq -e '.state == "uploaded" and .size == 7'
`

const opsAnnounce = `name: Announce
on:
  release:
    types: [published, edited, deleted, released, prereleased]
jobs:
  say:
    runs-on: ubuntu-latest
    steps:
      - run: echo "heard $GITHUB_EVENT_NAME ${{ github.event.action }} of ${{ github.event.release.tag_name }} at $GITHUB_REF, a $GITHUB_REF_TYPE of $GITHUB_SHA, prerelease ${{ github.event.release.prerelease }}"
`

// TestReleasesAndWorkflows: a job releases with its own token, over REST, where its workflow
// gives it `contents: write`, and is refused where it has `read`. The release that a job
// makes starts no workflow on `release`, and one that a person makes, edits, publishes from
// a draft and deletes starts a run for each activity that the page has, for the release's
// commit as its tag, but for a draft, which starts none. The twin's runner runs them all.
// What a token may do, that its events start no runs, and the activities of `release` with
// their commit and ref are documented; which activities an edit is, is believed. Offline,
// no recording.
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#release
func TestReleasesAndWorkflows(t *testing.T) { //nolint:funlen // one repository, step by step
	t.Parallel()
	gittest.Require(t)
	for _, tool := range []string{"bash", "curl", "jq", "sed"} {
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
	git := func(args ...string) string { t.Helper(); return strings.TrimSpace(runGit(t, dir, args...)) }
	git("clone", "--quiet", "--branch", "main", strings.Replace(f.srv.URL, "://", "://x-access-token:"+alice+"@", 1)+"/"+world.RepoOps+".git", ".")
	for path, text := range map[string]string{".github/workflows/release.yml": opsReleases, ".github/workflows/announce.yml": opsAnnounce} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "--all")
	git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--message", "Release, and say so")
	sha := git("rev-parse", "HEAD")
	git("tag", "v1")
	git("push", "--quiet", "origin", "main", "v1")

	var said strings.Builder
	runner := &jobrunner.Runner{
		Twin: f.srv.URL, Name: "r-1", Labels: []string{"ubuntu-latest"}, Work: t.TempDir(), Environ: os.Environ(), HTTPSProxy: "http://127.0.0.1:9",
		Log: slog.New(slog.NewTextHandler(&said, nil)),
	}
	// heard runs what waits, and is what each run on `release` said, the oldest first, with
	// the runs that didn't pass.
	seen := 0
	heard := func() []string {
		t.Helper()
		if _, err := runner.RunWaiting(t.Context()); err != nil {
			t.Fatalf("%v:\n%s", err, &said)
		}
		var runs struct {
			WorkflowRuns []struct {
				ID                      int64
				Name, Event, Conclusion string
				HeadBranch              string `json:"head_branch"`
				HeadSHA                 string `json:"head_sha"`
				Actor                   struct{ Login string }
			} `json:"workflow_runs"`
		}
		readerDecode(t, f.do(http.MethodGet, ops+"/actions/runs?per_page=100", alice, ""), http.StatusOK, &runs)
		out := []string{}
		for _, r := range slices.Backward(runs.WorkflowRuns[:len(runs.WorkflowRuns)-seen]) {
			seen++
			if r.Conclusion != "success" {
				out = append(out, fmt.Sprintf("%s for %s: %s", r.Name, r.Event, r.Conclusion))
			}
			if r.Event != "release" {
				continue
			}
			var page struct{ Jobs []struct{ ID int64 } }
			readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", ops, r.ID), alice, ""), http.StatusOK, &page)
			log := f.do(http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", ops, page.Jobs[0].ID), alice, "").body
			_, line, _ := strings.Cut(log, "Z heard ")
			line, _, _ = strings.Cut(line, "\n")
			out = append(out, fmt.Sprintf("%s, by %s on %s at %s", line, r.Actor.Login, r.HeadBranch, r.HeadSHA))
		}
		return out
	}
	want := func(what string, lines ...string) {
		t.Helper()
		if got := heard(); !slices.Equal(got, lines) {
			t.Errorf("%s: %q, want %q\n%s", what, got, lines, &said)
		}
	}
	rest := func(method, path, body string, status int) (id int64) {
		t.Helper()
		var out struct{ ID int64 }
		r := f.do(method, ops+path, alice, body)
		if r.status != status {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
		if r.body != "" {
			readerDecode(t, r, status, &out)
		}
		return out.ID
	}

	// The job's own release: made, with its file, and no workflow is told of it.
	want("a tag pushed")
	var made struct {
		Name   string
		Author struct{ Login string }
		Assets []struct{ Name string }
	}
	readerDecode(t, f.do(http.MethodGet, ops+"/releases/tags/v1", alice, ""), http.StatusOK, &made)
	if made.Name != "By a job" || made.Author.Login != "github-actions[bot]" || len(made.Assets) != 1 || made.Assets[0].Name != "tool" {
		t.Errorf("the job's release is %+v", made)
	}

	// A person's releases, by each thing done to them.
	said2 := func(action, tag string, prerelease bool) string {
		return fmt.Sprintf("release %s of %s at refs/tags/%s, a tag of %s, prerelease %v, by alice on %s at %s", action, tag, tag, sha, prerelease, tag, sha)
	}
	second := rest(http.MethodPost, "/releases", `{"tag_name":"x2","prerelease":true}`, http.StatusCreated)
	want("a pre-release made", said2("published", "x2", true), said2("prereleased", "x2", true))
	rest(http.MethodPatch, fmt.Sprintf("/releases/%d", second), `{"prerelease":false}`, http.StatusOK)
	want("a pre-release that becomes a release", said2("edited", "x2", false), said2("released", "x2", false))
	draft := rest(http.MethodPost, "/releases", `{"tag_name":"x3","draft":true}`, http.StatusCreated)
	rest(http.MethodPatch, fmt.Sprintf("/releases/%d", draft), `{"name":"Third"}`, http.StatusOK)
	want("a draft made and edited")
	rest(http.MethodPatch, fmt.Sprintf("/releases/%d", draft), `{"draft":false}`, http.StatusOK)
	want("a draft published", said2("published", "x3", false), said2("released", "x3", false))
	rest(http.MethodDelete, fmt.Sprintf("/releases/%d", second), "", http.StatusNoContent)
	want("a release deleted", said2("deleted", "x2", false))

	if r := f.do(http.MethodGet, "/__control/actions", "", ""); !strings.Contains(r.body, `"not_started":[]`) {
		t.Errorf("runs are missing: %s", r.body)
	}
}
