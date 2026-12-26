package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
)

const monthOfABuild = 30 * 24 * time.Hour

// madeAt is when builtOf's build is made: the clock's start (manual).
func madeAt() time.Time { return newYear().Add(time.Hour + 18*time.Second) }

// builtOf is a twin with a pipeline called P, and one build of it.
func builtOf(t *testing.T, configuration string) (h pipedFixture, at string) {
	t.Helper()
	h = built(t, func(w *story.World, acme *story.Organization) {
		acme.Pipeline("P", "Linux", repo, configuration)
		w.At(madeAt())
		acme.Build("p", "main", "HEAD", "Try")
	})
	return h, pipelines + "/p/builds/1"
}

// does tells the harness's events of jobs of P's first build, each a job's number and what
// it does: 0 accepted, 0 started, 0 1 for an exit status, or 0 ran 1 for all three.
func (h pipedFixture) does(job int, whats ...string) {
	h.t.Helper()
	for _, what := range whats {
		kind, more := "job_"+what, ""
		if status, ok := strings.CutPrefix(what, "exit "); ok {
			kind, more = "job_finished", `,"exit_status":`+status
		}
		h.tellEvent("twin", kind, fmt.Sprintf(`{"organization":"acme","pipeline":"p","build":1,"job":%d%s}`, job, more), http.StatusOK)
	}
}

func (h pipedFixture) build(path string) map[string]any {
	h.t.Helper()
	return h.ask("builds/get-build", path, "reads", http.StatusOK).object(h.t)
}

// seconds is a time of an answer after builtOf made its build.
func (h pipedFixture) seconds(v any) string {
	h.t.Helper()
	if v == nil {
		return "null"
	}
	at, err := time.Parse(time.RFC3339, fmt.Sprint(v))
	if err != nil {
		h.t.Fatal(err)
	}
	return at.Sub(madeAt()).String()
}

