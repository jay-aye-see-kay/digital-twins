package server

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const checkRunsPath = "/repos/" + world.RepoAPI + "/check-runs"

// TestConsumerReadsAppCheckRuns exercises the documented REST lifecycle:
// https://docs.github.com/en/rest/checks/runs. This is an offline contract,
// not a recording. The refusal message and implicit suite are believed.
func TestConsumerReadsAppCheckRuns(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	ci := checkRunWriter(reader)
	head, _ := checkRunPRHead(reader)

	body := fmt.Sprintf(`{"name":"build","head_sha":%q,"status":"queued"}`, head)
	denied := reader.object(reader.do(http.MethodPost, checkRunsPath, body), http.StatusForbidden)
	if denied["message"] != "You must authenticate via a GitHub App." {
		t.Errorf("user write refusal: %v", denied["message"])
	}

	build := queueAndCompleteCheck(ci, head, "build", "success", "notice")
	lint := queueAndCompleteCheck(ci, head, "lint", "failure", "failure")
	if build.ID == lint.ID || build.CheckSuite.ID == 0 || build.CheckSuite.ID != lint.CheckSuite.ID {
		t.Fatalf("expected two distinct runs in the same suite: %+v, %+v", build, lint)
	}

	runs := readCheckRuns(reader, head, "", 0)
	if len(runs) != 2 || !slices.Contains(runs, build) || !slices.Contains(runs, lint) {
		t.Fatalf("reader's runs: %+v; want build and lint as written", runs)
	}
	if got := readCheckRuns(reader, head, "lint", lint.App.ID); !slices.Equal(got, []workflowCheckRun{lint}) {
		t.Errorf("filtered to lint: %+v; want only run %d", got, lint.ID)
	}
	var otherApp struct{ ID int64 }
	readerDecode(t, reader.do(http.MethodGet, "/apps/"+world.App, ""), http.StatusOK, &otherApp)
	if otherApp.ID == 0 || otherApp.ID == lint.App.ID {
		t.Fatalf("expected a different App ID, got %d", otherApp.ID)
	}
	if got := readCheckRuns(reader, head, "lint", otherApp.ID); len(got) != 0 {
		t.Errorf("lint from another App: %+v; want no runs", got)
	}

	for _, run := range runs {
		assertCheckRunAnnotations(reader, run)
	}
}

// TestConsumerUpsertsAppCheckRun models a CI reporter looking up its own
// run by head SHA, name and App ID. Re-reporting an unchanged result is a
// client-side no-op (there is no server-side upsert operation).
// https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference
func TestConsumerUpsertsAppCheckRun(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	ci := checkRunWriter(reader)
	var app struct{ ID int64 }
	readerDecode(t, reader.do(http.MethodGet, "/apps/"+world.CIApp, ""), http.StatusOK, &app)
	if app.ID == 0 {
		t.Fatal("CI App ID missing")
	}
	head, branch := checkRunPRHead(reader)
	const name = "publish"

	first, method := upsertCheckRun(ci, head, name, app.ID, "failure")
	if method != http.MethodPost || first.Conclusion != "failure" {
		t.Fatalf("initial report: %s %+v; want POST of a failure", method, first)
	}
	// A second check on the same head must not make the lookup ambiguous.
	other, otherMethod := upsertCheckRun(ci, head, "lint", app.ID, "success")
	if otherMethod != http.MethodPost || other.ID == first.ID {
		t.Fatalf("second check: %s %+v", otherMethod, other)
	}
	updated, method := upsertCheckRun(ci, head, name, app.ID, "success")
	if method != http.MethodPatch || updated.ID != first.ID || updated.CheckSuite != first.CheckSuite || updated.Conclusion != "success" {
		t.Fatalf("changed report: %s %+v; want PATCH of run %d to success", method, updated, first.ID)
	}
	unchanged, method := upsertCheckRun(ci, head, name, app.ID, "success")
	if method != "" || unchanged != updated {
		t.Fatalf("unchanged report: %q %+v; want no write and the same run as after PATCH", method, unchanged)
	}

	reader.object(reader.do(http.MethodPut, "/repos/"+world.RepoAPI+"/contents/check-run-workflow.txt",
		fmt.Sprintf(`{"branch":%q,"message":"Advance the PR head","content":"Y2kK"}`, branch)), http.StatusCreated)
	newHead, _ := checkRunPRHead(reader)
	if newHead == head {
		t.Fatal("commit did not advance the pull request head")
	}
	fresh, method := upsertCheckRun(ci, newHead, name, app.ID, "success")
	if method != http.MethodPost || fresh.ID == updated.ID || fresh.Conclusion != "success" {
		t.Fatalf("new head report: %s %+v; want POST of a distinct successful run", method, fresh)
	}
	if got := readCheckRuns(reader, newHead, name, app.ID); !slices.Equal(got, []workflowCheckRun{fresh}) {
		t.Errorf("new head runs: %+v; want only the new run %+v", got, fresh)
	}
	if got := readCheckRuns(reader, head, name, app.ID); !slices.Equal(got, []workflowCheckRun{updated}) {
		t.Errorf("old head runs: %+v; want the preserved run %+v", got, updated)
	}
}

