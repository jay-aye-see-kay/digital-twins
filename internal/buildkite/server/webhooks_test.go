package server_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const services = "/v2/organizations/acme/services"

// receiver is a backend that hears webhooks.
type receiver struct {
	t   *testing.T
	url string

	mu     sync.Mutex
	got    []received
	answer http.HandlerFunc // 200 if it is nil
}

type received struct {
	header http.Header
	raw    string
	body   map[string]any
}

func receive(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{t: t}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	r.url = srv.URL + "/hook"
	return r
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	raw, err := io.ReadAll(req.Body)
	if err != nil {
		r.t.Error(err)
	}
	got := received{header: req.Header, raw: string(raw)}
	if err := json.Unmarshal(raw, &got.body); err != nil {
		r.t.Errorf("%v in %s", err, raw)
	}
	if req.Method != http.MethodPost || req.URL.Path != "/hook" || got.header.Get("Content-Type") != "application/json" || got.header.Get("X-Buildkite-Event") != got.body["event"] {
		r.t.Errorf("%s %s with %v: %s", req.Method, req.URL, req.Header, raw)
	}
	r.mu.Lock()
	r.got = append(r.got, got)
	answer := r.answer
	r.mu.Unlock()
	if answer != nil {
		answer(w, req)
	}
}

// heard is what came since the last time.
func (r *receiver) heard() []received {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.got
	r.got = nil
	return out
}

// events are their names, with a job's step key and the state of the build.
func events(all []received) string {
	out := make([]string, len(all))
	for i, one := range all {
		out[i] = fmt.Sprint(one.body["event"])
		if job, ok := one.body["job"].(map[string]any); ok {
			out[i] += fmt.Sprintf("(%v)", job["step_key"])
		} else if build, ok := one.body["build"].(map[string]any); ok {
			if out[i] += fmt.Sprintf("(%v", build["state"]); build["blocked"] == true {
				out[i] += ", blocked"
			}
			out[i] += ")"
		}
	}
	return strings.Join(out, " ")
}

// deliver sends what is due, and gives how things stand.
func (f *fixture) deliver() map[string]any {
	f.t.Helper()
	got := f.send(http.MethodPost, "/_twin/webhooks/deliver", "", "")
	if got.status != http.StatusOK {
		f.t.Fatalf("deliver: %d %s", got.status, got.raw)
	}
	return got.object(f.t)
}

func (f *fixture) event(actor, kind, payload string) answer {
	f.t.Helper()
	return f.send(http.MethodPost, "/_twin/events", "", fmt.Sprintf(`{"actor":%q,"type":%q,"payload":%s}`, actor, kind, payload))
}

// hook makes a webhook over the API, with settings and what else its body has, and gives
// its UUID.
func (h pipedFixture) hook(settings, more string) string {
	h.t.Helper()
	got := h.tell("notification-services/create-notification-service", services, all, `{"provider":"webhook","settings":`+settings+more+`}`, http.StatusCreated).object(h.t)
	return fmt.Sprint(got["id"])
}

func allEvents(url string) string {
	names, _ := json.Marshal(hookdomain.Events()) //nolint:errchkjson // texts always do
	return `{"url":"` + url + `","token":"xxx-yyy-zzz","events":` + string(names) + `}`
}

// hearing is built, whose pipeline Gated has two jobs with a block between, on a step
// clock.
func hearing(t *testing.T) pipedFixture {
	t.Helper()
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Pipeline("Gated", "Linux", repo, "steps: [{command: test, key: test}, {block: Deploy?, key: gate}, {command: deploy, key: deploy, agents: {queue: big}}]").
			Pipeline("Gates", "Linux", repo, "steps: [{block: One, key: one}, {block: Two, key: two, blocked_state: failed}]")
	})
	return h
}

// TestConsumerHearsItsBuilds: a backend adds a webhook, is told that it did, and hears a
// build of two jobs with a block between: each event once, in the order of the log, with
// the bodies that REST has.
func TestConsumerHearsItsBuilds(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	h, bot := hearing(t), receive(t)
	id := h.hook(allEvents(bot.url), "")

	// Nothing is sent until it is asked for, on this clock, and nobody has waited for it.
	if early := bot.heard(); len(early) > 0 {
		t.Errorf("before it is asked for: %s", events(early))
	}
	h.deliver()
	ping := bot.heard()
	if len(ping) != 1 || ping[0].header.Get("X-Buildkite-Token") != "xxx-yyy-zzz" || ping[0].header["X-Buildkite-Signature"] != nil {
		t.Fatalf("the ping: %+v", ping)
	}
	acme := h.ask("organizations/get-organization", "/v2/organizations/acme", all, http.StatusOK).object(t)
	me := h.ask("user/get-current-user", "/v2/user", all, http.StatusOK).object(t)
	sender := map[string]any{"id": me["id"], "name": "Alice"}
	if want := (map[string]any{
		"event": "ping", "service": map[string]any{"id": id, "provider": "webhook", "settings": map[string]any{"url": bot.url}}, "organization": acme, "sender": sender,
	}); !reflect.DeepEqual(ping[0].body, want) {
		t.Errorf("the ping is\n%v\nwant\n%v", ping[0].body, want)
	}

	const gated = pipelines + "/gated/builds"
	h.tell("builds/create-build", gated, all, `{"commit":"HEAD","branch":"main","message":"<Ship> it"}`, http.StatusCreated)
	do := func(kind string, job int, more, want string) {
		t.Helper()
		if got := h.event("twin", kind, fmt.Sprintf(`{"organization":"acme","pipeline":"gated","build":1,"job":%d%s}`, job, more)); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", kind, got.status, got.raw)
		}
		done := h.deliver()
		if done["settled"] != true || len(done["withheld"].([]any)) > 0 { //nolint:forcetypeassert // or it fails
			t.Errorf("%s: %v", kind, done)
		}
		heard := bot.heard()
		if got := events(heard); got != want {
			t.Errorf("%s of job %d: heard %s, want %s", kind, job, got, want)
		}
		for _, one := range heard {
			h.isWhatRESTHas(one, gated+"/1", sender)
		}
	}
	h.deliver()
	if got := events(bot.heard()); got != "build.scheduled(scheduled) job.scheduled(test)" {
		t.Errorf("a new build: %s", got)
	}
	do("job_accepted", 0, "", "")
	do("job_started", 0, "", "job.started(test) build.running(running)")
	do("job_finished", 0, `,"exit_status":0`, "job.finished(test) build.finished(passed, blocked)")
	h.unblocks("gated", 1)
	h.deliver()
	if got := events(bot.heard()); got != "job.activated(gate) build.running(running) job.scheduled(deploy)" {
		t.Errorf("opened: %s", got)
	}
	do("job_accepted", 2, "", "")
	do("job_started", 2, "", "job.started(deploy)")
	do("job_finished", 2, `,"exit_status":0`, "job.finished(deploy) build.finished(passed)")
}