// TestConsumerFindsAFlakyTest is analytics of flaky tests: a test that fails is retried by
// its step's rule and passes, and the build says so to who asks for all of its jobs. No page
// has a job that was retried: what each of the two says of the other is put together from
// the words of the tables, the examples of a retry and the GraphQL schema
// (https://buildkite.com/docs/pipelines/configure/retry).
func TestConsumerFindsAFlakyTest(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: test, key: test, label: Tests, retry: {automatic: {exit_status: 1, limit: 2}}}, wait, {command: deploy}]")
	h.does(0, "accepted", "started")
	h.advance(time.Minute)
	h.does(0, "exit 1")
	b := h.build(at)
	// "failing_at: a hard, non-retryable job failure", which this isn't.
	if got := states(t, b); got != "running scheduled waiting waiting" || b["failing_at"] != nil {
		t.Fatalf("it is %s, failing at %v", got, b["failing_at"])
	}
	h.advance(time.Minute)
	h.does(3, "accepted", "started", "exit 1") // the retry, and it fails too
	h.advance(time.Minute)
	h.does(4, "accepted", "started", "exit 0")
	h.does(2, "accepted", "started", "exit 0")

	b = h.build(at)
	if got := states(t, b); got != "passed passed passed passed" || b["failing_at"] != nil || h.seconds(b["started_at"]) != "0s" {
		t.Errorf("it is %s, failing at %v, started at %v", got, b["failing_at"], b["started_at"])
	}
	if counts := mustJSON(t, b["job_state_counts"]); !sameJSON(t, counts, `{"total":3,"states":{"passed":3}}`) {
		t.Errorf("its counts: %s", counts) // "retried job executions are excluded"
	}
	whole := h.build(at + "?include_retried_jobs=true")
	if counts := mustJSON(t, whole["job_state_counts"]); states(t, whole) != "passed failed failed passed passed passed" || !sameJSON(t, counts, `{"total":5,"states":{"passed":3,"failed":2}}`) {
		t.Errorf("with those retried: %s, %s", states(t, whole), counts)
	}
	tries := jobsOf(t, whole)[:3]
	source := func(i int) map[string]any {
		return map[string]any{"job_id": tries[i]["id"], "retry_type": "automatic"}
	}
	wantFields(t, tries[0], map[string]any{"exit_status": 1.0, "retried": true, "retried_in_job_id": tries[1]["id"], "retry_type": "automatic", "retried_by": nil, "retries_count": nil, "retry_source": nil})
	wantFields(t, tries[1], map[string]any{"exit_status": 1.0, "retried": true, "retried_in_job_id": tries[2]["id"], "retry_type": "automatic", "retried_by": nil, "retries_count": 1.0, "retry_source": source(0)})
	wantFields(t, tries[2], map[string]any{"exit_status": 0.0, "retried": false, "retried_in_job_id": nil, "retry_type": nil, "retried_by": nil, "retries_count": 2.0, "retry_source": source(1)})
	for i, want := range []struct{ created, finished string }{{"0s", "1m0s"}, {"1m0s", "2m0s"}, {"2m0s", "3m0s"}} {
		j := tries[i]
		// "A retry retains the original job's scheduling timestamp".
		if h.seconds(j["created_at"]) != want.created || h.seconds(j["scheduled_at"]) != "0s" || h.seconds(j["finished_at"]) != want.finished || fmt.Sprint(j["step"]) != fmt.Sprint(tries[0]["step"]) || j["name"] != "Tests" {
			t.Errorf("try %d: %v", i, j)
		}
	}
	flaky := h.ask("jobs/list-jobs", at+"/jobs?step_key=test", "reads", http.StatusOK).object(t)
	latest := h.ask("jobs/list-jobs", at+"/jobs?step_key=test&include_retried_jobs=false", "reads", http.StatusOK).object(t)
	if n, m := len(flaky["items"].([]any)), len(latest["items"].([]any)); n != 3 || m != 1 { //nolint:forcetypeassert // or it fails
		t.Errorf("the step's jobs are %d, and the latest %d", n, m)
	}
	for i, want := range []string{"0", "1", "2"} {
		env, _ := h.ask("jobs/get-job-env", orgJobs+fmt.Sprint(tries[i]["id"])+"/env", "reads", http.StatusOK).object(t)["env"].(map[string]any)
		if env["BUILDKITE_RETRY_COUNT"] != want || env["BUILDKITE_TIMEOUT"] != "false" {
			t.Errorf("try %d: %v, %v", i, env["BUILDKITE_RETRY_COUNT"], env["BUILDKITE_TIMEOUT"])
		}
	}
	for _, b := range h.ask("builds/list-builds", "/v2/builds?include_retried_jobs=true", "reads", http.StatusOK).list(t) {
		if len(jobsOf(t, b)) != 5 {
			t.Errorf("in the list: %s", states(t, b))
		}
	}
}

