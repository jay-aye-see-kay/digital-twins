package agreement

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	checkSuiteRepoPath = "/repos/" + world.RepoAPI
	otherChecksApp     = "agreement-other-ci"
	otherChecksToken   = "fake-token-agreement-other-ci"
)

// Exercise suite writes in each REST version and check the resulting state.
// TestCheckSuiteWritesReadBackOverGraphQL covers the cross-API read-back.
func TestCheckSuiteWritesReadBackOverREST(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			en := newEnv(t)
			en.prepareRESTVersions()
			en.appendEvents(eventlog.By("owen", orgdomain.AppRegistered{Slug: otherChecksApp, Name: "Other CI", Owner: "acme", URL: "https://checks.example.test/", Permissions: map[string]string{"checks": "write", "contents": "read", "metadata": "read"}}),
				eventlog.By("owen", orgdomain.AppInstalled{App: otherChecksApp, Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": "write", "contents": "read", "metadata": "read"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: otherChecksToken, Login: otherChecksApp + "[bot]"}))
			c := en.client(t, version, 1)
			f := tellCheckSuiteWrites(c)
			f.checkLists(c)
			f.checkRerequests(c)
			f.checkLatestCount(c)
			f.checkPreferences(c)
		})
	}
}

type checkSuiteWriteFixture struct {
	sha, build, suite, otherSuite string
	app, otherApp                 float64
}

func tellCheckSuiteWrites(c *client) checkSuiteWriteFixture {
	c.t.Helper()
	owner := viewerNamed(world.Owner)
	sha, failed := restRev(c, owner, world.RepoAPI, checkBuildRef)
	if failed != nil {
		c.t.Fatalf("resolve PR head: %s", trim(failed.detail))
	}
	base := checkSuiteRepoPath + "/check-suites"
	body := fmt.Sprintf(`{"head_sha":%q}`, sha)
	sendSuiteWrite(c, http.MethodPost, base, world.Token(world.Alice), body, http.StatusForbidden)
	sendSuiteWrite(c, http.MethodPost, base, world.AppToken, body, http.StatusForbidden)
	ci := sendSuiteWrite(c, http.MethodPost, base, world.CIAppToken, body, http.StatusCreated)
	other := sendSuiteWrite(c, http.MethodPost, base, otherChecksToken, body, http.StatusCreated)
	f := checkSuiteWriteFixture{
		sha: sha, suite: suiteSubject(c.t, ci), otherSuite: suiteSubject(c.t, other),
		app: num(obj(ci["app"])["id"]), otherApp: num(obj(other["app"])["id"]),
	}
	if f.suite == f.otherSuite || f.app <= 0 || f.otherApp <= 0 || f.app == f.otherApp {
		c.t.Fatalf("expected distinct App-owned suites: %v and %v", ci, other)
	}
	anon := viewerNamed("")
	for _, subject := range []string{f.suite, f.otherSuite} {
		wantSuiteState(c.t, restCheckSuite(c, anon, subject, variant{}), sha, "queued", nil, 0)
	}
	run := sendSuiteWrite(c, http.MethodPost, checkSuiteRepoPath+"/check-runs", world.CIAppToken,
		fmt.Sprintf(`{"head_sha":%q,"name":"build","conclusion":"success"}`, sha), http.StatusCreated)
	if num(run["id"]) <= 0 || suiteSubject(c.t, obj(run["check_suite"])) != f.suite {
		c.t.Fatalf("run did not join the existing suite %s: %v", f.suite, run)
	}
	f.build = fmt.Sprintf("%s#%.0f", world.RepoAPI, num(run["id"]))
	return f
}

func (f checkSuiteWriteFixture) checkLists(c *client) {
	c.t.Helper()
	anon := viewerNamed("")
	for _, tc := range []struct {
		ref, query string
		want       []string
	}{
		{checkBuildRef, "", []string{f.otherSuite, f.suite}}, // per_page=1, newest first (believed, C10)
		{f.sha, "check_name=build", []string{f.suite}},
		{f.sha, "check_name=not-reported", nil},
		{f.sha, fmt.Sprintf("app_id=%.0f", f.otherApp), []string{f.otherSuite}},
		{f.sha, fmt.Sprintf("app_id=%.0f&check_name=build", f.otherApp), nil},
		{f.sha, fmt.Sprintf("app_id=%.0f&check_name=build", f.app), []string{f.suite}},
	} {
		got := restCheckSuitesForRef(c, anon, world.RepoAPI+"@"+tc.ref, variant{rest: tc.query})
		wantSuiteSubjects(c.t, tc.ref+"?"+tc.query, got, tc.want...)
	}
	// The reader App lacks checks:read, which a public repository doesn't ask for.
	readerApp := viewerNamed(world.AppBot)
	if got := restCheckSuite(c, readerApp, f.suite, variant{}); got.outcome != answered {
		c.t.Errorf("reader App without checks:read, a public repository's: %s, want answered", got.outcome)
	}
}

