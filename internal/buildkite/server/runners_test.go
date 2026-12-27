package server_test

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// rule scripts a runner rule.
func (h pipedFixture) rule(body string) {
	h.t.Helper()
	if got := h.send(http.MethodPost, control.RunnersPath, "", body); got.status != http.StatusOK {
		h.t.Fatalf("%s: %d %s", body, got.status, got.raw)
	}
}

// held checks how many of the jobs that a rule has can't be started, and why.
func (h pipedFixture) held(why string, jobs int) {
	h.t.Helper()
	if got := h.send(http.MethodGet, control.RunnersPath, "", "").raw; strings.Count(got, `"held":`) < jobs || !strings.Contains(got, why) {
		h.t.Errorf("want %d held up as %s: %s", jobs, why, got)
	}
}

// ran is what the log says that runners did since an event, each a job's number, what, and
// when: seconds after madeAt.
func (h pipedFixture) ran(after int64) string {
	h.t.Helper()
	h.twin.Status()
	events := h.twin.EventsAfter(after)
	out := make([]string, 0, len(events))
	for _, ev := range events {
		var (
			job  *int
			what string
		)
		switch p := ev.Payload.(type) {
		case builddomain.JobAccepted:
			job, what = p.Job, "accepted"
		case builddomain.JobStarted:
			job, what = p.Job, "started"
		case builddomain.JobFinished:
			job, what = p.Job, fmt.Sprintf("ended %d", *p.ExitStatus)
			if p.SignalReason != "" {
				what += " " + p.SignalReason
			}
		default:
			continue
		}
		if name := builddomain.AgentName("acme", ev.Actor); name != "" {
			what += " by " + name
		}
		out = append(out, fmt.Sprintf("%d %s at %d", *job, what, int(ev.At.Sub(madeAt()).Seconds())))
	}
	return strings.Join(out, ", ")
}

// sameAgain loads the saved log into another twin, which has to go on as this one does.
func (h pipedFixture) sameAgain(later time.Duration) {
	h.t.Helper()
	save := func(f *fixture) string {
		h.t.Helper()
		return f.send(http.MethodGet, "/_twin/events", "", "").raw + f.send(http.MethodGet, control.RunnersPath, "", "").raw + f.send(http.MethodGet, "/_twin/status", "", "").raw
	}
	var log bytes.Buffer
	if err := h.twin.Save(&log); err != nil {
		h.t.Fatal(err)
	}
	clk, err := clock.NewManual(h.twin.ReadClock().Now)
	if err != nil {
		h.t.Fatal(err)
	}
	blobs, err := h.twin.Blobs()
	if err != nil {
		h.t.Fatal(err)
	}
	again := pipedFixture{fixture: loadWith(h.t, log.Bytes(), clk, blobs)}
	for _, when := range []string{"loaded", "and later"} {
		if was, is := save(h.fixture), save(again.fixture); is != was {
			h.t.Errorf("%s:\n%s\nwant\n%s", when, is, was)
		}
		h.advance(later)
		again.advance(later)
	}
}