// unblocks opens a block of a pipeline's first build.
func (h pipedFixture) unblocks(pipeline string, job int) {
	h.t.Helper()
	if got := h.event(alice, "job_unblocked", fmt.Sprintf(`{"organization":"acme","pipeline":%q,"build":1,"job":%d}`, pipeline, job)); got.status != http.StatusOK {
		h.t.Fatalf("opening job %d of %s: %d %s", job, pipeline, got.status, got.raw)
	}
}

// isWhatRESTHas holds a webhook about a build against what the API answers now: its job,
// its build without jobs or pipeline, and its pipeline without where its own webhook is.
func (h pipedFixture) isWhatRESTHas(one received, build string, sender map[string]any) {
	h.t.Helper()
	want := h.ask("builds/get-build", build+"?exclude_jobs=true&exclude_pipeline=true", all, http.StatusOK).object(h.t)
	delete(want, "job_state_counts")
	if !reflect.DeepEqual(one.body["build"], any(want)) {
		h.t.Errorf("%v: its build is\n%v\nand REST's\n%v", one.body["event"], one.body["build"], want)
	}
	pipeline := h.ask("pipelines/get-pipeline", strings.SplitN(build, "/builds", 2)[0], "all", http.StatusOK).object(h.t)
	if provider, _ := pipeline["provider"].(map[string]any); provider["webhook_url"] == "" {
		h.t.Error("REST hides a webhook's address from who may write")
	} else {
		provider["webhook_url"] = ""
	}
	if !reflect.DeepEqual(one.body["pipeline"], any(pipeline)) {
		h.t.Errorf("%v: its pipeline is\n%v\nand REST's\n%v", one.body["event"], one.body["pipeline"], pipeline)
	}
	keys := []string{"build", "event", "pipeline", "sender"}
	if job, ok := one.body["job"].(map[string]any); ok {
		keys = []string{"build", "event", "job", "pipeline", "sender"}
		if want := h.ask("jobs/get-job", fmt.Sprint("/v2/organizations/acme/jobs/", job["id"]), all, http.StatusOK).object(h.t); !reflect.DeepEqual(job, want) {
			h.t.Errorf("%v: its job is\n%v\nand REST's\n%v", one.body["event"], job, want)
		}
	}
	if got := keysOf(one.body); !slices.Equal(got, keys) || !reflect.DeepEqual(one.body["sender"], any(sender)) {
		h.t.Errorf("%v has %v, sent by %v", one.body["event"], got, one.body["sender"])
	}
}