func (f checkSuiteWriteFixture) checkRerequests(c *client) {
	c.t.Helper()
	anon := viewerNamed("")
	readSuite := func() result { return restCheckSuite(c, anon, f.suite, variant{}) }
	suitePath, runPath := checkSuitePath(f.suite)+"/rerequest", checkRunPath(f.build)+"/rerequest"
	// The run operation specifies 403; the same refusal for another App's
	// suite is believed, not captured.
	sendSuiteWrite(c, http.MethodPost, suitePath, otherChecksToken, "", http.StatusForbidden)
	sendSuiteWrite(c, http.MethodPost, runPath, otherChecksToken, "", http.StatusForbidden)
	wantSuiteState(c.t, readSuite(), f.sha, "completed", "success", 1)

	// A writer can rerequest the suite; the App can rerequest its own run.
	// Neither operation reruns jobs. It queues the suite and leaves the run alone.
	before := restCheckRun(c, anon, f.build, variant{})
	c.advance(time.Minute)
	sendSuiteWrite(c, http.MethodPost, suitePath, world.Token(world.Alice), "", http.StatusCreated)
	suite := readSuite()
	wantSuiteState(c.t, suite, f.sha, "queued", nil, 1)
	wantSuiteUpdatedAt(c.t, suite, epoch().Add(restVersionAdvance+time.Minute))
	// The twin refuses a second rerequest before any run changes, rather than
	// guessing what GitHub would do to a queued suite (C4).
	sendSuiteWrite(c, http.MethodPost, suitePath, world.Token(world.Alice), "", http.StatusNotImplemented)
	sendSuiteWrite(c, http.MethodPost, runPath, world.CIAppToken, "", http.StatusNotImplemented)
	if d := diffResults(suite, readSuite()); d != "" {
		c.t.Errorf("refused rerequests changed the suite: %s", d)
	}
	if d := diffResults(before, restCheckRun(c, anon, f.build, variant{})); d != "" {
		c.t.Errorf("suite rerequest changed the run: %s", d)
	}
	updated := sendSuiteWrite(c, http.MethodPatch, checkRunPath(f.build), world.CIAppToken, `{"conclusion":"failure"}`, http.StatusOK)
	wantSuiteState(c.t, readSuite(), f.sha, "completed", "failure", 1)
	c.advance(time.Minute)
	sendSuiteWrite(c, http.MethodPost, runPath, world.CIAppToken, "", http.StatusCreated)
	suite = readSuite()
	wantSuiteState(c.t, suite, f.sha, "queued", nil, 1)
	wantSuiteUpdatedAt(c.t, suite, epoch().Add(restVersionAdvance+2*time.Minute))
	want := result{outcome: answered, rows: []fact{restFact(checkRunCols, updated)}}
	if d := diffResults(want, restCheckRun(c, anon, f.build, variant{})); d != "" {
		c.t.Errorf("run rerequest changed the run: %s", d)
	}
}

func (f checkSuiteWriteFixture) checkLatestCount(c *client) {
	c.t.Helper()
	created := sendSuiteWrite(c, http.MethodPost, checkSuiteRepoPath+"/check-runs", world.CIAppToken,
		fmt.Sprintf(`{"head_sha":%q,"name":"build"}`, f.sha), http.StatusCreated)
	retry := fmt.Sprintf("%s#%.0f", world.RepoAPI, num(created["id"]))
	if retry == f.build || suiteSubject(c.t, obj(created["check_suite"])) != f.suite {
		c.t.Fatalf("retry should be another run in the same suite: %v", created)
	}
	anon := viewerNamed("")
	path := checkSuitePath(f.suite) + "/check-runs"
	wantCheckRunIDs(c.t, "all attempts", restCheckRunList(c, anon, world.RepoAPI, path+"?filter=all"), retry, f.build)
	wantCheckRunIDs(c.t, "latest attempts", restCheckRunList(c, anon, world.RepoAPI, path), retry)
	got := restCheckSuite(c, anon, f.suite, variant{})
	if got.outcome != answered || num(got.rows[0]["latest_check_runs_count"]) != 1 {
		c.t.Errorf("two runs of one name should count as one latest run: %s %s", got.outcome, trim(got.detail))
	}
}

