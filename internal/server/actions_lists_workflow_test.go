package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerCollectsRuns: a backend that keeps every run and job of a repository
// backfills them page by page while CI goes on, seeing each once if it knows runs by
// their ID, and then asks only for what was created since. Offline; the documentation
// is https://docs.github.com/en/rest/actions/workflow-runs
func TestConsumerCollectsRuns(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	var pr struct{ Head struct{ SHA string } }
	readerDecode(t, c.do(http.MethodGet, "/repos/"+world.RepoAPI+"/pulls/11", ""), http.StatusOK, &pr)
	request := func(event string) {
		t.Helper()
		c.tell(eventlog.By(world.Alice, prdomain.WorkflowRunRequested{
			Repo: world.RepoAPI, Path: world.CIWorkflow, Name: "CI", Event: event, SHA: pr.Head.SHA, Branch: "rework-routes", Title: "Nightly",
			Jobs: prdomain.Plan{{Key: "build", Name: "build", Labels: []string{"ubuntu-latest"}}},
		}))
	}
	for range 5 {
		request("schedule")
	}
	jobs := 0
	kept := map[int64]listedRun{}
	// collect follows a list to its end, calls between after each page, and returns how
	// many rows it read.
	collect := func(path string, between func()) (rows int) {
		t.Helper()
		for path != "" {
			var runs []listedRun
			runs, path = runsPage(c, path)
			for _, x := range runs {
				rows++
				if _, known := kept[x.ID]; !known {
					jobs += jobsOf(c, x)
				}
				kept[x.ID] = x
			}
			between()
		}
		return rows
	}
	const list = "/repos/" + world.RepoAPI + "/actions/runs"
	added := false
	rows := collect(list+"?per_page=3&exclude_pull_requests=true", func() {
		if !added { // it pushes the rest down by one: the next page repeats a run
			added = true
			request("push")
		}
	})
	if rows != 8 || len(kept) != 7 || jobs != 9 { // the base world's two runs have two jobs each
		t.Errorf("the backfill read %d rows of %d runs and %d jobs", rows, len(kept), jobs)
	}
	var newest time.Time
	for _, x := range kept {
		if x.CreatedAt.After(newest) {
			newest = x.CreatedAt
		}
	}
	since := fmt.Sprintf("%s?created=>=%s", list, newest.UTC().Format(time.RFC3339))
	if rows := collect(since, func() {}); rows != 2 || len(kept) != 8 || jobs != 10 {
		t.Errorf("since %s: %d rows, then %d runs and %d jobs", newest, rows, len(kept), jobs)
	}
	for query, want := range map[string]int{
		"&event=schedule": 1, "&event=push&branch=rework-routes&status=queued": 1, "&status=success": 0,
	} {
		if got := collect(since+query, func() {}); got != want {
			t.Errorf("%s: %d runs, want %d", query, got, want)
		}
	}
}

type listedRun struct {
	ID        int64
	CreatedAt time.Time `json:"created_at"`
	JobsURL   string    `json:"jobs_url"`
}

// runsPage is a page of a list of runs, and the next page's path, "" after the last.
func runsPage(c lifecycleClient, path string) (runs []listedRun, next string) {
	c.t.Helper()
	r := c.do(http.MethodGet, path, "")
	var page struct {
		WorkflowRuns []listedRun `json:"workflow_runs"`
	}
	readerDecode(c.t, r, http.StatusOK, &page)
	for l := range strings.SplitSeq(r.header.Get("Link"), ", ") {
		if url, ok := strings.CutSuffix(l, `>; rel="next"`); ok {
			next = strings.TrimPrefix(url, "<"+c.srv.URL)
		}
	}
	return page.WorkflowRuns, next
}

// jobsOf counts a run's jobs, at its jobs_url.
func jobsOf(c lifecycleClient, run listedRun) int {
	c.t.Helper()
	var list struct {
		TotalCount int `json:"total_count"`
		Jobs       []struct{ ID int64 }
	}
	readerDecode(c.t, c.do(http.MethodGet, strings.TrimPrefix(run.JobsURL, c.srv.URL), ""), http.StatusOK, &list)
	if len(list.Jobs) != list.TotalCount || len(list.Jobs) == 0 {
		c.t.Errorf("run %d: %d jobs of %d", run.ID, len(list.Jobs), list.TotalCount)
	}
	return len(list.Jobs)
}