// TestConsumerRetriesAFailure is a backend that retries one job of a build that failed, and
// then what else did (https://buildkite.com/docs/apis/rest-api/jobs#retry-a-job).
func TestConsumerRetriesAFailure(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h, at := builtOf(t, `steps:
  - {command: a, key: a}
  - {command: b, soft_fail: true}
  - {command: c, retry: {manual: {allowed: false}}}
  - wait
  - {command: d}
`)
	h.does(0, "accepted", "started")
	h.does(1, "accepted", "started")
	h.does(2, "accepted", "started")
	h.advance(time.Minute)
	h.does(0, "exit 1")
	h.does(1, "exit 1")
	h.does(2, "exit 0")
	b := h.build(at)
	first := fmt.Sprint(jobsOf(t, b)[0]["id"])
	if got := states(t, b); got != "failed failed failed passed waiting_failed waiting_failed" || h.seconds(b["finished_at"]) != "1m0s" || h.seconds(b["failing_at"]) != "1m0s" {
		t.Fatalf("it is %s, finished at %v", got, b["finished_at"])
	}
	h.advance(time.Minute)
	made := h.ask("jobs/retry-job", orgJobs+first+"/retry", all, http.StatusOK).object(t)
	wantFields(t, made, map[string]any{"state": "scheduled", "retries_count": 1.0, "retry_source": map[string]any{"job_id": first, "retry_type": "manual"}, "retried": false, "agent": nil, "started_at": nil, "command": "a", "step_key": "a"})
	// "Retry failed jobs" leads from failed to running, and "a build's started_at timestamp can
	// be more recent than some of its jobs'".
	b = h.build(at)
	if got := states(t, b); got != "running scheduled failed passed waiting waiting" || h.seconds(b["started_at"]) != "2m0s" || b["finished_at"] != nil || h.seconds(b["failing_at"]) != "1m0s" {
		t.Errorf("retried: %s, %v, %v, %v", got, b["started_at"], b["finished_at"], b["failing_at"])
	}
	was := h.ask("jobs/get-job", orgJobs+first, "reads", http.StatusOK).object(t)
	by, _ := was["retried_by"].(map[string]any)
	wantFields(t, was, map[string]any{"state": "failed", "retried": true, "retried_in_job_id": made["id"], "retry_type": "manual"})
	if by["email"] != alice {
		t.Errorf("retried by %v", by)
	}
	h.want(h.ask("jobs/retry-job-in-build", at+"/jobs/"+first+"/retry", all, http.StatusBadRequest), `{"message":"This job has already been retried"}`)
	h.want(h.ask("jobs/retry-job", orgJobs+fmt.Sprint(made["id"])+"/retry", all, http.StatusBadRequest), `{"message":"Only failed, timed out or canceled jobs can be retried"}`)

	h.does(5, "accepted", "started", "exit 2")
	const several = pipelines + "/p/builds/1/retry_failed_jobs"
	retried := func(kinds string, count float64, want string) map[string]any {
		t.Helper()
		b := h.tell("builds/retry-failed-jobs-for-build", several, all, `{"states":"`+kinds+`"}`, http.StatusAccepted).object(t)
		if got := states(t, b); b["retried_jobs_count"] != count || got != want {
			t.Errorf("%q: %v retried, %s", kinds, b["retried_jobs_count"], got)
		}
		return b
	}
	retried("canceled, expired,timed_out", 0, "failed failed failed passed waiting_failed waiting_failed")
	retried("soft_failed", 1, "failing failed scheduled passed waiting_failed waiting_failed") // which a still fails
	h.does(6, "accepted", "started", "exit 1")
	last := h.twin.Status().Seq
	b = retried("", 2, "running scheduled scheduled passed waiting waiting") // both, and "its value is empty"
	// One event, so nobody hears of a build that has one job retried and not the other.
	if made := h.twin.EventsAfter(last); len(made) != 1 || made[0].Type() != builddomain.TypeJobsRetried {
		t.Errorf("it took %d events", len(made))
	}
	if _, there := h.build(at)["retried_jobs_count"]; there {
		t.Errorf("a build says how many of it were retried: %v", b)
	}
	h.want(h.tell("builds/retry-failed-jobs-for-build", several, all, `{"states":"failed,invalid"}`, http.StatusBadRequest),
		`{"message":"Invalid states: invalid. Valid states are canceled, expired, failed, soft_failed, timed_out."}`) // the page's words
	for _, states := range []string{"failed,", ",", "failed,,expired"} {
		h.want(h.tell("builds/retry-failed-jobs-for-build", several, all, `{"states":"`+states+`"}`, http.StatusBadRequest),
			`{"message":"Invalid states: one of them is empty. Valid states are canceled, expired, failed, soft_failed, timed_out."}`)
	}
	h.does(7, "accepted", "started", "exit 0")
	h.does(8, "accepted", "started", "exit 0")
	h.does(4, "accepted", "started", "exit 0")
	if got := states(t, h.build(at)); got != "passed passed passed passed passed passed" {
		t.Errorf("in the end: %s", got)
	}
	h.ask("builds/retry-failed-jobs-for-build", several, all, http.StatusAccepted) // with no body at all, nothing to retry
}

