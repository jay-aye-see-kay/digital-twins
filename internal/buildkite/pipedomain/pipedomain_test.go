package pipedomain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const (
	alice = "alice@acme.test"
	eve   = "eve@else.test"
	acme  = "acme"
	repo  = "git@github.com:acme/api.git"
	yaml  = "steps:\n  - command: make\n"
)

// world is acme with a cluster, a paused queue in it and two pipelines, one archived,
// and another organisation of eve's that has the same names.
func world() *story.World {
	w := story.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).User(alice, "Alice").User(eve, "Eve")
	w.Organization("other", "Other", eve).Cluster("Linux", "small").Pipeline("API", "Linux", repo, yaml)
	w.Organization(acme, "Acme", alice).Cluster("Linux", "small", "stopped").
		Pipeline("API", "Linux", repo, yaml).Pipeline("Old", "Linux", repo, yaml)
	return w.Do(alice, pipedomain.QueueDispatchPaused{Organization: acme, Cluster: "Linux", Queue: "stopped"}).
		Do(alice, pipedomain.PipelineArchived{Organization: acme, Pipeline: "old"})
}

func created(change func(*pipedomain.PipelineCreated)) pipedomain.PipelineCreated {
	p := pipedomain.PipelineCreated{Organization: acme, Name: "New", Cluster: "Linux", Repository: repo, Configuration: yaml}
	change(&p)
	return p
}

func updated(change func(*pipedomain.PipelineUpdated)) pipedomain.PipelineUpdated {
	p := pipedomain.PipelineUpdated{Organization: acme, Pipeline: "api"}
	change(&p)
	return p
}

type refusal struct {
	name  string
	p     eventlog.Payload
	want  error
	words string
}

func clusterRefusals() []refusal {
	queue := func(key string) pipedomain.QueueCreated {
		return pipedomain.QueueCreated{Organization: acme, Cluster: "Linux", Key: key}
	}
	return []refusal{
		{"a cluster with no name", pipedomain.ClusterCreated{Organization: acme, Name: " "}, eventlog.ErrInvalid, "has a name"},
		{"a cluster's name in use", pipedomain.ClusterCreated{Organization: acme, Name: "Linux"}, eventlog.ErrExists, "Linux"},
		{"a color that isn't one", pipedomain.ClusterCreated{Organization: acme, Name: "C", Color: new("red")}, orgdomain.ErrNotImplemented, "color"},
		{"a cluster there isn't", pipedomain.ClusterUpdated{Organization: acme, Cluster: "Mac", DefaultQueue: "small"}, eventlog.ErrReference, "Mac"},
		{"a default queue there isn't", pipedomain.ClusterUpdated{Organization: acme, Cluster: "Linux", DefaultQueue: "big"}, eventlog.ErrReference, "big"},
		{"a queue in a cluster there isn't", pipedomain.QueueCreated{Organization: acme, Cluster: "Mac", Key: "a"}, eventlog.ErrReference, "Mac"},
		{"a queue with no key", queue(""), eventlog.ErrInvalid, "key can't be blank"},
		{"a key of other characters", queue("a.b"), eventlog.ErrInvalid, "can only contain"},
		{"a key too long", queue(strings.Repeat("k", 101)), eventlog.ErrInvalid, "maximum is 100"},
		{"a key in use", queue("small"), eventlog.ErrInvalid, "taken"},
		{"an affinity there isn't", pipedomain.QueueCreated{Organization: acme, Cluster: "Linux", Key: "a", RetryAgentAffinity: "any"}, eventlog.ErrInvalid, "affinity"},
		{"pausing twice", pipedomain.QueueDispatchPaused{Organization: acme, Cluster: "Linux", Queue: "stopped"}, eventlog.ErrInvalid, "already paused"},
		{"pausing what there isn't", pipedomain.QueueDispatchPaused{Organization: acme, Cluster: "Linux", Queue: "big"}, eventlog.ErrReference, "big"},
		{"resuming what isn't paused", pipedomain.QueueDispatchResumed{Organization: acme, Cluster: "Linux", Queue: "small"}, eventlog.ErrInvalid, "not paused"},
	}
}

