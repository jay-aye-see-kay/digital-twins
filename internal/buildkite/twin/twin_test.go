package twin_test

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func domains() []eventlog.Domain { return twin.Domains(blob.InlineOnly{})() }

// TestEveryEventTypeIsApplied: each domain's events have a module that applies them,
// and no module waits for one that no domain has.
func TestEveryEventTypeIsApplied(t *testing.T) {
	t.Parallel()
	known := map[eventlog.Type]bool{}
	for _, d := range domains() {
		for _, p := range d.Payloads() {
			known[p.EventType()] = true
		}
	}
	var got []eventlog.Type
	for _, m := range twin.Modules() {
		got = append(got, m.Types()...)
	}
	slices.Sort(got)
	if want := slices.Sorted(maps.Keys(known)); !slices.Equal(got, want) {
		t.Errorf("the projection applies %v, and the domains have %v", got, want)
	}
}

// everyEvent is a story with an event of every type that can be scheduled, one of them
// twice in a second.
func everyEvent(t *testing.T) []byte {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w := story.New(at).Step(0).User("alice@acme.test", "Alice <&> O'Åke").User("bob@acme.test", "Bob").Step(time.Second)
	w.Organization("acme", "Acme", "alice@acme.test").Admin("bob@acme.test").
		Token("bob@acme.test", "bobs", "read_user", "graphql").Token("bob@acme.test", "gone")
	w.Do("bob@acme.test", orgdomain.APITokenRevoked{Token: "gone"}).
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(7)}).
		Do("alice@acme.test", orgdomain.APITokenIssued{
			Token: "week", User: "alice@acme.test", Organization: "acme", Description: "A week", Scopes: []string{}, ExpiresAt: new(at.AddDate(0, 0, 7)),
		})
	tellPipelines(w)
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range domains() {
		for _, p := range d.Payloads() {
			if _, ok := p.(eventlog.Unscheduled); ok {
				continue
			}
			if !bytes.Contains(seed, []byte(`"type":"`+string(p.EventType())+`"`)) {
				t.Fatalf("the story has no %s", p.EventType())
			}
		}
	}
	return seed
}

// tellPipelines has every event of clusters, queues and pipelines, with every option
// given, a null among them.
func tellPipelines(w *story.World) {
	const alice, repository = "alice@acme.test", "git@github.com:acme/api.git"
	null, pattern := pipedomain.Nullable[string]{Given: true}, pipedomain.Nullable[string]{Given: true, Value: new("main rel/*")}
	w.Do(alice, pipedomain.ClusterCreated{Organization: "acme", Name: "Linux", Description: new("d"), Emoji: new(":penguin:"), Color: new("#FFE0F1")}).
		Do(alice, pipedomain.QueueCreated{Organization: "acme", Cluster: "Linux", Key: "small", Description: new("d"), RetryAgentAffinity: pipedomain.PreferDifferent}).
		Do(alice, pipedomain.ClusterUpdated{Organization: "acme", Cluster: "Linux", DefaultQueue: "small"}).
		Do(alice, pipedomain.QueueDispatchPaused{Organization: "acme", Cluster: "Linux", Queue: "small", Note: new("why")}).
		Do("bob@acme.test", pipedomain.QueueDispatchResumed{Organization: "acme", Cluster: "Linux", Queue: "small"}).
		Do(alice, pipedomain.PipelineCreated{Organization: "acme", Name: "API", Slug: new("the-api"), Cluster: "Linux", Repository: repository, Configuration: "steps:\n  - command: make\n"}).
		Do(alice, pipedomain.PipelineCreated{Organization: "acme", Name: "Gone", Cluster: "Linux", Repository: repository, Configuration: "steps: []"}).
		Do(alice, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "the-api", Name: new("The API"), Cluster: null,
			Description: new("d"), Emoji: new(":x:"), Color: new("#000000"), DefaultBranch: new("trunk"), BranchConfiguration: pattern, AllowRebuilds: new(false),
			SkipQueuedBranchBuilds: new(true), SkipQueuedBranchBuildsFilter: null, CancelRunningBranchBuilds: new(true), CancelRunningBranchBuildsFilter: pattern,
			DefaultCommandStepTimeout: new(5), MaximumCommandStepTimeout: new(9), Tags: []string{}, ProviderSettings: pipedomain.Settings{"build_tags": true}}).
		Do(alice, pipedomain.PipelineArchived{Organization: "acme", Pipeline: "the-api"}).
		Do(alice, pipedomain.PipelineUnarchived{Organization: "acme", Pipeline: "the-api"}).
		Do(alice, pipedomain.PipelineDeleted{Organization: "acme", Pipeline: "gone"})
	tellBuilds(w)
}