func keysOf(o map[string]any) []string {
	out := make([]string, 0, len(o))
	for k := range o {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// TestTwoBlocksInARow: a build that goes from one block to the next was blocked before and
// is blocked after, and is told of again.
func TestTwoBlocksInARow(t *testing.T) {
	t.Parallel()
	h, bot := hearing(t), receive(t)
	h.hook(allEvents(bot.url), "")
	h.tell("builds/create-build", pipelines+"/gates/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.deliver()
	if got := events(bot.heard()); got != "ping build.scheduled(passed, blocked) build.finished(passed, blocked)" {
		t.Errorf("at the first block: %s", got)
	}
	h.unblocks("gates", 0)
	h.deliver()
	if got := events(bot.heard()); got != "job.activated(one) build.finished(failed, blocked)" {
		t.Errorf("at the second: %s", got)
	}
	h.unblocks("gates", 1)
	h.deliver()
	if got := events(bot.heard()); got != "job.activated(two) build.finished(passed)" {
		t.Errorf("after it: %s", got)
	}
}

// valid is the page's example of checking a signature, line by line:
//
//	parts = header.split(",").map { |kv| kv.split("=", 2).map(&:strip) }.to_h
//	expected = OpenSSL::HMAC.hexdigest("sha256", secret, "#{timestamp}.#{webhook_request_body}")
func valid(body, header, secret string) (timestamp string, ok bool) {
	parts := map[string]string{}
	for kv := range strings.SplitSeq(header, ",") {
		k, v, _ := strings.Cut(kv, "=")
		parts[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts["timestamp"] + "." + body))
	return parts["timestamp"], hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(parts["signature"]))
}

// TestSignature: a webhook that signs has a signature in place of its token, over the time
// it is sent, "not the time when the underlying event occurred".
func TestSignature(t *testing.T) {
	t.Parallel()
	h, bot := hearing(t), receive(t)
	h.hook(strings.TrimSuffix(allEvents(bot.url), "}")+`,"token_mode":"signature"}`, "")
	h.send(http.MethodPost, "/_twin/clock", "", `{"advance":"3h"}`)
	before := h.send(http.MethodGet, "/_twin/webhooks", "", "").raw
	h.deliver()
	heard := bot.heard()
	if len(heard) != 1 || heard[0].header["X-Buildkite-Token"] != nil {
		t.Fatalf("%+v", heard)
	}
	sent := heard[0].header.Get("X-Buildkite-Signature")
	at, ok := valid(heard[0].raw, sent, "xxx-yyy-zzz")
	if want := strconv.FormatInt(newYear().Add(4*time.Hour+18*time.Second).Unix(), 10); !ok || at != want {
		t.Errorf("signed %s: valid %t, and it was sent at %s", sent, ok, want)
	}
	if _, ok := valid(heard[0].raw+" ", sent, "xxx-yyy-zzz"); ok {
		t.Error("it is valid for another body")
	}
	if _, ok := valid(heard[0].raw, strings.Replace(sent, "timestamp=1", "timestamp=2", 1), "xxx-yyy-zzz"); ok {
		t.Error("it is valid for another time")
	}
	// The control plane shows it once there is one.
	after := h.send(http.MethodGet, "/_twin/webhooks", "", "").raw
	if strings.Contains(before, "signature=") || !strings.Contains(after, sent) || strings.Contains(after, "xxx-yyy-zzz") {
		t.Errorf("before:\n%s\nafter:\n%s", before, after)
	}
}

// TestFailures: one that is answered with a 500, one that nobody answers and one whose
// target isn't allowed are recorded, each once, and never sent again. What came of them
// is in the saved log, which sends nothing when it is loaded.
func TestFailures(t *testing.T) {
	t.Parallel()
	h, bot := hearing(t), receive(t)
	bot.answer = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Why", "tired")
		http.Error(w, "out of order", http.StatusInternalServerError)
	}
	h.hook(allEvents(bot.url), "")
	h.hook(`{"url":"http://127.0.0.1:1/","token":"t","events":["ping"]}`, "")
	done := h.deliver()
	if done["settled"] != true || len(done["delivered"].([]any)) != 2 { //nolint:forcetypeassert // or it fails
		t.Errorf("%v", done)
	}
	h.send(http.MethodPost, "/_twin/clock", "", `{"advance":"240h"}`)
	if again := h.deliver(); len(again["delivered"].([]any)) > 0 || again["next_due"] != nil { //nolint:forcetypeassert // as above
		t.Errorf("sent again: %v", again)
	}
	if got := events(bot.heard()); got != "ping" {
		t.Errorf("heard %s", got)
	}
	log := h.send(http.MethodGet, "/_twin/events", "", "").raw
	for _, want := range []string{
		`"ended":"answered","status":500,"headers":[{"name":"Content-Length","value":"13"},{"name":"Content-Type","value":"text/plain; charset=utf-8"},{"name":"X-Content-Type-Options","value":"nosniff"},{"name":"X-Why","value":"tired"}],"body":"out of order\n","duration":0}`,
		`"ended":"refused","duration":0}`,
	} {
		if strings.Count(log, want) != 1 {
			t.Errorf("the log lacks %s:\n%s", want, log)
		}
	}
	listed := h.send(http.MethodGet, "/_twin/webhooks", "", "").raw
	if strings.Contains(listed, "xxx-yyy-zzz") || !strings.Contains(listed, `"X-Buildkite-Token":"********"`) || !strings.Contains(listed, `"response":{"headers":[`) {
		t.Errorf("listed as %s", listed)
	}
	again := load(t, []byte(log), manualAt(t, h.twin.ReadClock().Now))
	replayed := again.send(http.MethodGet, "/_twin/webhooks", "", "").raw
	if origin := strings.NewReplacer(h.url, "bk", again.url, "bk"); origin.Replace(replayed) != origin.Replace(listed) {
		t.Errorf("the saved log has\n%s\nwant\n%s", replayed, listed)
	}
	if again.deliver(); len(bot.heard()) > 0 {
		t.Error("the load sent something")
	}
	// Only the twin records what came of one, and only of one there is.
	if got := h.event("twin", "webhook_delivery_attempted", `{"delivery":1001,"ended":"timed_out","duration":0}`); got.status != http.StatusUnprocessableEntity {
		t.Errorf("told of an attempt: %d %s", got.status, got.raw)
	}

	h.hook(`{"url":"http://192.0.2.1/","token":"t","events":["ping"]}`, "")
	if blocked := h.deliver(); blocked["settled"] != false || !strings.Contains(fmt.Sprint(blocked["blocked"]), "-webhook-allow 192.0.2.1:80") {
		t.Errorf("one that isn't allowed: %v", blocked)
	}
}

func manualAt(t *testing.T, at time.Time) *clock.Clock {
	t.Helper()
	clk, err := clock.NewManual(at)
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

// TestTimeout: on a wall clock the twin sends by itself, and hangs up on who takes longer
// than its ten seconds, which leads to nothing but the record of it.
func TestTimeout(t *testing.T) {
	t.Parallel()
	bot := receive(t)
	hung, passed := make(chan struct{}, 1), make(chan struct{})
	bot.answer = func(_ http.ResponseWriter, r *http.Request) {
		hung <- struct{}{}
		<-r.Context().Done()
	}
	limits := make(chan time.Duration, 8)
	seed, err := base().JSONL()
	if err != nil {
		t.Fatal(err)
	}
	f := loadConfig(t, twin.Config{Clock: clock.NewWall(), Rand: rng.New(1), Seed: bytes.NewReader(seed), Timers: func(d time.Duration, fire func()) (stop func()) {
		if d > time.Minute { // the test's own wait
			return clock.RealTimers(d, fire)
		}
		limits <- d
		over := make(chan struct{})
		go func() {
			select {
			case <-passed:
				fire()
			case <-over:
			}
		}()
		return sync.OnceFunc(func() { close(over) })
	}})
	ended := make(chan error, 1)
	go func() { ended <- f.twin.Outbox().KeepDelivering(t.Context()) }()
	f.event(alice, "notification_service_created", `{"organization":"acme","provider":"webhook","url":"`+bot.url+`","token":"t","events":["ping"]}`)
	<-hung
	if d := <-limits; d != 10*time.Second {
		t.Errorf("there is %s to answer", d)
	}
	close(passed)
	if got := f.send(http.MethodPost, "/_twin/webhooks/wait", "", `{"settled":true,"timeout":120}`); got.status != http.StatusOK {
		t.Errorf("%d %s", got.status, got.raw)
	}
	if got := f.send(http.MethodGet, "/_twin/events", "", "").raw; strings.Count(got, `"type":"webhook_delivery_attempted"`) != 1 || !strings.Contains(got, `"ended":"timed_out"`) {
		t.Errorf("the log has %s", got)
	}
	if got := events(bot.heard()); got != "ping" {
		t.Errorf("heard %s", got)
	}
}

// TestAgentEvents: an agent that comes, stops and goes, one that just goes, and one that is
// lost with a job, which ends because of it.
func TestAgentEvents(t *testing.T) {
	t.Parallel()
	bot := receive(t)
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Webhook(bot.url, "t", hookdomain.Events()...)
	})
	for _, c := range []struct{ actor, kind, payload, want string }{
		{alice, "agent_connected", `"name":"ci-1","cluster":"Linux"`, "agent.connected"},
		{alice, "agent_paused", `"agent":"ci-1"`, ""},
		{alice, "agent_stopping", `"agent":"ci-1"`, "agent.stopping"},
		{"agent:acme/ci-1", "agent_disconnected", `"agent":"ci-1"`, "agent.stopped"},
		{"twin", "agent_connected", `"name":"ci-1","cluster":"Linux"`, "agent.connected"},
		{"twin", "agent_disconnected", `"agent":"ci-1"`, "agent.disconnected"},
		{"twin", "agent_connected", `"name":"ci-1","cluster":"Linux"`, "agent.connected"},
		{alice, "build_created", `"pipeline":"first","commit":"HEAD","branch":"main"`, "build.scheduled(scheduled) job.scheduled(<nil>)"},
		{"agent:acme/ci-1", "job_accepted", `"pipeline":"first","build":1,"job":0`, ""},
		{"agent:acme/ci-1", "job_started", `"pipeline":"first","build":1,"job":0`, "job.started(<nil>) build.running(running)"},
		{"twin", "agent_lost", `"agent":"ci-1"`, "agent.lost job.finished(<nil>) build.finished(failed)"},
	} {
		if got := h.event(c.actor, c.kind, `{"organization":"acme",`+c.payload+`}`); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", c.kind, got.status, got.raw)
		}
		h.deliver()
		heard := bot.heard()
		if got := events(heard); got != c.want {
			t.Errorf("%s: heard %s, want %s", c.kind, got, c.want)
		}
		if len(heard) > 0 && heard[0].body["agent"] != nil {
			agent, _ := heard[0].body["agent"].(map[string]any)
			want := h.ask("agents/get-agent", fmt.Sprint("/v2/organizations/acme/agents/", agent["id"]), all, http.StatusOK).object(t)
			if !reflect.DeepEqual(agent, want) || !slices.Equal(keysOf(heard[0].body), []string{"agent", "event", "sender"}) {
				t.Errorf("%s: %v, and REST has %v", c.kind, heard[0].body, want)
			}
		}
		if c.kind == "agent_lost" {
			if job, _ := heard[1].body["job"].(map[string]any); job["exit_status"] != -1.0 || job["agent"] == nil {
				t.Errorf("its job: %v", job)
			}
		}
	}
}

