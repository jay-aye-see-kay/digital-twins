// Package story is a fluent builder of stories about Buildkite: the small worlds
// that tests and seeds are made of.
//
//	w := story.New(t0)
//	w.User("alice@acme.test", "Alice")
//	acme := w.Organization("acme", "Acme", "alice@acme.test")
//	acme.Token("alice@acme.test", "alice-token", "read_user", "read_builds")
//	acme.Cluster("Default cluster", "default", "deploy")
//	acme.Pipeline("API", "Default cluster", "git@github.com:acme/api.git", "steps: [{command: make}]")
//	acme.Build("api", "main", "HEAD", "Try it").Run(0, 1)
//	seed, err := w.JSONL()
//
// It has no rules of its own. Every step appends an event to a real log with the
// twin's domains, so what the twin would refuse, the story does. The first failure
// is kept, and every later step does nothing: Err and what reads the story out
// report it.
//
// Time is a cursor: it begins at the time given to New and moves one second on
// after each event. At and Wait move it, and Step changes the second.
//
// Each step is caused by who would cause it. Do appends any event as anybody, for
// what has no method here.
package story

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrStory means the story can't be told. It wraps the log's own error.
var ErrStory = errors.New("invalid story")

// World is a story being told. Create one with New.
type World struct {
	log    *eventlog.Log
	cursor time.Time
	step   time.Duration
	builds map[[2]string]int // how many each pipeline has had, by its organisation and slug
	err    error
}

// New begins a story at a time: whole seconds in UTC.
func New(start time.Time) *World {
	w := &World{cursor: start, step: time.Second, builds: map[[2]string]int{}}
	w.log, w.err = eventlog.New(nil, twin.Domains)
	return w
}

// Do appends an event as an actor.
func (w *World) Do(actor string, p eventlog.Payload) *World {
	if w.err != nil {
		return w
	}
	if _, err := w.log.Append(eventlog.Draft{Actor: actor, At: w.cursor, Payload: p}); err != nil {
		w.err = fmt.Errorf("%w: %s by %q at %s: %w", ErrStory, p.EventType(), actor, w.cursor.Format(time.RFC3339), err)
		return w
	}
	if made, ok := p.(builddomain.BuildCreated); ok {
		w.builds[[2]string{made.Organization, made.Pipeline}]++
	}
	w.cursor = w.cursor.Add(w.step)
	return w
}

// At sets the time of the next event.
func (w *World) At(t time.Time) *World {
	w.cursor = t
	return w
}

// Wait moves the time of the next event on.
func (w *World) Wait(d time.Duration) *World { return w.At(w.cursor.Add(d)) }

// Step sets how far time moves after each event: 0 for the same second.
func (w *World) Step(d time.Duration) *World {
	w.step = d
	return w
}

// Err is the first failure, or nil.
func (w *World) Err() error { return w.err }

// JSONL is the story as a seed.
func (w *World) JSONL() ([]byte, error) {
	if w.err != nil {
		return nil, w.err
	}
	var b bytes.Buffer
	if err := w.log.Save(&b); err != nil {
		return nil, fmt.Errorf("save story: %w", err)
	}
	return b.Bytes(), nil
}

// User has a person sign up.
func (w *World) User(email, name string) *World {
	return w.Do(email, orgdomain.UserCreated{Email: email, Name: name})
}

// Organization has a user make an organisation, which they then administer.
func (w *World) Organization(slug, name, by string) *Organization {
	w.Do(by, orgdomain.OrganizationCreated{Slug: slug, Name: name})
	return w.TheOrganization(slug, by)
}

// TheOrganization is one that there is, as one of its administrators speaks of it.
func (w *World) TheOrganization(slug, by string) *Organization {
	return &Organization{w: w, slug: slug, admin: by}
}

// Organization is an organisation of the story, whose steps its first
// administrator takes.
type Organization struct {
	w           *World
	slug, admin string
}

// Admin adds a user to the organisation as an administrator.
func (o *Organization) Admin(email string) *Organization {
	o.w.Do(o.admin, orgdomain.MemberAdded{Organization: o.slug, User: email, Role: orgdomain.Admin})
	return o
}

// Token has a member make themselves a token for the organisation that never
// expires, described by its own text. One that differs is told with Do.
func (o *Organization) Token(email, token string, scopes ...string) *Organization {
	o.w.Do(email, orgdomain.APITokenIssued{Token: token, User: email, Organization: o.slug, Description: token, Scopes: append([]string{}, scopes...)})
	return o
}

// Cluster makes a cluster and self-hosted queues in it. The first of them is its
// default, as it is of a cluster made in Buildkite's interface.
func (o *Organization) Cluster(name string, queues ...string) *Organization {
	o.w.Do(o.admin, pipedomain.ClusterCreated{Organization: o.slug, Name: name})
	for i, key := range queues {
		o.w.Do(o.admin, pipedomain.QueueCreated{Organization: o.slug, Cluster: name, Key: key})
		if i == 0 {
			o.w.Do(o.admin, pipedomain.ClusterUpdated{Organization: o.slug, Cluster: name, DefaultQueue: key})
		}
	}
	return o
}

// Pipeline makes a pipeline, with Buildkite's defaults and the slug of its name. One
// that differs is told with Do.
func (o *Organization) Pipeline(name, cluster, repository, configuration string) *Organization {
	o.w.Do(o.admin, pipedomain.PipelineCreated{Organization: o.slug, Name: name, Cluster: cluster, Repository: repository, Configuration: configuration})
	return o
}

// Build has the administrator ask for a build of a pipeline, by its slug. One that
// differs is told with Do, and spoken of with TheBuild, as is one of a pipeline whose
// slug has changed.
func (o *Organization) Build(pipeline, branch, commit, message string) *Build {
	o.w.Do(o.admin, builddomain.BuildCreated{Organization: o.slug, Pipeline: pipeline, Commit: commit, Branch: branch, Message: &message})
	return o.TheBuild(pipeline, o.w.builds[[2]string{o.slug, pipeline}])
}

// TheBuild is a build that there is, by its number.
func (o *Organization) TheBuild(pipeline string, number int) *Build {
	return &Build{o: o, ref: builddomain.BuildRef{Organization: o.slug, Pipeline: pipeline, Build: number}}
}

// Build is a build of the story. Its jobs are spoken of by their places in it, from 0.
type Build struct {
	o   *Organization
	ref builddomain.BuildRef
}

func (b *Build) job(n int) builddomain.JobRef {
	return builddomain.JobRef{BuildRef: b.ref, Job: &n}
}

// Accept has an agent take a job, which the harness tells of.
func (b *Build) Accept(job int) *Build {
	b.o.w.Do(eventlog.HarnessActor, builddomain.JobAccepted{JobRef: b.job(job)})
	return b
}

// Start has the agent that took a job begin it.
func (b *Build) Start(job int) *Build {
	b.o.w.Do(eventlog.HarnessActor, builddomain.JobStarted{JobRef: b.job(job)})
	return b
}

// Finish has a job that runs end with an exit status.
func (b *Build) Finish(job, exit int) *Build {
	b.o.w.Do(eventlog.HarnessActor, builddomain.JobFinished{JobRef: b.job(job), ExitStatus: &exit})
	return b
}

// Run has a job taken, begun and ended.
func (b *Build) Run(job, exit int) *Build { return b.Accept(job).Start(job).Finish(job, exit) }

// Cancel has the administrator stop the build over the API.
func (b *Build) Cancel() *Build {
	b.o.w.Do(b.o.admin, builddomain.BuildCanceled{BuildRef: b.ref})
	return b
}
