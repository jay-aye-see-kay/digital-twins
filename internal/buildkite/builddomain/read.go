package builddomain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Build is a build.
type Build struct {
	ID, PipelineID int64
	UUID           string
	Number         int
	Commit, Branch string
	Message        *string // nil if none was given
	Source         string
	Creator        orgdomain.User
	Env, MetaData  map[string]string
	// Canceled is that it was, CancelReason why, or nil if no reason was recorded, and
	// Closed that it was blocked as its lifetime ended, which is MaxLifetimeAt.
	Canceled, Closed bool
	CancelReason     *string
	MaxLifetimeAt    time.Time
	RebuiltFrom      *Origin // nil for a build that is no rebuild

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
	Number         int // what a write names it by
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
	UnblockedBy *orgdomain.User
	// Unblocker is who last unblocked a job of the build, as the job started if it has.
	Unblocker *orgdomain.User
	// Attempt is how many jobs of its step were before it, and Source the last of them,
	// or nil. RetriedIn is the UUID of the job that it was retried in itself, or nil, and
	// RetryType how: by RetriedBy, or by itself.
	Attempt              int
	Source               *RetrySource
	RetriedIn, RetryType *string
	RetriedBy            *orgdomain.User

	CreatedAt, ScheduledAt            time.Time
	RunnableAt, StartedAt, FinishedAt *time.Time
}

// RetrySource is a job that was retried, and how, as the retry has it.
type RetrySource struct {
	UUID, Type string          // RetryManual or RetryAutomatic
	By         *orgdomain.User // nil for one that nobody asked for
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
func Builds(db statedb.DB, organization int64, f Filter, page statedb.PageArgs) statedb.Paged[Build] {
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
			c.and(bound.condition, statedb.FormatTime(whole(*bound.at)))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(f.MetaData)) {
		c.and(`EXISTS (SELECT 1 FROM json_each(b.meta_data) m WHERE m.key = ? AND m.value = ?)`, key, f.MetaData[key])
	}
	if f.AtWork {
		c.and(`NOT EXISTS (SELECT 1 FROM jobs j WHERE j.build_id = b.id AND j.kind = 'command')
			OR EXISTS (SELECT 1 FROM jobs j LEFT JOIN queues q ON q.id = j.queue_id WHERE j.build_id = b.id AND j.kind = 'command' AND q.paused_at IS NULL)`)
	}
	return orgdomain.Page(db, buildsWhere(c), page)
}

// BuildNumbered is a pipeline's build with a number.
func BuildNumbered(db statedb.DB, pipeline int64, number int) (Build, bool) {
	return orgdomain.First(db, buildsWhere(conditions{[]string{`b.pipeline_id = ?`, `b.number = ?`}, []any{pipeline, number}}))
}

// BuildByID is the build with an ID, which is the number of the write that made it. It is there.
func BuildByID(db statedb.DB, id int64) Build {
	return orgdomain.The(db, buildsWhere(conditions{[]string{`b.id = ?`}, []any{id}}))
}

func buildsWhere(c conditions) statedb.Spec[Build] {
	return statedb.Spec[Build]{
		Select: `b.id, b.uuid, b.pipeline_id, b.number, b.sha, b.branch, b.message, b.source, b.env, b.meta_data, b.canceled_at IS NOT NULL, b.closed, b.cancel_reason,
			b.lifetime, o.uuid, o.number, b.finishes, b.state, b.rest_state,
			b.created_at, b.started_at, b.failing_at, b.finished_at, ` + orgdomain.UserColumns,
		From:  `FROM builds b JOIN users u ON u.id = b.creator_id LEFT JOIN builds o ON o.id = b.rebuilt_from`,
		Where: c.where, Args: c.args, ID: `b.id`, Descending: true,
		Scan: func(scan func(dest ...any) error) (Build, error) {
			var (
				b        Build
				lifetime int
				from     *string
				number   *int
			)
			if err := scan(slices.Concat([]any{
				&b.ID, &b.UUID, &b.PipelineID, &b.Number, &b.Commit, &b.Branch, &b.Message, &b.Source, statedb.ScanJSON(&b.Env), statedb.ScanJSON(&b.MetaData), &b.Canceled, &b.Closed, &b.CancelReason,
				&lifetime, &from, &number, &b.Finishes, &b.State, &b.REST,
				statedb.ScanTime(&b.CreatedAt), statedb.ScanMaybeTime(&b.StartedAt), statedb.ScanMaybeTime(&b.FailingAt), statedb.ScanMaybeTime(&b.FinishedAt),
			}, b.Creator.Columns())...); err != nil {
				return b, err
			}
			b.MaxLifetimeAt = MinutesAfter(b.CreatedAt, lifetime)
			if from != nil && number != nil {
				b.RebuiltFrom = &Origin{UUID: *from, Number: *number}
			}
			return b, nil
		},
	}
}

