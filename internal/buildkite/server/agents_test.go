package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const (
	agents = "/v2/organizations/acme/agents"
	// aLog is what an agent sends: its timestamps, groups, colours and a pseudo-terminal's
	// ends of lines.
	aLog = "\x1b_bk;t=1796774400000\x07~~~ Preparing\r\n" +
		"\x1b_bk;t=1796774401500\x07--- Running \x1b[33mspecs\x1b[0m :cow:\r\n" +
		"\x1b_bk;t=1796774402000\x07<ok> & \"é\"\t1\r\r\n" +
		"+++ Failures\n" +
		"^^^ +++\n---x\n --- no\n"
)

// withAgents is built with agents, and a build that one of them ran.
func withAgents(t *testing.T) pipedFixture {
	t.Helper()
	return built(t, func(w *story.World, acme *story.Organization) {
		w.Do(alice, builddomain.AgentConnected{
			Organization: "acme", Name: "ci-1", Cluster: "Linux", Tags: []string{"queue=small", "local=true"}, Priority: new(3),
			Hostname: "ci-box-1", IPAddress: "144.132.19.12", Version: "2.1.0", OS: "linux", Arch: "amd64",
		}).Do(eventlog.HarnessActor, builddomain.AgentConnected{Organization: "acme", Name: "ci-2", Cluster: "Linux", Tags: []string{"queue=big"}})
		w.At(newYear().Add(10 * time.Minute))
		acme.Build("ci", "main", "HEAD", "Try").By("ci-1").Accept(0).Start(0).Log(0, aLog).
			Artifact(0, "log/test.log", "text/plain", "fine\n").Artifact(0, "tmp/shot 1.png", "image/png", "png").Finish(0, 0)
	})
}

func (h pipedFixture) jobs(build int) []string {
	h.t.Helper()
	list := jobsOf(h.t, h.ask("builds/get-build", fmt.Sprintf("%s/%d", builds, build), all, http.StatusOK).object(h.t))
	out := make([]string, len(list))
	for i, j := range list {
		out[i] = fmt.Sprint(j["id"])
	}
	return out
}

// tellEvent tells an event over /__control/events, and gives the answer.
func (h pipedFixture) tellEvent(actor, kind, payload string, status int) string {
	h.t.Helper()
	got := h.send(http.MethodPost, "/__control/events", "", fmt.Sprintf(`{"actor":%q,"type":%q,"payload":%s}`, actor, kind, payload))
	if got.status != status {
		h.t.Fatalf("%s: %d %s", kind, got.status, got.raw)
	}
	return got.raw
}

