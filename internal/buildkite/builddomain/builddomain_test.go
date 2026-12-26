package builddomain_test

import (
	"errors"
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
	ann, bob, eve = "ann@acme.test", "bob@acme.test", "eve@evil.test"
	repo          = "git@github.com:acme/api.git"
	twin          = eventlog.HarnessActor
)

// world is acme, with a pipeline called P of some steps.
func world(configuration string, options pipedomain.Options) (*story.World, *story.Organization) {
	w := story.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).User(ann, "Ann").User(bob, "Bob").User(eve, "Eve")
	acme := w.Organization("acme", "Acme", ann).Admin(bob).Cluster("Linux", "small", "big").Cluster("Bare")
	w.Do(ann, pipedomain.PipelineCreated{Organization: "acme", Name: "P", Cluster: "Linux", Repository: repo, Configuration: configuration, Options: options})
	return w, acme
}

func built(change func(b *builddomain.BuildCreated)) builddomain.BuildCreated {
	b := builddomain.BuildCreated{Organization: "acme", Pipeline: "p", Commit: "HEAD", Branch: "main"}
	if change != nil {
		change(&b)
	}
	return b
}

type refusal struct {
	name    string
	actor   string
	event   eventlog.Payload
	err     error
	mention string
}

func (r refusal) try(t *testing.T, w *story.World) {
	t.Helper()
	if err := w.Err(); err != nil {
		t.Fatalf("%s: before it: %v", r.name, err)
	}
	if err := w.Do(r.actor, r.event).Err(); !errors.Is(err, r.err) || !strings.Contains(err.Error(), r.mention) {
		t.Errorf("%s: %v", r.name, err)
	}
}

func TestBuildsThatCantBe(t *testing.T) {
	t.Parallel()
	null, invalid, todo := pipedomain.Options{}, eventlog.ErrInvalid, orgdomain.ErrNotImplemented
	const make1 = "steps: [{command: make}]"
	for _, c := range []struct {
		refusal

		configuration string
		options       pipedomain.Options
	}{
		{refusal{"by no member", eve, built(nil), eventlog.ErrNotAllowed, "administer"}, make1, null},
		{refusal{"by the harness", twin, built(nil), eventlog.ErrNotAllowed, ""}, make1, null},
		{refusal{"of no pipeline", ann, built(func(b *builddomain.BuildCreated) { b.Pipeline = "x" }), eventlog.ErrReference, `"x"`}, make1, null},
		{refusal{"of no commit", ann, built(func(b *builddomain.BuildCreated) { b.Commit = " " }), invalid, "commit can't be blank"}, make1, null},
		{refusal{"of no branch", ann, built(func(b *builddomain.BuildCreated) { b.Branch = "" }), invalid, "branch can't be blank"}, make1, null},
		{refusal{"for no member", ann, built(func(b *builddomain.BuildCreated) { b.Author = eve }), eventlog.ErrReference, eve}, make1, null},
		{refusal{"from nowhere", ann, built(func(b *builddomain.BuildCreated) { b.Source = "moon" }), invalid, "moon"}, make1, null},
		{refusal{"by a trigger step", ann, built(func(b *builddomain.BuildCreated) { b.Source = "trigger_job" }), todo, "trigger"}, make1, null},
		{refusal{"with no steps", ann, built(nil), todo, "no steps"}, "steps: []", null},
		{refusal{"with a cycle", ann, built(nil), todo, "wait for each other"}, "steps: [{command: a, key: a, depends_on: a}]", null},
		{refusal{"for a queue that isn't", ann, built(nil), todo, "steps[1]: its cluster has no queue `x`"}, "steps: [{command: a}, {command: b, agents: {queue: x}}]", null},
		{refusal{"for two queues", ann, built(nil), todo, "several"}, "steps: [{command: a, agents: [queue=small, queue=big]}]", null},
		{refusal{"with agents that may add up", ann, built(nil), todo, "without the pipeline's `os`"}, "{agents: {os: linux}, steps: [{command: a, agents: {queue: big}}]}", null},
		{refusal{"with a condition", ann, built(nil), todo, "condition"}, make1, pipedomain.Options{ProviderSettings: pipedomain.Settings{"filter_enabled": true}}},
		{refusal{"that says to skip it", ann, built(func(b *builddomain.BuildCreated) { b.Message = new("Typos\n\n[skip ci]") }), invalid, "ci_skip"}, make1, null},
		{refusal{"of a branch, turned off", ann, built(nil), invalid, "branches_disabled"}, make1, pipedomain.Options{ProviderSettings: pipedomain.Settings{"build_branches": false}}},
		{refusal{"of another branch", ann, built(nil), invalid, "branch_mismatch"}, make1, pipedomain.Options{BranchConfiguration: pipedomain.Nullable[string]{Given: true, Value: new("rel/*")}}},
	} {
		w, _ := world(c.configuration, c.options)
		c.try(t, w)
	}

	w, _ := world(make1, null)
	w.Do(ann, pipedomain.PipelineArchived{Organization: "acme", Pipeline: "p"})
	refusal{"of an archived pipeline", ann, built(nil), invalid, "archived"}.try(t, w)
	w, _ = world(make1, null)
	w.Do(ann, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "p", Cluster: pipedomain.Nullable[string]{Given: true, Value: new("Bare")}})
	refusal{"where there is no default queue", ann, built(nil), todo, "no default"}.try(t, w)
}

