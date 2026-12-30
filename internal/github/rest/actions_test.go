package rest

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// actionsWorld is a world of runs of every kind the twin has: acme/api (public) has
// feature, opened as #1 by alice, the tag v1 and the workflow file release.yml,
// which never ran. dave's fork has fix, opened as #2 of acme/api, and takes
// acme/api's main in its own #1. acme/vault is private, and rita reads it.
type actionsWorld struct {
	*fixture

	// Runs, by name, and jobs, by run and name.
	run map[string]int64
	job map[string]int64
}

const rawMatrix = "test (${{ matrix.os }})"

func newActionsWorld(t *testing.T) actionsWorld { //nolint:funlen // one story
	t.Helper()
	w := story.New(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "rita", "dave", "erin"} {
		w.User(u).Token(u+"-token", "repo", "read:org")
	}
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit()
	acme.Repo("vault").Private().AutoInit().Collaborator("rita", orgdomain.Read)
	perms := map[string]string{"checks": "write", "metadata": "read"}
	acme.App("lint-app", "Lint").Homepage("https://acme.test/lint").Asks(perms).Install(perms)
	api := w.Repo("acme/api").By("alice")
	api.Branch("feature").From("main").By("alice").Push(story.Commit("Add a feature").File("feature.txt", "feature\n"))
	api.OpenPR("alice", "A feature").Head("feature")
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	w.Repo("dave/api").Branch("fix").From("main").By("dave").Push(story.Commit("Fix").File("fix.txt", "fix\n"))
	w.Do("dave", prdomain.PROpened{Repo: "acme/api", Title: "Fix", Base: "main", Head: "fix", HeadRepo: "dave/api"})
	api.Branch("main").By("alice").Push(story.Commit("Release by hand").File(".github/workflows/release.yml", "on: workflow_dispatch\njobs: {ship: {runs-on: x, steps: [{run: make ship}]}}\n"))
	w.Do("dave", prdomain.PROpened{Repo: "dave/api", Title: "Catch up", Base: "main", Head: "main", HeadRepo: "acme/api"})
	api.Tag("v1", "main")

	out := actionsWorld{run: map[string]int64{}, job: map[string]int64{}}
	ran := func(name string, r *story.WorkflowRunRef, jobs ...string) *story.WorkflowRunRef {
		out.run[name] = r.SuiteID() + 1
		for _, j := range jobs {
			out.job[name+"/"+j] = r.Job(j).ID()
		}
		return r
	}
	ci := api.Workflow(".github/workflows/ci.yml", "CI & tests")
	plan := []prdomain.PlannedJob{
		{Key: "build", Labels: []string{"self-hosted", "linux"}, TimeoutMinutes: 5 * 24 * 60}, // the fixture's clock is hours on
		{Key: "docs", When: prdomain.WhenNever, Labels: []string{}},
		{Key: "test", Name: "test (linux)", MatrixName: rawMatrix, Needs: []string{"build"}},
		{Key: "test", Name: "test (mac)", MatrixName: rawMatrix, Needs: []string{"build"}},
	}
	head := api.RefSHA("feature")
	ran("queued", ci.PlansJobs(plan...).Run(head, "pull_request"), "build", "docs")
	started := ran("running", ci.Run(head, "pull_request"), "build")
	w.Wait(time.Minute)
	started.Job("build").Steps("compile", "check", "tidy").Starts()
	passed := ran("passed", ci.Plans("build").Run(head, "pull_request"), "build")
	w.Wait(time.Minute)
	build := passed.Job("build").Steps("compile", "check").Starts()
	w.Wait(5 * time.Minute)
	build.Succeeds()
	failed := ran("failed", ci.PlansJobs(plan...).Run(head, "push"), "build")
	w.Wait(time.Minute)
	broken := failed.Job("build").Steps("compile", "check").Starts()
	w.Wait(time.Minute)
	broken.Fails()
	ran("failed", failed, rawMatrix)
	apart := []prdomain.PlannedJob{plan[0], plan[2], plan[3]}
	apart[1].Labels, apart[2].Labels = []string{"ubuntu-latest"}, []string{"macos-latest"}
	apart[1].MatrixLabels = []string{"${{ matrix.os }}"} // as a file's plan has them
	apart[2].MatrixLabels = apart[1].MatrixLabels
	mixed := ran("mixed", ci.PlansJobs(apart...).Run(head, "push"), "build")
	broken = mixed.Job("build").Steps("compile").Starts()
	w.Wait(time.Minute)
	broken.Fails()
	ran("mixed", mixed, rawMatrix)
	stopped := ran("stopped", ci.Plans("build").Run(head, "push"), "build")
	w.Do(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: stopped.Job("build").ID(), Conclusion: prdomain.ConclusionCancelled})
	ran("skipped", ci.PlansJobs(plan[1]).Run(head, "pull_request"), "docs")
	ran("fork", ci.Plans("build").On("fix").By("dave").RunTitled(w.Repo("dave/api").RefSHA("fix"), "pull_request", "Fix"), "build")
	ci.By("alice")
	ran("main", ci.On("main").Run(api.RefSHA("main"), "push"), "build")
	ran("tag", ci.On("v1").RunTitled(api.RefSHA("main"), "push", "v1"), "build")
	other := api.App("lint-app").CheckRun(head, "lint").Queues()
	out.job["another App's"] = other.ID()
	vault := w.Repo("acme/vault").By("alice")
	ran("vault", vault.Workflow(".github/workflows/ci.yml", "CI").Plans("build").Run(vault.RefSHA("main"), "push"), "build")

	seed := twintest.Of(t, w)
	out.fixture = newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
	return out
}

