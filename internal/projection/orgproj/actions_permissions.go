package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Whether GitHub Actions is on (card 382, docs/actions-config.md#whether-actions-is-on).

func actionsPermissionsFeature() feature {
	const noBump = "whether Actions is on is a setting of Actions', which no read of the repository or the organisation shows (believed)"
	return feature{
		Name: "actions permissions",
		Tables: []string{
			// A repository where somebody turned Actions off: no row where it is on.
			`CREATE TABLE repo_actions_off (
			repo_id INTEGER PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE
		) STRICT`,
			// An organisation's policy, once somebody chose one: no row is "all".
			`CREATE TABLE org_actions_policy (
			org_id INTEGER PRIMARY KEY REFERENCES orgs (actor_id) ON DELETE NO ACTION,
			enabled_repositories TEXT NOT NULL CHECK (enabled_repositories IN ('all', 'none', 'selected'))
		) STRICT`,
			// The repositories that it selected, kept while its policy is another.
			`CREATE TABLE org_actions_repos (
			org_id INTEGER NOT NULL REFERENCES orgs (actor_id) ON DELETE NO ACTION,
			repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
			PRIMARY KEY (org_id, repo_id)
		) STRICT, WITHOUT ROWID`,
		},
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeActionsPermissionsSet: projection.Checked(checkActionsPermissionsSet, applyActionsPermissionsSet),
			orgdomain.TypeActionsRepositoryEnabled: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsRepositoryEnabled) error {
				return checkActionsRepo(db, ev, p.Org, p.Repo, true)
			}, func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.ActionsRepositoryEnabled) error {
				return execOne(ctx, tx, `INSERT INTO org_actions_repos (org_id, repo_id) SELECT `+orgIDOf+`, id FROM repos WHERE full_name_key = ?`, key(p.Org), key(p.Repo))
			}),
			orgdomain.TypeActionsRepositoryDisabled: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsRepositoryDisabled) error {
				return checkActionsRepo(db, ev, p.Org, p.Repo, false)
			}, func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.ActionsRepositoryDisabled) error {
				return execOne(ctx, tx, `DELETE FROM org_actions_repos WHERE org_id = `+orgIDOf+` AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, key(p.Org), key(p.Repo))
			}),
		},
		Bumps: map[eventlog.Type]rule{
			orgdomain.TypeActionsPermissionsSet:     none(noBump),
			orgdomain.TypeActionsRepositoryEnabled:  none(noBump),
			orgdomain.TypeActionsRepositoryDisabled: none(noBump),
		},
	}
}

func checkActionsPermissionsSet(db projection.DB, ev eventlog.Event, p orgdomain.ActionsPermissionsSet) error {
	switch {
	case (p.Repo == "") == (p.Org == ""):
		return fmt.Errorf("%w: Actions' permissions are a repository's or an organisation's, not both or neither", eventlog.ErrInvalid)
	case p.Org != "":
		o, err := orgSetting(db, ev, p.Org, orgAdministration)
		if err != nil {
			return err
		}
		policy, err := policyOf(db.Context(), db, o.ID)
		if err != nil {
			return err
		}
		if err := p.CheckOfOrg(o.Login, policy); err != nil {
			return err
		}
		_, err = orgRepos(db, o, p.SelectedRepositories)
		return err
	case p.Enabled == nil || p.EnabledRepositories != "" || p.SelectedRepositories != nil:
		return fmt.Errorf("%w: a repository's Actions is enabled, or not", eventlog.ErrInvalid)
	}
	a, err := adminOf(db, ev, p.Repo)
	if err != nil || !*p.Enabled {
		return err
	}
	now, err := actionsPermissionsOf(db.Context(), db, a.ID)
	if err == nil && now.Held {
		err = fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, orgdomain.ErrActionsHeld, a.FullName)
	}
	return err
}

// checkActionsRepo refuses to select one more repository, or one fewer, for an organisation's
// policy.
func checkActionsRepo(db projection.DB, ev eventlog.Event, org, repo string, add bool) error {
	o, err := orgSetting(db, ev, org, orgAdministration)
	if err != nil {
		return err
	}
	policy, err := policyOf(db.Context(), db, o.ID)
	if err != nil {
		return err
	}
	if policy != orgdomain.ActionsReposSelected {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, orgdomain.ErrActionsReposNotSelected, o.Login)
	}
	named, err := orgRepos(db, o, []string{repo})
	if err != nil {
		return err
	}
	switch selected := db.Has(`SELECT 1 FROM org_actions_repos WHERE org_id = ? AND repo_id = ?`, o.ID, named[0].id); {
	case add && selected:
		return fmt.Errorf("%w: Actions is enabled for %s", eventlog.ErrExists, repo)
	case !add && !selected:
		return fmt.Errorf("%w: Actions is not enabled for %s", eventlog.ErrReference, repo)
	}
	return nil
}

func applyActionsPermissionsSet(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.ActionsPermissionsSet) error {
	if p.Repo != "" {
		q := `INSERT INTO repo_actions_off (repo_id) SELECT id FROM repos WHERE full_name_key = ? ON CONFLICT DO NOTHING`
		if *p.Enabled {
			q = `DELETE FROM repo_actions_off WHERE repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
		}
		return exec(ctx, tx, q, key(p.Repo))
	}
	if p.EnabledRepositories != "" {
		if err := execOne(ctx, tx, `INSERT INTO org_actions_policy (org_id, enabled_repositories) VALUES (`+orgIDOf+`, ?2)
			ON CONFLICT (org_id) DO UPDATE SET enabled_repositories = ?2`, key(p.Org), p.EnabledRepositories); err != nil {
			return err
		}
	}
	if p.SelectedRepositories == nil {
		return nil
	}
	if err := exec(ctx, tx, `DELETE FROM org_actions_repos WHERE org_id = `+orgIDOf, key(p.Org)); err != nil {
		return err
	}
	for _, name := range p.SelectedRepositories {
		if err := exec(ctx, tx, `INSERT INTO org_actions_repos (org_id, repo_id) SELECT `+orgIDOf+`, id FROM repos WHERE full_name_key = ? ON CONFLICT DO NOTHING`, key(p.Org), key(name)); err != nil {
			return err
		}
	}
	return nil
}