// workflowCheckRun is the subset of a REST run the workflows consume.
type workflowCheckRun struct {
	ID         int64
	HeadSHA    string `json:"head_sha"`
	Name       string
	Status     string
	Conclusion string
	App        struct {
		ID   int64
		Slug string
	}
	CheckSuite struct{ ID int64 } `json:"check_suite"`
	Output     struct {
		Title            string
		Summary          string
		AnnotationsCount int `json:"annotations_count"`
	}
}

func checkRunWriter(reader lifecycleClient) lifecycleClient {
	reader.token = world.CIAppToken
	return reader
}

func checkRunPRHead(reader lifecycleClient) (sha, branch string) {
	reader.t.Helper()
	var pr struct{ Head struct{ SHA, Ref string } }
	readerDecode(reader.t, reader.do(http.MethodGet, "/repos/"+world.RepoAPI+"/pulls/3", ""), http.StatusOK, &pr)
	if pr.Head.SHA == "" || pr.Head.Ref == "" {
		reader.t.Fatalf("pull request has no head SHA or branch: %+v", pr.Head)
	}
	return pr.Head.SHA, pr.Head.Ref
}

func checkRunPath(id int64) string { return fmt.Sprintf("%s/%d", checkRunsPath, id) }

func queueAndCompleteCheck(ci lifecycleClient, head, name, conclusion, level string) workflowCheckRun {
	ci.t.Helper()
	var queued, started, completed workflowCheckRun
	readerDecode(ci.t, ci.do(http.MethodPost, checkRunsPath,
		fmt.Sprintf(`{"name":%q,"head_sha":%q,"status":"queued"}`, name, head)), http.StatusCreated, &queued)
	if queued.ID <= 0 || queued.Status != "queued" || queued.Conclusion != "" {
		ci.t.Fatalf("queued %s: %+v", name, queued)
	}
	path := checkRunPath(queued.ID)
	readerDecode(ci.t, ci.do(http.MethodPatch, path, fmt.Sprintf(`{"status":"in_progress","output":
		{"title":%q,"summary":"","annotations":[{"path":"config.go","start_line":1,"end_line":1,
		"annotation_level":"notice","message":"Started"}]}}`, name)), http.StatusOK, &started)
	if started.ID != queued.ID || started.Status != "in_progress" || started.Conclusion != "" || started.Output.Summary != "" || started.Output.AnnotationsCount != 1 {
		ci.t.Fatalf("started %s: %+v", name, started)
	}
	readerDecode(ci.t, ci.do(http.MethodPatch, path, fmt.Sprintf(`{"status":"completed","conclusion":%q,"output":
		{"title":%q,"summary":"Finished","annotations":[{"path":"config.go","start_line":2,"end_line":2,
		"annotation_level":%q,"message":%q}]}}`, conclusion, name, level, conclusion)), http.StatusOK, &completed)
	if completed.ID != queued.ID || completed.HeadSHA != head || completed.Name != name || completed.App.ID <= 0 || completed.App.Slug != world.CIApp ||
		completed.Status != "completed" || completed.Conclusion != conclusion || completed.Output.Title != name || completed.Output.Summary != "Finished" || completed.Output.AnnotationsCount != 2 {
		ci.t.Fatalf("completed %s: %+v", name, completed)
	}
	return completed
}