func (f actionsWorld) runPath(name string) string {
	return fmt.Sprintf("/repos/acme/api/actions/runs/%d", f.run[name])
}

func (f actionsWorld) jobPath(name string) string {
	return fmt.Sprintf("/repos/acme/api/actions/jobs/%d", f.job[name])
}

// read is an answer that has to be a 200.
func (f actionsWorld) read(t *testing.T, path string) map[string]any {
	t.Helper()
	r := f.get("", path)
	wantStatus(t, r, http.StatusOK, "")
	return r.object(t)
}

const (
	workflowPath = "/repos/acme/api/actions/workflows/ci.yml"

	// actionsOmitted is what these bodies lack that their schemas have, as
	// webhooktest's omitted.txt.
	actionsOmitted = `
workflow-run.head_repository_id no run of a public repository has it (docs/public-ci.md)
workflow.deleted_at only a workflow whose file went has it (TestWorkflowFiles)
?minimal-repository.* those the description's example has, which are the required ones: the encoder checks them
?simple-user.* the same
?referenced-workflow.* a run has none
`
)

// TestActionsBodiesFitDescriptions: every run and job of the world, and the
// workflow, in both versions.
func TestActionsBodiesFitDescriptions(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		data, err := os.ReadFile("../../../specs/github/api.github.com." + version + ".json") //nolint:gosec // G304: a fixed path under specs/github, the version is a constant of this test
		if err != nil {
			t.Skipf("the pinned description isn't here (run specs/github/refresh.sh): %v", err)
		}
		schemas := webhooktest.FromDescription(t, data, actionsOmitted)
		fits := func(what, schema, path string) {
			r := f.get("", path, "X-GitHub-Api-Version", version)
			wantStatus(t, r, http.StatusOK, "")
			if got := r.Header.Get(versionSelectedHeader); got != version {
				t.Errorf("%s: selected %q, want %q", what, got, version)
			}
			for _, p := range schemas.Schema(schema, []byte(r.Raw)) {
				t.Errorf("%s, %s: %s", version, what, p)
			}
		}
		for name := range f.run {
			if name != "vault" {
				fits(name, "workflow-run", f.runPath(name))
			}
		}
		for name := range f.job {
			if name != "vault/build" && name != "another App's" {
				fits(name, "job", f.jobPath(name))
			}
		}
		fits("the workflow", "workflow", workflowPath)
		// Run again: the run, its attempts and the jobs of the second, a copy among them.
		run := f.runPath("failed")
		wantStatus(t, f.send(http.MethodPost, "token:alice-token", run+"/rerun-failed-jobs", ""), http.StatusCreated, "")
		fits("a re-run", "workflow-run", run)
		fits("its first attempt", "workflow-run", run+"/attempts/1")
		for _, j := range subs(t, f.read(t, run+"/jobs"), "jobs") {
			j, _ := j.(map[string]any)
			fits(fmt.Sprint(j["name"], " of a re-run"), "job", checkPath(t, j, "url"))
		}
		wantStatus(t, f.send(http.MethodPost, "token:alice-token", run+"/cancel", ""), http.StatusAccepted, "")
	}
}

