package rest

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

const checkSuitesPath = "/repos/acme/api/check-suites"
const secondCheckWriter = "token:rest-checks-other-token"

// Offline contracts from the pinned checks/suites and checks/runs operation
// descriptions. No observed-GitHub claims are made by these tests.
func TestCheckSuiteRESTLifecycle(t *testing.T) {
	t.Parallel()
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			addCheckApp(f, "rest-checks", "write")
			addCheckApp(f, "rest-checks-other", "write")
			h := []string{"X-GitHub-Api-Version", version}
			sha := statusHead(t, f)
			body := fmt.Sprintf(`{"head_sha":%q}`, sha)
			create := f.send(http.MethodPost, checkWriter, checkSuitesPath, body, h...)
			wantStatus(t, create, http.StatusCreated, "")
			if got := create.Header.Get(versionSelectedHeader); got != version {
				t.Errorf("selected %q, want %q", got, version)
			}
			suite := create.object(t)
			path := checkPath(t, suite, "url")
			if suite["head_sha"] != sha || suite["status"] != "queued" || suite["conclusion"] != nil || suite["latest_check_runs_count"] != float64(0) {
				t.Fatalf("new suite: %s", create.Raw)
			}
			if sub(t, suite, "head_commit")["id"] != sha || sub(t, suite, "repository")["full_name"] != "acme/api" || sub(t, suite, "app")["slug"] != "rest-checks" {
				t.Errorf("new suite lacks commit, repository, or App: %s", create.Raw)
			}
			checkSuitePRAndFlags(t, suite)
			read := f.get("", path, h...)
			wantStatus(t, read, http.StatusOK, "")
			if got := read.Header.Get(omittedHeader); got != "rerequestable,runs_rerequestable" {
				t.Errorf("the omitted rerequest flags should be advertised: %q", got)
			}
			if read.Raw != create.Raw {
				t.Errorf("GET and create differ: %s vs %s", read.Raw, create.Raw)
			}
			before := len(f.tw.EventsAfter(0))
			duplicate := f.send(http.MethodPost, checkWriter, checkSuitesPath, body, h...)
			wantStatus(t, duplicate, http.StatusOK, "")
			if duplicate.Raw != create.Raw || len(f.tw.EventsAfter(0)) != before {
				t.Fatalf("an existing suite must be returned without an event: %s", duplicate.Raw)
			}
			testSuiteRerequests(t, f, version, path, suite["id"], sha)
			testSuiteCreateRefusals(t, f, h, body)
		})
	}
}

func checkSuitePRAndFlags(t *testing.T, suite map[string]any) {
	t.Helper()
	for _, field := range []string{"rerequestable", "runs_rerequestable"} {
		if _, ok := suite[field]; ok {
			t.Errorf("%s is not modelled", field)
		}
	}
	if pr := onlyCheckListObject(t, suite, "pull_requests"); pr["number"] != float64(3) {
		t.Errorf("matching pull request: %v", pr)
	}
}

func testSuiteCreateRefusals(t *testing.T, f *fixture, headers []string, valid string) {
	t.Helper()
	addCheckApp(f, "rest-checks-reader", "read")
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "metadata-missing", Name: "No homepage", Owner: "acme", Permissions: map[string]string{"checks": "write"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "metadata-missing", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "metadata-missing-token", Login: "metadata-missing[bot]"}))
	before := len(f.tw.EventsAfter(0))
	for _, tc := range []struct {
		actor, body string
		status      int
	}{
		{"alice", valid, http.StatusForbidden},
		{"token:rest-checks-reader-token", valid, http.StatusForbidden},
		{"token:metadata-missing-token", valid, http.StatusNotImplemented},
		{checkWriter, `{"head_sha":"rework-config"}`, http.StatusNotImplemented},
		{checkWriter, `{"head_sha":"0123456789012345678901234567890123456789"}`, http.StatusUnprocessableEntity},
	} {
		wantStatus(t, f.send(http.MethodPost, tc.actor, checkSuitesPath, tc.body, headers...), tc.status, "")
	}
	if len(f.tw.EventsAfter(0)) != before {
		t.Fatal("refused create-suite appended an event")
	}
}

