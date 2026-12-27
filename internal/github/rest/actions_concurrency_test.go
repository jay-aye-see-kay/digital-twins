package rest

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const groupsPath = "/repos/acme/api/actions/concurrency_groups"

// groupsWorld is newActionsWorld with three runs more on feature: holds has the group
// CI-refs/heads/main, waits is behind it, and jobs has two jobs in the group prod and one in
// staging, the last of prod behind the first.
func groupsWorld(t *testing.T) actionsWorld {
	t.Helper()
	f := newActionsWorld(t)
	head := str(t, f.read(t, f.runPath("queued")), "head_sha")
	run := func(name string, group *prdomain.Concurrency, jobs ...prdomain.PlannedJob) {
		for i := range jobs {
			jobs[i].Name, jobs[i].Labels = jobs[i].Key, []string{"x"}
		}
		seq := f.event("alice", prdomain.WorkflowRunRequested{
			Repo: "acme/api", Path: ".github/workflows/deploy.yml", Name: "Deploy", Event: "push", SHA: head, Branch: "feature", Title: name, Concurrency: group, Jobs: jobs,
		})
		f.run[name] = ids.Child(seq, 2)
		for i, j := range subs(t, f.read(t, f.runPath(name)+"/jobs"), "jobs") {
			j, _ := j.(map[string]any)
			f.job[name+"/"+jobs[i].Key] = int64(num(t, j, "id"))
		}
	}
	prod := func(group string) *prdomain.Concurrency { return &prdomain.Concurrency{Group: group} }
	run("holds", prod("CI-refs/heads/main"), prdomain.PlannedJob{Key: "a"})
	run("waits", prod("ci-refs/heads/main"), prdomain.PlannedJob{Key: "a"}, prdomain.PlannedJob{Key: "b", Concurrency: prod("other")})
	run("jobs", nil, prdomain.PlannedJob{Key: "a", Concurrency: prod("prod")}, prdomain.PlannedJob{Key: "b", Concurrency: prod("Prod")}, prdomain.PlannedJob{Key: "c", Concurrency: prod("staging")})
	return f
}

// TestActionsPending: a run that waits for its group, and its jobs, are pending wherever they
// are read, until the run that holds it is over.
// https://docs.github.com/en/pull-requests/reference/status-checks#check-statuses-and-conclusions
func TestActionsPending(t *testing.T) {
	t.Parallel()
	f := groupsWorld(t)
	check := fmt.Sprintf("/repos/acme/api/check-runs/%d", f.job["waits/a"])
	suite := fmt.Sprintf("/repos/acme/api/check-suites/%d", int64(num(t, f.read(t, f.runPath("waits")), "check_suite_id")))
	reads := func(want string, listed string) {
		t.Helper()
		for _, path := range []string{f.runPath("waits"), f.jobPath("waits/a"), check, suite} {
			if o := f.read(t, path); o["status"] != want || o["conclusion"] != nil {
				t.Errorf("%s is %v %v, want %s", path, o["status"], o["conclusion"], want)
			}
		}
		if got := f.names(t, f.get("", runsPath+"?status=pending")); got != listed {
			t.Errorf("the pending runs are %q, want %q", got, listed)
		}
	}
	job := f.read(t, f.jobPath("waits/a"))
	if job["started_at"] != job["created_at"] || job["runner_id"] != nil || job["completed_at"] != nil {
		t.Errorf("%v", job)
	}
	reads("pending", "waits")
	wantStatus(t, f.send(http.MethodPost, "token:alice-token", f.runPath("holds")+"/cancel", ""), http.StatusAccepted, "")
	reads("queued", "")
	wantStatus(t, f.send(http.MethodPost, "token:alice-token", "/repos/acme/api/check-runs", `{"name":"x","head_sha":"`+str(t, job, "head_sha")+`","status":"pending"}`), http.StatusForbidden, "")
}