// TestActionsRun: what differs between runs. The shape and the rest of the values are
// TestActionsBodiesMatchPublic's.
func TestActionsRun(t *testing.T) { //nolint:funlen // a table of every kind of run
	t.Parallel()
	f := newActionsWorld(t)
	for _, c := range []struct {
		run, status, conclusion, event, branch, headRepo, actor, title string
		number                                                         float64
		pulls                                                          string
	}{
		{"queued", "queued", "", "pull_request", "feature", "acme/api", "alice", "A feature", 1, "acme/api#1"},
		{"running", "in_progress", "", "pull_request", "feature", "acme/api", "alice", "A feature", 2, "acme/api#1"},
		{"passed", "completed", "success", "pull_request", "feature", "acme/api", "alice", "A feature", 3, "acme/api#1"},
		{"failed", "completed", "failure", "push", "feature", "acme/api", "alice", "Add a feature", 4, "acme/api#1"},
		{"stopped", "completed", "cancelled", "push", "feature", "acme/api", "alice", "Add a feature", 6, "acme/api#1"},
		{"skipped", "completed", "skipped", "pull_request", "feature", "acme/api", "alice", "A feature", 7, "acme/api#1"},
		// A fork's pull request isn't listed, and one that takes main into a fork is.
		{"fork", "queued", "", "pull_request", "fix", "dave/api", "dave", "Fix", 8, ""},
		{"main", "queued", "", "push", "main", "acme/api", "alice", "Release by hand", 9, "dave/api#1"},
		// Its commit is main's, whatever its branch is.
		{"tag", "queued", "", "push", "v1", "acme/api", "alice", "v1", 10, "dave/api#1"},
	} {
		run := f.read(t, f.runPath(c.run))
		conclusion, _ := run["conclusion"].(string)
		var pulls []string
		for _, p := range subs(t, run, "pull_requests") {
			p, _ := p.(map[string]any)
			repo, _, _ := strings.Cut(strings.TrimPrefix(str(t, p, "url"), "http://twin.test/repos/"), "/pulls/")
			pulls = append(pulls, fmt.Sprintf("%s#%v", repo, p["number"]))
			if got := str(t, sub(t, sub(t, p, "head"), "repo"), "url"); got != "http://twin.test/repos/acme/api" {
				t.Errorf("%s: the pull request's head is in %s", c.run, got)
			}
			if got := str(t, sub(t, sub(t, p, "base"), "repo"), "url"); got != "http://twin.test/repos/"+repo {
				t.Errorf("%s: the pull request's base is in %s", c.run, got)
			}
		}
		got := fmt.Sprintln(run["status"], conclusion, run["event"], run["head_branch"], sub(t, run, "head_repository")["full_name"],
			sub(t, run, "actor")["login"], sub(t, run, "triggering_actor")["login"], run["display_title"], run["run_number"], pulls)
		var listed []string
		if c.pulls != "" {
			listed = []string{c.pulls}
		}
		if want := fmt.Sprintln(c.status, c.conclusion, c.event, c.branch, c.headRepo, c.actor, c.actor, c.title, c.number, listed); got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.run, got, want)
		}
		if sub(t, run, "repository")["full_name"] != "acme/api" || run["name"] != "CI & tests" || run["path"] != ".github/workflows/ci.yml" {
			t.Errorf("%s: %v %v of %v", c.run, run["name"], run["path"], sub(t, run, "repository")["full_name"])
		}
		without := f.read(t, f.runPath(c.run)+"?exclude_pull_requests=true")
		if len(subs(t, without, "pull_requests")) != 0 {
			t.Errorf("%s: pull requests that were to be left out", c.run)
		}
	}
	wantStatus(t, f.get("", f.runPath("tag")+"?exclude_pull_requests=1"), http.StatusNotImplemented, "not implemented: GitHub's answer to exclude_pull_requests=1")

	// The run is over when its last job is.
	passed, build := f.read(t, f.runPath("passed")), f.read(t, f.jobPath("passed/build"))
	if passed["updated_at"] != build["completed_at"] || passed["run_started_at"] != passed["created_at"] {
		t.Errorf("the run's times %v %v %v, its last job's end %v", passed["created_at"], passed["run_started_at"], passed["updated_at"], build["completed_at"])
	}
	// #1 closed, the run has none; the fork gone, its run can't say where it is from.
	f.append(eventlog.By("alice", prdomain.PRClosed{Repo: "acme/api", Number: 1}),
		eventlog.By("dave", orgdomain.RepoDeleted{Repo: "dave/api"}))
	if prs := subs(t, f.read(t, f.runPath("passed")), "pull_requests"); len(prs) != 0 {
		t.Errorf("a closed pull request is listed: %v", prs)
	}
	r := f.get("", f.runPath("fork"))
	if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "head_repository") {
		t.Errorf("a deleted fork's run: %d %s", r.Status, r.Raw)
	}
}

