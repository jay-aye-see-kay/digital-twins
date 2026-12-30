package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 371: environments (docs/domain-deployments.md#environments). A row is
// an environment that an administrator configured, or that a deployment
// named first; its reviewers and name patterns are rows of their own.

func environmentTables() []string {
	return []string{
		`CREATE TABLE environments (
		-- id is the sequence of the environment_configured that made it, or for one
		-- that a deployment made the first child of that event's
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		name_key TEXT NOT NULL,
		wait_timer INTEGER NOT NULL,
		prevent_self_review INTEGER NOT NULL CHECK (prevent_self_review IN (0, 1)),
		policy TEXT NOT NULL CHECK (policy IN ('', 'protected_branches', 'custom_branch_policies')),
		-- rules_seq is the sequence of the event that last configured it, which its
		-- protection rules' IDs are children of; 0 for one never configured
		rules_seq INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE (repo_id, name_key)
	) STRICT`,
		`CREATE TABLE environment_reviewers (
		environment_id INTEGER NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		user_id INTEGER REFERENCES actors (id) ON DELETE CASCADE,
		team_id INTEGER REFERENCES teams (id) ON DELETE CASCADE,
		PRIMARY KEY (environment_id, position),
		CHECK ((user_id IS NULL) != (team_id IS NULL))
	) STRICT`,
		`CREATE TABLE environment_patterns (
		-- id is the sequence of the deployment_branch_policy_created
		id INTEGER PRIMARY KEY,
		environment_id INTEGER NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		target TEXT NOT NULL CHECK (target IN ('branch', 'tag'))
	) STRICT`,
		`CREATE TABLE deployment_reviews (
		-- id is the sequence of the deployments_reviewed
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		-- run_id is the workflow run's, as workflow_runs has it
		run_id INTEGER NOT NULL,
		state TEXT NOT NULL CHECK (state IN ('approved', 'rejected')),
		comment TEXT NOT NULL,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX deployment_reviews_by_run ON deployment_reviews (run_id, id)`,
		`CREATE TABLE deployment_review_environments (
		review_id INTEGER NOT NULL REFERENCES deployment_reviews (id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		environment_id INTEGER NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
		PRIMARY KEY (review_id, position)
	) STRICT`,
	}
}

// applyDeploymentsReviewed records a review of the jobs that wait for environments. What
// it does to the jobs their own writes say.
func applyDeploymentsReviewed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.DeploymentsReviewed) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO deployment_reviews (id, repo_id, run_id, state, comment, user_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ev.Seq, repo, p.Run, p.State, p.Comment, user, ts(ev)); err != nil {
		return err
	}
	for i, name := range p.Environments {
		id, err := environmentIDOf(ctx, tx, p.Repo, name)
		if err != nil {
			return err
		}
		if err := execOne(ctx, tx, `INSERT INTO deployment_review_environments (review_id, position, environment_id) VALUES (?, ?, ?)`, ev.Seq, i, id); err != nil {
			return err
		}
	}
	letJobsGo(tx, p)
	return nil
}

// environmentIDOf is the ID of a repository's environment by name, ignoring
// case.
func environmentIDOf(ctx context.Context, tx projection.Tx, repo, name string) (int64, error) {
	return one[int64](ctx, tx, `SELECT en.id FROM environments en JOIN repos r ON r.id = en.repo_id WHERE r.full_name_key = ? AND en.name_key = ?`, key(repo), key(name))
}

