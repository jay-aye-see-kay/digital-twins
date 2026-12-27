package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const (
	ci     = pipelines + "/ci"
	builds = ci + "/builds"

	// ciSteps are two tests, one of which may fail, then a deploy behind a block.
	ciSteps = `
agents: {queue: small}
steps:
  - {label: ":rspec: Tests", command: [bundle, rspec], key: rspec, artifact_paths: [log/*, tmp/*], priority: 2}
  - {command: lint, soft_fail: true, agents: {queue: big}}
  - {command: slow, skip: Too slow}
  - wait
  - {block: Deploy?, key: gate, blocked_state: running}
  - {command: deploy}
`
)

// built is a twin with a pipeline of ciSteps, called CI, and a token that reads builds.
func built(t *testing.T, tell func(w *story.World, acme *story.Organization)) pipedFixture {
	t.Helper()
	w := base().
		Do(alice, orgdomain.APITokenIssued{Token: all, User: alice, Organization: "acme", Description: "All", Scopes: orgdomain.Scopes()}).
		Do(alice, orgdomain.APITokenIssued{Token: "reads", User: alice, Organization: "acme", Description: "Reads", Scopes: []string{"read_builds", "read_agents", "read_artifacts", "read_build_logs", "read_job_env"}}).
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(10000), RESTUser: new(10000)})
	acme := w.TheOrganization("acme", alice)
	acme.Cluster("Linux", "small", "big").Pipeline("CI", "Linux", repo, ciSteps).Pipeline("First", "Linux", repo, "steps: [{command: make}]")
	if tell != nil {
		tell(w, acme)
	}
	return pipedFixture{fixture: serve(t, w, manual(t))}
}

// report tells the harness's events of a job, over /_twin/events.
func (h pipedFixture) report(build, job int, what string) {
	h.t.Helper()
	exit := ""
	kind := map[string]string{"accepted": "job_accepted", "started": "job_started"}[what]
	if kind == "" {
		kind, exit = "job_finished", `,"exit_status":`+what
	}
	got := h.send(http.MethodPost, "/_twin/events", "", fmt.Sprintf(`{"actor":"twin","type":%q,"payload":{"organization":"acme","pipeline":"ci","build":%d,"job":%d%s}}`, kind, build, job, exit))
	if got.status != http.StatusOK {
		h.t.Fatalf("%s of job %d: %d %s", what, job, got.status, got.raw)
	}
}

func (h pipedFixture) run(build, job, exit int) {
	h.t.Helper()
	for _, what := range []string{"accepted", "started", strconv.Itoa(exit)} {
		h.report(build, job, what)
	}
}

func jobsOf(t *testing.T, build map[string]any) []map[string]any {
	t.Helper()
	list, _ := build["jobs"].([]any)
	out := make([]map[string]any, len(list))
	for i, j := range list {
		out[i], _ = j.(map[string]any)
	}
	return out
}

func states(t *testing.T, build map[string]any) string {
	t.Helper()
	out := fmt.Sprint(build["state"])
	if build["blocked"] == true {
		out += "+blocked"
	}
	list := jobsOf(t, build)
	words := make([]string, len(list))
	for i, j := range list {
		words[i] = fmt.Sprint(j["state"])
	}
	return out + " " + strings.Join(words, " ")
}