// TestWhoHears: by events, pipelines, clusters, branches and queues.
func TestWhoHears(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Cluster("Mac", "macs").Pipeline("Phone", "Mac", repo, "steps: [{command: xcode}]")
	})
	uuid := func(operation, path, name string) string {
		t.Helper()
		for _, o := range h.ask(operation, path, all, http.StatusOK).list(t) {
			if o["name"] == name || o["key"] == name {
				return fmt.Sprint(o["id"])
			}
		}
		t.Fatalf("no %s", name)
		return ""
	}
	linux, mac := uuid("clusters/list-clusters", "/v2/organizations/acme/clusters", "Linux"), uuid("clusters/list-clusters", "/v2/organizations/acme/clusters", "Mac")
	first, phone := uuid("pipelines/list-pipelines", pipelines, "First"), uuid("pipelines/list-pipelines", pipelines, "Phone")
	small := uuid("queues/list-queues", "/v2/organizations/acme/clusters/"+linux+"/queues", "small")
	type hook struct {
		name, settings, more string
		bot                  *receiver
		want                 string
	}
	hooks := []hook{
		{name: "all", want: "first/main first/dev phone/main ci-1 mac-1"},
		{name: "some events", settings: `,"events":["build.scheduled"]`, want: "first/main first/dev phone/main"},
		{name: "one pipeline", more: `,"scope":"some_projects","scope_uuids":["` + first + `"]`, want: "first/main first/dev"},
		{name: "but one pipeline", more: `,"scope":"exclude_projects","scope_uuids":["` + phone + `"]`, want: "first/main first/dev ci-1"},
		{name: "but none", more: `,"scope":"exclude_projects"`, want: "first/main first/dev phone/main ci-1 mac-1"},
		{name: "one cluster", more: `,"scope":"some_clusters","scope_uuids":["` + mac + `"]`, want: "phone/main mac-1"},
		{name: "a branch", more: `,"branch_configuration":"d* !dev2"`, want: "first/dev ci-1 mac-1"},
		{name: "a queue", settings: `,"events":["job.scheduled","build.scheduled"],"cluster_queue_ids":["` + small + `"]`, want: "first/main first/main first/dev first/dev phone/main"},
		{name: "off", want: ""},
	}
	for i := range hooks {
		hooks[i].bot = receive(t)
		settings := `{"url":"` + hooks[i].bot.url + `","token":"t"` + hooks[i].settings + `}`
		if !strings.Contains(settings, `"events"`) {
			settings = strings.TrimSuffix(settings, "}") + `,"events":["build.scheduled","agent.connected"]}`
		}
		id := h.hook(settings, hooks[i].more)
		if hooks[i].name == "off" {
			h.ask("notification-services/disable-notification-service", services+"/"+id+"/disable", all, http.StatusOK)
		}
	}
	for _, b := range [][2]string{{"first", "main"}, {"first", "dev"}, {"phone", "main"}} {
		h.tell("builds/create-build", pipelines+"/"+b[0]+"/builds", all, `{"commit":"HEAD","branch":"`+b[1]+`"}`, http.StatusCreated)
	}
	h.event(alice, "agent_connected", `{"organization":"acme","name":"ci-1","cluster":"Linux"}`)
	h.event(alice, "agent_connected", `{"organization":"acme","name":"mac-1","cluster":"Mac"}`)
	done := h.deliver()
	// A webhook of some pipelines may or may not hear of agents: no page says.
	if withheld, _ := done["withheld"].([]any); len(withheld) != 2 || !strings.Contains(fmt.Sprint(withheld[0]), "K66") {
		t.Errorf("withheld: %v", withheld)
	}
	for _, k := range hooks {
		var got []string
		for _, one := range k.bot.heard() {
			if agent, ok := one.body["agent"].(map[string]any); ok {
				got = append(got, fmt.Sprint(agent["name"]))
				continue
			}
			got = append(got, fmt.Sprint(one.body["pipeline"].(map[string]any)["slug"], "/", one.body["build"].(map[string]any)["branch"])) //nolint:forcetypeassert // or it fails
		}
		if text := strings.Join(got, " "); text != k.want {
			t.Errorf("%s heard %s, want %s", k.name, text, k.want)
		}
	}
}