// TestCancelAJob: "A job that hasn't started running moves straight to canceled. A running
// job moves to canceling while its agent stops the job", and either fails its build
// (https://buildkite.com/docs/apis/rest-api/jobs#cancel-a-job).
func TestCancelAJob(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: a}, {command: b, soft_fail: true}, {wait: ~, continue_on_failure: true}, {command: c}]")
	h.does(0, "accepted", "started")
	list := jobsOf(t, h.build(at))
	cancel := func(i, status int) answer {
		t.Helper()
		return h.ask("jobs/cancel-job", orgJobs+fmt.Sprint(list[i]["id"])+"/cancel", all, status)
	}
	wantFields(t, cancel(1, http.StatusOK).object(t), map[string]any{"state": "canceled", "exit_status": nil, "soft_failed": true, "started_at": nil, "finished_at": "2026-01-01T01:00:18.000Z"})
	wantFields(t, h.ask("jobs/cancel-job-in-build", at+"/jobs/"+fmt.Sprint(list[0]["id"])+"/cancel", all, http.StatusOK).object(t), map[string]any{"state": "canceling", "exit_status": nil, "finished_at": nil})
	h.want(cancel(0, http.StatusUnprocessableEntity), `{"message":"This job is already being canceled"}`)
	h.want(cancel(1, http.StatusUnprocessableEntity), `{"message":"You can only cancel jobs that have started"}`)
	h.want(cancel(2, http.StatusUnprocessableEntity), "{\"message\":\"Only `command` jobs can be canceled\"}")
	h.want(cancel(3, http.StatusUnprocessableEntity), `{"message":"You can only cancel jobs that have started"}`)
	if got := states(t, h.build(at)); got != "running canceling canceled waiting waiting" {
		t.Errorf("being cancelled: %s", got)
	}
	h.tellEvent("twin", "job_finished", `{"organization":"acme","pipeline":"p","build":1,"job":0,"exit_status":143,"signal":"SIGTERM","signal_reason":"cancel"}`, http.StatusOK)
	// "If you cancel a job, any subsequent wait steps with continue_on_failure: true do not
	// execute."
	b := h.build(at)
	if got := states(t, b); got != "failed canceled canceled waiting_failed waiting_failed" || b["cancel_reason"] != nil {
		t.Errorf("cancelled: %s, %v", got, b["cancel_reason"])
	}
	// Of the two, only the first has no leave to fail.
	if got := h.tell("builds/retry-failed-jobs-for-build", at+"/retry_failed_jobs", all, `{"states":"canceled"}`, http.StatusAccepted).object(t); states(t, got) != "running scheduled scheduled waiting waiting" {
		t.Errorf("retried: %s", states(t, got))
	}
	h.ask("builds/cancel-build", at+"/cancel", all, http.StatusOK)
	h.want(h.ask("jobs/retry-job", orgJobs+fmt.Sprint(jobsOf(t, h.build(at))[0]["id"])+"/retry", all, http.StatusUnprocessableEntity), `{"message":"Jobs from canceled builds cannot be retried"}`)
	h.want(h.ask("builds/retry-failed-jobs-for-build", at+"/retry_failed_jobs", all, http.StatusUnprocessableEntity), `{"message":"Jobs from canceled builds cannot be retried"}`)
}