// TestAgents: an agent as the page's example has it, before, while and after it has a
// job, and in a job of its own.
func TestAgents(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h := withAgents(t)
	list := h.ask("agents/list-agents", agents, "reads", http.StatusOK).list(t)
	if len(list) != 2 || list[0]["name"] != "ci-2" {
		t.Fatalf("%v", list)
	}
	id := fmt.Sprint(list[1]["id"])
	one := h.ask("agents/get-agent", agents+"/"+id, "reads", http.StatusOK)
	queue := jobsOf(t, h.ask("builds/get-build", builds+"/1", all, http.StatusOK).object(t))[0]
	webURL := fmt.Sprintf("https://buildkite.com/organizations/acme/clusters/%v/queues/%v/agents/%s", queue["cluster_id"], queue["cluster_queue_id"], id)
	me := h.ask("user/get-current-user", "/v2/user", all, http.StatusOK).raw
	inJob := `"id":"` + id + `","graphql_id":"` + graphQL("Agent", id) + `","url":"` + h.url + agents + "/" + id + `","web_url":"` + webURL + `","name":"ci-1",
		"connection_state":"connected","hostname":"ci-box-1","ip_address":"144.132.19.12","user_agent":"buildkite-agent/2.1.0 (linux; amd64)","creator":` + me + `,"created_at":"` + fmt.Sprint(list[1]["created_at"]) + `"`
	if want := `{` + inJob + `,"version":"2.1.0","os_id":"linux","arch":"amd64","queue":"small","registration":null,"connected_at":"` + fmt.Sprint(list[1]["created_at"]) + `",
		"disconnected_at":null,"lost_at":null,"stopped_at":null,"job":null,"last_job_finished_at":"` + fmt.Sprint(queue["finished_at"]) + `","priority":3,"meta_data":["queue=small","local=true"]}`; !sameJSON(t, one.raw, want) {
		t.Errorf("it is\n%s\nwant\n%s", one.raw, want)
	}
	if got := mustJSON(t, queue["agent"]); !sameJSON(t, got, "{"+inJob+"}") {
		t.Errorf("in its job it is\n%s", got)
	}
	for query, want := range map[string]string{"?name=ci-1": "ci-1", "?name=CI-1": "", "?hostname=ci-box-1": "ci-1", "?version=2.1.0": "ci-1", "?version=2.1": "", "?cluster_queue_id=" + fmt.Sprint(queue["cluster_queue_id"]): "ci-1", "?per_page=1&page=2": "ci-1"} {
		if got := h.ask("agents/list-agents", agents+query, "reads", http.StatusOK).each(t, "name"); got != want {
			t.Errorf("%s: %q", query, got)
		}
	}
	bare := h.ask("agents/get-agent", agents+"/"+fmt.Sprint(list[0]["id"]), "reads", http.StatusOK).object(t)
	for _, name := range []string{"creator", "hostname", "version", "user_agent"} {
		if v, there := bare[name]; there {
			t.Errorf("of the other agent nobody said its %s, which is %v", name, v)
		}
	}

	// At work.
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.tellEvent("agent:acme/ci-1", "job_accepted", `{"organization":"acme","pipeline":"ci","build":2,"job":0}`, http.StatusOK)
	h.tellEvent("agent:acme/ci-2", "job_started", `{"organization":"acme","pipeline":"ci","build":2,"job":0}`, http.StatusUnprocessableEntity)
	h.tellEvent("agent:acme/ci-1", "job_started", `{"organization":"acme","pipeline":"ci","build":2,"job":0}`, http.StatusOK)
	h.tellEvent("agent:acme/ci-1", "job_started", `{"organization":"acme","pipeline":"ci","build":2}`, http.StatusUnprocessableEntity)
	busy := h.ask("agents/get-agent", agents+"/"+id, "reads", http.StatusOK).object(t)
	job, _ := busy["job"].(map[string]any)
	if v, there := job["agent"]; job["state"] != "running" || !there || v != nil || job["build_url"] != h.url+builds+"/2" {
		t.Errorf("its job: %v", job)
	}

	// Paused, stopped and gone.
	put := func(what, body string, status int) string {
		t.Helper()
		return h.tell("agents/"+what+"-agent", agents+"/"+id+"/"+what, all, body, status).raw
	}
	h.want(answer{raw: put("resume", "{}", http.StatusUnprocessableEntity)}, `{"message":"Agent is not paused"}`)
	h.want(answer{raw: put("pause", `{"timeout_in_minutes":10081}`, http.StatusUnprocessableEntity)}, `{"message":"Validation failed: Timeout in minutes must be less than or equal to 10080"}`)
	put("pause", `{"note":"Look at it","timeout_in_minutes":60}`, http.StatusNoContent)
	h.want(answer{raw: put("pause", "", http.StatusUnprocessableEntity)}, `{"message":"Agent is already paused"}`)
	put("resume", "", http.StatusNoContent)
	put("pause", "", http.StatusNoContent)
	h.advance(59 * time.Minute)
	put("pause", "", http.StatusUnprocessableEntity) // the last timeout holds
	h.advance(time.Minute)
	h.want(answer{raw: put("resume", "", http.StatusUnprocessableEntity)}, `{"message":"Agent is not paused"}`)
	put("stop", `{"force":false}`, http.StatusNoContent)
	h.want(answer{raw: put("stop", "", http.StatusBadRequest)}, `{"message":"Can only stop connected agents"}`)
	h.want(answer{raw: put("pause", "", http.StatusUnprocessableEntity)}, `{"message":"Only connected agents may be paused"}`)
	state := func() any {
		return h.ask("agents/get-agent", agents+"/"+id, "reads", http.StatusOK).object(t)["connection_state"]
	}
	if got := h.ask("agents/list-agents", agents, "reads", http.StatusOK).each(t, "connection_state"); got != "connected stopping" {
		t.Errorf("they are %s", got)
	}
	h.report(2, 0, "0")
	h.tellEvent("agent:acme/ci-1", "agent_disconnected", `{"organization":"acme","agent":"ci-1"}`, http.StatusOK)
	h.tellEvent("twin", "agent_lost", `{"organization":"acme","agent":"ci-2"}`, http.StatusOK)
	if got := h.ask("agents/list-agents", agents, "reads", http.StatusOK).raw; state() != "stopped" || strings.TrimSpace(got) != "[]" {
		t.Errorf("it is %v, and in the list %s", state(), got)
	}
	if lost := h.ask("agents/get-agent", agents+"/"+fmt.Sprint(list[0]["id"]), "reads", http.StatusOK).object(t); lost["connection_state"] != "lost" || lost["lost_at"] == nil {
		t.Errorf("the other: %v", lost)
	}
}

