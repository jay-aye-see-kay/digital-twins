package orgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// workflowPermissionsFeature is what the token of a workflow's jobs may do where the
// workflow doesn't say (card 325, docs/actions.md#job-tokens).
func workflowPermissionsFeature() feature {
	return feature{
		tables: []string{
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
		writes: []change{
			{statedb.Checked(checkWorkflowPermissionsSet, applyWorkflowPermissionsSet), none("a setting of Actions', which no read of the repository or the organisation shows (believed)")},
		},
	}
}

func checkWorkflowPermissionsSet(db statedb.DB, w write.Write, p orgdomain.WorkflowPermissionsSet) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Org != "" {
		_, err := ownedOrg(db, w, p.Org)
		return err
	}
	a, err := adminOf(db, w, p.Repo)
	if err != nil || !a.OwnerIsOrg {
		return err
	}
	_, held, err := orgWorkflowPermissions(db, `o.id = ?`, a.OwnerID)
	if want := p.Change(orgdomain.WorkflowPermissions{}); err == nil && (want.Write && !held.Write || want.Approve && !held.Approve) {
		err = fmt.Errorf("%w: %w: %s", write.ErrNotAllowed, orgdomain.ErrWorkflowPermissionsHeld, a.Owner)
	}
	return err
}

func applyWorkflowPermissionsSet(tx statedb.Tx, _ write.Write, p orgdomain.WorkflowPermissionsSet) {
	if p.Org != "" {
		id, now, err := orgWorkflowPermissions(tx.DB, `o.login_key = ?`, key(p.Org))
		if err != nil {
			panic(err)
		}
		now = p.Change(now)
		tx.Exec(`INSERT INTO org_workflow_permissions (org_id, writes, approves) VALUES (?1, ?2, ?3)
			ON CONFLICT (org_id) DO UPDATE SET writes = ?2, approves = ?3`, id, b2i(now.Write), b2i(now.Approve))
		return
	}
	id := statedb.One[int64](tx.DB, `SELECT id FROM repos WHERE full_name_key = ?`, key(p.Repo))
	now := p.Change(WorkflowPermissionsOf(tx.DB, id))
	tx.Exec(`INSERT INTO repo_workflow_permissions (repo_id, writes, approves) VALUES (?1, ?2, ?3)
		ON CONFLICT (repo_id) DO UPDATE SET writes = ?2, approves = ?3`, id, b2i(now.Write), b2i(now.Approve))
}

func orgWorkflowPermissions(q statedb.DB, cond string, arg any) (int64, orgdomain.WorkflowPermissions, error) {
	var id int64
	var now orgdomain.WorkflowPermissions
	if !q.Get(`SELECT o.id, COALESCE(wp.writes, 0), COALESCE(wp.approves, 0) FROM actors o LEFT JOIN org_workflow_permissions wp ON wp.org_id = o.id
		WHERE o.kind = 'Organization' AND `+cond, []any{arg}, &id, &now.Write, &now.Approve) {
		return 0, orgdomain.WorkflowPermissions{}, fmt.Errorf("%w: organisation", ErrNotFound)
	}
	return id, now, nil
}

// WorkflowPermissionsOf are those the repository with the ID has now, from its own
// settings and its organisation's (orgdomain.WorkflowPermissions.Of).
func WorkflowPermissionsOf(q statedb.DB, repo int64) orgdomain.WorkflowPermissions {
	var (
		org             bool
		held            orgdomain.WorkflowPermissions
		writes, approve *bool
	)
	q.Row(`SELECT o.kind = 'Organization', COALESCE(wp.writes, 0), COALESCE(wp.approves, 0), rp.writes, rp.approves
		FROM repos r JOIN actors o ON o.id = r.owner_id LEFT JOIN org_workflow_permissions wp ON wp.org_id = o.id
		LEFT JOIN repo_workflow_permissions rp ON rp.repo_id = r.id WHERE r.id = ?`, []any{repo}, &org, &held.Write, &held.Approve, &writes, &approve)
	if writes == nil {
		return held
	}
	own := orgdomain.WorkflowPermissions{Write: *writes, Approve: *approve}
	if !org {
		return own
	}
	return held.Of(&own)
}

// WorkflowPermissions are those the repository with the ID has now. Who may ask is the
// caller's to say.
func (r *Reader) WorkflowPermissions(ctx context.Context, repo int64) orgdomain.WorkflowPermissions {
	return WorkflowPermissionsOf(r.db(ctx), repo)
}

// OrgWorkflowPermissions are an organisation's, by its login, as WorkflowPermissions.
func (r *Reader) OrgWorkflowPermissions(ctx context.Context, org string) (orgdomain.WorkflowPermissions, error) {
	_, now, err := orgWorkflowPermissions(r.db(ctx), `o.login_key = ?`, key(org))
	return now, err
}
