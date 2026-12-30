package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 370: deployments and their statuses (docs/domain-deployments.md). A
// row is one deployment_created or one deployment_status_created. What a
// deployment's state is comes of its latest status when read (DeploymentState).

func deploymentTables() []string {
	return []string{
		`CREATE TABLE deployments (
		-- id is the sequence of the deployment_created
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		ref TEXT NOT NULL,
		task TEXT NOT NULL,
		-- environment is as its latest status names it, original_environment as it was made
		original_environment TEXT NOT NULL,
		environment TEXT NOT NULL,
		description TEXT,
		-- payload is JSON, an object or a string; '' for a request without one
		payload TEXT NOT NULL,
		transient INTEGER NOT NULL CHECK (transient IN (0, 1)),
		production INTEGER NOT NULL CHECK (production IN (0, 1)),
		creator_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		-- updated_at is when its latest status was made
		updated_at TEXT NOT NULL,
		-- job_id is the check run of the job of a workflow run that it is of, NULL for none
		job_id INTEGER,
		-- latest_only says that only its latest status is shown: a job's, to an environment
		-- that had no protection as the deployment was made
		latest_only INTEGER NOT NULL CHECK (latest_only IN (0, 1)),
		-- state is its latest status's, '' with none
		state TEXT NOT NULL DEFAULT '',
		-- inactive_by_id is who makes it inactive next, once a later one to its environment has
		-- succeeded (followDeployments), NULL for nobody
		inactive_by_id INTEGER REFERENCES actors (id) ON DELETE NO ACTION
	) STRICT`,
		`CREATE INDEX deployments_active ON deployments (repo_id, environment, id) WHERE state = 'success'`,
		`CREATE INDEX deployments_inactive_next ON deployments (id) WHERE inactive_by_id IS NOT NULL`,
		`CREATE INDEX deployments_by_job ON deployments (job_id) WHERE job_id IS NOT NULL`,
		`CREATE INDEX deployments_by_repo ON deployments (repo_id, id)`,
		`CREATE TABLE deployment_statuses (
		-- id is the sequence of the deployment_status_created
		id INTEGER PRIMARY KEY,
		deployment_id INTEGER NOT NULL REFERENCES deployments (id) ON DELETE CASCADE,
		state TEXT NOT NULL CHECK (state IN ('error', 'failure', 'inactive', 'in_progress', 'queued', 'pending', 'success', 'waiting')), -- waiting is a job's alone
		description TEXT,
		-- environment is the deployment's from this status on
		environment TEXT NOT NULL,
		environment_url TEXT,
		log_url TEXT,
		creator_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX deployment_statuses_by_deployment ON deployment_statuses (deployment_id, id)`,
	}
}

func applyDeploymentCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.DeploymentCreated) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	creator, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	// The environment first: a job's deployment shows its latest status alone where the
	// environment has no protection (LatestOnly).
	if err := deployedTo(ctx, tx, ev, repo, p.Environment); err != nil {
		return err
	}
	var job sql.NullInt64
	if p.Job != 0 {
		job = sql.NullInt64{Int64: p.Job, Valid: true}
		tx.Exec(`UPDATE check_runs SET deployment_id = ? WHERE id = ?`, ev.Seq, p.Job)
	}
	return execOne(ctx, tx, `INSERT INTO deployments
		(id, repo_id, sha, ref, task, original_environment, environment, description, payload, transient, production, creator_id, created_at, updated_at, job_id, latest_only)
		SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?12, ?13,
			?13 IS NOT NULL AND en.wait_timer = 0 AND en.policy = '' AND NOT EXISTS (SELECT 1 FROM environment_reviewers r WHERE r.environment_id = en.id)
		FROM environments en WHERE en.repo_id = ?2 AND en.name_key = ?14`,
		ev.Seq, repo, p.SHA, p.Ref, p.Task, p.Environment, p.Description, string(p.Payload), p.TransientEnvironment, p.Production(), creator, ts(ev), job, key(p.Environment))
}

