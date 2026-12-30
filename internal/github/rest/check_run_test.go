package rest

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const checkRunsPath = "/repos/acme/api/check-runs"
const checkWriter = "token:rest-checks-token"

// Register a test-specific App; these REST tests don't need the base world's
// CI App (or any GitHub credentials).
func addCheckApp(f *fixture, slug, permission string) {
	f.t.Helper()
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: "REST Checks", Owner: "acme", URL: "https://checks.example.test/", Permissions: map[string]string{"checks": permission, "contents": "read", "metadata": "read"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": permission, "contents": "read", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: slug + "-token", Login: slug + "[bot]"}))
}

func createCheck(t *testing.T, f *fixture, version, fields string) map[string]any {
	t.Helper()
	body := fmt.Sprintf(`{"name":"build","head_sha":%q%s}`, statusHead(t, f), fields)
	r := f.send(http.MethodPost, checkWriter, checkRunsPath, body, "X-GitHub-Api-Version", version)
	wantStatus(t, r, http.StatusCreated, "")
	if got := r.Header.Get(versionSelectedHeader); got != version {
		t.Errorf("selected %q, want %q", got, version)
	}
	return r.object(t)
}

func TestCheckRunRESTRepresentation(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			addCheckApp(f, "rest-checks", "write")
			queued := createCheck(t, f, version, "")
			if queued["status"] != "queued" || queued["conclusion"] != nil || queued["completed_at"] != nil || queued["external_id"] != nil ||
				queued["details_url"] != "https://checks.example.test/" || sub(t, queued, "app")["slug"] != "rest-checks" {
				t.Fatalf("queued: %v", queued)
			}
			if _, ok := queued["deployment"]; ok {
				t.Error("deployment is not modelled")
			}
			pr := onlyCheckListObject(t, queued, "pull_requests")
			if pr["number"] != float64(3) {
				t.Fatalf("matching pull request: %v", pr)
			}
			path := checkPath(t, queued, "url")
			update := f.send(http.MethodPatch, checkWriter, path, `{"conclusion":"success","started_at":"2026-11-29T00:00:00Z","external_id":"job-12","output":{"title":"Build","summary":"Passed"}}`, "X-GitHub-Api-Version", version)
			wantStatus(t, update, http.StatusOK, "")
			read := f.get("", path, "X-GitHub-Api-Version", version)
			wantStatus(t, read, http.StatusOK, "")
			if read.Raw != update.Raw {
				t.Errorf("GET and PATCH disagree: %s vs %s", read.Raw, update.Raw)
			}
			got := read.object(t)
			if got["status"] != "completed" || got["conclusion"] != "success" || got["external_id"] != "job-12" || got["started_at"] != "2026-11-29T00:00:00Z" ||
				sub(t, got, "output")["summary"] != "Passed" {
				t.Errorf("completed: %v", got)
			}
		})
	}
}

func checkPath(t *testing.T, body map[string]any, key string) string {
	t.Helper()
	u, err := url.Parse(str(t, body, key))
	if err != nil || u.Host != "twin.test" {
		t.Fatalf("%s is not a twin API URL: %v (%v)", key, u, err)
	}
	return u.RequestURI()
}

func TestCheckRunRESTLists(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	addCheckApp(f, "rest-checks", "write")
	const version = "2026-03-10"
	first := createCheck(t, f, version, `,"status":"in_progress"`)
	second := createCheck(t, f, version, `,"conclusion":"failure"`)
	suiteID := sub(t, second, "check_suite")["id"]
	if sub(t, first, "check_suite")["id"] != suiteID {
		t.Fatal("same App and SHA didn't share a suite")
	}
	appID := sub(t, second, "app")["id"]
	ref := "/repos/acme/api/commits/" + url.PathEscape("heads/rework-config") + "/check-runs"
	suite := fmt.Sprintf("/repos/acme/api/check-suites/%.0f/check-runs", suiteID)
	for _, apiVersion := range []string{"2022-11-28", "2026-03-10"} {
		for _, path := range []string{ref, suite} {
			header := []string{"X-GitHub-Api-Version", apiVersion}
			latest := f.get("", path, header...)
			checkListItem(t, latest, 1, second["id"])
			wantStatus(t, f.get("", path+"?check_name=", header...), http.StatusNotImplemented, "not implemented: empty checks check_name filter")
			all := f.get("", path+"?filter=all&per_page=1&check_name=build", header...)
			checkListItem(t, all, 2, second["id"])
			next := nextCheckLink(t, all)
			checkListItem(t, f.get("", next, header...), 2, first["id"])
			status := f.get("", path+"?filter=all&status=in_progress", header...)
			checkListItem(t, status, 1, first["id"])
		}
	}
	checkListItem(t, f.get("", fmt.Sprintf("%s?app_id=%.0f", ref, appID)), 1, second["id"])
	empty := f.get("", ref+"?app_id=999999")
	wantStatus(t, empty, http.StatusOK, "")
	if empty.object(t)["total_count"] != float64(0) || len(subs(t, empty.object(t), "check_runs")) != 0 || empty.Header.Get("Link") != "" {
		t.Errorf("empty list: %s %v", empty.Raw, empty.Header)
	}
}