func (h pipedFixture) advance(d time.Duration) {
	h.t.Helper()
	if _, err := h.twin.AdvanceClock(d); err != nil {
		h.t.Fatal(err)
	}
}

// TestALostAgent: "its job ends with exit status -1", which fails its build.
func TestALostAgent(t *testing.T) {
	t.Parallel()
	h := withAgents(t)
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.tellEvent("agent:acme/ci-1", "job_accepted", `{"organization":"acme","pipeline":"ci","build":2,"job":0}`, http.StatusOK)
	h.tellEvent("agent:acme/ci-1", "job_started", `{"organization":"acme","pipeline":"ci","build":2,"job":0}`, http.StatusOK)
	h.tellEvent("twin", "agent_lost", `{"organization":"acme","agent":"ci-1"}`, http.StatusOK)
	b := h.ask("builds/get-build", builds+"/2", "reads", http.StatusOK).object(t)
	job := jobsOf(t, b)[0]
	agent, _ := job["agent"].(map[string]any)
	if b["state"] != "failing" || job["state"] != "failed" || job["exit_status"] != -1.0 || job["finished_at"] == nil || agent["connection_state"] != "lost" {
		t.Errorf("%v: %v", b["state"], job)
	}
}

// TestConsumerFollowsADynamicPipeline is a backend that asks for a build whose first job
// uploads the rest, as most pipelines' does, and reads what each job wrote.
func TestConsumerFollowsADynamicPipeline(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Pipeline("Up", "Linux", repo, "steps: [{label: ':pipeline:', command: buildkite-agent pipeline upload}, {command: last, key: last}]").Agent("ci-1", "Linux")
	})
	const at = pipelines + "/up/builds/1"
	h.tell("builds/create-build", pipelines+"/up/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	tell := func(job int, kind, more string) {
		t.Helper()
		h.tellEvent("agent:acme/ci-1", kind, fmt.Sprintf(`{"organization":"acme","pipeline":"up","build":1,"job":%d%s}`, job, more), http.StatusOK)
	}
	is := func(want string) {
		t.Helper()
		b := h.ask("builds/get-build", at, "reads", http.StatusOK).object(t)
		list := jobsOf(t, b)
		out := make([]string, 1+len(list))
		out[0] = fmt.Sprint(b["state"])
		for i, j := range list {
			out[1+i] = fmt.Sprintf("%v=%v", j["command"], j["state"])
		}
		if got := strings.ReplaceAll(strings.Join(out, " "), "buildkite-agent pipeline upload", "up"); got != want {
			t.Errorf("it is\n%s, want\n%s", got, want)
		}
	}
	is("scheduled up=scheduled last=scheduled")
	tell(0, builddomain.JobAccepted{})
	tell(0, builddomain.JobStarted{})
	tell(0, "steps_uploaded", `,"definition":"{\"steps\":[{\"command\":\"test\",\"key\":\"test\"},{\"wait\":null},{\"command\":\"deploy\"}]}"`)
	is("running up=running test=waiting <nil>=waiting deploy=waiting last=waiting") // the wait comes before last
	// Of two uploads by one step "the later uploads are inserted earlier".
	tell(0, "steps_uploaded", `,"definition":"[{\"command\":\"lint\",\"depends_on\":[]}]"`)
	is("running up=running lint=scheduled test=waiting <nil>=waiting deploy=waiting last=waiting")
	page, links := h.page(at + "/jobs?per_page=2")
	pages := []string{page}
	tell(0, "steps_uploaded", `,"definition":"[{\"command\":\"new\"}]"`)
	for links["next"] != nil {
		page, links = h.page(strings.TrimPrefix(fmt.Sprint(links["next"]), h.url))
		pages = append(pages, page)
	}
	if got := strings.Join(pages, "|"); got != "buildkite-agent pipeline upload last|test <nil>|deploy lint|new" { // each once, the new one too
		t.Errorf("pages of the jobs, with an upload after the first: %s", got)
	}
	tell(0, "job_finished", `,"exit_status":0,"log":"--- :pipeline: Uploaded\n"`)
	is("running up=passed new=scheduled lint=scheduled test=scheduled <nil>=waiting deploy=waiting last=waiting")
	for i, job := range []int{6, 5, 2, 4, 1} { // the numbers are in the order that the jobs were made in
		tell(job, builddomain.JobAccepted{})
		tell(job, builddomain.JobStarted{})
		tell(job, "job_finished", fmt.Sprintf(`,"exit_status":0,"log":"job %d"`, job))
		if i == 0 {
			is("running up=passed new=passed lint=scheduled test=scheduled <nil>=waiting deploy=waiting last=waiting")
		}
	}
	is("passed up=passed new=passed lint=passed test=passed <nil>=passed deploy=passed last=passed")
	logs := make([]string, 0, 7)
	for _, j := range jobsOf(t, h.ask("builds/get-build", at, "reads", http.StatusOK).object(t)) {
		if url, ok := j["log_url"].(string); ok { // which a wait has none of
			logs = append(logs, fmt.Sprint(h.ask("jobs/get-job-log-in-build", strings.TrimPrefix(url, h.url), "reads", http.StatusOK).object(t)["content"]))
		}
	}
	if got := strings.Join(logs, "|"); got != "--- :pipeline: Uploaded\n|job 6|job 5|job 2|job 4|job 1" {
		t.Errorf("their logs: %q", got)
	}
}

