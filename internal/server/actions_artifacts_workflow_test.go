package server

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	artifactControl = "/_twin/actions/artifacts"
	apiArtifacts    = "/repos/" + world.RepoAPI + "/actions/artifacts"
	zipType         = "application/zip"
)

// anArtifact is what an analytics backend reads of one.
type anArtifact struct {
	ID          int64
	Name        string
	Size        int64 `json:"size_in_bytes"`
	Digest      string
	Expired     bool
	DownloadURL string `json:"archive_download_url"`
	WorkflowRun struct {
		ID         int64
		HeadBranch string `json:"head_branch"`
	} `json:"workflow_run"`
}

// artifacts are those of a list, all its pages, which are small to have several.
func (l logReader) artifacts(path string) []anArtifact {
	l.t.Helper()
	var out []anArtifact
	for path += "?per_page=2"; path != ""; {
		r := l.f.do(http.MethodGet, path, world.Token(world.Erin), "")
		var page struct{ Artifacts []anArtifact }
		readerDecode(l.t, r, http.StatusOK, &page)
		out, path = append(out, page.Artifacts...), ""
		for link := range strings.SplitSeq(r.header.Get("Link"), ", ") {
			if next, ok := strings.CutSuffix(link, `>; rel="next"`); ok {
				path = strings.TrimPrefix(next, "<"+l.f.srv.URL)
			}
		}
	}
	return out
}

// outcomes are the tests of a run's newest reports, by name, and whether each passed: a
// report is an artifact called junit-…, which an attempt leaves anew.
func (l logReader) outcomes(run int64) string {
	l.t.Helper()
	tests, read := map[string]string{}, map[string]bool{}
	for _, a := range l.artifacts(fmt.Sprintf("%s/%d/artifacts", apiRuns, run)) {
		if !strings.HasPrefix(a.Name, "junit-") || read[a.Name] || a.Expired {
			continue
		}
		read[a.Name] = true // the first is the newest
		path := strings.TrimPrefix(a.DownloadURL, l.f.srv.URL)
		data := l.download(path, zipType)
		if got := digest.FromString(data).String(); got != a.Digest || int64(len(data)) != a.Size {
			l.t.Errorf("%s is %d bytes, %s, and the API says %+v", a.Name, len(data), got, a)
		}
		for name, text := range l.archive(path) {
			var suites struct {
				Cases []struct {
					Name    string    `xml:"name,attr"`
					Failure *struct{} `xml:"failure"`
				} `xml:"testsuite>testcase"`
			}
			if err := xml.Unmarshal([]byte(text), &suites); err != nil {
				l.t.Fatalf("%s of %s: %v", name, a.Name, err)
			}
			for _, c := range suites.Cases {
				tests[c.Name] = "passed"
				if c.Failure != nil {
					tests[c.Name] = "failed"
				}
			}
		}
	}
	out := make([]string, 0, len(tests))
	for _, name := range slices.Sorted(maps.Keys(tests)) {
		out = append(out, name+" "+tests[name])
	}
	return strings.Join(out, ", ")
}

func junit(cases ...string) string {
	return `<testsuites><testsuite name="s">` + strings.Join(cases, "") + `</testsuite></testsuites>`
}