func testSuiteRerequests(t *testing.T, f *fixture, version, path string, id any, sha string) {
	t.Helper()
	h := []string{"X-GitHub-Api-Version", version}
	run := createCheck(t, f, version, `,"conclusion":"success"`)
	build := fmt.Sprintf(`{"name":"lint","head_sha":%q,"conclusion":"failure"}`, sha)
	lint := f.send(http.MethodPost, checkWriter, checkRunsPath, build, h...)
	wantStatus(t, lint, http.StatusCreated, "")
	if sub(t, run, "check_suite")["id"] != id || sub(t, lint.object(t), "check_suite")["id"] != id {
		t.Fatal("runs did not join the explicitly created suite")
	}
	read := f.get("", path, h...)
	wantStatus(t, read, http.StatusOK, "")
	complete := read.object(t)
	if complete["status"] != "completed" || complete["conclusion"] != "failure" || complete["latest_check_runs_count"] != float64(2) {
		t.Fatalf("completed suite: %s", read.Raw)
	}
	peers := f.get("", checkPath(t, complete, "check_runs_url"), h...)
	wantStatus(t, peers, http.StatusOK, "")
	if peers.object(t)["total_count"] != float64(2) {
		t.Errorf("suite run link: %s", peers.Raw)
	}
	runPath := checkPath(t, run, "url")
	before := len(f.tw.EventsAfter(0))
	wantStatus(t, f.send(http.MethodPost, secondCheckWriter, runPath+"/rerequest", "", h...), http.StatusForbidden, "")
	if len(f.tw.EventsAfter(0)) != before {
		t.Fatal("another App rerequested a run")
	}
	assertSuiteReset(t, f, "alice", runPath+"/rerequest", path, runPath, h)
	// Until a run changes, neither endpoint may reset the queued suite again.
	for _, target := range []string{path, runPath} {
		assertRerequestRefused(t, f, target, path, "which is queued", h)
	}
	wantStatus(t, f.send(http.MethodPatch, checkWriter, runPath, `{"external_id":"ready-again"}`, h...), http.StatusOK, "")
	assertSuiteReset(t, f, checkWriter, path+"/rerequest", path, runPath, h)
}

// Active suites and superseded attempts are unmodelled, not claims about
// which rerequests GitHub accepts. Refusals must leave the suite intact.
func TestCheckRunRESTRerequestRefusesActiveOrSuperseded(t *testing.T) {
	t.Parallel()
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			addCheckApp(f, "rest-checks", "write")
			h := []string{"X-GitHub-Api-Version", version}
			build := createCheck(t, f, version, `,"conclusion":"success"`)
			path := fmt.Sprintf("%s/%.0f", checkSuitesPath, sub(t, build, "check_suite")["id"])
			buildPath := checkPath(t, build, "url")
			lint := f.send(http.MethodPost, checkWriter, checkRunsPath,
				fmt.Sprintf(`{"name":"lint","head_sha":%q,"status":"in_progress"}`, statusHead(t, f)), h...)
			wantStatus(t, lint, http.StatusCreated, "")
			assertRerequestRefused(t, f, buildPath, path, "which is in_progress", h)
			lintPath := checkPath(t, lint.object(t), "url")
			wantStatus(t, f.send(http.MethodPatch, checkWriter, lintPath, `{"conclusion":"success"}`, h...), http.StatusOK, "")

			retry := createCheck(t, f, version, `,"status":"in_progress"`)
			retryPath := checkPath(t, retry, "url")
			assertRerequestRefused(t, f, buildPath, path, "which is superseded", h)
			wantStatus(t, f.send(http.MethodPatch, checkWriter, retryPath, `{"conclusion":"success"}`, h...), http.StatusOK, "")
			assertRerequestRefused(t, f, buildPath, path, "which is superseded", h)
			assertSuiteReset(t, f, checkWriter, retryPath+"/rerequest", path, retryPath, h)
		})
	}
}

func assertRerequestRefused(t *testing.T, f *fixture, target, suitePath, detail string, h []string) {
	t.Helper()
	before := f.get("", suitePath, h...)
	wantStatus(t, before, http.StatusOK, "")
	count := len(f.tw.EventsAfter(0))
	r := f.send(http.MethodPost, checkWriter, target+"/rerequest", "", h...)
	wantStatus(t, r, http.StatusNotImplemented, "")
	if message := str(t, r.object(t), "message"); !strings.Contains(message, detail) {
		t.Errorf("rerequest error %q, want detail %q", message, detail)
	}
	after := f.get("", suitePath, h...)
	wantStatus(t, after, http.StatusOK, "")
	if len(f.tw.EventsAfter(0)) != count || after.Raw != before.Raw {
		t.Fatalf("refusal changed the suite: %s vs %s", after.Raw, before.Raw)
	}
}

func assertSuiteReset(t *testing.T, f *fixture, actor, rerequestPath, suitePath, runPath string, h []string) {
	t.Helper()
	result := f.send(http.MethodPost, actor, rerequestPath, "", h...)
	wantStatus(t, result, http.StatusCreated, "")
	if len(result.object(t)) != 0 {
		t.Errorf("rerequest should return empty object: %s", result.Raw)
	}
	got := f.get("", suitePath, h...)
	wantStatus(t, got, http.StatusOK, "")
	if suite := got.object(t); suite["status"] != "queued" || suite["conclusion"] != nil || suite["latest_check_runs_count"] != float64(2) {
		t.Errorf("rerequest should only reset the suite: %s", got.Raw)
	}
	got = f.get("", runPath, h...)
	wantStatus(t, got, http.StatusOK, "")
	if p := got.object(t); p["status"] != "completed" || p["conclusion"] != "success" {
		t.Errorf("rerequest changed the run: %s", got.Raw)
	}
}