// TestFiltersIgnored: "These codes aren't returned when ignore_pipeline_branch_filters
// is true, because the build skips these checks".
func TestFiltersIgnored(t *testing.T) {
	t.Parallel()
	w, _ := world("steps: [{command: a}]", pipedomain.Options{
		BranchConfiguration: pipedomain.Nullable[string]{Given: true, Value: new("rel/*")},
		ProviderSettings:    pipedomain.Settings{"build_branches": false, "filter_enabled": true},
	})
	if err := w.Do(ann, built(func(b *builddomain.BuildCreated) { b.IgnoreFilters, b.Message = true, new("[skip ci]") })).Err(); err != nil {
		t.Error(err)
	}
}

// TestIntermediateBuilds: a build that would skip or cancel an earlier one is refused,
// and any other of such a pipeline is made.
func TestIntermediateBuilds(t *testing.T) {
	t.Parallel()
	on := pipedomain.Options{SkipQueuedBranchBuilds: new(true), CancelRunningBranchBuilds: new(true),
		SkipQueuedBranchBuildsFilter: pipedomain.Nullable[string]{Given: true, Value: new("!rel/*")}}
	todo := orgdomain.ErrNotImplemented
	w, acme := world("steps: [{command: a}]", on)
	acme.Build("p", "main", "HEAD", "1")
	acme.Build("p", "dev", "HEAD", "2").Run(0, 0)
	acme.Build("p", "dev", "HEAD", "3")
	acme.Build("p", "rel/1", "HEAD", "4")
	acme.Build("p", "rel/1", "HEAD", "5")
	refusal{"over a queued one", ann, built(nil), todo, "would be skipped"}.try(t, w)
	for name, steps := range map[string]string{"running": "[{command: a}]", "blocked": "[{command: a}, {block: b, blocked_state: running}]"} {
		w, acme = world("steps: "+steps, on)
		b := acme.Build("p", "main", "HEAD", "1").Accept(0).Start(0)
		if name == "blocked" {
			b.Finish(0, 0)
		}
		refusal{"over one that is " + name, ann, built(nil), todo, "would be cancelled"}.try(t, w)
	}
}