// tellBuilds has every event of builds, with every option given, and a pipeline with
// builds that is renamed and one that is deleted.
func tellBuilds(w *story.World) {
	const alice, repository = "alice@acme.test", "git@github.com:acme/api.git"
	acme := w.Organization("late", "Late", alice)
	acme.Cluster("Linux", "small").
		Pipeline("App", "Linux", repository, "steps: [{command: a, key: a, soft_fail: true, priority: 3}, {command: b, depends_on: []}, wait, {block: c}]").
		Pipeline("Short", "Linux", repository, "steps: [{command: a}, wait, {command: b, skip: why}]")
	acme.Build("app", "main", "HEAD", "One <&> two").Run(0, 1).Accept(1).Start(1)
	w.Do(alice, pipedomain.PipelineUpdated{Organization: "late", Pipeline: "app", Name: new("Web"), Configuration: new("steps: [wait]")})
	acme.TheBuild("web", 1).Cancel()
	w.Do(eventlog.HarnessActor, builddomain.JobFinished{
		Organization: "late", Pipeline: "web", Build: 1, Job: new(1),
		ExitStatus: new(255), Signal: "SIGTERM", SignalReason: "cancel",
	})
	w.Do(alice, orgdomain.MemberAdded{Organization: "late", User: "bob@acme.test", Role: orgdomain.Admin})
	w.Do(alice, builddomain.BuildCreated{
		Organization: "late", Pipeline: "web", Commit: "abc", Branch: "dev", Source: builddomain.SourceUI, Author: "bob@acme.test",
		Env: map[string]string{"B": "2", "A": "1"}, MetaData: map[string]string{"k": "v"}, CleanCheckout: true, IgnoreFilters: true,
	})
	acme.Build("short", "main", "HEAD", "Gone").Run(0, 0)
	w.Do(alice, pipedomain.PipelineDeleted{Organization: "late", Pipeline: "short"})
	tellAgents(w, acme)
	tellTime(w)
	tellRules(w)
}

// tellRules has both events of runner rules, with every option given, and builds that they
// run: one whole, and one whose job is cancelled as it runs.
func tellRules(w *story.World) {
	const alice, repository = "alice@acme.test", "git@github.com:acme/api.git"
	ruled := w.Organization("ruled", "Ruled", alice).Cluster("Linux", "small").Agent("ci-1", "Linux").
		Pipeline("App", "Linux", repository, "steps: [{command: up, key: up, retry: {automatic: {limit: 1}}}]")
	log, file := blob.Text("--- <a>\n"), blob.Content{Ref: blob.NewRef([]byte{0xff, 0})}
	w.Do(eventlog.HarnessActor, scripted(runners.Rule[builddomain.Outcome]{
		Name: "up", Labels: []string{"pipeline=app"}, Times: new(1), Runner: "ci-*", StartAfter: 1, RunFor: new(int64(2)),
		Outcome: &builddomain.Outcome{ExitStatus: new(1), Signal: "SIGTERM", SignalReason: "agent_stop", Log: &log,
			Uploads:   []builddomain.OutcomeSteps{{Definition: "[{command: b, key: b}]"}, {Definition: "[{command: c}]", Replace: true}},
			Artifacts: []builddomain.OutcomeFile{{Path: "a/b", MimeType: "x/y", Content: &file, SHA1Sum: "da33e41954997c24ad31f6c1845e18510b384f67"}}},
	})).Do(eventlog.HarnessActor, scripted(runners.Rule[builddomain.Outcome]{StartAfter: 1, RunFor: new(int64(60)), Outcome: &builddomain.Outcome{ExitStatus: new(0)}}))
	ruled.Build("app", "main", "HEAD", "One")
	w.Wait(5 * time.Second)
	ruled.Build("app", "main", "HEAD", "Two")
	w.Wait(5 * time.Second)
	ruled.TheBuild("app", 2).CancelJob(0)
	w.Do(eventlog.HarnessActor, runners.Cleared{}).Wait(5 * time.Minute)
	ruled.Pipeline("Last", "Linux", repository, "steps: [wait]")
}

func scripted(r runners.Rule[builddomain.Outcome]) runners.Scripted[builddomain.Outcome] {
	return runners.Scripted[builddomain.Outcome]{Rule: r}
}

