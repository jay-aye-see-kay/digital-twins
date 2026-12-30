package server

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const checkSuitesPath = "/repos/" + world.RepoAPI + "/check-suites"

// TestConsumerSeesSuiteOnPush exercises the documented check suites API:
// https://docs.github.com/en/rest/checks/suites. Automatic suites, conclusion
// precedence and reset on rerequest are believed rules, not live evidence.
func TestConsumerSeesSuiteOnPush(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	ci := checkRunWriter(reader)
	previousHead, branch := checkRunPRHead(reader)
	head := pushSuiteWorkflowHead(reader, branch, "suite-first-push.txt", previousHead)
	suites := readWorkflowSuites(reader, branch)
	if len(suites) != 1 {
		t.Fatalf("after a push and before any run: got %+v, want one suite", suites)
	}
	suite := suites[0]
	if suite.ID <= 0 || suite.App.Slug != world.CIApp || suite.App.ID <= 0 || suite.HeadSHA != head || suite.HeadBranch != branch {
		t.Fatalf("suite not for the pushed branch and its CI App: %+v", suite)
	}
	if suite.Before != previousHead || suite.After != head || suite.HeadCommit.ID != head {
		t.Fatalf("suite does not describe the pushed commit: %+v", suite)
	}
	if len(suite.PullRequests) != 1 || suite.PullRequests[0].Number != 3 {
		t.Fatalf("expected the suite on acme/api#3, got %+v", suite.PullRequests)
	}
	path := fmt.Sprintf("%s/%d", checkSuitesPath, suite.ID)
	wantWorkflowSuite(reader, path, head, "queued", "", 0)

	exerciseSuiteWorkflowRuns(reader, ci, path, head, suite.ID)

	admin := reader
	admin.token = world.Token(world.Owner)
	admin.object(admin.do(http.MethodPatch, checkSuitesPath+"/preferences",
		fmt.Sprintf(`{"auto_trigger_checks":[{"app_id":%d,"setting":false}]}`, suite.App.ID)), http.StatusOK)
	newHead := pushSuiteWorkflowHead(reader, branch, "suite-second-push.txt", head)
	if got := readWorkflowSuites(reader, newHead); len(got) != 0 {
		t.Errorf("with auto-trigger disabled, got suites on new head: %+v", got)
	}
	wantWorkflowSuite(reader, path, head, "queued", "", 2)
}

func exerciseSuiteWorkflowRuns(reader, ci lifecycleClient, path, head string, suiteID int64) {
	t := reader.t
	t.Helper()
	build := startSuiteWorkflowRun(ci, head, "build", suiteID)
	lint := startSuiteWorkflowRun(ci, head, "lint", suiteID)
	wantWorkflowSuite(reader, path, head, "in_progress", "", 2)
	finishSuiteWorkflowRun(ci, build, "failure")
	// The twin refuses to reset the suite while lint is still active.
	reader.object(reader.do(http.MethodPost, checkRunPath(build)+"/rerequest", ""), http.StatusNotImplemented)
	wantWorkflowSuite(reader, path, head, "in_progress", "", 2)
	finishSuiteWorkflowRun(ci, lint, "success")
	wantWorkflowSuite(reader, path, head, "completed", "failure", 2)

	if r := reader.do(http.MethodPost, path+"/rerequest", ""); r.status != http.StatusCreated {
		t.Fatalf("rerequest suite: HTTP %d: %s", r.status, r.body)
	}
	wantWorkflowSuite(reader, path, head, "queued", "", 2)

	// The suite rerequest doesn't itself start work. The App reports a new
	// attempt, and once it completes, the reader can rerequest that run.
	retry := startSuiteWorkflowRun(ci, head, "build", suiteID)
	finishSuiteWorkflowRun(ci, retry, "success")
	wantWorkflowSuite(reader, path, head, "completed", "success", 2)
	reader.object(reader.do(http.MethodPost, checkRunPath(retry)+"/rerequest", ""), http.StatusCreated)
	wantWorkflowSuite(reader, path, head, "queued", "", 2)
	var run workflowCheckRun
	readerDecode(t, reader.do(http.MethodGet, checkRunPath(retry), ""), http.StatusOK, &run)
	if run.ID != retry || run.CheckSuite.ID != suiteID || run.Status != "completed" || run.Conclusion != "success" {
		t.Errorf("run rerequest did not preserve the completed attempt: %+v", run)
	}
}

type workflowSuite struct {
	ID         int64
	HeadSHA    string `json:"head_sha"`
	HeadBranch string `json:"head_branch"`
	Before     string
	After      string
	HeadCommit struct{ ID string } `json:"head_commit"`
	Status     string
	Conclusion *string
	LatestRuns int `json:"latest_check_runs_count"`
	App        struct {
		ID   int64
		Slug string
	}
	PullRequests []struct{ Number int } `json:"pull_requests"`
}

func readWorkflowSuites(c lifecycleClient, ref string) []workflowSuite {
	c.t.Helper()
	var out struct {
		TotalCount int             `json:"total_count"`
		Suites     []workflowSuite `json:"check_suites"`
	}
	path := "/repos/" + world.RepoAPI + "/commits/" + url.PathEscape(ref) + "/check-suites"
	readerDecode(c.t, c.do(http.MethodGet, path, ""), http.StatusOK, &out)
	if out.Suites == nil || out.TotalCount != len(out.Suites) {
		c.t.Fatalf("invalid check suites page: %+v", out)
	}
	return out.Suites
}

func wantWorkflowSuite(c lifecycleClient, path, head, status, conclusion string, runs int) {
	c.t.Helper()
	var got workflowSuite
	readerDecode(c.t, c.do(http.MethodGet, path, ""), http.StatusOK, &got)
	matchesConclusion := got.Conclusion == nil && conclusion == "" || got.Conclusion != nil && *got.Conclusion == conclusion
	if got.HeadSHA != head || got.Status != status || !matchesConclusion || got.LatestRuns != runs {
		c.t.Fatalf("suite %s: got %+v, want head %s, %s/%q and %d latest runs", path, got, head, status, conclusion, runs)
	}
}

// A Contents write pushes a commit onto the branch; no check API calls are
// made before looking for the suite created in that push's write.
func pushSuiteWorkflowHead(c lifecycleClient, branch, file, previousHead string) string {
	c.t.Helper()
	c.object(c.do(http.MethodPut, "/repos/"+world.RepoAPI+"/contents/"+file,
		fmt.Sprintf(`{"branch":%q,"message":"Advance the PR head","content":"Y2kK"}`, branch)), http.StatusCreated)
	head, _ := checkRunPRHead(c)
	if head == previousHead {
		c.t.Fatal("commit did not advance the pull request head")
	}
	return head
}

func startSuiteWorkflowRun(ci lifecycleClient, head, name string, suiteID int64) int64 {
	ci.t.Helper()
	var run workflowCheckRun
	readerDecode(ci.t, ci.do(http.MethodPost, checkRunsPath,
		fmt.Sprintf(`{"name":%q,"head_sha":%q,"status":"in_progress"}`, name, head)), http.StatusCreated, &run)
	if run.ID <= 0 || run.CheckSuite.ID != suiteID {
		ci.t.Fatalf("%s did not join the automatic suite %d: %+v", name, suiteID, run)
	}
	return run.ID
}

func finishSuiteWorkflowRun(ci lifecycleClient, id int64, conclusion string) {
	ci.t.Helper()
	ci.object(ci.do(http.MethodPatch, checkRunPath(id), fmt.Sprintf(`{"conclusion":%q}`, conclusion)), http.StatusOK)
}
