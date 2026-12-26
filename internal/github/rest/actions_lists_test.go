package rest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/readtrace"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

const runsPath = "/repos/acme/api/actions/runs"

// newestFirst are acme/api's runs of newActionsWorld as they are listed.
const newestFirst = "tag main fork skipped stopped mixed failed passed running queued"

// names are the runs of a list, by the world's names.
func (f actionsWorld) names(t *testing.T, r reply) string {
	t.Helper()
	wantStatus(t, r, http.StatusOK, "")
	of := map[int64]string{}
	for name, id := range f.run {
		of[id] = name
	}
	runs := subs(t, r.object(t), "workflow_runs")
	out := make([]string, 0, len(runs))
	for _, run := range runs {
		run, _ := run.(map[string]any)
		out = append(out, of[int64(num(t, run, "id"))])
	}
	return strings.Join(out, " ")
}

// TestActionsRunFilters: each filter of the two lists of runs, alone and with others,
// and that total_count counts what it keeps.
func TestActionsRunFilters(t *testing.T) { //nolint:funlen // a table of every filter
	t.Parallel()
	f := newActionsWorld(t)
	seq := f.event("alice", prdomain.WorkflowRunRequested{
		Repo: "acme/api", Path: ".github/workflows/release.yml", Name: "Release", Event: "workflow_dispatch", SHA: str(t, f.read(t, f.runPath("main")), "head_sha"),
		Branch: "main", Title: "Release", Jobs: prdomain.Plan{{Key: "ship", Name: "ship", Labels: []string{"x"}}},
	})
	f.run["release"] = ids.Child(seq, 2)
	all := "release " + newestFirst
	made := func(run string) string { return str(t, f.read(t, f.runPath(run)), "created_at") }
	second := func(run string, add time.Duration) string {
		at, err := time.Parse(time.RFC3339, made(run))
		if err != nil {
			t.Fatal(err)
		}
		return at.Add(add).Format(time.RFC3339)
	}
	day := made("queued")[:len("2026-11-28")]
	if made("tag")[:len(day)] != day || made("release")[:len(day)] == day {
		t.Fatalf("the story's days: %s, %s, %s", made("queued"), made("tag"), made("release"))
	}
	head, _ := f.read(t, f.runPath("queued"))["head_sha"].(string)
	fork, _ := f.read(t, f.runPath("fork"))["head_sha"].(string)
	for query, want := range map[string]string{
		"": all,

		"actor=alice":                   strings.Replace(all, " fork", "", 1),
		"actor=DAVE":                    "fork",
		"actor=erin":                    "",
		"actor=nobody-has-this":         "",
		"branch=feature":                "skipped stopped mixed failed passed running queued",
		"branch=fix":                    "fork",
		"branch=v1":                     "tag",
		"branch=Feature":                "",
		"event=pull_request":            "fork skipped passed running queued",
		"event=workflow_dispatch":       "release",
		"event=schedule":                "",
		"head_sha=" + fork:              "fork",
		"head_sha=" + head:              "skipped stopped mixed failed passed running queued",
		"head_sha=" + sha40:             "",
		"exclude_pull_requests=true":    all,
		"event=push&branch=feature":     "stopped mixed failed",
		"actor=alice&status=completed":  "skipped stopped mixed failed passed",
		"check_suite_id=1":              "",
		"branch=feature&status=skipped": "skipped",
		fmt.Sprintf("check_suite_id=%d", f.run["passed"]-1): "passed",

		// Statuses, then conclusions, in one parameter.
		"status=queued":          "release tag main fork queued",
		"status=in_progress":     "running",
		"status=completed":       "skipped stopped mixed failed passed",
		"status=success":         "passed",
		"status=failure":         "mixed failed",
		"status=cancelled":       "stopped",
		"status=skipped":         "skipped",
		"status=timed_out":       "",
		"status=stale":           "",
		"status=action_required": "",
		"status=neutral":         "",
		"status=requested":       "",
		"status=waiting":         "",
		"status=pending":         "",

		// A day is all of it, a time its second.
		"created=" + day:                                          newestFirst,
		"created=>" + day:                                         "release",
		"created=>=" + day:                                        all,
		"created=<" + day:                                         "",
		"created=<=" + day:                                        newestFirst,
		"created=" + day + ".." + day:                             newestFirst,
		"created=" + day + "..*":                                  all,
		"created=*.." + day:                                       newestFirst,
		"created=" + made("passed"):                               "passed",
		"created=>" + made("passed"):                              "release tag main fork skipped stopped mixed failed",
		"created=>=" + made("passed"):                             "release tag main fork skipped stopped mixed failed passed",
		"created=<" + made("passed"):                              "running queued",
		"created=<=" + made("passed"):                             "passed running queued",
		"created=2030-01-01..2030-02-01":                          "",
		"created=2027-01-01..2026-01-01":                          "",
		"status=queued&created=" + day:                            "tag main fork queued",
		"created=" + made("running") + ".." + second("passed", 0): "passed running",
		// 09:00 in UTC is 19:00 ten hours ahead.
		"created=<" + strings.Replace(second("passed", 10*time.Hour), "Z", "%2B10:00", 1): "running queued",
	} {
		r := f.get("", runsPath+"?"+query)
		if got := f.names(t, r); got != want {
			t.Errorf("%s\n got %s\nwant %s", query, got, want)
		} else if n := num(t, r.object(t), "total_count"); n != len(strings.Fields(want)) {
			t.Errorf("%s: total_count %d of %s", query, n, got)
		}
		if got, want := f.names(t, f.get("", workflowPath+"/runs?"+query)), strings.TrimPrefix(strings.TrimPrefix(want, "release"), " "); got != want {
			t.Errorf("of the workflow, %s\n got %s\nwant %s", query, got, want)
		}
	}
	release := f.read(t, "/repos/acme/api/actions/workflows/release.yml")
	if got := f.names(t, f.get("", checkPath(t, release, "url")+"/runs")); got != "release" {
		t.Errorf("a workflow's runs, by its ID: %s", got)
	}

	// What GitHub makes of these isn't known: another list than was asked for would be
	// a lie.
	for _, query := range []string{
		"actor=", "branch=", "event=", "status=", "created=", "head_sha=", "check_suite_id=",
		"status=bogus", "status=Success", "status=startup_failure", "head_sha=" + head[:7], "head_sha=main", "check_suite_id=x", "check_suite_id=0", "check_suite_id=-1",
		"created=yesterday", "created=2026", "created=2026-11-28T09:00:00+10:00", "exclude_pull_requests=yes",
	} {
		r := f.get("", runsPath+"?"+query)
		name, _, _ := strings.Cut(query, "=")
		if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "GitHub's answer to "+name+"=") {
			t.Errorf("%s: %d %s", query, r.Status, r.Raw)
		}
	}
	// After 14 days no run is stale: those waiting for GitHub's runners still do, and the
	// others' time ran out.
	if _, _, err := f.tw.AdvanceClock(14 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]string{"stale": "", "queued": "tag main fork", "in_progress": "", "cancelled": "release stopped running queued"} {
		if got := f.names(t, f.get("", runsPath+"?status="+state)); got != want {
			t.Errorf("%s after 14 days: %s, want %s", state, got, want)
		}
	}
}