// TestConsumerIsServedByARunnerRule is a backend that starts a build and waits for it, with
// nobody telling the twin what its agents do: a harness has set rules. The build's first job
// uploads the rest, its tests fail once and are retried by their step, and it leaves a log
// and an artifact (https://buildkite.com/docs/pipelines/configure/dynamic-pipelines).
func TestConsumerIsServedByARunnerRule(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Pipeline("Up", "Linux", repo, "steps: [{label: ':pipeline:', command: buildkite-agent pipeline upload}]")
	})
	start := func() map[string]any {
		t.Helper()
		b := h.tell("builds/create-build", pipelines+"/up/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated).object(t)
		if got := states(t, b); got != "scheduled scheduled" {
			t.Fatalf("as it is made: %s", got)
		}
		return b
	}
	poll := func(b map[string]any) map[string]any {
		t.Helper()
		return h.ask("builds/get-build", strings.TrimPrefix(fmt.Sprint(b["url"]), h.url), "reads", http.StatusOK).object(t)
	}
	first := start()
	h.advance(time.Hour)
	if got := states(t, poll(first)); got != "scheduled scheduled" {
		t.Fatalf("with no rule: %s", got)
	}

	h.rule(`{"name":":pipeline:","run_for":10,"outcome":{"exit_status":0,"log":"--- Uploading\n","uploads":[{"definition":` +
		`"steps: [{command: make test, key: test, retry: {automatic: {exit_status: 1}}}, wait, {command: make deploy, key: deploy}]"}]}}`)
	h.rule(`{"name":"test","labels":["retry=0"],"start_after":5,"run_for":60,"outcome":{"exit_status":1,"log":"FAIL TestClock\n"}}`)
	h.rule(`{"start_after":5,"run_for":60,"outcome":{"exit_status":0,"log":"--- Fine\nok\n","artifacts":[{"path":"log/junit.xml","mime_type":"text/xml","content":"<testsuite/>"}]}}`)
	second := start() // and the first, which waited, is taken too
	for _, c := range []struct {
		after time.Duration
		want  string
	}{
		{0, "running running"},
		{10 * time.Second, "running passed scheduled waiting waiting"},
		{5 * time.Second, "running passed running waiting waiting"},
		{time.Minute, "running passed scheduled waiting waiting"}, // its retry
		{5*time.Second + time.Minute, "running passed passed passed scheduled"},
		{5*time.Second + time.Minute, "passed passed passed passed passed"},
	} {
		h.advance(c.after)
		for _, b := range []map[string]any{first, second} {
			if got := states(t, poll(b)); got != c.want {
				t.Fatalf("%s later: %s, want %s", c.after, got, c.want)
			}
		}
	}
	b := poll(second)
	list := jobsOf(t, h.ask("builds/get-build", strings.TrimPrefix(fmt.Sprint(b["url"]), h.url)+"?include_retried_jobs=true", "reads", http.StatusOK).object(t))
	if b["failing_at"] != nil || len(list) != 5 || list[1]["exit_status"] != 1.0 || list[1]["retry_type"] != "automatic" || list[2]["retries_count"] != 1.0 {
		t.Errorf("its tests: %v and %v", list[1], list[2])
	}
	var logs strings.Builder
	for _, j := range list {
		if j["type"] == "script" {
			fmt.Fprint(&logs, h.ask("jobs/get-job-log", orgJobs+fmt.Sprint(j["id"])+"/log", "reads", http.StatusOK).object(t)["content"])
		}
		if agent, there := j["agent"]; there && j["type"] == "script" {
			t.Errorf("nobody said which agent, and it is %v", agent)
		}
	}
	if logs.String() != "--- Uploading\nFAIL TestClock\n--- Fine\nok\n--- Fine\nok\n" {
		t.Errorf("their logs: %q", logs.String())
	}
	files := h.ask("artifacts/list-artifacts-for-build", strings.TrimPrefix(fmt.Sprint(b["url"]), h.url)+"/artifacts", "reads", http.StatusOK).list(t)
	if len(files) != 2 || files[0]["path"] != "log/junit.xml" || files[0]["job_id"] != list[2]["id"] || files[0]["file_size"] != 12.0 {
		t.Errorf("its artifacts: %v", files)
	}
	if got := h.send(http.MethodGet, control.RunnersPath, "", "").raw; strings.Count(got, `"matched":2,"fired":2}`) != 2 || !strings.Contains(got, `"content":"\u003ctestsuite/\u003e"}]},"matched":7,"fired":4}]}`) {
		t.Errorf("what the rules did: %s", got)
	}
	h.sameAgain(time.Hour)
}