// page is the commands of a page of jobs, and its links.
func (h pipedFixture) page(path string) (string, map[string]any) {
	h.t.Helper()
	got := h.ask("jobs/list-jobs", path, "reads", http.StatusOK).object(h.t)
	items, _ := got["items"].([]any)
	out := make([]string, len(items))
	for i, j := range items {
		out[i] = fmt.Sprint(j.(map[string]any)["command"]) //nolint:forcetypeassert // or it fails
	}
	links, _ := got["links"].(map[string]any)
	return strings.Join(out, " "), links
}

// TestAnUploadThatReplaces: "removes all pending steps from the build before adding the
// uploaded ones. Jobs that are already running (including the upload step itself) and
// jobs that have already completed are not affected".
func TestAnUploadThatReplaces(t *testing.T) {
	t.Parallel()
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Pipeline("Up", "Linux", repo, "steps: [{command: done}, {command: up}, {command: runs}, {command: taken}, {command: queued}, {command: skipped, skip: true}, wait, {block: b}, {command: after, key: k}]")
		acme.Build("up", "main", "HEAD", "Try").Run(0, 0).Accept(1).Start(1).Accept(2).Start(2).Accept(3)
	})
	const at = pipelines + "/up/builds/1"
	gone := fmt.Sprint(jobsOf(t, h.ask("builds/get-build", at, "reads", http.StatusOK).object(t))[4]["id"])
	h.tellEvent("twin", "steps_uploaded", `{"organization":"acme","pipeline":"up","build":1,"job":1,"definition":"[{command: new, key: k}]","replace":true}`, http.StatusOK)
	h.want(h.ask("jobs/get-job", "/v2/organizations/acme/jobs/"+gone, "reads", http.StatusNotFound), `{"message":"No job found"}`)
	for _, job := range []string{"1", "2", "3", "9"} {
		if job == "3" {
			h.tellEvent("twin", "job_started", `{"organization":"acme","pipeline":"up","build":1,"job":3}`, http.StatusOK)
		}
		if job == "9" {
			h.tellEvent("twin", "job_accepted", `{"organization":"acme","pipeline":"up","build":1,"job":9}`, http.StatusOK)
			h.tellEvent("twin", "job_started", `{"organization":"acme","pipeline":"up","build":1,"job":9}`, http.StatusOK)
		}
		h.tellEvent("twin", "job_finished", `{"organization":"acme","pipeline":"up","build":1,"exit_status":0,"job":`+job+`}`, http.StatusOK)
	}
	b := h.ask("builds/get-build", at, "reads", http.StatusOK).object(t)
	if got, _ := h.page(at + "/jobs"); b["state"] != "passed" || got != "done up runs taken skipped new" {
		t.Errorf("%v: %s", b["state"], got)
	}
}

