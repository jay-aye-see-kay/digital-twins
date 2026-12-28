package prproj

import (
	"context"
	"database/sql"
	"fmt"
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
	}
}

// environmentIDOf is the ID of a repository's environment by name, ignoring
// case.
func environmentIDOf(ctx context.Context, tx *sql.Tx, repo, name string) (int64, error) {
	return one[int64](ctx, tx, `SELECT en.id FROM environments en JOIN repos r ON r.id = en.repo_id WHERE r.full_name_key = ? AND en.name_key = ?`, key(repo), key(name))
}

// deployedTo makes the environment a deployment names, if the repository has
// none of the name (prdomain's deployedTo).
func deployedTo(ctx context.Context, tx *sql.Tx, ev eventlog.Event, repoID int64, name string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO environments (id, repo_id, name, name_key, wait_timer, prevent_self_review, policy, rules_seq, created_at, updated_at)
		SELECT ?, ?, ?, ?, 0, 0, '', 0, ?, ? WHERE NOT EXISTS (SELECT 1 FROM environments WHERE repo_id = ? AND name_key = ?)`,
		ids.Child(ev.Seq, 1), repoID, name, key(name), ts(ev), ts(ev), repoID, key(name))
	if err != nil {
		return fmt.Errorf("%w: environment %q: %w", projection.ErrDatabase, name, err)
	}
	return nil
}

func applyEnvironmentConfigured(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.EnvironmentConfigured) error {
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

func applyEnvironmentDeleted(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.EnvironmentDeleted) error {
	id, err := environmentIDOf(ctx, tx, p.Repo, p.Name)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM environments WHERE id = ?`, id)
}

func applyBranchPolicyCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.DeploymentBranchPolicyCreated) error {
	id, err := environmentIDOf(ctx, tx, p.Repo, p.Environment)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO environment_patterns (id, environment_id, name, target) VALUES (?, ?, ?, ?)`, ev.Seq, id, p.Name, string(p.Target))
}

func applyBranchPolicyUpdated(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.DeploymentBranchPolicyUpdated) error {
	return execOne(ctx, tx, `UPDATE environment_patterns SET name = ? WHERE id = ?`, p.Name, p.Policy)
}

func applyBranchPolicyDeleted(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.DeploymentBranchPolicyDeleted) error {
	return execOne(ctx, tx, `DELETE FROM environment_patterns WHERE id = ?`, p.Policy)
}

// environmentFeature is card 371's: environments.
func environmentFeature() feature {
	moves := none(projection.Believed, "domain-deployments.md: an environment is a repository's setting, and moves no issue or pull request")
	return feature{
		Name:   "environments",
		Tables: environmentTables(),
		Handlers: map[eventlog.Type]handler{
			prdomain.TypeEnvironmentConfigured:         handle(applyEnvironmentConfigured),
			prdomain.TypeEnvironmentDeleted:            handle(applyEnvironmentDeleted),
			prdomain.TypeDeploymentBranchPolicyCreated: handle(applyBranchPolicyCreated),
			prdomain.TypeDeploymentBranchPolicyUpdated: handle(applyBranchPolicyUpdated),
			prdomain.TypeDeploymentBranchPolicyDeleted: handle(applyBranchPolicyDeleted),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeEnvironmentConfigured:         moves,
			prdomain.TypeEnvironmentDeleted:            moves,
			prdomain.TypeDeploymentBranchPolicyCreated: moves,
			prdomain.TypeDeploymentBranchPolicyUpdated: moves,
			prdomain.TypeDeploymentBranchPolicyDeleted: moves,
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