// TestConsumerRunsABuild is a backend that asks for a build, polls it while agents (the
// harness) report, reads its jobs and what failed, and cancels what is left.
func TestConsumerRunsABuild(t *testing.T) {
	t.Parallel()
	h := built(t, nil)
	made := h.tell("builds/create-build", builds, all, `{"commit":"abcd0b72a1e580e90712cdd9eb26d3fb41cd09c8","branch":"main","message":"Testing all the things :rocket:",
		"author":{"name":"Bob","email":"BOB@acme.test"},"env":{"MY_ENV_VAR":"some_value","N":1.50},"meta_data":{"some build data":"value","other build data":true}}`, http.StatusCreated)
	b := made.object(t)
	at := strings.TrimPrefix(fmt.Sprint(b["url"]), h.url)
	if at != builds+"/1" || states(t, b) != "scheduled scheduled scheduled broken waiting waiting blocked" {
		t.Fatalf("made at %s: %s", at, states(t, b))
	}
	wantFields(t, b, map[string]any{
		"number": 1.0, "graphql_id": graphQL("Build", fmt.Sprint(b["id"])), "web_url": "https://buildkite.com/acme/ci/builds/1", "source": "api", "cancel_reason": nil, "blocked": false,
		"message": "Testing all the things :rocket:", "commit": "abcd0b72a1e580e90712cdd9eb26d3fb41cd09c8", "branch": "main", "env": map[string]any{"MY_ENV_VAR": "some_value", "N": "1.50"},
		"meta_data": map[string]any{"some build data": "value", "other build data": "true"}, "pull_request": map[string]any{}, "merge_queue": nil,
		"created_at": "2026-01-01T01:00:18.000Z", "scheduled_at": "2026-01-01T01:00:18.000Z", "max_lifetime_at": "2026-01-31T01:00:18.000Z",
		"started_at": nil, "failing_at": nil, "finished_at": nil,
	})
	if creator, _ := b["creator"].(map[string]any); creator["email"] != bob {
		t.Errorf("made by %v", creator)
	}
	poll := func(want string) map[string]any {
		t.Helper()
		got := h.ask("builds/get-build", at, "reads", http.StatusOK).object(t)
		if s := states(t, got); s != want {
			t.Fatalf("it is %s, want %s", s, want)
		}
		return got
	}
	poll("scheduled scheduled scheduled broken waiting waiting blocked")
	if p := h.ask("pipelines/get-pipeline", ci, all, http.StatusOK).object(t); p["scheduled_builds_count"] != 1.0 || p["scheduled_jobs_count"] != 2.0 || p["waiting_jobs_count"] != 2.0 {
		t.Errorf("the pipeline counts %v, %v, %v", p["scheduled_builds_count"], p["scheduled_jobs_count"], p["waiting_jobs_count"])
	}
	advance := func() {
		t.Helper()
		if _, _, err := h.twin.AdvanceClock(time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	h.report(1, 0, "accepted")
	advance()
	h.report(1, 0, "started")
	running := poll("running running scheduled broken waiting waiting blocked")
	wantFields(t, running, map[string]any{"started_at": "2026-01-01T01:01:18.000Z"})
	if p := h.ask("pipelines/list-pipelines", pipelines+"?name=ci", all, http.StatusOK).list(t)[0]; p["running_builds_count"] != 1.0 || p["running_jobs_count"] != 1.0 || p["scheduled_jobs_count"] != 1.0 {
		t.Errorf("the pipeline counts %v, %v, %v", p["running_builds_count"], p["running_jobs_count"], p["scheduled_jobs_count"])
	}
	h.run(1, 1, 3) // a lint that may fail
	advance()
	h.report(1, 0, "0")
	// "the build state retains its last value … and the blocked field value will be
	// true". Here the step says that it is running.
	blocked := poll("running+blocked passed failed broken passed blocked blocked")
	wantFields(t, blocked, map[string]any{"finished_at": "2026-01-01T01:02:18.000Z", "failing_at": nil, "job_state_counts": map[string]any{
		"total": 6.0, "states": map[string]any{"passed": 2.0, "failed": 1.0, "broken": 1.0, "blocked": 2.0},
	}})
	h.shows(blocked)

	canceled := h.ask("builds/cancel-build", at+"/cancel", all, http.StatusOK).object(t)
	if s := states(t, canceled); s != "canceled passed failed broken passed canceled canceled" || canceled["cancel_reason"] != "user_canceled_via_api" {
		t.Errorf("cancelled: %s, %v", s, canceled["cancel_reason"])
	}
	h.want(h.ask("builds/cancel-build", at+"/cancel", all, http.StatusUnprocessableEntity), `{"message":"Only scheduled, running and failing builds can be canceled"}`)
}

// shows holds the jobs of the blocked build against the fields that the pages have.
func (h pipedFixture) shows(build map[string]any) {
	t := h.t
	t.Helper()
	list := jobsOf(t, build)
	api, web := h.url+builds+"/1", "https://buildkite.com/acme/ci/builds/1"
	test, lint, slow, wait, gate, deploy := list[0], list[1], list[2], list[3], list[4], list[5]
	id := fmt.Sprint(test["id"])
	wantFields(t, test, map[string]any{
		"type": "script", "graphql_id": graphQL("Job", id), "name": ":rspec: Tests", "step_key": "rspec", "command": "bundle\nrspec", "artifact_paths": "log/*;tmp/*",
		"priority": map[string]any{"number": 2.0}, "agent_query_rules": []any{"queue=small"}, "exit_status": 0.0, "soft_failed": false, "signal": nil, "broken_reason": nil,
		"build_url": api, "web_url": web + "#" + id, "log_url": api + "/jobs/" + id + "/log", "raw_log_url": api + "/jobs/" + id + "/log.txt", "artifacts_url": api + "/jobs/" + id + "/artifacts",
		"created_at": "2026-01-01T01:00:18.000Z", "scheduled_at": "2026-01-01T01:00:18.000Z", "runnable_at": "2026-01-01T01:00:18.000Z",
		"started_at": "2026-01-01T01:01:18.000Z", "finished_at": "2026-01-01T01:02:18.000Z", "retried": false,
	})
	if _, there := test["agent"]; there {
		t.Error("an agent that nobody named is shown")
	}
	queue, _ := test["cluster_queue_url"].(string)
	if q := h.ask("queues/get-queue", strings.TrimPrefix(queue, h.url), all, http.StatusOK).object(t); q["key"] != "small" || q["id"] != test["cluster_queue_id"] {
		t.Errorf("its queue: %v", q)
	}
	wantFields(t, lint, map[string]any{"name": nil, "step_key": nil, "exit_status": 3.0, "soft_failed": true, "agent_query_rules": []any{"queue=big"}})
	wantFields(t, slow, map[string]any{"broken_reason": "Too slow", "agent": nil, "finished_at": nil, "cluster_queue_id": nil})
	wantFields(t, wait, map[string]any{"type": "waiter", "state": "passed", "web_url": nil})
	wantFields(t, gate, map[string]any{"type": "manual", "label": "Deploy?", "step_key": "gate", "unblockable": true, "unblock_url": api + "/jobs/" + fmt.Sprint(gate["id"]) + "/unblock"})
	wantFields(t, deploy, map[string]any{"runnable_at": nil, "started_at": nil, "exit_status": nil, "agent": nil})

	// A job alone, by either address, is the build's.
	for operation, path := range map[string]string{"jobs/get-job": "/v2/organizations/acme/jobs/" + id, "jobs/get-job-in-build": builds + "/1/jobs/" + id} {
		if one := h.ask(operation, path, "reads", http.StatusOK).object(t); !reflect.DeepEqual(one, test) {
			t.Errorf("%s: %v", path, one)
		}
	}
	for link, want := range map[string]string{"log_url": `{"url":"` + fmt.Sprint(test["log_url"]) + `","content":"","size":0,"header_times":[]}`, "raw_log_url": "", "artifacts_url": "[]"} {
		if got := h.send(http.MethodGet, strings.TrimPrefix(fmt.Sprint(test[link]), h.url), "Bearer "+all, ""); got.status != http.StatusOK || strings.TrimSpace(got.raw) != want {
			t.Errorf("%s: %d %s", link, got.status, got.raw)
		}
	}
}

// TestCancelingABuild: a job that runs is canceling until its agent says that it ended.
func TestCancelingABuild(t *testing.T) {
	t.Parallel()
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Build("ci", "main", "HEAD", "1").Accept(0).Start(0).Accept(1)
	})
	if got := states(t, h.ask("builds/cancel-build", builds+"/1/cancel", all, http.StatusOK).object(t)); got != "canceling canceling canceled broken canceled canceled canceled" {
		t.Errorf("cancelled: %s", got)
	}
	h.ask("builds/cancel-build", builds+"/1/cancel", all, http.StatusUnprocessableEntity)
	h.report(1, 0, "255")
	got := h.ask("builds/get-build", builds+"/1", all, http.StatusOK).object(t)
	if s := states(t, got); s != "canceled canceled canceled broken canceled canceled canceled" || jobsOf(t, got)[0]["exit_status"] != 255.0 {
		t.Errorf("at last: %s", s)
	}
}

