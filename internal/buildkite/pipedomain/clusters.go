package pipedomain

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of clusters and queues.
const (
	TypeClusterCreated       eventlog.Type = "cluster_created"
	TypeClusterUpdated       eventlog.Type = "cluster_updated"
	TypeQueueCreated         eventlog.Type = "queue_created"
	TypeQueueDispatchPaused  eventlog.Type = "queue_dispatch_paused"
	TypeQueueDispatchResumed eventlog.Type = "queue_dispatch_resumed"
)

// Words of a refusal, as Rails has them (believed).
const (
	WordsBlank = "can't be blank"
	WordsTaken = "has already been taken"
)

// ClusterCreated is a cluster being made, with no queue and no default one, as over
// the API: "a default queue is not automatically created". The interface makes a queue
// called default besides, which a story tells as two more events.
type ClusterCreated struct {
	Organization string `json:"organization"`
	// Name is one that no other cluster of the organisation has, so that an event can
	// name one (the twin's own rule).
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Emoji       *string `json:"emoji,omitempty"`
	Color       *string `json:"color,omitempty"`
}

// EventType implements eventlog.Payload.
func (ClusterCreated) EventType() eventlog.Type { return TypeClusterCreated }

func (p ClusterCreated) organization() string { return p.Organization }

func (p ClusterCreated) check(d *Domain) error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: a cluster has a name", eventlog.ErrInvalid)
	}
	if d.clusters[clusterName{p.Organization, p.Name}] != nil {
		return fmt.Errorf("%w: %s's cluster %q", eventlog.ErrExists, p.Organization, p.Name)
	}
	return refusal.Because(checkColor(p.Color)...)
}

func (p ClusterCreated) apply(d *Domain) {
	made := &cluster{id: len(d.numbered) + 1, paused: map[string]bool{}, different: map[string]bool{}}
	d.numbered = append(d.numbered, made)
	d.clusters[clusterName{p.Organization, p.Name}] = made
}

var colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func checkColor(color *string) []refusal.Reason {
	if color == nil || colorPattern.MatchString(*color) {
		return nil
	}
	return []refusal.Reason{refusal.Own("color", "the pages have one like #FF5733, and don't say what becomes of another")}
}

// ClusterUpdated is a cluster being changed. Its default queue is all of it that is
// modelled: where the jobs go of a step that names no queue, and the agents.
type ClusterUpdated struct {
	Organization string `json:"organization"`
	Cluster      string `json:"cluster"`
	// DefaultQueue is the key of a queue of the cluster.
	DefaultQueue string `json:"default_queue"`
}

// EventType implements eventlog.Payload.
func (ClusterUpdated) EventType() eventlog.Type { return TypeClusterUpdated }

func (p ClusterUpdated) organization() string { return p.Organization }

func (p ClusterUpdated) check(d *Domain) error {
	_, err := d.queue(p.Organization, p.Cluster, p.DefaultQueue)
	return err
}

func (p ClusterUpdated) apply(d *Domain) {
	if c, err := d.cluster(p.Organization, p.Cluster); err == nil {
		c.defaultQueue = p.DefaultQueue
	}
}

// Affinity is which agent gets a job that is retried.
type Affinity string

// The two there are.
const (
	PreferWarmest   Affinity = "prefer-warmest" // the default
	PreferDifferent Affinity = "prefer-different"
)

// QueueCreated is a self-hosted queue being made. A hosted one isn't modelled.
type QueueCreated struct {
	Organization string  `json:"organization"`
	Cluster      string  `json:"cluster"`
	Key          string  `json:"key"`
	Description  *string `json:"description,omitempty"`
	// RetryAgentAffinity is prefer-warmest if it is left out.
	RetryAgentAffinity Affinity `json:"retry_agent_affinity,omitempty"`
}

// EventType implements eventlog.Payload.
func (QueueCreated) EventType() eventlog.Type { return TypeQueueCreated }

func (p QueueCreated) organization() string { return p.Organization }