// applyDeploymentStatusCreated records a status. Its environment is the one
// it names, else the deployment's as it is, which is the last status's
// (documented). Its log URL is the request's log_url, or the target_url that
// it replaces. The deployment takes the environment and the time (believed:
// a deployment's updated_at is its latest status's).
func applyDeploymentStatusCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.DeploymentStatusCreated) error {
	creator, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	// Another's than the twin's own changes nothing of the job's run.
	if job := jobOfDeployment(tx.DB, p.Deployment); job != 0 && madeForJob(tx.DB, ev, job) {
		tx.Exec(`UPDATE check_runs SET deployed = ? WHERE id = ?`, string(p.State), job)
	}
	if p.Environment != nil {
		if err := execOne(ctx, tx, `UPDATE deployments SET environment = ? WHERE id = ?`, *p.Environment, p.Deployment); err != nil {
			return err
		}
		repo, err := repoIDOf(ctx, tx, p.Repo)
		if err != nil {
			return err
		}
		if err := deployedTo(ctx, tx, ev, repo, *p.Environment); err != nil {
			return err
		}
	}
	logURL := p.LogURL
	if logURL == nil {
		logURL = p.TargetURL
	}
	if err := execOne(ctx, tx, `INSERT INTO deployment_statuses (id, deployment_id, state, description, environment, environment_url, log_url, creator_id, created_at)
		SELECT ?, id, ?, ?, environment, ?, ?, ?, ? FROM deployments WHERE id = ?`,
		ev.Seq, string(p.State), p.Description, p.EnvironmentURL, logURL, creator, ts(ev), p.Deployment); err != nil {
		return err
	}
	tx.Exec(`UPDATE deployments SET updated_at = ?, state = ?, inactive_by_id = NULL WHERE id = ?`, ts(ev), string(p.State), p.Deployment)
	if p.AutoInactivates() {
		// "All prior non-transient, non-production environment deployments in the same repository
		// with the same environment name", and of those only the ones "that had a success state"
		// (documented). A job's is made inactive by who made it, and not by who deployed after
		// (observed: docs/domain-deployments.md#a-jobs-environment).
		tx.ExecAll(`UPDATE deployments AS d SET inactive_by_id = IIF(d.job_id IS NULL, ?, d.creator_id) FROM deployments later
			WHERE later.id = ? AND d.repo_id = later.repo_id AND d.id < later.id AND d.environment = later.environment AND d.state = 'success' AND NOT d.transient AND NOT d.production`, creator, p.Deployment)
	}
	return nil
}

func applyDeploymentDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.DeploymentDeleted) error {
	return execOne(ctx, tx, `DELETE FROM deployments WHERE id = ?`, p.Deployment)
}

// deploymentFeature is card 370's: deployments and their statuses.
func deploymentFeature() feature {
	moves := none(projection.Believed, "domain-deployments.md: a deployment is a commit's, and moves no issue or pull request")
	return feature{
		Name:   "deployments",
		Tables: deploymentTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeDeploymentCreated:       projection.Checked(checkDeploymentCreated, applyDeploymentCreated),
			prdomain.TypeDeploymentStatusCreated: projection.Checked(checkDeploymentStatusCreated, applyDeploymentStatusCreated),
			prdomain.TypeDeploymentDeleted:       projection.Checked(checkDeploymentDeleted, applyDeploymentDeleted),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeDeploymentCreated:       moves,
			prdomain.TypeDeploymentStatusCreated: moves,
			prdomain.TypeDeploymentDeleted:       moves,
		},
	}
}

// Deployment is one deployment: REST's deployment, GraphQL's Deployment.
type Deployment struct {
	ID     int64
	RepoID int64
	SHA    string
	// Ref is what its request named: a branch, a tag or a SHA.
	Ref  string
	Task string
	// Environment is its latest status's, OriginalEnvironment the one it
	// was made for.
	Environment         string
	OriginalEnvironment string
	Description         *string
	// Payload is JSON, an object or a string; empty for a request without
	// one.
	Payload    json.RawMessage
	Transient  bool
	Production bool
	Creator    orgproj.Account
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Latest is its latest status, nil with none.
	Latest *DeploymentStatus
	// JobID is the check run of the job of a workflow run whose deployment it is, 0
	// for none.
	JobID int64
	// LatestOnly says that only its latest status is shown: a job's, to an environment
	// that had no protection as it was made (believed, docs/domain-deployments.md, DP17).
	LatestOnly bool
	// Lapsed says that DeploymentAbandonedAfter has passed, as the read sees
	// it, since the deployment last changed.
	Lapsed bool
}