func checkListItem(t *testing.T, response reply, count int, id any) {
	t.Helper()
	wantStatus(t, response, http.StatusOK, "")
	body := response.object(t)
	run := onlyCheckListObject(t, body, "check_runs")
	if body["total_count"] != float64(count) || run["id"] != id {
		t.Errorf("want count %d and item %v, got %s", count, id, response.Raw)
	}
}

func onlyCheckListObject(t *testing.T, body map[string]any, key string) map[string]any {
	t.Helper()
	items := subs(t, body, key)
	if len(items) != 1 {
		t.Fatalf("%s: want one object, got %v", key, items)
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("%s: item isn't an object: %v", key, items[0])
	}
	return item
}

func nextCheckLink(t *testing.T, response reply) string {
	t.Helper()
	for part := range strings.SplitSeq(response.Header.Get("Link"), ", ") {
		if target, ok := strings.CutSuffix(part, `>; rel="next"`); ok {
			u, err := url.Parse(strings.TrimPrefix(target, "<"))
			if err == nil && u.Host == "twin.test" {
				return u.RequestURI()
			}
		}
	}
	t.Fatalf("no followable next link: %q", response.Header.Get("Link"))
	return ""
}

func TestCheckRunRESTAnnotations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	addCheckApp(f, "rest-checks", "write")
	const annotation = `{"path":"config.go","start_line":1,"end_line":1,"start_column":2,"end_column":3,"annotation_level":"warning","message":%q}`
	created := createCheck(t, f, "2022-11-28", `,"output":{"title":"Test","summary":"Initial","annotations":[`+fmt.Sprintf(annotation, "first")+`]}`)
	path := checkPath(t, created, "url")
	updated := f.send(http.MethodPatch, checkWriter, path, `{"output":{"title":"Test","summary":"Updated","annotations":[`+fmt.Sprintf(annotation, "second")+`]}}`)
	wantStatus(t, updated, http.StatusOK, "")
	out := sub(t, updated.object(t), "output")
	if out["annotations_count"] != float64(2) {
		t.Fatalf("annotations did not append: %v", out)
	}
	page := f.get("", checkPath(t, out, "annotations_url")+"?per_page=1")
	wantStatus(t, page, http.StatusOK, "")
	more := f.get("", nextCheckLink(t, page), "X-GitHub-Api-Version", "2026-03-10")
	wantStatus(t, more, http.StatusOK, "")
	a, b := page.list(t), more.list(t)
	if len(a) != 1 || len(b) != 1 || a[0]["message"] != "first" || b[0]["message"] != "second" || a[0]["title"] != nil || a[0]["start_column"] != float64(2) {
		t.Fatalf("annotation pages: %v then %v", a, b)
	}
	wantStatus(t, f.get("", checkPath(t, a[0], "blob_href")), http.StatusOK, "")

	tooMany := strings.TrimSuffix(strings.Repeat(fmt.Sprintf(annotation, "extra")+",", 51), ",")
	var response reply
	twintest.WantNothingAppended(t, f.tw, func() {
		response = f.send(http.MethodPatch, checkWriter, path, `{"output":{"title":"Test","summary":"Too many","annotations":[`+tooMany+`]}}`)
	})
	wantStatus(t, response, http.StatusUnprocessableEntity, "")
}