// deployedTo makes the environment a deployment names, if the repository has
// none of the name (believed: as a workflow's job does, documented: "Running a
// workflow that references an environment that does not exist will create an
// environment with the referenced name").
func deployedTo(ctx context.Context, tx projection.Tx, ev eventlog.Event, repoID int64, name string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO environments (id, repo_id, name, name_key, wait_timer, prevent_self_review, policy, rules_seq, created_at, updated_at)
		SELECT ?, ?, ?, ?, 0, 0, '', 0, ?, ? WHERE NOT EXISTS (SELECT 1 FROM environments WHERE repo_id = ? AND name_key = ?)`,
		ids.Child(ev.Seq, 1), repoID, name, key(name), ts(ev), ts(ev), repoID, key(name))
	if err != nil {
		return fmt.Errorf("%w: environment %q: %w", projection.ErrDatabase, name, err)
	}
	return nil
}

func applyEnvironmentConfigured(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.EnvironmentConfigured) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO environments (id, repo_id, name, name_key, wait_timer, prevent_self_review, policy, rules_seq, created_at, updated_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?1, ?8, ?8)
		ON CONFLICT (repo_id, name_key) DO UPDATE SET wait_timer = ?5, prevent_self_review = ?6, rules_seq = ?1, updated_at = ?8,
			policy = ?7`, ev.Seq, repo, p.Name, key(p.Name), p.WaitTimer, p.PreventSelfReview, string(p.BranchPolicy), ts(ev)); err != nil {
		return fmt.Errorf("%w: environment %q: %w", projection.ErrDatabase, p.Name, err)
	}
	id, err := environmentIDOf(ctx, tx, p.Repo, p.Name)
	if err != nil {
		return err
	}
	if p.BranchPolicy != prdomain.BranchPolicyCustom {
		if err := exec(ctx, tx, `DELETE FROM environment_patterns WHERE environment_id = ?`, id); err != nil {
			return err
		}
	}
	if err := exec(ctx, tx, `DELETE FROM environment_reviewers WHERE environment_id = ?`, id); err != nil {
		return err
	}
	for i, r := range p.Reviewers {
		var user, team sql.NullInt64
		if r.User != "" {
			user.Valid = true
			user.Int64, err = actorIDOf(ctx, tx, r.User)
		} else {
			team.Valid = true
			team.Int64, err = teamIDOf(ctx, tx, p.Repo, r.Team)
		}
		if err != nil {
			return err
		}
		if err := execOne(ctx, tx, `INSERT INTO environment_reviewers (environment_id, position, user_id, team_id) VALUES (?, ?, ?, ?)`, id, i, user, team); err != nil {
			return err
		}
	}
	return nil
}

func applyEnvironmentDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.EnvironmentDeleted) error {
	id, err := environmentIDOf(ctx, tx, p.Repo, p.Name)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM environments WHERE id = ?`, id)
}

func applyBranchPolicyCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.DeploymentBranchPolicyCreated) error {
	id, err := environmentIDOf(ctx, tx, p.Repo, p.Environment)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO environment_patterns (id, environment_id, name, target) VALUES (?, ?, ?, ?)`, ev.Seq, id, p.Name, string(p.Target))
}

func applyBranchPolicyUpdated(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.DeploymentBranchPolicyUpdated) error {
	return execOne(ctx, tx, `UPDATE environment_patterns SET name = ? WHERE id = ?`, p.Name, p.Policy)
}

func applyBranchPolicyDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.DeploymentBranchPolicyDeleted) error {
	return execOne(ctx, tx, `DELETE FROM environment_patterns WHERE id = ?`, p.Policy)
}

// environmentFeature is card 371's: environments.
func environmentFeature() feature {
	moves := none(projection.Believed, "domain-deployments.md: an environment is a repository's setting, and moves no issue or pull request")
	return feature{
		Name:   "environments",
		Tables: environmentTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeEnvironmentConfigured:         projection.Checked(checkEnvironmentConfigured, applyEnvironmentConfigured),
			prdomain.TypeEnvironmentDeleted:            projection.Checked(checkEnvironmentDeleted, applyEnvironmentDeleted),
			prdomain.TypeDeploymentBranchPolicyCreated: projection.Checked(checkBranchPolicyCreated, applyBranchPolicyCreated),
			prdomain.TypeDeploymentBranchPolicyUpdated: projection.Checked(checkBranchPolicyUpdated, applyBranchPolicyUpdated),
			prdomain.TypeDeploymentBranchPolicyDeleted: projection.Checked(checkBranchPolicyDeleted, applyBranchPolicyDeleted),
			prdomain.TypeDeploymentsReviewed:           projection.Checked(checkDeploymentsReviewed, applyDeploymentsReviewed),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeEnvironmentConfigured:         moves,
			prdomain.TypeEnvironmentDeleted:            moves,
			prdomain.TypeDeploymentBranchPolicyCreated: moves,
			prdomain.TypeDeploymentBranchPolicyUpdated: moves,
			prdomain.TypeDeploymentBranchPolicyDeleted: moves,
			prdomain.TypeDeploymentsReviewed:           moves,
		},
	}
}