const sha40 = "0123456789012345678901234567890123456789"

// pages reads a list of runs page by page to its end, and compares each run with the
// same one read alone. It returns their IDs, in order.
func (f actionsWorld) pages(t *testing.T, version, query string, total int) (seen []string) {
	t.Helper()
	get := func(path string) reply {
		t.Helper()
		r := f.get("token:erin-token", path, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		return r
	}
	for page, next := 1, true; next; page++ {
		r := get(fmt.Sprintf("%s?page=%d&%s", runsPath, page, query))
		o := r.object(t)
		if n := num(t, o, "total_count"); n != total {
			t.Errorf("page %d: total_count %d", page, n)
		}
		for _, run := range subs(t, o, "workflow_runs") {
			run, _ := run.(map[string]any)
			id := num(t, run, "id")
			alone := get(fmt.Sprintf("%s/%d?%s", runsPath, id, query)).object(t)
			if !reflect.DeepEqual(alone, run) {
				t.Errorf("run %d\nlisted %v\n alone %v", id, run, alone)
			}
			seen = append(seen, strconv.Itoa(id))
		}
		next = strings.Contains(r.Header.Get("Link"), `rel="next"`)
	}
	return seen
}

// TestActionsRunsAreTheirOwn: a page has each run as it is read alone, in both
// versions, whatever the page; pages are the list cut up; and a page with a run that
// can't be represented is refused by name, and no other.
func TestActionsRunsAreTheirOwn(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	want := strings.Fields(newestFirst)
	for i, name := range want {
		want[i] = strconv.FormatInt(f.run[name], 10)
	}
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		for _, query := range []string{"per_page=3", "per_page=4&exclude_pull_requests=true"} {
			if seen := f.pages(t, version, query, len(want)); !slices.Equal(seen, want) {
				t.Errorf("page by page: %v, want %v", seen, want)
			}
		}
	}

	f.append(`{"actor":"dave","type":"repo_deleted","payload":{"repo":"dave/api"}}`)
	refused := fmt.Sprintf("which is workflow run %d of this page", f.run["fork"])
	for _, query := range []string{"", "per_page=3", "status=queued"} {
		r := f.get("", runsPath+"?"+query)
		if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "head_repository") || !strings.Contains(r.Raw, refused) {
			t.Errorf("%s, with a deleted fork's run: %d %s", query, r.Status, r.Raw)
		}
	}
	for query, want := range map[string]string{"per_page=3&page=2": "skipped stopped mixed", "actor=alice": strings.Replace(newestFirst, " fork", "", 1)} {
		if got := f.names(t, f.get("", runsPath+"?"+query)); got != want {
			t.Errorf("%s, without it: %s", query, got)
		}
	}
}

