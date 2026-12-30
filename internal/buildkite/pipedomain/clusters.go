package pipedomain

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types of clusters and queues.
const (
	TypeClusterCreated       write.Type = "cluster_created"
	TypeClusterUpdated       write.Type = "cluster_updated"
	TypeQueueCreated         write.Type = "queue_created"
	TypeQueueDispatchPaused  write.Type = "queue_dispatch_paused"
	TypeQueueDispatchResumed write.Type = "queue_dispatch_resumed"
)

// Words of a refusal, as Rails has them (believed).
const (
	WordsBlank = "can't be blank"
	WordsTaken = "has already been taken"
)

// ClusterCreated is a cluster being made, with no queue and no default one, as over
// the API: "a default queue is not automatically created". The interface makes a queue
// called default besides, which a story tells as two more writes.
type ClusterCreated struct {
	Organization string `json:"organization"`
	// Name is one that no other cluster of the organisation has, so that a write can
	// name one (the twin's own rule).
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Emoji       *string `json:"emoji,omitempty"`
	Color       *string `json:"color,omitempty"`
}

// WriteType implements write.Payload.
func (ClusterCreated) WriteType() write.Type { return TypeClusterCreated }

func (p ClusterCreated) organization() string { return p.Organization }

func checkClusterCreated(db statedb.DB, _ write.Write, p ClusterCreated) error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: a cluster has a name", write.ErrInvalid)
	}
	if _, err := ClusterID(db, p.Organization, p.Name); err == nil {
		return fmt.Errorf("%w: %s's cluster %q", write.ErrExists, p.Organization, p.Name)
	}
	return refusal.Because(checkColor(p.Color)...)
}

