package buildproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Build is a build.
type Build struct {
	ID, PipelineID int64
	UUID           string
	Number         int
	Commit, Branch string
	Message        *string // nil if none was given
	Source         string
	Creator        orgproj.User
	Env, MetaData  map[string]string
	// Canceled is that it was, CancelReason why, or nil if no reason was recorded, and
	// Closed that it was blocked as its lifetime ended, which is MaxLifetimeAt.
	Canceled, Closed bool
	CancelReason     *string
	MaxLifetimeAt    time.Time
	RebuiltFrom      *Origin // nil for a build that is no rebuild
	JobsMade         int     // the retries too, and those that an upload replaced

	State jobs.BuildState
	REST  string // its state as REST has it

	CreatedAt time.Time
	// StartedAt, FailingAt and FinishedAt are nil until then.
	StartedAt, FailingAt, FinishedAt *time.Time
	// Finishes is how often it has come to a state that is over, a blocked one too: two
	// blocks in a row are twice, though its state doesn't change.
	Finishes int
}

// Origin is a build that another is a rebuild of, in the same pipeline.
type Origin struct {
	UUID   string
	Number int
}

// Job is a job of a build.
type Job struct {
	ID, BuildID    int64
	Number         int // what events name it by
	UUID, StepUUID string
	Kind           steps.Kind
	// Key, Label, Command, ArtifactPaths and SkipReason are nil where the step has
	// none.
	Key, Label, Command, ArtifactPaths, SkipReason *string
	Agents                                         []string
	Priority                                       int
	Cluster, Queue                                 *string // their UUIDs

	State       jobs.State
	REST        string // its state as REST has it
	SoftFailed  bool
	Unblockable bool

	// Taken is that an agent has or had it, and Agent its ID, or nil if nobody said
	// which.
	Taken                bool
	Agent                *int64
	ExitStatus           *int
	Signal, SignalReason *string

	Timeout     int           // in minutes, or 0 for none
	Fields      []steps.Field // a block's or an input's
	UnblockedAt *time.Time
	UnblockedBy *orgproj.User
	// Unblocker is who last unblocked a job of the build, as the job started if it has.
	Unblocker *orgproj.User
	// Manual is what its step says of retrying it by hand.
	Manual steps.ManualRetry
	// Attempt is how many jobs of its step were before it, and Source the last of them,
	// or nil. RetriedIn is the UUID of the job that it was retried in itself, or nil, and
	// RetryType how: by RetriedBy, or by itself.
	Attempt              int
	Source               *RetrySource
	RetriedIn, RetryType *string
	RetriedBy            *orgproj.User

	CreatedAt, ScheduledAt            time.Time
	RunnableAt, StartedAt, FinishedAt *time.Time
}

// RetrySource is a job that was retried, and how, as the retry has it.
type RetrySource struct {
	UUID, Type string        // RetryManual or RetryAutomatic
	By         *orgproj.User // nil for one that nobody asked for
}

// Filter is what a list of builds is narrowed by. What is empty asks for nothing.
type Filter struct {
	Pipeline int64
	// Branches may have a * for any text. Of each of these lists, any one will do.
	Branches, Commits, States []string
	Creator                   string // a user's UUID
	// CreatedFrom and FinishedFrom are the first times that will do, and CreatedTo the
	// first that won't.
	CreatedFrom, CreatedTo, FinishedFrom *time.Time
	MetaData                             map[string]string
	// AtWork leaves out a build whose every command is for a queue that is paused.
	AtWork bool
}

// Reader reads the projection. Every read is of the state at the clock's now.
type Reader struct{ p *projection.Projection }

// NewReader reads p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// conditions are a statement's, and what they are asked with.
type conditions struct {
	where []string
	args  []any
}

func (c *conditions) and(condition string, args ...any) {
	c.where, c.args = append(c.where, condition), append(c.args, args...)
}