// TestActionsRunsCounted: a list with a filter has 1,000 runs at most, and counts 2,500
// at most, its last page too (observed); one without has and counts them all. A page
// takes as many statements whatever its size.
func TestActionsRunsCounted(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := statusHead(t, f)
	const more = 2600
	var lines strings.Builder
	for range more {
		fmt.Fprintf(&lines, `{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/api","path":".github/workflows/many.yml","name":"Many","event":"schedule","sha":%q,"branch":"rework-config","title":"T","jobs":[{"key":"a","name":"a","labels":["x"]}]}}`+"\n", head)
	}
	f.append(lines.String())
	for _, c := range []struct {
		path        string
		rows, total int
		last        string
	}{
		{runsPath + "?per_page=100", 100, more + 2, "page=27"},
		{runsPath + "?per_page=100&page=27", 2, more + 2, ""},
		{runsPath + "?per_page=100&event=schedule", 100, 2500, "page=25"},
		{runsPath + "?per_page=100&status=queued&page=10", 100, 2500, "page=25"},
		{runsPath + "?per_page=100&status=queued&page=11", 0, 2500, "page=25"},
		{runsPath + "?event=schedule&page=34", 10, 2500, "page=84"}, // 990 to 1,000, of 30 a page
		{"/repos/acme/api/actions/workflows/many.yml/runs?per_page=100", 100, more, "page=26"},
		{"/repos/acme/api/actions/workflows/many.yml/runs?per_page=100&branch=rework-config&page=11", 0, 2500, "page=25"},
	} {
		r := f.get("", c.path)
		wantStatus(t, r, http.StatusOK, "")
		o, link := r.object(t), r.Header.Get("Link")
		if rows := len(subs(t, o, "workflow_runs")); rows != c.rows || num(t, o, "total_count") != c.total {
			t.Errorf("%s: %d runs of %v, want %d of %d", c.path, rows, o["total_count"], c.rows, c.total)
		}
		if last := c.last + `>; rel="last"`; c.last != "" && !strings.Contains(link, last) || c.last == "" && strings.Contains(link, `rel="last"`) {
			t.Errorf("%s: Link %s", c.path, link)
		}
	}
	statements := func(query string) int {
		tr := readtrace.New()
		if err := f.tw.Traced(tr, func() error {
			w := httptest.NewRecorder()
			f.h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, runsPath+"?"+query, nil))
			if w.Code != http.StatusOK {
				t.Errorf("%s: %d", query, w.Code)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return len(tr.Reads())
	}
	if few, many := statements("event=schedule&per_page=2"), statements("event=schedule&per_page=100"); few != many || few == 0 {
		t.Errorf("a page of 2 took %d statements and one of 100 %d", few, many)
	}
}

// TestActionsJobs: a run's jobs, oldest first, each as it is read alone.
func TestActionsJobs(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	for run, want := range map[string][]string{
		"queued": {"build", "docs"}, "running": {"build", "docs"}, "failed": {"build", "docs", rawMatrix}, "skipped": {"docs"},
	} {
		for _, query := range []string{"", "?filter=latest", "?filter=all"} { // one attempt: the same
			o := f.read(t, f.runPath(run)+"/jobs"+query)
			var got []string
			for _, j := range subs(t, o, "jobs") {
				j, _ := j.(map[string]any)
				got = append(got, str(t, j, "name"))
				alone := f.read(t, checkPath(t, j, "url"))
				for _, k := range slices.Sorted(maps.Keys(alone)) {
					if fmt.Sprint(alone[k]) != fmt.Sprint(j[k]) {
						t.Errorf("%s of %s: %s is %v, alone %v", j["name"], run, k, j[k], alone[k])
					}
				}
			}
			if !slices.Equal(got, want) || num(t, o, "total_count") != len(want) {
				t.Errorf("%s%s: %v of %v, want %v", run, query, got, o["total_count"], want)
			}
		}
	}
	second := f.get("", f.runPath("queued")+"/jobs?per_page=1&page=2")
	if jobs := subs(t, second.object(t), "jobs"); len(jobs) != 1 || jobs[0].(map[string]any)["name"] != "docs" || //nolint:forcetypeassert // a JSON object
		!strings.HasSuffix(second.Header.Get("Link"), "/jobs?per_page=1&page=1>; rel=\"first\"") {
		t.Errorf("the second page: %s %s", second.Header.Get("Link"), second.Raw)
	}
	r := f.get("", f.runPath("mixed")+"/jobs")
	if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, "(A21)") || !strings.Contains(r.Raw, fmt.Sprintf("which is job %d of this page", f.job["mixed/"+rawMatrix])) {
		t.Errorf("a skipped matrix of several labels: %d %s", r.Status, r.Raw)
	}
	if first := f.read(t, f.runPath("mixed")+"/jobs?per_page=1"); num(t, first, "total_count") != 2 {
		t.Errorf("the page before it: %v", first)
	}
	wantStatus(t, f.get("", f.runPath("queued")+"/jobs?filter=first"), http.StatusNotImplemented, "not implemented: GitHub's answer to filter=first in a list of jobs")
	for _, id := range []string{"1", "abc", strconv.FormatInt(f.run["vault"], 10), strconv.FormatInt(f.run["queued"]-1, 10)} {
		wantStatus(t, f.get("token:alice-token", runsPath+"/"+id+"/jobs"), http.StatusNotFound, "Not Found")
	}
}

