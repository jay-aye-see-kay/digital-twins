package pipedomain

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Cluster is a cluster.
type Cluster struct {
	ID         int64
	UUID, Name string
	// Description, Emoji and Color are nil where none was given.
	Description, Emoji, Color *string
	// DefaultQueue is its default queue's UUID, or nil if it has none.
	DefaultQueue *string
	CreatedAt    time.Time
	CreatedBy    orgdomain.User
}

// Queue is a queue of a cluster.
type Queue struct {
	ID                 int64
	UUID, Key          string
	Description        *string
	RetryAgentAffinity string
	// Paused is nil unless its dispatch is.
	Paused    *Pause
	CreatedAt time.Time
	CreatedBy orgdomain.User
}

// Pause is who stopped a queue's dispatch, and when.
type Pause struct {
	At   time.Time
	By   orgdomain.User
	Note *string
}

// Pipeline is a pipeline. Its emoji, color and timeouts are in its table, and not
// here, as nothing reads them yet.
type Pipeline struct {
	ID, OrganizationID              int64
	UUID, Slug, Name                string
	Repository, Configuration       string
	Cluster                         *string // its UUID, or nil for none
	Description                     *string
	DefaultBranch                   string
	BranchConfiguration             *string
	AllowRebuilds                   bool
	SkipQueuedBranchBuilds          bool
	SkipQueuedBranchBuildsFilter    *string
	CancelRunningBranchBuilds       bool
	CancelRunningBranchBuildsFilter *string
	Tags                            []string
	ProviderSettings                Settings // all of them, the defaults too
	CreatedAt                       time.Time
	CreatedBy                       orgdomain.User
	ArchivedAt                      *time.Time // nil unless it is archived
}

// Clusters are an organisation's, by name, which is the order GraphQL has by default
// (believed for REST).
func Clusters(db statedb.DB, organization int64, page statedb.PageArgs) statedb.Paged[Cluster] {
	return orgdomain.Page(db, clustersWhere([]string{`c.organization_id = ?`}, organization), page)
}

// ClusterByUUID is the organisation's cluster with a UUID.
func ClusterByUUID(db statedb.DB, organization int64, uuid string) (Cluster, bool) {
	return orgdomain.First(db, clustersWhere([]string{`c.organization_id = ?`, `c.uuid = ?`}, organization, uuid))
}

func clustersWhere(where []string, args ...any) statedb.Spec[Cluster] {
	return statedb.Spec[Cluster]{
		Select: `c.id, c.uuid, c.name, c.description, c.emoji, c.color, q.uuid, c.created_at, ` + orgdomain.UserColumns,
		From:   `FROM clusters c JOIN users u ON u.id = c.created_by LEFT JOIN queues q ON q.id = c.default_queue_id`,
		Where:  where, Args: args, Key: `c.name_key`, ID: `c.id`,
		Scan: func(scan func(dest ...any) error) (Cluster, error) {
			var c Cluster
			err := scan(slices.Concat([]any{&c.ID, &c.UUID, &c.Name, &c.Description, &c.Emoji, &c.Color, &c.DefaultQueue, statedb.ScanTime(&c.CreatedAt)},
				c.CreatedBy.Columns())...)
			return c, err
		},
	}
}

// Queues are a cluster's, by key, which is the order GraphQL has by default (believed
// for REST).
func Queues(db statedb.DB, cluster int64, page statedb.PageArgs) statedb.Paged[Queue] {
	return orgdomain.Page(db, queuesWhere([]string{ofCluster}, cluster), page)
}

// QueueByUUID is the cluster's queue with a UUID.
func QueueByUUID(db statedb.DB, cluster int64, uuid string) (Queue, bool) {
	return orgdomain.First(db, queuesWhere([]string{ofCluster, `q.uuid = ?`}, cluster, uuid))
}

const ofCluster = `q.cluster_id = ?`

func queuesWhere(where []string, args ...any) statedb.Spec[Queue] {
	// Who paused it is a user too: himself where nobody has.
	pausedBy := strings.ReplaceAll(orgdomain.UserColumns, `u.`, `p.`)
	return statedb.Spec[Queue]{
		Select: `q.id, q.uuid, q.key, q.description, q.retry_agent_affinity, q.created_at, q.paused_at, q.paused_note, ` + orgdomain.UserColumns + `, ` + pausedBy,
		From:   `FROM queues q JOIN users u ON u.id = q.created_by JOIN users p ON p.id = coalesce(q.paused_by, q.created_by)`,
		Where:  where, Args: args, Key: `q.key`, ID: `q.id`,
		Scan: func(scan func(dest ...any) error) (Queue, error) {
			var (
				q     Queue
				pause Pause
				at    *time.Time
			)
			err := scan(slices.Concat([]any{&q.ID, &q.UUID, &q.Key, &q.Description, &q.RetryAgentAffinity, statedb.ScanTime(&q.CreatedAt), statedb.ScanMaybeTime(&at), &pause.Note},
				q.CreatedBy.Columns(), pause.By.Columns())...)
			if at != nil {
				pause.At, q.Paused = *at, &pause
			}
			return q, err
		},
	}
}

