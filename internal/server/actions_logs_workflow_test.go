package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// newLogStore is a blob store in dir.
func newLogStore(t *testing.T, dir string) *blob.Store {
	t.Helper()
	store, err := blob.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return store
}

// logReader is an analytics backend that reads logs of acme/api, as erin, who can only
// read it. It follows a link without its credential, and only to the twin.
type logReader struct {
	t *testing.T
	f *fixture
}

// newLogTwin is the base world as the events leave it, or the saved ones, with a store in
// dir, just after the last of them.
func newLogTwin(t *testing.T, dir string, events []byte, now time.Time) logReader {
	t.Helper()
	clk, err := clock.NewStep(now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return logReader{t, serveTwin(t, "", events, twin.Config{Clock: clk, Blobs: newLogStore(t, dir)})}
}

const apiRuns = "/repos/" + world.RepoAPI + "/actions/runs"

func (l logReader) get(path string, into any) {
	l.t.Helper()
	readerDecode(l.t, l.f.do(http.MethodGet, path, world.Token(world.Erin), ""), http.StatusOK, into)
}

// link is where an operation redirects to.
func (l logReader) link(path string) string {
	l.t.Helper()
	req, err := http.NewRequestWithContext(l.t.Context(), http.MethodGet, l.f.srv.URL+path, nil)
	if err != nil {
		l.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+world.Token(world.Erin))
	res, err := http.DefaultTransport.RoundTrip(req) // follows nothing
	if err != nil {
		l.t.Fatal(err)
	}
	defer closeBody(l.t, res)
	to, isTwin := strings.CutPrefix(res.Header.Get("Location"), l.f.srv.URL)
	if res.StatusCode != http.StatusFound || !isTwin {
		l.t.Fatalf("%s: %d to %q", path, res.StatusCode, res.Header.Get("Location"))
	}
	return to
}

// download is what an operation leads to.
func (l logReader) download(path, contentType string) string {
	l.t.Helper()
	r := l.f.do(http.MethodGet, l.link(path), "", "")
	if r.status != http.StatusOK || r.header.Get("Content-Type") != contentType || r.header.Get("X-Ratelimit-Limit") != "" {
		l.t.Fatalf("%s leads to %d %v %.300s", path, r.status, r.header, r.body)
	}
	return r.body
}

func (l logReader) archive(path string) map[string]string {
	l.t.Helper()
	data := l.download(path, "application/zip")
	z, err := zip.NewReader(strings.NewReader(data), int64(len(data)))
	if err != nil {
		l.t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			l.t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil {
			l.t.Fatal(err)
		}
		files[f.Name] = string(text)
	}
	return files
}

const plainText = "text/plain; charset=utf-8"

// tellRun has alice's run of CI on main of acme/api made, with its jobs, and is its ID and
// theirs by their names.
func (l logReader) tellRun(jobs string) (run int64, ids map[string]int64) {
	l.t.Helper()
	var main struct{ Object struct{ SHA string } }
	l.get("/repos/"+world.RepoAPI+"/git/ref/heads/main", &main)
	tell(l.t, l.f, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/api","path":".github/workflows/ci.yml","name":"CI","event":"push","sha":%q,"branch":"main","title":"Nightly","jobs":[%s]}}`, main.Object.SHA, jobs))
	var runs struct {
		Runs []struct{ ID int64 } `json:"workflow_runs"`
	}
	l.get(apiRuns, &runs)
	return runs.Runs[0].ID, l.jobs(runs.Runs[0].ID)
}

// jobs are those of a run's latest attempt, by their names.
func (l logReader) jobs(run int64) map[string]int64 {
	l.t.Helper()
	ids := map[string]int64{}
	var list struct {
		Jobs []struct {
			ID   int64
			Name string
		}
	}
	l.get(fmt.Sprintf("%s/%d/jobs", apiRuns, run), &list)
	for _, j := range list.Jobs {
		ids[j.Name] = j.ID
	}
	return ids
}

func (l logReader) report(job int64, members string) {
	l.t.Helper()
	tell(l.t, l.f, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%d,%s,%s}}`, job, jobRunner, members))
}

// TestConsumerReadsLogs is an analytics backend that reads the logs of a run that failed:
// the run's archive, by its logs_url, to find the step that failed and when each line was
// written; a job's text; and a step's alone. Each comes by a link that needs no
// credential, that lasts a minute on the twin's clock and that can't be altered. The log
// of a runner that has GitHub's own form is served to the byte. A saved log loads as the
// same archive. Deleted logs are gone, and any other after 90 days. Offline: the links,
// their minute and the retention are documented, the archive's names are those gh looks
// for, and what is refused and the form of a line are believed. No recording.
// https://docs.github.com/en/rest/actions/workflow-runs#download-workflow-run-logs
// https://docs.github.com/en/actions/how-tos/monitor-workflows/use-workflow-run-logs
func TestConsumerReadsLogs(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	dir := t.TempDir()
	start := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	l := newLogTwin(t, dir, world.BaseJSONL(), start)
	const own = "2026-11-29T00:00:01.7654321Z ##[group]Runner Image\n2026-11-29T00:00:01.7654399Z ##[endgroup]\n"
	run, jobs := l.tellRun(job("build", "") + "," + job("lint", "") + "," + job("deploy", `,"needs":["build"]`))
	l.report(jobs["build"], fmt.Sprintf(`"conclusion":"failure","steps":[`+
		`{"name":"Set up job","number":1,"status":"completed","conclusion":"success","log":%q},`+
		`{"name":"Run make / all","number":2,"status":"completed","conclusion":"failure","started_at":"2026-11-29T00:00:03Z","log":"##[group]Run make all\n##[endgroup]\n##[error]no rule\n"},`+
		`{"name":"Tidy","number":3,"status":"completed","conclusion":"skipped"}]`, own))
	large := strings.Repeat("a line of the linter's\n", 1+blob.InlineMax/20)
	d := digest.FromString(large)
	if r := l.f.do(http.MethodPut, blobPath+d.String(), "", large); r.status != http.StatusCreated {
		t.Fatalf("put a log: %d %s", r.status, r.body)
	}
	l.report(jobs["lint"], fmt.Sprintf(`"conclusion":"success","log":{"digest":%q,"size":%d}`, d, len(large)))

	var read struct {
		LogsURL string `json:"logs_url"`
	}
	l.get(fmt.Sprintf("%s/%d", apiRuns, run), &read)
	logs := strings.TrimPrefix(read.LogsURL, l.f.srv.URL)
	files := l.archive(logs)
	names := make([]string, 0, len(files))
	stamped := regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{7}Z `)
	for name, text := range files {
		names = append(names, name)
		for line := range strings.Lines(text) {
			if !stamped.MatchString(line) {
				t.Fatalf("%s has the line %q", name, line)
			}
		}
	}
	slices.Sort(names)
	if want := []string{"0_build.txt", "1_lint.txt", "build/1_Set up job.txt", "build/2_Run make  all.txt"}; !slices.Equal(names, want) {
		t.Errorf("the archive has %q, want %q", names, want)
	}
	const failed = "2026-11-29T00:00:03.0000000Z "
	step := failed + "##[group]Run make all\n" + failed + "##[endgroup]\n" + failed + "##[error]no rule\n"
	jobPath := fmt.Sprintf("/repos/%s/actions/jobs/%d", world.RepoAPI, jobs["build"])
	for name, got := range map[string]string{
		"the job's file": files["0_build.txt"], "the job's text": l.download(jobPath+"/logs", plainText),
	} {
		if got != own+step {
			t.Errorf("%s is %q", name, got)
		}
	}
	if got := l.download(jobPath+"/steps/2/logs", plainText); got != step || files["build/2_Run make  all.txt"] != step {
		t.Errorf("the failed step's is %q, and in the archive %q", got, files["build/2_Run make  all.txt"])
	}
	if got := strings.Count(files["1_lint.txt"], "Z a line of the linter's\n"); got != strings.Count(large, "\n") {
		t.Errorf("the large log has %d lines", got)
	}

	// The same bytes again, under the attempt's own address, and in a twin of the saved log.
	was := l.download(logs, "application/zip")
	if l.download(fmt.Sprintf("%s/%d/attempts/1/logs", apiRuns, run), "application/zip") != was {
		t.Error("the attempt's archive is another")
	}
	saved := l.f.do(http.MethodGet, "/_twin/events", "", "").body
	again := newLogTwin(t, dir, []byte(saved), l.f.twin.ReadClock().Now)
	if again.download(logs, "application/zip") != was {
		t.Error("the saved log has another archive")
	}
	if again.f.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}

	l.endsAfterAMinute(jobPath + "/logs")
	l.endsAfterAMinute(logs)
	link := l.link(logs)
	if r := l.f.do(http.MethodDelete, logs, world.Token(world.Alice), ""); r.status != http.StatusNoContent {
		t.Fatalf("delete the logs: %d %s", r.status, r.body)
	}
	for path, status := range map[string]int{logs: http.StatusNotFound, jobPath + "/logs": http.StatusNotFound, link: http.StatusNotFound, fmt.Sprintf("%s/%d", apiRuns, run): http.StatusOK} {
		if r := l.f.do(http.MethodGet, path, world.Token(world.Erin), ""); r.status != status {
			t.Errorf("after the logs were deleted, %s: %d %s", path, r.status, r.body)
		}
	}
	again.advance(joblog.Retention)
	if r := again.f.do(http.MethodGet, logs, world.Token(world.Erin), ""); r.status != http.StatusGone {
		t.Errorf("after 90 days: %d %s", r.status, r.body)
	}
}

