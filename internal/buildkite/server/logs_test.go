package server_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const orgJobs = "/v2/organizations/acme/jobs/"

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestConsumerReadsAJobsLog is an analytics job that reads the log of a job that ran, in
// each of its forms, and only its end.
func TestConsumerReadsAJobsLog(t *testing.T) {
	t.Parallel()
	h := withAgents(t)
	job := jobsOf(t, h.ask("builds/get-build", builds+"/1", "reads", http.StatusOK).object(t))[0]
	id := fmt.Sprint(job["id"])

	// As JSON: whole, with the codes and marks as they were sent, and when each header was
	// written, in nanoseconds: the agent's timestamp before it or, with none, the time that
	// the twin was told it.
	whole := h.ask("jobs/get-job-log-in-build", strings.TrimPrefix(fmt.Sprint(job["log_url"]), h.url), "reads", http.StatusOK)
	told := newYear().Add(10*time.Minute + 3*time.Second).UnixNano()
	if want := fmt.Sprintf(`{"url":%q,"content":%s,"size":%d,"header_times":[1796774400000000000,1796774401500000000,%d]}`, job["log_url"], mustJSON(t, aLog), len(aLog), told); !sameJSON(t, whole.raw, want) || !strings.Contains(whole.raw, strconv.FormatInt(told, 10)) {
		t.Errorf("got\n%s\nwant\n%s", whole.raw, want)
	}
	if again := h.ask("jobs/get-job-log", orgJobs+id+"/log", "reads", http.StatusOK); again.raw != whole.raw {
		t.Errorf("by its other address: %s", again.raw)
	}

	// As text, by its extension or by Accept, to the byte.
	raw := h.send(http.MethodGet, strings.TrimPrefix(fmt.Sprint(job["raw_log_url"]), h.url), "Bearer reads", "")
	if raw.status != http.StatusOK || raw.raw != aLog || raw.header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("as text: %d %q %v", raw.status, raw.raw, raw.header)
	}
	for accept, form := range map[string]string{
		"text/plain": "text/plain", "text/html;q=0.1, TEXT/PLAIN;q=0.5": "text/plain", "*/*": "application/json", "application/json, text/plain": "application/json", "image/png": "application/json",
	} {
		if got := h.accepting(accept, orgJobs+id+"/log", ""); !strings.HasPrefix(got.header.Get("Content-Type"), form) {
			t.Errorf("Accept: %s: %s", accept, got.header.Get("Content-Type"))
		}
	}

	// How large it is, without it, and its end.
	for _, path := range []string{orgJobs + id + "/log", builds + "/1/jobs/" + id + "/log", orgJobs + id + "/log.txt"} {
		head := h.send(http.MethodHead, path, "Bearer reads", "")
		if head.status != http.StatusOK || head.header.Get("Content-Length") != strconv.Itoa(len(aLog)) || head.header.Get("Accept-Ranges") != "bytes" {
			t.Errorf("HEAD %s: %d %v", path, head.status, head.header)
		}
	}
	tail := h.accepting("text/plain", orgJobs+id+"/log", "bytes=-7")
	if tail.status != http.StatusPartialContent || tail.raw != " --- no\n"[1:] || tail.header.Get("Content-Length") != "7" ||
		tail.header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", len(aLog)-7, len(aLog)-1, len(aLog)) || tail.header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("its end: %d %q %v", tail.status, tail.raw, tail.header)
	}
	if all := h.accepting("text/plain", orgJobs+id+"/log", "bytes=-1000000"); all.status != http.StatusPartialContent || all.raw != aLog {
		t.Errorf("more than there is: %d %q", all.status, all.raw)
	}
	if all := h.accepting("text/plain", orgJobs+id+"/log", "bytes=-99999999999999999999"); all.status != http.StatusPartialContent || all.raw != aLog {
		t.Errorf("more than a number holds: %d %q", all.status, all.raw)
	}
	for _, bad := range []string{"bytes=500-1000", "bytes=0-", "bytes=-5,-3", "bytes=-0", "bytes=-000", "bytes=-", "bytes=-x", "bytes=-+5", "lines=-5"} {
		if got := h.accepting("text/plain", orgJobs+id+"/log", bad); got.status != http.StatusBadRequest {
			t.Errorf("Range: %s: %d", bad, got.status)
		}
	}
	for _, path := range []string{"/log", "/log.txt"} {
		if got := h.accepting("", orgJobs+id+path, "bytes=-5"); got.status != http.StatusBadRequest {
			t.Errorf("a range of %s without Accept: %d", path, got.status)
		}
	}

	// As HTML, no page says what becomes of a colour.
	for _, form := range []answer{h.accepting("text/html", orgJobs+id+"/log", ""), h.accepting("", orgJobs+id+"/log.html", "")} {
		if form.status != http.StatusNotImplemented || !strings.Contains(form.raw, "an escape code") || form.header.Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("as HTML: %d %s", form.status, form.raw)
		}
	}
}