func (f checkSuiteWriteFixture) checkPreferences(c *client) {
	c.t.Helper()
	path := checkSuiteRepoPath + "/check-suites/preferences"
	body := fmt.Sprintf(`{"auto_trigger_checks":[{"app_id":%.0f,"setting":false}]}`, f.app)
	sendSuiteWrite(c, http.MethodPatch, path, world.Token(world.Alice), body, http.StatusNotFound)
	changed := sendSuiteWrite(c, http.MethodPatch, path, world.Token(world.Owner), body, http.StatusOK)
	preferences := list(obj(changed["preferences"])["auto_trigger_checks"])
	if !slices.ContainsFunc(preferences, func(p any) bool {
		return obj(p)["app_id"] == f.app && obj(p)["setting"] == false
	}) {
		c.t.Fatalf("admin's new preference not returned: %v", changed)
	}
	pushed := sendSuiteWrite(c, http.MethodPut, checkSuiteRepoPath+"/contents/agreement-suite-preference.txt", world.Token(world.Alice),
		fmt.Sprintf(`{"branch":%q,"message":"Push after disabling CI","content":"Y2kK"}`, checkBuildRef), http.StatusCreated)
	head := str(obj(pushed["commit"])["sha"])
	if head == "" || head == f.sha {
		c.t.Fatalf("contents write did not advance the branch: %v", pushed)
	}
	anon := viewerNamed("")
	got := restCheckSuitesForRef(c, anon, world.RepoAPI+"@"+head, variant{})
	if got.outcome != answered || len(got.rows) != 1 || obj(got.rows[0]["app"])["id"] != f.otherApp || got.rows[0]["status"] != "queued" {
		c.t.Errorf("push after disabling one App: got %s %v, want only the other App's queued suite", got.outcome, got.rows)
	}
}

func sendSuiteWrite(c *client, method, path, token, body string, status int) map[string]any {
	c.t.Helper()
	r := c.send(method, path, token, c.version, body)
	if r.status != status {
		c.t.Fatalf("%s %s: got %d, want %d: %s", method, path, r.status, status, trim(r.raw))
	}
	if got := r.header.Get("X-Github-Api-Version-Selected"); status < 300 && got != c.version {
		c.t.Errorf("%s %s selected API version %q, want %q", method, path, got, c.version)
	}
	return obj(r.body)
}

func suiteSubject(t *testing.T, suite map[string]any) string {
	t.Helper()
	id := num(suite["id"])
	if id <= 0 {
		t.Fatalf("no suite ID in %v", suite)
	}
	return fmt.Sprintf("%s#%.0f", world.RepoAPI, id)
}

func wantSuiteState(t *testing.T, got result, sha, status string, conclusion any, count int) {
	t.Helper()
	if got.outcome != answered || len(got.rows) != 1 {
		t.Fatalf("suite read: %s %s", got.outcome, trim(got.detail))
	}
	row := got.rows[0]
	if value, present := row["conclusion"]; !present || value != conclusion || row["status"] != status ||
		row["head_sha"] != sha || num(row["latest_check_runs_count"]) != float64(count) {
		t.Fatalf("want suite at %s with %s/%v and %d latest runs, got %v", sha, status, conclusion, count, row)
	}
}

func wantSuiteUpdatedAt(t *testing.T, got result, when time.Time) {
	t.Helper()
	if got.rows[0]["updated_at"] != when.Format(time.RFC3339) {
		t.Errorf("suite updated_at = %v, want the rerequest's time %s (believed)", got.rows[0]["updated_at"], when.Format(time.RFC3339))
	}
}

func wantSuiteSubjects(t *testing.T, label string, got result, want ...string) {
	t.Helper()
	subjects := make([]string, 0, len(got.rows))
	for _, row := range got.rows {
		subjects = append(subjects, suiteSubject(t, row))
	}
	if got.outcome != answered || !slices.Equal(subjects, want) {
		t.Errorf("%s: got %s %v, want %v", label, got.outcome, subjects, want)
	}
}