// zipOf is a zip as actions/upload-artifact would make one, compressed, unlike the twin's.
func zipOf(t *testing.T, name, text string) string {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, text); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestConsumerReadsTestReports is an analytics backend that reads the test reports that a
// run's jobs left as artifacts. A harness gives one in each way there is: in a job's report
// by its files, as a zip in one request, and by digest, for a large one. The backend lists
// them, page by page, downloads each by a link that needs no credential and lasts a minute
// on the twin's clock, checks the digest and counts the tests. The failed job is run again:
// the first attempt's report stays beside the second's, and the newest of each name is the
// run's. A saved log loads as the same archives. After 90 days there is nothing to download.
// Offline: the operations, the minute, the digest and the retention are documented; that
// lists are newest first and what a re-run leaves are believed. No recording.
// https://docs.github.com/en/rest/actions/artifacts
// https://docs.github.com/en/actions/tutorials/store-and-share-data
func TestConsumerReadsTestReports(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	dir := t.TempDir()
	start := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	l := newLogTwin(t, dir, world.BaseJSONL(), start)
	run, jobs := l.tellRun(job("unit", "") + "," + job("e2e", "") + "," + job("lint", ""))
	const failing = `<testcase name="TestLogin"><failure message="no"/></testcase>`

	// In a job's report, by its files.
	l.report(jobs["unit"], fmt.Sprintf(`"conclusion":"success","artifacts":[{"name":"junit-unit","files":{"unit.xml":%q,"more/unit2.xml":%q}},{"name":"site","files":{"index.html":"hi"}}]`,
		junit(`<testcase name="TestAdd"/>`), junit(`<testcase name="TestSub"/>`)))
	// As a zip, in one request, while the job runs.
	l.report(jobs["e2e"], `"status":"in_progress"`)
	given := l.f.do(http.MethodPost, fmt.Sprintf("%s?job=%d&name=junit-e2e&retention_days=30", artifactControl, jobs["e2e"]), "", zipOf(t, "e2e.xml", junit(failing)))
	var made struct {
		ID         int64
		Digest     string
		ExpiresAt  time.Time `json:"expires_at"`
		Repository string
	}
	readerDecode(t, given, http.StatusCreated, &made)
	if made.Repository != world.RepoAPI || made.ExpiresAt.Sub(l.f.twin.ReadClock().Now).Round(time.Hour) != 30*24*time.Hour {
		t.Errorf("the artifact made is %+v", made)
	}
	tell(t, l.f, fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%d,"conclusion":"failure"}}`, jobs["e2e"]))
	// By digest, of any size.
	noise := make([]string, 6000)
	for i := range noise {
		noise[i] = fmt.Sprintf(`<property name="%s"/>`, digest.FromString(strconv.Itoa(i)).Encoded())
	}
	large := zipOf(t, "lint.xml", "<testsuites><!--"+strings.ReplaceAll(strings.Join(noise, ""), "--", "")+`--><testsuite name="s"><testcase name="TestLint"/></testsuite></testsuites>`)
	d := digest.FromString(large)
	if len(large) <= blob.InlineMax {
		t.Fatalf("the large zip has %d bytes", len(large))
	}
	named := fmt.Sprintf(`"conclusion":"success","artifacts":[{"name":"junit-lint","zip":{"digest":%q,"size":%d}}]`, d, len(large))
	if r := l.f.do(http.MethodPost, "/_twin/events", "", fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%d,%s,%s}}`, jobs["lint"], jobRunner, named)); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "/_twin/blobs/{digest}") {
		t.Errorf("one that isn't there: %d %s", r.status, r.body)
	}
	if r := l.f.do(http.MethodPut, blobPath+d.String(), "", large); r.status != http.StatusCreated {
		t.Fatalf("put a zip: %d %s", r.status, r.body)
	}
	l.report(jobs["lint"], named)

	const first = "TestAdd passed, TestLint passed, TestLogin failed, TestSub passed"
	if got := l.outcomes(run); got != first {
		t.Errorf("the first attempt has %q, want %q", got, first)
	}
	l.linkEnds(fmt.Sprintf("%s/%d/zip", apiArtifacts, made.ID))

	// The failed job is run again, and passes. GitHub's own API says who needs what.
	alice := func(method, path string, status int) {
		t.Helper()
		if r := l.f.do(method, path, world.Token(world.Alice), ""); r.status != status {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}
	alice(http.MethodPost, fmt.Sprintf("%s/%d/rerun-failed-jobs", apiRuns, run), http.StatusCreated)
	l.report(l.jobs(run)["e2e"], fmt.Sprintf(`"conclusion":"success","artifacts":[{"name":"junit-e2e","files":{"e2e.xml":%q}}]`, junit(`<testcase name="TestLogin"/>`)))
	const second = "TestAdd passed, TestLint passed, TestLogin passed, TestSub passed"
	if got := l.outcomes(run); got != second {
		t.Errorf("after the re-run %q, want %q", got, second)
	}
	names := make([]string, 0, 5)
	for _, a := range l.artifacts(apiArtifacts) {
		if a.WorkflowRun.ID == run {
			names = append(names, a.Name)
		}
	}
	if want := []string{"junit-e2e", "junit-lint", "junit-e2e", "site", "junit-unit"}; !slices.Equal(names, want) {
		t.Errorf("the repository lists %v, want %v", names, want)
	}

	// The same world, from its log and its blobs.
	saved := l.f.do(http.MethodGet, "/_twin/events", "", "")
	again := newLogTwin(t, dir, []byte(saved.body), l.f.twin.ReadClock().Now)
	if got := again.outcomes(run); got != second {
		t.Errorf("loaded again %q, want %q", got, second)
	}

	alice(http.MethodDelete, fmt.Sprintf("%s/%d", apiRuns, run), http.StatusNoContent)
	if left := l.artifacts(apiArtifacts); len(left) != 2 || left[0].Name != world.TestReport {
		t.Errorf("with the run deleted the repository has %+v", left) // the base world's
	}
	again.advance(90 * 24 * time.Hour)
	if got := again.outcomes(run); got != "" {
		t.Errorf("after 90 days: %q", got)
	}
}

