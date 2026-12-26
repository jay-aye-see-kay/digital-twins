// Package buildproj is the projection of builds and their jobs: the tables that
// builddomain's events fill, and the reads of them.
//
// A build's row and its jobs' hold what they are doing, as jobs.Plan.Derive has it, so
// that a list of builds works nothing out. The one system of the package derives it
// again when something is reported of the build, and changes the rows that differ.
package buildproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Module is the projection's module. It reads pipeproj's tables, so it comes after it.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "builds" }

// handlers applies each event type.
func handlers() map[eventlog.Type]projection.Handler {
	return map[eventlog.Type]projection.Handler{
		builddomain.TypeBuildCreated:  orgproj.On(applyBuildCreated),
		builddomain.TypeBuildCanceled: orgproj.On(applyBuildCanceled),
		builddomain.TypeJobAccepted:   orgproj.On(applyJobAccepted),
		builddomain.TypeJobStarted:    orgproj.On(applyJobStarted),
		builddomain.TypeJobFinished:   orgproj.On(applyJobFinished),
	}
}

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(handlers())) }

// Schema implements projection.Module. What is derived is marked so; the rest is what
// the events say. A pipeline's builds go with it.
func (Module) Schema() []string { //nolint:funlen // two tables
	return []string{
		`CREATE TABLE builds (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			pipeline_id INTEGER NOT NULL REFERENCES pipelines (id) ON DELETE CASCADE,
			number INTEGER NOT NULL,
			sha TEXT NOT NULL, -- or a ref
			branch TEXT NOT NULL,
			message TEXT,
			source TEXT NOT NULL,
			creator_id INTEGER NOT NULL REFERENCES users (id),
			env TEXT NOT NULL, -- a JSON object of texts
			meta_data TEXT NOT NULL, -- as env
			rules TEXT NOT NULL, -- what jobs.New takes, as JSON
			cancel_reason TEXT, -- null unless it was cancelled
			created_at TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT '', -- derived, as are all below
			rest_state TEXT NOT NULL DEFAULT '',
			started_at TEXT,
			failing_at TEXT,
			finished_at TEXT,
			scheduled_jobs INTEGER NOT NULL DEFAULT 0,
			running_jobs INTEGER NOT NULL DEFAULT 0,
			UNIQUE (pipeline_id, number)
		) STRICT`,
		`CREATE INDEX builds_by_organization ON builds (organization_id, id)`,
		`CREATE INDEX builds_by_pipeline ON builds (pipeline_id, id)`,
		`CREATE INDEX builds_at_work ON builds (pipeline_id, state, scheduled_jobs, running_jobs)`,
		`CREATE TABLE jobs (
			id INTEGER PRIMARY KEY, -- in the order they were made
			uuid TEXT NOT NULL UNIQUE,
			build_id INTEGER NOT NULL REFERENCES builds (id) ON DELETE CASCADE,
			number INTEGER NOT NULL, -- its place in the build, from 0
			step_uuid TEXT NOT NULL,
			kind TEXT NOT NULL, -- the step's
			step_key TEXT,
			label TEXT,
			command TEXT,
			agents TEXT NOT NULL, -- a JSON list
			artifact_paths TEXT,
			priority INTEGER NOT NULL,
			skip_reason TEXT,
			cluster_id INTEGER REFERENCES clusters (id),
			queue_id INTEGER REFERENCES queues (id),
			created_at TEXT NOT NULL,
			accepted_at TEXT,
			started_at TEXT,
			exit_status INTEGER,
			signal TEXT,
			signal_reason TEXT,
			late INTEGER NOT NULL DEFAULT 0, -- whether it ended after the build was cancelled
			state TEXT NOT NULL DEFAULT '', -- derived, as are all below
			rest_state TEXT NOT NULL DEFAULT '',
			soft_failed INTEGER NOT NULL DEFAULT 0,
			unblockable INTEGER NOT NULL DEFAULT 0,
			runnable_at TEXT,
			finished_at TEXT,
			UNIQUE (build_id, number)
		) STRICT`,
	}
}

// Systems implements projection.Module.
func (Module) Systems() []projection.System {
	return []projection.System{{Name: "build states", Run: deriveStates}}
}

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
	pipelineID = `(SELECT p.id FROM pipelines p JOIN organizations o ON o.id = p.organization_id WHERE o.slug = ? AND p.slug = ?)`
	buildID    = `(SELECT id FROM builds WHERE pipeline_id = ` + pipelineID + ` AND number = ?)`
)

func named(b builddomain.BuildRef) []any { return []any{b.Organization, b.Pipeline, b.Build} }

func applyBuildCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.BuildCreated) error {
	var pipeline int64
	if err := tx.QueryRowContext(ctx, `SELECT `+pipelineID, p.Organization, p.Pipeline).Scan(&pipeline); err != nil {
		return fmt.Errorf("%w: a build's pipeline: %w", projection.ErrDatabase, err)
	}
	buildable, err := pipeproj.Buildable(ctx, tx, pipeline)
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	planned, refusals := builddomain.PlanSteps(buildable)
	if len(refusals) > 0 {
		return fmt.Errorf("%w: a build that can't be planned: %+v", projection.ErrApply, refusals)
	}
	rules, err := json.Marshal(planned.Rules) //nolint:musttag // only the twin reads it
	if err != nil {
		return fmt.Errorf("%w: a build's steps: %w", projection.ErrApply, err)
	}
	creator := ev.Actor
	if p.Author != "" {
		creator = p.Author
	}
	if err := exec(ctx, tx, `INSERT INTO builds (id, uuid, organization_id, pipeline_id, number, sha, branch, message, source, creator_id, env, meta_data, rules, created_at)
		SELECT ?, ?, p.organization_id, p.id, (SELECT coalesce(max(number), 0) + 1 FROM builds WHERE pipeline_id = p.id), ?, ?, ?, ?,
			(SELECT id FROM users WHERE email_key = ?), ?, ?, ?, ? FROM pipelines p WHERE p.id = ?`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Commit, p.Branch, p.Message, string(p.From()), orgdomain.Fold(creator),
		texts(p.Env), texts(p.MetaData), string(rules), projection.FormatTime(ev.At), pipeline); err != nil {
		return err
	}
	for i, s := range planned.Steps {
		if err := insertJob(ctx, tx, ev, pipeline, i, s, planned.Queues[i]); err != nil {
			return err
		}
	}
	return nil
}

func texts(m map[string]string) string {
	if m == nil {
		return "{}"
	}
	encoded, _ := json.Marshal(m) //nolint:errchkjson // texts always do
	return string(encoded)
}

// insertJob makes the job of a build's step. The build's event makes the build and
// then, of each step, the job and the step.
func insertJob(ctx context.Context, tx *sql.Tx, ev eventlog.Event, pipeline int64, i int, s steps.Step, queue string) error {
	command, priority, agents := &steps.Command{}, 0, "[]"
	if s.Command != nil {
		command = s.Command
	}
	if command.Priority != nil {
		priority = *command.Priority
	}
	if len(command.Agents) > 0 {
		encoded, _ := json.Marshal(command.Agents) //nolint:errchkjson // texts always do
		agents = string(encoded)
	}
	// A command alone is run somewhere, so no other job has a cluster.
	return exec(ctx, tx, `INSERT INTO jobs (uuid, build_id, number, step_uuid, kind, step_key, label, command, agents, artifact_paths, priority, skip_reason, cluster_id, queue_id, created_at)
		SELECT ?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), ?, nullif(?, ''), ?, nullif(?, ''),
			iif(?, p.cluster_id, NULL), (SELECT q.id FROM queues q WHERE q.cluster_id = p.cluster_id AND q.key = ?), ? FROM pipelines p WHERE p.id = ?`,
		ids.UUID(ev.At, ev.Seq, 2*i+1), ev.Seq, i, ids.UUID(ev.At, ev.Seq, 2*i+2), string(s.Kind), s.Key, s.Label, strings.Join(command.Commands, "\n"),
		agents, strings.Join(command.ArtifactPaths, ";"), priority, command.SkipReason, s.Kind == steps.KindCommand, queue, projection.FormatTime(ev.At), pipeline)
}

func applyBuildCanceled(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p builddomain.BuildCanceled) error {
	return exec(ctx, tx, `UPDATE builds SET cancel_reason = ? WHERE id = `+buildID, append([]any{string(p.Why())}, named(p.BuildRef)...)...)
}

const theJob = ` WHERE build_id = ` + buildID + ` AND number = ?`

func job(r builddomain.JobRef, set ...any) []any {
	return append(append(set, named(r.BuildRef)...), r.Job)
}

func applyJobAccepted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.JobAccepted) error {
	return exec(ctx, tx, `UPDATE jobs SET accepted_at = ?`+theJob, job(p.JobRef, projection.FormatTime(ev.At))...)
}

func applyJobStarted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.JobStarted) error {
	return exec(ctx, tx, `UPDATE jobs SET started_at = ?`+theJob, job(p.JobRef, projection.FormatTime(ev.At))...)
}

func applyJobFinished(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p builddomain.JobFinished) error {
	return exec(ctx, tx, `UPDATE jobs SET exit_status = ?, signal = nullif(?, ''), signal_reason = nullif(?, ''),
		late = (SELECT cancel_reason IS NOT NULL FROM builds WHERE id = jobs.build_id)`+theJob, job(p.JobRef, p.ExitStatus, p.Signal, p.SignalReason)...)
}