// TestActionsRunByApp: an App that triggers a run is its actor, as a bot.
func TestActionsRunByApp(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	addCheckApp(f, "rest-checks", "write")
	seq := f.event("rest-checks[bot]", prdomain.WorkflowRunRequested{
		Repo: world.RepoAPI, Path: world.CIWorkflow, Name: "CI", Event: "workflow_dispatch", SHA: statusHead(t, f), Branch: "rework-config", Title: "CI",
		Jobs: prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"x"}}},
	})
	r := f.get("", fmt.Sprintf("/repos/acme/api/actions/runs/%d", ids.Child(seq, 2)))
	wantStatus(t, r, http.StatusOK, "")
	if a := sub(t, r.object(t), "actor"); a["login"] != "rest-checks[bot]" || a["type"] != "Bot" {
		t.Errorf("actor %v", a)
	}
}

// TestActionsJob: a job is its check run, with its labels, runner and steps.
func TestActionsJob(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	for _, c := range []struct {
		job, name, status, conclusion, labels, runner, steps string
	}{
		{"queued/build", "build", "queued", "", "[self-hosted linux]", "<nil> <nil> <nil> <nil>", ""},
		{"queued/docs", "docs", "completed", "skipped", "[]", "<nil> <nil> <nil> <nil>", ""},
		{"running/build", "build", "in_progress", "", "[self-hosted linux]", "1 GitHub Actions 1 0 GitHub Actions", "compile in_progress <nil>, check queued <nil>, tidy queued <nil>"},
		{"passed/build", "build", "completed", "success", "[ubuntu-latest]", "1 GitHub Actions 1 0 GitHub Actions", "compile completed success, check completed success"},
		{"failed/build", "build", "completed", "failure", "[self-hosted linux]", "1 GitHub Actions 1 0 GitHub Actions", "compile completed success, check completed failure"},
		{"failed/" + rawMatrix, rawMatrix, "completed", "skipped", "[ubuntu-latest]", "<nil> <nil> <nil> <nil>", ""},
		{"mixed/" + rawMatrix, rawMatrix, "completed", "skipped", "[${{ matrix.os }}]", "<nil> <nil> <nil> <nil>", ""},
		{"stopped/build", "build", "completed", "cancelled", "[ubuntu-latest]", "<nil> <nil> <nil> <nil>", ""},
	} {
		j := f.read(t, f.jobPath(c.job))
		run, _, _ := strings.Cut(c.job, "/")
		conclusion, _ := j["conclusion"].(string)
		var steps []string
		for i, s := range subs(t, j, "steps") {
			s, _ := s.(map[string]any)
			steps = append(steps, fmt.Sprint(s["name"], " ", s["status"], " ", s["conclusion"]))
			if s["number"] != float64(i+1) || (s["started_at"] == nil) != (s["status"] == "queued") || (s["completed_at"] == nil) != (s["conclusion"] == nil) {
				t.Errorf("%s: step %v", c.job, s)
			}
		}
		got := fmt.Sprintln(j["name"], j["status"], conclusion, j["labels"], j["runner_id"], j["runner_name"], j["runner_group_id"], j["runner_group_name"], strings.Join(steps, ", "))
		if want := fmt.Sprintln(c.name, c.status, c.conclusion, c.labels, c.runner, c.steps); got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.job, got, want)
		}
		if j["run_id"] != float64(f.run[run]) || j["head_branch"] != "feature" || j["workflow_name"] != "CI & tests" || j["run_attempt"] != 1.0 {
			t.Errorf("%s is of run %v, %v %v %v", c.job, j["run_id"], j["head_branch"], j["workflow_name"], j["run_attempt"])
		}
		// The links work, and its check run is it.
		if r := f.read(t, checkPath(t, j, "run_url")); r["id"] != j["run_id"] {
			t.Errorf("%s: its run is %v", c.job, r["id"])
		}
		check := f.read(t, checkPath(t, j, "check_run_url"))
		for _, k := range []string{"id", "node_id", "html_url", "name", "head_sha", "status", "conclusion", "started_at", "completed_at"} {
			if check[k] != j[k] {
				t.Errorf("%s: its check run's %s is %v, its own %v", c.job, k, check[k], j[k])
			}
		}
	}
	queued := f.read(t, f.jobPath("queued/build"))
	if queued["started_at"] != queued["created_at"] || queued["completed_at"] != nil {
		t.Errorf("a queued job's times: %v", queued)
	}
}

