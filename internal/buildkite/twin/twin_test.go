package twin_test

import (
	"bytes"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// TestEveryEventTypeIsApplied: each domain's events have a module that applies them,
// and no module waits for one that no domain has.
func TestEveryEventTypeIsApplied(t *testing.T) {
	t.Parallel()
	known := map[eventlog.Type]bool{}
	for _, d := range twin.Domains() {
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

// everyEvent is a story with an event of every type, one of them twice in a second.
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
	for _, d := range twin.Domains() {
		for _, p := range d.Payloads() {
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
			if !bytes.Equal(saved.Bytes(), seed) {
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
	l, err := eventlog.Load(bytes.NewReader(everyEvent(t)), nil, twin.Domains)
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