// TestSameEvent: a build made over REST and one from a seed are one event, to the
// letter, and give the same build.
func TestSameEvent(t *testing.T) {
	t.Parallel()
	last := func(h pipedFixture) (string, string) {
		t.Helper()
		var log bytes.Buffer
		if err := h.twin.Save(&log); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(log.String()), "\n")
		return lines[len(lines)-1], strings.ReplaceAll(h.ask("builds/get-build", builds+"/1", all, http.StatusOK).raw, h.url, "")
	}
	api := built(t, nil)
	api.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main","message":"Try","clean_checkout":true,"ignore_pipeline_branch_filters":false,"env":{"A":"b"},"meta_data":{}}`, http.StatusCreated)
	seeded := built(t, func(w *story.World, _ *story.Organization) {
		w.At(newYear().Add(time.Hour+18*time.Second)).Do(alice, builddomain.BuildCreated{
			Organization: "acme", Pipeline: "ci", Commit: "HEAD", Branch: "main", Message: new("Try"), CleanCheckout: true, Env: map[string]string{"A": "b"},
		})
	})
	event, shown := last(api)
	if e, s := last(seeded); e != event || s != shown || !strings.Contains(event, `"type":"build_created"`) {
		t.Errorf("over REST\n%s\n%s\nfrom a seed\n%s\n%s", event, shown, e, s)
	}
}