// ActionsPermissions is whether Actions is on in a repository: Enabled, which is its own
// setting and its organisation's leave together, and Held, that its organisation's policy
// has it off whatever its own says.
type ActionsPermissions struct{ Enabled, Held bool }

// ActionsPermissions are those of the repository with the ID. Who may ask is the caller's
// to say.
func (r *Reader) ActionsPermissions(ctx context.Context, repo int64) (ActionsPermissions, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return ActionsPermissions{}, fmt.Errorf("read actions permissions: %w", err)
	}
	return actionsPermissionsOf(ctx, db, repo)
}

func actionsPermissionsOf(ctx context.Context, db projection.ReadDB, repo int64) (ActionsPermissions, error) {
	var off, held bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM repo_actions_off x WHERE x.repo_id = r.id),
		COALESCE(p.enabled_repositories, 'all') = 'none'
			OR COALESCE(p.enabled_repositories, 'all') = 'selected' AND NOT EXISTS (SELECT 1 FROM org_actions_repos s WHERE s.org_id = p.org_id AND s.repo_id = r.id)
		FROM repos r LEFT JOIN org_actions_policy p ON p.org_id = r.owner_id WHERE r.id = ?`, repo).Scan(&off, &held)
	if err != nil {
		return ActionsPermissions{}, fmt.Errorf("read actions permissions: %w", notFoundErr(err))
	}
	return ActionsPermissions{Enabled: !off && !held, Held: held}, nil
}

// OrgActionsPolicy is which repositories of the organisation with the ID may have Actions
// on: "all", "none" or "selected".
func (r *Reader) OrgActionsPolicy(ctx context.Context, org int64) (string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", fmt.Errorf("read actions policy: %w", err)
	}
	return policyOf(ctx, db, org)
}

func policyOf(ctx context.Context, db projection.ReadDB, org int64) (string, error) {
	policy := orgdomain.ActionsReposAll
	switch err := db.QueryRowContext(ctx, `SELECT enabled_repositories FROM org_actions_policy WHERE org_id = ?`, org).Scan(&policy); {
	case err == nil, errors.Is(err, sql.ErrNoRows):
		return policy, nil
	default:
		return "", fmt.Errorf("read actions policy: %w", queryErr(err))
	}
}

// OrgActionsRepos are the IDs of the repositories that an organisation selected for
// Actions, in the order of their IDs (believed).
func (r *Reader) OrgActionsRepos(ctx context.Context, org int64) ([]int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read actions repositories: %w", err)
	}
	ids, err := queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT repo_id FROM org_actions_repos WHERE org_id = ? ORDER BY repo_id`, org)
	if err != nil {
		return nil, fmt.Errorf("read actions repositories: %w", err)
	}
	return ids, nil
}