// NodeID is the deployment's node ID (ids.Deployment).
func (d Deployment) NodeID() string { return ids.NodeInRepo(ids.Deployment, d.RepoID, d.ID) }

// DeploymentStatus is one status of a deployment: REST's deployment-status,
// GraphQL's DeploymentStatus.
type DeploymentStatus struct {
	ID           int64
	RepoID       int64
	DeploymentID int64
	State        prdomain.DeploymentStatusState
	Description  *string
	// Environment is the deployment's as this status left it.
	Environment string
	// EnvironmentURL and LogURL are nil when the status was made without
	// them. LogURL is also REST's target_url.
	EnvironmentURL *string
	LogURL         *string
	Creator        orgproj.Account
	// CreatedAt is also its updated_at: a status never changes.
	CreatedAt time.Time
}

// NodeID is the status's node ID (ids.DeploymentStatus).
func (s DeploymentStatus) NodeID() string {
	return ids.NodeInRepo(ids.DeploymentStatus, s.RepoID, s.ID)
}

// DeploymentAbandonedAfter is how long a pending deployment may go without a
// status before it reads abandoned (documented, GraphQL's DeploymentState:
// "The pending deployment was not updated after 30 minutes").
const DeploymentAbandonedAfter = 30 * time.Minute

// deploymentLapsed is SQL for "DeploymentAbandonedAfter has passed since
// deployment d last changed, as the read sees it".
const deploymentLapsed = `(strftime('%Y-%m-%dT%H:%M:%SZ', d.updated_at, '+1800 seconds') <= ` + projection.ReadNow + `)`

// DeploymentState is GraphQL's DeploymentState of a deployment as it was
// read, in the enum's own words (believed, from the enum's descriptions): a
// deployment is what its latest status says, but that a successful one is
// ACTIVE, an inactive one of a transient environment DESTROYED, and one
// that is pending, with no status or a pending one, ABANDONED once
// DeploymentAbandonedAfter has passed since it last changed.
func DeploymentState(d Deployment) string {
	state := prdomain.DeploymentPending
	if d.Latest != nil {
		state = d.Latest.State
	}
	switch state {
	case prdomain.DeploymentSuccess:
		return "ACTIVE"
	case prdomain.DeploymentInactive:
		if d.Transient {
			return "DESTROYED"
		}
	case prdomain.DeploymentPending:
		if d.Lapsed {
			return "ABANDONED"
		}
	case prdomain.DeploymentError, prdomain.DeploymentFailure, prdomain.DeploymentInProgress, prdomain.DeploymentQueued, prdomain.DeploymentWaiting:
	}
	return strings.ToUpper(string(state))
}

// DeploymentFilter narrows a list of deployments: an empty field is any.
type DeploymentFilter struct {
	SHA, Ref, Task string
	// Environments are the environments to list, as the deployments have
	// them now; none is any.
	Environments []string
}

func (f DeploymentFilter) conds(repoID int64) (conds []string, args []any) {
	conds, args = []string{`d.repo_id = ?`}, []any{repoID}
	for _, c := range []struct{ column, value string }{{"d.sha", f.SHA}, {"d.ref", f.Ref}, {"d.task", f.Task}} {
		if c.value != "" {
			conds, args = append(conds, c.column+` = ?`), append(args, c.value)
		}
	}
	if len(f.Environments) > 0 {
		conds = append(conds, `d.environment IN (?`+strings.Repeat(`, ?`, len(f.Environments)-1)+`)`)
		for _, name := range f.Environments {
			args = append(args, name)
		}
	}
	return conds, args
}

// statusShown is SQL for "status s is shown": any, but of a deployment that shows its
// latest alone (LatestOnly), where it is that one.
const statusShown = `(s.id = (SELECT max(l.id) FROM deployment_statuses l WHERE l.deployment_id = s.deployment_id)
	OR NOT (SELECT d.latest_only FROM deployments d WHERE d.id = s.deployment_id))`

