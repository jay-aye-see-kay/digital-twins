package orgproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// For how long artifacts and logs are kept, and whose fork pull requests wait for approval
// (card 383, docs/actions-config.md#retention).

func actionsSettingsFeature() feature {
	return feature{
		Name: "actions settings",
		Tables: []string{
			// As somebody chose them: no row where nobody has, and NULL for the one of the
			// two that nobody chose.
			`CREATE TABLE repo_actions_settings (
			repo_id INTEGER PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
			retention_days INTEGER,
			fork_approval TEXT
		) STRICT`,
			`CREATE TABLE org_actions_settings (
			org_id INTEGER PRIMARY KEY REFERENCES orgs (actor_id) ON DELETE NO ACTION,
			retention_days INTEGER,
			fork_approval TEXT
		) STRICT`,
		},
		Writes: map[eventlog.Type]projection.Write{orgdomain.TypeActionsSettingsChanged: projection.Checked(checkActionsSettingsChanged, applyActionsSettingsChanged)},
		Bumps: map[eventlog.Type]rule{
			orgdomain.TypeActionsSettingsChanged: none("a setting of Actions', which no read of the repository or the organisation shows (believed)"),
		},
	}
}

// orgAdministration is the permission at which an App may change how an organisation uses
// Actions (documented: "Permissions required for GitHub Apps").
const orgAdministration = "organization_administration"

func checkActionsSettingsChanged(db projection.DB, ev eventlog.Event, p orgdomain.ActionsSettingsChanged) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Org != "" {
		if _, err := orgSetting(db, ev, p.Org, orgAdministration); err != nil {
			return err
		}
		return p.CheckDays(p.Org, 0, orgdomain.MaxPrivateRetention)
	}
	a, err := adminOf(db, ev, p.Repo)
	if err != nil {
		return err
	}
	most := orgdomain.MaxPublicRetention
	if a.Private {
		most = orgdomain.MaxPrivateRetention
	}
	var held int
	db.Get(`SELECT COALESCE(retention_days, 0) FROM org_actions_settings WHERE org_id = ?`, []any{a.OwnerID}, &held)
	return p.CheckDays(a.FullName, held, most)
}

func applyActionsSettingsChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.ActionsSettingsChanged) error {
	_, days := opt(p.RetentionDays)
	_, approval := opt(p.ForkApproval)
	if p.Org != "" {
		return execOne(ctx, tx, `INSERT INTO org_actions_settings (org_id, retention_days, fork_approval) VALUES (`+orgIDOf+`, ?2, ?3)
			ON CONFLICT (org_id) DO UPDATE SET retention_days = COALESCE(?2, retention_days), fork_approval = COALESCE(?3, fork_approval)`, key(p.Org), days, approval)
	}
	return execOne(ctx, tx, `INSERT INTO repo_actions_settings (repo_id, retention_days, fork_approval) VALUES ((SELECT id FROM repos WHERE full_name_key = ?1), ?2, ?3)
		ON CONFLICT (repo_id) DO UPDATE SET retention_days = COALESCE(?2, retention_days), fork_approval = COALESCE(?3, fork_approval)`, key(p.Repo), days, approval)
}

// ActionsSettings are a repository's, from its own choices and its organisation's.
type ActionsSettings struct {
	// RetentionDays is for how long artifacts and logs are kept, and MaxRetentionDays the
	// most that it may choose.
	RetentionDays, MaxRetentionDays int
	// ForkApproval is whose pull requests from forks wait for approval.
	ForkApproval string
}

// ActionsSettingsOf are those of the repository with the ID, by orgdomain's rules
// (RetentionOf, ForkApprovalOf).
func ActionsSettingsOf(ctx context.Context, q projection.Querier, repo int64) (ActionsSettings, error) {
	type row struct {
		own, held                 sql.NullInt64
		ownApproval, heldApproval sql.NullString
		public                    bool
	}
	rows, err := queryAll(ctx, q, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.public, &x.own, &x.held, &x.ownApproval, &x.heldApproval))
	}, `SELECT r.visibility = 'public', rs.retention_days, os.retention_days, rs.fork_approval, os.fork_approval
		FROM repos r LEFT JOIN repo_actions_settings rs ON rs.repo_id = r.id LEFT JOIN org_actions_settings os ON os.org_id = r.owner_id
		WHERE r.id = ?`, repo)
	if err != nil {
		return ActionsSettings{}, fmt.Errorf("actions settings of repository %d: %w", repo, err)
	}
	if len(rows) == 0 {
		return ActionsSettings{}, fmt.Errorf("%w: repository %d", ErrNotFound, repo)
	}
	x := rows[0]
	var out ActionsSettings
	out.RetentionDays, out.MaxRetentionDays = orgdomain.RetentionOf(int(x.own.Int64), int(x.held.Int64), x.public)
	out.ForkApproval = orgdomain.ForkApprovalOf(x.ownApproval.String, x.heldApproval.String)
	return out, nil
}

// ActionsSettings are those of the repository with the ID. Who may ask is the caller's to
// say.
func (r *Reader) ActionsSettings(ctx context.Context, repo int64) (ActionsSettings, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return ActionsSettings{}, fmt.Errorf("read actions settings: %w", err)
	}
	return ActionsSettingsOf(ctx, db, repo)
}

// OrgActionsSettings are an organisation's own, by its ID: 90 days and first-time
// contributors until somebody chooses.
func (r *Reader) OrgActionsSettings(ctx context.Context, org int64) (ActionsSettings, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return ActionsSettings{}, fmt.Errorf("read actions settings: %w", err)
	}
	var days sql.NullInt64
	var approval sql.NullString
	err = db.QueryRowContext(ctx, `SELECT s.retention_days, s.fork_approval FROM orgs o LEFT JOIN org_actions_settings s ON s.org_id = o.actor_id WHERE o.actor_id = ?`, org).Scan(&days, &approval)
	if err != nil {
		return ActionsSettings{}, fmt.Errorf("actions settings of organisation %d: %w", org, notFoundErr(err))
	}
	out := ActionsSettings{RetentionDays: orgdomain.DefaultRetentionDays, MaxRetentionDays: orgdomain.MaxPrivateRetention, ForkApproval: orgdomain.ForkApprovalOf("", approval.String)}
	if days.Valid {
		out.RetentionDays = int(days.Int64)
	}
	return out, nil
}
