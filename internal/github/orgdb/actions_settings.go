package orgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// For how long artifacts and logs are kept, and whose fork pull requests wait for approval
// (card 383, docs/actions-config.md#retention).

func actionsSettingsFeature() feature {
	return feature{
		tables: []string{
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
		writes: []change{
			{statedb.Checked(checkActionsSettingsChanged, applyActionsSettingsChanged), none("a setting of Actions', which no read of the repository or the organisation shows (believed)")},
		},
	}
}

// orgAdministration is the permission at which an App may change how an organisation uses
// Actions (documented: "Permissions required for GitHub Apps").
const orgAdministration = "organization_administration"

func checkActionsSettingsChanged(db statedb.DB, w write.Write, p orgdomain.ActionsSettingsChanged) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Org != "" {
		if _, err := orgSetting(db, w, p.Org, orgAdministration); err != nil {
			return err
		}
		return p.CheckDays(p.Org, 0, orgdomain.MaxPrivateRetention)
	}
	a, err := adminOf(db, w, p.Repo)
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

func applyActionsSettingsChanged(tx statedb.Tx, _ write.Write, p orgdomain.ActionsSettingsChanged) {
	_, days := opt(p.RetentionDays)
	_, approval := opt(p.ForkApproval)
	if p.Org != "" {
		tx.Exec(`INSERT INTO org_actions_settings (org_id, retention_days, fork_approval) VALUES (`+orgIDOf+`, ?2, ?3)
			ON CONFLICT (org_id) DO UPDATE SET retention_days = COALESCE(?2, retention_days), fork_approval = COALESCE(?3, fork_approval)`, key(p.Org), days, approval)
		return
	}
	tx.Exec(`INSERT INTO repo_actions_settings (repo_id, retention_days, fork_approval) VALUES ((SELECT id FROM repos WHERE full_name_key = ?1), ?2, ?3)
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
func ActionsSettingsOf(ctx context.Context, q statedb.Querier, repo int64) (ActionsSettings, error) {
	return lookup(ctx, q, fmt.Sprintf("repository %d", repo), func(scan scanFunc) (ActionsSettings, error) {
		var (
			out                       ActionsSettings
			public                    bool
			own, held                 int
			ownApproval, heldApproval string
		)
		err := scan(&public, &own, &held, &ownApproval, &heldApproval)
		out.RetentionDays, out.MaxRetentionDays = orgdomain.RetentionOf(own, held, public)
		out.ForkApproval = orgdomain.ForkApprovalOf(ownApproval, heldApproval)
		return out, err
	}, `SELECT r.visibility = 'public', COALESCE(rs.retention_days, 0), COALESCE(os.retention_days, 0), COALESCE(rs.fork_approval, ''), COALESCE(os.fork_approval, '')
		FROM repos r LEFT JOIN repo_actions_settings rs ON rs.repo_id = r.id LEFT JOIN org_actions_settings os ON os.org_id = r.owner_id
		WHERE r.id = ?`, repo)
}

// ActionsSettings are those of the repository with the ID. Who may ask is the caller's to
// say.
func (r *Reader) ActionsSettings(ctx context.Context, repo int64) (ActionsSettings, error) {
	return ActionsSettingsOf(ctx, r.db, repo)
}

// OrgActionsSettings are an organisation's own, by its ID: 90 days and first-time
// contributors until somebody chooses.
func (r *Reader) OrgActionsSettings(ctx context.Context, org int64) (ActionsSettings, error) {
	return lookup(ctx, r.db, fmt.Sprintf("organisation %d", org), func(scan scanFunc) (ActionsSettings, error) {
		var approval string
		out := ActionsSettings{MaxRetentionDays: orgdomain.MaxPrivateRetention}
		err := scan(&out.RetentionDays, &approval)
		out.ForkApproval = orgdomain.ForkApprovalOf("", approval)
		return out, err
	}, `SELECT COALESCE(s.retention_days, ?), COALESCE(s.fork_approval, '') FROM orgs o LEFT JOIN org_actions_settings s ON s.org_id = o.actor_id WHERE o.actor_id = ?`,
		orgdomain.DefaultRetentionDays, org)
}