const (
	deploymentColumns = `d.id, d.repo_id, d.sha, d.ref, d.task, d.original_environment, d.environment, d.description, d.payload,
		d.transient, d.production, d.creator_id, d.created_at, d.updated_at, d.job_id, d.latest_only, ` + deploymentLapsed
	deploymentStatusColumns = `s.id, s.deployment_id, s.state, s.description, s.environment, s.environment_url, s.log_url, s.creator_id, s.created_at`
)

type deploymentRow struct {
	d                Deployment
	job              sql.NullInt64
	desc             sql.NullString
	payload          string
	creator          int64
	created, updated string
}

func scanDeploymentRow(scan func(dest ...any) error) (deploymentRow, error) {
	var x deploymentRow
	err := scan(&x.d.ID, &x.d.RepoID, &x.d.SHA, &x.d.Ref, &x.d.Task, &x.d.OriginalEnvironment, &x.d.Environment, &x.desc, &x.payload,
		&x.d.Transient, &x.d.Production, &x.creator, &x.created, &x.updated, &x.job, &x.d.LatestOnly, &x.d.Lapsed)
	return x, scanErr(err)
}

type deploymentStatusRow struct {
	s         DeploymentStatus
	state, at string
	desc      sql.NullString
	env, log  sql.NullString
	creator   int64
}

func scanDeploymentStatusRow(scan func(dest ...any) error) (deploymentStatusRow, error) {
	var x deploymentStatusRow
	err := scan(&x.s.ID, &x.s.DeploymentID, &x.state, &x.desc, &x.s.Environment, &x.env, &x.log, &x.creator, &x.at)
	return x, scanErr(err)
}

// Deployments lists a repository's deployments that pass the filter, by when
// they were made, newest first if asked, ties by ID.
func (r *Reader) Deployments(ctx context.Context, v Viewer, repoID int64, f DeploymentFilter, newest bool, page projection.PageArgs) (projection.Paged[Deployment], error) {
	none := projection.Paged[Deployment]{}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	conds, args := f.conds(repoID)
	rows, err := projection.Paginate(ctx, e.db, projection.Spec[deploymentRow]{
		Select: deploymentColumns, From: `FROM deployments d`, Where: conds, Args: args,
		Key: `d.created_at`, ID: `d.id`, CheckKey: isTimestamp, Descending: newest, Page: page, Scan: scanDeploymentRow,
	})
	if err != nil {
		return none, fmt.Errorf("list deployments: %w", err)
	}
	out := projection.Paged[Deployment]{Items: make([]Deployment, len(rows.Items)), Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}
	for i, x := range rows.Items {
		if out.Items[i], err = e.deployment(ctx, x); err != nil {
			return none, err
		}
	}
	return out, nil
}

// Deployment is the repository's deployment with the ID, or ErrNotFound (also
// for another repository's).
func (r *Reader) Deployment(ctx context.Context, v Viewer, repoID, id int64) (Deployment, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Deployment{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (deploymentRow, error) { return scanDeploymentRow(rows.Scan) },
		`SELECT `+deploymentColumns+` FROM deployments d WHERE d.repo_id = ? AND d.id = ?`, repoID, id)
	if err != nil {
		return Deployment{}, err
	}
	if len(rows) == 0 {
		return Deployment{}, fmt.Errorf("%w: deployment %d", ErrNotFound, id)
	}
	return e.deployment(ctx, rows[0])
}