// linkEnds: a link to an artifact is good until its minute is over, for a HEAD and for a
// part too, says what to save it as, and no other is made of it.
func (l logReader) linkEnds(path string) {
	l.t.Helper()
	link := l.link(path)
	refused := func(what, link string) {
		l.t.Helper()
		if r := l.f.do(http.MethodGet, link, world.Token(world.Alice), ""); r.status != http.StatusForbidden || !strings.Contains(r.body, "ask the API for another") {
			l.t.Errorf("%s: %d %.200s", what, r.status, r.body)
		}
	}
	refused("another expiry", strings.Replace(link, "se=2026", "se=2027", 1))
	refused("another artifact", strings.Replace(link, ".zip?", "0.zip?", 1))
	if r := l.f.do(http.MethodPost, link, "", ""); r.status != http.StatusMethodNotAllowed {
		l.t.Errorf("a POST: %d", r.status)
	}
	whole := l.f.do(http.MethodGet, link, "", "")
	if got := whole.header.Get("Content-Disposition"); got != "attachment; filename=junit-e2e.zip" || whole.header.Get("X-Github-Request-Id") != "" {
		l.t.Errorf("the download has the headers %v", whole.header)
	}
	req, err := http.NewRequestWithContext(l.t.Context(), http.MethodGet, l.f.srv.URL+link, nil)
	if err != nil {
		l.t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=0-3")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		l.t.Fatal(err)
	}
	part, err := io.ReadAll(res.Body)
	closeBody(l.t, res)
	if err != nil || res.StatusCode != http.StatusPartialContent || string(part) != whole.body[:4] {
		l.t.Errorf("a part: %d %q %v", res.StatusCode, part, err)
	}
	l.advance(artifact.Lifetime - time.Second)
	if r := l.f.do(http.MethodHead, link, "", ""); r.status != http.StatusOK || r.body != "" || r.header.Get("Content-Length") != strconv.Itoa(len(whole.body)) {
		l.t.Errorf("a second before the end: %d %v", r.status, r.header)
	}
	l.advance(time.Second)
	refused("an expired link", link)
}