func applyClusterCreated(tx statedb.Tx, w write.Write, p ClusterCreated) {
	tx.Exec(`INSERT INTO clusters (id, uuid, organization_id, name, name_key, description, emoji, color, created_at, created_by)
		VALUES (?, ?, `+organizationID+`, ?, ?, ?, ?, ?, ?, `+userID+`)`,
		w.Seq, ids.UUID(w.At, w.Seq, 0), p.Organization, p.Name, strings.ToLower(p.Name), p.Description, p.Emoji, p.Color,
		statedb.FormatTime(w.At), orgdomain.Fold(w.Actor))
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

// WriteType implements write.Payload.
func (ClusterUpdated) WriteType() write.Type { return TypeClusterUpdated }

func (p ClusterUpdated) organization() string { return p.Organization }

func checkClusterUpdated(db statedb.DB, _ write.Write, p ClusterUpdated) error {
	_, _, err := queue(db, p.Organization, p.Cluster, p.DefaultQueue)
	return err
}

func applyClusterUpdated(tx statedb.Tx, _ write.Write, p ClusterUpdated) {
	tx.Exec(`UPDATE clusters SET default_queue_id = (SELECT q.id FROM queues q WHERE q.cluster_id = clusters.id AND q.key = ?) WHERE id = `+clusterID,
		p.DefaultQueue, p.Organization, p.Cluster)
}

// ClusterWith is what makes an organisation have a cluster whose default queue has a key: the
// cluster, the queue and that it is the default one, but for what is so already.
func ClusterWith(db statedb.DB, organization, name, defaultQueue string) (all []write.Payload) {
	if _, err := ClusterID(db, organization, name); err != nil {
		all = append(all, ClusterCreated{Organization: organization, Name: name})
	} else if defaultQueue == "" { // nothing is said of it
		return nil
	}
	if _, _, err := queue(db, organization, name, defaultQueue); err != nil {
		all = append(all, QueueCreated{Organization: organization, Cluster: name, Key: defaultQueue})
	}
	if !db.Has(`SELECT 1 FROM clusters c JOIN queues q ON q.id = c.default_queue_id WHERE c.id = `+clusterID+` AND q.key = ?`, organization, name, defaultQueue) {
		all = append(all, ClusterUpdated{Organization: organization, Cluster: name, DefaultQueue: defaultQueue})
	}
	return all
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

// WriteType implements write.Payload.
func (QueueCreated) WriteType() write.Type { return TypeQueueCreated }

func (p QueueCreated) organization() string { return p.Organization }

func checkQueueCreated(db statedb.DB, _ write.Write, p QueueCreated) error {
	cluster, err := ClusterID(db, p.Organization, p.Cluster)
	if err != nil {
		return err
	}
	return refusal.Because(p.refusals(db.Has(`SELECT 1 FROM queues WHERE cluster_id = ? AND key = ?`, cluster, p.Key))...)
}

func applyQueueCreated(tx statedb.Tx, w write.Write, p QueueCreated) {
	affinity := p.RetryAgentAffinity
	if affinity == "" {
		affinity = PreferWarmest
	}
	tx.Exec(`INSERT INTO queues (id, uuid, cluster_id, key, description, retry_agent_affinity, created_at, created_by)
		VALUES (?, ?, `+clusterID+`, ?, ?, ?, ?, `+userID+`)`,
		w.Seq, ids.UUID(w.At, w.Seq, 0), p.Organization, p.Cluster, p.Key, p.Description, string(affinity), statedb.FormatTime(w.At), orgdomain.Fold(w.Actor))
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

// QueueDispatchPaused is a queue being stopped from giving jobs to agents. Those that
// have one go on with it.
type QueueDispatchPaused struct {
	Organization string  `json:"organization"`
	Cluster      string  `json:"cluster"`
	Queue        string  `json:"queue"` // its key
	Note         *string `json:"note,omitempty"`
}

// WriteType implements write.Payload.
func (QueueDispatchPaused) WriteType() write.Type { return TypeQueueDispatchPaused }

func (p QueueDispatchPaused) organization() string { return p.Organization }

func checkQueueDispatchPaused(db statedb.DB, _ write.Write, p QueueDispatchPaused) error {
	_, paused, err := queue(db, p.Organization, p.Cluster, p.Queue)
	if err == nil && paused {
		return refusal.Because(refusal.Reason{Kind: QueuePaused, Words: fmt.Sprintf("queue %q is already paused", p.Queue)})
	}
	return err
}

func applyQueueDispatchPaused(tx statedb.Tx, w write.Write, p QueueDispatchPaused) {
	tx.Exec(`UPDATE queues SET paused_at = ?, paused_by = `+userID+`, paused_note = ? WHERE cluster_id = `+clusterID+` AND key = ?`,
		statedb.FormatTime(w.At), orgdomain.Fold(w.Actor), p.Note, p.Organization, p.Cluster, p.Queue)
}

// QueueDispatchResumed is a paused queue giving out jobs again.
type QueueDispatchResumed struct {
	Organization string `json:"organization"`
	Cluster      string `json:"cluster"`
	Queue        string `json:"queue"` // its key
}

// WriteType implements write.Payload.
func (QueueDispatchResumed) WriteType() write.Type { return TypeQueueDispatchResumed }

func (p QueueDispatchResumed) organization() string { return p.Organization }

func checkQueueDispatchResumed(db statedb.DB, _ write.Write, p QueueDispatchResumed) error {
	_, paused, err := queue(db, p.Organization, p.Cluster, p.Queue)
	if err == nil && !paused {
		return refusal.Because(refusal.Reason{Kind: QueueNotPaused, Words: fmt.Sprintf("queue %q is not paused", p.Queue)})
	}
	return err
}

func applyQueueDispatchResumed(tx statedb.Tx, _ write.Write, p QueueDispatchResumed) {
	tx.Exec(`UPDATE queues SET paused_at = NULL, paused_by = NULL, paused_note = NULL WHERE cluster_id = `+clusterID+` AND key = ?`,
		p.Organization, p.Cluster, p.Queue)
}
