// Package builddomain is the domain of builds, of the agents that run their jobs, and
// of what is reported of a job: its progress, its log, the steps it uploads and the
// artifacts it leaves. Its rules are in docs/buildkite.md, "Builds and jobs" and
// "Agents, logs and artifacts".
//
// The events are causes: a build asked for, a job taken, begun and ended, a build
// cancelled, a job unblocked, retried or stopped, and what time brings on by itself (time.go).
// What each job is doing, and the build, is derived (internal/buildkite/jobs).
package builddomain

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Domain checks the events of this package. Create one with New.
type Domain struct {
	org   *orgdomain.Domain
	pipes *pipedomain.Domain
	blobs blob.Source
	// builds are each pipeline's, by its number in pipedomain: a build's own number is
	// one more than its place. Those of a deleted pipeline are never asked for again.
	builds map[int][]*build
	// settings are each organisation's that has set any, by its slug.
	settings map[string]Settings
	line     line  // the builds that time does something to
	owed     *owed // the retry that the last event calls for, or nil
	// agents are those that are connected or stopping, by AgentActor.
	agents map[string]*agent
	roster []*agent // the same, in the order they came
	// rules are the runner rules, which this domain tells of its jobs (runners.go).
	rules *runners.Domain[Outcome]
	all   []*build // in the order they were made
	// last is the time of the last event of this domain's, and turn its number.
	last time.Time
	turn int64
}

type build struct {
	number   int // from 1
	pipeline int // its number (pipedomain)
	// asked is what a rebuild copies, with the configuration that its steps are of.
	asked         BuildCreated
	configuration string
	created       time.Time
	lifetime      time.Time // its end
	due           deadline
	place, order  int // in the line, or -1, and among all builds
	// cluster is that which the pipeline was in, by its number (pipedomain): the build
	// keeps it.
	cluster int
	// made are all the build's jobs by their numbers, in the order they were made: nil
	// for one that an upload replaced. list has the job of each step there is, in the
	// build's order: the latest, where it was retried.
	made, list []*job
	plan       jobs.Plan
	uploads    int
	told       jobs.Told
	now        jobs.Build
}

// job is a job of a build, with what was reported of it.
type job struct {
	number int        // its place among made
	step   steps.Step // with the timeout that it has
	rule   jobs.Step
	queue  string // its key, or empty
	report jobs.Report
	now    jobs.Job
	agent  *agent // who took it, or nil if the harness never said
	log    int64  // bytes
	// started and timedOut are when it did, and expires when it is given up if nobody
	// takes it.
	started, timedOut, expires time.Time
	retries                    Retries
	retried                    bool // there is a later job of the step
	// attempt is how many jobs of the step were before it, and before the agent that had the
	// last of them, if that is known.
	attempt int
	before  *agent
	// scheduled is the time that puts it before others, and place says where in the build it
	// is (Placed).
	scheduled time.Time
	place     string
	// offered is that the runner rules know of it, and left how much of what its rule says it
	// has left by now.
	offered bool
	left    int
	// artifacts are those it has uploaded, by their numbers.
	artifacts []*artifact
}

// add puts planned jobs in the build, after one of the list or, with nil, at its end. They
// expire at a time.
func (b *build) add(p Planned, after *job, expires time.Time) error {
	at := len(b.list)
	for i, j := range b.list {
		if j == after {
			at = i + 1
		}
	}
	list := append(make([]*job, 0, len(b.list)+len(p.Steps)), b.list[:at]...)
	uploader, scheduled := "", b.created
	if after != nil { // "jobs inherit scheduled_at from pipeline upload jobs"
		uploader, scheduled = after.place, after.scheduled
	}
	for i := range p.Steps {
		j := &job{number: len(b.made), step: p.Steps[i], rule: p.Rules[i], queue: p.Queues[i], expires: expires, scheduled: scheduled, place: Placed(uploader, b.uploads, i)}
		if j.step.Command != nil {
			j.retries.Rule = j.step.Command.Retry
		}
		b.made, list = append(b.made, j), append(list, j)
	}
	b.list = append(list, b.list[at:]...)
	plan, err := planOf(b.list)
	b.plan = plan
	return err
}

// Placed is the place of a step in its build: a text that sorts as the build's order is
// and never changes. Those of the configuration count up. What a step uploads comes
// right after it, before what it uploaded earlier, so its place begins with the step's.
func Placed(uploader string, upload, i int) string {
	if uploader == "" {
		return fmt.Sprintf("%04d", i)
	}
	return fmt.Sprintf("%s%03d%03d", uploader, MaxUploads-upload, i)
}

func planOf(list []*job) (jobs.Plan, error) {
	rules := make([]jobs.Step, len(list))
	for i, j := range list {
		rules[i] = j.rule
	}
	return jobs.New(rules) //nolint:wrapcheck // it says what it is
}

func (b *build) derive() {
	reports := make([]jobs.Report, len(b.list))
	for i, j := range b.list {
		reports[i] = j.report
	}
	b.now = b.plan.Derive(reports, b.told)
	for i, j := range b.list {
		j.now, j.report.Turn = b.now.Jobs[i], b.now.Jobs[i].Turn
	}
}

var _ eventlog.Completer = (*Domain)(nil)

