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

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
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
		builddomain.TypeBuildCreated:      orgproj.On(applyBuildCreated),
		builddomain.TypeBuildCanceled:     orgproj.On(applyBuildCanceled),
		builddomain.TypeJobAccepted:       orgproj.On(applyJobAccepted),
		builddomain.TypeJobStarted:        orgproj.On(applyJobStarted),
		builddomain.TypeJobLogWritten:     orgproj.On(applyJobLogWritten),
		builddomain.TypeStepsUploaded:     orgproj.On(applyStepsUploaded),
		builddomain.TypeJobFinished:       orgproj.On(applyJobFinished),
		builddomain.TypeAgentConnected:    orgproj.On(applyAgentConnected),
		builddomain.TypeAgentDisconnected: orgproj.On(applyAgentDisconnected),
		builddomain.TypeAgentLost:         orgproj.On(applyAgentLost),
		builddomain.TypeAgentStopping:     orgproj.On(applyAgentStopping),
		builddomain.TypeAgentPaused:       orgproj.On(applyAgentPaused),
		builddomain.TypeAgentResumed:      orgproj.On(applyAgentResumed),
		builddomain.TypeArtifactUploaded:  orgproj.On(applyArtifactUploaded),
		builddomain.TypeArtifactDeleted:   orgproj.On(applyArtifactDeleted),
	}
}

// Types implements projection.Module.
func (Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(handlers())) }

