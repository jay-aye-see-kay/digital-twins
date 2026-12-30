// Package builddomain is the domain of builds, of the agents that run their jobs, and
// of what is reported of a job: its progress, its log, the steps it uploads and the
// artifacts it leaves. Its rules are in docs/buildkite.md, "Builds and jobs" and
// "Agents, logs and artifacts".
//
// The writes are causes: a build asked for, a job taken, begun and ended, a build
// cancelled, a job unblocked, retried or stopped, and what time brings on by itself (time.go).
// What each job is doing, and the build, is derived (internal/buildkite/jobs): each write
// that is about a build works it out again as it ends (derive.go), and changes the rows that
// differ, so that a list of builds works nothing out.
package builddomain

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Modules returns the module of builds and that of the runner rules which run their jobs, after
// orgdomain's and pipedomain's.
func Modules() (builds, rules statedb.Module) {
	builds = statedb.Module{
		Name:   "builds",
		Schema: schema(),
		Writes: []statedb.Change{
			statedb.Checked(checkBuildCreated, applyBuildCreated),
			statedb.Checked(checkBuildCanceled, applyBuildCanceled),
			statedb.Checked(checkBuildLifetimeReached, applyBuildLifetimeReached),
			statedb.Checked(checkTimeoutsSet, applyTimeoutsSet),
			statedb.Checked(checkJobUnblocked, applyJobUnblocked),
			statedb.Checked(checkJobRetried, applyJobRetried),
			statedb.Checked(checkJobsRetried, applyJobsRetried),
			statedb.Checked(checkJobCanceled, applyJobCanceled),
			statedb.Checked(checkJobTimedOut, applyJobTimedOut),
			statedb.Checked(checkJobExpired, applyJobExpired),
			statedb.Checked(checkJobAccepted, applyJobAccepted),
			statedb.Checked(checkJobStarted, applyJobStarted),
			statedb.Checked(checkJobLogWritten, applyJobLogWritten),
			statedb.Checked(checkStepsUploaded, applyStepsUploaded),
			statedb.Checked(checkJobFinished, applyJobFinished),
			statedb.Checked(checkAgentConnected, applyAgentConnected),
			statedb.Checked(checkAgentDisconnected, applyAgentDisconnected),
			statedb.Checked(checkAgentLost, applyAgentLost),
			statedb.Checked(checkAgentStopping, applyAgentStopping),
			statedb.Checked(checkAgentPaused, applyAgentPaused),
			statedb.Checked(checkAgentResumed, applyAgentResumed),
			statedb.Checked(checkArtifactUploaded, applyArtifactUploaded),
			statedb.Checked(checkArtifactDeleted, applyArtifactDeleted),
		},
		Systems:   []statedb.System{{Name: "jobs that went with their pipeline", Run: forgetJobs}},
		FollowUps: []statedb.FollowUp{retries},
		// What a runner rule has a job do at a second comes before what time brings on at it: a
		// job that ends as its timeout does has made it (twin).
		Deadlines: []statedb.Deadline{
			ruled,
			deadlines,
		},
	}
	return builds, runners.Module(func(db statedb.DB, r runners.Rule[Outcome]) error {
		if r.Outcome == nil {
			return nil
		}
		return r.Outcome.check(db)
	})
}