func TestReportsThatCantBe(t *testing.T) {
	t.Parallel()
	ref := func(build, job int) builddomain.JobRef {
		return builddomain.JobRef{Organization: "acme", Pipeline: "p", Build: build, Job: &job}
	}
	invalid := eventlog.ErrInvalid
	const configuration = `steps: [{command: a, retry: {automatic: [{exit_status: 3, limit: 0}, {exit_status: [3, 4]}, {signal: kill, signal_reason: agent_stop, limit: 1}]}}, wait, {command: b, agents: {queue: big}}]`
	for _, c := range []struct {
		refusal

		before func(b *story.Build, w *story.World)
	}{
		{refusal{"by a user", ann, builddomain.JobAccepted{JobRef: ref(1, 0)}, eventlog.ErrNotAllowed, "agents"}, nil},
		{refusal{"of no build", twin, builddomain.JobAccepted{JobRef: ref(2, 0)}, eventlog.ErrReference, "no build 2"}, nil},
		{refusal{"of build 0", twin, builddomain.JobAccepted{JobRef: ref(0, 0)}, eventlog.ErrReference, "no build 0"}, nil},
		{refusal{"of no job", twin, builddomain.JobAccepted{JobRef: ref(1, 3)}, eventlog.ErrReference, "no job 3"}, nil},
		{refusal{"of job -1", twin, builddomain.JobAccepted{JobRef: ref(1, -1)}, eventlog.ErrReference, "no job -1"}, nil},
		{refusal{"a wait taken", twin, builddomain.JobAccepted{JobRef: ref(1, 1)}, invalid, "is waiting"}, nil},
		{refusal{"one that waits", twin, builddomain.JobAccepted{JobRef: ref(1, 2)}, invalid, "is waiting"}, nil},
		{refusal{"begun before it is taken", twin, builddomain.JobStarted{JobRef: ref(1, 0)}, invalid, "is scheduled"}, nil},
		{refusal{"taken twice", twin, builddomain.JobAccepted{JobRef: ref(1, 0)}, invalid, "is accepted"}, func(b *story.Build, _ *story.World) { b.Accept(0) }},
		{refusal{"ended before it begins", twin, builddomain.JobFinished{JobRef: ref(1, 0), ExitStatus: new(0)}, invalid, "is accepted"}, func(b *story.Build, _ *story.World) { b.Accept(0) }},
		{refusal{"with no status", twin, builddomain.JobFinished{JobRef: ref(1, 0)}, invalid, "exit_status"}, begun},
		{refusal{"with a status too many", twin, builddomain.JobFinished{JobRef: ref(1, 0), ExitStatus: new(256)}, invalid, "exit_status"}, begun},
		{refusal{"with no such reason", twin, builddomain.JobFinished{JobRef: ref(1, 0), ExitStatus: new(1), SignalReason: "x"}, invalid, "signal_reason"}, begun},
		{refusal{"one that is retried", twin, builddomain.JobFinished{JobRef: ref(1, 0), ExitStatus: new(4)}, orgdomain.ErrNotImplemented, "retries"}, begun},
		{refusal{"one retried for its signal", twin, builddomain.JobFinished{JobRef: ref(1, 0), ExitStatus: new(9), Signal: "SIGKILL", SignalReason: "agent_stop"}, orgdomain.ErrNotImplemented, "retries"}, begun},
		{refusal{"ended twice", twin, builddomain.JobFinished{JobRef: ref(1, 0), ExitStatus: new(0)}, invalid, "is finished"}, func(b *story.Build, _ *story.World) { b.Run(0, 0) }},
		{refusal{"taken once cancelled", twin, builddomain.JobAccepted{JobRef: ref(1, 0)}, invalid, "is canceled"}, func(b *story.Build, _ *story.World) { b.Cancel() }},
		{refusal{"cancelled twice", ann, builddomain.BuildCanceled{BuildRef: ref(1, 0).BuildRef}, invalid, "canceled can't be cancelled"}, func(b *story.Build, _ *story.World) { b.Cancel() }},
		{refusal{"cancelled for no reason there is", ann, builddomain.BuildCanceled{BuildRef: ref(1, 0).BuildRef, Reason: "maximum_lifetime_reached"}, invalid, "reason"}, nil},
		{refusal{"cancelled by no member", eve, builddomain.BuildCanceled{BuildRef: ref(1, 0).BuildRef}, eventlog.ErrNotAllowed, ""}, nil},
		{refusal{"from a paused queue", twin, builddomain.JobAccepted{JobRef: ref(1, 2)}, invalid, `"big" is paused`}, func(b *story.Build, w *story.World) {
			b.Run(0, 0)
			w.Do(ann, pipedomain.QueueDispatchPaused{Organization: "acme", Cluster: "Linux", Queue: "big"})
		}},
	} {
		w, acme := world(configuration, pipedomain.Options{})
		b := acme.Build("p", "main", "HEAD", "Try")
		if c.before != nil {
			c.before(b, w)
		}
		c.try(t, w)
	}
	// The first rule that matches is the one: a limit of 0 is no retry. A signal of
	// another reason, and -1, match none.
	for _, exit := range []builddomain.JobFinished{{ExitStatus: new(3)}, {ExitStatus: new(9), Signal: "SIGKILL"}, {ExitStatus: new(-1), Signal: "kill", SignalReason: "agent_stop"}} {
		w, acme := world(configuration, pipedomain.Options{})
		acme.Build("p", "main", "HEAD", "Try").Accept(0).Start(0)
		exit.JobRef = ref(1, 0)
		if err := w.Do(twin, exit).Err(); err != nil {
			t.Errorf("%d: %v", *exit.ExitStatus, err)
		}
	}
	// "Automatic retries never run … for any job in a canceled build."
	w, acme := world(configuration, pipedomain.Options{})
	acme.Build("p", "main", "HEAD", "Try").Accept(0).Start(0).Cancel().Finish(0, 4)
	if err := w.Err(); err != nil {
		t.Error(err)
	}
}

