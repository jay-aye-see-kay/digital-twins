package pipeproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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
	CreatedBy    orgproj.User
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
	CreatedBy orgproj.User
}

// Pause is who stopped a queue's dispatch, and when.
type Pause struct {
	At   time.Time
	By   orgproj.User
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
	ProviderSettings                pipedomain.Settings // all of them, the defaults too
	CreatedAt                       time.Time
	CreatedBy                       orgproj.User
	ArchivedAt                      *time.Time // nil unless it is archived
}

// Reader reads the projection. Every read is of the state at the clock's now.
type Reader struct{ p *projection.Projection }

// NewReader reads p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// maybeTime scans a time column that may be null.
type maybeTime struct{ t **time.Time }

// Scan implements sql.Scanner.
func (s maybeTime) Scan(v any) error {
	if v == nil {
		*s.t = nil
		return nil
	}
	*s.t = new(time.Time)
	return orgproj.Time(*s.t).Scan(v) //nolint:wrapcheck // it says what it is
}

// MaybeTime scans a time column that may be null, for another projection.
func MaybeTime(t **time.Time) sql.Scanner { return maybeTime{t} }

// Clusters are an organisation's, by name, which is the order GraphQL has by default
// (believed for REST).
func (r *Reader) Clusters(ctx context.Context, organization int64, page projection.PageArgs) (projection.Paged[Cluster], error) {
	return r.clusters(ctx, []string{`c.organization_id = ?`}, []any{organization}, page)
}

// Cluster is the organisation's cluster with a UUID, or orgproj.ErrNotFound.
func (r *Reader) Cluster(ctx context.Context, organization int64, uuid string) (Cluster, error) {
	return only(r.clusters(ctx, []string{`c.organization_id = ?`, `c.uuid = ?`}, []any{organization, uuid}, projection.PageArgs{Size: 1}))
}

func (r *Reader) clusters(ctx context.Context, where []string, args []any, page projection.PageArgs) (projection.Paged[Cluster], error) {
	return list(ctx, r, projection.Spec[Cluster]{
		Select: `c.id, c.uuid, c.name, c.description, c.emoji, c.color, q.uuid, c.created_at, ` + orgproj.UserColumns,
		From:   `FROM clusters c JOIN users u ON u.id = c.created_by LEFT JOIN queues q ON q.id = c.default_queue_id`,
		Where:  where, Args: args, Key: `c.name_key`, ID: `c.id`, Page: page,
		Scan: func(scan func(dest ...any) error) (Cluster, error) {
			var c Cluster
			err := scan(slices.Concat([]any{&c.ID, &c.UUID, &c.Name, &c.Description, &c.Emoji, &c.Color, &c.DefaultQueue, orgproj.Time(&c.CreatedAt)},
				orgproj.UserScan(&c.CreatedBy))...)
			return c, err
		},
	})
}

// Queues are a cluster's, by key, which is the order GraphQL has by default (believed
// for REST).
func (r *Reader) Queues(ctx context.Context, cluster int64, page projection.PageArgs) (projection.Paged[Queue], error) {
	return r.queues(ctx, []string{ofCluster}, []any{cluster}, page)
}

// Queue is the cluster's queue with a UUID, or orgproj.ErrNotFound.
func (r *Reader) Queue(ctx context.Context, cluster int64, uuid string) (Queue, error) {
	return only(r.queues(ctx, []string{ofCluster, `q.uuid = ?`}, []any{cluster, uuid}, projection.PageArgs{Size: 1}))
}

// HasQueue says whether the cluster has a queue with a key.
func (r *Reader) HasQueue(ctx context.Context, cluster int64, key string) (bool, error) {
	got, err := r.queues(ctx, []string{ofCluster, `q.key = ?`}, []any{cluster, key}, projection.PageArgs{Size: 1})
	return got.Total > 0, err
}

const ofCluster = `q.cluster_id = ?`

func (r *Reader) queues(ctx context.Context, where []string, args []any, page projection.PageArgs) (projection.Paged[Queue], error) {
	// Who paused it is a user too: himself where nobody has.
	pausedBy := strings.ReplaceAll(orgproj.UserColumns, `u.`, `p.`)
	return list(ctx, r, projection.Spec[Queue]{
		Select: `q.id, q.uuid, q.key, q.description, q.retry_agent_affinity, q.created_at, q.paused_at, q.paused_note, ` + orgproj.UserColumns + `, ` + pausedBy,
		From:   `FROM queues q JOIN users u ON u.id = q.created_by JOIN users p ON p.id = coalesce(q.paused_by, q.created_by)`,
		Where:  where, Args: args, Key: `q.key`, ID: `q.id`, Page: page,
		Scan: func(scan func(dest ...any) error) (Queue, error) {
			var (
				q     Queue
				pause Pause
				at    *time.Time
			)
			err := scan(slices.Concat([]any{&q.ID, &q.UUID, &q.Key, &q.Description, &q.RetryAgentAffinity, orgproj.Time(&q.CreatedAt), maybeTime{&at}, &pause.Note},
				orgproj.UserScan(&q.CreatedBy), orgproj.UserScan(&pause.By))...)
			if at != nil {
				pause.At, q.Paused = *at, &pause
			}
			return q, err
		},
	})
}