// TestConsumerUnblocksARelease is a backend that opens a block with its fields, which are the
// build's meta-data from then on (https://buildkite.com/docs/apis/rest-api/jobs#unblock-a-job).
func TestConsumerUnblocksARelease(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h, at := builtOf(t, `steps:
  - {command: before}
  - block: Release
    key: release
    fields:
      - {text: Name, key: release-name}
      - {text: Notes, key: notes, required: false, default: none}
      - {select: Regions, key: regions, multiple: true, required: false, options: [{label: North America, value: na}, {label: Europe, value: eur}]}
      - {text: Hint, key: hint, required: false}
  - {block: Sure?, blocked_state: failed}
  - {command: publish}
`)
	gate := jobsOf(t, h.build(at))[1]
	unblock := orgJobs + fmt.Sprint(gate["id"]) + "/unblock"
	h.want(h.ask("jobs/unblock-job", unblock, all, http.StatusUnprocessableEntity), `{"message":"This job can't be unblocked yet"}`)
	h.does(0, "accepted", "started", "exit 0")
	b := h.build(at)
	if got := states(t, b); got != "passed+blocked passed blocked blocked blocked" || h.seconds(b["finished_at"]) != "0s" {
		t.Fatalf("it is %s, %v", got, b["finished_at"])
	}
	h.want(h.ask("jobs/unblock-job", unblock, all, http.StatusUnprocessableEntity), `{"message":"Validation failed: Fields release-name can't be blank"}`)
	h.want(h.tell("jobs/unblock-job", unblock, all, `{"fields":{"release-name":"x","regions":["na","moon"]}}`, http.StatusUnprocessableEntity), `{"message":"Validation failed: Fields regions is not included in the list"}`)
	h.want(h.tell("jobs/unblock-job", unblock, all, `{"unblocker":"nobody"}`, http.StatusUnprocessableEntity), `{"message":"Unblocker is not a valid user id for this organization"}`)
	if got := h.tell("jobs/unblock-job", unblock, all, `{"fields":{"release-name":"x","name":"y"}}`, http.StatusNotImplemented); !strings.Contains(got.raw, "`fields.name`") {
		t.Error(got.raw)
	}
	h.advance(time.Minute)
	user := fmt.Sprint(h.ask("user/get-current-user", "/v2/user", "bob-token", http.StatusOK).object(t)["id"])
	opened := h.tell("jobs/unblock-job", unblock, all, `{"unblocker":"`+user+`","fields":{"release-name":"Flying\r\nDolphin","regions":["na","eur"]}}`, http.StatusOK).object(t)
	by, _ := opened["unblocked_by"].(map[string]any)
	wantFields(t, opened, map[string]any{"type": "manual", "label": "Release", "state": "unblocked", "web_url": nil, "unblockable": false, "unblocked_at": "2026-01-01T01:01:18.000Z"})
	if by["email"] != bob {
		t.Errorf("unblocked by %v", by)
	}
	h.want(h.ask("jobs/unblock-job", unblock, all, http.StatusUnprocessableEntity), `{"message":"This job has already been unblocked"}`)

	// The second of two blocks in a row: blocked still, and finished again.
	b = h.build(at)
	if got := states(t, b); got != "failed+blocked passed unblocked blocked blocked" || h.seconds(b["finished_at"]) != "1m0s" {
		t.Errorf("at the second block: %s, %v", got, b["finished_at"])
	}
	if got := mustJSON(t, b["meta_data"]); !sameJSON(t, got, `{"release-name":"Flying\nDolphin","notes":"none","regions":"na\neur","hint":""}`) {
		t.Errorf("its meta-data: %s", got)
	}
	if got := h.ask("builds/list-builds", "/v2/builds?meta_data[notes]=none", "reads", http.StatusOK).list(t); len(got) != 1 {
		t.Errorf("%d builds with it", len(got))
	}
	list := jobsOf(t, b)
	h.want(h.ask("jobs/unblock-job", orgJobs+fmt.Sprint(list[0]["id"])+"/unblock", all, http.StatusBadRequest), `{"message":"This job type cannot be unblocked"}`)
	env := func(i int) map[string]any {
		t.Helper()
		got, _ := h.ask("jobs/get-job-env", orgJobs+fmt.Sprint(list[i]["id"])+"/env", "reads", http.StatusOK).object(t)["env"].(map[string]any)
		return got
	}
	if _, there := env(0)["BUILDKITE_UNBLOCKER"]; there {
		t.Error("a job that ran before knows who unblocked its build")
	}
	wantFields(t, env(3), map[string]any{"BUILDKITE_UNBLOCKER": "Bob", "BUILDKITE_UNBLOCKER_EMAIL": bob, "BUILDKITE_UNBLOCKER_ID": user})
	h.ask("jobs/unblock-job-in-build", at+"/jobs/"+fmt.Sprint(list[2]["id"])+"/unblock", all, http.StatusOK)
	if got := states(t, h.build(at)); got != "running passed unblocked unblocked scheduled" {
		t.Errorf("opened: %s", got)
	}
	wantFields(t, env(3), map[string]any{"BUILDKITE_UNBLOCKER": "Alice"})
}