// TestRulesStopTheirJobs: a job that is cancelled as it runs, alone or with its build, ends
// at that second, and so does one that times out, whatever its rule had for later. A runner
// that was lost says nothing.
func TestRulesStopTheirJobs(t *testing.T) {
	t.Parallel()
	const stopping = "steps: [{command: a, key: a}, {command: b, key: b, timeout_in_minutes: 1, retry: {automatic: {signal_reason: cancel, limit: 1}}}, {command: c, key: c}, {command: d, key: d, timeout_in_minutes: 1}, {command: e, key: e}]"
	h, at := builtOf(t, stopping)
	last := h.twin.Status().Seq
	h.rule(`{"name":"b","labels":["retry=0"],"start_after":1,"run_for":3600,"outcome":{"exit_status":0,"log":"never"}}`)
	h.rule(`{"name":"b","start_after":1,"run_for":60,"outcome":{"exit_status":0}}`) // as long as it may
	h.rule(`{"name":"d","start_after":1}`)
	h.rule(`{"name":"e","start_after":7200,"run_for":60,"outcome":{"exit_status":0}}`)
	h.rule(`{"start_after":1,"run_for":3600,"outcome":{"exit_status":0,"uploads":[{"definition":"[{command: x}]"}]}}`)
	list := jobsOf(t, h.build(at))
	cancel := func(i int) any {
		t.Helper()
		return h.ask("jobs/cancel-job", orgJobs+fmt.Sprint(list[i]["id"])+"/cancel", all, http.StatusOK).object(t)["state"]
	}
	h.advance(11 * time.Second)
	if got := cancel(0); got != "canceling" { // in the answer; it ends right after it
		t.Errorf("cancelled as it runs: %v", got)
	}
	if got := cancel(4); got != "canceled" {
		t.Errorf("cancelled before: %v", got)
	}
	h.advance(10 * time.Minute)
	if got := states(t, h.build(at)); got != "failing canceled passed running timed_out canceled" {
		t.Errorf("%s", got)
	}
	h.ask("builds/cancel-build", at+"/cancel", all, http.StatusOK)
	if got := states(t, h.build(at)); got != "canceled canceled passed canceled timed_out canceled" {
		t.Errorf("%s", got)
	}
	if got, want := h.ran(last), "0 accepted at 1, 0 started at 1, 1 accepted at 1, 1 started at 1, 2 accepted at 1, 2 started at 1, 3 accepted at 1, 3 started at 1, "+
		"0 ended -1 cancel at 11, 1 ended -1 cancel at 61, 5 accepted at 62, 5 started at 62, 3 ended -1 cancel at 71, 5 ended 0 at 122, 2 ended -1 cancel at 611"; got != want {
		t.Errorf("the log has\n%s\nwant\n%s", got, want)
	}
	if left := h.ask("jobs/get-job-log", orgJobs+fmt.Sprint(list[0]["id"])+"/log", "reads", http.StatusOK).object(t)["content"]; left != "" {
		t.Errorf("a stopped job's log: %q", left)
	}
	h.sameAgain(24 * time.Hour)
}