// TestNotificationServices: a webhook made with the body of the page's example is its
// example, and is read, changed, turned off and removed as the page has it.
func TestNotificationServices(t *testing.T) { //nolint:funlen // one service's life
	t.Parallel()
	h := piped(t)
	made := h.tell("notification-services/create-notification-service", services, all, `{"provider": "webhook", "description": "Deploy notifications",
		"settings": {"url": "https://example.com/buildkite-webhook", "token": "xxx-yyy-zzz", "events": ["build.finished"]}, "build_states": {"build_failed": true}}`, http.StatusCreated)
	got := made.object(t)
	id := fmt.Sprint(got["id"])
	at := services + "/" + id
	want := map[string]any{
		"url": h.url + at, "provider": map[string]any{"id": "webhook", "name": "Webhook"}, "description": "Deploy notifications", "enabled": true,
		"scope": "all", "scope_uuids": []any{}, "branch_configuration": "",
		"build_states": map[string]any{"build_passed": false, "build_fixed": false, "build_failed": true, "build_blocked": false, "build_canceled": false, "build_failing": false, "job_activated": false},
		"settings":     map[string]any{"url": "https://example.com/buildkite-webhook", "version": 3.0, "token": "xxx-yyy-zzz", "token_mode": "token", "events": []any{"build.finished"}, "tls_verify": true, "cluster_queue_ids": []any{}},
	}
	for name, value := range want {
		if !reflect.DeepEqual(got[name], value) {
			t.Errorf("%s is %v, want %v", name, got[name], value)
		}
	}
	h.want(h.ask("notification-services/get-notification-service", at, all, http.StatusOK), made.raw)
	before := h.twin.Status().Seq
	send := func(fields ...string) string {
		t.Helper()
		body := map[string]any{}
		for _, f := range fields {
			body[f] = got[f]
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// "a get-update round trip does not overwrite secrets", and here records nothing.
	h.want(h.tell("notification-services/update-notification-service", at, all, send("description", "scope", "scope_uuids", "branch_configuration", "build_states", "settings"), http.StatusOK), made.raw)
	if after := h.twin.Status().Seq; after != before {
		t.Errorf("sent back, it made %d events", after-before)
	}

	first := fmt.Sprint(h.ask("pipelines/get-pipeline", pipelines+"/first", all, http.StatusOK).object(t)["id"])
	changed := h.tell("notification-services/update-notification-service", at, all, `{"provider":"webhook","description":"Production deploy notifications","scope":"some_projects","scope_uuids":["`+first+`"],"settings":{"token_mode":"signature"}}`, http.StatusOK).object(t)
	settings, _ := changed["settings"].(map[string]any)
	if changed["scope"] != "some_projects" || !reflect.DeepEqual(changed["scope_uuids"], []any{first}) || settings["token_mode"] != "signature" || settings["token"] != "xxx-yyy-zzz" || changed["description"] != "Production deploy notifications" {
		t.Errorf("changed: %v", changed)
	}
	if back := h.tell("notification-services/update-notification-service", at, all, `{"scope":"all"}`, http.StatusOK).object(t); !reflect.DeepEqual(back["scope_uuids"], []any{}) {
		t.Errorf("of all again: %v", back)
	}
	for _, turn := range []struct {
		to string
		on bool
	}{{"disable", false}, {"disable", false}, {"enable", true}, {"enable", true}} {
		if got := h.ask("notification-services/"+turn.to+"-notification-service", at+"/"+turn.to, all, http.StatusOK).object(t); got["enabled"] != turn.on {
			t.Errorf("%s: %v", turn.to, got)
		}
	}

	second := h.hook(`{"url":"http://127.0.0.1:1/","token":"t","events":["ping"]}`, "")
	page := h.ask("notification-services/list-notification-services", services+"?per_page=1", all, http.StatusOK).object(t)
	links, _ := page["links"].(map[string]any)
	next := h.ask("notification-services/list-notification-services", strings.TrimPrefix(fmt.Sprint(links["next"]), h.url), all, http.StatusOK).object(t)
	if ids := fmt.Sprint(page["items"].([]any)[0].(map[string]any)["id"], next["items"].([]any)[0].(map[string]any)["id"]); ids != fmt.Sprint(id, second) { //nolint:forcetypeassert // or it fails
		t.Errorf("listed: %s, want %s then %s", ids, id, second)
	}
	h.ask("notification-services/delete-notification-service", at, all, http.StatusNoContent)
	h.want(h.ask("notification-services/get-notification-service", at, all, http.StatusNotFound), `{"message":"No notification service found"}`)
	h.want(h.ask("notification-services/delete-notification-service", at, "reads", http.StatusForbidden), `{"message":"Forbidden"}`)
	for range 14 {
		h.hook(`{"url":"http://127.0.0.1:1/","token":"t","events":["ping"]}`, "")
	}
	h.want(h.tell("notification-services/create-notification-service", services, all, `{"provider":"webhook","settings":{"url":"http://127.0.0.1:1/","token":"t","events":["ping"]}}`, http.StatusUnprocessableEntity),
		`{"message":"Validation failed: Provider has reached its limit of 15 webhook services in the organization"}`)
}

// TestBadServices: what a body says that a webhook can't have, and what no page settles.
func TestBadServices(t *testing.T) {
	t.Parallel()
	h := piped(t)
	id := h.hook(`{"url":"http://127.0.0.1:1/","token":"t","events":["ping"]}`, "")
	before := h.twin.Status().Seq
	const whole = `"url":"http://x/","token":"t","events":["ping"]`
	for _, c := range []struct{ body, want string }{
		{`{"settings":{}}`, "Provider can't be blank"},
		{`{"provider":"fax"}`, "Provider is not included in the list"},
		{`{"provider":"webhook"}`, "Settings url can't be blank"},
		{`{"provider":"webhook","id":"x","settings":{` + whole + `}}`, "Id is unknown"},
		{`{"provider":"webhook","settings":{` + whole + `,"theme":"emoji"}}`, "Settings theme is unknown"},
		{`{"provider":"webhook","settings":{` + whole + `,"tls_verify":"no"}}`, "Settings tls verify must be true or false"},
		{`{"provider":"webhook","settings":{` + whole + `,"version":4}}`, "Settings version is not included in the list"},
		{`{"provider":"webhook","settings":{"url":"ftp://x/","token":"t","events":["ping","build.started"],"token_mode":"both"}}`,
			"Settings url is not a valid URL, Settings token mode is not included in the list, Settings events[1] is not included in the list"},
		{`{"provider":"webhook","settings":{` + whole + `,"cluster_queue_ids":["x"]}}`, "Settings cluster queue ids must be of queues in the organization"},
		{`{"provider":"webhook","settings":{` + whole + `},"build_states":{"build_late":true}}`, "Build states build late is unknown"},
		{`{"provider":"webhook","settings":{` + whole + `},"scope":"none"}`, "Scope is not included in the list"},
		{`{"provider":"webhook","settings":{` + whole + `},"scope":"some_clusters","scope_uuids":["x"]}`, "Scope uuids must be of the organization, and of what the scope is about"},
	} {
		h.want(h.tell("notification-services/create-notification-service", services, all, c.body, http.StatusUnprocessableEntity), `{"message":"Validation failed: `+c.want+`"}`)
	}
	for body, want := range map[string]string{
		`{"provider":"slack","settings":{"url":"x","theme":"emoji"}}`:                                "`provider`",
		`{"provider":"webhook","settings":{"url":"http://x/","events":["ping"]}}`:                    "`settings.token`",
		`{"provider":"webhook","settings":{"url":"http://x/","token":"a b","events":["ping"]}}`:      "`settings.token`",
		`{"provider":"webhook","settings":{"url":"http://x/","token":"t"}}`:                          "`settings.events`",
		`{"provider":"webhook","settings":{"url":"http://x/","token":"t","events":["ping","ping"]}}`: "`settings.events[1]`",
		`{"provider":"webhook","settings":{` + whole + `,"version":2}}`:                              "`settings.version`",
		`{"provider":"webhook","settings":{` + whole + `,"tls_verify":null}}`:                        "`settings.tls_verify`",
		`{"provider":"webhook","settings":{` + whole + `},"description":null}`:                       "`description`",
		`{"provider":"webhook","settings":{` + whole + `},"scope":"some_projects"}`:                  "`scope_uuids`",
		`{"provider":"webhook","settings":{` + whole + `},"scope":"some_teams","scope_uuids":[]}`:    "`scope`",
	} {
		if got := h.tell("notification-services/create-notification-service", services, all, body, http.StatusNotImplemented); !strings.Contains(got.raw, "not implemented: "+want) {
			t.Errorf("%s: %s", body, got.raw)
		}
	}
	h.want(h.tell("notification-services/update-notification-service", services+"/"+id, all, `{"settings":{"version":2}}`, http.StatusUnprocessableEntity), `{"message":"Validation failed: Settings version can't be downgraded"}`)
	h.want(h.tell("notification-services/update-notification-service", services+"/"+id, all, `{"provider":"slack","settings":{"theme":"text"}}`, http.StatusUnprocessableEntity), `{"message":"Validation failed: Provider can't be changed"}`)
	if after := h.twin.Status().Seq; after != before {
		t.Errorf("refusals made %d events", after-before)
	}
	// An event is held to the same.
	for payload, want := range map[string]string{
		`{"organization":"acme","provider":"webhook","url":"http://x/","token":"t","events":["build.started"]}`:                                      "settings.events[0] is not included in the list",
		`{"organization":"acme","provider":"webhook","url":"http://x/","token":"t","events":["ping"],"scope":"some_projects","pipelines":["nope"]}`:  `no pipeline \"nope\"`,
		`{"organization":"acme","provider":"webhook","url":"http://x/","token":"t","events":["ping"],"scope":"some_clusters","clusters":["nope"]}`:   `no cluster \"nope\"`,
		`{"organization":"acme","provider":"webhook","url":"http://x/","token":"t","events":["ping"],"queues":[{"cluster":"Linux","queue":"nope"}]}`: `no queue \"nope\"`,
		`{"organization":"acme","provider":"webhook","url":"http://x/","token":"t","events":["ping"],"clusters":["Linux"]}`:                          "scope_uuids must be of what the scope is about",
	} {
		if got := h.event(alice, "notification_service_created", payload); got.status != http.StatusUnprocessableEntity || !strings.Contains(got.raw, want) {
			t.Errorf("%s: %d %s", payload, got.status, got.raw)
		}
	}
	if got := h.event("twin", "notification_service_created", `{"organization":"acme","provider":"webhook","url":"http://x/","token":"t","events":["ping"]}`); got.status == http.StatusOK {
		t.Error("the harness made one, and a webhook always says who did")
	}
}

// TestPastWebhooks: what a seed tells of is announced to nobody, unless it is asked for.
func TestPastWebhooks(t *testing.T) {
	t.Parallel()
	bot := receive(t)
	h := built(t, func(w *story.World, acme *story.Organization) {
		acme.Webhook(bot.url, "t", hookdomain.EventBuildFinished, hookdomain.EventJobFinished)
		acme.Pipeline("Waits", "Linux", repo, "steps: [{command: a, key: a}, wait, {command: b, key: b, skip: true}]")
		acme.Build("waits", "main", "HEAD", "Past").Run(0, 0)
		w.Do(alice, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "waits", Name: new("Later")})
	})
	if done := h.deliver(); done["settled"] != true || len(bot.heard()) > 0 {
		t.Errorf("a seed's: %v", done)
	}
	got := h.send(http.MethodPost, "/_twin/webhooks/deliver", "", `{"from_sequence":1}`).object(t)
	heard := bot.heard()
	// As they were when it happened: the pipeline had its first name. That a wait is over is told
	// or not, as no page says.
	if events(heard) != "job.finished(b) job.finished(a) build.finished(passed)" || heard[0].body["pipeline"].(map[string]any)["slug"] != "waits" { //nolint:forcetypeassert // or it fails
		t.Errorf("asked for: %s, %v", events(heard), got)
	}
	if listed := h.send(http.MethodGet, "/_twin/webhooks", "", "").raw; strings.Count(listed, "(K62)") != 1 {
		t.Errorf("the wait: %s", listed)
	}
}

// TestRetriesAndTimeouts: what a retry and a timeout are told as, and that a retried job says
// who retried it.
func TestRetriesAndTimeouts(t *testing.T) {
	t.Parallel()
	bot := receive(t)
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Webhook(bot.url, "t", hookdomain.Events()...).
			Pipeline("Flaky", "Linux", repo, "steps: [{command: a, key: a, timeout_in_minutes: 1, retry: {automatic: [{exit_status: 3, limit: 1}]}}]")
	})
	tell := func(kind string, job int, more, want string) []received {
		t.Helper()
		actor := "twin"
		if kind == "job_retried" {
			actor = alice
		}
		if got := h.event(actor, kind, fmt.Sprintf(`{"organization":"acme","pipeline":"flaky","build":1,"job":%d%s}`, job, more)); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", kind, got.status, got.raw)
		}
		h.deliver()
		heard := bot.heard()
		if got := events(heard); got != want {
			t.Errorf("%s of job %d: heard %s, want %s", kind, job, got, want)
		}
		return heard
	}
	source := func(one received) any {
		t.Helper()
		job, _ := one.body["job"].(map[string]any)
		s, _ := job["retry_source"].(map[string]any)
		return s["retried_by"]
	}
	h.tell("builds/create-build", pipelines+"/flaky/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.deliver()
	bot.heard()
	tell("job_accepted", 0, "", "")
	tell("job_started", 0, "", "job.started(a) build.running(running)")
	again := tell("job_finished", 0, `,"exit_status":3`, "job.finished(a) job.scheduled(a)")
	if got := source(again[1]); got != nil {
		t.Errorf("retried by itself: %v", got)
	}
	tell("job_accepted", 1, "", "")
	tell("job_started", 1, "", "job.started(a)")
	tell("job_finished", 1, `,"exit_status":1`, "job.finished(a) build.finished(failed)")
	again = tell("job_retried", 1, "", "build.running(running) job.scheduled(a)")
	if got := source(again[1]); !reflect.DeepEqual(got, any(map[string]any{"name": "Alice", "email": alice})) {
		t.Errorf("retried by %v", got)
	}
	tell("job_accepted", 2, "", "")
	tell("job_started", 2, "", "job.started(a)")
	h.send(http.MethodPost, "/_twin/clock", "", `{"advance":"2m"}`)
	h.deliver()
	if got := events(bot.heard()); got != "job.finished(a) build.finished(failed)" {
		t.Errorf("a timeout: %s", got)
	}
}