// tellTime has every event of retries, unblocking and time, with every option given. Those
// that the twin makes itself come among them as they would.
func tellTime(w *story.World) {
	const alice, repository = "alice@acme.test", "git@github.com:acme/api.git"
	soon := w.Organization("soon", "Soon", alice).Cluster("Linux", "small").
		Pipeline("App", "Linux", repository, `steps:
  - {command: a, key: a, retry: {automatic: [{exit_status: 7, signal: sigkill, signal_reason: none, limit: 1}], manual: {permit_on_passed: true, reason: why}}}
  - {block: b, fields: [{text: t, key: t, required: false, default: "<d>", format: ".+"}, {select: s, key: s, multiple: true, options: [{label: x, value: x}, {label: "y", value: "y"}]}]}
  - {command: c}
`)
	w.Do(alice, builddomain.TimeoutsSet{Organization: "soon", Default: new(1), Maximum: new(2), Expiry: new(3)}).
		Do(eventlog.HarnessActor, builddomain.TimeoutsSet{Organization: "soon", Lifetime: new(5)})
	b := soon.Build("app", "main", "HEAD", "Retry").Accept(0).Start(0)
	w.Do(eventlog.HarnessActor, builddomain.JobFinished{JobRef: b.Job(0), ExitStatus: new(7), Signal: "SIGKILL"})
	b.Run(3, 0).Retry(3).Run(4, 0)
	w.Do(alice, builddomain.JobUnblocked{JobRef: b.Job(1), Fields: map[string]string{"s": "x\ny"}, Unblocker: alice})
	b.Accept(2).Start(2)
	w.Wait(2 * time.Minute) // it times out, and ends by itself
	w.Do(alice, builddomain.BuildCreated{Organization: "soon", Pipeline: "app", RebuiltFrom: new(1), Source: builddomain.SourceUI})
	soon.TheBuild("app", 2).CancelJob(0).Retry(0).CancelJob(3)
	w.Do(alice, builddomain.JobsRetried{Organization: "soon", Pipeline: "app", Build: 2, Jobs: []int{3}})
	w.Wait(10 * time.Minute) // the retry expires
	soon.Pipeline("Gate", "Linux", repository, "steps: [{block: b, blocked_state: failed}]").Build("gate", "main", "HEAD", "Late")
	w.Wait(10 * time.Minute)
	soon.Pipeline("Last", "Linux", repository, "steps: [wait]")
}

// tellAgents has every event of agents, logs, uploads and artifacts, with every option
// given, and an agent that is lost with a job.
func tellAgents(w *story.World, late *story.Organization) {
	const alice = "alice@acme.test"
	bot := builddomain.AgentRef{Organization: "late", Agent: "bot <1>"}
	late.Pipeline("Up", "Linux", "git@github.com:acme/api.git", "{env: {A: 1}, steps: [{command: up, env: {B: null}}, {command: b}, {command: c}]}")
	w.Do(alice, builddomain.AgentConnected{
		Organization: "late", Name: bot.Agent, Cluster: "Linux", Tags: []string{"queue=small", "os=linux"}, Priority: new(-3),
		Hostname: "h", IPAddress: "10.0.0.1", Version: "3.1.0", OS: "linux", Arch: "arm64",
	}).
		Do(alice, builddomain.AgentPaused{AgentRef: bot, Note: new("why"), TimeoutInMinutes: new(1)}).
		Do(alice, builddomain.AgentResumed{AgentRef: bot}).
		Do(eventlog.HarnessActor, builddomain.AgentConnected{Organization: "late", Name: "bare", Cluster: "Linux"})
	b := late.Build("up", "main", "HEAD", "Up").By(bot.Agent).Accept(0).Start(0).Log(0, "\x1b_bk;t=1796774400000\x07--- <a> & \u2028 b\r\n").Upload(0, `{"env":{"C":"3"},"steps":[{"command":"d","key":"d"}]}`)
	first, one := b.Job(0), 1
	bytes := blob.Content{Ref: blob.NewRef([]byte{0xff, 0, '<'})}
	w.Do(builddomain.AgentActor("late", bot.Agent), builddomain.StepsUploaded{JobRef: first, Definition: "steps:\n  - wait\n", Replace: true}).
		Do(eventlog.HarnessActor, builddomain.ArtifactUploaded{JobRef: first, Path: "a/b.txt", MimeType: "text/plain", State: builddomain.ArtifactNew, SHA1Sum: strings.Repeat("0", 40), Size: new(int64(3))}).
		Do(eventlog.HarnessActor, builddomain.ArtifactUploaded{JobRef: first, Path: "c", MimeType: "text/plain", State: builddomain.ArtifactError, SHA1Sum: strings.Repeat("0", 40), Size: new(int64(0))}).
		Do(eventlog.HarnessActor, builddomain.ArtifactUploaded{JobRef: first, Path: "a/b.txt", MimeType: "x/y", Content: &bytes}).
		Do(alice, builddomain.ArtifactDeleted{JobRef: first, Artifact: &one}).
		Do(builddomain.AgentActor("late", bot.Agent), builddomain.JobFinished{JobRef: first, ExitStatus: new(0), Log: &bytes})
	w.Do(alice, builddomain.AgentStopping{AgentRef: bot, Force: true}).Do(builddomain.AgentActor("late", bot.Agent), builddomain.AgentDisconnected{AgentRef: bot})
	late.Build("up", "main", "HEAD", "Lost").By("bare").Accept(0).Start(0)
	w.Do(eventlog.HarnessActor, builddomain.AgentLost{Organization: "late", Agent: "bare"})
	tellServices(w)
}

