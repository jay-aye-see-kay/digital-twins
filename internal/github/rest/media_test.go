package rest

import (
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Media types (media.go; docs/rest-pull-requests.md#media-types): each class
// of Accept, then the diff and patch of a pull request against the base
// world.

func TestNegotiate(t *testing.T) {
	t.Parallel()
	const unknown = "unknown"
	for _, tc := range []struct {
		name, op                   string
		accept                     []string
		param, unsupported, header string
		notAcceptable              bool
	}{
		// The defaults, and the media type headers captured for them.
		{name: "no Accept", op: opPullsGet, header: "github.v3; format=json"},
		{name: "GitHub's JSON", op: "repos/get", accept: []string{"application/vnd.github+json"}, header: "github.v3; format=json"},
		{name: "v3 JSON", op: "repos/get", accept: []string{"application/vnd.github.v3+json"}, header: "github.v3; format=json"},
		{name: "v3", op: "repos/get", accept: []string{"application/vnd.github.v3"}, header: "github.v3"},
		{name: "JSON", op: "repos/get", accept: []string{"application/json"}, header: "github.v3"},
		{name: "anything", op: "repos/get", accept: []string{"*/*"}, header: "github.v3; format=json"},
		{name: "a browser's", op: "repos/get", accept: []string{"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"}, header: "github.v3; format=json"},
		{name: "upper case with a charset", op: "repos/get", accept: []string{"Application/Vnd.GitHub+JSON; charset=utf-8"}, header: "github.v3; format=json"},
		// Previews are echoed and otherwise ignored; so are v4 and xml.
		{name: "a preview", op: "repos/get", accept: []string{"application/vnd.github.squirrel-girl-preview+json"}, header: "github.v3; param=squirrel-girl-preview; format=json"},
		{name: "previews and the default", op: opPullsGet, accept: []string{"application/vnd.github.antiope-preview+json, application/vnd.github.v3+json"}, header: "github.v3; param=antiope-preview; format=json"},
		{name: "another API version", op: "repos/get", accept: []string{"application/vnd.github.v4+json"}, header: "github.v4; format=json"},
		{name: "another format", op: "repos/get", accept: []string{"application/vnd.github+xml"}, header: "github.v3; format=xml"},
		// Served as text, or ignored where there is none.
		{name: "gh's diff", op: opPullsGet, accept: []string{"application/vnd.github.v3.diff"}, param: mediaDiff, header: "github.v3; param=diff"},
		{name: "the diff", op: opPullsGet, accept: []string{"application/vnd.github.diff"}, param: mediaDiff, header: "github.v3; param=diff"},
		{name: "gh's patch", op: opPullsGet, accept: []string{"application/vnd.github.v3.patch"}, param: mediaPatch, header: "github.v3; param=patch"},
		{name: "the patch with a charset", op: opPullsGet, accept: []string{"application/vnd.github.patch; charset=utf-8"}, param: mediaPatch, header: "github.v3; param=patch"},
		{name: "the diff then the default", op: opPullsGet, accept: []string{"application/vnd.github.v3.diff, application/json"}, param: mediaDiff, header: "github.v3; param=diff"},
		{name: "the default then the diff", op: opPullsGet, accept: []string{"application/json, application/vnd.github.v3.diff"}, param: mediaDiff, header: "github.v3; param=diff"},
		{name: "the diff and the patch", op: opPullsGet, accept: []string{"application/vnd.github.v3.diff", "application/vnd.github.v3.patch"}, param: mediaDiff, header: "github.v3; param=diff.patch"},
		{name: "a diff with a format", op: opPullsGet, accept: []string{"application/vnd.github.diff+json"}, param: mediaDiff, header: "github.v3; param=diff; format=json"},
		{name: "a preview's diff", op: opPullsGet, accept: []string{"application/vnd.github.shadow-cat-preview.diff"}, param: mediaDiff, header: "github.v3; param=shadow-cat-preview.diff"},
		{name: "a diff of another operation", op: "repos/get", accept: []string{"application/vnd.github.v3.diff"}, header: "github.v3; param=diff"},
		// An issue comment's body params change which bodies it carries (card
		// 094), not its representation.
		{name: "a comment's full", op: "issues/get-comment", accept: []string{"application/vnd.github.v3.full+json"}, header: "github.v3; param=full; format=json"},
		{name: "a comment's html", op: "issues/list-comments", accept: []string{"application/vnd.github.html+json"}, header: "github.v3; param=html; format=json"},
		{name: "a commit's sha", op: "repos/get-commit", accept: []string{"application/vnd.github.sha"}, param: mediaSHA, header: "github.v3; param=sha"},
		{name: "a pull request's sha", op: opPullsGet, accept: []string{"application/vnd.github.sha"}, header: "github.v3; param=sha"},
		// Not acceptable: a 415.
		{name: "HTML", op: opPullsGet, accept: []string{"text/html"}, header: unknown, notAcceptable: true},
		// Not implemented.
		{name: "raw on an operation without a body", op: "repos/get", accept: []string{"application/vnd.github.raw+json"}, unsupported: "application/vnd.github.raw+json", header: "github.v3; param=raw; format=json"},
		{name: "html of an issue", op: opIssuesGet, accept: []string{"application/vnd.github.v3.html+json"}, unsupported: "application/vnd.github.v3.html+json", header: "github.v3; param=html; format=json"},
		{name: "too many parts", op: opPullsGet, accept: []string{"application/vnd.github.v3.diff.patch"}, unsupported: "application/vnd.github.v3.diff.patch"},
		{name: "not quite GitHub's", op: "repos/get", accept: []string{"application/vnd.githubx"}, unsupported: "application/vnd.githubx"},
	} {
		c := negotiate(tc.accept, tc.op)
		got := mediaChoice{param: c.param, unsupported: c.unsupported, header: c.header, notAcceptable: c.notAcceptable}
		want := mediaChoice{param: tc.param, unsupported: tc.unsupported, header: tc.header, notAcceptable: tc.notAcceptable}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v; want %+v", tc.name, got, want)
		}
	}
}

// accept is the Accept header pair for a media type.
func accept(media string) []string { return []string{"Accept", media} }

func TestMediaTypeNotImplemented(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, tc := range []struct{ path, media, op string }{
		{"/repos/acme/api", "application/vnd.github.raw+json", "repos/get"},
		{"/repos/acme/api/issues/13", "application/vnd.github.html+json", opIssuesGet}, // whether body stays isn't known
		{"/repos/acme/api/issues/13", "application/vnd.github.v3.text+json", opIssuesGet},
		{"/repos/acme/api/pulls/3/reviews", "application/vnd.github.raw+json", "pulls/list-reviews"},               // its own media type is another
		{"/repos/acme/api/pulls/3/reviews", "application/vnd.github-commitcomment.raw+json", "pulls/list-reviews"}, // no capture shows its header
	} {
		r := f.get(alice, tc.path, accept(tc.media)...)
		if r.Status != http.StatusNotImplemented {
			t.Errorf("%s as %s: %d, want 501", tc.path, tc.media, r.Status)
			continue
		}
		body := r.object(t)
		if body["message"] != "not implemented: media type "+tc.media || body["operation"] != tc.op || body["status"] != "501" || body["documentation_url"] == "" {
			t.Errorf("%s as %s: %v", tc.path, tc.media, body)
		}
	}
	// A preview is the default JSON.
	r := f.get(alice, "/repos/acme/api", accept("application/vnd.github.mercy-preview+json")...)
	if r.Status != http.StatusOK || r.object(t)["full_name"] != "acme/api" {
		t.Errorf("preview: %d %s", r.Status, r.Raw)
	}
}

// TestBodyMediaTypes: a pull request's and an issue's body as its media type
// asks (captured for a pull request: media-types 47 to 51): body always,
// body_text and body_html beside it, and a body the twin can't render, or
// none, not implemented.
func TestBodyMediaTypes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const plain, html = "Opened by the capture script.", `<p dir="auto">Opened by the capture script.</p>`
	f.append(eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: 3, Body: new(plain)}),
		eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: 1, Body: new("One.\n\nTwo, @dana.")}),
		eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: 7, Body: new("Some **bold** text.")}),
		eventlog.By("alice", prdomain.IssueEdited{Repo: "acme/api", Number: 13, Body: new(plain)}))
	for _, tc := range []struct {
		path, param string
		text, html  any
	}{
		{"/repos/acme/api/pulls/3", "raw", nil, nil},
		{"/repos/acme/api/pulls/3", "text", plain, nil},
		{"/repos/acme/api/pulls/3", "html", nil, html},
		{"/repos/acme/api/pulls/3", "full", plain, html},
		{"/repos/acme/api/issues/3", "full", plain, html},
		{"/repos/acme/api/issues/13", "raw", nil, nil},
		{"/repos/acme/api/issues/13", "full", plain, html},
	} {
		r := f.get(alice, tc.path, accept("application/vnd.github."+tc.param+"+json")...)
		wantStatus(t, r, http.StatusOK, "")
		got := r.object(t)
		if got["body"] != plain || got["body_text"] != tc.text || got["body_html"] != tc.html {
			t.Errorf("%s as %s: %v, %v, %v", tc.path, tc.param, got["body"], got["body_text"], got["body_html"])
		}
		if h := r.Header.Get("X-Github-Media-Type"); h != "github.v3; param="+tc.param+"; format=json" {
			t.Errorf("%s as %s: %s", tc.path, tc.param, h)
		}
	}
	if got := f.get(alice, "/repos/acme/api/pulls/1", accept("application/vnd.github.text+json")...).object(t); got["body_text"] != "One.\nTwo, @dana." {
		t.Errorf("paragraphs: %v", got["body_text"])
	}
	for _, path := range []string{"/repos/acme/api/pulls/1", "/repos/acme/api/pulls/7", "/repos/acme/api/pulls?state=all"} {
		wantStatus(t, f.get(alice, path, accept("application/vnd.github.full+json")...), http.StatusNotImplemented, "")
	}
	// raw is every list's default.
	for _, path := range []string{"/repos/acme/api/pulls?state=all", "/repos/acme/api/issues?state=all"} {
		raw, def := f.get(alice, path, accept("application/vnd.github.raw+json")...), f.get(alice, path)
		if raw.Status != http.StatusOK || raw.Raw != def.Raw {
			t.Errorf("%s as raw: %d %s", path, raw.Status, raw.Raw)
		}
	}
}