const (
	jobColumns = `j.id, j.uuid, j.build_id, j.number, j.step_uuid, j.kind, j.step_key, j.label, j.command, j.agents, j.artifact_paths, j.priority, j.skip_reason,
		c.uuid, q.uuid, j.state, j.rest_state, j.soft_failed, j.unblockable, j.accepted_at IS NOT NULL, j.agent_id, j.exit_status, j.signal, j.signal_reason,
		j.timeout, j.fields, j.unblocked_at, ` + userOf + `j.unblocked_by),
		` + userOf + `iif(j.started_at IS NULL, (SELECT unblocker_id FROM builds WHERE id = j.build_id), j.unblocker_id)), j.attempt, s.uuid, s.retry_type, ` + userOf + `s.retried_by),
		j.retried_in, j.retry_type, ` + userOf + `j.retried_by), j.created_at, j.scheduled_at, j.runnable_at, j.started_at, j.finished_at`
	// userOf is a user as maybeUser scans one, by the ID that comes after it.
	userOf   = `(SELECT json_object('ID', id, 'UUID', uuid, 'Email', email, 'Name', name, 'CreatedAt', created_at) FROM users WHERE id = `
	fromJobs = `FROM jobs j LEFT JOIN jobs s ON s.id = j.retry_of LEFT JOIN clusters c ON c.id = j.cluster_id LEFT JOIN queues q ON q.id = j.queue_id`
)

// maybeUser scans a user in a column of their own, or null.
type maybeUser struct{ u **orgdomain.User }

// Scan implements sql.Scanner.
func (s maybeUser) Scan(v any) error {
	text, ok := v.(string)
	if *s.u = nil; !ok {
		return nil
	}
	if err := json.Unmarshal([]byte(text), s.u); err != nil { //nolint:musttag // userOf has its fields' names
		return fmt.Errorf("%w: a user: %w", statedb.ErrDatabase, err)
	}
	return nil
}

func scanJob(scan func(dest ...any) error) (Job, error) {
	var (
		j           Job
		source, how *string
		by          *orgdomain.User
	)
	if err := scan(&j.ID, &j.UUID, &j.BuildID, &j.Number, &j.StepUUID, &j.Kind, &j.Key, &j.Label, &j.Command, statedb.ScanJSON(&j.Agents), &j.ArtifactPaths, &j.Priority, &j.SkipReason,
		&j.Cluster, &j.Queue, &j.State, &j.REST, &j.SoftFailed, &j.Unblockable, &j.Taken, &j.Agent, &j.ExitStatus, &j.Signal, &j.SignalReason,
		&j.Timeout, statedb.ScanJSON(&j.Fields), statedb.ScanMaybeTime(&j.UnblockedAt), maybeUser{&j.UnblockedBy}, maybeUser{&j.Unblocker}, &j.Attempt, &source, &how, maybeUser{&by},
		&j.RetriedIn, &j.RetryType, maybeUser{&j.RetriedBy}, statedb.ScanTime(&j.CreatedAt), statedb.ScanTime(&j.ScheduledAt), statedb.ScanMaybeTime(&j.RunnableAt), statedb.ScanMaybeTime(&j.StartedAt), statedb.ScanMaybeTime(&j.FinishedAt)); err != nil {
		return j, err
	}
	if source != nil && how != nil {
		j.Source = &RetrySource{UUID: *source, Type: *how, By: by}
	}
	return j, nil
}

// JobsOf are the jobs of some builds, by the build's ID, each build's in its order.
// With atWork, those for a queue that is paused are left out, and without retried, those
// that were.
func JobsOf(db statedb.DB, builds []int64, atWork, retried bool) map[int64][]Job {
	paused := ``
	if atWork {
		paused = ` AND q.paused_at IS NULL`
	}
	if !retried {
		paused += notRetried
	}
	out := make(map[int64][]Job, len(builds))
	for _, j := range statedb.All(db, func(row *sql.Rows) (Job, error) { return scanJob(row.Scan) },
		`SELECT `+jobColumns+` `+fromJobs+` WHERE j.build_id IN (SELECT value FROM json_each(?))`+paused+` ORDER BY j.build_id, j.place, j.number`, pipedomain.IDs(builds)) {
		out[j.BuildID] = append(out[j.BuildID], j)
	}
	return out
}