// TestEnvironment: what somebody wrote, "where values in each successive set take
// precedence" (pipeline, build, step, standard), and what Buildkite gives.
func TestEnvironment(t *testing.T) {
	t.Parallel()
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Pipeline("Env", "Linux", repo, "{env: {A: pipeline, B: pipeline, C: pipeline, CI: mine}, steps: [{command: [a, b], label: 'It''s', key: k, env: {C: 1.5, D: true}}, wait, {command: c, env: {N: }}]}").
			Pipeline("Spread", "Linux", repo, "steps: [{command: up}, {command: taken}, {command: own, env: {X: step}}]").
			Agent("ci-1", "Linux", "queue=small", "local=true", "my-tag=x y")
		w.Do(bob, builddomain.BuildCreated{Organization: "acme", Pipeline: "env", Commit: "HEAD", Branch: "main", Message: new("Two\nlines $x"), Env: map[string]string{"B": "build", "C": "build"}})
		acme.TheBuild("env", 1).By("ci-1").Accept(0).Start(0).Upload(0, "{env: {D: upload, E: upload}, steps: [{command: u, env: {E: step}}]}").Finish(0, 0)
	})
	const at = pipelines + "/env/builds/1"
	list := jobsOf(t, h.ask("builds/get-build", at, "reads", http.StatusOK).object(t))
	env := func(i int) map[string]any {
		t.Helper()
		got, _ := h.ask("jobs/get-job-env-in-build", at+"/jobs/"+fmt.Sprint(list[i]["id"])+"/env", "reads", http.StatusOK).object(t)["env"].(map[string]any)
		return got
	}
	first := env(0)
	wantFields(t, first, map[string]any{
		"A": "pipeline", "B": "build", "C": "1.5", "D": "true", "CI": "true", "BUILDKITE": "true", "BUILDKITE_TAG": "", "BUILDKITE_REPO": repo,
		"BUILDKITE_BRANCH": "main", "BUILDKITE_COMMIT": "HEAD", "BUILDKITE_JOB_ID": list[0]["id"], "BUILDKITE_COMMAND": "a\nb", "BUILDKITE_MESSAGE": "Two\nlines $x",
		"BUILDKITE_BUILD_URL": "https://buildkite.com/acme/env/builds/1", "BUILDKITE_AGENT_NAME": "ci-1", "BUILDKITE_BUILD_NUMBER": "1", "BUILDKITE_ORGANIZATION_SLUG": "acme",
		"BUILDKITE_PIPELINE_SLUG": "env", "BUILDKITE_PULL_REQUEST": "false", "BUILDKITE_BUILD_CREATOR": "Bob", "BUILDKITE_REPO_SSH_HOST": "github.com", "BUILDKITE_ARTIFACT_PATHS": "",
		"BUILDKITE_PIPELINE_PROVIDER": "github", "BUILDKITE_BUILD_CREATOR_EMAIL": bob, "BUILDKITE_AGENT_META_DATA_LOCAL": "true", "BUILDKITE_AGENT_META_DATA_MY_TAG": "x y",
		"BUILDKITE_STEP_KEY": "k", "BUILDKITE_LABEL": "It's", "BUILDKITE_CLUSTER_NAME": "Linux", "BUILDKITE_SOURCE": "api",
	})
	uploaded := env(1)
	wantFields(t, uploaded, map[string]any{"A": "pipeline", "C": "build", "D": "upload", "E": "step"})
	if _, there := uploaded["BUILDKITE_AGENT_NAME"]; there {
		t.Error("a job that nobody took has an agent's name")
	}
	h.ask("jobs/get-job-env-in-build", at+"/jobs/"+fmt.Sprint(list[2]["id"])+"/env", "reads", http.StatusNotImplemented) // a wait's
	if got := h.ask("jobs/get-job-env-in-build", at+"/jobs/"+fmt.Sprint(list[3]["id"])+"/env", "reads", http.StatusNotImplemented); !strings.Contains(got.raw, "`env.N`") {
		t.Errorf("a null: %s", got.raw)
	}
	h.tellUploads(list[0]["id"])
	path := "/v2/organizations/acme/jobs/" + fmt.Sprint(list[0]["id"]) + "/env"
	text := h.send(http.MethodGet, path+".txt", "Bearer reads", "")
	for _, line := range []string{"A=pipeline\n", `BUILDKITE_MESSAGE="Two\nlines \$x"` + "\n", "\nBUILDKITE_LABEL=\"It's\"\n", "\nBUILDKITE_TAG=\n"} {
		if !strings.Contains(text.raw, line) {
			t.Errorf("as text it lacks %q:\n%s", line, text.raw)
		}
	}
	if by := h.accepting("text/plain", path, ""); by.raw != text.raw || by.header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("asked for by Accept: %s", by.raw)
	}
}