// schema has the tables. What is derived is marked so; the rest is what the writes say. A
// pipeline's builds go with it.
func schema() []string { //nolint:funlen // its tables
	return []string{
		`CREATE TABLE timeouts ( -- of the organisations that have set any, in minutes
			organization_id INTEGER PRIMARY KEY REFERENCES organizations (id),
			default_timeout INTEGER NOT NULL,
			maximum_timeout INTEGER NOT NULL,
			expiry INTEGER NOT NULL,
			lifetime INTEGER NOT NULL
		) STRICT`,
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
			first_meta_data TEXT NOT NULL, -- as it was made, before any field of a block's
			configuration TEXT NOT NULL, -- what its steps were read from
			rebuilt_from INTEGER REFERENCES builds (id) ON DELETE CASCADE,
			lifetime INTEGER NOT NULL, -- in minutes from its creation
			pipeline_env TEXT, -- the configuration's own, as it is written
			jobs_made INTEGER NOT NULL DEFAULT 0, -- those that an upload replaced too
			uploads INTEGER NOT NULL DEFAULT 0,
			uploads_env TEXT, -- the top levels' of its uploads so far, the later over the earlier, as JSON
			unblocker_id INTEGER REFERENCES users (id), -- who last unblocked a job of it
			canceled_at TEXT,
			cancel_reason TEXT, -- of one that was cancelled, or null if none was recorded
			closed INTEGER NOT NULL DEFAULT 0, -- whether it was blocked as its lifetime ended
			created_at TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT '', -- derived, as are all below
			rest_state TEXT NOT NULL DEFAULT '',
			started_at TEXT,
			failing_at TEXT,
			finished_at TEXT,
			finishes INTEGER NOT NULL DEFAULT 0, -- how often it has come to a state that is over, a blocked one too
			scheduled_jobs INTEGER NOT NULL DEFAULT 0,
			running_jobs INTEGER NOT NULL DEFAULT 0,
			due_at TEXT, -- when time alone does something to it next, or null for never (time.go)
			due_job INTEGER, -- the number of the job that it does it to, or null for the build itself
			UNIQUE (pipeline_id, number)
		) STRICT`,
		`CREATE INDEX builds_by_organization ON builds (organization_id, id)`,
		`CREATE INDEX builds_by_pipeline ON builds (pipeline_id, id)`,
		`CREATE INDEX builds_by_origin ON builds (rebuilt_from) WHERE rebuilt_from IS NOT NULL`, // or deleting one scans them all
		`CREATE INDEX builds_at_work ON builds (pipeline_id, state, scheduled_jobs, running_jobs)`,
		`CREATE INDEX builds_due ON builds (due_at, id) WHERE due_at IS NOT NULL`,
		`CREATE TABLE jobs (
			id INTEGER PRIMARY KEY, -- in the order they were made
			uuid TEXT NOT NULL UNIQUE,
			build_id INTEGER NOT NULL REFERENCES builds (id) ON DELETE CASCADE,
			number INTEGER NOT NULL, -- what a write names it by: how many were made before it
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
			fields TEXT, -- a block's or an input's, as steps.Field has them, as JSON
			timeout INTEGER NOT NULL, -- in minutes, or 0 for none
			retries TEXT NOT NULL, -- Retries, as JSON
			attempt INTEGER NOT NULL DEFAULT 0, -- how many jobs of the step were before it
			retry_of INTEGER REFERENCES jobs (id) ON DELETE CASCADE, -- the last of them
			retried_in TEXT, -- the UUID of the job that it was retried in, which an upload can replace
			retry_type TEXT, -- how it was
			retried_by INTEGER REFERENCES users (id),
			retrying TEXT, -- what the retry has as retries that its end calls for, until there is one
			replaced INTEGER NOT NULL DEFAULT 0, -- whether an upload has replaced its step since
			env TEXT, -- its step's own, as it is written
			unblocker_id INTEGER REFERENCES users (id), -- the build's as the job started, which it keeps
			uploads_env TEXT, -- the build's as the job started, which it keeps
			agent_id INTEGER REFERENCES agents (id), -- null for none, or one nobody named
			cluster_id INTEGER REFERENCES clusters (id),
			queue_id INTEGER REFERENCES queues (id),
			expiry INTEGER NOT NULL, -- in minutes from its creation, if nobody takes it
			created_at TEXT NOT NULL,
			scheduled_at TEXT NOT NULL, -- its step's first job's, or that of the job which uploaded it
			unblocked_at TEXT,
			unblocked_by INTEGER REFERENCES users (id),
			accepted_at TEXT,
			started_at TEXT,
			exit_status INTEGER,
			signal TEXT,
			signal_reason TEXT,
			canceled INTEGER NOT NULL DEFAULT 0, -- alone, and not with its build
			timed_out_at TEXT,
			expired INTEGER NOT NULL DEFAULT 0,
			late INTEGER NOT NULL DEFAULT 0, -- whether it ended after the build was cancelled
			log_size INTEGER NOT NULL DEFAULT 0, -- of all its log_parts
			rule_left INTEGER NOT NULL DEFAULT 0, -- how much of what its runner rule says it has left by now
			state TEXT NOT NULL DEFAULT '', -- derived, as are all below
			rest_state TEXT NOT NULL DEFAULT '',
			soft_failed INTEGER NOT NULL DEFAULT 0,
			unblockable INTEGER NOT NULL DEFAULT 0,
			turn INTEGER NOT NULL DEFAULT 0,
			runnable_at TEXT,
			finished_at TEXT,
			UNIQUE (build_id, number)
		) STRICT`,
		`CREATE INDEX jobs_by_place ON jobs (build_id, place, number)`,
		`CREATE INDEX jobs_by_source ON jobs (retry_of) WHERE retry_of IS NOT NULL`, // as builds_by_origin
		`CREATE INDEX jobs_by_agent ON jobs (agent_id, finished_at)`,
		`CREATE INDEX jobs_retrying ON jobs (id) WHERE retrying IS NOT NULL`,
		`CREATE TABLE log_parts (
			id INTEGER PRIMARY KEY, -- the number of the write, so in order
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
			pause_timeout INTEGER NOT NULL, -- in minutes, of the next
			last_finished INTEGER NOT NULL DEFAULT 0, -- the number of the write by which a job of its ended last,
			last_succeeded INTEGER NOT NULL DEFAULT 0 -- and that by which one ended well
		) STRICT`,
		`CREATE INDEX agents_by_name ON agents (organization_id, name)`,
		`CREATE INDEX agents_there ON agents (queue_id, id) WHERE disconnected_at IS NULL AND lost_at IS NULL`,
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
		`CREATE INDEX artifacts_begun ON artifacts (job_id, path) WHERE state = 'new'`,
		changesTable,
	}
}

// The kinds of refusal that are rules of this domain's, by what is asked for.
const (
	NoBuild    refusal.Kind = "no-build"
	NoJob      refusal.Kind = "no-job"
	NoArtifact refusal.Kind = "no-artifact" // or one that is deleted
	NoAgent    refusal.Kind = "no-agent"    // that is connected

	// MessageSkips and the two after it are why a build "doesn't qualify to run", though
	// nothing is wrong with what was asked.
	MessageSkips     refusal.Kind = "message-skips"
	BranchesDisabled refusal.Kind = "branches-disabled"
	BranchMismatch   refusal.Kind = "branch-mismatch"

	BuildOver refusal.Kind = "build-over" // or blocked: there is nothing to cancel

	NotRetriable   refusal.Kind = "not-retriable" // what the job is, or how it ended
	RetryPast      refusal.Kind = "retry-past-lifetime"
	RetryCanceled  refusal.Kind = "retry-in-canceled-build"
	RetriedAlready refusal.Kind = "already-retried"
	RetryDisabled  refusal.Kind = "retry-disabled" // by its step
	JobQuota       refusal.Kind = "job-quota"
	NothingToRetry refusal.Kind = "nothing-to-retry"

	NotABlock        refusal.Kind = "not-a-block"
	UnblockPast      refusal.Kind = "unblock-past-lifetime"
	UnblockCanceled  refusal.Kind = "unblock-in-canceled-build"
	UnblockedAlready refusal.Kind = "already-unblocked"
	UnblockEarly     refusal.Kind = "not-unblockable-yet"

	CancelNoCommand  refusal.Kind = "cancel-no-command"
	CancelingAlready refusal.Kind = "already-canceling"
	NothingToCancel  refusal.Kind = "nothing-to-cancel"

	AgentLeaving   refusal.Kind = "agent-stopping"
	AgentHeld      refusal.Kind = "agent-paused"
	AgentNotPaused refusal.Kind = "agent-not-paused"
)

// why is a refusal by a rule.
func why(k refusal.Kind, words string) error {
	return refusal.Because(refusal.Reason{Kind: k, Words: words})
}

// missing is the refusal of what names something that isn't there.
func missing(k refusal.Kind, format string, args ...any) error {
	return refusal.Because(refusal.Reason{Kind: k, Words: fmt.Sprintf(format, args...), As: write.ErrReference})
}

// encoded is a value as a column of JSON has it.
func encoded(v any) string {
	text, err := json.Marshal(v)
	if err != nil {
		panic(err) // which the state makes a fault
	}
	return string(text)
}

// BuildRef names a build: its pipeline by the slug it has by then.
type BuildRef struct {
	Organization string `json:"organization"`
	Pipeline     string `json:"pipeline"`
	Build        int    `json:"build"` // its number
}

// build is a build as a rule asks of it.
type build struct {
	id, pipeline  int64
	cluster       *int64    // that which the pipeline was in, or nil: the build keeps it
	lifetime      time.Time // its end
	made, uploads int
	canceled      bool
	state         jobs.BuildState
	rest          string // that as REST has it
}

func (r BuildRef) find(db statedb.DB) (b build, err error) {
	var (
		created time.Time
		minutes int
	)
	if db.Get(`SELECT b.id, b.pipeline_id, b.cluster_id, b.created_at, b.lifetime, b.jobs_made, b.uploads, b.canceled_at IS NOT NULL, b.state, b.rest_state
		FROM organizations o JOIN pipelines p ON p.organization_id = o.id JOIN builds b ON b.pipeline_id = p.id WHERE o.slug = ? AND p.slug = ? AND b.number = ?`,
		[]any{r.Organization, r.Pipeline, r.Build},
		&b.id, &b.pipeline, &b.cluster, statedb.ScanTime(&created), &minutes, &b.made, &b.uploads, &b.canceled, &b.state, &b.rest) {
		b.lifetime = MinutesAfter(created, minutes)
		return b, nil
	}
	if _, err := pipedomain.PipelineID(db, r.Organization, r.Pipeline); err != nil {
		return b, err //nolint:wrapcheck // it says what it is
	}
	return b, missing(NoBuild, "%s/%s has no build %d", r.Organization, r.Pipeline, r.Build)
}

// names is where the columns of buildName go: what names a build by now, for who has joined
// its pipeline and organisation.
func names(r *BuildRef) []any { return []any{&r.Organization, &r.Pipeline, &r.Build} }

const (
	buildName = `o.slug, p.slug, b.number`
	ofBuild   = ` JOIN pipelines p ON p.id = b.pipeline_id JOIN organizations o ON o.id = b.organization_id`
)

// JobRef names a job of a build.
type JobRef struct {
	BuildRef

	// Job is its number in the build: how many were made before it. It says nothing of
	// where the job is listed, and an upload changes it for none. It has to be said.
	Job *int `json:"job"`
}

// job is a job as a rule asks of it.
type job struct {
	id          int64
	step        int // the number of its step: that of the first job of it
	kind        steps.Kind
	place       string // where in the build it is (Placed)
	state       jobs.State
	unblockable bool
	agents      []string // the rules of which can take it
	queue       *int64   // nil for none
	queueKey    string
	paused      bool   // dispatch of its queue is
	agent       *int64 // who took it, or nil if the harness never said
	exit        *int
	timeout     int // in minutes, or 0 for none
	started     time.Time
	expires     time.Time // when it is given up if nobody takes it
	canceled    bool      // alone
	timedOut    bool
	retried     bool // there is a later job of the step
	retrying    bool // there is to be one, by a rule of its step
	log         int64
	left        int // how much of what its runner rule says it has left by now
}

func (r JobRef) find(db statedb.DB) (b build, j job, err error) {
	if b, err = r.BuildRef.find(db); err != nil {
		return b, j, err
	}
	if r.Job == nil {
		return b, j, fmt.Errorf("%w: which job of build %d isn't said", write.ErrInvalid, r.Build)
	}
	j, there := jobWhere(db, `j.build_id = ? AND j.number = ?`, b.id, *r.Job)
	switch {
	case there:
		return b, j, nil
	case *r.Job < 0 || *r.Job >= b.made:
		return b, j, missing(NoJob, "build %d of %s has no job %d", r.Build, r.Pipeline, *r.Job)
	}
	return b, j, missing(NoJob, "job %d of build %d of %s was replaced by an upload", *r.Job, r.Build, r.Pipeline)
}

func jobWhere(db statedb.DB, where string, args ...any) (j job, there bool) {
	var (
		created time.Time
		expiry  int
	)
	there = db.Get(`SELECT j.id, coalesce(j.rule ->> 'number', 0), j.kind, j.place, j.state, j.unblockable, j.agents, j.queue_id,
			coalesce((SELECT key FROM queues WHERE id = j.queue_id), ''), (SELECT paused_at FROM queues WHERE id = j.queue_id) IS NOT NULL, j.agent_id, j.exit_status, j.timeout,
			coalesce(j.started_at, j.created_at), j.created_at, j.expiry, j.canceled, j.timed_out_at IS NOT NULL, j.retried_in IS NOT NULL, j.retrying IS NOT NULL, j.log_size, j.rule_left
		FROM jobs j WHERE `+where, args, // no LEFT JOIN, with which SQLite plans it again for every other job
		&j.id, &j.step, &j.kind, &j.place, &j.state, &j.unblockable, statedb.ScanJSON(&j.agents), &j.queue, &j.queueKey, &j.paused, &j.agent, &j.exit, &j.timeout,
		statedb.ScanTime(&j.started), statedb.ScanTime(&created), &expiry, &j.canceled, &j.timedOut, &j.retried, &j.retrying, &j.log, &j.left)
	j.expires = MinutesAfter(created, expiry)
	return j, there
}

// checked is the job of a write that its rules have taken.
func (r JobRef) checked(tx statedb.Tx) (build, job) {
	b, j, err := r.find(tx.DB)
	if err != nil {
		panic(err)
	}
	return b, j
}

// checked is the build of a write that its rules have taken.
func (r BuildRef) checked(tx statedb.Tx) build {
	b, err := r.find(tx.DB)
	if err != nil {
		panic(err)
	}
	return b
}

// Placed is the place of a step in its build: a text that sorts as the build's order is
// and never changes. Those of the configuration count up. What a step uploads comes
// right after it, before what it uploaded earlier, so its place begins with the step's.
func Placed(uploader string, upload, i int) string {
	if uploader == "" {
		return fmt.Sprintf("%04d", i)
	}
	return fmt.Sprintf("%s%03d%03d", uploader, MaxUploads-upload, i)
}