// tellServices has every event of notification services, with every option given.
func tellServices(w *story.World) {
	const alice = "alice@acme.test"
	first := hookdomain.ServiceRef{Organization: "late", Service: 1}
	w.Do(alice, hookdomain.ServiceCreated{Organization: "late", Provider: hookdomain.Provider,
		Description: new("d"), URL: new("https://bot.test/hook"), Token: new("secret"), TokenMode: new(hookdomain.ModeSignature), TLSVerify: new(false),
		Events: hookdomain.Events(), Queues: []hookdomain.QueueRef{{Cluster: "Linux", Queue: "small"}}, Branches: new("main rel/*"),
		Scope: new(hookdomain.ScopeExceptPipelines), Pipelines: []string{"web", "up"}, BuildStates: map[string]bool{"build_failed": true, "build_blocked": false},
	}).
		Do(alice, hookdomain.ServiceUpdated{ServiceRef: first, Scope: new(hookdomain.ScopeSomeClusters), Clusters: []string{"Linux"}, Queues: []hookdomain.QueueRef{}}).
		Do(alice, hookdomain.ServiceDisabled{ServiceRef: first}).Do(alice, hookdomain.ServiceEnabled{ServiceRef: first}).
		Do(alice, hookdomain.ServiceUpdated{ServiceRef: first, Scope: new(hookdomain.ScopeSomePipelines), Pipelines: []string{"up"}})
	w.TheOrganization("late", alice).Webhook("http://127.0.0.1:1/", "t", hookdomain.EventPing)
	w.Do(alice, hookdomain.ServiceDeleted{Organization: "late", Service: 2})
}

// TestSeedSavesToTheSameBytes: whether all of it is past or most is scheduled, and
// again once the clock has released that.
func TestSeedSavesToTheSameBytes(t *testing.T) {
	t.Parallel()
	seed := everyEvent(t)
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	for _, start := range []time.Time{end, time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC)} {
		clk, err := clock.NewManual(start)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
		if err != nil {
			t.Fatal(err)
		}
		defer tw.Close() //nolint:errcheck // a test's
		saves := func() {
			t.Helper()
			var saved bytes.Buffer
			if err := tw.Save(&saved); err != nil {
				t.Fatal(err)
			}
			if now, err := command.SeedEnd(saved.Bytes()); err != nil || !now.Equal(tw.ReadClock().Now) {
				t.Errorf("from %s: it would go on at %s, %v", start, now, err)
			}
			if controltest.Events(saved.String()) != string(seed) {
				t.Errorf("from %s: saved\n%s\nwant\n%s", start, saved.Bytes(), seed)
			}
		}
		saves()
		if _, dropped, err := tw.SetClock(end); err != nil || len(dropped) > 0 {
			t.Fatal(dropped, err)
		}
		saves()
	}
}

// TestRebuildIsTheSame: a projection fed one event at a time and one rebuilt from the
// log have the same rows, IDs included.
func TestRebuildIsTheSame(t *testing.T) {
	t.Parallel()
	l, err := eventlog.Load(bytes.NewReader(everyEvent(t)), nil, twin.Domains(blob.InlineOnly{}))
	if err != nil {
		t.Fatal(err)
	}
	dump := func(rebuild bool) string {
		t.Helper()
		p, err := projection.New(twin.Modules()...)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close() //nolint:errcheck // a test's
		if rebuild {
			err = p.Rebuild(l.Events())
		} else {
			for _, ev := range l.Events() {
				if err = p.Observe(ev); err != nil {
					break
				}
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Dump(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if one, all := dump(false), dump(true); one != all {
		t.Errorf("fed:\n%s\nrebuilt:\n%s", one, all)
	}
}
