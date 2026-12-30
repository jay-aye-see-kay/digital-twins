package twin_test

import (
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
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func newYear() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// everyEvent is a story with an event of every type, of which the twin makes some itself, and
// two of one type in one second.
func everyEvent(t *testing.T) *story.World {
	t.Helper()
	at := newYear()
	w := story.New(at).Step(0).User("alice@acme.test", "Alice <&> O'Åke").User("bob@acme.test", "Bob").Step(time.Second)
	w.Organization("acme", "Acme", "alice@acme.test").Admin("bob@acme.test").
		Token("bob@acme.test", "bobs", "read_user", "graphql").Token("bob@acme.test", "gone")
	w.Do("bob@acme.test", orgdomain.APITokenRevoked{Token: "gone"}).
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(7)}).
		Do("alice@acme.test", orgdomain.APITokenIssued{
			Token: "week", User: "alice@acme.test", Organization: "acme", Description: "A week", Scopes: []string{}, ExpiresAt: new(at.AddDate(0, 0, 7)),
		})
	tellPipelines(w)
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	return w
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

// tellTime has every event of retries, unblocking and time, with every option given. The twin
// makes some of them itself.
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

// TestOneWorldEachWay: a story's world is the same done again, as its image, and as that is once
// it is bytes, and it goes on alike from there. Every type of event is in it.
func TestOneWorldEachWay(t *testing.T) { //nolint:gocognit // one world, made three ways
	t.Parallel()
	w := everyEvent(t)
	img, err := w.Image()
	if err != nil {
		t.Fatal(err)
	}
	worlds := map[string]string{}
	for name, cfg := range map[string]twin.Config{"again": {}, "image": {From: img}, "bytes": {From: projection.ImageOf(img.Bytes())}} {
		if cfg.Clock, err = clock.NewManual(newYear()); err != nil {
			t.Fatal(err)
		}
		var writes controltest.Writes
		cfg.Rand, cfg.Around = rng.New(1), writes.Around
		tw, err := twin.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.From == nil {
			for _, ev := range w.Events() {
				if _, _, err := tw.Do(ev.Draft()); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := tw.AdvanceClock(60 * 24 * time.Hour); err != nil {
			t.Fatal(err)
		}
		world, err := tw.Image()
		if err != nil {
			t.Fatal(err)
		}
		_ = tw.Close()
		state, err := engine.NewState(world, twin.Modules()...)
		if err != nil {
			t.Fatal(err)
		}
		if worlds[name], err = state.Dump(t.Context()); err != nil {
			t.Fatal(err)
		}
		_ = state.Close()
		if name != "again" {
			continue
		}
		told := map[eventlog.Type]bool{hookdomain.TypeDeliveryAttempted: true} // which nobody but the outbox makes
		for _, ev := range writes.Between(0, state.Applied()) {
			told[ev.Type()] = true
		}
		if got, want := slices.Sorted(maps.Keys(told)), state.EventTypes(); !slices.Equal(got, want) {
			t.Errorf("the story has %v, and there are %v", got, want)
		}
	}
	if worlds["again"] != worlds["image"] || worlds["again"] != worlds["bytes"] || !strings.Contains(worlds["again"], "expired") {
		t.Errorf("done again:\n%s\nof an image:\n%s\nof its bytes:\n%s", worlds["again"], worlds["image"], worlds["bytes"])
	}
}