// What GitHub does with Accept where the twin has no text to serve (card
// 042's capture): a diff of an operation without one is its JSON, an Accept
// of nothing GitHub reads is a 415, and the media type header follows the
// Accept on errors too.
func TestMediaTypeOnOtherOperations(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.get(alice, "/repos/acme/api", accept("application/vnd.github.v3.diff")...)
	if r.Status != http.StatusOK || r.object(t)["full_name"] != "acme/api" || r.Header.Get("X-Github-Media-Type") != "github.v3; param=diff" {
		t.Errorf("diff of repos/get: %d %v %s", r.Status, r.Header, r.Raw)
	}
	r = f.get(alice, "/repos/acme/api", accept("text/html")...)
	if r.Status != http.StatusUnsupportedMediaType || r.Header.Get("X-Github-Media-Type") != "unknown" ||
		r.object(t)["message"] != "Unsupported 'Accept' header: 'text/html'. Must accept 'application/json'." {
		t.Errorf("text/html: %d %v %s", r.Status, r.Header, r.Raw)
	}
	r = f.get(alice, "/repos/acme/api/pulls/999", accept("application/vnd.github.v3.diff")...)
	if r.Status != http.StatusNotFound || r.Header.Get("X-Github-Media-Type") != "github.v3; param=diff" {
		t.Errorf("404: %d %v", r.Status, r.Header)
	}
	r = f.get(alice, "/repos/acme/api/pulls/1", accept("application/vnd.github.v3.diff, application/json")...)
	if r.Status != http.StatusOK || r.Header.Get("Content-Type") != "application/vnd.github.v3.diff,application/json; charset=utf-8" {
		t.Errorf("diff then json: %d %v", r.Status, r.Header)
	}
}