// TestUnfinishedLogs: one that nobody wrote to is empty, and one of a job that runs is
// what it wrote so far.
func TestUnfinishedLogs(t *testing.T) {
	t.Parallel()
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Pipeline("One", "Linux", repo, "steps: [{command: a}, wait]")
		acme.Build("one", "main", "HEAD", "Try")
	})
	list := jobsOf(t, h.ask("builds/get-build", pipelines+"/one/builds/1", "reads", http.StatusOK).object(t))
	path := orgJobs + fmt.Sprint(list[0]["id"]) + "/log"
	empty := `{"url":"` + h.url + pipelines + "/one/builds/1/jobs/" + fmt.Sprint(list[0]["id"]) + `/log","content":"","size":0,"header_times":[]}`
	check := func(want, content string) {
		t.Helper()
		h.want(h.ask("jobs/get-job-log", path, "reads", http.StatusOK), want)
		text, html := h.accepting("text/plain", path, ""), h.accepting("", path+".html", "")
		if text.raw != content || html.raw != strings.ReplaceAll(strings.ReplaceAll(content, "\r", ""), "<", "&lt;") || html.header.Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("as text %q, as HTML %q", text.raw, html.raw)
		}
		if head := h.send(http.MethodHead, path, "Bearer reads", ""); head.header.Get("Content-Length") != strconv.Itoa(len(content)) {
			t.Errorf("its size: %v", head.header)
		}
	}
	check(empty, "")
	if got := h.accepting("text/plain", path, "bytes=-5"); got.status != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("the end of nothing: %d", got.status)
	}
	tell := func(kind, more string) {
		t.Helper()
		h.tellEvent("twin", kind, `{"organization":"acme","pipeline":"one","build":1,"job":0`+more+`}`, http.StatusOK)
	}
	tell("job_accepted", "")
	tell("job_started", "")
	check(empty, "")
	at := func() int64 { return h.twin.ReadClock().Now.UnixNano() }
	first := at()
	tell("job_log_written", `,"log":"--- a\r\r\nhalf a l"`)
	check(strings.NewReplacer(`"content":""`, `"content":"--- a\r\r\nhalf a l"`, `"size":0`, `"size":16`, `[]`, fmt.Sprintf("[%d]", first)).Replace(empty), "--- a\r\r\nhalf a l")
	h.advance(time.Minute)
	tell("job_log_written", `,"log":""`)
	tell("job_log_written", `,"log":"ine\n-"`)
	h.advance(time.Minute)
	second := at() // of a header that two parts have, the second begins none
	tell("job_finished", `,"exit_status":0,"log":"-- b\n--- c <\n"`)
	content := "--- a\r\r\nhalf a line\n--- b\n--- c <\n"
	check(strings.NewReplacer(`"content":""`, `"content":"--- a\r\r\nhalf a line\n--- b\n--- c <\n"`, `"size":0`, fmt.Sprintf(`"size":%d`, len(content)),
		`[]`, fmt.Sprintf("[%d,%d,%d]", first, second-int64(time.Minute), second)).Replace(empty), content)
	if got := h.ask("jobs/get-job-log", orgJobs+fmt.Sprint(list[1]["id"])+"/log", "reads", http.StatusNotImplemented); !strings.Contains(got.raw, "a wait step's job") {
		t.Errorf("a wait's: %s", got.raw)
	}
}

// pattern is a log of so many lines, which nobody has to hold.
type pattern struct{ left int }

func (p *pattern) Read(b []byte) (int, error) {
	if p.left == 0 {
		return 0, io.EOF
	}
	const line = "\x1b_bk;t=1796774400000\x07 a line of a log\r\n"
	n := 0
	for n+len(line) <= len(b) && p.left > 0 {
		n += copy(b[n:], line)
		p.left--
	}
	return n, nil
}