// Environment is one environment of a repository: REST's environment.
type Environment struct {
	ID     int64
	RepoID int64
	Name   string
	// WaitTimer is in minutes, 0 for none.
	WaitTimer         int
	PreventSelfReview bool
	Reviewers         []EnvironmentReviewer
	Policy            prdomain.BranchPolicy
	// RulesSeq is the event that last configured it, 0 for one that only a
	// deployment made: its protection rules' IDs are children of it.
	RulesSeq  int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NodeID is the environment's node ID (ids.Environment).
func (e Environment) NodeID() string { return ids.NodeInRepo(ids.Environment, e.RepoID, e.ID) }

// The places of an environment's protection rules among the children of the
// event that configured it, which are their IDs.
const (
	RuleWaitTimer = iota + 1
	RuleReviewers
	RuleBranchPolicy
)

// RuleID is the ID of one of the environment's protection rules.
func (e Environment) RuleID(rule int) int64 { return ids.Child(e.RulesSeq, rule) }

// EnvironmentReviewer is a user or a team who may approve the environment's
// jobs: one of the two IDs is set.
type EnvironmentReviewer struct{ UserID, TeamID int64 }

// NamePattern is a name pattern of an environment: REST's deployment branch
// policy.
type NamePattern struct {
	ID     int64
	RepoID int64
	Name   string
	Target prdomain.PolicyTarget
}

// NodeID is the pattern's node ID (ids.DeploymentBranchPolicy).
func (n NamePattern) NodeID() string {
	return ids.NodeInRepo(ids.DeploymentBranchPolicy, n.RepoID, n.ID)
}

const environmentColumns = `en.id, en.repo_id, en.name, en.wait_timer, en.prevent_self_review, en.policy, en.rules_seq, en.created_at, en.updated_at`

type environmentRow struct {
	e                Environment
	policy           string
	created, updated string
}

func scanEnvironmentRow(scan func(dest ...any) error) (environmentRow, error) {
	var x environmentRow
	err := scan(&x.e.ID, &x.e.RepoID, &x.e.Name, &x.e.WaitTimer, &x.e.PreventSelfReview, &x.policy, &x.e.RulesSeq, &x.created, &x.updated)
	return x, scanErr(err)
}

func (e *env) environment(ctx context.Context, x environmentRow) (Environment, error) {
	out := x.e
	out.Policy = prdomain.BranchPolicy(x.policy)
	var err error
	if out.CreatedAt, err = parseTime(x.created, "environment created_at", out.ID); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTime(x.updated, "environment updated_at", out.ID); err != nil {
		return out, err
	}
	out.Reviewers, err = queryAll(ctx, e.db, func(rows *sql.Rows) (EnvironmentReviewer, error) {
		var user, team sql.NullInt64
		err := rows.Scan(&user, &team)
		return EnvironmentReviewer{UserID: user.Int64, TeamID: team.Int64}, scanErr(err)
	}, `SELECT user_id, team_id FROM environment_reviewers WHERE environment_id = ? ORDER BY position`, out.ID)
	return out, err
}

// Environments lists a repository's environments by name (observed on a
// public repository, docs/public-ci.md#deployments-and-environments; that
// case doesn't count is believed).
//
// names, if any, are those to list, and last has the last name first.
func (r *Reader) Environments(ctx context.Context, v Viewer, repoID int64, names []string, last bool, page projection.PageArgs) (projection.Paged[Environment], error) {
	none := projection.Paged[Environment]{}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	conds, args := []string{`en.repo_id = ?`}, []any{repoID}
	if len(names) > 0 {
		conds = append(conds, `en.name_key IN (?`+strings.Repeat(`, ?`, len(names)-1)+`)`)
		for _, name := range names {
			args = append(args, key(name))
		}
	}
	rows, err := projection.Paginate(ctx, e.db, projection.Spec[environmentRow]{
		Select: environmentColumns, From: `FROM environments en`, Where: conds, Args: args,
		Key: `en.name_key`, ID: `en.id`, Descending: last, Page: page, Scan: scanEnvironmentRow,
	})
	if err != nil {
		return none, fmt.Errorf("list environments: %w", err)
	}
	out := projection.Paged[Environment]{Items: make([]Environment, len(rows.Items)), Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}
	for i, x := range rows.Items {
		if out.Items[i], err = e.environment(ctx, x); err != nil {
			return none, err
		}
	}
	return out, nil
}

// Environment is the repository's environment of the name, ignoring case, or
// ErrNotFound.
func (r *Reader) Environment(ctx context.Context, v Viewer, repoID int64, name string) (Environment, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Environment{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (environmentRow, error) { return scanEnvironmentRow(rows.Scan) },
		`SELECT `+environmentColumns+` FROM environments en WHERE en.repo_id = ? AND en.name_key = ?`, repoID, key(name))
	if err != nil {
		return Environment{}, err
	}
	if len(rows) == 0 {
		return Environment{}, fmt.Errorf("%w: environment %q", ErrNotFound, name)
	}
	return e.environment(ctx, rows[0])
}

// EnvironmentByID is the repository's environment with the ID, or ErrNotFound.
func (r *Reader) EnvironmentByID(ctx context.Context, v Viewer, repoID, id int64) (Environment, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Environment{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (environmentRow, error) { return scanEnvironmentRow(rows.Scan) },
		`SELECT `+environmentColumns+` FROM environments en WHERE en.repo_id = ? AND en.id = ?`, repoID, id)
	if err != nil {
		return Environment{}, err
	}
	if len(rows) == 0 {
		return Environment{}, fmt.Errorf("%w: environment %d", ErrNotFound, id)
	}
	return e.environment(ctx, rows[0])
}

// LatestCompletedDeployment is the newest of the environment's deployments,
// as they are named now, whose latest status is success, failure or error
// (documented, GraphQL's Environment.latestCompletedDeployment); false with
// none.
func (r *Reader) LatestCompletedDeployment(ctx context.Context, v Viewer, repoID int64, environment string) (Deployment, bool, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return Deployment{}, false, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (deploymentRow, error) { return scanDeploymentRow(rows.Scan) },
		`SELECT `+deploymentColumns+` FROM deployments d WHERE d.repo_id = ? AND lower(d.environment) = lower(?)
			AND (SELECT s.state FROM deployment_statuses s WHERE s.deployment_id = d.id ORDER BY s.id DESC LIMIT 1) IN ('success', 'failure', 'error')
			ORDER BY d.id DESC LIMIT 1`, repoID, environment)
	if err != nil || len(rows) == 0 {
		return Deployment{}, false, err
	}
	d, err := e.deployment(ctx, rows[0])
	return d, err == nil, err
}