// Schema implements projection.Module. What is derived is marked so; the rest is what
// the events say. A pipeline's builds go with it.
func (Module) Schema() []string { //nolint:funlen // its tables
	return []string{
		`CREATE TABLE builds (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			pipeline_id INTEGER NOT NULL REFERENCES pipelines (id) ON DELETE CASCADE,
			cluster_id INTEGER REFERENCES clusters (id), -- the pipeline's as it was made
			number INTEGER NOT NULL,
			sha TEXT NOT NULL, -- or a ref
			branch TEXT NOT NULL,
			message TEXT,
			source TEXT NOT NULL,
			creator_id INTEGER NOT NULL REFERENCES users (id),
			env TEXT NOT NULL, -- a JSON object of texts
			meta_data TEXT NOT NULL, -- as env
			pipeline_env TEXT, -- the configuration's own, as it is written
			jobs_made INTEGER NOT NULL DEFAULT 0, -- those that an upload replaced too
			uploads INTEGER NOT NULL DEFAULT 0,
			uploads_env TEXT, -- the top levels' of its uploads so far, the later over the earlier, as JSON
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
			number INTEGER NOT NULL, -- what events name it by: how many were made before it
			place TEXT NOT NULL, -- its step's among the build's (placed)
			rule TEXT NOT NULL, -- its step as jobs.New takes it, as JSON
			step_uuid TEXT NOT NULL,
			kind TEXT NOT NULL, -- the step's
			step_key TEXT,
			label TEXT,
			command TEXT,
			agents TEXT NOT NULL, -- a JSON list
			artifact_paths TEXT,
			priority INTEGER NOT NULL,
			skip_reason TEXT,
			env TEXT, -- its step's own, as it is written
			uploads_env TEXT, -- the build's as the job started, which it keeps
			agent_id INTEGER REFERENCES agents (id), -- null for none, or one nobody named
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
		`CREATE INDEX jobs_by_place ON jobs (build_id, place, number)`,
		`CREATE INDEX jobs_by_agent ON jobs (agent_id, finished_at)`,
		`CREATE TABLE log_parts (
			id INTEGER PRIMARY KEY, -- the event's sequence number, so in order
			job_id INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
			digest TEXT NOT NULL,
			size INTEGER NOT NULL,
			written_at TEXT NOT NULL
		) STRICT`,
		`CREATE INDEX log_parts_by_job ON log_parts (job_id, id)`,
		`CREATE TABLE agents (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			cluster_id INTEGER NOT NULL REFERENCES clusters (id),
			queue_id INTEGER NOT NULL REFERENCES queues (id),
			creator_id INTEGER REFERENCES users (id), -- null if nobody is named
			name TEXT NOT NULL,
			tags TEXT NOT NULL, -- a JSON list
			priority INTEGER,
			hostname TEXT,
			ip_address TEXT,
			version TEXT,
			os TEXT,
			arch TEXT,
			connected_at TEXT NOT NULL,
			stopping_at TEXT, -- when it was told to
			disconnected_at TEXT,
			lost_at TEXT,
			paused_until TEXT, -- a pause ends at it by itself
			pause_note TEXT,
			pause_timeout INTEGER NOT NULL -- in minutes, of the next
		) STRICT`,
		`CREATE INDEX agents_by_name ON agents (organization_id, name)`,
		`CREATE TABLE artifacts (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			job_id INTEGER NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
			build_id INTEGER NOT NULL REFERENCES builds (id) ON DELETE CASCADE,
			number INTEGER NOT NULL, -- among the job's
			path TEXT NOT NULL,
			mime_type TEXT NOT NULL,
			size INTEGER NOT NULL,
			sha1 TEXT NOT NULL,
			state TEXT NOT NULL, -- but for expired, which the clock says
			digest TEXT, -- of its bytes, if it is finished
			uploaded_at TEXT NOT NULL,
			UNIQUE (job_id, number)
		) STRICT`,
		`CREATE INDEX artifacts_by_build ON artifacts (build_id, id)`,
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
	creator := ev.Actor
	if p.Author != "" {
		creator = p.Author
	}
	if err := exec(ctx, tx, `INSERT INTO builds (id, uuid, organization_id, pipeline_id, cluster_id, number, sha, branch, message, source, creator_id, env, meta_data, pipeline_env, created_at)
		SELECT ?, ?, p.organization_id, p.id, p.cluster_id, (SELECT coalesce(max(number), 0) + 1 FROM builds WHERE pipeline_id = p.id), ?, ?, ?, ?,
			(SELECT id FROM users WHERE email_key = ?), ?, ?, ?, ? FROM pipelines p WHERE p.id = ?`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Commit, p.Branch, p.Message, string(p.From()), orgdomain.Fold(creator),
		texts(p.Env), texts(p.MetaData), document(planned.Env), projection.FormatTime(ev.At), pipeline); err != nil {
		return err
	}
	return insertJobs(ctx, tx, ev, ev.Seq, planned, "", 0)
}

// document is a JSON document as a column has it, or null.
func document(d json.RawMessage) any {
	if d == nil {
		return nil
	}
	return string(d)
}

func texts(m map[string]string) string {
	if m == nil {
		return "{}"
	}
	encoded, _ := json.Marshal(m) //nolint:errchkjson // texts always do
	return string(encoded)
}

// placed is the place of a step in its build: a text that sorts as the build's order is
// and never changes. Those of the configuration count up. What a step uploads comes
// right after it, before what it uploaded earlier, so its place begins with the step's.
func placed(uploader string, upload, i int) string {
	if uploader == "" {
		return fmt.Sprintf("%04d", i)
	}
	return fmt.Sprintf("%s%03d%03d", uploader, builddomain.MaxUploads-upload, i)
}

// insertJobs makes the jobs of planned steps, which come after the place of the step
// that uploaded them, or are the build's first. The event makes something and then, of
// each step, the job and the step.
func insertJobs(ctx context.Context, tx *sql.Tx, ev eventlog.Event, build int64, planned builddomain.Planned, uploader string, upload int) error {
	for i, s := range planned.Steps {
		if err := insertJob(ctx, tx, ev, build, planned, i, s, placed(uploader, upload, i)); err != nil {
			return err
		}
	}
	return exec(ctx, tx, `UPDATE builds SET jobs_made = jobs_made + ? WHERE id = ?`, len(planned.Steps), build)
}

func insertJob(ctx context.Context, tx *sql.Tx, ev eventlog.Event, build int64, planned builddomain.Planned, i int, s steps.Step, place string) error {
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
	rule, err := json.Marshal(planned.Rules[i]) //nolint:musttag // only the twin reads it
	if err != nil {
		return fmt.Errorf("%w: a build's step: %w", projection.ErrApply, err)
	}
	// A command alone is run somewhere, so no other job has a cluster.
	return exec(ctx, tx, `INSERT INTO jobs (uuid, build_id, number, place, rule, step_uuid, kind, step_key, label, command, agents, artifact_paths, priority, skip_reason, env, cluster_id, queue_id, created_at)
		SELECT ?, b.id, ?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), ?, nullif(?, ''), ?, nullif(?, ''), ?,
			iif(?, b.cluster_id, NULL), (SELECT q.id FROM queues q WHERE q.cluster_id = b.cluster_id AND q.key = ?), ? FROM builds b WHERE b.id = ?`,
		ids.UUID(ev.At, ev.Seq, 2*i+1), planned.Rules[i].Number, place, string(rule), ids.UUID(ev.At, ev.Seq, 2*i+2), string(s.Kind), s.Key, s.Label, strings.Join(command.Commands, "\n"),
		agents, strings.Join(command.ArtifactPaths, ";"), priority, command.SkipReason, document(planned.StepEnv(i)), s.Kind == steps.KindCommand, planned.Queues[i], projection.FormatTime(ev.At), build)
}

// setEnv puts the variables of an upload's top level over those of the build's uploads
// before it: they are for every command that hasn't started, whoever uploaded it, and for
// later uploads.
func setEnv(ctx context.Context, tx *sql.Tx, build int64, env json.RawMessage) error {
	if env == nil {
		return nil
	}
	all, was := map[string]json.RawMessage{}, []byte(nil)
	if err := tx.QueryRowContext(ctx, `SELECT uploads_env FROM builds WHERE id = ?`, build).Scan(&was); err != nil {
		return fmt.Errorf("%w: a build's env: %w", projection.ErrDatabase, err)
	}
	for _, d := range [][]byte{was, env} {
		if d == nil {
			continue
		}
		if err := json.Unmarshal(d, &all); err != nil {
			return fmt.Errorf("%w: an upload's env: %w", projection.ErrApply, err)
		}
	}
	merged, err := json.Marshal(all)
	if err != nil {
		return fmt.Errorf("%w: an upload's env: %w", projection.ErrApply, err)
	}
	return exec(ctx, tx, `UPDATE builds SET uploads_env = ? WHERE id = ?`, string(merged), build)
}

func applyStepsUploaded(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.StepsUploaded) error {
	var (
		build         int64
		cluster       *int64
		uploads, made int
		place, rule   string
		by            jobs.Step
	)
	err := tx.QueryRowContext(ctx, `SELECT b.id, b.cluster_id, b.uploads, b.jobs_made, j.place, j.rule FROM jobs j JOIN builds b ON b.id = j.build_id
		WHERE j.build_id = `+buildID+` AND j.number = ?`, job(p.JobRef)...).Scan(&build, &cluster, &uploads, &made, &place, &rule)
	if err == nil {
		err = json.Unmarshal([]byte(rule), &by) //nolint:musttag // as it was written
	}
	if err != nil {
		return fmt.Errorf("%w: a job that uploads: %w", projection.ErrDatabase, err)
	}
	dispatch, err := pipeproj.Dispatch(ctx, tx, cluster)
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	planned, refusals := builddomain.PlanUpload(dispatch, p.Definition, by.Number, made)
	if len(refusals) > 0 {
		return fmt.Errorf("%w: an upload that can't be planned: %+v", projection.ErrApply, refusals)
	}
	if p.Replace {
		if err := removePending(ctx, tx, build); err != nil {
			return err
		}
	}
	if err := insertJobs(ctx, tx, ev, build, planned, place, uploads); err != nil {
		return err
	}
	if err := setEnv(ctx, tx, build, planned.Env); err != nil {
		return err
	}
	return exec(ctx, tx, `UPDATE builds SET uploads = uploads + 1 WHERE id = ?`, build)
}

// removePending takes away the jobs that an upload replaces.
func removePending(ctx context.Context, tx *sql.Tx, build int64) error {
	all, err := projection.QueryAll(ctx, tx, func(r *sql.Rows) (jobRow, error) {
		var j jobRow
		return j, r.Scan(&j.id, &j.was.State)
	}, `SELECT id, state FROM jobs WHERE build_id = ?`, build)
	if err != nil {
		return fmt.Errorf("a build's jobs: %w", err)
	}
	for _, j := range all {
		if j.was.State.Pending() {
			if err := exec(ctx, tx, `DELETE FROM jobs WHERE id = ?`, j.id); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyBuildCanceled(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p builddomain.BuildCanceled) error {
	return exec(ctx, tx, `UPDATE builds SET cancel_reason = ? WHERE id = `+buildID, append([]any{string(p.Why())}, named(p.BuildRef)...)...)
}

const theJob = ` WHERE build_id = ` + buildID + ` AND number = ?`

func job(r builddomain.JobRef, set ...any) []any {
	return append(append(set, named(r.BuildRef)...), r.Job)
}

func applyJobAccepted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.JobAccepted) error {
	return exec(ctx, tx, `UPDATE jobs SET accepted_at = ?, agent_id = `+agentID+theJob,
		job(p.JobRef, projection.FormatTime(ev.At), p.Organization, builddomain.AgentName(p.Organization, ev.Actor))...)
}

func applyJobStarted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.JobStarted) error {
	return exec(ctx, tx, `UPDATE jobs SET started_at = ?, uploads_env = (SELECT uploads_env FROM builds WHERE id = jobs.build_id)`+theJob, job(p.JobRef, projection.FormatTime(ev.At))...)
}

func applyJobLogWritten(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.JobLogWritten) error {
	return addLog(ctx, tx, ev, p.JobRef, p.Log)
}

func addLog(ctx context.Context, tx *sql.Tx, ev eventlog.Event, r builddomain.JobRef, log blob.Content) error {
	return exec(ctx, tx, `INSERT INTO log_parts (id, job_id, digest, size, written_at) SELECT ?, id, ?, ?, ? FROM jobs`+theJob,
		job(r, ev.Seq, string(log.Digest), log.Size, projection.FormatTime(ev.At))...)
}

func applyJobFinished(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.JobFinished) error {
	if p.Log != nil {
		if err := addLog(ctx, tx, ev, p.JobRef, *p.Log); err != nil {
			return err
		}
	}
	return exec(ctx, tx, `UPDATE jobs SET exit_status = ?, signal = nullif(?, ''), signal_reason = nullif(?, ''), `+late+theJob, job(p.JobRef, p.ExitStatus, p.Signal, p.SignalReason)...)
}

// late says of a job that ends whether its build was cancelled before.
const late = `late = (SELECT cancel_reason IS NOT NULL FROM builds WHERE id = jobs.build_id)`