// TestRulesAndAgents: a rule that names agents gives each job to one that is connected and
// could take it, and it waits for one. Jobs go by "1. Job priority … 2. Date and time
// scheduled … 3. Upload order", and of the agents that could take one first those with the
// highest priority, and then who "most recently completed jobs successfully".
func TestRulesAndAgents(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: a}, {command: b, priority: 2}, {command: c, agents: {queue: big}}, {command: d, priority: -1}, {command: e, agents: {os: mac}}]")
	last := h.twin.Status().Seq
	agent := func(name, more string) {
		t.Helper()
		h.tellEvent("twin", "agent_connected", `{"organization":"acme","cluster":"Linux","name":"`+name+`"`+more+`}`, http.StatusOK)
	}
	does := func(want string) {
		t.Helper()
		if got := h.ran(last); got != want {
			t.Errorf("the log has\n%s\nwant\n%s", got, want)
		}
		last = h.twin.Status().Seq
	}
	h.rule(`{"runner":"ci-*","run_for":10,"outcome":{"exit_status":0}}`)
	agent("other", "")
	h.advance(5 * time.Second)
	does("") // nobody by the name
	h.held(`no agent \"ci-*\" that could take it is connected and free`, 5)
	agent("ci-1", "")
	does("1 accepted by ci-1 at 5, 1 started by ci-1 at 5")                                // the highest first, however long the others waited
	if got := jobsOf(t, h.build(at))[1]["agent"].(map[string]any)["name"]; got != "ci-1" { //nolint:forcetypeassert // or it fails
		t.Errorf("it is with %v", got)
	}
	h.advance(5 * time.Second)
	agent("ci-2", `,"priority":-7`)
	does("0 accepted by ci-2 at 10, 0 started by ci-2 at 10")
	h.advance(5 * time.Second)
	does("1 ended 0 by ci-1 at 15, 3 accepted by ci-1 at 15, 3 started by ci-1 at 15")
	h.advance(time.Hour)
	does("0 ended 0 by ci-2 at 20, 3 ended 0 by ci-1 at 25") // c and e are for none of them

	// Of two that are idle, one with a priority, even less than 0, before one with none; then the
	// last to do well.
	make1 := func() {
		t.Helper()
		h.tell("builds/create-build", pipelines+"/first/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	}
	make1()
	does("0 accepted by ci-2 at 3615, 0 started by ci-2 at 3615")
	agent("ci-3", "")
	make1() // ci-3 has done nothing yet
	does("0 accepted by ci-1 at 3615, 0 started by ci-1 at 3615")
	h.advance(time.Minute)

	// A paused agent takes nothing until its pause is over, and then at once. One that is told to
	// stop finishes what it has.
	last = h.twin.Status().Seq
	ids := map[string]string{}
	for _, a := range h.ask("agents/list-agents", agents, "reads", http.StatusOK).list(t) {
		ids[fmt.Sprint(a["name"])] = fmt.Sprint(a["id"])
	}
	put := func(name, what, body string) {
		t.Helper()
		h.tell("agents/"+what+"-agent", agents+"/"+ids[name]+"/"+what, all, body, http.StatusNoContent)
	}
	put("ci-2", "pause", `{"timeout_in_minutes":1}`)
	put("ci-3", "stop", `{"force":false}`)
	make1()
	put("ci-1", "stop", `{"force":false}`)
	make1()
	h.advance(59 * time.Second)
	h.held("every agent that could take it is paused until 2026-01-01T02:02:33Z", 1)
	does("0 accepted by ci-1 at 3675, 0 started by ci-1 at 3675, 0 ended 0 by ci-1 at 3685")
	h.advance(time.Second)
	does("0 accepted by ci-2 at 3735, 0 started by ci-2 at 3735")
	put("ci-2", "stop", "") // forced: "the job and the build will be canceled"
	does("0 ended -1 cancel by ci-2 at 3735")

	// A lost agent's job is over, and its rule says no more of it.
	agent("ci-4", "")
	make1()
	h.advance(time.Second)
	h.tellEvent("twin", "agent_lost", `{"organization":"acme","agent":"ci-4"}`, http.StatusOK)
	h.advance(time.Minute)
	does("0 accepted by ci-4 at 3735, 0 started by ci-4 at 3735")
	h.sameAgain(time.Hour)
}

// TestRulesAndAPausedQueue: "Jobs already dispatched to agents in the queue before pausing
// will continue to run. New jobs that target the paused queue will wait until the queue is
// resumed", and then go by their priority.
func TestRulesAndAPausedQueue(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: a}, {command: b, priority: 1, depends_on: []}, wait, {command: c}, {command: d, priority: 1}]")
	last := h.twin.Status().Seq
	h.rule(`{"run_for":10,"outcome":{"exit_status":0}}`)
	h.advance(5 * time.Second)
	job := jobsOf(t, h.build(at))[0]
	queue := fmt.Sprintf("/v2/organizations/acme/clusters/%v/queues/%v", job["cluster_id"], job["cluster_queue_id"])
	h.ask("queues/pause-queue", queue+"/pause_dispatch", all, http.StatusOK)
	h.advance(time.Hour)
	h.held(`dispatch of queue \"small\" is paused`, 2)
	h.ask("queues/resume-queue", queue+"/resume_dispatch", all, http.StatusOK)
	h.advance(time.Hour)
	if got, want := h.ran(last), "1 accepted at 0, 1 started at 0, 0 accepted at 0, 0 started at 0, 1 ended 0 at 10, 0 ended 0 at 10, "+
		"4 accepted at 3605, 4 started at 3605, 3 accepted at 3605, 3 started at 3605, 4 ended 0 at 3615, 3 ended 0 at 3615"; got != want {
		t.Errorf("the log has\n%s\nwant\n%s", got, want)
	}
	h.sameAgain(time.Hour)
}