// TestRebuild: "copies the commit, branch, message, environment variables … from the original
// build", its "initial metadata" and its "configuration"
// (https://buildkite.com/docs/apis/rest-api/builds#rebuild-a-build).
func TestRebuild(t *testing.T) {
	t.Parallel()
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Pipeline("P", "Linux", repo, "steps: [{block: b, fields: [{text: t, key: v}]}, {command: old}]")
		w.Do(alice, builddomain.BuildCreated{Organization: "acme", Pipeline: "p", Commit: "abc", Branch: "dev", Message: new("[skip ci] Try"), Source: builddomain.SourceUI, IgnoreFilters: true,
			Env: map[string]string{"A": "1"}, MetaData: map[string]string{"v": "first"}})
		acme.TheBuild("p", 1).Unblock(0, "v", "second")
		w.Do(alice, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "p", Configuration: new("steps: [{command: new}]"),
			BranchConfiguration: pipedomain.Nullable[string]{Given: true, Value: new("main")}})
	})
	const at = pipelines + "/p/builds/1"
	h.advance(2 * monthOfABuild) // "You can rebuild a root build after it reaches its maximum lifetime"
	from := h.build(at)
	b := h.ask("builds/rebuild-build", at+"/rebuild", all, http.StatusOK).object(t)
	wantFields(t, b, map[string]any{
		"number": 2.0, "commit": "abc", "branch": "dev", "message": "[skip ci] Try", "source": "api", "env": map[string]any{"A": "1"}, "meta_data": map[string]any{"v": "first"},
		"rebuilt_from": map[string]any{"id": from["id"], "number": 1.0, "url": h.url + at},
	})
	if got := states(t, b); got != "passed+blocked blocked blocked" || jobsOf(t, b)[1]["command"] != "old" || b["max_lifetime_at"] == from["max_lifetime_at"] {
		t.Errorf("it is %s, of %v, until %v", got, jobsOf(t, b)[1]["command"], b["max_lifetime_at"])
	}
	env, _ := h.ask("jobs/get-job-env", orgJobs+fmt.Sprint(jobsOf(t, b)[1]["id"])+"/env", "reads", http.StatusOK).object(t)["env"].(map[string]any)
	wantFields(t, env, map[string]any{"BUILDKITE_REBUILT_FROM_BUILD_ID": from["id"], "BUILDKITE_REBUILT_FROM_BUILD_NUMBER": "1"})
	h.tell("pipelines/update-pipeline", pipelines+"/p", all, `{"allow_rebuilds":false}`, http.StatusOK)
	h.want(h.ask("builds/rebuild-build", at+"/rebuild", all, http.StatusUnprocessableEntity), `{"message":"Validation failed: Pipeline doesn't allow its builds to be rebuilt"}`)
}

// TestTime: a timeout, a job nobody takes and a build's lifetime, as REST shows each
// (https://buildkite.com/docs/pipelines/configure/build-timeouts).
func TestTime(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: a, timeout_in_minutes: 10}, {command: b}, wait, {command: c}]")
	h.does(0, "accepted", "started")
	env, _ := h.ask("jobs/get-job-env", orgJobs+fmt.Sprint(jobsOf(t, h.build(at))[0]["id"])+"/env", "reads", http.StatusOK).object(t)["env"].(map[string]any)
	if env["BUILDKITE_TIMEOUT"] != "10" {
		t.Errorf("its timeout is %v", env["BUILDKITE_TIMEOUT"])
	}
	h.advance(10*time.Minute - time.Second)
	if got := states(t, h.build(at)); got != "running running scheduled waiting waiting" {
		t.Errorf("before: %s", got)
	}
	h.advance(time.Second)
	if got := states(t, h.build(at)); got != "running timing_out scheduled waiting waiting" {
		t.Errorf("then: %s", got)
	}
	h.advance(10 * time.Second)
	b := h.build(at)
	if got := states(t, b); got != "failing timed_out scheduled waiting_failed waiting_failed" {
		t.Errorf("and then: %s", got)
	}
	wantFields(t, jobsOf(t, b)[0], map[string]any{"exit_status": -1.0, "signal": "SIGTERM", "signal_reason": "cancel", "finished_at": "2026-01-01T01:10:28.000Z", "expired_at": nil})

	h.advance(monthOfABuild - 10*time.Minute - 11*time.Second)
	if got := states(t, h.build(at)); got != "failing timed_out scheduled waiting_failed waiting_failed" {
		t.Errorf("a second before 30 days: %s", got)
	}
	h.advance(time.Second)
	b = h.build(at)
	// "This will cause the corresponding build to fail", so its lifetime finds it over.
	if got := states(t, b); got != "failed timed_out expired waiting_failed waiting_failed" || b["cancel_reason"] != nil {
		t.Errorf("after 30 days: %s, %v", got, b["cancel_reason"])
	}
	wantFields(t, jobsOf(t, b)[1], map[string]any{"exit_status": nil, "expired_at": "2026-01-31T01:00:18.000Z", "finished_at": "2026-01-31T01:00:18.000Z", "started_at": nil})
	h.want(h.ask("jobs/retry-job", orgJobs+fmt.Sprint(jobsOf(t, b)[0]["id"])+"/retry", all, http.StatusBadRequest), `{"message":"This job can't be retried because the build has reached its maximum lifetime"}`)
	h.want(h.ask("builds/retry-failed-jobs-for-build", at+"/retry_failed_jobs", all, http.StatusUnprocessableEntity), `{"message":"This job can't be retried because the build has reached its maximum lifetime"}`)
}