// TestBadBuilds: what a body, or its pipeline, says that a build can't be.
func TestBadBuilds(t *testing.T) {
	t.Parallel()
	h := built(t, func(w *story.World, _ *story.Organization) {
		make1 := pipedomain.PipelineCreated{Organization: "acme", Cluster: "Linux", Repository: repo, Configuration: "steps: [{command: a}]"}
		filtered, off, archived, empty := make1, make1, make1, make1
		filtered.Name, filtered.BranchConfiguration = "Filtered", pipedomain.Nullable[string]{Given: true, Value: new("main rel/*")}
		off.Name, off.ProviderSettings = "Off", pipedomain.Settings{"build_branches": false}
		archived.Name, empty.Name, empty.Configuration = "Archived", "Empty", "steps: []"
		for _, p := range []pipedomain.PipelineCreated{filtered, off, archived, empty} {
			w.Do(alice, p)
		}
		w.Do(alice, pipedomain.PipelineArchived{Organization: "acme", Pipeline: "archived"})
	})
	before := h.twin.Status().Seq
	invalid := func(errors string) string { return `{"message":"Validation Failed","errors":[` + errors + `]}` }
	for _, c := range []struct {
		pipeline, body string
		status         int
		want           string // the whole body, or of a 501 what it names
	}{
		{"ci", `{"commit":"HEAD"}`, 422, invalid(`{"field":"branch","code":"can't be blank"}`)},
		{"ci", `{"commit":" ","branch":null}`, 422, invalid(`{"field":"branch","code":"can't be blank"}`)},
		{"ci", `{"commit":"","branch":"main"}`, 422, invalid(`{"field":"commit","code":"can't be blank"}`)},
		{"ci", `{"commit":"a","branch":"b","message":1,"env":[]}`, 422, invalid(`{"field":"env","code":"must be an object"},{"field":"message","code":"must be a string"}`)},
		{"archived", `{"commit":"a","branch":"b"}`, 422, invalid(`{"field":"pipeline","code":"is archived, and archived pipelines don't run new builds"}`)},
		{"ci", `{"commit":"a","branch":"b","message":"Typos [skip ci]"}`, 422, `{"message":"The commit message asks for no build","code":"ci_skip"}`},
		{"filtered", `{"commit":"a","branch":"dev"}`, 422, `{"message":"The branch doesn't match the pipeline's branch filtering","code":"branch_mismatch"}`},
		{"off", `{"commit":"a","branch":"dev"}`, 422, `{"message":"Branch builds are turned off for this pipeline","code":"branches_disabled"}`},
		{"empty", `{"commit":"a","branch":"b"}`, 501, "`configuration`: it has no steps"},
		{"ci", `{"commit":"a","branch":"b","env":{"A":{},"B":1},"meta_data":{"k":null}}`, 501, "`env.A`: no page says what becomes of null, a list or an object; `meta_data.k`: "},
		{"ci", `{"commit":"a","branch":"b","env":{"":"x","A":"1","A=B":"y"},"meta_data":{"":""}}`, 501, "`env.`: no page says what becomes of a variable whose name is empty or has a =; `env.A=B`: "},
		{"ci", `{"commit":"a","branch":"b","meta_data":{"":"","a=b":"kept"}}`, 501, "`meta_data.`: "},
		{"ci", `{"commit":"a","branch":"b","pull_request_id":42}`, 501, "`pull_request_id`"},
		{"ci", `{"commit":"a","branch":"b","author":{"name":"Eve","email":"eve@x.test"}}`, 501, "`author.email`"},
		{"ci", `{"commit":"a","branch":"b","author":{"name":"Eve"}}`, 501, "`author.email`"},
		{"ci", `{"commit":"a","branch":"b","author":{"name":"Robert","email":"bob@acme.test"}}`, 501, "`author.name`"},
		{"ci", `{"commit":"a","branch":"b","message":null}`, 501, "`message`"},
	} {
		got := h.tell("builds/create-build", pipelines+"/"+c.pipeline+"/builds", all, c.body, c.status)
		if message := fmt.Sprint(got.object(t)["message"]); c.status == 501 && !strings.HasPrefix(message, "not implemented: "+c.want) || c.status == 422 && got.raw != c.want {
			t.Errorf("%s of %s: %s", c.body, c.pipeline, got.raw)
		}
	}
	if after := h.twin.Status().Seq; after != before {
		t.Errorf("refusals made %d events", after-before)
	}
	for pipeline, body := range map[string]string{
		"filtered": `{"commit":"a","branch":"rel/1"}`, "off": `{"commit":"a","branch":"b","message":"[ci skip]","ignore_pipeline_branch_filters":true}`,
		"ci": `{"commit":"a","branch":"b","author":{"email":"me@keithpitt.com"}}`,
	} {
		if got := h.tell("builds/create-build", pipelines+"/"+pipeline+"/builds", all, body, http.StatusCreated).object(t); strings.Contains(body, "message") == (got["message"] == nil) {
			t.Errorf("%s: its message is %v", pipeline, got["message"])
		}
	}
}