// TestRetriesGoToAnAgent: "Buildkite Pipelines will (by default) retry the job on the agent
// that has most recently finished a job", however it did, and to another from a queue that
// prefers a different one, "if they're available".
func TestRetriesGoToAnAgent(t *testing.T) {
	t.Parallel()
	for affinity, want := range map[pipedomain.Affinity]string{pipedomain.PreferWarmest: "ci-2 ci-2 ci-2", pipedomain.PreferDifferent: "ci-2 ci-1 ci-2"} {
		h := built(t, func(w *story.World, acme *story.Organization) {
			w.Do(alice, pipedomain.QueueCreated{Organization: "acme", Cluster: "Linux", Key: "own", RetryAgentAffinity: affinity})
			acme.Agent("ci-1", "Linux", "queue=own").Agent("ci-2", "Linux", "queue=own").
				Pipeline("P", "Linux", repo, "steps: [{command: a, agents: {queue: own}, retry: {automatic: {limit: 2}}}]")
			acme.Build("p", "main", "HEAD", "ci-2 did well").By("ci-2").Run(0, 0)
		})
		last := h.twin.Status().Seq
		h.rule(`{"runner":"*","run_for":10,"outcome":{"exit_status":1}}`)
		h.tell("builds/create-build", pipelines+"/p/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
		h.advance(time.Minute)
		h.twin.Status()
		var by []string
		for _, ev := range h.twin.EventsAfter(last) {
			if ev.Type() == builddomain.TypeJobAccepted {
				by = append(by, builddomain.AgentName("acme", ev.Actor))
			}
		}
		if got := strings.Join(by, " "); got != want {
			t.Errorf("%s: %s, want %s", affinity, got, want)
		}
	}
}

// TestJobsThatNeverRan end from having been taken, as their reason says.
func TestJobsThatNeverRan(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: a, retry: {automatic: {signal_reason: agent_refused, exit_status: -1, limit: 1}}}]")
	last := h.twin.Status().Seq
	h.rule(`{"times":1,"run_for":5,"outcome":{"exit_status":-1,"signal_reason":"agent_refused"}}`)
	h.rule(`{"run_for":5,"outcome":{"exit_status":0}}`)
	h.advance(time.Minute)
	if got := h.ran(last); got != "0 accepted at 0, 0 ended -1 agent_refused at 5, 1 accepted at 5, 1 started at 5, 1 ended 0 at 10" {
		t.Errorf("the log has %s", got)
	}
	if first := jobsOf(t, h.build(at+"?include_retried_jobs=true"))[0]; first["started_at"] != nil || first["state"] != "failed" {
		t.Errorf("it is %v, started at %v", first["state"], first["started_at"])
	}
}

// TestRulesOvertaken: who takes a job before its rule does has it, and a job that goes, with
// an upload or its pipeline, is no rule's to count.
func TestRulesOvertaken(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: up, key: up}, {command: mine, key: mine}, {command: gone, key: gone}]")
	h.rule(`{"name":"up","run_for":5,"outcome":{"exit_status":0,"uploads":[{"definition":"[{command: new, key: gone}]","replace":true}]}}`)
	h.rule(`{"name":"mine","start_after":3,"run_for":5,"outcome":{"exit_status":0}}`)
	h.rule(`{"name":"gone","start_after":60,"run_for":5,"outcome":{"exit_status":0}}`)
	h.does(1, "accepted")
	h.advance(4 * time.Second) // by when its rule would have begun it
	h.does(1, "started")
	h.advance(time.Minute)
	if got := states(t, h.build(at)); got != "running passed scheduled running" {
		t.Errorf("%s", got)
	}
	h.advance(time.Minute)
	if got := states(t, h.build(at)); got != "running passed passed running" {
		t.Errorf("%s", got)
	}
	h.does(1, "exit 3")

	// Of a deleted pipeline nothing is left for a later rule.
	h.tell("builds/create-build", pipelines+"/first/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.ask("builds/cancel-build", pipelines+"/first/builds/1/cancel", all, http.StatusOK)
	h.ask("pipelines/delete-pipeline", pipelines+"/first", all, http.StatusNoContent)
	h.rule(`{"times":1}`)
	if got := h.send(http.MethodGet, control.RunnersPath, "", "").raw; !strings.HasSuffix(got, `"times":1,"matched":0,"fired":0}]}`) {
		t.Errorf("%s", got)
	}
	h.sameAgain(time.Hour)
}

// TestAnUploadThatCantBe fails its job, which says why in its log, as a script does that
// stops when `buildkite-agent pipeline upload` exits non-zero.
func TestAnUploadThatCantBe(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: up, key: up}, {command: b, key: b}]")
	h.rule(`{"name":"up","run_for":5,"outcome":{"exit_status":0,"log":"--- Up\n","uploads":[{"definition":"[{command: new}]"},{"definition":"[{command: b, key: b}]"}]}}`)
	h.advance(time.Minute)
	b := h.build(at)
	if got := states(t, b); got != "failing failed scheduled scheduled" { // the first was taken
		t.Errorf("%s", got)
	}
	log := fmt.Sprint(h.ask("jobs/get-job-log", orgJobs+fmt.Sprint(jobsOf(t, b)[0]["id"])+"/log", "reads", http.StatusOK).object(t)["content"])
	if !strings.HasPrefix(log, "--- Up\nThe runner rule's job could not upload: ") || !strings.Contains(log, `The key "b" has already been used by another step in this build`) {
		t.Errorf("its log: %q", log)
	}
}