// TestLogsOfARerun is the backend after a failed job was run again, with debug logging: the
// harness reads that it was asked for, the job that passed is copied and its new address
// has the log it had, and each attempt's archive has the jobs that attempt ran, the run's
// being the latest's. A log is kept for 90 days from the attempt that ran its job, and
// deleting takes those of every attempt. Documented but for the copy's log and from when
// the 90 days count, which are believed.
// https://docs.github.com/en/actions/how-tos/monitor-workflows/use-workflow-run-logs#downloading-logs
func TestLogsOfARerun(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	l := newLogTwin(t, t.TempDir(), world.BaseJSONL(), time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	alice := func(method, path, body string, want int) {
		t.Helper()
		if r := l.f.do(method, path, world.Token(world.Alice), body); r.status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
		}
	}
	run, first := l.tellRun(job("build", "") + "," + job("lint", ""))
	at := fmt.Sprintf("%s/%d", apiRuns, run)
	l.report(first["lint"], `"conclusion":"success","log":"clean\n"`)
	l.report(first["build"], `"conclusion":"failure","log":"broken\n"`)
	const month = 29 * 24 * time.Hour
	l.advance(month)
	alice(http.MethodPost, at+"/rerun-failed-jobs", `{"enable_debug_logging":true}`, http.StatusCreated)
	if log := l.f.do(http.MethodGet, "/_twin/events", "", "").body; !strings.Contains(log, `"type":"workflow_run_rerequested","payload":{"repo":"acme/api","run":`+strconv.FormatInt(run, 10)+`,"failed":true,"debug":true}`) {
		t.Error("the event doesn't say that debug logging was asked for")
	}
	alice(http.MethodGet, at+"/logs", "", http.StatusNotFound) // it goes on
	second := l.jobs(run)
	if second["lint"] == first["lint"] {
		t.Fatal("the job that passed wasn't copied")
	}
	l.report(second["build"], `"conclusion":"success","log":"##[debug]fixed\n"`)

	archive := func(path string) string {
		t.Helper()
		files := l.archive(path)
		out := make([]string, 0, len(files))
		for name, text := range files {
			_, line, _ := strings.Cut(text, "Z ")
			out = append(out, name+"="+strings.TrimSpace(line))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	const before, latest = "0_build.txt=broken 1_lint.txt=clean", "0_build.txt=##[debug]fixed"
	for path, want := range map[string]string{"/logs": latest, "/attempts/2/logs": latest, "/attempts/1/logs": before} {
		if got := archive(at + path); got != want {
			t.Errorf("%s has %q, want %q", path, got, want)
		}
	}
	alice(http.MethodGet, at+"/attempts/3/logs", "", http.StatusNotFound)
	of := func(id int64) string { return fmt.Sprintf("/repos/%s/actions/jobs/%d/logs", world.RepoAPI, id) }
	if got := l.download(of(second["lint"]), plainText); got != l.download(of(first["lint"]), plainText) || !strings.HasSuffix(got, "Z clean\n") {
		t.Errorf("the copy's log is %q", got)
	}

	l.advance(joblog.Retention - month)
	for path, want := range map[string]int{
		of(first["build"]): http.StatusGone, of(first["lint"]): http.StatusGone, of(second["lint"]): http.StatusGone, at + "/attempts/1/logs": http.StatusGone,
	} {
		alice(http.MethodGet, path, "", want)
	}
	if got := archive(at + "/logs"); got != latest {
		t.Errorf("90 days after the first attempt, the second's archive has %q", got)
	}
	alice(http.MethodDelete, at+"/logs", "", http.StatusNoContent)
	for _, path := range []string{of(first["build"]), of(second["build"]), of(second["lint"]), at + "/logs", at + "/attempts/1/logs"} {
		alice(http.MethodGet, path, "", http.StatusNotFound)
	}
}

func (l logReader) advance(d time.Duration) {
	l.t.Helper()
	if r := l.f.do(http.MethodPost, "/_twin/clock", "", fmt.Sprintf(`{"advance":%q}`, d)); r.status != http.StatusOK {
		l.t.Fatalf("the clock: %d %s", r.status, r.body)
	}
}

// endsAfterAMinute: a link is good until its minute is over, for a HEAD too, and no other
// is made of it.
func (l logReader) endsAfterAMinute(path string) {
	l.t.Helper()
	link := l.link(path)
	refused := func(what, link string) {
		l.t.Helper()
		if r := l.f.do(http.MethodGet, link, world.Token(world.Alice), ""); r.status != http.StatusForbidden || !strings.Contains(r.body, "ask the API for another") {
			l.t.Errorf("%s of %s: %d %.200s", what, path, r.status, r.body)
		}
	}
	refused("another expiry", strings.Replace(link, "urlExpires=2026", "urlExpires=2027", 1))
	unsigned, _, _ := strings.Cut(link, "?")
	refused("no signature", unsigned)
	if r := l.f.do(http.MethodPost, link, "", ""); r.status != http.StatusMethodNotAllowed {
		l.t.Errorf("a POST: %d", r.status)
	}
	l.advance(joblog.Lifetime - time.Second)
	if r := l.f.do(http.MethodHead, link, "", ""); r.status != http.StatusOK || r.body != "" {
		l.t.Errorf("a second before the end: %d", r.status)
	}
	l.advance(time.Second)
	refused("an expired link", link)
}

// TestLogFaults: a rule can fail the download that a link leads to, and the next is good.
func TestLogFaults(t *testing.T) {
	t.Parallel()
	l := newLogTwin(t, t.TempDir(), world.BaseJSONL(), time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	_, jobs := l.tellRun(job("build", ""))
	l.report(jobs["build"], `"conclusion":"success","log":"done"`)
	if r := l.f.do(http.MethodPost, "/_twin/faults", "", `{"path":"/_logs/**","times":1,"effect":"service_unavailable"}`); r.status != http.StatusOK {
		t.Fatalf("the rule: %d %s", r.status, r.body)
	}
	path := fmt.Sprintf("/repos/%s/actions/jobs/%d/logs", world.RepoAPI, jobs["build"])
	if r := l.f.do(http.MethodGet, l.link(path), "", ""); r.status != http.StatusServiceUnavailable {
		t.Errorf("the first download: %d %s", r.status, r.body)
	}
	if got := l.download(path, plainText); !strings.HasSuffix(got, "Z done\n") {
		t.Errorf("the second: %q", got)
	}
}

// TestLogMemoryIsBounded reads a log of a gigabyte as text and in an archive, and bounds
// all that is allocated on the way. While it comes the twin answers others, and what they
// do to the log doesn't end it.
//
// It isn't parallel: a test beside it would be measured too.
func TestLogMemoryIsBounded(t *testing.T) { //nolint:paralleltest // it measures the process
	size := blobtest.LargeSize(t)
	const bound = 16 << 20
	l := newLogTwin(t, t.TempDir(), world.BaseJSONL(), time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	d := blobtest.PatternDigest(t, size)
	res, err := l.f.stream(http.MethodPut, d, blobtest.NewPattern(size), size)
	if err != nil {
		t.Fatal(err)
	}
	closeBody(t, res)
	run, jobs := l.tellRun(job("build", ""))
	l.report(jobs["build"], fmt.Sprintf(`"conclusion":"success","log":{"digest":%q,"size":%d}`, d, size))
	logs := fmt.Sprintf("%s/%d/logs", apiRuns, run)
	text, archive := l.link(fmt.Sprintf("/repos/%s/actions/jobs/%d/logs", world.RepoAPI, jobs["build"])), l.link(logs)

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for _, link := range []string{text, archive} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, l.f.srv.URL+link, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.CopyN(io.Discard, res.Body, 1<<20); err != nil {
			t.Fatal(err)
		}
		if link == archive {
			if r := l.f.do(http.MethodDelete, logs, world.Token(world.Alice), ""); r.status != http.StatusNoContent {
				t.Fatalf("delete the logs while they are read: %d %s", r.status, r.body)
			}
		}
		n, err := io.Copy(io.Discard, res.Body)
		if err != nil || n < size-size/8 {
			t.Errorf("%s ended after %d bytes of %d: %v", link, n, size, err)
		}
		closeBody(t, res)
	}
	runtime.ReadMemStats(&after)
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("%d MiB as text and archived, %d KiB allocated", size>>20, allocated>>10)
	if allocated > bound {
		t.Errorf("%d bytes allocated for a log of %d, want %d at most", allocated, size, bound)
	}
}

// aRunner is a program that knows GitHub's API, its webhooks and the control plane. It is
// told of queued jobs, takes those whose labels it has, and does what its steps say of the
// commit.
type aRunner struct {
	app    *hookApp
	origin string
	token  string
	labels []string
	// took are the jobs it ran, with how each ended.
	took []string
}

func (r *aRunner) hears(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
	job := p.WorkflowJob
	if name != "workflow_job queued" || slices.ContainsFunc(job.Labels, func(l string) bool { return !slices.Contains(r.labels, l) }) {
		return
	}
	r.report(job.ID, `"status":"in_progress","runner":{"id":9,"name":"runner-9","group_id":1,"group_name":"Default"},"steps":[{"name":"Set up job","number":1,"status":"in_progress","log":"ready\n"}]`)
	var tree struct{ Tree []struct{ Path string } }
	r.app.call(http.MethodGet, r.origin+ledgerAPI+"/git/trees/"+job.HeadSHA, r.token, "", http.StatusOK, &tree)
	conclusion, log := "success", strings.Repeat("ok\n", blob.InlineMax/2) // too much for an event
	if job.Name == "test" && !slices.ContainsFunc(tree.Tree, func(f struct{ Path string }) bool { return f.Path == "fix.txt" }) {
		conclusion, log = "failure", "##[group]Run make test\n##[endgroup]\n##[error]fix.txt is missing\n"
	}
	told, err := json.Marshal(blob.NewRef([]byte(log)))
	if err != nil {
		r.app.t.Error(err)
	}
	if len(log) > blob.InlineMax {
		r.app.call(http.MethodPut, r.origin+blobPath+digest.FromString(log).String(), "", log, http.StatusCreated, nil)
	}
	r.report(job.ID, fmt.Sprintf(`"conclusion":%[1]q,"steps":[{"name":"Set up job","number":1,"status":"completed","conclusion":"success"},{"name":"Run make %[2]s","number":2,"status":"completed","conclusion":%[1]q,"log":%[3]s}]`, conclusion, job.Name, told))
	r.took = append(r.took, job.Name+" "+conclusion)
}

func (r *aRunner) report(job int64, members string) {
	r.app.call(http.MethodPost, r.origin+"/_twin/events", "", fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/ledger","run":%d,%s}}`, job, members), http.StatusOK, nil)
}

// TestRunnerRunsARequiredCheck is GitHub Actions end to end, with a runner that is a
// program of its own. A run is told for a pull request into a branch that requires test. The
// runner hears of the jobs that ask for its labels, and not of what waits for them until
// they pass. The test fails, so the pull request can't merge, and its author reads why in
// the failed step's log. A push mends it, the runner runs the new run's jobs, and the pull
// request merges, though a job for another runner still waits. Offline: that a job is
// announced and that a required check holds a merge are documented; the rest is as each
// rule of docs/actions.md says. No recording.
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#workflow_job
// https://docs.github.com/en/rest/actions/workflow-jobs#download-step-logs-for-a-workflow-run-job
func TestRunnerRunsARequiredCheck(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	app := newHookApp(t)
	w, err := world.AppReviewer(app.srv.URL + "/runner")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	l := newLogTwin(t, t.TempDir(), seed, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	f := l.f
	covers(t, f, `"ledger"`, "actions")
	tell(t, f, ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["workflow_job"]}`))
	runner := &aRunner{app: app, origin: f.srv.URL, token: issuerOn(t, f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token, labels: []string{"self-hosted", "arm64"}}
	deliver(t, f, "")
	app.on(runner.hears)

	alice := func(method, path, body string, want int, into any) {
		t.Helper()
		r := f.do(method, ledgerAPI+path, world.Token(world.Alice), body)
		if r.status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
		}
		if into != nil {
			readerDecode(t, r, want, into)
		}
	}
	var main struct{ Object struct{ SHA string } }
	alice(http.MethodGet, "/git/ref/heads/main", "", http.StatusOK, &main)
	for _, branch := range []string{"release", "change"} {
		alice(http.MethodPost, "/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, branch, main.Object.SHA), http.StatusCreated, nil)
	}
	tell(t, f, ownerEvent("branch_protection_rule_created", `{"repo":"acme/ledger","pattern":"release","rule":{"checks":{"required":[{"context":"test"}]}}}`))
	put := func(file string) (sha string) {
		t.Helper()
		var made struct{ Commit struct{ SHA string } }
		alice(http.MethodPut, "/contents/"+file, `{"branch":"change","message":"Change","content":"Y2kK"}`, http.StatusCreated, &made)
		return made.Commit.SHA
	}
	runs := func(sha string) {
		t.Helper()
		planned := func(name, label, more string) string {
			return fmt.Sprintf(`{"key":%[1]q,"name":%[1]q,"labels":["self-hosted",%[2]q]%[3]s}`, name, label, more)
		}
		tell(t, f, fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/ledger","path":".github/workflows/ci.yml","name":"CI","event":"pull_request","sha":%q,"branch":"change","title":"Change","jobs":[%s,%s,%s]}}`, sha,
			planned("build", "arm64", ""), planned("test", "arm64", `,"needs":["build"]`), planned("bench", "gpu", "")))
		deliver(t, f, "")
	}
	head := put("change.txt")
	var pull struct{ Number int }
	alice(http.MethodPost, "/pulls", `{"title":"Change","head":"change","base":"release"}`, http.StatusCreated, &pull)
	merge := fmt.Sprintf("/pulls/%d/merge", pull.Number)
	alice(http.MethodPut, merge, "", http.StatusMethodNotAllowed, nil)
	runs(head)
	if want := []string{"build success", "test failure"}; !slices.Equal(runner.took, want) {
		t.Fatalf("the runner ran %q, want %q", runner.took, want)
	}
	alice(http.MethodPut, merge, "", http.StatusMethodNotAllowed, nil)

	var checks struct {
		CheckRuns []struct {
			ID         int64
			Name       string
			Conclusion *string
		} `json:"check_runs"`
	}
	alice(http.MethodGet, "/commits/"+head+"/check-runs", "", http.StatusOK, &checks)
	why := ""
	for _, c := range checks.CheckRuns {
		if c.Conclusion == nil || *c.Conclusion != "failure" {
			continue
		}
		var failed struct {
			Steps []struct {
				Number     int
				Conclusion string
			}
		}
		path := "/actions/jobs/" + strconv.FormatInt(c.ID, 10)
		alice(http.MethodGet, path, "", http.StatusOK, &failed)
		for _, s := range failed.Steps {
			if s.Conclusion == "failure" {
				why = f.follow(t, fmt.Sprintf("%s%s/steps/%d/logs", ledgerAPI, path, s.Number), world.Token(world.Alice))
			}
		}
	}
	if !strings.Contains(why, "Z ##[error]fix.txt is missing\n") {
		t.Errorf("the failed step's log: %q", why)
	}

	runs(put("fix.txt"))
	if want := []string{"build success", "test failure", "build success", "test success"}; !slices.Equal(runner.took, want) {
		t.Errorf("the runner ran %q, want %q", runner.took, want)
	}
	alice(http.MethodPut, merge, "", http.StatusOK, nil)
}

// follow is what a GET leads to, over its redirect, which has to stay with the twin.
func (f *fixture) follow(t *testing.T, path, token string) string {
	t.Helper()
	client := &http.Client{CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if !strings.HasPrefix(r.URL.String(), f.srv.URL+"/") {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBody(t, res)
	var body bytes.Buffer
	if _, err := body.ReadFrom(res.Body); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%s leads to %d %.300s, %v", path, res.StatusCode, body.String(), err)
	}
	return body.String()
}