// listed is a twin with builds of every state that there is.
func listed(t *testing.T) pipedFixture {
	t.Helper()
	return built(t, func(w *story.World, acme *story.Organization) {
		w.At(newYear().Add(10 * time.Minute)).Step(0)
		each := func() { w.Wait(time.Minute) }
		acme.Build("ci", "main", "aaa", "1").Run(0, 0).Run(1, 0) // blocked
		each()
		acme.Build("ci", "main", "bbb", "2").Run(0, 1).Run(1, 0) // failed
		each()
		acme.Build("ci", "feature/dev-1", "ccc", "3").Run(0, 1) // failing
		each()
		acme.Build("first", "rel[1]", "ccc", "1").Run(0, 0) // passed
		each()
		w.Do(bob, builddomain.BuildCreated{Organization: "acme", Pipeline: "first", Commit: "ddd", Branch: "main", MetaData: map[string]string{"v": "1.1", "x y": "z"}}) // scheduled
		each()
		acme.Build("first", "main", "ddd", "3").Accept(0).Start(0) // running
		each()
		acme.Build("first", "main", "eee", "4").Cancel()
	})
}

func (h pipedFixture) names(operation, path string) string {
	h.t.Helper()
	list := h.ask(operation, path, "reads", http.StatusOK).list(h.t)
	out := make([]string, len(list))
	for i, b := range list {
		_, rest, _ := strings.Cut(fmt.Sprint(b["web_url"]), "acme/")
		out[i] = strings.Replace(rest, "/builds/", "#", 1)
	}
	return strings.Join(out, " ")
}

func TestListBuilds(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	h := listed(t)
	const list, whole = "/v2/organizations/acme/builds", "first#4 first#3 first#2 first#1 ci#3 ci#2 ci#1"
	bobs := fmt.Sprint(h.ask("builds/get-build", pipelines+"/first/builds/2", "reads", http.StatusOK).object(t)["creator"].(map[string]any)["id"]) //nolint:forcetypeassert // or it fails
	for query, want := range map[string]string{
		"":                                   whole,
		"?branch=main":                       "first#4 first#3 first#2 ci#2 ci#1",
		"?branch=*dev*":                      "ci#3",
		"?branch=REL*":                       "",
		"?branch=rel[1]":                     "first#1",
		"?branch=rel[*":                      "first#1",
		"?branch[]=rel[1]&branch[]=f*":       "first#1 ci#3",
		"?commit=ccc":                        "first#1 ci#3",
		"?commit=cc":                         "",
		"?commit[]=aaa&commit[]=eee":         "first#4 ci#1",
		"?creator=" + bobs:                   "first#2",
		"?creator=nobody":                    "",
		"?state=passed":                      "first#1",
		"?state=blocked":                     "ci#1",
		"?state=running":                     "first#3", // and not the one blocked, which REST shows as running
		"?state=finished":                    "first#4 first#1 ci#2 ci#1",
		"?state[]=scheduled&state[]=failing": "first#2 ci#3",
		"?state=skipped":                     "",
		"?state=":                            whole,
		"?created_from=2026-01-01T00:13:00Z": "first#4 first#3 first#2 first#1",
		"?created_to=2026-01-01T00:11:00Z":   "ci#1", // "before the given time"
		"?created_from=2026-01-01T10:16:00%2B10:00": "first#4",
		"?finished_from=2026-01-01T00:13:00Z":       "first#4 first#1",
		"?meta_data[v]=1.1":                         "first#2",
		"?meta_data[x%20y]=z&meta_data[v]=1.1":      "first#2",
		"?meta_data[v]=1.2":                         "",
		"?per_page=2&page=2":                        "first#2 first#1",
		"?branch=main&state=failed&include_paused=true&include_retried_jobs=true": "ci#2",
	} {
		if got := h.names("builds/list-builds-for-organization", list+query); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	if got := h.names("builds/list-builds", "/v2/builds"); got != whole {
		t.Errorf("of the token: %s", got)
	}
	if got := h.names("builds/list-builds-for-pipeline", builds+"?branch=main"); got != "ci#2 ci#1" {
		t.Errorf("of a pipeline: %s", got)
	}
	if link := h.ask("builds/list-builds", "/v2/builds?per_page=3", "reads", http.StatusOK).header.Get("Link"); !strings.Contains(link, `page=3&per_page=3>; rel="last"`) {
		t.Errorf("Link: %s", link)
	}
	for query, what := range map[string]string{
		"?state=done": "the state `done`", "?created_from=yesterday": "a `created_from`", "?exclude_jobs=1": "a `exclude_jobs`", "?include_paused=no": "a `include_paused`",
	} {
		if got := h.ask("builds/list-builds-for-organization", list+query, "reads", http.StatusNotImplemented); !strings.Contains(got.raw, what) {
			t.Errorf("%s: %s", query, got.raw)
		}
	}
	// What a list shows of a build is what the build shows, but for the counts.
	for _, b := range h.ask("builds/list-builds", "/v2/builds", all, http.StatusOK).list(t) {
		one := h.ask("builds/get-build", strings.TrimPrefix(fmt.Sprint(b["url"]), h.url), all, http.StatusOK).object(t)
		delete(one, "job_state_counts")
		if !reflect.DeepEqual(one, b) {
			t.Errorf("%v is listed as\n%v\nand is\n%v", b["web_url"], b, one)
		}
	}
	// A pipeline that goes takes its builds, and one that is renamed keeps them.
	h.ask("pipelines/delete-pipeline", pipelines+"/first", "reads", http.StatusForbidden)
	for _, pipeline := range []string{"first", "ci"} { // of which one that somebody may wait to hear of is refused over the API
		first := map[string]string{"first": "build 2", "ci": "build 3"}[pipeline]
		if got := h.ask("pipelines/delete-pipeline", pipelines+"/"+pipeline, all, http.StatusNotImplemented); !strings.Contains(got.raw, first+" of the pipeline isn't over") {
			t.Errorf("deleting %s: %s", pipeline, got.raw)
		}
	}
	if got := h.event(alice, "pipeline_deleted", `{"organization":"acme","pipeline":"first"}`); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.raw)
	}
	h.tell("pipelines/update-pipeline", ci, all, `{"name":"Checks"}`, http.StatusOK)
	if got := h.names("builds/list-builds", "/v2/builds"); got != "checks#3 checks#2 checks#1" {
		t.Errorf("after that: %s", got)
	}
}