// either asks that a column has one of some values, if there are any. With patterns,
// one with a * in it is a pattern.
func (c *conditions) either(column string, values []string, patterns bool) {
	if len(values) == 0 {
		return
	}
	one, args := make([]string, len(values)), make([]any, len(values))
	for i, v := range values {
		one[i], args[i] = column+` = ?`, v
		if patterns && strings.Contains(v, "*") {
			// ? and [ are special to GLOB too.
			one[i], args[i] = column+` GLOB ?`, strings.NewReplacer("[", "[[]", "?", "[?]").Replace(v)
		}
	}
	c.and(strings.Join(one, ` OR `), args...)
}

// whole is a bound as whole seconds, which every time kept is: a part of one is rounded
// up, so that the same builds are on each side of it. The last second that can be kept,
// of the year 9999, stays.
func whole(t time.Time) time.Time {
	if up := t.Add(time.Second - 1).Truncate(time.Second); up.UTC().Year() <= 9999 {
		return up
	}
	return t
}

// Builds are an organisation's, the newest first.
func (r *Reader) Builds(ctx context.Context, organization int64, f Filter, page projection.PageArgs) (projection.Paged[Build], error) {
	c := conditions{[]string{`b.organization_id = ?`}, []any{organization}}
	if f.Pipeline != 0 {
		c.and(`b.pipeline_id = ?`, f.Pipeline)
	}
	c.either(`b.branch`, f.Branches, true)
	c.either(`b.sha`, f.Commits, false)
	c.either(`b.state`, f.States, false)
	if f.Creator != "" {
		c.and(`u.uuid = ?`, f.Creator)
	}
	for _, bound := range []struct {
		condition string
		at        *time.Time
	}{{`b.created_at >= ?`, f.CreatedFrom}, {`b.created_at < ?`, f.CreatedTo}, {`b.finished_at >= ?`, f.FinishedFrom}} {
		if bound.at != nil {
			c.and(bound.condition, projection.FormatTime(whole(*bound.at)))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(f.MetaData)) {
		c.and(`EXISTS (SELECT 1 FROM json_each(b.meta_data) m WHERE m.key = ? AND m.value = ?)`, key, f.MetaData[key])
	}
	if f.AtWork {
		c.and(`NOT EXISTS (SELECT 1 FROM jobs j WHERE j.build_id = b.id AND j.kind = 'command')
			OR EXISTS (SELECT 1 FROM jobs j LEFT JOIN queues q ON q.id = j.queue_id WHERE j.build_id = b.id AND j.kind = 'command' AND q.paused_at IS NULL)`)
	}
	return r.builds(ctx, c, page)
}

// Build is a pipeline's build with a number, or orgproj.ErrNotFound.
func (r *Reader) Build(ctx context.Context, pipeline int64, number int) (Build, error) {
	return only(r.builds(ctx, conditions{[]string{`b.pipeline_id = ?`, `b.number = ?`}, []any{pipeline, number}}, projection.PageArgs{Size: 1}))
}

// ByID is the build with an ID, which is its event's sequence number.
func (r *Reader) ByID(ctx context.Context, id int64) (Build, error) {
	return only(r.builds(ctx, conditions{[]string{`b.id = ?`}, []any{id}}, projection.PageArgs{Size: 1}))
}

func (r *Reader) builds(ctx context.Context, c conditions, page projection.PageArgs) (projection.Paged[Build], error) {
	return list(ctx, r, projection.Spec[Build]{
		Select: `b.id, b.uuid, b.pipeline_id, b.number, b.sha, b.branch, b.message, b.source, b.env, b.meta_data, b.canceled_at IS NOT NULL, b.closed, b.cancel_reason,
			b.lifetime, o.uuid, o.number, b.jobs_made, b.finishes, b.state, b.rest_state,
			b.created_at, b.started_at, b.failing_at, b.finished_at, ` + orgproj.UserColumns,
		From:  `FROM builds b JOIN users u ON u.id = b.creator_id LEFT JOIN builds o ON o.id = b.rebuilt_from`,
		Where: c.where, Args: c.args, ID: `b.id`, Descending: true, Page: page,
		Scan: func(scan func(dest ...any) error) (Build, error) {
			var (
				b             Build
				env, metaData string
				lifetime      int
				from          *string
				number        *int
			)
			if err := scan(slices.Concat([]any{
				&b.ID, &b.UUID, &b.PipelineID, &b.Number, &b.Commit, &b.Branch, &b.Message, &b.Source, &env, &metaData, &b.Canceled, &b.Closed, &b.CancelReason,
				&lifetime, &from, &number, &b.JobsMade, &b.Finishes, &b.State, &b.REST,
				orgproj.Time(&b.CreatedAt), pipeproj.MaybeTime(&b.StartedAt), pipeproj.MaybeTime(&b.FailingAt), pipeproj.MaybeTime(&b.FinishedAt),
			}, orgproj.UserScan(&b.Creator))...); err != nil {
				return b, err
			}
			if err := errors.Join(json.Unmarshal([]byte(env), &b.Env), json.Unmarshal([]byte(metaData), &b.MetaData)); err != nil {
				return b, fmt.Errorf("%w: a build: %w", projection.ErrDatabase, err)
			}
			b.MaxLifetimeAt = builddomain.MinutesAfter(b.CreatedAt, lifetime)
			if from != nil && number != nil {
				b.RebuiltFrom = &Origin{UUID: *from, Number: *number}
			}
			return b, nil
		},
	})
}

const (
	jobKey     = `j.id`
	jobColumns = `j.id, j.uuid, j.build_id, j.number, j.step_uuid, j.kind, j.step_key, j.label, j.command, j.agents, j.artifact_paths, j.priority, j.skip_reason,
		c.uuid, q.uuid, j.state, j.rest_state, j.soft_failed, j.unblockable, j.accepted_at IS NOT NULL, j.agent_id, j.exit_status, j.signal, j.signal_reason,
		j.timeout, j.fields, j.unblocked_at, ` + userOf + `j.unblocked_by),
		` + userOf + `iif(j.started_at IS NULL, (SELECT unblocker_id FROM builds WHERE id = j.build_id), j.unblocker_id)), j.retries, j.attempt, s.uuid, s.retry_type, ` + userOf + `s.retried_by),
		j.retried_in, j.retry_type, ` + userOf + `j.retried_by), j.created_at, j.scheduled_at, j.runnable_at, j.started_at, j.finished_at`
	// userOf is a user as maybeUser scans one, by the ID that comes after it.
	userOf   = `(SELECT json_object('ID', id, 'UUID', uuid, 'Email', email, 'Name', name, 'CreatedAt', created_at) FROM users WHERE id = `
	fromJobs = `FROM jobs j LEFT JOIN jobs s ON s.id = j.retry_of LEFT JOIN clusters c ON c.id = j.cluster_id LEFT JOIN queues q ON q.id = j.queue_id`
)

// maybeUser scans a user in a column of their own, or null.
type maybeUser struct{ u **orgproj.User }

// Scan implements sql.Scanner.
func (s maybeUser) Scan(v any) error {
	text, ok := v.(string)
	if *s.u = nil; !ok {
		return nil
	}
	if err := json.Unmarshal([]byte(text), s.u); err != nil { //nolint:musttag // userOf has its fields' names
		return fmt.Errorf("%w: a user: %w", projection.ErrDatabase, err)
	}
	return nil
}

func scanJob(scan func(dest ...any) error) (Job, error) {
	var (
		j               Job
		agents, retries string
		fields          []byte
		source, how     *string
		by              *orgproj.User
		retry           builddomain.Retries
	)
	if err := scan(&j.ID, &j.UUID, &j.BuildID, &j.Number, &j.StepUUID, &j.Kind, &j.Key, &j.Label, &j.Command, &agents, &j.ArtifactPaths, &j.Priority, &j.SkipReason,
		&j.Cluster, &j.Queue, &j.State, &j.REST, &j.SoftFailed, &j.Unblockable, &j.Taken, &j.Agent, &j.ExitStatus, &j.Signal, &j.SignalReason,
		&j.Timeout, &fields, pipeproj.MaybeTime(&j.UnblockedAt), maybeUser{&j.UnblockedBy}, maybeUser{&j.Unblocker}, &retries, &j.Attempt, &source, &how, maybeUser{&by},
		&j.RetriedIn, &j.RetryType, maybeUser{&j.RetriedBy}, orgproj.Time(&j.CreatedAt), orgproj.Time(&j.ScheduledAt), pipeproj.MaybeTime(&j.RunnableAt), pipeproj.MaybeTime(&j.StartedAt), pipeproj.MaybeTime(&j.FinishedAt)); err != nil {
		return j, err
	}
	err := errors.Join(json.Unmarshal([]byte(agents), &j.Agents), json.Unmarshal([]byte(retries), &retry)) //nolint:musttag // as it was written
	if fields != nil {
		err = errors.Join(err, json.Unmarshal(fields, &j.Fields)) //nolint:musttag // as above
	}
	if err != nil {
		return j, fmt.Errorf("%w: a job: %w", projection.ErrDatabase, err)
	}
	j.Manual = retry.Rule.Manual
	if source != nil && how != nil {
		j.Source = &RetrySource{UUID: *source, Type: *how, By: by}
	}
	return j, nil
}

// JobsOf are the jobs of some builds, by the build's ID, each build's in its order.
// With atWork, those for a queue that is paused are left out, and without retried, those
// that were.
func (r *Reader) JobsOf(ctx context.Context, builds []int64, atWork, retried bool) (map[int64][]Job, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("jobs: %w", err)
	}
	paused := ``
	if atWork {
		paused = ` AND q.paused_at IS NULL`
	}
	if !retried {
		paused += notRetried
	}
	all, err := projection.QueryAll(ctx, db, func(r *sql.Rows) (Job, error) { return scanJob(r.Scan) },
		`SELECT `+jobColumns+` `+fromJobs+` WHERE j.build_id IN (SELECT value FROM json_each(?))`+paused+` ORDER BY j.build_id, j.place, j.number`, pipeproj.IDs(builds))
	if err != nil {
		return nil, fmt.Errorf("jobs: %w", err)
	}
	out := make(map[int64][]Job, len(builds))
	for _, j := range all {
		out[j.BuildID] = append(out[j.BuildID], j)
	}
	return out, nil
}