// TestActionsJobsOutOfTime: what the clock did to the jobs nobody reported on.
// Documented: https://docs.github.com/en/actions/reference/limits
func TestActionsJobsOutOfTime(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	// Fourteen days on no job is stale, as another App's check run would be: one that no
	// self-hosted runner took was cancelled after a day, and one that ran after five,
	// with its steps, and one waits for a runner of GitHub's.
	if _, err := f.tw.AdvanceClock(14 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"queued/build": "completed cancelled 24h0m0s", "running/build": "completed cancelled 120h0m0s", "main/build": "queued <nil> 0s"} {
		j := f.read(t, f.jobPath(name))
		var took time.Duration
		if j["completed_at"] != nil {
			took = instant(t, j, "completed_at").Sub(instant(t, j, "started_at"))
		}
		if got := fmt.Sprint(j["status"], " ", j["conclusion"], " ", took); got != want {
			t.Errorf("%s after 14 days: %s, want %s", name, got, want)
		}
	}
	steps := make([]string, 0, 3)
	for _, s := range subs(t, f.read(t, f.jobPath("running/build")), "steps") {
		s, _ := s.(map[string]any)
		steps = append(steps, fmt.Sprint(s["name"], " ", s["status"], " ", s["conclusion"]))
	}
	if got := strings.Join(steps, ", "); got != "compile completed cancelled, check completed skipped, tidy completed skipped" {
		t.Errorf("the steps of a job out of time: %s", got)
	}
}

func instant(t *testing.T, o map[string]any, k string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, str(t, o, k))
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// TestActionsWorkflow: by ID and by file name, one that never ran too.
func TestActionsWorkflow(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	w := f.read(t, workflowPath)
	run := f.read(t, f.runPath("queued"))
	if w["id"] != run["workflow_id"] || w["url"] != run["workflow_url"] || w["name"] != "CI & tests" || w["path"] != ".github/workflows/ci.yml" || w["state"] != "active" ||
		w["html_url"] != "https://github.com/acme/api/blob/main/.github/workflows/ci.yml" ||
		w["badge_url"] != "https://github.com/acme/api/workflows/CI%20&%20tests/badge.svg" ||
		!strings.HasPrefix(str(t, w, "node_id"), "W_") {
		t.Errorf("%v", w)
	}
	first := strings.TrimSuffix(str(t, run, "created_at"), "Z") + ".000Z"
	if w["created_at"] != first || w["updated_at"] != first {
		t.Errorf("times %v %v, want %s", w["created_at"], w["updated_at"], first)
	}
	if by := f.get("", checkPath(t, w, "url")); by.Raw != f.get("", workflowPath).Raw {
		t.Errorf("by ID: %s", by.Raw)
	}
	for name, want := range map[string]struct {
		status  int
		message string
	}{
		".github%2Fworkflows%2Fci.yml":         {http.StatusNotImplemented, "not implemented: a workflow asked for by its path, not its file's name"},
		"nothing.yml":                          {http.StatusNotFound, "Not Found"},
		"CI.yml":                               {http.StatusNotFound, "Not Found"},
		"1":                                    {http.StatusNotFound, "Not Found"},
		"99999999999999999999":                 {http.StatusNotFound, "Not Found"},
		strconv.FormatInt(f.run["queued"], 10): {http.StatusNotFound, "Not Found"},
	} {
		wantStatus(t, f.get("", "/repos/acme/api/actions/workflows/"+name), want.status, want.message)
	}
	// It has no `name:`, so its name is its path.
	if w := f.read(t, "/repos/acme/api/actions/workflows/release.yml"); w["name"] != ".github/workflows/release.yml" || w["state"] != "active" {
		t.Errorf("a file that never ran: %v", w)
	}
}