// TestActionsConcurrencyGroups: the three operations, by the pinned descriptions' words, in
// both versions. Nothing of them was seen of GitHub's.
// https://docs.github.com/en/rest/actions/concurrency-groups
func TestActionsConcurrencyGroups(t *testing.T) { //nolint:funlen,gocognit // one world, read each way
	t.Parallel()
	f := groupsWorld(t)
	ci := groupsPath + "/" + url.PathEscape("CI-refs/heads/main")
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		data, err := os.ReadFile("../../../specs/github/api.github.com." + version + ".json") //nolint:gosec // G304: a fixed path under specs/github, the version is a constant of this test
		if err != nil {
			t.Skipf("the pinned description isn't here (run specs/github/refresh.sh): %v", err)
		}
		schemas := webhooktest.FromDescription(t, data, "")
		for path, schema := range map[string]string{
			groupsPath: "concurrency-group-list", ci: "concurrency-group", groupsPath + "/prod": "concurrency-group",
			f.runPath("waits") + "/concurrency_groups": "concurrency-group-run-list", f.runPath("jobs") + "/concurrency_groups": "concurrency-group-run-list",
		} {
			r := f.get("", path, "X-GitHub-Api-Version", version)
			wantStatus(t, r, http.StatusOK, "")
			for _, p := range schemas.Schema(schema, []byte(r.Raw)) {
				if !strings.Contains(p, "job_") {
					t.Errorf("%s, %s: %s", version, path, p)
				}
			}
		}
	}

	members := func(o map[string]any) string {
		in := subs(t, o, "group_members")
		out := make([]string, 0, len(in))
		for _, m := range in {
			m, _ := m.(map[string]any)
			line := fmt.Sprintf("%v %v", m["run_name"], m["status"])
			for name, id := range f.run {
				if id == int64(num(t, m, "run_id")) {
					line = fmt.Sprintf("%s %v", name, m["status"])
				}
			}
			if m["job_id"] != nil {
				line += fmt.Sprintf(" %v", m["job_name"])
				if f.read(t, checkPath(t, m, "job_url"))["html_url"] != m["job_html_url"] {
					t.Errorf("%v", m)
				}
			}
			if f.read(t, checkPath(t, m, "run_url"))["html_url"] != m["run_html_url"] {
				t.Errorf("%v", m)
			}
			if m["position"] != nil {
				line += fmt.Sprintf(" at %v", m["position"])
				if ahead := subs(t, f.read(t, checkPath(t, m, "position_url")), "group_members"); len(ahead)-1 != num(t, m, "position") {
					t.Errorf("%v: %d are ahead of it, with it", m, len(ahead))
				}
			}
			out = append(out, line)
		}
		return strings.Join(out, ", ")
	}
	groups := func(path string) (names []string, in []string, link string) {
		t.Helper()
		r := f.get("", path)
		wantStatus(t, r, http.StatusOK, "")
		if n := num(t, r.object(t), "total_count"); n != 3 && strings.HasPrefix(path, groupsPath) {
			t.Errorf("%s counts %v", path, n)
		}
		for _, g := range subs(t, r.object(t), "concurrency_groups") {
			g, _ := g.(map[string]any)
			names = append(names, str(t, g, "group_name"))
			if g["group_members"] != nil {
				in = append(in, members(g))
			} else if live := f.read(t, checkPath(t, g, "group_url")); live["group_name"] != g["group_name"] {
				t.Errorf("%v leads to %v", g, live)
			}
		}
		return names, in, r.Header.Get("Link")
	}
	if names, _, link := groups(groupsPath); !slices.Equal(names, []string{"staging", "prod", "CI-refs/heads/main"}) || link != "" {
		t.Errorf("%q, %q", names, link)
	}
	_, _, link := groups(groupsPath + "?per_page=2")
	if names, _, end := groups(nextOf(t, link, "next")); !slices.Equal(names, []string{"CI-refs/heads/main"}) || end != "" || strings.Contains(link, `"prev"`) {
		t.Errorf("the second page has %q, and its link is %q", names, end)
	}
	for path, want := range map[string]string{
		ci: "holds in_progress, waits pending", strings.ToLower(ci): "holds in_progress, waits pending", groupsPath + "/PROD": "jobs in_progress a, jobs pending b",
		ci + fmt.Sprintf("?ahead_of_run=%d", f.run["holds"]):                   "holds in_progress",
		ci + fmt.Sprintf("?ahead_of_run=%d", f.run["waits"]):                   "holds in_progress, waits pending",
		groupsPath + fmt.Sprintf("/prod?ahead_of_job=%d", f.job["jobs/a"]):     "jobs in_progress a",
		groupsPath + fmt.Sprintf("/prod?ahead_of_job=%d&x=y", f.job["jobs/b"]): "jobs in_progress a, jobs pending b",
	} {
		o := f.read(t, path)
		if got := members(o); got != want || num(t, o, "total_count") != strings.Count(want, ",")+1 {
			t.Errorf("%s: %s, counting %v, want %s", path, got, o["total_count"], want)
		}
	}
	for path, want := range map[string]struct {
		status  int
		message string
	}{
		groupsPath + "/nothing":                                                           {http.StatusNotFound, "Not Found"},
		groupsPath + "/other":                                                             {http.StatusNotFound, "Not Found"}, // which a job that waits will come into
		ci + fmt.Sprintf("?ahead_of_job=%d", f.job["holds/a"]):                            {http.StatusUnprocessableEntity, msgNotInGroup},
		groupsPath + fmt.Sprintf("/prod?ahead_of_run=%d", f.run["jobs"]):                  {http.StatusUnprocessableEntity, msgNotInGroup},
		groupsPath + "/prod?ahead_of_run=1&ahead_of_job=2":                                {http.StatusUnprocessableEntity, msgAheadOfBoth},
		groupsPath + "/prod?ahead_of_run=x":                                               {http.StatusNotImplemented, "not implemented: GitHub's answer to ahead_of_run=x"},
		groupsPath + "?after=x":                                                           {http.StatusNotImplemented, "not implemented: a cursor the twin didn't give"},
		f.runPath("jobs") + "/concurrency_groups?after=x":                                 {http.StatusNotImplemented, "not implemented: a cursor the twin didn't give"},
		"/repos/acme/api/actions/runs/1/concurrency_groups":                               {http.StatusNotFound, "Not Found"},
		fmt.Sprintf("/repos/acme/api/actions/runs/%d/concurrency_groups", f.run["vault"]): {http.StatusNotFound, "Not Found"},
	} {
		wantStatus(t, f.get("", path), want.status, want.message)
	}

	ofRun := f.runPath("jobs") + "/concurrency_groups"
	if names, in, _ := groups(ofRun); !slices.Equal(names, []string{"prod", "staging"}) || !slices.Equal(in, []string{"jobs in_progress a at 0, jobs pending b at 1", "jobs in_progress c at 0"}) {
		t.Errorf("%q with %q", names, in)
	}
	if names, in, _ := groups(f.runPath("waits") + "/concurrency_groups"); !slices.Equal(names, []string{"ci-refs/heads/main", "other"}) || !slices.Equal(in, []string{"waits pending at 1", ""}) {
		t.Errorf("%q with %q", names, in)
	}

	wantStatus(t, f.send(http.MethodPost, "token:alice-token", f.runPath("jobs")+"/force-cancel", ""), http.StatusAccepted, "")
	wantStatus(t, f.get("", groupsPath+"/prod"), http.StatusNotFound, "Not Found")
	if names, in, _ := groups(ofRun); !slices.Equal(names, []string{"prod", "staging"}) || !slices.Equal(in, []string{"", ""}) {
		t.Errorf("over, its groups are %q with %q", names, in)
	}
	if r := f.event(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: f.job["holds/a"], Conclusion: prdomain.ConclusionCancelled}); r == 0 {
		t.Error("holds goes on")
	}
	if got := members(f.read(t, ci)); got != "waits in_progress" {
		t.Errorf("then %s", got)
	}
}