// JobFilter is what a list of jobs is narrowed by. What is empty asks for nothing.
type JobFilter struct {
	States []string // as REST has them
	Key    string   // its step's
	Latest bool     // leaves out those that were retried
}

const notRetried = ` AND j.retried_in IS NULL`

// Jobs are a build's, in its order.
func (r *Reader) Jobs(ctx context.Context, build int64, f JobFilter, page projection.PageArgs) (projection.Paged[Job], error) {
	c := conditions{[]string{`j.build_id = ?`}, []any{build}}
	c.either(`j.rest_state`, f.States, false)
	if f.Key != "" {
		c.and(`j.step_key = ?`, f.Key)
	}
	if f.Latest {
		c.and(`j.retried_in IS NULL`)
	}
	return list(ctx, r, projection.Spec[Job]{Select: jobColumns, From: fromJobs, Where: c.where, Args: c.args, Key: `j.place`, ID: jobKey, Page: page, Scan: scanJob})
}

// JobByID is the job with an ID, or orgproj.ErrNotFound.
func (r *Reader) JobByID(ctx context.Context, id int64) (Job, error) {
	return only(list(ctx, r, projection.Spec[Job]{Select: jobColumns, From: fromJobs, Where: []string{`j.id = ?`}, Args: []any{id}, ID: jobKey, Page: projection.PageArgs{Size: 1}, Scan: scanJob}))
}