func begun(b *story.Build, _ *story.World) { b.Accept(0).Start(0) }

// TestBuildsKeepTheirPipeline: builds are numbered from 1, are of the steps that the
// pipeline had, stay with it when its slug changes, and go when it does.
func TestBuildsKeepTheirPipeline(t *testing.T) {
	t.Parallel()
	w, acme := world("steps: [{command: a}]", pipedomain.Options{})
	acme.Build("p", "main", "HEAD", "1")
	w.Do(ann, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "p", Name: new("Q"), Configuration: new("steps: [{command: a}, {command: b}]")})
	acme.Build("q", "main", "HEAD", "2")
	acme.TheBuild("q", 1).Run(0, 0)
	acme.TheBuild("q", 2).Run(1, 0)
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	w.Do(ann, pipedomain.PipelineDeleted{Organization: "acme", Pipeline: "q"})
	acme.Pipeline("Q", "Linux", repo, "steps: [{command: a}]")
	refusal{"of the deleted one", ann, builddomain.BuildCanceled{Organization: "acme", Pipeline: "q", Build: 2}, eventlog.ErrReference, "no build 2"}.try(t, w)
}

func TestDefaultsOfTheTopLevel(t *testing.T) {
	t.Parallel()
	queues := map[string]bool{"small": false, "big": true}
	read := func(configuration string, clustered bool) builddomain.Planned {
		t.Helper()
		p, refusals := builddomain.PlanSteps(pipedomain.Buildable{Configuration: configuration, Clustered: clustered, Queues: queues, DefaultQueue: "small"})
		if len(refusals) > 0 {
			t.Fatalf("%v", refusals)
		}
		return p
	}
	p := read("{agents: {queue: big}, priority: 7, steps: [{command: a}, {command: b, priority: 0, agents: {queue: small, os: linux}}, wait]}", true)
	if a, b := p.Steps[0].Command, p.Steps[1].Command; *a.Priority != 7 || a.Agents[0] != "queue=big" || *b.Priority != 0 || len(b.Agents) != 2 {
		t.Errorf("%+v, %+v", a, b)
	}
	if got := strings.Join(p.Queues, ","); got != "big,small," {
		t.Errorf("their queues: %s", got)
	}
	if got := strings.Join(read("steps: [{command: a}, {command: b, skip: true, agents: {queue: none}}, {block: c}]", true).Queues, ","); got != "small,," {
		t.Errorf("by default: %s", got)
	}
	if got := strings.Join(read("steps: [{command: a, agents: {queue: none}}]", false).Queues, ","); got != "" {
		t.Errorf("in no cluster: %s", got)
	}
}