func TestPullDiff(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, n := range []string{"1", "3", "9"} {
		path := "/repos/acme/api/pulls/" + n
		js := f.get(alice, path)
		pull := js.object(t)
		r := f.get(alice, path, accept("application/vnd.github.v3.diff")...)
		if r.Status != http.StatusOK {
			t.Fatalf("#%s: %d %s", n, r.Status, r.Raw)
		}
		h := r.Header
		if h.Get("Content-Type") != "application/vnd.github.v3.diff; charset=utf-8" || h.Get("X-Github-Media-Type") != "github.v3; param=diff" {
			t.Errorf("#%s: headers %v", n, h)
		}
		if h.Get(omittedHeader) != "" || h.Get("ETag") == "" || h.Get("ETag") == js.Header.Get("ETag") || h.Get("Last-Modified") != js.Header.Get("Last-Modified") {
			t.Errorf("#%s: caching headers %v, JSON's %v", n, h, js.Header)
		}
		// The diff agrees with the pull request's counts.
		files := strings.Count(r.Raw, "\ndiff --git ") + strings.Count(r.Raw[:min(len(r.Raw), 11)], "diff --git ")
		added := len(regexp.MustCompile(`(?m)^\+([^+]|\+[^+]|\+\+[^ ]|$)`).FindAllString(r.Raw, -1))
		deleted := len(regexp.MustCompile(`(?m)^-([^-]|-[^-]|--[^ ]|$)`).FindAllString(r.Raw, -1))
		if files != num(t, pull, "changed_files") || added != num(t, pull, "additions") || deleted != num(t, pull, "deletions") {
			t.Errorf("#%s: diff has %d files +%d -%d, the pull request %v +%v -%v", n, files, added, deleted, pull["changed_files"], pull["additions"], pull["deletions"])
		}
		// A conditional request on the diff's ETag.
		if c := f.get(alice, path, "Accept", "application/vnd.github.v3.diff", ifNoneMatch, h.Get("ETag")); c.Status != http.StatusNotModified {
			t.Errorf("#%s: If-None-Match on the diff: %d", n, c.Status)
		}
	}
	// A pull request the viewer can't see is the same 404 as with JSON.
	missing := f.get(alice, "/repos/acme/api/pulls/999", accept("application/vnd.github.v3.diff")...)
	if missing.Status != http.StatusNotFound || missing.object(t)["message"] != "Not Found" {
		t.Errorf("missing: %d %s", missing.Status, missing.Raw)
	}
}