// TestActionsViewers: a private repository's are a 404 to who can't see it or whose
// token lacks repo, and an App needs actions at read everywhere.
func TestActionsViewers(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	for _, a := range [][3]string{
		{"reader", `{"actions":"read","metadata":"read"}`, "vault"},
		{"elsewhere", `{"actions":"read","metadata":"read"}`, "api"},
		{"checker", `{"checks":"write","metadata":"read"}`, "vault"},
	} {
		f.append(eventlog.By("alice", orgdomain.AppRegistered{Slug: a[0], Name: a[0], Owner: "acme", URL: "https://acme.test/", Permissions: twintest.JSON[map[string]string](t, a[1])}),
			eventlog.By("alice", orgdomain.AppInstalled{App: a[0], Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{a[2]}, Permissions: twintest.JSON[map[string]string](t, a[1])}),
			eventlog.By("twin", orgdomain.TokenIssued{Token: a[0] + "-token", Login: a[0] + "[bot]"}))
	}
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "rita-public", Login: "rita", Scopes: []string{"public_repo"}}))
	const noGrant = "Resource not accessible by integration"
	for _, id := range []string{
		fmt.Sprintf("actions/runs/%d", f.run["vault"]), fmt.Sprintf("actions/jobs/%d", f.job["vault/build"]), "actions/workflows/ci.yml",
		"actions/runs", "actions/workflows/ci.yml/runs", "actions/workflows",
		fmt.Sprintf("actions/runs/%d/jobs", f.run["vault"]), fmt.Sprintf("actions/runs/%d/artifacts", f.run["vault"]),
	} {
		for viewer, want := range map[string]struct {
			status  int
			message string
		}{
			"token:alice-token":     {http.StatusOK, ""},
			"token:rita-token":      {http.StatusOK, ""},
			"token:reader-token":    {http.StatusOK, ""},
			"token:rita-public":     {http.StatusNotFound, "Not Found"},
			"token:erin-token":      {http.StatusNotFound, "Not Found"},
			"":                      {http.StatusNotFound, "Not Found"},
			"token:elsewhere-token": {http.StatusNotFound, "Not Found"},
			"token:checker-token":   {http.StatusForbidden, noGrant},
		} {
			r := f.get(viewer, "/repos/acme/vault/"+id)
			if want.status == http.StatusOK {
				wantStatus(t, r, http.StatusOK, "")
				continue
			}
			wantStatus(t, r, want.status, want.message)
		}
		if got := f.get("token:reader-token", "/repos/acme/vault/"+id).Header.Get("X-Accepted-Github-Permissions"); got != "actions=read" {
			t.Errorf("%s accepts the permissions %q", id, got)
		}
	}
	for _, path := range []string{f.runPath("queued"), f.jobPath("queued/build"), workflowPath,
		"/repos/acme/api/actions/runs?status=queued", workflowPath + "/runs", f.runPath("queued") + "/jobs", f.runPath("queued") + "/artifacts"} {
		for viewer, status := range map[string]int{
			"": http.StatusOK, "token:erin-token": http.StatusOK, "token:rita-public": http.StatusOK,
			"token:reader-token": http.StatusOK, "token:checker-token": http.StatusOK, // which has no actions:read, and needs none
		} {
			if r := f.get(viewer, path); r.Status != status {
				t.Errorf("%s as %q: %d %s", path, viewer, r.Status, r.Raw)
			}
		}
	}
	// What is another repository's, or no job.
	for _, path := range []string{
		fmt.Sprintf("/repos/acme/api/actions/runs/%d", f.run["vault"]),
		fmt.Sprintf("/repos/acme/api/actions/jobs/%d", f.job["vault/build"]),
		f.jobPath("another App's"), "/repos/acme/api/actions/runs/abc", "/repos/acme/api/actions/jobs/1",
	} {
		wantStatus(t, f.get("token:alice-token", path), http.StatusNotFound, "Not Found")
	}
}