// TestALifetimeAtABlock: a build that waits at a block for thirty days passes, and nobody is
// told.
func TestALifetimeAtABlock(t *testing.T) {
	t.Parallel()
	h, bot := hearing(t), receive(t)
	h.hook(allEvents(bot.url), "")
	h.tell("builds/create-build", pipelines+"/gates/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.tell("builds/create-build", pipelines+"/gated/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.deliver()
	bot.heard()
	h.send(http.MethodPost, "/_twin/clock", "", `{"advance":"721h"}`)
	h.deliver()
	// The other is told of, in whichever way it ended.
	if got := events(bot.heard()); strings.Contains(got, "blocked") || strings.Contains(got, "(passed") || !strings.Contains(got, "build.finished(") {
		t.Errorf("heard %s", got)
	}
}

// TestAPipelineOfAScopeGoes: a webhook of one pipeline that is deleted can still be changed,
// and sent back as it was read, and then hears nothing.
func TestAPipelineOfAScopeGoes(t *testing.T) {
	t.Parallel()
	h := piped(t)
	first := fmt.Sprint(h.ask("pipelines/get-pipeline", pipelines+"/first", all, http.StatusOK).object(t)["id"])
	at := services + "/" + h.hook(`{"url":"http://127.0.0.1:1/","token":"t","events":["build.scheduled"]}`, `,"scope":"some_projects","scope_uuids":["`+first+`"]`)
	h.ask("pipelines/delete-pipeline", pipelines+"/first", all, http.StatusNoContent)
	got := h.tell("notification-services/update-notification-service", at, all, `{"description":"Left over","scope":"some_projects","scope_uuids":[]}`, http.StatusOK).object(t)
	if got["description"] != "Left over" || got["scope"] != "some_projects" || !reflect.DeepEqual(got["scope_uuids"], []any{}) {
		t.Errorf("changed: %v", got)
	}
	h.tell("notification-services/update-notification-service", at, all, `{"scope":"some_clusters"}`, http.StatusNotImplemented)
}

// TestScheduledOnce: a job that could be run, and that an upload has wait again, is announced
// the first time alone.
func TestScheduledOnce(t *testing.T) {
	t.Parallel()
	bot := receive(t)
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Webhook(bot.url, "t", hookdomain.EventJobScheduled).
			Pipeline("Up", "Linux", repo, "steps: [{command: up, key: up}, {command: late, key: late}]")
	})
	h.tell("builds/create-build", pipelines+"/up/builds", all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	for _, event := range []string{
		`"type":"job_accepted","payload":{`, `"type":"job_started","payload":{`,
		`"type":"steps_uploaded","payload":{"definition":"steps: [wait]",`, `"type":"job_finished","payload":{"exit_status":0,`,
	} {
		if got := h.send(http.MethodPost, "/_twin/events", "", `{"actor":"twin",`+event+`"organization":"acme","pipeline":"up","build":1,"job":0}}`); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", event, got.status, got.raw)
		}
	}
	done := h.deliver()
	if got := events(bot.heard()); got != "job.scheduled(up) job.scheduled(late)" || strings.Count(fmt.Sprint(done["withheld"]), "K68") != 1 {
		t.Errorf("heard %s, withheld %v", got, done["withheld"])
	}
}