func TestCheckSuiteRESTListAndPreferences(t *testing.T) {
	t.Parallel()
	for _, version := range []string{string(Version20221128), string(Version20260310)} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			addCheckApp(f, "rest-checks", "write")
			addCheckApp(f, "rest-checks-other", "write")
			h := []string{"X-GitHub-Api-Version", version}
			run := createCheck(t, f, version, "")
			sha := statusHead(t, f)
			other := f.send(http.MethodPost, secondCheckWriter, checkSuitesPath, fmt.Sprintf(`{"head_sha":%q}`, sha), h...)
			wantStatus(t, other, http.StatusCreated, "")
			id := sub(t, run, "check_suite")["id"]
			path := fmt.Sprintf("%s/%.0f", checkSuitesPath, id)
			assertRerequestRefused(t, f, path, path, "which is queued", h)
			ref := "/repos/acme/api/commits/" + url.PathEscape("heads/rework-config") + "/check-suites"
			first := f.get("", ref+"?per_page=1", h...)
			checkSuiteList(t, first, 2, other.object(t)["id"])
			checkSuiteList(t, f.get("", nextCheckLink(t, first), h...), 2, id)
			appID := sub(t, run, "app")["id"]
			filtered := fmt.Sprintf("%s?app_id=%.0f&check_name=build", ref, appID)
			checkSuiteList(t, f.get("", filtered, h...), 1, id)
			checkSuiteList(t, f.get("", filtered+"-missing", h...), 0, nil)
			wantStatus(t, f.get("", ref+"?check_name=", h...), http.StatusNotImplemented, "")
			wantStatus(t, f.get("", ref+"?app_id=bad", h...), http.StatusNotImplemented, "")
			wantStatus(t, f.get("", "/repos/acme/ops/check-suites/1", h...), http.StatusNotFound, "")
			testSuitePreferences(t, f, h, appID)
		})
	}
}

func checkSuiteList(t *testing.T, response reply, count int, id any) {
	t.Helper()
	wantStatus(t, response, http.StatusOK, "")
	o := response.object(t)
	if o["total_count"] != float64(count) {
		t.Fatalf("wanted total_count %d: %s", count, response.Raw)
	}
	if id == nil {
		if items, ok := o["check_suites"].([]any); !ok || len(items) != 0 {
			t.Errorf("expected an empty array: %s", response.Raw)
		}
	} else if item := onlyCheckListObject(t, o, "check_suites"); item["id"] != id {
		t.Errorf("wanted suite %v: %s", id, response.Raw)
	}
}

func testSuitePreferences(t *testing.T, f *fixture, headers []string, appID any) {
	t.Helper()
	path := checkSuitesPath + "/preferences"
	before := len(f.tw.EventsAfter(0))
	setting := fmt.Sprintf(`{"app_id":%.0f,"setting":false}`, appID)
	body := func(entries string) string { return `{"auto_trigger_checks":[` + entries + `]}` }
	valid := body(setting)
	wantStatus(t, f.send(http.MethodPatch, "alice", path, valid, headers...), http.StatusNotFound, "")
	unknown := body(setting + `,{"app_id":999999,"setting":false}`)
	missing := body(fmt.Sprintf(`{"app_id":%.0f}`, appID))
	duplicate := body(setting + fmt.Sprintf(`,{"app_id":%.0f,"setting":true}`, appID))
	for _, invalid := range []string{unknown, duplicate} {
		wantStatus(t, f.send(http.MethodPatch, "owen", path, invalid, headers...), http.StatusNotImplemented, "")
	}
	wantStatus(t, f.send(http.MethodPatch, "owen", path, missing, headers...), http.StatusUnprocessableEntity, "")
	for _, empty := range []string{`{}`, `{"auto_trigger_checks":[]}`} {
		wantStatus(t, f.send(http.MethodPatch, "owen", path, empty, headers...), http.StatusOK, "")
	}
	if len(f.tw.EventsAfter(0)) != before {
		t.Fatal("refused or empty preferences request appended an event")
	}
	resp := f.send(http.MethodPatch, "owen", path, valid, headers...)
	wantStatus(t, resp, http.StatusOK, "")
	o := resp.object(t)
	prefs := sub(t, o, "preferences")
	items, _ := prefs["auto_trigger_checks"].([]any)
	for _, item := range items {
		if p, ok := item.(map[string]any); ok && p["app_id"] == appID && p["setting"] == false {
			return
		}
	}
	t.Errorf("preference for App %v was not persisted: %s", appID, resp.Raw)
}
