package rest

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// ciFile is a workflow file with a name, and a line of its own.
func ciFile(name, more string) string {
	return "name: " + name + "\non: push\njobs: {build: {runs-on: ubuntu-latest, steps: [{run: make}]}}\n" + more
}

// filesWorld has acme/api, whose main has nothing but what a test puts there, and whose files
// start no runs, which bring workflows of their own: a test tells of those it wants.
type filesWorld struct {
	*fixture

	t *testing.T
}

func newFilesWorld(t *testing.T) filesWorld {
	t.Helper()
	w := story.New(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "dave"} {
		w.User(u).Token(u+"-token", "repo")
	}
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.Repo("acme/api").StartsRuns(false)
	seed := twintest.Of(t, w)
	return filesWorld{newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed), t}
}

// puts commits a file to a branch, and removes takes one away.
func (f filesWorld) puts(branch, file, text string) {
	f.t.Helper()
	f.append(eventlog.By("alice", prdomain.FileCommitted{Repo: "acme/api", Branch: branch, Path: ".github/workflows/" + file, Message: "m", ContentBase64: base64.StdEncoding.EncodeToString([]byte(text)), SHA: f.replacing(branch, file)}))
}

func (f filesWorld) removes(branch, file string) {
	f.t.Helper()
	f.append(eventlog.By("alice", prdomain.FileDeleted{Repo: "acme/api", Branch: branch, Path: ".github/workflows/" + file, Message: "m", SHA: f.replacing(branch, file)}))
}

// replacing names the blob that a write of the file replaces, if there is one.
func (f filesWorld) replacing(branch, file string) string {
	f.t.Helper()
	r := f.get("", "/repos/acme/api/contents/.github/workflows/"+file+"?ref="+branch)
	if r.Status == http.StatusNotFound {
		return ""
	}
	return str(f.t, r.object(f.t), "sha")
}

// list is the workflows, each as `file name state`, and the whole of each by its file.
func (f filesWorld) list(repo string) (string, map[string]map[string]any) {
	f.t.Helper()
	r := f.get("", "/repos/"+repo+"/actions/workflows")
	wantStatus(f.t, r, http.StatusOK, "")
	list := subs(f.t, r.object(f.t), "workflows")
	out := make([]string, 0, len(list))
	whole := map[string]map[string]any{}
	for _, w := range list {
		w, _ := w.(map[string]any)
		file := strings.TrimPrefix(str(f.t, w, "path"), ".github/workflows/")
		out = append(out, fmt.Sprint(file, " ", w["name"], " ", w["state"]))
		whole[file] = w
	}
	return strings.Join(out, ", "), whole
}

func (f filesWorld) wants(what, want string) map[string]map[string]any {
	f.t.Helper()
	got, whole := f.list("acme/api")
	if got != want {
		f.t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
	return whole
}

// TestWorkflowFiles follows the workflows of a repository as its default branch's files
// come, change, are renamed and go.
func TestWorkflowFiles(t *testing.T) { //nolint:funlen // one repository, commit by commit
	t.Parallel()
	f := newFilesWorld(t)
	f.wants("no files", "")
	f.puts("main", "ci.yml", ciFile("CI", ""))
	first := f.wants("a file", "ci.yml CI active")["ci.yml"]
	if first["created_at"] != first["updated_at"] || first["html_url"] != "https://github.com/acme/api/blob/main/.github/workflows/ci.yml" ||
		first["badge_url"] != "https://github.com/acme/api/workflows/CI/badge.svg" {
		t.Errorf("%v", first)
	}

	// What is no workflow file, and what isn't on the default branch.
	f.puts("main", "README.md", "x")
	f.puts("main", "shared/deep.yml", ciFile("Deep", ""))
	f.append(eventlog.By("alice", prdomain.RefCreated{Repo: "acme/api", Ref: "refs/heads/next", SHA: f.head("main")}))
	f.puts("next", "next.yaml", ciFile("Next", ""))
	f.wants("other files", "ci.yml CI active")
	wantStatus(t, f.get("", "/repos/acme/api/actions/workflows/README.md"), http.StatusNotFound, "Not Found")

	// Without a name, and one that GitHub refuses, by its path.
	f.puts("main", "bare.yaml", strings.TrimPrefix(ciFile("X", ""), "name: X\n"))
	f.puts("main", "broken.yml", "name: Broken\njobs: [\n")
	f.wants("no name", "ci.yml CI active, bare.yaml .github/workflows/bare.yaml active, broken.yml .github/workflows/broken.yml active")
	f.removes("main", "bare.yaml")
	f.puts("main", "broken.yml", ciFile("Mended", ""))

	// A new name is the same workflow, updated.
	f.puts("main", "ci.yml", ciFile("Build", ""))
	w := f.wants("a new name", "ci.yml Build active, bare.yaml .github/workflows/bare.yaml deleted, broken.yml Mended active")
	if w["ci.yml"]["id"] != first["id"] || w["ci.yml"]["created_at"] != first["created_at"] || str(t, w["ci.yml"], "updated_at") <= str(t, first, "updated_at") {
		t.Errorf("renamed in its file: %v, and before %v", w["ci.yml"], first)
	}
	if gone := w["bare.yaml"]; gone["deleted_at"] == nil || gone["deleted_at"] != gone["updated_at"] || w["ci.yml"]["deleted_at"] != nil {
		t.Errorf("deleted: %v", gone)
	}

	// A new path is another workflow, and an old one that comes back is the old.
	f.removes("main", "ci.yml")
	f.puts("main", "build.yml", ciFile("Build", ""))
	f.puts("main", "bare.yaml", ciFile("Back", ""))
	w = f.wants("a new path", "ci.yml Build deleted, bare.yaml Back active, broken.yml Mended active, build.yml Build active")
	if w["build.yml"]["id"] == first["id"] || w["bare.yaml"]["deleted_at"] != nil {
		t.Errorf("%v", w)
	}

	// Another default branch has other files.
	f.append(eventlog.By("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", DefaultBranch: new("next")}))
	f.wants("another default branch", "ci.yml CI active, bare.yaml Back deleted, broken.yml Mended deleted, build.yml Build deleted, next.yaml Next active")

	// One that only the twin refuses, and not once it has no name.
	f.puts("next", "odd.yml", ciFile("Odd", "nope: 1\n"))
	for _, path := range []string{"", "/odd.yml"} {
		r := f.get("", "/repos/acme/api/actions/workflows"+path)
		const why = "not implemented: the workflow's name isn't known: .github/workflows/odd.yml: nope (line 4): attribute-unknown: "
		if message := str(t, r.object(t), "message"); r.Status != http.StatusNotImplemented || !strings.HasPrefix(message, why) {
			t.Errorf("a file the twin can't read, %q: %d %s", path, r.Status, r.Raw)
		}
	}
	if f.read("/repos/acme/api/actions/workflows/ci.yml")["name"] != "CI" {
		t.Error("the others can't be read alone")
	}
	f.puts("next", "odd.yml", strings.TrimPrefix(ciFile("X", "nope: 1\n"), "name: X\n"))
	f.wants("without a name", "ci.yml CI active, bare.yaml Back deleted, broken.yml Mended deleted, build.yml Build deleted, next.yaml Next active, odd.yml .github/workflows/odd.yml active")
}