func TestWhatABuildIsShownWithout(t *testing.T) {
	t.Parallel()
	h := listed(t)
	get := func(query string) map[string]any {
		t.Helper()
		return h.ask("builds/get-build", builds+"/1"+query, "reads", http.StatusOK).object(t)
	}
	has := func(o map[string]any, name string) bool { _, ok := o[name]; return ok }
	if b := get("?exclude_jobs=true"); has(b, "jobs") || !has(b, "pipeline") || !has(b, "job_state_counts") {
		t.Errorf("without its jobs: %v", b)
	}
	if b := get("?exclude_pipeline=true"); !has(b, "jobs") || has(b, "pipeline") {
		t.Errorf("without its pipeline: %v", b)
	}
	// "job_state_counts always describes every job in the build".
	if b := get("?job_states[]=broken&job_states[]=blocked"); states(t, b) != "running+blocked broken blocked blocked" || b["job_state_counts"].(map[string]any)["total"] != 6.0 { //nolint:forcetypeassert // or it fails
		t.Errorf("some of its jobs: %s", states(t, b))
	}
	h.ask("builds/get-build", builds+"/1?job_states[]=finished", "reads", http.StatusNotImplemented)
	h.ask("builds/get-build", builds+"/1?include_test_engine=true", "reads", http.StatusNotImplemented)
	// The pipeline in a build is without its steps, and one who only reads isn't shown
	// where its webhook is.
	p, _ := get("")["pipeline"].(map[string]any)
	provider, _ := p["provider"].(map[string]any)
	if has(p, "steps") || has(p, "configuration") || provider["webhook_url"] != "" || p["slug"] != "ci" {
		t.Errorf("its pipeline: %v", p)
	}
}

// TestPausedQueues: "builds whose jobs are all on paused queues are excluded. A build
// that has jobs on both paused and active queues is still returned, but its jobs on
// paused queues are omitted".
func TestPausedQueues(t *testing.T) {
	t.Parallel()
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Pipeline("Gate", "Linux", repo, "steps: [{block: Go}]")
		acme.Build("ci", "main", "HEAD", "both")
		acme.Build("first", "main", "HEAD", "paused")
		acme.Build("gate", "main", "HEAD", "none")
		w.Do(alice, pipedomain.PipelineCreated{Organization: "acme", Name: "Loose", Cluster: "Linux", Repository: repo, Configuration: "steps: [{command: a}]"}).
			Do(alice, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "loose", Cluster: pipedomain.Nullable[string]{Given: true}})
		acme.Build("loose", "main", "HEAD", "unclustered")
		w.Do(alice, pipedomain.QueueDispatchPaused{Organization: "acme", Cluster: "Linux", Queue: "small"})
	})
	if got := h.names("builds/list-builds", "/v2/builds?include_paused=false"); got != "loose#1 gate#1 ci#1" {
		t.Errorf("at work: %s", got)
	}
	list := h.ask("builds/list-builds", "/v2/builds?include_paused=false", "reads", http.StatusOK).list(t)
	if jobs := jobsOf(t, list[2]); len(jobs) != 4 || jobs[0]["agent_query_rules"].([]any)[0] != "queue=big" { //nolint:forcetypeassert // or it fails
		t.Errorf("its jobs: %v", jobs)
	}
	if one := jobsOf(t, list[0])[0]; one["cluster_id"] != nil || one["cluster_queue_url"] != nil {
		t.Errorf("one in no cluster: %v", one)
	}
}

