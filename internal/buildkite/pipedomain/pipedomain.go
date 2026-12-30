// Package pipedomain is the domain of clusters, their queues, and pipelines. Its
// rules are in docs/buildkite.md, "Clusters, queues and pipelines".
//
// Every write is by an administrator of the organisation, and never the harness:
// Buildkite says who made each thing and who paused a queue, and that is always a
// user. A write names a cluster and a pipeline as a person would, by its name and
// its slug, as they are by then.
package pipedomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// New returns the module, after orgdomain's.
func New() projection.Module {
	all := []write{
		ClusterCreated{}, ClusterUpdated{}, QueueCreated{}, QueueDispatchPaused{}, QueueDispatchResumed{},
		PipelineCreated{}, PipelineUpdated{}, PipelineArchived{}, PipelineUnarchived{}, PipelineDeleted{},
	}
	m := projection.Module{
		Name:   "pipelines",
		Schema: schema(),
		Check: func(db projection.DB, ev eventlog.Event) error {
			p := ev.Payload.(write) //nolint:forcetypeassert // it is one of Payloads
			if err := orgdomain.RequireAdministrator(db, ev, p.organization()); err != nil {
				return err //nolint:wrapcheck // it says what it is
			}
			return p.check(db)
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			ev.Payload.(write).apply(tx, ev) //nolint:forcetypeassert // as above
			return nil
		},
	}
	for _, p := range all {
		m.Payloads = append(m.Payloads, p)
	}
	return m
}

// write is a payload of this package: whose administrators may do it, its rules, and what
// it does.
type write interface {
	eventlog.Payload
	organization() string
	check(db projection.DB) error
	apply(tx projection.Tx, ev eventlog.Event)
}

// schema has the tables. The columns that end in _key are the ones before them in lower
// case, to be ordered by and looked in.
func schema() []string { //nolint:funlen // its tables
	return []string{
		`CREATE TABLE clusters (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			name TEXT NOT NULL,
			name_key TEXT NOT NULL,
			description TEXT,
			emoji TEXT,
			color TEXT,
			default_queue_id INTEGER, -- of queues, which refer back
			created_at TEXT NOT NULL,
			created_by INTEGER NOT NULL REFERENCES users (id),
			UNIQUE (organization_id, name)
		) STRICT`,
		`CREATE TABLE queues (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			cluster_id INTEGER NOT NULL REFERENCES clusters (id),
			key TEXT NOT NULL,
			description TEXT,
			retry_agent_affinity TEXT NOT NULL,
			paused_at TEXT, -- null unless dispatch is paused
			paused_by INTEGER REFERENCES users (id),
			paused_note TEXT,
			created_at TEXT NOT NULL,
			created_by INTEGER NOT NULL REFERENCES users (id),
			UNIQUE (cluster_id, key)
		) STRICT`,
		`CREATE TABLE pipelines (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			cluster_id INTEGER REFERENCES clusters (id),
			slug TEXT NOT NULL,
			name TEXT NOT NULL,
			name_key TEXT NOT NULL,
			repository TEXT NOT NULL,
			repository_key TEXT NOT NULL,
			configuration TEXT NOT NULL,
			description TEXT,
			emoji TEXT,
			color TEXT,
			default_branch TEXT NOT NULL,
			branch_configuration TEXT,
			allow_rebuilds INTEGER NOT NULL,
			skip_queued_branch_builds INTEGER NOT NULL,
			skip_queued_branch_builds_filter TEXT,
			cancel_running_branch_builds INTEGER NOT NULL,
			cancel_running_branch_builds_filter TEXT,
			default_command_step_timeout INTEGER,
			maximum_command_step_timeout INTEGER,
			tags TEXT NOT NULL, -- a JSON list
			provider_settings TEXT NOT NULL, -- a JSON object
			created_at TEXT NOT NULL,
			created_by INTEGER NOT NULL REFERENCES users (id),
			archived_at TEXT,
			UNIQUE (organization_id, slug)
		) STRICT`,
		`CREATE INDEX pipelines_by_name ON pipelines (organization_id, name)`,
	}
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

// The rows that a write names, by what it names them with.
const (
	organizationID = `(SELECT id FROM organizations WHERE slug = ?)`
	userID         = `(SELECT id FROM users WHERE email_key = ?)`
	clusterID      = `(SELECT id FROM clusters WHERE organization_id = ` + organizationID + ` AND name = ?)`
	thePipeline    = ` WHERE organization_id = ` + organizationID + ` AND slug = ?`
)

// Cluster is the ID of an organisation's cluster, by its name.
func Cluster(db projection.DB, organization, name string) (id int64, err error) {
	if !db.Get(`SELECT id FROM clusters WHERE organization_id = `+organizationID+` AND name = ?`, []any{organization, name}, &id) {
		return 0, refusal.Because(noCluster(organization, name))
	}
	return id, nil
}

// queue is a queue of a cluster by its key, and whether its dispatch is paused.
func queue(db projection.DB, organization, name, key string) (id int64, paused bool, err error) {
	cluster, err := Cluster(db, organization, name)
	if err != nil {
		return 0, false, err
	}
	if !db.Get(`SELECT id, paused_at IS NOT NULL FROM queues WHERE cluster_id = ? AND key = ?`, []any{cluster, key}, &id, &paused) {
		return 0, false, refusal.Because(refusal.Reason{Kind: NoQueue, Words: fmt.Sprintf("%s's cluster %q has no queue %q", organization, name, key), As: eventlog.ErrReference})
	}
	return id, paused, nil
}

// Queue is the ID of the queue that an agent of a cluster is in: that of its queue tag, or
// the cluster's default one. An agent that has neither "will fail to connect"
// (docs/buildkite.md, B43).
func Queue(db projection.DB, organization, cluster, key string) (id int64, err error) {
	in, err := Cluster(db, organization, cluster)
	if err != nil {
		return 0, err
	}
	if key == "" && !db.Get(`SELECT default_queue_id FROM clusters WHERE id = ? AND default_queue_id IS NOT NULL`, []any{in}, &id) {
		return 0, fmt.Errorf("%w: the agent has no queue tag, and cluster %q no default queue", eventlog.ErrInvalid, cluster)
	}
	if key != "" {
		id, _, err = queue(db, organization, cluster, key)
	}
	return id, err
}

// Pipeline is the ID of an organisation's pipeline, by its slug.
func Pipeline(db projection.DB, organization, slug string) (id int64, err error) {
	if !db.Get(`SELECT id FROM pipelines`+thePipeline, []any{organization, slug}, &id) {
		return 0, refusal.Because(refusal.Reason{Kind: NoPipeline, Words: fmt.Sprintf("%s has no pipeline %q", organization, slug), As: eventlog.ErrReference})
	}
	return id, nil
}