// TestBodiesMadeLater: the body of a webhook that is past as the log is loaded is made as it is
// listed, and is what it is when the same event comes later and it is made at once.
func TestBodiesMadeLater(t *testing.T) {
	t.Parallel()
	w := base().Do(alice, orgdomain.APITokenIssued{Token: all, User: alice, Organization: "acme", Description: "All", Scopes: orgdomain.Scopes()})
	acme := w.TheOrganization("acme", alice)
	acme.Cluster("Linux", "small", "big").Webhook("http://127.0.0.1:1/", "t", hookdomain.Events()...).
		Pipeline("CI", "Linux", repo, ciSteps).Agent("ci-1", "Linux")
	acme.Build("ci", "main", "HEAD", "<One> & é").By("ci-1").Accept(0).Start(0)
	acme.TheBuild("ci", 1).By("ci-1").Finish(0, 0)
	w.Do(alice, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "ci", Name: new("Checks"), Configuration: new("steps: [{command: other}]")})
	acme.Build("checks", "dev", "HEAD", "Two")
	acme.TheBuild("checks", 2).By("ci-1").Accept(0).Start(0)
	w.Do("twin", builddomain.AgentLost{Organization: "acme", Agent: "ci-1"})
	w.Do(alice, pipedomain.PipelineDeleted{Organization: "acme", Pipeline: "checks"})
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	listed := func(from time.Time) []map[string]any {
		t.Helper()
		cfg := twin.Config{Clock: manualAt(t, from), Rand: rng.New(1), Seed: bytes.NewReader(seed), Webhooks: rest.NewWebhookBodies("http://bk.test")}
		tw, err := twin.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer tw.Close() //nolint:errcheck // a test's
		if _, dropped, err := tw.SetClock(newYear().Add(time.Hour)); err != nil || len(dropped) > 0 {
			t.Fatal(dropped, err)
		}
		calls, err := tw.Outbox().Read()
		if err != nil {
			t.Fatal(err)
		}
		out := make([]map[string]any, len(calls))
		for i, c := range calls {
			out[i] = map[string]any{"id": c.ID, "headers": c.Headers, "body": string(c.Body), "reason": c.Reason}
		}
		return out
	}
	later, atOnce := listed(newYear().Add(time.Hour)), listed(newYear())
	if len(later) < 15 || !reflect.DeepEqual(later, atOnce) {
		t.Errorf("%d made later:\n%v\n%d made at once:\n%v", len(later), later, len(atOnce), atOnce)
	}
	for _, one := range later {
		if one["body"] == "" == (one["reason"] == "") {
			t.Errorf("no body, or one for nothing: %v", one)
		}
	}
}

// TestRetryOfAllThatFailed: two failed jobs that are retried at once are one change of their
// build, which goes from failed to running and was never failing between.
func TestRetryOfAllThatFailed(t *testing.T) {
	t.Parallel()
	bot := receive(t)
	h := built(t, func(_ *story.World, acme *story.Organization) {
		acme.Webhook(bot.url, "t", hookdomain.Events()...).
			Pipeline("Two", "Linux", repo, "steps: [{command: a, key: a}, {command: b, key: b}]").
			Build("two", "main", "HEAD", "Both fail").Run(0, 1).Run(1, 1)
	})
	const build = pipelines + "/two/builds/1"
	h.tell("builds/retry-failed-jobs-for-build", build+"/retry_failed_jobs", all, `{}`, http.StatusAccepted)
	if got := h.ask("builds/get-build", build, all, http.StatusOK).object(t)["state"]; got != "running" {
		t.Errorf("the build is %v", got)
	}
	done := h.deliver()
	if got := events(bot.heard()); got != "build.running(running) job.scheduled(a) job.scheduled(b)" || len(done["withheld"].([]any)) > 0 { //nolint:forcetypeassert // or it fails
		t.Errorf("heard %s, and %v", got, done["withheld"])
	}
}