func pipelineRefusals() []refusal {
	option := func(o pipedomain.Options) eventlog.Payload {
		return created(func(p *pipedomain.PipelineCreated) { p.Options = o })
	}
	setting := func(name string, value any) eventlog.Payload {
		return option(pipedomain.Options{ProviderSettings: pipedomain.Settings{name: value}})
	}
	configured := func(text string) eventlog.Payload {
		return created(func(p *pipedomain.PipelineCreated) { p.Configuration = text })
	}
	tags := strings.Split(strings.Repeat("t,", 10)+"t", ",")
	for i := range tags {
		tags[i] += string(rune('a' + i))
	}
	invalid, twin, reference := eventlog.ErrInvalid, orgdomain.ErrNotImplemented, eventlog.ErrReference
	return []refusal{
		{"no name", created(func(p *pipedomain.PipelineCreated) { p.Name = "" }), invalid, "name can't be blank"},
		{"a name in use", created(func(p *pipedomain.PipelineCreated) { p.Name = "API" }), invalid, "name has already been taken"},
		{"an archived one's name", created(func(p *pipedomain.PipelineCreated) { p.Name = "Old" }), invalid, "name has already been taken"},
		{"a slug in use", created(func(p *pipedomain.PipelineCreated) { p.Slug = new("api") }), invalid, "slug has already been taken"},
		{"a cluster there isn't", created(func(p *pipedomain.PipelineCreated) { p.Cluster = "Mac" }), reference, "Mac"},
		{"no repository", created(func(p *pipedomain.PipelineCreated) { p.Repository = "" }), invalid, "repository can't be blank"},
		{"another provider", created(func(p *pipedomain.PipelineCreated) { p.Repository = "git@gitlab.com:a/b.git" }), twin, "github.com"},
		{"no configuration", configured(" \n"), invalid, "Step configuration is missing"},
		{"one that isn't YAML", configured("steps: ["), invalid, "malformed"},
		{"steps that aren't read", configured("steps: [{trigger: x}]"), twin, "step-waits"},
		{"Buildkite's reason before the twin's", configured("steps: [{trigger: x}, {command: a, key: k}, {command: b, key: k}]"), invalid, "has already been used"},
		{"eleven tags", option(pipedomain.Options{Tags: tags}), invalid, "maximum is 10"},
		{"a long tag", option(pipedomain.Options{Tags: []string{strings.Repeat("é", 129)}}), invalid, "maximum is 128"},
		{"a tag twice", option(pipedomain.Options{Tags: []string{"a", "a"}}), twin, "tags"},
		{"more time than a step may have", option(pipedomain.Options{DefaultCommandStepTimeout: new(1 << 31)}), twin, "default_command_step_timeout"},
		{"no time at all", option(pipedomain.Options{MaximumCommandStepTimeout: new(0)}), twin, "maximum_command_step_timeout"},
		{"a color", option(pipedomain.Options{Color: new("#fff")}), twin, "color"},
		{"a setting nobody has", setting("build_moon", true), twin, "build_moon"},
		{"GitLab's", setting("build_pull_request_merge", true), twin, "build_pull_request_merge"},
		{"a flag that isn't one", setting("build_tags", "yes"), invalid, "true or false"},
		{"a text that isn't one", setting("filter_condition", nil), invalid, "must be a string"},
		{"a mode there isn't", setting("trigger_mode", "push"), invalid, "not included"},
		{"a command of two words", setting("issue_comment_command_word", "/bk review"), invalid, "single word"},

		{"updating what there isn't", updated(func(p *pipedomain.PipelineUpdated) { p.Pipeline = "none" }), reference, "none"},
		{"updating an archived one", updated(func(p *pipedomain.PipelineUpdated) { p.Pipeline = "old" }), invalid, "read-only"},
		{"moving it nowhere", updated(func(p *pipedomain.PipelineUpdated) {
			p.Cluster = pipedomain.Nullable[string]{Given: true, Value: new("Mac")}
		}), reference, "Mac"},
		{"another's name", updated(func(p *pipedomain.PipelineUpdated) { p.Name = new("Old") }), invalid, "name has already been taken"},
		{"another's slug", updated(func(p *pipedomain.PipelineUpdated) { p.Slug = new("old") }), invalid, "slug has already been taken"},
		{"no repository any more", updated(func(p *pipedomain.PipelineUpdated) { p.Repository = new("") }), invalid, "repository"},
		{"no steps any more", updated(func(p *pipedomain.PipelineUpdated) { p.Configuration = new("") }), invalid, "configuration"},
		{"an option of a bad kind", updated(func(p *pipedomain.PipelineUpdated) { p.Color = new("") }), twin, "color"},
		{"archiving twice", pipedomain.PipelineArchived{Organization: acme, Pipeline: "old"}, invalid, "already archived"},
		{"archiving what there isn't", pipedomain.PipelineArchived{Organization: acme, Pipeline: "none"}, reference, "none"},
		{"unarchiving what isn't", pipedomain.PipelineUnarchived{Organization: acme, Pipeline: "api"}, invalid, "not archived"},
		{"deleting what there isn't", pipedomain.PipelineDeleted{Organization: acme, Pipeline: "none"}, reference, "none"},
	}
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	for _, c := range append(clusterRefusals(), pipelineRefusals()...) {
		w := world()
		if err := w.Err(); err != nil {
			t.Fatal(err)
		}
		err := w.Do(alice, c.p).Err()
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%s: %v, want %v with %q", c.name, err, c.want, c.words)
		}
		if !errors.Is(c.want, orgdomain.ErrNotImplemented) && errors.Is(err, orgdomain.ErrNotImplemented) {
			t.Errorf("%s: %v, which isn't the twin's to refuse", c.name, err)
		}
	}
}