const ofOrganization = `p.organization_id = ?`

// PipelineFilter is what a list of pipelines is narrowed by: a part of a name and of a
// repository, in any case. An empty one asks for nothing.
type PipelineFilter struct{ Name, Repository string }

// Pipelines are an organisation's, archived ones too, the newest first: what GraphQL
// does by default (believed for REST).
func (r *Reader) Pipelines(ctx context.Context, organization int64, f PipelineFilter, page projection.PageArgs) (projection.Paged[Pipeline], error) {
	where, args := []string{ofOrganization}, []any{organization}
	for _, part := range [][2]string{{`p.name_key`, f.Name}, {`p.repository_key`, f.Repository}} {
		if part[1] != "" {
			where, args = append(where, `instr(`+part[0]+`, ?) > 0`), append(args, strings.ToLower(part[1]))
		}
	}
	return r.pipelines(ctx, where, args, page)
}

// Pipeline is the organisation's pipeline with a slug, or orgproj.ErrNotFound.
func (r *Reader) Pipeline(ctx context.Context, organization int64, slug string) (Pipeline, error) {
	return only(r.pipelines(ctx, []string{ofOrganization, `p.slug = ?`}, []any{organization, slug}, projection.PageArgs{Size: 1}))
}

// PipelineByUUID is the organisation's pipeline with a UUID, or orgproj.ErrNotFound.
func (r *Reader) PipelineByUUID(ctx context.Context, organization int64, uuid string) (Pipeline, error) {
	return only(r.pipelines(ctx, []string{ofOrganization, `p.uuid = ?`}, []any{organization, uuid}, projection.PageArgs{Size: 1}))
}

// QueueNamed is what an event names a queue by that an organisation has, given its UUID, or
// orgproj.ErrNotFound.
func (r *Reader) QueueNamed(ctx context.Context, organization int64, uuid string) (cluster, key string, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", "", fmt.Errorf("a queue: %w", err)
	}
	err = db.QueryRowContext(ctx, `SELECT c.name, q.key FROM queues q JOIN clusters c ON c.id = q.cluster_id WHERE c.organization_id = ? AND q.uuid = ?`, organization, uuid).Scan(&cluster, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", orgproj.ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("%w: a queue: %w", projection.ErrDatabase, err)
	}
	return cluster, key, nil
}

// Taken is the names and slugs of the pipelines of the organisation with a slug, but
// for the one with an ID.
func (r *Reader) Taken(ctx context.Context, organization string, but int64) (pipedomain.Taken, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return pipedomain.Taken{}, fmt.Errorf("names taken: %w", err)
	}
	return takenIn(ctx, db, organization, but)
}

func (r *Reader) pipelines(ctx context.Context, where []string, args []any, page projection.PageArgs) (projection.Paged[Pipeline], error) {
	return list(ctx, r, projection.Spec[Pipeline]{
		Select: `p.id, p.organization_id, p.uuid, p.slug, p.name, p.repository, p.configuration, c.uuid, p.description, p.default_branch, p.branch_configuration, p.allow_rebuilds,
			p.skip_queued_branch_builds, p.skip_queued_branch_builds_filter, p.cancel_running_branch_builds, p.cancel_running_branch_builds_filter,
			p.tags, p.provider_settings, p.created_at, p.archived_at, ` + orgproj.UserColumns,
		From:  `FROM pipelines p JOIN users u ON u.id = p.created_by LEFT JOIN clusters c ON c.id = p.cluster_id`,
		Where: where, Args: args, ID: `p.id`, Descending: true, Page: page,
		Scan: func(scan func(dest ...any) error) (Pipeline, error) {
			var (
				p              Pipeline
				tags, settings string
			)
			if err := scan(slices.Concat([]any{
				&p.ID, &p.OrganizationID, &p.UUID, &p.Slug, &p.Name, &p.Repository, &p.Configuration, &p.Cluster, &p.Description, &p.DefaultBranch, &p.BranchConfiguration, &p.AllowRebuilds,
				&p.SkipQueuedBranchBuilds, &p.SkipQueuedBranchBuildsFilter, &p.CancelRunningBranchBuilds, &p.CancelRunningBranchBuildsFilter,
				&tags, &settings, orgproj.Time(&p.CreatedAt), maybeTime{&p.ArchivedAt},
			}, orgproj.UserScan(&p.CreatedBy))...); err != nil {
				return p, err
			}
			if err := errors.Join(json.Unmarshal([]byte(tags), &p.Tags), json.Unmarshal([]byte(settings), &p.ProviderSettings)); err != nil {
				return p, fmt.Errorf("%w: a pipeline: %w", projection.ErrDatabase, err)
			}
			return p, nil
		},
	})
}

func list[T any](ctx context.Context, r *Reader, s projection.Spec[T]) (projection.Paged[T], error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[T]{}, fmt.Errorf("list: %w", err)
	}
	got, err := projection.Paginate(ctx, db, s)
	if err != nil {
		return got, fmt.Errorf("list: %w", err)
	}
	return got, nil
}