// TestActionsNoGroups: the base world's runs name no group, which is an empty list and no null.
func TestActionsNoGroups(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	runs := subs(t, f.get("token:"+world.Token(world.Alice), runsPath).object(t), "workflow_runs")
	run, _ := runs[0].(map[string]any)
	for _, path := range []string{groupsPath, checkPath(t, run, "url") + "/concurrency_groups"} {
		r := f.get("token:"+world.Token(world.Alice), path)
		wantStatus(t, r, http.StatusOK, "")
		if o := r.object(t); num(t, o, "total_count") != 0 || len(subs(t, o, "concurrency_groups")) != 0 || r.Header.Get("Link") != "" {
			t.Errorf("%s: %s", path, r.Raw)
		}
	}
}

// TestActionsConcurrencyPages: a run's groups by name, forward by after and back by before.
func TestActionsConcurrencyPages(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	jobs := make(prdomain.Plan, 6)
	for i, name := range []string{"e", "b", "d", "a", "c", "B"} {
		jobs[i] = prdomain.PlannedJob{Key: "j" + strconv.Itoa(i), Name: name, Labels: []string{"x"}, Concurrency: &prdomain.Concurrency{Group: name}}
	}
	seq := f.event("alice", prdomain.WorkflowRunRequested{
		Repo: "acme/api", Path: ".github/workflows/deploy.yml", Name: "Deploy", Event: "push", SHA: str(t, f.read(t, f.runPath("queued")), "head_sha"), Branch: "feature", Title: "x", Jobs: jobs,
	})
	page := func(path string) (string, string) {
		t.Helper()
		r := f.get("", path)
		wantStatus(t, r, http.StatusOK, "")
		listed := subs(t, r.object(t), "concurrency_groups")
		names := make([]string, len(listed))
		for i, g := range listed {
			g, _ := g.(map[string]any)
			names[i] = str(t, g, "group_name")
		}
		return strings.Join(names, " "), r.Header.Get("Link")
	}
	first := fmt.Sprintf("/repos/acme/api/actions/runs/%d/concurrency_groups?per_page=2", ids.Child(seq, 2))
	names, link := page(first)
	if names != "a b" || strings.Contains(link, "prev") {
		t.Fatalf("%q, %q", names, link)
	}
	second := nextOf(t, link, "next")
	if names, link = page(second); names != "c d" || strings.Contains(link, "prev") {
		t.Fatalf("%q, %q", names, link)
	}
	third := nextOf(t, link, "next")
	if names, end := page(third); names != "e" || end != "" {
		t.Errorf("%q, %q", names, end)
	}
	names, link = page(strings.Replace(third, "after=", "before=", 1)) // before the last of the second page
	if names != "b c" {
		t.Errorf("back: %q", names)
	}
	if names, link = page(nextOf(t, link, "prev")); names != "a" || strings.Contains(link, "prev") {
		t.Errorf("and back: %q, %q", names, link)
	}
	if names, _ = page(nextOf(t, link, "next")); names != "b c" {
		t.Errorf("forward again: %q", names)
	}
	wantStatus(t, f.get("", first+"&after=x&before=y"), http.StatusNotImplemented, "")
}

// nextOf is the path that a Link header has for a rel.
func nextOf(t *testing.T, link, rel string) string {
	t.Helper()
	for part := range strings.SplitSeq(link, ", ") {
		to, is, _ := strings.Cut(part, "; ")
		if is == fmt.Sprintf("rel=%q", rel) {
			u, err := url.Parse(strings.Trim(to, "<>"))
			if err != nil {
				t.Fatal(err)
			}
			return u.RequestURI()
		}
	}
	t.Fatalf("%q has no %s", link, rel)
	return ""
}