func (p QueueCreated) check(d *Domain) error {
	c, err := d.cluster(p.Organization, p.Cluster)
	if err != nil {
		return err
	}
	_, taken := c.paused[p.Key]
	return refusal.Because(p.refusals(taken)...)
}

func (p QueueCreated) apply(d *Domain) {
	if c, err := d.cluster(p.Organization, p.Cluster); err == nil {
		c.paused[p.Key], c.different[p.Key] = false, p.Affinity() == PreferDifferent
	}
}

const (
	fieldKey = "key"
	maxKey   = 100
)

// keyPattern is "only letters, numbers, hyphens, and underscores"
// (docs/buildkite.md, B66).
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// refusals is why the queue can't be made: taken is whether the cluster has one of
// its key.
func (p QueueCreated) refusals(taken bool) []refusal.Reason {
	var all []refusal.Reason
	switch {
	case strings.TrimSpace(p.Key) == "":
		all = append(all, refusal.Reason{Field: fieldKey, Words: WordsBlank})
	case !keyPattern.MatchString(p.Key):
		all = append(all, refusal.Reason{Field: fieldKey, Words: "can only contain letters, numbers, hyphens, and underscores"})
	case len(p.Key) > maxKey:
		all = append(all, refusal.Reason{Field: fieldKey, Words: fmt.Sprintf("is too long (maximum is %d characters)", maxKey)})
	case taken:
		all = append(all, refusal.Reason{Field: fieldKey, Words: WordsTaken})
	}
	switch p.RetryAgentAffinity {
	case "", PreferWarmest, PreferDifferent:
	default:
		all = append(all, refusal.Reason{Field: "retry_agent_affinity", Words: "is not included in the list"})
	}
	return all
}

// Affinity is the queue's, the default if none was given.
func (p QueueCreated) Affinity() Affinity {
	if p.RetryAgentAffinity == "" {
		return PreferWarmest
	}
	return p.RetryAgentAffinity
}

// QueueDispatchPaused is a queue being stopped from giving jobs to agents. Those that
// have one go on with it.
type QueueDispatchPaused struct {
	Organization string  `json:"organization"`
	Cluster      string  `json:"cluster"`
	Queue        string  `json:"queue"` // its key
	Note         *string `json:"note,omitempty"`
}

// EventType implements eventlog.Payload.
func (QueueDispatchPaused) EventType() eventlog.Type { return TypeQueueDispatchPaused }

func (p QueueDispatchPaused) organization() string { return p.Organization }

func (p QueueDispatchPaused) check(d *Domain) error {
	paused, err := d.queue(p.Organization, p.Cluster, p.Queue)
	if err == nil && paused {
		return refusal.Because(refusal.Reason{Kind: QueuePaused, Words: fmt.Sprintf("queue %q is already paused", p.Queue)})
	}
	return err
}

func (p QueueDispatchPaused) apply(d *Domain) { d.pause(p.Organization, p.Cluster, p.Queue, true) }

// QueueDispatchResumed is a paused queue giving out jobs again.
type QueueDispatchResumed struct {
	Organization string `json:"organization"`
	Cluster      string `json:"cluster"`
	Queue        string `json:"queue"` // its key
}

// EventType implements eventlog.Payload.
func (QueueDispatchResumed) EventType() eventlog.Type { return TypeQueueDispatchResumed }

func (p QueueDispatchResumed) organization() string { return p.Organization }

func (p QueueDispatchResumed) check(d *Domain) error {
	paused, err := d.queue(p.Organization, p.Cluster, p.Queue)
	if err == nil && !paused {
		return refusal.Because(refusal.Reason{Kind: QueueNotPaused, Words: fmt.Sprintf("queue %q is not paused", p.Queue)})
	}
	return err
}

func (p QueueDispatchResumed) apply(d *Domain) { d.pause(p.Organization, p.Cluster, p.Queue, false) }

func (d *Domain) pause(organization, name, key string, paused bool) {
	if c, err := d.cluster(organization, name); err == nil {
		c.paused[key] = paused
	}
}
