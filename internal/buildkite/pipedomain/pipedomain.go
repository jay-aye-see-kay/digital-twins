// Package pipedomain is the domain of clusters, their queues, and pipelines. Its
// rules are in docs/buildkite.md, "Clusters, queues and pipelines".
//
// Every event is by an administrator of the organisation, and never the harness:
// Buildkite says who made each thing and who paused a queue, and that is always a
// user. An event names a cluster and a pipeline as a person would, by its name and
// its slug, as they are at that point of the log.
package pipedomain

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Domain checks the events of this package. Create one with New.
type Domain struct {
	org       *orgdomain.Domain
	clusters  map[clusterName]*cluster
	numbered  []*cluster // by their numbers, less 1
	pipelines map[pipelineSlug]*pipeline
	made      int                  // pipelines, those deleted too
	there     map[int]pipelineSlug // where those are that weren't, by their numbers
	deleted   func(id int)         // OnDelete
	last      time.Time            // of this domain's events
}

type clusterName struct{ organization, name string }

type cluster struct {
	id           int             // from 1, in the order they were made
	paused       map[string]bool // each queue, by its key: whether dispatch is paused
	different    map[string]bool // each queue whose retries go to another agent (PreferDifferent)
	defaultQueue string          // its key, or empty
}

type pipelineSlug struct{ organization, slug string }

type pipeline struct {
	Buildable // but for its cluster's part, which is the cluster's

	id       int // from 1, in the order they were made
	name     string
	cluster  *cluster // nil for none
	settings Settings
}

var _ eventlog.Domain = (*Domain)(nil)

// New returns a Domain with nothing in it, that asks org who there is.
func New(org *orgdomain.Domain) *Domain {
	return &Domain{org: org, clusters: map[clusterName]*cluster{}, pipelines: map[pipelineSlug]*pipeline{}, there: map[int]pipelineSlug{}, deleted: func(int) {}}
}

// The kinds of refusal that are rules of this domain's. What isn't a valid value is a
// refusal.Value.
const (
	NoCluster       refusal.Kind = "no-cluster"
	NoQueue         refusal.Kind = "no-queue"
	NoPipeline      refusal.Kind = "no-pipeline"
	QueuePaused     refusal.Kind = "queue-paused"
	QueueNotPaused  refusal.Kind = "queue-not-paused"
	AlreadyArchived refusal.Kind = "already-archived"
	NotArchived     refusal.Kind = "not-archived"
)

func noCluster(organization, name string) refusal.Reason {
	return refusal.Reason{Kind: NoCluster, Words: fmt.Sprintf("%s has no cluster %q", organization, name), As: eventlog.ErrReference}
}

// payload is an event of this domain.
type payload interface {
	eventlog.Payload
	organization() string
	check(d *Domain) error
	apply(d *Domain)
}

func payloads() []payload {
	return []payload{
		ClusterCreated{}, ClusterUpdated{}, QueueCreated{}, QueueDispatchPaused{}, QueueDispatchResumed{},
		PipelineCreated{}, PipelineUpdated{}, PipelineArchived{}, PipelineUnarchived{}, PipelineDeleted{},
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
	if err := d.org.RequireAdministrator(ev, p.organization()); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	return p.check(d)
}

// Apply implements eventlog.Domain.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(payload); ok {
		d.last = ev.At
		p.apply(d)
	}
}

// Last is the time of the last event of this domain's.
func (d *Domain) Last() time.Time { return d.last }

// OnDelete has the domain of builds called with the number of each pipeline that is deleted.
func (d *Domain) OnDelete(gone func(id int)) { d.deleted = gone }

func (d *Domain) cluster(organization, name string) (*cluster, error) {
	c := d.clusters[clusterName{organization, name}]
	if c == nil {
		return nil, refusal.Because(noCluster(organization, name))
	}
	return c, nil
}

// queue is whether a queue's dispatch is paused.
func (d *Domain) queue(organization, name, key string) (paused bool, err error) {
	c, err := d.cluster(organization, name)
	if err != nil {
		return false, err
	}
	paused, ok := c.paused[key]
	if !ok {
		return false, refusal.Because(refusal.Reason{Kind: NoQueue, Words: fmt.Sprintf("%s's cluster %q has no queue %q", organization, name, key), As: eventlog.ErrReference})
	}
	return paused, nil
}

func (d *Domain) pipeline(organization, slug string) (*pipeline, error) {
	p := d.pipelines[pipelineSlug{organization, slug}]
	if p == nil {
		return nil, refusal.Because(refusal.Reason{Kind: NoPipeline, Words: fmt.Sprintf("%s has no pipeline %q", organization, slug), As: eventlog.ErrReference})
	}
	return p, nil
}

// taken is what an organisation's pipelines have, but for one of them.
func (d *Domain) taken(organization, but string) Taken {
	t := Taken{Names: map[string]bool{}, Slugs: map[string]bool{}}
	for at, p := range d.pipelines {
		if at.organization == organization && at.slug != but {
			t.Names[p.name], t.Slugs[at.slug] = true, true
		}
	}
	return t
}