func TestPullPatch(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	commits := f.get(alice, "/repos/acme/api/pulls/9/commits").list(t)
	r := f.get(alice, "/repos/acme/api/pulls/9", accept("application/vnd.github.v3.patch")...)
	if r.Status != http.StatusOK || r.Header.Get("Content-Type") != "application/vnd.github.v3.patch; charset=utf-8" || r.Header.Get("X-Github-Media-Type") != "github.v3; param=patch" {
		t.Fatalf("%d %v %s", r.Status, r.Header, r.Raw)
	}
	// One mail per commit, in the commit list's order, numbered of five.
	mails := regexp.MustCompile(`(?m)^From ([0-9a-f]{40}) Mon Sep 17 00:00:00 2001$`).FindAllStringSubmatch(r.Raw, -1)
	if len(mails) != len(commits) {
		t.Fatalf("%d mails for %d commits", len(mails), len(commits))
	}
	for i, m := range mails {
		if m[1] != commits[i]["sha"] {
			t.Errorf("mail %d is %s, commit %d %v", i+1, m[1], i+1, commits[i]["sha"])
		}
	}
	if !strings.Contains(r.Raw, "\nSubject: [PATCH 1/5] ") || !strings.Contains(r.Raw, "\nSubject: [PATCH 5/5] ") {
		t.Errorf("numbering:\n%s", r.Raw)
	}
}