// DeploymentOfStatus is the ID of the deployment that a status of the
// repository is of: what the status's node ID doesn't say. ErrNotFound for
// none.
func (r *Reader) DeploymentOfStatus(ctx context.Context, v Viewer, repoID, status int64) (int64, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return 0, err
	}
	ids, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT d.id FROM deployment_statuses s JOIN deployments d ON d.id = s.deployment_id WHERE d.repo_id = ? AND s.id = ?`, repoID, status)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, fmt.Errorf("%w: deployment status %d", ErrNotFound, status)
	}
	return ids[0], nil
}

func (e *env) deployment(ctx context.Context, x deploymentRow) (Deployment, error) {
	d := x.d
	d.Description, d.Payload, d.JobID = optional(x.desc), json.RawMessage(x.payload), x.job.Int64
	var err error
	if d.CreatedAt, err = parseTime(x.created, "deployment created_at", d.ID); err != nil {
		return d, err
	}
	if d.UpdatedAt, err = parseTime(x.updated, "deployment updated_at", d.ID); err != nil {
		return d, err
	}
	if d.Creator, err = e.account(ctx, x.creator); err != nil {
		return d, err
	}
	latest, err := queryAll(ctx, e.db, func(rows *sql.Rows) (deploymentStatusRow, error) { return scanDeploymentStatusRow(rows.Scan) },
		`SELECT `+deploymentStatusColumns+` FROM deployment_statuses s WHERE s.deployment_id = ? ORDER BY s.id DESC LIMIT 1`, d.ID)
	if err != nil {
		return d, err
	}
	if len(latest) > 0 {
		st, err := e.deploymentStatus(ctx, d.RepoID, latest[0])
		if err != nil {
			return d, err
		}
		d.Latest = &st
	}
	return d, nil
}

// DeploymentStatuses lists a deployment's statuses by when they were made,
// newest first if asked, ties by ID. ErrNotFound for a deployment the
// repository hasn't got.
func (r *Reader) DeploymentStatuses(ctx context.Context, v Viewer, repoID, deployment int64, newest bool, page projection.PageArgs) (projection.Paged[DeploymentStatus], error) {
	none := projection.Paged[DeploymentStatus]{}
	if _, err := r.Deployment(ctx, v, repoID, deployment); err != nil {
		return none, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	rows, err := projection.Paginate(ctx, e.db, projection.Spec[deploymentStatusRow]{
		Select: deploymentStatusColumns, From: `FROM deployment_statuses s`, Where: []string{`s.deployment_id = ?`, statusShown}, Args: []any{deployment},
		Key: `s.created_at`, ID: `s.id`, CheckKey: isTimestamp, Descending: newest, Page: page, Scan: scanDeploymentStatusRow,
	})
	if err != nil {
		return none, fmt.Errorf("list deployment statuses: %w", err)
	}
	out := projection.Paged[DeploymentStatus]{Items: make([]DeploymentStatus, len(rows.Items)), Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}
	for i, x := range rows.Items {
		if out.Items[i], err = e.deploymentStatus(ctx, repoID, x); err != nil {
			return none, err
		}
	}
	return out, nil
}

// DeploymentStatus is a status of a deployment of the repository, or
// ErrNotFound (also for another deployment's).
func (r *Reader) DeploymentStatus(ctx context.Context, v Viewer, repoID, deployment, id int64) (DeploymentStatus, error) {
	if _, err := r.Deployment(ctx, v, repoID, deployment); err != nil {
		return DeploymentStatus{}, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return DeploymentStatus{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (deploymentStatusRow, error) { return scanDeploymentStatusRow(rows.Scan) },
		`SELECT `+deploymentStatusColumns+` FROM deployment_statuses s WHERE s.deployment_id = ? AND s.id = ? AND `+statusShown, deployment, id)
	if err != nil {
		return DeploymentStatus{}, err
	}
	if len(rows) == 0 {
		return DeploymentStatus{}, fmt.Errorf("%w: deployment status %d", ErrNotFound, id)
	}
	return e.deploymentStatus(ctx, repoID, rows[0])
}

func (e *env) deploymentStatus(ctx context.Context, repoID int64, x deploymentStatusRow) (DeploymentStatus, error) {
	s := x.s
	s.RepoID, s.State = repoID, prdomain.DeploymentStatusState(x.state)
	s.Description, s.EnvironmentURL, s.LogURL = optional(x.desc), optional(x.env), optional(x.log)
	var err error
	if s.CreatedAt, err = parseTime(x.at, "deployment status created_at", s.ID); err != nil {
		return s, err
	}
	s.Creator, err = e.account(ctx, x.creator)
	return s, err
}