// TestLargeLogs: a log of megabytes is put as a blob, and is sent with nobody waiting for
// whoever reads it slowly.
func TestLargeLogs(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	const lines, each = 400_000, 39
	hash := digest.Canonical.Digester()
	if n, err := io.Copy(hash.Hash(), &pattern{lines}); err != nil || n != lines*each {
		t.Fatal(n, err)
	}
	h := withAgents(t)
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.run(2, 1, 0)
	h.report(2, 0, "accepted")
	h.report(2, 0, "started")
	finish := fmt.Sprintf(`{"organization":"acme","pipeline":"ci","build":2,"job":0,"exit_status":0,"log":{"digest":%q,"size":%d}}`, hash.Digest(), lines*each)
	if got := h.tellEvent("twin", "job_finished", finish, http.StatusUnprocessableEntity); !strings.Contains(got, string(hash.Digest())) || !strings.Contains(got, "/_twin/blobs/") {
		t.Errorf("before its bytes are there: %s", got)
	}
	put, err := http.NewRequestWithContext(t.Context(), http.MethodPut, h.url+"/_twin/blobs/"+string(hash.Digest()), &pattern{lines})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.do(put); got.status != http.StatusCreated {
		t.Fatalf("%d %s", got.status, got.raw)
	}
	h.tellEvent("twin", "job_finished", finish, http.StatusOK)
	id := h.jobs(2)[0]

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.url+orgJobs+id+"/log", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer reads")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // a test's
	begin := make([]byte, 100)
	if _, err := io.ReadFull(resp.Body, begin); err != nil {
		t.Fatal(err)
	}
	h.ask("user/get-current-user", "/v2/user", all, http.StatusOK) // while the log is being read
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var log struct {
		Content string  `json:"content"`
		Size    int     `json:"size"`
		Times   []int64 `json:"header_times"`
	}
	if err := json.Unmarshal(slices.Concat(begin, rest), &log); err != nil || log.Size != lines*each || len(log.Times) != 0 {
		t.Fatalf("%d, %v, %v", log.Size, log.Times, err)
	}
	if digest.FromString(log.Content) != hash.Digest() {
		t.Error("it isn't the log that was put")
	}
	if tail := h.accepting("text/plain", orgJobs+id+"/log", "bytes=-5"); tail.raw != "log\r\n" {
		t.Errorf("its end: %q", tail.raw)
	}

	// The world is its log and its blobs: without them a load says which, all of them.
	var saved bytes.Buffer
	if err := h.twin.Save(&saved); err != nil {
		t.Fatal(err)
	}
	other := builddomain.Text(strings.Repeat("b", blob.InlineMax+1))
	line := mustJSON(t, map[string]any{"at": "2026-01-01T02:00:00Z", "actor": "twin", "type": "job_log_written", "payload": map[string]any{
		"organization": "acme", "pipeline": "ci", "build": 2, "job": 0, "log": map[string]any{"digest": other.Digest, "size": other.Size},
	}})
	_, err = twin.New(twin.Config{Clock: manual(t), Rand: rng.New(1), Seed: strings.NewReader(saved.String() + line + "\n"), Blobs: store(t)})
	if !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), string(hash.Digest())) || !strings.Contains(err.Error(), string(other.Digest)) || !strings.Contains(err.Error(), "lacks 2") {
		t.Errorf("without its blobs: %v", err)
	}
	blobs, err := h.twin.Blobs()
	if err != nil {
		t.Fatal(err)
	}
	again := pipedFixture{fixture: loadWith(t, saved.Bytes(), manual(t), blobs)}
	if was, is := h.accepting("text/plain", orgJobs+id+"/log", ""), again.accepting("text/plain", orgJobs+id+"/log", ""); is.status != http.StatusOK || is.raw != was.raw {
		t.Errorf("loaded again: %d", is.status)
	}
}