func only[T any](got projection.Paged[T], err error) (T, error) {
	var none T
	if err != nil {
		return none, err
	}
	if len(got.Items) == 0 {
		return none, orgproj.ErrNotFound
	}
	return got.Items[0], nil
}

var _ sql.Scanner = maybeTime{}

// ByID are the pipelines with some IDs, by them.
func (r *Reader) ByID(ctx context.Context, ids []int64) (map[int64]Pipeline, error) {
	got, err := r.pipelines(ctx, []string{`p.id IN (SELECT value FROM json_each(?))`}, []any{IDs(ids)}, projection.PageArgs{Size: len(ids)})
	out := make(map[int64]Pipeline, len(got.Items))
	for _, p := range got.Items {
		out[p.ID] = p
	}
	return out, err
}

// IDs are IDs as one argument of a statement, for json_each.
func IDs(ids []int64) string {
	encoded, _ := json.Marshal(append([]int64{}, ids...)) //nolint:errchkjson // integers always do
	return string(encoded)
}

// Buildable is what of the pipeline with an ID decides what a build of it is.
func (r *Reader) Buildable(ctx context.Context, id int64) (pipedomain.Buildable, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return pipedomain.Buildable{}, fmt.Errorf("a pipeline to build: %w", err)
	}
	return Buildable(ctx, db, id)
}

// Buildable is the reader's, for a projection that applies an event.
func Buildable(ctx context.Context, q projection.Querier, id int64) (pipedomain.Buildable, error) {
	var (
		b       pipedomain.Buildable
		cluster *int64
	)
	found, err := projection.QueryAll(ctx, q, func(row *sql.Rows) (any, error) {
		var settings string
		if err := row.Scan(&b.Configuration, &b.Archived, &b.Branches, &b.SkipQueued.On, &b.SkipQueued.Branches, &b.CancelRunning.On, &b.CancelRunning.Branches,
			&settings, &cluster, &b.NoRebuilds, &b.Timeouts.Default, &b.Timeouts.Maximum); err != nil {
			return nil, err //nolint:wrapcheck // QueryAll wraps it
		}
		var given pipedomain.Settings
		if err := json.Unmarshal([]byte(settings), &given); err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
		b.BuildBranches, b.Filtered = given.Builds()
		return nil, nil //nolint:nilnil // the row is in b
	}, `SELECT p.configuration, p.archived_at IS NOT NULL, p.branch_configuration, p.skip_queued_branch_builds, p.skip_queued_branch_builds_filter,
			p.cancel_running_branch_builds, p.cancel_running_branch_builds_filter, p.provider_settings, p.cluster_id,
			NOT p.allow_rebuilds, coalesce(p.default_command_step_timeout, 0), coalesce(p.maximum_command_step_timeout, 0)
		FROM pipelines p WHERE p.id = ?`, id)
	if err != nil {
		return b, fmt.Errorf("a pipeline to build: %w", err)
	}
	if len(found) == 0 {
		return b, orgproj.ErrNotFound
	}
	b.Dispatch, err = Dispatch(ctx, q, cluster)
	return b, err
}

// Dispatch is where jobs go in a cluster, by its ID, or in none, by nil.
func Dispatch(ctx context.Context, q projection.Querier, cluster *int64) (pipedomain.Dispatch, error) {
	if cluster == nil {
		return pipedomain.Dispatch{}, nil
	}
	out := pipedomain.Dispatch{Clustered: true, Queues: map[string]bool{}}
	_, err := projection.QueryAll(ctx, q, func(row *sql.Rows) (any, error) {
		var (
			key               string
			paused, isDefault bool
		)
		err := row.Scan(&key, &paused, &isDefault)
		out.Queues[key] = paused
		if isDefault {
			out.DefaultQueue = key
		}
		return nil, err //nolint:wrapcheck // QueryAll wraps it
	}, `SELECT q.key, q.paused_at IS NOT NULL, coalesce(q.id = c.default_queue_id, 0) FROM queues q JOIN clusters c ON c.id = q.cluster_id WHERE c.id = ?`, *cluster)
	if err != nil {
		return out, fmt.Errorf("a cluster's queues: %w", err)
	}
	return out, nil
}

// ClustersOf is the cluster that each of an organisation's pipelines is in, by their
// UUIDs. One in none isn't there.
func (r *Reader) ClustersOf(ctx context.Context, organization int64) (map[string]string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("the pipelines' clusters: %w", err)
	}
	out := map[string]string{}
	_, err = projection.QueryAll(ctx, db, func(r *sql.Rows) (string, error) {
		var pipeline, cluster string
		err := r.Scan(&pipeline, &cluster)
		out[pipeline] = cluster
		return pipeline, err //nolint:wrapcheck // QueryAll wraps it
	}, `SELECT p.uuid, c.uuid FROM pipelines p JOIN clusters c ON c.id = p.cluster_id WHERE p.organization_id = ?`, organization)
	if err != nil {
		return nil, fmt.Errorf("the pipelines' clusters: %w", err)
	}
	return out, nil
}