// TestActionsWorkflows: the list is refused while a file of the default branch that
// never ran would be missing from it, and only then.
func TestActionsWorkflows(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	const path = "/repos/acme/api/actions/workflows"
	wantStatus(t, f.get("", path), http.StatusNotImplemented,
		"not implemented: the list of workflows, which would lack .github/workflows/release.yml, on the default branch and never run: the twin doesn't read workflow files yet")
	commit := func(typ, file, more string) {
		f.append(fmt.Sprintf(`{"actor":"alice","type":%q,"payload":{"repo":"acme/api","branch":"main","path":%q,"message":"m"%s}}`, typ, file, more))
	}
	// What is no workflow file doesn't count, nor one on another branch.
	commit("file_committed", ".github/workflows/README.md", `,"content_base64":"eA=="`)
	commit("file_committed", ".github/workflows/shared/deep.yml", `,"content_base64":"eA=="`)
	f.append(fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/api","path":".github/workflows/release.yml","name":"Release","event":"push","sha":%q,"branch":"main","title":"T","jobs":[{"key":"a","name":"a","labels":["x"]}]}}`,
		str(t, f.read(t, f.runPath("main")), "head_sha")))
	o := f.read(t, path)
	listed := subs(t, o, "workflows")
	got := make([]string, 0, len(listed))
	for _, w := range listed {
		w, _ := w.(map[string]any)
		got = append(got, str(t, w, "name"))
		if alone := f.read(t, checkPath(t, w, "url")); fmt.Sprint(alone) != fmt.Sprint(w) {
			t.Errorf("listed %v, alone %v", w, alone)
		}
	}
	if fmt.Sprint(got) != "[CI & tests Release]" || num(t, o, "total_count") != 2 {
		t.Errorf("%v of %v", got, o["total_count"])
	}
	one := f.get("", path+"?per_page=1&page=2")
	if list := subs(t, one.object(t), "workflows"); len(list) != 1 || num(t, one.object(t), "total_count") != 2 || !strings.Contains(one.Header.Get("Link"), `page=1>; rel="prev"`) {
		t.Errorf("the second page: %s %s", one.Header.Get("Link"), one.Raw)
	}
	// Whichever page is asked for, as the count would be wrong too.
	commit("file_committed", ".github/workflows/new.yaml", `,"content_base64":"eA=="`)
	if r := f.get("", path+"?per_page=1"); r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, ".github/workflows/new.yaml") {
		t.Errorf("another file that never ran: %d %s", r.Status, r.Raw)
	}
	if o := f.read(t, "/repos/dave/api/actions/workflows"); num(t, o, "total_count") != 0 {
		t.Errorf("a repository without workflows: %v", o)
	}
}