// LogPart is a piece of a job's log, as one event told it.
type LogPart struct {
	Digest    digest.Digest
	Size      int64
	WrittenAt time.Time
}

// Log is the pieces of a job's log so far, in order: none for one that is empty.
func (r *Reader) Log(ctx context.Context, job int64) ([]LogPart, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("a log: %w", err)
	}
	out, err := projection.QueryAll(ctx, db, func(r *sql.Rows) (LogPart, error) {
		var p LogPart
		return p, r.Scan(&p.Digest, &p.Size, orgproj.Time(&p.WrittenAt))
	}, `SELECT digest, size, written_at FROM log_parts WHERE job_id = ? ORDER BY id`, job)
	if err != nil {
		return nil, fmt.Errorf("a log: %w", err)
	}
	return out, nil
}

// Env is the variables of a job that somebody wrote, as JSON objects and each over those
// before it: its pipeline's configuration's, its build's, its build's uploads' and its
// step's. One that there is none of is nil.
func (r *Reader) Env(ctx context.Context, job int64) ([]json.RawMessage, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("an environment: %w", err)
	}
	out := make([]json.RawMessage, 4)
	_, err = projection.QueryAll(ctx, db, func(r *sql.Rows) (any, error) {
		return nil, r.Scan((*[]byte)(&out[0]), (*[]byte)(&out[1]), (*[]byte)(&out[2]), (*[]byte)(&out[3]))
	}, `SELECT b.pipeline_env, b.env, iif(j.started_at IS NULL, b.uploads_env, j.uploads_env), j.env FROM jobs j JOIN builds b ON b.id = j.build_id WHERE j.id = ?`, job)
	if err != nil {
		return nil, fmt.Errorf("an environment: %w", err)
	}
	return out, nil
}