// TestRulesThatCantBe are refused as they are scripted, and not as a job ends.
func TestRulesThatCantBe(t *testing.T) {
	t.Parallel()
	h, _ := builtOf(t, "steps: [{command: a}]")
	for _, c := range []struct {
		outcome string
		status  int
		mention string
	}{
		{`{}`, 422, "exit_status, from -1 to 255"},
		{`{"exit_status":256}`, 422, "exit_status, from -1 to 255"},
		{`{"exit_status":1,"signal_reason":"tired"}`, 422, `signal_reason \"tired\"`},
		{`{"exit_code":0}`, 400, `such as {\"name\"`},
		{`{"exit_status":0,"uploads":[{"definition":"steps: []"},{"definition":"steps: [{trigger: x}]"}]}`, 422, "uploads[1]: "},
		{`{"exit_status":0,"uploads":[{"steps":[]}]}`, 400, "unknown field"},
		{`{"exit_status":0,"artifacts":[{"path":"../x","mime_type":"a/b","content":"x"}]}`, 422, `artifact \"../x\"`},
		{`{"exit_status":0,"artifacts":[{"path":"x","mime_type":"a/b"}]}`, 422, "artifacts[0] has no content"},
		{`{"exit_status":-1,"signal_reason":"agent_refused","uploads":[{"definition":"[wait]"}]}`, 422, "never ran"},
		{`{"exit_status":0,"log":"` + strings.Repeat("x", blob.InlineMax+1) + `"}`, 422, "are put at /_twin/blobs/{digest} first"},
	} {
		got := h.send(http.MethodPost, control.RunnersPath, "", `{"run_for":1,"outcome":`+c.outcome+`}`)
		if got.status != c.status || !strings.Contains(got.raw, c.mention) {
			t.Errorf("%.100s: %d %.300s", c.outcome, got.status, got.raw)
		}
	}
}

// TestARulesLargeLog is named by its digest, once put in the store, for every job of the
// rule. A load without it says so of the rule too.
func TestARulesLargeLog(t *testing.T) {
	t.Parallel()
	h, at := builtOf(t, "steps: [{command: a}, {command: b}]")
	text := strings.Repeat("a long log\n", 10000)
	sum := digest.FromString(text)
	rule := fmt.Sprintf(`{"run_for":60,"outcome":{"exit_status":0,"log":{"digest":%q,"size":%d}}}`, sum, len(text))
	if got := h.send(http.MethodPost, control.RunnersPath, "", rule); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.raw, string(sum)) {
		t.Errorf("before it is put: %d %s", got.status, got.raw)
	}
	if got := h.send(http.MethodPut, "/_twin/blobs/"+string(sum), "", text); got.status != http.StatusCreated {
		t.Fatalf("%d %s", got.status, got.raw)
	}
	h.rule(rule)
	var saved bytes.Buffer
	if err := h.twin.Save(&saved); err != nil {
		t.Fatal(err)
	}
	if _, err := twin.New(twin.Config{Clock: manual(t), Rand: rng.New(1), Seed: &saved, Blobs: store(t)}); !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), string(sum)) {
		t.Errorf("loaded without it: %v", err)
	}
	h.advance(time.Minute)
	for _, j := range jobsOf(t, h.build(at)) {
		if got := h.accepting("text/plain", orgJobs+fmt.Sprint(j["id"])+"/log", ""); got.raw != text {
			t.Errorf("%v: %d %d bytes", j["command"], got.status, len(got.raw))
		}
	}
	h.sameAgain(time.Hour)
}