// TestArtifacts are listed, narrowed, deleted, and downloaded by an address that ends.
func TestArtifacts(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h := withAgents(t)
	job := h.jobs(1)[0]
	const list = builds + "/1/artifacts"
	all1 := h.ask("artifacts/list-artifacts-for-build", list, "reads", http.StatusOK)
	first := all1.list(t)[0]
	id := fmt.Sprint(first["id"])
	at := h.url + builds + "/1/jobs/" + job + "/artifacts/" + id
	one := `{"id":"` + id + `","job_id":"` + job + `","url":"` + at + `","download_url":"` + at + `/download","state":"finished","path":"log/test.log","dirname":"log","filename":"test.log",
		"mime_type":"text/plain","file_size":5,"glob_path":null,"original_path":null,"sha1sum":"d4bfd4de5d8ce2a5e4d14cbc1d3b7ff6d6c8f1ad"}`
	if got := h.ask("artifacts/get-artifact-in-build", strings.TrimPrefix(at, h.url), "reads", http.StatusOK); !sameJSON(t, got.raw, strings.Replace(one, "d4bfd4de5d8ce2a5e4d14cbc1d3b7ff6d6c8f1ad", fmt.Sprint(first["sha1sum"]), 1)) || len(fmt.Sprint(first["sha1sum"])) != 40 {
		t.Errorf("one of them:\n%s", got.raw)
	}
	for operation, path := range map[string]string{"artifacts/list-artifacts-for-job": orgJobs + job + "/artifacts", "artifacts/list-artifacts-for-job-in-build": builds + "/1/jobs/" + job + "/artifacts"} {
		if got := h.ask(operation, path, "reads", http.StatusOK); got.raw != all1.raw {
			t.Errorf("%s: %s", path, got.raw)
		}
	}

	// Others that were begun, that failed and that went on.
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.report(2, 0, "accepted")
	h.report(2, 0, "started")
	const sum = "884c4ad3f2545c85c69d0d0ef50c5d4f5266f0b7"
	upload := func(more string) {
		t.Helper()
		h.tellEvent("twin", "artifact_uploaded", `{"organization":"acme","pipeline":"ci","build":2,"job":0,"mime_type":"application/x-gzip",`+more+`}`, http.StatusOK)
	}
	upload(`"path":"app.tar.gz","state":"new","file_size":529371,"sha1sum":"` + sum + `"`)
	upload(`"path":"dist/b","state":"error","file_size":1,"sha1sum":"` + sum + `"`)
	const second = builds + "/2/artifacts"
	begun := h.ask("artifacts/list-artifacts-for-build", second, "reads", http.StatusOK).list(t)[0]
	wantFields(t, begun, map[string]any{"state": "new", "file_size": 529371.0, "sha1sum": sum, "dirname": ".", "filename": "app.tar.gz"})
	h.ask("artifacts/download-artifact-in-build", strings.TrimPrefix(fmt.Sprint(begun["download_url"]), h.url), "reads", http.StatusNotImplemented)
	upload(`"path":"app.tar.gz","content":"zip"`)
	upload(`"path":"app.tar.gz","content":"another"`)
	for query, want := range map[string]string{
		"": "app.tar.gz dist/b app.tar.gz", "?state=finished": "app.tar.gz app.tar.gz", "?state=error": "dist/b", "?state=new": "", "?state=expired": "", "?state=": "app.tar.gz dist/b app.tar.gz",
		"?path=dist/b": "dist/b", "?path=dist": "", "?path=*b": "dist/b", "?path=*%3F": "", "?path=a*z&state=finished&per_page=1&page=2": "app.tar.gz",
	} {
		if got := h.ask("artifacts/list-artifacts-for-build", second+query, "reads", http.StatusOK).each(t, "path"); got != want {
			t.Errorf("%s: %s", query, got)
		}
	}
	h.ask("artifacts/list-artifacts-for-build", second+"?state=done", "reads", http.StatusUnprocessableEntity)
	if done := h.ask("artifacts/list-artifacts-for-build", second, "reads", http.StatusOK).list(t)[0]; done["id"] != begun["id"] || done["state"] != "finished" || done["file_size"] != 3.0 {
		t.Errorf("the one that was begun is %v", done)
	}

	// Downloaded, with no token, for a minute of the clock.
	link := func() string {
		t.Helper()
		got := h.ask("artifacts/download-artifact", orgJobs+job+"/artifacts/"+id+"/download", "reads", http.StatusFound)
		to := got.header.Get("Location")
		if got.object(t)["url"] != to || !strings.HasPrefix(to, h.url+"/_artifacts/"+id+"/log/test.log?Expires=") {
			t.Fatalf("it leads to %s, and says %s", to, got.raw)
		}
		return strings.TrimPrefix(to, h.url)
	}
	was := link()
	if got := h.send(http.MethodGet, was, "", ""); got.status != http.StatusOK || got.raw != "fine\n" || got.header.Get("Content-Type") != "text/plain" || got.header.Get("Content-Length") != "5" || got.header.Get("Ratelimit-Limit") != "" {
		t.Errorf("%d %q %v", got.status, got.raw, got.header)
	}
	if got := h.accepting("", was, "bytes=1-2"); got.status != http.StatusPartialContent || got.raw != "in" || got.header.Get("Content-Range") != "bytes 1-2/5" {
		t.Errorf("a part: %d %q %v", got.status, got.raw, got.header)
	}
	if got := h.accepting("", was, "bytes=9-"); got.status != http.StatusRequestedRangeNotSatisfiable || !strings.HasSuffix(got.raw, "<Error><Code>InvalidRange</Code><Message>The requested range is not satisfiable</Message></Error>") ||
		got.header.Get("Content-Type") != "application/xml" || got.header.Get("Content-Range") != "bytes */5" {
		t.Errorf("a part that isn't there: %d %q %v", got.status, got.raw, got.header)
	}
	refused := func(path, code string, status int) {
		t.Helper()
		if got := h.send(http.MethodGet, path, "", ""); got.status != status || !strings.Contains(got.raw, "<Code>"+code+"</Code>") {
			t.Errorf("%s: %d %s", path, got.status, got.raw)
		}
	}
	refused(strings.Replace(was, "test.log", "other.log", 1), "SignatureDoesNotMatch", http.StatusForbidden)
	refused(strings.Replace(was, "Expires=", "Expires=1", 1), "SignatureDoesNotMatch", http.StatusForbidden)
	refused("/_artifacts/"+id+"/log/test.log", "SignatureDoesNotMatch", http.StatusForbidden)
	h.advance(59 * time.Second)
	if got := h.send(http.MethodGet, was, "", ""); got.status != http.StatusOK {
		t.Errorf("after 59 seconds: %d", got.status)
	}
	h.advance(time.Second)
	refused(was, "AccessDenied", http.StatusForbidden)

	// Deleted, "it will no longer be displayed".
	now := link()
	h.ask("artifacts/delete-artifact", orgJobs+job+"/artifacts/"+id, "reads", http.StatusForbidden)
	h.ask("artifacts/delete-artifact", orgJobs+job+"/artifacts/"+id, all, http.StatusNoContent)
	refused(now, "NoSuchKey", http.StatusNotFound)
	h.ask("artifacts/get-artifact", orgJobs+job+"/artifacts/"+id, "reads", http.StatusNotFound)
	h.ask("artifacts/delete-artifact", orgJobs+job+"/artifacts/"+id, all, http.StatusNotFound)
	h.want(h.ask("artifacts/download-artifact", orgJobs+job+"/artifacts/"+id+"/download", "reads", http.StatusGone), `{"message":"Artifact has been deleted"}`)
	if got := h.ask("artifacts/list-artifacts-for-build", list, "reads", http.StatusOK).each(t, "path"); got != "tmp/shot 1.png" {
		t.Errorf("what is left: %s", got)
	}
	if got := h.ask("artifacts/list-artifacts-for-build", list+"?state=deleted", "reads", http.StatusOK).each(t, "state"); got != "deleted" {
		t.Errorf("deleted ones: %s", got)
	}

	// Another's path is written in its address, and after 30 days there is nothing there.
	shot := h.ask("artifacts/list-artifacts-for-build", list, "reads", http.StatusOK).list(t)[0]
	download := orgJobs + job + "/artifacts/" + fmt.Sprint(shot["id"]) + "/download"
	u, err := url.Parse(h.ask("artifacts/download-artifact", download, "reads", http.StatusFound).header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got := h.send(http.MethodGet, u.RequestURI(), "", ""); got.raw != "png" || !strings.Contains(u.RequestURI(), "/tmp/shot%201.png?") {
		t.Errorf("%s: %s", u.RequestURI(), got.raw)
	}
	uploaded := newYear().Add(10*time.Minute + 5*time.Second)
	h.advance(uploaded.AddDate(0, 0, 30).Sub(h.twin.ReadClock().Now) - time.Second)
	h.ask("artifacts/download-artifact", download, "reads", http.StatusFound)
	h.advance(time.Second)
	h.want(h.ask("artifacts/download-artifact", download, "reads", http.StatusGone), `{"message":"Artifact has expired","expired_at":"2026-01-31T00:10:05.000Z"}`)
	if got := h.ask("artifacts/list-artifacts-for-build", list+"?state=expired", "reads", http.StatusOK).each(t, "path"); got != "tmp/shot 1.png" {
		t.Errorf("expired ones: %s", got)
	}
}