// NamePatterns are an environment's name patterns, in the order they were
// added (believed). ErrNotFound for an environment the repository hasn't got.
func (r *Reader) NamePatterns(ctx context.Context, v Viewer, repoID int64, environment string) ([]NamePattern, error) {
	env, err := r.Environment(ctx, v, repoID, environment)
	if err != nil {
		return nil, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	return queryAll(ctx, e.db, func(rows *sql.Rows) (NamePattern, error) {
		n := NamePattern{RepoID: repoID}
		var target string
		err := rows.Scan(&n.ID, &n.Name, &target)
		n.Target = prdomain.PolicyTarget(target)
		return n, scanErr(err)
	}, `SELECT id, name, target FROM environment_patterns WHERE environment_id = ? ORDER BY id`, env.ID)
}

// EnvironmentReviewerAccount is a reviewer who is a user.
func (r *Reader) EnvironmentReviewerAccount(ctx context.Context, v Viewer, id int64) (orgproj.Account, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return orgproj.Account{}, err
	}
	return e.account(ctx, id)
}

// PendingDeployment is an environment that jobs of a workflow run wait for.
type PendingDeployment struct {
	Environment Environment
	// Since is when the first of them began to wait, which its wait timer counts from.
	Since time.Time
	// Jobs are the check runs of the jobs that wait for it.
	Jobs []int64
}