// TestByAnAdministrator: nobody else makes or changes anything, the harness included,
// as Buildkite shows who did.
func TestByAnAdministrator(t *testing.T) {
	t.Parallel()
	for _, p := range []eventlog.Payload{
		pipedomain.ClusterCreated{Organization: acme, Name: "C"},
		pipedomain.QueueDispatchPaused{Organization: acme, Cluster: "Linux", Queue: "small"},
		created(func(*pipedomain.PipelineCreated) {}),
		pipedomain.PipelineDeleted{Organization: acme, Pipeline: "api"},
	} {
		for _, actor := range []string{eve, eventlog.HarnessActor, "nobody@x"} {
			if err := world().Do(actor, p).Err(); !errors.Is(err, eventlog.ErrNotAllowed) {
				t.Errorf("%s by %s: %v", p.EventType(), actor, err)
			}
		}
		if err := world().Do("ALICE@acme.test", p).Err(); err != nil {
			t.Error(err)
		}
	}
	if err := world().Do(alice, pipedomain.ClusterCreated{Organization: "none", Name: "C"}).Err(); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("in an organisation there isn't: %v", err)
	}
}

// TestNamesAreFreedAndKept: a name and a slug are free once their pipeline has gone or
// has others, and a pipeline can be told its own again.
func TestNamesAreFreedAndKept(t *testing.T) {
	t.Parallel()
	w := world().
		Do(alice, updated(func(p *pipedomain.PipelineUpdated) { p.Name, p.Slug = new("API"), new("api") })).
		Do(alice, updated(func(p *pipedomain.PipelineUpdated) { p.Name = new("Web") })).
		Do(alice, created(func(p *pipedomain.PipelineCreated) { p.Name = "API" })).
		Do(alice, pipedomain.PipelineDeleted{Organization: acme, Pipeline: "api"}).
		Do(alice, created(func(p *pipedomain.PipelineCreated) { p.Name, p.Slug = "API", new("api") })).
		Do(alice, pipedomain.PipelineArchived{Organization: acme, Pipeline: "web"}).
		Do(alice, pipedomain.PipelineDeleted{Organization: acme, Pipeline: "web"}).
		Do(alice, pipedomain.PipelineUnarchived{Organization: acme, Pipeline: "old"}).
		Do(alice, pipedomain.PipelineArchived{Organization: acme, Pipeline: "old"})
	if err := w.Err(); err != nil {
		t.Error(err)
	}
}