type workflowAnnotation struct {
	Path      string
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Level     string `json:"annotation_level"`
	Message   string
}

func assertCheckRunAnnotations(reader lifecycleClient, run workflowCheckRun) {
	reader.t.Helper()
	path := checkRunPath(run.ID)
	var got workflowCheckRun
	readerDecode(reader.t, reader.do(http.MethodGet, path, ""), http.StatusOK, &got)
	if got != run {
		reader.t.Errorf("GET run %d: %+v; want %+v", run.ID, got, run)
	}
	var annotations []workflowAnnotation
	readerDecode(reader.t, reader.do(http.MethodGet, path+"/annotations", ""), http.StatusOK, &annotations)
	level := "notice"
	if run.Conclusion == "failure" {
		level = "failure"
	}
	started := workflowAnnotation{Path: "config.go", StartLine: 1, EndLine: 1, Level: "notice", Message: "Started"}
	finished := workflowAnnotation{Path: "config.go", StartLine: 2, EndLine: 2, Level: level, Message: run.Conclusion}
	if len(annotations) != 2 || !slices.Contains(annotations, started) || !slices.Contains(annotations, finished) {
		reader.t.Errorf("annotations for %s: %+v; want both the start and completion annotations", run.Name, annotations)
	}
}

func readCheckRuns(client lifecycleClient, head, name string, appID int64) []workflowCheckRun {
	client.t.Helper()
	// Use all, not the default latest: a duplicate run must not be hidden.
	q := url.Values{"filter": {"all"}}
	if name != "" {
		q.Set("check_name", name)
	}
	if appID != 0 {
		q.Set("app_id", strconv.FormatInt(appID, 10))
	}
	path := "/repos/" + world.RepoAPI + "/commits/" + head + "/check-runs?" + q.Encode()
	var out struct {
		TotalCount int                `json:"total_count"`
		Runs       []workflowCheckRun `json:"check_runs"`
	}
	readerDecode(client.t, client.do(http.MethodGet, path, ""), http.StatusOK, &out)
	if out.Runs == nil || out.TotalCount != len(out.Runs) {
		client.t.Fatalf("invalid check runs page: %+v", out)
	}
	return out.Runs
}

func upsertCheckRun(ci lifecycleClient, head, name string, appID int64, conclusion string) (workflowCheckRun, string) {
	ci.t.Helper()
	runs := readCheckRuns(ci, head, name, appID)
	method, path, status := http.MethodPost, checkRunsPath, http.StatusCreated
	body := fmt.Sprintf(`{"name":%q,"head_sha":%q,"status":"completed","conclusion":%q}`, name, head, conclusion)
	switch len(runs) {
	case 0:
	case 1:
		run := runs[0]
		if run.Status == "completed" && run.Conclusion == conclusion {
			return run, ""
		}
		method, path, status = http.MethodPatch, checkRunPath(run.ID), http.StatusOK
		body = fmt.Sprintf(`{"status":"completed","conclusion":%q}`, conclusion)
	default:
		ci.t.Fatalf("ambiguous report for %s on %s: %+v", name, head, runs)
	}
	var run workflowCheckRun
	readerDecode(ci.t, ci.do(method, path, body), status, &run)
	if run.ID <= 0 || run.HeadSHA != head || run.Name != name || run.App.ID != appID || run.Status != "completed" {
		ci.t.Fatalf("invalid report for %s on %s: %+v", name, head, run)
	}
	return run, method
}