func TestListJobs(t *testing.T) {
	t.Parallel()
	h := listed(t)
	const list = builds + "/1/jobs"
	page := func(path string) (string, map[string]any) {
		t.Helper()
		got := h.ask("jobs/list-jobs", path, "reads", http.StatusOK).object(t)
		items, _ := got["items"].([]any)
		out := make([]string, len(items))
		for i, j := range items {
			out[i] = fmt.Sprint(j.(map[string]any)["state"]) //nolint:forcetypeassert // or it fails
		}
		links, _ := got["links"].(map[string]any)
		return strings.Join(out, " "), links
	}
	for query, want := range map[string]string{
		"":                               "passed passed broken passed blocked blocked",
		"?state[]=blocked":               "blocked blocked",
		"?state[]=broken&state[]=failed": "broken",
		"?step_key=gate":                 "blocked",
		"?step_key=none":                 "",
		"?group_key=none":                "",
		"?include_retried_jobs=false":    "passed passed broken passed blocked blocked",
	} {
		if got, _ := page(list + query); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	first, links := page(list + "?per_page=4")
	if first != "passed passed broken passed" || links["self"] != h.url+list+"?per_page=4" {
		t.Errorf("the first page: %s, %v", first, links)
	}
	next := strings.TrimPrefix(fmt.Sprint(links["next"]), h.url)
	second, links := page(next)
	if _, more := links["next"]; second != "blocked blocked" || more {
		t.Errorf("the second page: %s, %v", second, links)
	}
	if back, links := page(strings.Replace(next, "after=", "before=", 1)); back != "passed passed broken" || links["next"] == nil {
		t.Errorf("before it: %s, %v", back, links)
	}
	for query, want := range map[string]string{
		"?state[]=finished": "Invalid state: finished", // "the raw finished DB state is not accepted"
		"?per_page=101":     "Invalid per_page: 101", "?per_page=x": "Invalid per_page: x",
		"?after=x": "Invalid cursor", "?after=x&before=y": "after and before are mutually exclusive",
	} {
		h.want(h.ask("jobs/list-jobs", list+query, "reads", http.StatusBadRequest), `{"message":"`+want+`"}`)
	}
}

// TestBuildsThatArent: a number that isn't one is a 404, and so is another build's job.
func TestBuildsThatArent(t *testing.T) {
	t.Parallel()
	h := listed(t)
	job := fmt.Sprint(jobsOf(t, h.ask("builds/get-build", builds+"/2", all, http.StatusOK).object(t))[0]["id"])
	for _, number := range []string{"0", "4", "x", "-1", "01", "%2B1", "1.0", "99999999999999999999", "019b76da-a800-48d6-a1ca-c2a8adaf2557"} {
		h.want(h.ask("builds/get-build", builds+"/"+number, all, http.StatusNotFound), `{"message":"No build found"}`)
		h.want(h.ask("jobs/get-job-in-build", builds+"/"+number+"/jobs/"+job, all, http.StatusNotFound), `{"message":"No build found"}`)
	}
	h.want(h.ask("builds/get-build", pipelines+"/none/builds/x", all, http.StatusNotFound), `{"message":"No pipeline found"}`)
	h.want(h.ask("jobs/get-job-in-build", builds+"/1/jobs/"+job, all, http.StatusNotFound), `{"message":"No job found"}`)
	h.want(h.ask("jobs/get-job", "/v2/organizations/acme/jobs/x", all, http.StatusNotFound), `{"message":"No job found"}`)
}

// TestDeepPages: "Requests to the organization builds list where page × per_page is
// greater than 1,000" have a limit of their own.
func TestDeepPages(t *testing.T) {
	t.Parallel()
	h := built(t, nil)
	const scope = "Ratelimit-Deepbuildslist-Scope"
	for path, deep := range map[string]bool{
		"/v2/organizations/acme/builds?page=10&per_page=100": false, "/v2/organizations/acme/builds?page=11&per_page=100": true,
		"/v2/organizations/acme/builds?page=33": false, "/v2/organizations/acme/builds?page=34": true,
		"/v2/builds?page=34": false, builds + "?page=34": false,
	} {
		got := h.send(http.MethodGet, path, "Bearer reads", "")
		if got.raw != "[]\n" && got.raw != "[]" || (got.header.Get(scope) == "rest_deep_builds_list") != deep {
			t.Errorf("%s: %s %v", path, got.raw, got.header)
		}
	}
	got := h.send(http.MethodGet, "/v2/organizations/acme/builds?page=34", "Bearer reads", "")
	if got.header.Get("Ratelimit-Deepbuildslist-Limit") != "2000" || got.header.Get("Ratelimit-Deepbuildslist-Remaining") != "1997" {
		t.Errorf("its headers: %v", got.header)
	}
}

// TestSeedOfBuildsLoads: the log of what the API and the harness did is a seed that
// gives the same bodies.
func TestSeedOfBuildsLoads(t *testing.T) {
	t.Parallel()
	h := listed(t)
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"new"}`, http.StatusCreated)
	h.run(4, 0, 1)
	h.ask("builds/cancel-build", pipelines+"/first/builds/3/cancel", all, http.StatusOK)
	var log bytes.Buffer
	if err := h.twin.Save(&log); err != nil {
		t.Fatal(err)
	}
	again := load(t, log.Bytes(), manual(t))
	was, is := h.send(http.MethodGet, "/v2/builds", "Bearer "+all, ""), again.send(http.MethodGet, "/v2/builds", "Bearer "+all, "")
	if is.status != http.StatusOK || strings.ReplaceAll(is.raw, again.url, h.url) != was.raw || !json.Valid([]byte(was.raw)) {
		t.Errorf("%s\nwant\n%s", is.raw, was.raw)
	}
}

// TestFrameOfBuilds: the refusals that come before an operation, and HEAD, are the same
// for each of builds and jobs.
func TestFrameOfBuilds(t *testing.T) {
	t.Parallel()
	h := withAgents(t)
	job := h.jobs(1)[0]
	agent := fmt.Sprint(h.ask("agents/list-agents", agents, all, http.StatusOK).list(t)[0]["id"])
	artifact := fmt.Sprint(h.ask("artifacts/list-artifacts-for-build", builds+"/1/artifacts", all, http.StatusOK).list(t)[0]["id"])
	tried := 0
	for _, op := range h.served() {
		if kind, _, _ := strings.Cut(op.ID, "/"); kind != "builds" && kind != "jobs" && kind != "agents" && kind != "artifacts" {
			continue
		}
		tried++
		path := strings.NewReplacer("{org.slug}", "acme", "{pipeline.slug}", "ci", "{build.number}", "1", "{job.id}", job, "{id}", map[bool]string{true: agent, false: artifact}[strings.HasPrefix(op.ID, "agents/")]).Replace(op.Path)
		if op.Method == http.MethodHead { // which has no body to say why
			for token, status := range map[string]int{"": http.StatusUnauthorized, "bob-token": http.StatusForbidden} {
				if got := h.send(op.Method, path, "Bearer "+token, ""); got.status != status {
					t.Errorf("%s as %q: %d", op.ID, token, got.status)
				}
			}
			continue
		}
		h.ask(op.ID, path, "", http.StatusUnauthorized)
		h.want(h.ask(op.ID, path, "bob-token", http.StatusForbidden), `{"message":"Forbidden"}`)
		for _, c := range []struct{ part, other, message string }{
			{"/acme/", "/other/", "No organization found"}, {"/ci/", "/none/", "No pipeline found"},
			{"/" + job, "/none", "No job found"}, {"/" + agent, "/none", "No agent found"}, {"/" + artifact, "/none", "No artifact found"},
		} {
			if other := strings.Replace(path, c.part, c.other, 1); other != path {
				h.want(h.ask(op.ID, other, all, http.StatusNotFound), `{"message":"`+c.message+`"}`)
			}
		}
		if op.Method != http.MethodGet || strings.Contains(op.ID, "/get-job-log") || strings.Contains(op.ID, "/get-job-env") || strings.Contains(op.ID, "/download") {
			continue // whose answers aren't JSON, or differ by HEAD: they have tests of their own
		}
		get, head := h.ask(op.ID, path+"/", "reads", http.StatusOK), h.send(http.MethodHead, path, "Bearer reads", "")
		if head.status != http.StatusOK || head.raw != "" || head.header.Get("Content-Length") != strconv.Itoa(len(get.raw)) {
			t.Errorf("HEAD %s: %d %q %v", path, head.status, head.raw, head.header)
		}
	}
	if tried != 11+20+12 {
		t.Errorf("%d operations tried", tried)
	}
}

// TestIntermediateBuildsOverREST: a build that would take an earlier one's place is
// refused by the name of the setting.
func TestIntermediateBuildsOverREST(t *testing.T) {
	t.Parallel()
	h := built(t, nil)
	h.tell("pipelines/update-pipeline", ci, all, `{"skip_queued_branch_builds":true}`, http.StatusOK)
	const body = `{"commit":"HEAD","branch":"main"}`
	h.tell("builds/create-build", builds, all, body, http.StatusCreated)
	if got := h.tell("builds/create-build", builds, all, body, http.StatusNotImplemented); !strings.Contains(got.raw, "`skip_queued_branch_builds`") {
		t.Error(got.raw)
	}
	h.report(1, 0, "accepted")
	h.report(1, 0, "started")
	h.tell("builds/create-build", builds, all, body, http.StatusCreated) // the first is no longer queued
}