const ofOrganization = `p.organization_id = ?`

// PipelineFilter is what a list of pipelines is narrowed by: a part of a name and of a
// repository, in any case. An empty one asks for nothing.
type PipelineFilter struct{ Name, Repository string }

// Pipelines are an organisation's, archived ones too, the newest first: what GraphQL
// does by default (believed for REST).
func Pipelines(db statedb.DB, organization int64, f PipelineFilter, page statedb.PageArgs) statedb.Paged[Pipeline] {
	where, args := []string{ofOrganization}, []any{organization}
	for _, part := range [][2]string{{`p.name_key`, f.Name}, {`p.repository_key`, f.Repository}} {
		if part[1] != "" {
			where, args = append(where, `instr(`+part[0]+`, ?) > 0`), append(args, strings.ToLower(part[1]))
		}
	}
	return orgdomain.Page(db, pipelinesWhere(where, args...), page)
}

// PipelineBySlug is the organisation's pipeline with a slug.
func PipelineBySlug(db statedb.DB, organization int64, slug string) (Pipeline, bool) {
	return orgdomain.First(db, pipelinesWhere([]string{ofOrganization, `p.slug = ?`}, organization, slug))
}

// PipelineByUUID is the organisation's pipeline with a UUID.
func PipelineByUUID(db statedb.DB, organization int64, uuid string) (Pipeline, bool) {
	return orgdomain.First(db, pipelinesWhere([]string{ofOrganization, `p.uuid = ?`}, organization, uuid))
}

// QueueNamed is what a write names a queue by that an organisation has, given its UUID, and
// empty for none.
func QueueNamed(db statedb.DB, organization int64, uuid string) (cluster, key string) {
	db.Get(`SELECT c.name, q.key FROM queues q JOIN clusters c ON c.id = q.cluster_id WHERE c.organization_id = ? AND q.uuid = ?`, []any{organization, uuid}, &cluster, &key)
	return cluster, key
}

func pipelinesWhere(where []string, args ...any) statedb.Spec[Pipeline] {
	return statedb.Spec[Pipeline]{
		Select: `p.id, p.organization_id, p.uuid, p.slug, p.name, p.repository, p.configuration, c.uuid, p.description, p.default_branch, p.branch_configuration, p.allow_rebuilds,
			p.skip_queued_branch_builds, p.skip_queued_branch_builds_filter, p.cancel_running_branch_builds, p.cancel_running_branch_builds_filter,
			p.tags, p.provider_settings, p.created_at, p.archived_at, ` + orgdomain.UserColumns,
		From:  `FROM pipelines p JOIN users u ON u.id = p.created_by LEFT JOIN clusters c ON c.id = p.cluster_id`,
		Where: where, Args: args, ID: `p.id`, Descending: true,
		Scan: func(scan func(dest ...any) error) (p Pipeline, err error) {
			return p, scan(slices.Concat([]any{
				&p.ID, &p.OrganizationID, &p.UUID, &p.Slug, &p.Name, &p.Repository, &p.Configuration, &p.Cluster, &p.Description, &p.DefaultBranch, &p.BranchConfiguration, &p.AllowRebuilds,
				&p.SkipQueuedBranchBuilds, &p.SkipQueuedBranchBuildsFilter, &p.CancelRunningBranchBuilds, &p.CancelRunningBranchBuildsFilter,
				statedb.ScanJSON(&p.Tags), statedb.ScanJSON(&p.ProviderSettings), statedb.ScanTime(&p.CreatedAt), statedb.ScanMaybeTime(&p.ArchivedAt),
			}, p.CreatedBy.Columns())...)
		},
	}
}

// PipelinesByID are the pipelines with some IDs, by them.
func PipelinesByID(db statedb.DB, ids ...int64) map[int64]Pipeline {
	out := make(map[int64]Pipeline, len(ids))
	for _, p := range orgdomain.Page(db, pipelinesWhere([]string{`p.id IN (SELECT value FROM json_each(?))`}, IDs(ids)), statedb.PageArgs{Size: len(ids)}).Items {
		out[p.ID] = p
	}
	return out
}

// IDs are IDs as one argument of a statement, for json_each.
func IDs(ids []int64) string {
	encoded, _ := json.Marshal(append([]int64{}, ids...)) //nolint:errchkjson // integers always do
	return string(encoded)
}

// ClustersOf is the cluster that each of an organisation's pipelines is in, by their
// UUIDs. One in none isn't there.
func ClustersOf(db statedb.DB, organization int64) map[string]string {
	out := map[string]string{}
	for _, of := range statedb.All(db, func(row *sql.Rows) (of [2]string, err error) { return of, row.Scan(&of[0], &of[1]) },
		`SELECT p.uuid, c.uuid FROM pipelines p JOIN clusters c ON c.id = p.cluster_id WHERE p.organization_id = ?`, organization) {
		out[of[0]] = of[1]
	}
	return out
}