// TestArtifactControl: what the control plane refuses, before anything is recorded or
// stored, and that a zip too large for its event is stored with it.
func TestArtifactControl(t *testing.T) {
	t.Parallel()
	l := newLogTwin(t, t.TempDir(), world.BaseJSONL(), time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	_, jobs := l.tellRun(job("build", "") + "," + job("lint", ""))
	l.report(jobs["build"], `"status":"in_progress"`)
	before := l.f.twin.Status().Seq
	var text strings.Builder
	for i := range 3000 {
		fmt.Fprintln(&text, digest.FromString(strconv.Itoa(i)))
	}
	small, large := zipOf(t, "a.txt", "a"), zipOf(t, "a.txt", text.String())
	build := fmt.Sprintf("?job=%d", jobs["build"])
	for _, c := range []struct {
		query, body string
		status      int
		words       string
	}{
		{"?name=a", small, http.StatusBadRequest, "such as ?job=292"},
		{"?job=x&name=a", small, http.StatusBadRequest, `"job"`},
		{build + "&name=a&name=b", small, http.StatusBadRequest, `"name"`},
		{build + "&name=a&days=3", small, http.StatusBadRequest, `"days"`},
		{build + "&name=a&retention_days=0", small, http.StatusBadRequest, `"retention_days"`},
		{build + "&name=a&retention_days=401", small, http.StatusUnprocessableEntity, "from 1 to 400"},
		{build, small, http.StatusUnprocessableEntity, "is no name"},
		{build + "&name=a", "<xml/>", http.StatusUnprocessableEntity, "isn't one"},
		{build + "&name=a", strings.Repeat("a", blob.InlineMax+1), http.StatusUnprocessableEntity, "isn't one"},
		{"?job=1&name=a", small, http.StatusUnprocessableEntity, "job 1"},
		{fmt.Sprintf("?job=%d&name=a", jobs["lint"]), small, http.StatusUnprocessableEntity, "no runner has started it"},
	} {
		if r := l.f.do(http.MethodPost, artifactControl+c.query, "", c.body); r.status != c.status || !strings.Contains(strings.ReplaceAll(r.body, `\"`, `"`), c.words) {
			t.Errorf("%s: %d %s, want %d with %q", c.query, r.status, r.body, c.status, c.words)
		}
	}
	if now := l.f.twin.Status().Seq; now != before {
		t.Errorf("%d events were recorded", now-before)
	}
	if r := l.f.do(http.MethodGet, blobPath+digest.FromString(strings.Repeat("a", blob.InlineMax+1)).String(), "", ""); r.status != http.StatusNotFound {
		t.Errorf("what was refused is stored: %d", r.status)
	}
	if r := l.f.do(http.MethodPost, artifactControl+build+"&name=a", "", large); r.status != http.StatusCreated {
		t.Fatalf("a large one: %d %s", r.status, r.body)
	}
	if r := l.f.do(http.MethodPost, artifactControl+build+"&name=a", "", small); r.status != http.StatusUnprocessableEntity {
		t.Errorf("another of its name: %d %s", r.status, r.body)
	}
	a := l.artifacts(apiArtifacts)[0]
	if got := l.download(strings.TrimPrefix(a.DownloadURL, l.f.srv.URL), zipType); got != large {
		t.Errorf("it has %d bytes, of %d", len(got), len(large))
	}
}

// TestArtifactIsSentWithoutTheTwin: while a client takes its time over a download the twin
// answers others, and deleting the artifact doesn't end it, though the link then leads
// nowhere. A rule can fail a download, and the next is good.
func TestArtifactIsSentWithoutTheTwin(t *testing.T) {
	t.Parallel()
	l := newLogTwin(t, t.TempDir(), world.BaseJSONL(), time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	_, jobs := l.tellRun(job("build", ""))
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	w, err := z.CreateHeader(&zip.FileHeader{Name: "core", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	const size = 24 << 20 // more than is on its way at once
	if _, err := w.Write(bytes.Repeat([]byte("core"), size/4)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	l.report(jobs["build"], `"status":"in_progress"`)
	if r := l.f.do(http.MethodPost, fmt.Sprintf("%s?job=%d&name=dump", artifactControl, jobs["build"]), "", out.String()); r.status != http.StatusCreated {
		t.Fatalf("the artifact: %d %s", r.status, r.body)
	}
	a := l.artifacts(apiArtifacts)[0]
	path := strings.TrimPrefix(a.DownloadURL, l.f.srv.URL)
	if r := l.f.do(http.MethodPost, "/_twin/faults", "", `{"path":"/_artifacts/**","times":1,"effect":"service_unavailable"}`); r.status != http.StatusOK {
		t.Fatalf("the rule: %d %s", r.status, r.body)
	}
	link := l.link(path)
	if r := l.f.do(http.MethodGet, link, "", ""); r.status != http.StatusServiceUnavailable {
		t.Errorf("the first download: %d", r.status)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, l.f.srv.URL+link, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBody(t, res)
	if r := l.f.do(http.MethodDelete, strings.TrimSuffix(path, "/zip"), world.Token(world.Alice), ""); r.status != http.StatusNoContent {
		t.Fatalf("delete it while it is read: %d %s", r.status, r.body)
	}
	if n, err := io.Copy(io.Discard, res.Body); err != nil || n != a.Size {
		t.Errorf("the download ended after %d bytes of %d: %v", n, a.Size, err)
	}
	if r := l.f.do(http.MethodGet, link, "", ""); r.status != http.StatusNotFound || !strings.Contains(r.body, "was deleted") {
		t.Errorf("the link to a deleted one: %d %s", r.status, r.body)
	}
}

// TestJobReadsAnArtifact: a job has what another of its run left, over the API with its own
// token, which needs actions at read, and deletes it with actions at write. Documented, but
// for the refusal's words. GitHub's own action asks another service, with another token.
// https://docs.github.com/en/actions/tutorials/store-and-share-data#passing-data-between-jobs-in-a-workflow
func TestJobReadsAnArtifact(t *testing.T) {
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	sha := j.head(world.RepoAPI, "main")
	first := j.run(world.Alice, world.RepoAPI, "push", sha, "main", "")
	j.report(world.RepoAPI, first, `"conclusion":"success",`+jobRunner+`,"artifacts":[{"name":"dist","files":{"app.js":"1"}}]`)
	path := fmt.Sprintf("%s/%.0f", apiArtifacts, child(t, j.call("", http.MethodGet, apiArtifacts, "", http.StatusOK), "artifacts")["id"])
	for _, c := range []struct {
		permissions     string
		list, get, drop int
	}{
		{`{"contents":"read"}`, http.StatusOK, http.StatusForbidden, http.StatusForbidden}, // the repository is public, and only the download's page doesn't say so
		{`{"actions":"read"}`, http.StatusOK, http.StatusOK, http.StatusForbidden},
		{`{"actions":"write"}`, http.StatusOK, http.StatusOK, http.StatusNoContent},
	} {
		token := j.starts(world.RepoAPI, j.run(world.Alice, world.RepoAPI, "push", sha, "main", `,"permissions":`+c.permissions)).Token
		j.call(token, http.MethodGet, apiArtifacts+"?name=dist", "", c.list)
		if r := j.f.do(http.MethodGet, path+"/zip", token, ""); r.status != c.get { // follows the link
			t.Errorf("%s downloads: %d %s", c.permissions, r.status, r.body)
		}
		j.call(token, http.MethodDelete, path, "", c.drop)
	}
}