// New returns a Domain with nothing in it, that asks org who there is, pipes which
// pipelines, and blobs for the logs and artifacts that events name.
func New(org *orgdomain.Domain, pipes *pipedomain.Domain, blobs blob.Source) *Domain {
	d := &Domain{org: org, pipes: pipes, blobs: blobs, builds: map[int][]*build{}, agents: map[string]*agent{}, settings: map[string]Settings{}}
	d.rules = runners.New(func(o Outcome) error { return o.check(d) }, blobs)
	pipes.OnDelete(d.gone)
	return d
}

// The kinds of refusal that are rules of this domain's, by what is asked for.
const (
	NoBuild    refusal.Kind = "no-build"
	NoJob      refusal.Kind = "no-job"
	NoArtifact refusal.Kind = "no-artifact" // or one that is deleted
	NoAgent    refusal.Kind = "no-agent"    // that is connected

	// Why a build isn't made though nothing is wrong with what was asked: it "doesn't
	// qualify to run".
	MessageSkips     refusal.Kind = "message-skips"
	BranchesDisabled refusal.Kind = "branches-disabled"
	BranchMismatch   refusal.Kind = "branch-mismatch"

	BuildOver refusal.Kind = "build-over" // or blocked: there is nothing to cancel

	NotRetriable   refusal.Kind = "not-retriable" // what the job is, or how it ended
	RetryPast      refusal.Kind = "retry-past-lifetime"
	RetryCanceled  refusal.Kind = "retry-in-canceled-build"
	RetriedAlready refusal.Kind = "already-retried"
	RetryDisabled  refusal.Kind = "retry-disabled" // by its step
	JobQuota       refusal.Kind = "job-quota"
	NothingToRetry refusal.Kind = "nothing-to-retry"

	NotABlock        refusal.Kind = "not-a-block"
	UnblockPast      refusal.Kind = "unblock-past-lifetime"
	UnblockCanceled  refusal.Kind = "unblock-in-canceled-build"
	UnblockedAlready refusal.Kind = "already-unblocked"
	UnblockEarly     refusal.Kind = "not-unblockable-yet"

	CancelNoCommand  refusal.Kind = "cancel-no-command"
	CancelingAlready refusal.Kind = "already-canceling"
	NothingToCancel  refusal.Kind = "nothing-to-cancel"

	AgentLeaving   refusal.Kind = "agent-stopping"
	AgentHeld      refusal.Kind = "agent-paused"
	AgentNotPaused refusal.Kind = "agent-not-paused"
)

// why is a refusal by a rule.
func why(k refusal.Kind, words string) error {
	return refusal.Because(refusal.Reason{Kind: k, Words: words}) //nolint:wrapcheck // it says what it is
}

// missing is the refusal of what names something that isn't there.
func missing(k refusal.Kind, format string, args ...any) error {
	return refusal.Because(refusal.Reason{Kind: k, Words: fmt.Sprintf(format, args...), As: eventlog.ErrReference}) //nolint:wrapcheck // as above
}

// payload is an event of this domain.
type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain, ev eventlog.Event)
}

func payloads() []payload {
	return []payload{
		BuildCreated{}, BuildCanceled{}, BuildLifetimeReached{}, TimeoutsSet{},
		JobUnblocked{}, JobRetried{}, JobsRetried{}, JobCanceled{}, JobTimedOut{}, JobExpired{}, JobAccepted{}, JobStarted{}, JobLogWritten{}, StepsUploaded{}, JobFinished{},
		AgentConnected{}, AgentDisconnected{}, AgentLost{}, AgentStopping{}, AgentPaused{}, AgentResumed{},
		ArtifactUploaded{}, ArtifactDeleted{},
	}
}

// Payloads implements eventlog.Domain.
func (*Domain) Payloads() []eventlog.Payload {
	all := payloads()
	out := make([]eventlog.Payload, len(all))
	for i, p := range all {
		out[i] = p
	}
	return out
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	p, ok := ev.Payload.(payload)
	if !ok {
		return fmt.Errorf("%w: %s", eventlog.ErrUnknownType, ev.Type())
	}
	return p.check(d, ev)
}

// Apply implements eventlog.Domain.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(payload); ok {
		d.last, d.turn = ev.At, ev.Seq
		p.apply(d, ev)
	}
}

// Missing implements eventlog.Completer: the digests of the blobs that aren't there,
// with their sizes.
func (d *Domain) Missing(p eventlog.Payload) []string {
	return blob.Missing(d.blobs, p)
}

// BuildRef names a build: its pipeline by the slug at that point of the log.
type BuildRef struct {
	Organization string `json:"organization"`
	Pipeline     string `json:"pipeline"`
	Build        int    `json:"build"` // its number
}

func (d *Domain) build(r BuildRef) (*build, error) {
	id, _, err := d.pipes.Buildable(r.Organization, r.Pipeline)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if all := d.builds[id]; r.Build >= 1 && r.Build <= len(all) {
		return all[r.Build-1], nil
	}
	return nil, missing(NoBuild, "%s/%s has no build %d", r.Organization, r.Pipeline, r.Build)
}

// shown are the states, as REST has them, of a pipeline's builds of a branch.
func (d *Domain) shown(id int, branch string) []string {
	var out []string
	for _, b := range d.builds[id] {
		if b.asked.Branch == branch {
			out = append(out, b.now.REST())
		}
	}
	return out
}
