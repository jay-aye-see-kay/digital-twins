// Package builddomain is the domain of builds and what is reported of their jobs. Its
// rules are in docs/buildkite.md, "Builds and jobs".
//
// The events are causes: a build asked for, a job taken, begun and ended, a build
// cancelled. What each job is doing, and the build, is derived (internal/buildkite/jobs).
package builddomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Domain checks the events of this package. Create one with New.
type Domain struct {
	org   *orgdomain.Domain
	pipes *pipedomain.Domain
	// builds are each pipeline's, by its number in pipedomain: a build's own number is
	// one more than its place. Those of a deleted pipeline are never asked for again.
	builds map[int][]*build
}

type build struct {
	branch  string
	planned Planned
	// queues are those of the cluster that the pipeline was in, by their keys, with
	// whether each is paused now. The pipeline may have moved since.
	queues   map[string]bool
	reports  []jobs.Report
	canceled bool
	now      jobs.Build
}

func (b *build) derive() { b.now = b.planned.Plan.Derive(b.reports, b.canceled) }

var _ eventlog.Domain = (*Domain)(nil)

// New returns a Domain with nothing in it, that asks org who there is and pipes which
// pipelines.
func New(org *orgdomain.Domain, pipes *pipedomain.Domain) *Domain {
	return &Domain{org: org, pipes: pipes, builds: map[int][]*build{}}
}

// payload is an event of this domain.
type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain)
}

func payloads() []payload {
	return []payload{BuildCreated{}, BuildCanceled{}, JobAccepted{}, JobStarted{}, JobFinished{}}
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
		p.apply(d)
	}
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
	return nil, fmt.Errorf("%w: %s/%s has no build %d", eventlog.ErrReference, r.Organization, r.Pipeline, r.Build)
}

// shown are the states, as REST has them, of a pipeline's builds of a branch.
func (d *Domain) shown(id int, branch string) []string {
	var out []string
	for _, b := range d.builds[id] {
		if b.branch == branch {
			out = append(out, b.now.REST())
		}
	}
	return out
}