// Job is an organisation's job with a UUID, or orgproj.ErrNotFound.
func (r *Reader) Job(ctx context.Context, organization int64, uuid string) (Job, error) {
	return only(list(ctx, r, projection.Spec[Job]{
		Select: jobColumns, From: fromJobs + ` JOIN builds b ON b.id = j.build_id`, Where: []string{`b.organization_id = ?`, `j.uuid = ?`}, Args: []any{organization, uuid},
		ID: jobKey, Page: projection.PageArgs{Size: 1}, Scan: scanJob,
	}))
}

// Counts are how much a pipeline has to do.
type Counts struct{ ScheduledBuilds, RunningBuilds, ScheduledJobs, RunningJobs int }

// Counts are those of some pipelines, by their IDs. One with nothing to do isn't there.
func (r *Reader) Counts(ctx context.Context, pipelines []int64) (map[int64]Counts, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("counts: %w", err)
	}
	out := map[int64]Counts{}
	_, err = projection.QueryAll(ctx, db, func(r *sql.Rows) (int64, error) {
		var (
			id int64
			c  Counts
		)
		err := r.Scan(&id, &c.ScheduledBuilds, &c.RunningBuilds, &c.ScheduledJobs, &c.RunningJobs)
		out[id] = c
		return id, err //nolint:wrapcheck // QueryAll wraps it
	}, `SELECT pipeline_id, sum(state = 'scheduled'), sum(state IN ('running', 'failing')), sum(scheduled_jobs), sum(running_jobs) FROM builds
		WHERE pipeline_id IN (SELECT value FROM json_each(?)) AND state IN ('scheduled', 'running', 'failing') GROUP BY pipeline_id`, pipeproj.IDs(pipelines))
	if err != nil {
		return nil, fmt.Errorf("counts: %w", err)
	}
	return out, nil
}

// Configuration is what a build's own steps were read from.
func (r *Reader) Configuration(ctx context.Context, build int64) (string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", fmt.Errorf("a configuration: %w", err)
	}
	var out string
	if _, err = projection.QueryAll(ctx, db, func(r *sql.Rows) (any, error) { return nil, r.Scan(&out) }, `SELECT configuration FROM builds WHERE id = ?`, build); err != nil {
		return "", fmt.Errorf("a configuration: %w", err)
	}
	return out, nil
}

// StatesOf are the states, as REST has them, of a pipeline's builds of a branch.
func (r *Reader) StatesOf(ctx context.Context, pipeline int64, branch string) ([]string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("earlier builds: %w", err)
	}
	out, err := projection.QueryAll(ctx, db, func(r *sql.Rows) (string, error) {
		var state string
		return state, r.Scan(&state)
	}, `SELECT DISTINCT rest_state FROM builds WHERE pipeline_id = ? AND branch = ?`, pipeline, branch)
	if err != nil {
		return nil, fmt.Errorf("earlier builds: %w", err)
	}
	return out, nil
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