// A binary file: the diff says it differs, as git does; the patch would be a
// GIT binary patch the twin can't write, so it is a 501.
func TestPullDiffAndPatchOfABinaryFile(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Add notes", Files: []prdomain.File{{Path: "notes.txt", Content: "one\ntwo\nthree\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "move-notes", From: "main", Commits: []prdomain.PushedCommit{{Message: "Move the notes", Files: []prdomain.File{{Path: "notes.txt", Delete: true}, {Path: "docs/notes.txt", Content: "one\ntwo\nthree\n"}, {Path: "logo.png", ContentBase64: "iVBORw0KGgoAAAAA"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Move the notes", Base: "main", Head: "move-notes"}))
	r := f.get(alice, "/repos/acme/api/pulls/15", accept("application/vnd.github.diff")...)
	want := "diff --git a/notes.txt b/docs/notes.txt\nsimilarity index 100%\nrename from notes.txt\nrename to docs/notes.txt\n" +
		"diff --git a/logo.png b/logo.png\nnew file mode 100644\nindex 0000000..c9576d5\nBinary files /dev/null and b/logo.png differ\n"
	if r.Status != http.StatusOK || r.Raw != want {
		t.Errorf("diff: %d\n%s\nwant\n%s", r.Status, r.Raw, want)
	}
	p := f.get(alice, "/repos/acme/api/pulls/15", accept("application/vnd.github.patch")...)
	if p.Status != http.StatusNotImplemented || p.object(t)["message"] != "not implemented: the patch of a commit that changes a binary file" {
		t.Errorf("patch: %d %s", p.Status, p.Raw)
	}
}

// TestPullDiffPastThreeHundredFiles: GitHub refuses a pull request's diff
// and patch past 300 files with a 406 that says to list the files instead
// (believed, service_pr_text.go), and serves one of 300; the file list
// still pages through them all.
func TestPullDiffPastThreeHundredFiles(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	files := func(n int) []prdomain.File {
		out := make([]prdomain.File, n)
		for i := range out {
			out[i] = prdomain.File{Path: fmt.Sprintf("many/f%03d.txt", i), Content: fmt.Sprintf("%d\n", i)}
		}
		return out
	}
	f.append(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "three-hundred", From: "main", Commits: []prdomain.PushedCommit{{Message: "Add 300 files", Files: files(300)}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "300 files", Base: "main", Head: "three-hundred"}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "three-hundred-one", From: "main", Commits: []prdomain.PushedCommit{{Message: "Add 301 files", Files: files(301)}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "301 files", Base: "main", Head: "three-hundred-one"}))
	for _, media := range []string{"diff", "patch"} {
		if r := f.get(alice, "/repos/acme/api/pulls/15", accept("application/vnd.github."+media)...); r.Status != http.StatusOK ||
			strings.Count(r.Raw, "diff --git ") != 300 {
			t.Errorf("the %s of 300 files: %d, %d files", media, r.Status, strings.Count(r.Raw, "diff --git "))
		}
		r := f.get(alice, "/repos/acme/api/pulls/16", accept("application/vnd.github."+media)...)
		want := `{"message":"Sorry, the diff exceeded the maximum number of files (300). Consider using 'List pull requests files' API or locally cloning the repository instead.",` +
			`"errors":[{"resource":"PullRequest","field":"diff","code":"too_large"}],` +
			`"documentation_url":"https://docs.github.com/rest/pulls/pulls#list-pull-requests-files","status":"406"}`
		if r.Status != http.StatusNotAcceptable || strings.TrimSpace(r.Raw) != want {
			t.Errorf("the %s of 301 files: %d %s", media, r.Status, r.Raw)
		}
	}
	if got := f.get(alice, "/repos/acme/api/pulls/16/files?per_page=100&page=4").list(t); len(got) != 1 {
		t.Errorf("the 301st file is listed: %d on page 4", len(got))
	}
}