func (f filesWorld) read(path string) map[string]any {
	f.t.Helper()
	r := f.get("", path)
	wantStatus(f.t, r, http.StatusOK, "")
	return r.object(f.t)
}

// head is the SHA of a branch's tip.
func (f filesWorld) head(branch string) string {
	f.t.Helper()
	return str(f.t, sub(f.t, f.read("/repos/acme/api/branches/"+branch), "commit"), "sha")
}

// TestWorkflowNamesOfRuns: a run keeps what its workflow was called when it was
// requested; the workflow is called what its file says, or its latest run said if the
// default branch never had it.
func TestWorkflowNamesOfRuns(t *testing.T) {
	t.Parallel()
	f := newFilesWorld(t)
	run := func(name string) {
		f.append(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: "acme/api", Path: ".github/workflows/ci.yml", Name: name, Event: "push", SHA: f.head("main"), Branch: "main", Title: "T", Jobs: prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}}}}))
	}
	runs := func() string {
		list := subs(t, f.read("/repos/acme/api/actions/runs"), "workflow_runs")
		out := make([]string, 0, len(list))
		for _, r := range list {
			r, _ := r.(map[string]any)
			job := firstOf(t, f.read(fmt.Sprintf("/repos/acme/api/actions/runs/%d/jobs", num(t, r, "id"))), "jobs")
			if job["workflow_name"] != r["name"] {
				t.Errorf("a job of %v is of %v", r["name"], job["workflow_name"])
			}
			out = append(out, fmt.Sprint(r["name"], " ", r["run_number"]))
		}
		return strings.Join(out, ", ")
	}
	run("One")
	run("Two")
	before := f.wants("told by runs", "ci.yml Two active")["ci.yml"]
	f.puts("main", "ci.yml", ciFile("Three", ""))
	after := f.wants("with its file", "ci.yml Three active")["ci.yml"]
	if before["id"] != after["id"] || before["created_at"] != after["created_at"] || before["updated_at"] == after["updated_at"] {
		t.Errorf("before its file came %v, and after %v", before, after)
	}
	run("Four")
	f.wants("a run of another file", "ci.yml Three active")
	if got := runs(); got != "Four 3, Two 2, One 1" {
		t.Errorf("runs %s", got)
	}
}

// TestWorkflowsOfAFork: the files a fork has came with it, and what state GitHub gives
// them until somebody turns them on isn't known.
func TestWorkflowsOfAFork(t *testing.T) {
	t.Parallel()
	f := newFilesWorld(t)
	f.puts("main", "ci.yml", ciFile("CI", ""))
	f.event("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	for _, path := range []string{"", "/ci.yml"} {
		if r := f.get("", "/repos/dave/api/actions/workflows"+path); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "(docs/actions.md, open question A33)") {
			t.Errorf("a fork's: %d %s", r.Status, r.Raw)
		}
	}
	f.append(eventlog.By("dave", prdomain.WorkflowRunRequested{Repo: "dave/api", Path: ".github/workflows/ci.yml", Name: "CI", Event: "push", SHA: f.head("main"), Branch: "main", Title: "T", Jobs: prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}}}}))
	if got, _ := f.list("dave/api"); got != "ci.yml CI active" {
		t.Errorf("once it ran: %s", got)
	}
}
