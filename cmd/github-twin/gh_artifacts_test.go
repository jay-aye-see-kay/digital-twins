package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerDownloadsArtifactsWithGh drives the real CLI against a local twin: `gh run
// view` names what a finished run left, and `gh run download` has it on disk: all of a run,
// each in a folder of its name, one by its name, some by a pattern, and one of any run. Of
// two attempts' it takes the newest. One that has expired is named as such and isn't had.
//
// Source: https://cli.github.com/manual/gh_run_download, and gh's own code, which takes the
// first of each name in GitHub's list (pkg/cmd/run/download/download.go). Nothing is
// captured.
func TestConsumerDownloadsArtifactsWithGh(t *testing.T) { //nolint:funlen // one story, step by step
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
	g.tell(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: world.RepoAPI, Path: world.CIWorkflow, Name: "CI", Event: "push", SHA: main.Object.SHA, Branch: "main", Title: "Nightly", Jobs: prdomain.Plan{{Key: "test", Name: "test", Labels: []string{"x"}}}}))
	var runs struct {
		WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
	}
	g.restJSON("/repos/"+world.RepoAPI+"/actions/runs", &runs)
	id := strconv.FormatInt(runs.WorkflowRuns[0].ID, 10)
	report := func(artifacts string) {
		t.Helper()
		var list struct{ Jobs []struct{ ID int64 } }
		g.restJSON("/repos/"+world.RepoAPI+"/actions/runs/"+id+"/jobs", &list)
		if len(list.Jobs) == 0 {
			t.Fatal("the run has no jobs")
		}
		g.postFixture("/__control/events", http.StatusOK, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":%q,"run":%d,"conclusion":"failure","runner":{"id":1,"name":"r","group_id":1,"group_name":"g"},"artifacts":[%s]}}`,
			world.RepoAPI, list.Jobs[0].ID, artifacts))
	}
	// downloads runs gh run download into a new directory, and wants these files there.
	downloads := func(want string, args ...string) {
		t.Helper()
		dir := t.TempDir()
		ghCase{args: append([]string{"run", "download", "-R", world.RepoAPI, "-D", dir}, args...), check: func(g *ghViewer, _ string) {
			var got []string
			for _, path := range []string{"*", "*/*", "*/*/*"} {
				files, err := filepath.Glob(filepath.Join(dir, path))
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range files {
					if text, err := os.ReadFile(f); err == nil { //nolint:gosec // G304: the test's own directory
						got = append(got, strings.TrimPrefix(f, dir+"/")+"="+strings.TrimSpace(string(text)))
					}
				}
			}
			slices.Sort(got)
			equal(g, strings.Join(args, " "), strings.Join(got, " "), want)
		}}.verify(g)
	}
	artifactsOf := func(want string) {
		t.Helper()
		ghCase{args: []string{"run", "view", id, "-R", world.RepoAPI}, check: func(g *ghViewer, out string) {
			_, list, _ := strings.Cut(out, "ARTIFACTS\n")
			list, _, _ = strings.Cut(list, "\n\n")
			equal(g, "the artifacts of gh run view", list, want)
		}}.verify(g)
	}

	report(`{"name":"junit","files":{"junit.xml":"one"}},{"name":"junit-slow","files":{"junit.xml":"slow"},"retention_days":1},{"name":"site","files":{"css/a.css":"a","index.html":"i"}}`)
	artifactsOf("site\njunit-slow\njunit")
	downloads("junit-slow/junit.xml=slow junit/junit.xml=one site/css/a.css=a site/index.html=i", id)
	downloads("junit.xml=one", id, "-n", "junit")
	downloads("junit-slow/junit.xml=slow junit/junit.xml=one", id, "-p", "junit*")

	ghCase{args: []string{"run", "rerun", id, "-R", world.RepoAPI}}.verify(g)
	report(`{"name":"junit","files":{"junit.xml":"two"}}`)
	downloads("junit.xml=two", id, "-n", "junit")
	downloads("css/a.css=a index.html=i", "-n", "site") // of any run

	g.postFixture("/__control/clock", http.StatusOK, `{"advance":"24h"}`)
	artifactsOf("junit\nsite\njunit-slow (expired)\njunit")
	ghCase{args: []string{"run", "download", id, "-n", "junit-slow", "-R", world.RepoAPI}, fails: "no artifact matches any of the names or patterns provided"}.verify(g)
	ghCase{args: []string{"run", "delete", id, "-R", world.RepoAPI}}.verify(g)
	ghCase{args: []string{"run", "download", "-n", "site", "-R", world.RepoAPI}, fails: "no artifact matches any of the names or patterns provided"}.verify(g)
}
