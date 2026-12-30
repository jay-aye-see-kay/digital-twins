package orgproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// workflowPermissionsFeature is what the token of a workflow's jobs may do where the
// workflow doesn't say (card 325, docs/actions.md#job-tokens).
func workflowPermissionsFeature() feature {
	return feature{
		Name: "workflow permissions",
		Tables: []string{
			// As somebody chose them, of an organisation or of a repository: no row for
			// one where nobody has.
			`CREATE TABLE org_workflow_permissions (
			org_id INTEGER PRIMARY KEY REFERENCES orgs (actor_id) ON DELETE NO ACTION,
			writes INTEGER NOT NULL CHECK (writes IN (0, 1)),
			approves INTEGER NOT NULL CHECK (approves IN (0, 1))
		) STRICT`,
			`CREATE TABLE repo_workflow_permissions (
			repo_id INTEGER PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
			writes INTEGER NOT NULL CHECK (writes IN (0, 1)),
			approves INTEGER NOT NULL CHECK (approves IN (0, 1))
		) STRICT`,
		},
		Writes: map[eventlog.Type]projection.Write{orgdomain.TypeWorkflowPermissionsSet: projection.Checked(checkWorkflowPermissionsSet, applyWorkflowPermissionsSet)},
		Bumps: map[eventlog.Type]rule{
			orgdomain.TypeWorkflowPermissionsSet: none("a setting of Actions', which no read of the repository or the organisation shows (believed)"),
		},
	}
}

func checkWorkflowPermissionsSet(db projection.DB, ev eventlog.Event, p orgdomain.WorkflowPermissionsSet) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Org != "" {
		_, err := ownedOrg(db, ev, p.Org)
		return err
	}
	a, err := adminOf(db, ev, p.Repo)
	if err != nil || !a.OwnerIsOrg {
		return err
	}
	_, held, err := orgWorkflowPermissions(db.Context(), db, `o.id = ?`, a.OwnerID)
	if want := p.Change(orgdomain.WorkflowPermissions{}); err == nil && (want.Write && !held.Write || want.Approve && !held.Approve) {
		err = fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, orgdomain.ErrWorkflowPermissionsHeld, a.Owner)
	}
	return err
}

func applyWorkflowPermissionsSet(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.WorkflowPermissionsSet) error {
	if p.Org != "" {
		id, now, err := orgWorkflowPermissions(ctx, tx, `o.login_key = ?`, key(p.Org))
		if err != nil {
			return err
		}
		now = p.Change(now)
		return execOne(ctx, tx, `INSERT INTO org_workflow_permissions (org_id, writes, approves) VALUES (?1, ?2, ?3)
			ON CONFLICT (org_id) DO UPDATE SET writes = ?2, approves = ?3`, id, b2i(now.Write), b2i(now.Approve))
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM repos WHERE full_name_key = ?`, key(p.Repo)).Scan(&id); err != nil {
		return notFoundErr(err)
	}
	now, err := WorkflowPermissionsOf(ctx, tx, id)
	if err != nil {
		return err
	}
	now = p.Change(now)
	return execOne(ctx, tx, `INSERT INTO repo_workflow_permissions (repo_id, writes, approves) VALUES (?1, ?2, ?3)
		ON CONFLICT (repo_id) DO UPDATE SET writes = ?2, approves = ?3`, id, b2i(now.Write), b2i(now.Approve))
}

func orgWorkflowPermissions(ctx context.Context, q projection.Querier, cond string, arg any) (int64, orgdomain.WorkflowPermissions, error) {
	type row struct {
		id  int64
		now orgdomain.WorkflowPermissions
	}
	rows, err := queryAll(ctx, q, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.id, &x.now.Write, &x.now.Approve))
	}, `SELECT o.id, COALESCE(wp.writes, 0), COALESCE(wp.approves, 0) FROM actors o LEFT JOIN org_workflow_permissions wp ON wp.org_id = o.id
		WHERE o.kind = 'Organization' AND `+cond, arg)
	if err != nil {
		return 0, orgdomain.WorkflowPermissions{}, err
	}
	if len(rows) == 0 {
		return 0, orgdomain.WorkflowPermissions{}, fmt.Errorf("%w: organisation", ErrNotFound)
	}
	return rows[0].id, rows[0].now, nil
}

// WorkflowPermissionsOf are those the repository with the ID has now, from its own
// settings and its organisation's (orgdomain.WorkflowPermissions.Of).
func WorkflowPermissionsOf(ctx context.Context, q projection.Querier, repo int64) (orgdomain.WorkflowPermissions, error) {
	type row struct {
		org             bool
		held, own       orgdomain.WorkflowPermissions
		writes, approve sql.NullBool
	}
	rows, err := queryAll(ctx, q, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.org, &x.held.Write, &x.held.Approve, &x.writes, &x.approve))
	}, `SELECT o.kind = 'Organization', COALESCE(wp.writes, 0), COALESCE(wp.approves, 0), rp.writes, rp.approves
		FROM repos r JOIN actors o ON o.id = r.owner_id LEFT JOIN org_workflow_permissions wp ON wp.org_id = o.id
		LEFT JOIN repo_workflow_permissions rp ON rp.repo_id = r.id WHERE r.id = ?`, repo)
	if err != nil {
		return orgdomain.WorkflowPermissions{}, err
	}
	if len(rows) == 0 {
		return orgdomain.WorkflowPermissions{}, fmt.Errorf("%w: repository %d", ErrNotFound, repo)
	}
	x := rows[0]
	if !x.writes.Valid {
		return x.held, nil
	}
	x.own = orgdomain.WorkflowPermissions{Write: x.writes.Bool, Approve: x.approve.Bool}
	if !x.org {
		return x.own, nil
	}
	return x.held.Of(&x.own), nil
}

// WorkflowPermissions are those the repository with the ID has now. Who may ask is the
// caller's to say.
func (r *Reader) WorkflowPermissions(ctx context.Context, repo int64) (orgdomain.WorkflowPermissions, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return orgdomain.WorkflowPermissions{}, fmt.Errorf("read workflow permissions: %w", err)
	}
	return WorkflowPermissionsOf(ctx, db, repo)
}

// OrgWorkflowPermissions are an organisation's, by its login, as WorkflowPermissions.
func (r *Reader) OrgWorkflowPermissions(ctx context.Context, org string) (orgdomain.WorkflowPermissions, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return orgdomain.WorkflowPermissions{}, fmt.Errorf("read workflow permissions: %w", err)
	}
	_, now, err := orgWorkflowPermissions(ctx, db, `o.login_key = ?`, key(org))
	return now, err
}