// PendingDeployments are the environments that jobs of a workflow run's latest attempt
// wait for, in the order of the plan. ErrNotFound for a run the repository hasn't got.
func (r *Reader) PendingDeployments(ctx context.Context, v Viewer, repoID, runID int64) ([]PendingDeployment, error) {
	if _, err := r.WorkflowRunSuite(ctx, v, repoID, runID); err != nil {
		return nil, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	type waiting struct {
		job         int64
		environment string
		since       string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (waiting, error) {
		var w waiting
		return w, scanErr(rows.Scan(&w.job, &w.environment, &w.since))
	}, `SELECT c.id, o.environment, c.waiting_since FROM check_runs c
		JOIN workflow_runs wr ON wr.suite_id = c.suite_id
		JOIN workflow_plan_jobs o ON o.suite_id = c.suite_id AND o.pos = c.job
		WHERE wr.run_id = ? AND c.status = 'waiting' AND c.attempt = wr.run_attempt ORDER BY o.pos`, runID)
	if err != nil {
		return nil, err
	}
	var out []PendingDeployment
	for _, w := range rows {
		env, err := r.Environment(ctx, v, repoID, w.environment)
		if err != nil {
			return nil, err
		}
		since, err := parseTime(w.since, "job waiting_since", w.job)
		if err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(out, func(p PendingDeployment) bool { return p.Environment.ID == env.ID }); i >= 0 {
			out[i].Jobs = append(out[i].Jobs, w.job)
			continue
		}
		out = append(out, PendingDeployment{Environment: env, Since: since, Jobs: []int64{w.job}})
	}
	return out, nil
}

// DeploymentReview is a review of the jobs of a workflow run that waited for
// environments: REST's environment approval.
type DeploymentReview struct {
	ID           int64
	State        string
	Comment      string
	User         orgproj.Account
	Environments []Environment
}

// DeploymentReviews are a workflow run's reviews, oldest first (believed). ErrNotFound
// for a run the repository hasn't got. An environment that was deleted since isn't among
// a review's.
func (r *Reader) DeploymentReviews(ctx context.Context, v Viewer, repoID, runID int64) ([]DeploymentReview, error) {
	if _, err := r.WorkflowRunSuite(ctx, v, repoID, runID); err != nil {
		return nil, err
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	type row struct {
		d    DeploymentReview
		user int64
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.d.ID, &x.d.State, &x.d.Comment, &x.user))
	}, `SELECT id, state, comment, user_id FROM deployment_reviews WHERE repo_id = ? AND run_id = ? ORDER BY id`, repoID, runID)
	if err != nil {
		return nil, err
	}
	out := make([]DeploymentReview, len(rows))
	for i, x := range rows {
		d := x.d
		if d.User, err = e.account(ctx, x.user); err != nil {
			return nil, err
		}
		envs, err := queryAll(ctx, e.db, func(rows *sql.Rows) (environmentRow, error) { return scanEnvironmentRow(rows.Scan) },
			`SELECT `+environmentColumns+` FROM deployment_review_environments x JOIN environments en ON en.id = x.environment_id WHERE x.review_id = ? ORDER BY x.position`, d.ID)
		if err != nil {
			return nil, err
		}
		for _, row := range envs {
			env, err := e.environment(ctx, row)
			if err != nil {
				return nil, err
			}
			d.Environments = append(d.Environments, env)
		}
		out[i] = d
	}
	return out, nil
}

// DeploymentsOfJobs are the deployments of the jobs, by their check runs, oldest first.
func (r *Reader) DeploymentsOfJobs(ctx context.Context, v Viewer, repoID int64, jobs []int64) ([]Deployment, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	var out []Deployment
	for _, job := range jobs {
		rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (deploymentRow, error) { return scanDeploymentRow(rows.Scan) },
			`SELECT `+deploymentColumns+` FROM deployments d WHERE d.repo_id = ? AND d.job_id = ?`, repoID, job)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			d, err := e.deployment(ctx, row)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	return out, nil
}