// served is a twin with a pipeline called P, on a clock, with no connection between it and
// who asks (through).
func served(t *testing.T, clk *clock.Clock) http.Handler {
	t.Helper()
	w := base().Do(alice, orgdomain.APITokenIssued{Token: all, User: alice, Organization: "acme", Description: "All", Scopes: orgdomain.Scopes()})
	w.TheOrganization("acme", alice).Cluster("Linux", "small").Pipeline("P", "Linux", repo, "steps: [{command: a}]")
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed), Blobs: store(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	h, err := server.New(tw, "")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func through(t *testing.T, h http.Handler, method, path, body string) map[string]any {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+all)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code >= http.StatusBadRequest {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	return answer{raw: w.Body.String()}.object(t)
}

// TestRulesOnOtherClocks: on a step clock, the command's default, the answer that a write
// gets is of the write, and what a rule has due by then comes after it. On a wall clock it
// all happens as somebody polls, each thing at its own second.
func TestRulesOnOtherClocks(t *testing.T) {
	t.Parallel()
	const one = `{"start_after":1,"run_for":10,"outcome":{"exit_status":0}}`
	t.Run("step", func(t *testing.T) {
		t.Parallel()
		clk, err := clock.NewStep(madeAt(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		h := served(t, clk)
		through(t, h, http.MethodPost, control.RunnersPath, one)
		b := through(t, h, http.MethodPost, pipelines+"/p/builds", `{"commit":"HEAD","branch":"main"}`)
		if got := states(t, b); got != "scheduled scheduled" {
			t.Errorf("as it is made: %s", got)
		}
		if got := states(t, through(t, h, http.MethodGet, pipelines+"/p/builds/1", "")); got != "running running" {
			t.Errorf("a second later: %s", got)
		}
	})
	t.Run("wall", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			began := time.Now() //nolint:forbidigo // the bubble's
			h := served(t, clock.NewWallFrom(func() time.Time {
				return madeAt().Add(time.Since(began)) //nolint:forbidigo // the bubble's
			}))
			through(t, h, http.MethodPost, control.RunnersPath, one)
			through(t, h, http.MethodPost, pipelines+"/p/builds", `{"commit":"HEAD","branch":"main"}`)
			time.Sleep(time.Minute) //nolint:forbidigo // the bubble's
			b := through(t, h, http.MethodGet, pipelines+"/p/builds/1", "")
			if got := states(t, b); got != "passed passed" || b["started_at"] != "2026-01-01T01:00:19.000Z" || b["finished_at"] != "2026-01-01T01:00:29.000Z" {
				t.Errorf("a minute later: %s, from %v to %v", got, b["started_at"], b["finished_at"])
			}
		})
	})
}

// TestRulesAreHeardOf: a webhook hears of jobs that a rule runs as of any, once each and in
// the log's order, and on a wall clock with nobody asking for anything.
func TestRulesAreHeardOf(t *testing.T) {
	t.Parallel()
	const rule = `{"start_after":1,"run_for":1,"outcome":{"exit_status":0,"log":"ok\n"}}`
	t.Run("manual", func(t *testing.T) {
		t.Parallel()
		h, bot := hearing(t), receive(t)
		h.hook(allEvents(bot.url), "")
		h.rule(rule)
		h.tell("builds/create-build", pipelines+"/gated/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
		h.advance(time.Hour)
		h.deliver()
		if got := events(bot.heard()); got != "ping build.scheduled(scheduled) job.scheduled(test) job.started(test) build.running(running) job.finished(test) build.finished(passed, blocked)" {
			t.Errorf("heard %s", got)
		}
		h.unblocks("gated", 1)
		h.advance(time.Hour)
		h.deliver()
		if got := events(bot.heard()); got != "job.activated(gate) build.running(running) job.scheduled(deploy) job.started(deploy) job.finished(deploy) build.finished(passed)" {
			t.Errorf("heard then %s", got)
		}
		h.sameAgain(time.Hour)
	})
	t.Run("wall", func(t *testing.T) {
		t.Parallel()
		w := base().Do(alice, orgdomain.APITokenIssued{Token: all, User: alice, Organization: "acme", Description: "All", Scopes: orgdomain.Scopes()})
		w.TheOrganization("acme", alice).Cluster("Linux", "small").Pipeline("Bare", "Linux", repo, "steps: [{command: a, key: a}]")
		h := pipedFixture{fixture: serve(t, w, clock.NewWall())}
		bot, over := receive(t), make(chan struct{})
		bot.answer = func(_ http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Buildkite-Event") == "build.finished" {
				close(over)
			}
		}
		go func() { _ = h.twin.KeepDelivering(t.Context()) }()
		h.hook(allEvents(bot.url), "")
		h.rule(rule)
		h.tell("builds/create-build", pipelines+"/bare/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
		select {
		case <-over: // in two seconds, and nobody has asked for anything since
		case <-t.Context().Done():
		}
		if got := events(bot.heard()); got != "ping build.scheduled(scheduled) job.scheduled(a) job.started(a) build.running(running) job.finished(a) build.finished(passed)" {
			t.Errorf("heard %s", got)
		}
	})
}
