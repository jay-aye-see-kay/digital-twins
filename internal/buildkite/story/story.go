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
// An agent that is named takes a job and leaves a log and more:
//
//	acme.Agent("ci-1", "Default cluster", "queue=deploy")
//	acme.Build("api", "main", "HEAD", "Try it").By("ci-1").Accept(0).Start(0).
//		Log(0, "--- Tests\n").Upload(0, "steps: [{command: deploy}]").Finish(0, 0)
//
// It has no rules of its own. Every step is a write to the engine with the twin's
// modules, so what the twin would refuse, the story does. The first failure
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
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/storyline"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrStory means the story can't be told. It wraps the module's own error.
var ErrStory = storyline.ErrStory

// World is a story being told. Create one with New.
type World struct {
	line   *storyline.Line
	builds map[[2]string]int // how many each pipeline has had, by its organisation and slug
}

// New begins a story at a time: whole seconds in UTC.
func New(start time.Time) *World { return WithBlobs(start, blob.InlineOnly{}) }

// WithBlobs is New for a story that names logs and artifacts too large for their events,
// which are in blobs already.
func WithBlobs(start time.Time, blobs blob.Source) *World {
	return &World{line: storyline.New(start, twin.Modules(blobs)...), builds: map[[2]string]int{}}
}

// Do has an actor do something.
func (w *World) Do(actor string, p eventlog.Payload) *World {
	w.line.Append(actor, p)
	if made, ok := p.(builddomain.BuildCreated); ok && w.line.Err() == nil {
		w.builds[[2]string{made.Organization, made.Pipeline}]++
	}
	return w
}

// At sets the time of the next event.
func (w *World) At(t time.Time) *World {
	w.line.At(t)
	return w
}

// Wait moves the time of the next event on.
func (w *World) Wait(d time.Duration) *World {
	w.line.Wait(d)
	return w
}

// Step sets how far time moves after each event: 0 for the same second.
func (w *World) Step(d time.Duration) *World {
	w.line.Step(d)
	return w
}

// Err is the first failure, or nil.
func (w *World) Err() error { return w.line.Err() } //nolint:wrapcheck // the story's own failure

// JSONL is the story as a seed.
func (w *World) JSONL() ([]byte, error) { return w.line.JSONL() } //nolint:wrapcheck // the story's own failure

// Image is the world that the story comes to, for a twin to go on from.
func (w *World) Image() (*projection.Image, error) { return w.line.Image() } //nolint:wrapcheck // the story's own failure

// Events are what was told so far, without what the twin made of it by itself.
func (w *World) Events() []eventlog.Event { return w.line.Events() }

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

// Agent has the administrator start an agent in a cluster, with tags such as
// queue=deploy. One that differs is told with Do.
func (o *Organization) Agent(name, cluster string, tags ...string) *Organization {
	o.w.Do(o.admin, builddomain.AgentConnected{Organization: o.slug, Name: name, Cluster: cluster, Tags: tags})
	return o
}

// Webhook has the administrator add a webhook notification service for some events of all
// pipelines, which proves itself with a token. One that differs is told with Do.
func (o *Organization) Webhook(url, token string, events ...string) *Organization {
	o.w.Do(o.admin, hookdomain.ServiceCreated{Organization: o.slug, Provider: hookdomain.Provider, URL: &url, Token: &token, Events: events})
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
	return &Build{o: o, ref: builddomain.BuildRef{Organization: o.slug, Pipeline: pipeline, Build: number}, reporter: eventlog.HarnessActor}
}

// Build is a build of the story. Its jobs are spoken of by their numbers, in the order
// they were made, from 0.
type Build struct {
	o        *Organization
	ref      builddomain.BuildRef
	reporter string // of its jobs: an actor
}

// By is the build as an agent reports of its jobs, by its name. Until then the harness
// does, and says of no agent that it has one.
func (b *Build) By(agent string) *Build {
	return &Build{o: b.o, ref: b.ref, reporter: builddomain.AgentActor(b.o.slug, agent)}
}

func (b *Build) report(p eventlog.Payload) *Build {
	b.o.w.Do(b.reporter, p)
	return b
}

// Job names a job of the build, for an event that Do tells.
func (b *Build) Job(n int) builddomain.JobRef {
	return builddomain.JobRef{BuildRef: b.ref, Job: &n}
}

// Accept has an agent take a job.
func (b *Build) Accept(job int) *Build {
	return b.report(builddomain.JobAccepted{JobRef: b.Job(job)})
}

// Start has the agent that took a job begin it.
func (b *Build) Start(job int) *Build {
	return b.report(builddomain.JobStarted{JobRef: b.Job(job)})
}

// Finish has a job that runs end with an exit status.
func (b *Build) Finish(job, exit int) *Build {
	return b.report(builddomain.JobFinished{JobRef: b.Job(job), ExitStatus: &exit})
}

// Log has a job that runs write to its log.
func (b *Build) Log(job int, text string) *Build {
	return b.report(builddomain.JobLogWritten{JobRef: b.Job(job), Log: blob.Text(text)})
}

// Upload has a job that runs add steps to the build, given as YAML or JSON.
func (b *Build) Upload(job int, definition string) *Build {
	return b.report(builddomain.StepsUploaded{JobRef: b.Job(job), Definition: definition})
}

// Artifact has a job that runs leave a file.
func (b *Build) Artifact(job int, path, mimeType, text string) *Build {
	content := blob.Text(text)
	return b.report(builddomain.ArtifactUploaded{JobRef: b.Job(job), Path: path, MimeType: mimeType, Content: &content})
}

// Run has a job taken, begun and ended.
func (b *Build) Run(job, exit int) *Build { return b.Accept(job).Start(job).Finish(job, exit) }

// Unblock has the administrator open a block or an input, with values for its fields, each
// a key and then its value.
func (b *Build) Unblock(job int, fields ...string) *Build {
	p := builddomain.JobUnblocked{JobRef: b.Job(job)}
	for i := 0; i+1 < len(fields); i += 2 {
		if p.Fields == nil {
			p.Fields = map[string]string{}
		}
		p.Fields[fields[i]] = fields[i+1]
	}
	b.o.w.Do(b.o.admin, p)
	return b
}

// Retry has the administrator retry a job, which makes another. What a step's own rules
// retry comes by itself, and is told in no story.
func (b *Build) Retry(job int) *Build {
	b.o.w.Do(b.o.admin, builddomain.JobRetried{JobRef: b.Job(job)})
	return b
}

// CancelJob has the administrator stop one job.
func (b *Build) CancelJob(job int) *Build {
	b.o.w.Do(b.o.admin, builddomain.JobCanceled{JobRef: b.Job(job)})
	return b
}

// Cancel has the administrator stop the build over the API.
func (b *Build) Cancel() *Build {
	b.o.w.Do(b.o.admin, builddomain.BuildCanceled{BuildRef: b.ref})
	return b
}