// TestLifetimes is the page's table of what becomes of an overdue build
// (https://buildkite.com/docs/pipelines/configure/maximum-build-lifetime#what-happens-to-overdue-builds).
func TestLifetimes(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		steps  string
		events []string
		want   string
		reason any
	}{
		"running":             {"[{command: a}, {command: b, depends_on: []}]", []string{"accepted", "started"}, "canceling canceling expired", "maximum_lifetime_reached"},
		"blocked":             {"[{command: a}, {block: b}]", []string{"accepted", "started", "exit 0"}, "passed passed blocked", nil},
		"blocked, as passed":  {"[{command: a}, {block: b, blocked_state: passed}]", []string{"accepted", "started", "exit 0"}, "passed passed blocked", nil},
		"blocked, as failed":  {"[{command: a}, {block: b, blocked_state: failed}]", []string{"accepted", "started", "exit 0"}, "failed passed blocked", nil},
		"blocked, as running": {"[{command: a}, {block: b, blocked_state: running}]", []string{"accepted", "started", "exit 0"}, "canceled passed canceled", "maximum_lifetime_reached"},
		"over":                {"[{command: a}]", []string{"accepted", "started", "exit 0"}, "passed passed", nil},
		"taken, and no more":  {"[{command: a}]", []string{"accepted"}, "canceled canceled", "maximum_lifetime_reached"},
	} {
		h, at := builtOf(t, "steps: "+c.steps)
		h.does(0, c.events...)
		h.advance(monthOfABuild - time.Second)
		if b := h.build(at); b["cancel_reason"] != nil || strings.HasPrefix(name, "blocked") && b["blocked"] != true {
			t.Errorf("%s, a second before: %s", name, states(t, b))
		}
		h.advance(time.Second)
		b := h.build(at)
		if got := states(t, b); got != c.want || b["cancel_reason"] != c.reason || b["blocked"] != false {
			t.Errorf("%s: %s, %v", name, got, b["cancel_reason"])
		}
		if strings.HasPrefix(name, "blocked") {
			last := jobsOf(t, b)[1]
			if last["unblockable"] != false {
				t.Errorf("%s: its block can be opened", name)
			}
			h.want(h.ask("jobs/unblock-job", orgJobs+fmt.Sprint(last["id"])+"/unblock", all, http.StatusBadRequest), `{"message":"This job can't be unblocked because the build has reached its maximum lifetime"}`)
		}
	}
}

// TestHistoryStays: "The history of retried jobs is preserved and immutable". Nor does a
// retry of a job that passed take back the wait that let others by, or what they did.
func TestHistoryStays(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: a, retry: {manual: {permit_on_passed: true}}}, wait, {command: b}, wait, {command: c}]")
	h.advance(time.Minute)
	h.does(0, "accepted", "started", "exit 0")
	h.advance(time.Minute)
	h.does(2, "accepted", "started", "exit 0")
	before := jobsOf(t, h.build(at))
	h.advance(time.Minute)
	h.ask("jobs/retry-job", orgJobs+fmt.Sprint(before[0]["id"])+"/retry", all, http.StatusOK)
	after := jobsOf(t, h.build(at+"?include_retried_jobs=true"))
	was, waited := after[0], h.build(at)
	if got := states(t, waited); got != "running scheduled passed passed passed scheduled" {
		t.Errorf("after the retry: %s", got) // c's turn had come
	}
	for _, name := range []string{"state", "exit_status", "created_at", "started_at", "finished_at", "retries_count"} {
		if was[name] != before[0][name] {
			t.Errorf("the job that was retried has another %s: %v, and had %v", name, was[name], before[0][name])
		}
	}
	for i := range 4 {
		if one, now := mustJSON(t, before[1+i]), mustJSON(t, after[2+i]); one != now {
			t.Errorf("job %d is\n%s\nand was\n%s", 1+i, now, one)
		}
	}
	wait := h.twinJob(at, 1)
	h.does(5, "accepted", "started", "exit 1")
	if got := states(t, h.build(at)); got != "failing failed passed passed passed scheduled" || !wait.Equal(h.twinJob(at, 1)) {
		t.Errorf("when it fails: %s", got)
	}
}

