// Package pipeproj is the projection of clusters, queues and pipelines: the tables
// pipedomain's events fill, and the reads of them.
package pipeproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Module is the projection's module. It reads orgproj's tables, so it comes after it.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "pipelines" }

// handlers applies each event type.
func handlers() map[eventlog.Type]projection.Handler {
	return map[eventlog.Type]projection.Handler{
		pipedomain.TypeClusterCreated:       orgproj.On(applyClusterCreated),
		pipedomain.TypeClusterUpdated:       orgproj.On(applyClusterUpdated),
		pipedomain.TypeQueueCreated:         orgproj.On(applyQueueCreated),
		pipedomain.TypeQueueDispatchPaused:  orgproj.On(applyQueueDispatchPaused),
		pipedomain.TypeQueueDispatchResumed: orgproj.On(applyQueueDispatchResumed),
		pipedomain.TypePipelineCreated:      orgproj.On(applyPipelineCreated),
		pipedomain.TypePipelineUpdated:      orgproj.On(applyPipelineUpdated),
		pipedomain.TypePipelineArchived:     orgproj.On(applyPipelineArchived),
		pipedomain.TypePipelineUnarchived:   orgproj.On(applyPipelineUnarchived),
		pipedomain.TypePipelineDeleted:      orgproj.On(applyPipelineDeleted),
	}
}

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(handlers())) }

// Schema implements projection.Module. The columns that end in _key are the ones
// before them in lower case, to be ordered by and looked in.
func (Module) Schema() []string {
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
	}
}

// Systems implements projection.Module: none, as nothing here is derived.
func (Module) Systems() []projection.System { return nil }

// Apply implements projection.Module.
func (Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	h, ok := handlers()[ev.Type()]
	if !ok {
		return fmt.Errorf("%w: %s", projection.ErrNoModule, ev.Type())
	}
	return h(ctx, tx, ev)
}

func exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	return orgproj.Exec(ctx, tx, query, args...) //nolint:wrapcheck // it says what it is
}

// The rows an event names, by what it names them with.
const (
	organizationID = `(SELECT id FROM organizations WHERE slug = ?)`
	userID         = `(SELECT id FROM users WHERE email_key = ?)`
	clusterID      = `(SELECT id FROM clusters WHERE organization_id = ` + organizationID + ` AND name = ?)`
)

func applyClusterCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pipedomain.ClusterCreated) error {
	return exec(ctx, tx, `INSERT INTO clusters (id, uuid, organization_id, name, name_key, description, emoji, color, created_at, created_by)
		VALUES (?, ?, `+organizationID+`, ?, ?, ?, ?, ?, ?, `+userID+`)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Organization, p.Name, strings.ToLower(p.Name), p.Description, p.Emoji, p.Color,
		projection.FormatTime(ev.At), orgdomain.Fold(ev.Actor))
}

func applyClusterUpdated(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p pipedomain.ClusterUpdated) error {
	return exec(ctx, tx, `UPDATE clusters SET default_queue_id = (SELECT q.id FROM queues q WHERE q.cluster_id = clusters.id AND q.key = ?)
		WHERE id = `+clusterID, p.DefaultQueue, p.Organization, p.Cluster)
}

func applyQueueCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pipedomain.QueueCreated) error {
	return exec(ctx, tx, `INSERT INTO queues (id, uuid, cluster_id, key, description, retry_agent_affinity, created_at, created_by)
		VALUES (?, ?, `+clusterID+`, ?, ?, ?, ?, `+userID+`)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Organization, p.Cluster, p.Key, p.Description, string(p.Affinity()),
		projection.FormatTime(ev.At), orgdomain.Fold(ev.Actor))
}

func applyQueueDispatchPaused(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pipedomain.QueueDispatchPaused) error {
	return exec(ctx, tx, `UPDATE queues SET paused_at = ?, paused_by = `+userID+`, paused_note = ? WHERE cluster_id = `+clusterID+` AND key = ?`,
		projection.FormatTime(ev.At), orgdomain.Fold(ev.Actor), p.Note, p.Organization, p.Cluster, p.Queue)
}

func applyQueueDispatchResumed(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p pipedomain.QueueDispatchResumed) error {
	return exec(ctx, tx, `UPDATE queues SET paused_at = NULL, paused_by = NULL, paused_note = NULL WHERE cluster_id = `+clusterID+` AND key = ?`,
		p.Organization, p.Cluster, p.Queue)
}

func applyPipelineCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pipedomain.PipelineCreated) error {
	taken, err := takenIn(ctx, tx, p.Organization, 0)
	if err != nil {
		return err
	}
	slug, _ := p.Resolve(taken) // the domain has refused what it can't be made with
	if err := exec(ctx, tx, `INSERT INTO pipelines (id, uuid, organization_id, cluster_id, slug, name, name_key, repository, repository_key, configuration,
			default_branch, allow_rebuilds, skip_queued_branch_builds, cancel_running_branch_builds, tags, provider_settings, created_at, created_by)
		VALUES (?, ?, `+organizationID+`, `+clusterID+`, ?, ?, ?, ?, ?, ?, 'main', 1, 0, 0, '[]', '{}', ?, `+userID+`)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Organization, p.Organization, p.Cluster, slug, p.Name, strings.ToLower(p.Name),
		p.Repository, strings.ToLower(p.Repository), p.Configuration, projection.FormatTime(ev.At), orgdomain.Fold(ev.Actor)); err != nil {
		return err
	}
	return setOptions(ctx, tx, ev.Seq, p.Options, pipedomain.DefaultSettings())
}

func applyPipelineUpdated(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p pipedomain.PipelineUpdated) error {
	var (
		id                 int64
		name, settingsText string
	)
	if err := tx.QueryRowContext(ctx, `SELECT id, name, provider_settings FROM pipelines WHERE organization_id = `+organizationID+` AND slug = ?`,
		p.Organization, p.Pipeline).Scan(&id, &name, &settingsText); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	var settings pipedomain.Settings
	if err := json.Unmarshal([]byte(settingsText), &settings); err != nil {
		return fmt.Errorf("%w: a pipeline's settings: %w", projection.ErrDatabase, err)
	}
	taken, err := takenIn(ctx, tx, p.Organization, id)
	if err != nil {
		return err
	}
	slug, _ := p.Resolve(name, false, taken) // as above
	if err := exec(ctx, tx, `UPDATE pipelines SET slug = ?, name = coalesce(?, name), name_key = coalesce(?, name_key),
			repository = coalesce(?, repository), repository_key = coalesce(?, repository_key), configuration = coalesce(?, configuration) WHERE id = ?`,
		slug, p.Name, lower(p.Name), p.Repository, lower(p.Repository), p.Configuration, id); err != nil {
		return err
	}
	if p.Cluster.Given {
		if err := exec(ctx, tx, `UPDATE pipelines SET cluster_id = `+clusterID+` WHERE id = ?`, p.Organization, p.Cluster.Value, id); err != nil {
			return err
		}
	}
	return setOptions(ctx, tx, id, p.Options, settings)
}

func lower(s *string) *string {
	if s == nil {
		return nil
	}
	return new(strings.ToLower(*s))
}

// setOptions sets the options that are given. settings are the provider's before them.
func setOptions(ctx context.Context, tx *sql.Tx, id int64, o pipedomain.Options, settings pipedomain.Settings) error {
	encoded, err := json.Marshal(settings.With(o.ProviderSettings))
	if err != nil {
		return fmt.Errorf("%w: a pipeline's settings: %w", projection.ErrApply, err)
	}
	var tags any
	if o.Tags != nil {
		list, err := json.Marshal(o.Tags)
		if err != nil {
			return fmt.Errorf("%w: a pipeline's tags: %w", projection.ErrApply, err)
		}
		tags = string(list)
	}
	for _, f := range []struct {
		column string
		value  pipedomain.Nullable[string]
	}{
		{"branch_configuration", o.BranchConfiguration},
		{"skip_queued_branch_builds_filter", o.SkipQueuedBranchBuildsFilter},
		{"cancel_running_branch_builds_filter", o.CancelRunningBranchBuildsFilter},
	} {
		if !f.value.Given {
			continue
		}
		if err := exec(ctx, tx, `UPDATE pipelines SET `+f.column+` = ? WHERE id = ?`, f.value.Value, id); err != nil {
			return err
		}
	}
	return exec(ctx, tx, `UPDATE pipelines SET provider_settings = ?, tags = coalesce(?, tags), description = coalesce(?, description),
			emoji = coalesce(?, emoji), color = coalesce(?, color), default_branch = coalesce(?, default_branch), allow_rebuilds = coalesce(?, allow_rebuilds),
			skip_queued_branch_builds = coalesce(?, skip_queued_branch_builds), cancel_running_branch_builds = coalesce(?, cancel_running_branch_builds),
			default_command_step_timeout = coalesce(?, default_command_step_timeout), maximum_command_step_timeout = coalesce(?, maximum_command_step_timeout)
		WHERE id = ?`,
		string(encoded), tags, o.Description, o.Emoji, o.Color, o.DefaultBranch, o.AllowRebuilds, o.SkipQueuedBranchBuilds, o.CancelRunningBranchBuilds,
		o.DefaultCommandStepTimeout, o.MaximumCommandStepTimeout, id)
}

const thePipeline = ` WHERE organization_id = ` + organizationID + ` AND slug = ?`

func applyPipelineArchived(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p pipedomain.PipelineArchived) error {
	return exec(ctx, tx, `UPDATE pipelines SET archived_at = ?`+thePipeline, projection.FormatTime(ev.At), p.Organization, p.Pipeline)
}

func applyPipelineUnarchived(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p pipedomain.PipelineUnarchived) error {
	return exec(ctx, tx, `UPDATE pipelines SET archived_at = NULL`+thePipeline, p.Organization, p.Pipeline)
}

func applyPipelineDeleted(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p pipedomain.PipelineDeleted) error {
	return exec(ctx, tx, `DELETE FROM pipelines`+thePipeline, p.Organization, p.Pipeline)
}

// takenIn is the names and slugs of an organisation's pipelines but the one with an id.
func takenIn(ctx context.Context, q projection.Querier, organization string, but int64) (pipedomain.Taken, error) {
	taken := pipedomain.Taken{Names: map[string]bool{}, Slugs: map[string]bool{}}
	rows, err := projection.QueryAll(ctx, q, func(r *sql.Rows) ([2]string, error) {
		var row [2]string
		return row, r.Scan(&row[0], &row[1])
	}, `SELECT name, slug FROM pipelines WHERE organization_id = `+organizationID+` AND id <> ?`, organization, but)
	if err != nil {
		return taken, fmt.Errorf("names taken: %w", err)
	}
	for _, row := range rows {
		taken.Names[row[0]], taken.Slugs[row[1]] = true, true
	}
	return taken, nil
}