// TestActionsArtifacts: a run has none, as no event says it left one; what is no run
// is a 404.
func TestActionsArtifacts(t *testing.T) {
	t.Parallel()
	f := newActionsWorld(t)
	for _, query := range []string{"", "?per_page=100", "?name=logs&direction=asc"} {
		if r := f.get("", f.runPath("passed")+"/artifacts"+query); r.Status != http.StatusOK || strings.TrimSpace(r.Raw) != `{"total_count":0,"artifacts":[]}` {
			t.Errorf("%s: %d %s", query, r.Status, r.Raw)
		}
	}
	for _, id := range []int64{1, f.run["vault"]} {
		wantStatus(t, f.get("token:alice-token", fmt.Sprintf("%s/%d/artifacts", runsPath, id)), http.StatusNotFound, "Not Found")
	}
}

// publicList is a list of runs or of jobs of a public repository, as it was answered.
type publicList struct {
	what, url, link string
	keys            []string
	total           int
	runs, jobs      []map[string]any
}

func publicLists(t *testing.T) (out []publicList) {
	t.Helper()
	testinput.Files(t, publicCI)
	files, err := filepath.Glob(filepath.Join(publicCI, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		data, err := os.ReadFile(name) //nolint:gosec // G304: the repository's own files
		if err != nil {
			t.Fatal(err)
		}
		var x struct {
			Request struct {
				URL string `json:"url"`
			} `json:"request"`
			Response struct {
				Headers [][2]string     `json:"headers"`
				Body    json.RawMessage `json:"body"`
			} `json:"response"`
		}
		if err := json.Unmarshal(data, &x); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var body map[string]json.RawMessage
		if json.Unmarshal(x.Response.Body, &body) != nil || body["workflow_runs"] == nil && body["jobs"] == nil {
			continue // a note, or another answer
		}
		l := publicList{what: filepath.Base(name)[:3], url: x.Request.URL, keys: slices.Sorted(maps.Keys(body))}
		for key, into := range map[string]any{"total_count": &l.total, "workflow_runs": &l.runs, "jobs": &l.jobs} {
			if body[key] != nil {
				if err := json.Unmarshal(body[key], into); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
		}
		for _, h := range x.Response.Headers {
			if h[0] == "link" {
				l.link = h[1]
			}
		}
		out = append(out, l)
	}
	return out
}

// TestActionsListsMatchPublic: what the lists of public repositories show and the
// twin's do (docs/public-ci.md): their keys, where total_count stops, and the links,
// which the twin's own function makes to the letter.
func TestActionsListsMatchPublic(t *testing.T) {
	t.Parallel()
	stop, linked := 0, 0
	for _, l := range publicLists(t) {
		if len(l.keys) != 2 || l.runs != nil && l.total > filteredRunsCounted {
			t.Errorf("%s has %v, and counts %d", l.what, l.keys, l.total)
		}
		if l.total == filteredRunsCounted {
			stop++
		}
		if l.link == "" {
			continue
		}
		linked++
		path, _, _ := strings.Cut(strings.TrimPrefix(l.link, "<https://api.github.com"), "?")
		u, err := url.Parse(l.url)
		if err != nil {
			t.Fatal(err)
		}
		x := &exchange{api: "https://api.github.com", rawQuery: u.RawQuery}
		pg, err := x.paginate(u.Query().Get("per_page"), u.Query().Get("page"))
		if err != nil {
			t.Fatal(err)
		}
		if got := x.link(path, pg, l.total); got != l.link {
			t.Errorf("%s: Link\n got %s\nwant %s", l.what, got, l.link)
		}
	}
	if stop != 6 || linked != 12 {
		t.Errorf("%d lists that stop at %d and %d with links", stop, filteredRunsCounted, linked)
	}
}

// TestActionsPublicOrder: public lists have jobs by ID and runs by created_at, newest
// first, but the runs of one second in no order of their IDs, so the twin's, newest
// first, is its own.
func TestActionsPublicOrder(t *testing.T) {
	t.Parallel()
	up, down := 0, 0
	for _, l := range publicLists(t) {
		for i := 1; i < len(l.jobs); i++ {
			if num(t, l.jobs[i], "id") <= num(t, l.jobs[i-1], "id") {
				t.Errorf("%s: job %v after %v", l.what, l.jobs[i]["id"], l.jobs[i-1]["id"])
			}
		}
		for i := 1; i < len(l.runs); i++ {
			a, b := l.runs[i-1], l.runs[i]
			switch c := strings.Compare(str(t, b, "created_at"), str(t, a, "created_at")); {
			case c > 0:
				t.Errorf("%s: run %v of %v after one of %v", l.what, b["id"], b["created_at"], a["created_at"])
			case c == 0 && num(t, b, "id") > num(t, a, "id"):
				up++
			case c == 0:
				down++
			}
		}
	}
	if up < 100 || down < 100 {
		t.Errorf("of the runs of one second, %d follow a lower ID and %d a higher", up, down)
	}
}