// UnderWay are the numbers of a pipeline's builds that aren't over (jobs.BuildState.Over), the
// first first.
func UnderWay(db statedb.DB, pipeline int64) []int {
	return statedb.All(db, statedb.Column[int], `SELECT number FROM builds WHERE pipeline_id = ? AND state IN (?, ?, ?, ?) ORDER BY number`, pipeline, jobs.BuildScheduled, jobs.BuildRunning, jobs.BuildFailing, jobs.BuildCanceling)
}

// JobFilter is what a list of jobs is narrowed by. What is empty asks for nothing.
type JobFilter struct {
	States []string // as REST has them
	Key    string   // its step's
	Latest bool     // leaves out those that were retried
}

const notRetried = ` AND j.retried_in IS NULL`

// Jobs are a build's in the order that they were made in, and not in its own: an upload puts
// jobs among those there are, where a walk by cursor may have passed. The error is of a cursor.
func Jobs(db statedb.DB, build int64, f JobFilter, page statedb.PageArgs) (statedb.Paged[Job], error) {
	c := conditions{[]string{`j.build_id = ?`}, []any{build}}
	c.either(`j.rest_state`, f.States, false)
	if f.Key != "" {
		c.and(`j.step_key = ?`, f.Key)
	}
	if f.Latest {
		c.and(`j.retried_in IS NULL`)
	}
	s := jobsWhere(c)
	s.Key, s.NumberKey, s.Page = `j.number`, true, page
	return statedb.Paginate(db.Context(), db, s)
}

// JobByID is the job with an ID. It is there.
func JobByID(db statedb.DB, id int64) Job {
	return orgdomain.The(db, jobsWhere(conditions{[]string{`j.id = ?`}, []any{id}}))
}

// JobByUUID is an organisation's job with a UUID.
func JobByUUID(db statedb.DB, organization int64, uuid string) (Job, bool) {
	return orgdomain.First(db, jobsWhere(conditions{[]string{`j.uuid = ?`, `(SELECT organization_id FROM builds WHERE id = j.build_id) = ?`}, []any{uuid, organization}}))
}

func jobsWhere(c conditions) statedb.Spec[Job] {
	return statedb.Spec[Job]{Select: jobColumns, From: fromJobs, Where: c.where, Args: c.args, ID: `j.id`, Scan: scanJob}
}

// LogPart is a piece of a job's log, as one write told it.
type LogPart struct {
	Digest    digest.Digest
	Size      int64
	WrittenAt time.Time
}

// LogOf is the pieces of a job's log so far, in order: none for one that is empty.
func LogOf(db statedb.DB, job int64) []LogPart {
	return statedb.All(db, func(row *sql.Rows) (p LogPart, err error) {
		return p, row.Scan(&p.Digest, &p.Size, statedb.ScanTime(&p.WrittenAt))
	},
		`SELECT digest, size, written_at FROM log_parts WHERE job_id = ? ORDER BY id`, job)
}

// EnvOf is the variables of a job that somebody wrote, as JSON objects and each over those
// before it: its pipeline's configuration's, its build's, its build's uploads' and its
// step's. One that there is none of is nil.
func EnvOf(db statedb.DB, job int64) (all [4]json.RawMessage) {
	db.Row(`SELECT b.pipeline_env, b.env, iif(j.started_at IS NULL, b.uploads_env, j.uploads_env), j.env FROM jobs j JOIN builds b ON b.id = j.build_id WHERE j.id = ?`, []any{job},
		(*[]byte)(&all[0]), (*[]byte)(&all[1]), (*[]byte)(&all[2]), (*[]byte)(&all[3]))
	return all
}

// Counts are how much a pipeline has to do.
type Counts struct{ ScheduledBuilds, RunningBuilds, ScheduledJobs, RunningJobs int }

// CountsOf are those of some pipelines, by their IDs. One with nothing to do isn't there.
func CountsOf(db statedb.DB, pipelines ...int64) map[int64]Counts {
	out := map[int64]Counts{}
	statedb.All(db, func(row *sql.Rows) (id int64, err error) {
		var c Counts
		err = row.Scan(&id, &c.ScheduledBuilds, &c.RunningBuilds, &c.ScheduledJobs, &c.RunningJobs)
		out[id] = c
		return id, err
	}, `SELECT pipeline_id, sum(state = 'scheduled'), sum(state IN ('running', 'failing')), sum(scheduled_jobs), sum(running_jobs) FROM builds
		WHERE pipeline_id IN (SELECT value FROM json_each(?)) AND state IN ('scheduled', 'running', 'failing') GROUP BY pipeline_id`, pipedomain.IDs(pipelines))
	return out
}