func TestCheckRunRESTRefusesUnrenderableAnnotations(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			addCheckApp(f, "rest-checks", "write")
			f.append(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "rework-config", Commits: []prdomain.PushedCommit{{Message: "Add CI configuration", Files: []prdomain.File{{Path: "ci/config.yml", Content: "jobs: []"}}}}}))
			const annotation = `{"path":%q,"start_line":1,"end_line":1,"annotation_level":"failure","message":"failed"}`
			valid := fmt.Sprintf(annotation, "ci/config.yml")
			fields := `,"output":{"title":"CI","summary":"Failed","annotations":[` + valid + `]}`
			created := createCheck(t, f, version, fields)
			path := checkPath(t, created, "url")
			for _, c := range []struct{ method, target, prefix, badPath string }{
				{http.MethodPost, checkRunsPath, fmt.Sprintf(`{"name":"new","head_sha":%q,`, statusHead(t, f)), "ci"},
				{http.MethodPatch, path, `{`, "generated.txt"},
			} {
				body := c.prefix + `"output":{"title":"CI","summary":"Failed","annotations":[` + valid + `,` + fmt.Sprintf(annotation, c.badPath) + `]}}`
				var r reply
				twintest.WantNothingAppended(t, f.tw, func() {
					r = f.send(c.method, checkWriter, c.target, body, "X-GitHub-Api-Version", version)
				})
				wantStatus(t, r, http.StatusNotImplemented, "not implemented: blob_href for a check annotation without a blob at its path")
			}
			annotations := f.get("", checkPath(t, sub(t, created, "output"), "annotations_url"), "X-GitHub-Api-Version", version)
			wantStatus(t, annotations, http.StatusOK, "")
			if got := annotations.list(t); len(got) != 1 || got[0]["path"] != "ci/config.yml" {
				t.Errorf("original annotations changed: %s", annotations.Raw)
			}
		})
	}
}

func TestCheckRunRESTRefusalsAndStale(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	addCheckApp(f, "rest-checks", "write")
	addCheckApp(f, "another-checks", "write")
	addCheckApp(f, "read-checks", "read")
	created := createCheck(t, f, "2026-03-10", "")
	path := checkPath(t, created, "url")
	valid := fmt.Sprintf(`{"name":"build","head_sha":%q}`, statusHead(t, f))
	for _, c := range []struct {
		method, viewer, path, body, message string
		status                              int
	}{
		{http.MethodPost, world.Alice, checkRunsPath, valid, "You must authenticate via a GitHub App.", http.StatusForbidden},
		{http.MethodPost, "", checkRunsPath, valid, "Requires authentication", http.StatusUnauthorized},
		{http.MethodPost, "token:read-checks-token", checkRunsPath, valid, "Resource not accessible by integration", http.StatusForbidden},
		{http.MethodPatch, "token:another-checks-token", path, `{"name":"other"}`, "Not Found", http.StatusNotFound},
		{http.MethodPatch, checkWriter, path, `{"status":"completed"}`, msgValidationFailed, http.StatusUnprocessableEntity},
		{http.MethodPatch, checkWriter, path, `{"conclusion":"stale"}`, msgValidationFailed, http.StatusUnprocessableEntity},
		{http.MethodPatch, checkWriter, path, `{"status":"waiting"}`, "", http.StatusNotImplemented},
		{http.MethodPost, checkWriter, checkRunsPath, `{"name":"x","head_sha":"0000000000000000000000000000000000000000"}`, msgNoCommitFound + strings.Repeat("0", 40), http.StatusUnprocessableEntity},
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.viewer, c.path, c.body) })
		wantStatus(t, r, c.status, c.message)
	}
	wantStatus(t, f.get("", "/repos/acme/ops/check-runs/"+fmt.Sprintf("%.0f", created["id"])), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(world.AppBot, path), http.StatusOK, "") // public, so without checks:read
	wantStatus(t, f.get(world.AppBot, "/repos/acme/ops/check-runs/1"), http.StatusForbidden, "Resource not accessible by integration")
	wantStatus(t, f.get("", "/repos/acme/api/commits/no-such-ref/check-runs"), http.StatusUnprocessableEntity, msgNoCommitFound+"no-such-ref")
	wantStatus(t, f.get("", "/repos/acme/api/check-suites/999999/check-runs"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get("", checkRunsPath+"/999999/annotations"), http.StatusNotFound, "Not Found")
	if _, err := f.tw.AdvanceClock(14 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	stale := f.get("", path)
	wantStatus(t, stale, http.StatusOK, "")
	if got := stale.object(t); got["status"] != "completed" || got["conclusion"] != "stale" {
		t.Errorf("stale run: %s", stale.Raw)
	}
}