// tellUploads: a variable at the top of an upload is set "on each of the command steps in
// the pipeline that have not already started running, and is equivalent to setting the env
// attribute on every step. This includes further pipeline uploads". started is a job whose
// environment none changes any more.
func (h pipedFixture) tellUploads(started any) {
	t := h.t
	t.Helper()
	h.tell("builds/create-build", pipelines+"/spread/builds", all, `{"commit":"HEAD","branch":"main","env":{"X":"build","Y":"build"}}`, http.StatusCreated)
	was := h.ask("jobs/get-job-env", orgJobs+fmt.Sprint(started)+"/env", "reads", http.StatusOK).raw
	tell := func(job int, kind, more string) {
		t.Helper()
		h.tellEvent("twin", kind, fmt.Sprintf(`{"organization":"acme","pipeline":"spread","build":1,"job":%d%s}`, job, more), http.StatusOK)
	}
	is := func(when string, want map[string]string) { // each job's X and Y, by its command
		t.Helper()
		for _, j := range jobsOf(t, h.ask("builds/get-build", pipelines+"/spread/builds/1", "reads", http.StatusOK).object(t)) {
			env, _ := h.ask("jobs/get-job-env", orgJobs+fmt.Sprint(j["id"])+"/env", "reads", http.StatusOK).object(t)["env"].(map[string]any)
			if got := fmt.Sprint(env["X"], " ", env["Y"]); got != want[fmt.Sprint(j["command"])] {
				t.Errorf("%s: %v has %s", when, j["command"], got)
			}
		}
	}
	is("at first", map[string]string{"up": "build build", "taken": "build build", "own": "step build"})
	tell(0, builddomain.JobAccepted{})
	tell(0, builddomain.JobStarted{})
	tell(1, builddomain.JobAccepted{})
	tell(0, "steps_uploaded", `,"definition":"{env: {X: one}, steps: [{command: first}]}"`)
	is("after an upload", map[string]string{"up": "build build", "taken": "one build", "own": "step build", "first": "one build"})
	tell(1, builddomain.JobStarted{})
	tell(0, "steps_uploaded", `,"definition":"{env: {X: two, Y: two}, steps: [{command: second, env: {Y: step}}]}"`)
	is("after another", map[string]string{"up": "build build", "taken": "one build", "own": "step two", "first": "two two", "second": "two step"})
	tell(0, "steps_uploaded", `,"definition":"[{command: third}]"`)
	is("after one with none", map[string]string{"up": "build build", "taken": "one build", "own": "step two", "first": "two two", "second": "two step", "third": "two two"})
	if is := h.ask("jobs/get-job-env", orgJobs+fmt.Sprint(started)+"/env", "reads", http.StatusOK).raw; is != was {
		t.Errorf("another build's job has another environment:\n%s\nit was\n%s", is, was)
	}
}

// accepting asks for a form of a thing, or a range of it.
func (h pipedFixture) accepting(accept, path, bytes string) answer {
	h.t.Helper()
	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodGet, h.url+path, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer reads")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if bytes != "" {
		req.Header.Set("Range", bytes)
	}
	return h.do(req)
}