// twinJob is when a job of P's first build ended, which REST doesn't show of a wait.
func (h pipedFixture) twinJob(at string, i int) time.Time {
	h.t.Helper()
	uuid := fmt.Sprint(jobsOf(h.t, h.build(at))[i]["id"])
	var out time.Time
	if err := h.twin.Exclusive(func() error {
		for id := int64(1); ; id++ {
			j, err := h.twin.Builds().JobByID(h.t.Context(), id)
			if err != nil {
				return err //nolint:wrapcheck // the test says it
			}
			if j.UUID == uuid {
				out = *j.FinishedAt
				return nil
			}
		}
	}); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// TestAReplacedRetry: an upload that replaces what is pending takes a retry away and its step
// with it. Its key is free, the attempt before it stays as it was, and the build no longer
// fails by it (believed; docs/buildkite.md, K49).
func TestAReplacedRetry(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: up}, {command: flaky, key: flaky}, wait, {command: last}]")
	h.does(0, "accepted", "started")
	h.does(1, "accepted", "started", "exit 1")
	failed := fmt.Sprint(jobsOf(t, h.build(at))[1]["id"])
	retry := h.ask("jobs/retry-job", orgJobs+failed+"/retry", all, http.StatusOK).object(t)
	h.tellEvent("twin", "steps_uploaded", `{"organization":"acme","pipeline":"p","build":1,"job":0,"definition":"[{command: new, key: flaky}]","replace":true}`, http.StatusOK)
	b := h.build(at)
	if got := states(t, b); got != "running running waiting" {
		t.Errorf("replaced: %s", got)
	}
	h.want(h.ask("jobs/get-job", orgJobs+fmt.Sprint(retry["id"]), all, http.StatusNotFound), `{"message":"No job found"}`)
	wantFields(t, h.ask("jobs/get-job", orgJobs+failed, all, http.StatusOK).object(t), map[string]any{"state": "failed", "retried": true, "retried_in_job_id": retry["id"]})
	if got := states(t, h.build(at+"?include_retried_jobs=true")); got != "running running waiting failed" {
		t.Errorf("with those retried: %s", got)
	}
	h.does(0, "exit 0")
	h.does(5, "accepted", "started", "exit 0")
	if got := states(t, h.build(at)); got != "passed passed passed" {
		t.Errorf("in the end: %s", got)
	}
}

// TestForcedStopOverREST: "If the agent is currently processing a job, the job and the build
// will be canceled. Default: true".
func TestForcedStopOverREST(t *testing.T) {
	t.Parallel()
	h := withAgents(t)
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	of := func(more string) string {
		return `{"organization":"acme","pipeline":"ci","build":2,"job":0` + more + `}`
	}
	h.tellEvent("agent:acme/ci-1", "job_accepted", of(""), http.StatusOK)
	h.tellEvent("agent:acme/ci-1", "job_started", of(""), http.StatusOK)
	list := h.ask("agents/list-agents", agents+"?name=ci-1", all, http.StatusOK).list(t)
	h.ask("agents/stop-agent", agents+"/"+fmt.Sprint(list[0]["id"])+"/stop", all, http.StatusNoContent)
	b := h.build(builds + "/2")
	if got := states(t, b); !strings.HasPrefix(got, "canceling canceling canceled") || b["cancel_reason"] != nil {
		t.Errorf("stopped: %s, %v", got, b["cancel_reason"])
	}
	h.tellEvent("agent:acme/ci-1", "job_finished", of(`,"exit_status":255,"signal_reason":"agent_stop"`), http.StatusOK)
	h.tellEvent("agent:acme/ci-1", "agent_disconnected", `{"organization":"acme","agent":"ci-1"}`, http.StatusOK)
	if got := h.build(builds + "/2"); got["state"] != "canceled" || got["finished_at"] == nil {
		t.Errorf("in the end: %v", got["state"])
	}
	if !slices.Contains(strings.Fields(states(t, h.build(builds+"/1"))), "passed") {
		t.Error("another build of the agent's")
	}
}
