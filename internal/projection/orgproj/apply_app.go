package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// appFeature is GitHub Apps and their installations, and what their
// credentials reach (card 081).
func appFeature() feature {
	return feature{
		Name:   "Apps",
		Tables: slices.Concat(appTables(), appAuthTables()),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeAppRegistered:              projection.Checked(checkAppRegistered, applyAppRegistered),
			orgdomain.TypeAppInstalled:               projection.Checked(checkAppInstalled, applyAppInstalled),
			orgdomain.TypeAppInstallationChanged:     projection.Checked(checkAppInstallationChanged, applyAppInstallationChanged),
			orgdomain.TypeAppInstallationSuspended:   projection.Checked(checkAppInstallationSuspended, applyAppInstallationSuspended),
			orgdomain.TypeAppInstallationUnsuspended: projection.Checked(checkAppInstallationUnsuspended, applyAppInstallationUnsuspended),
			orgdomain.TypeAppUninstalled:             projection.Checked(checkAppUninstalled, applyAppUninstalled),
			orgdomain.TypeAppPermissionsChanged:      projection.Checked(checkAppPermissionsChanged, applyAppPermissionsChanged),
		},
		Bumps: appBumpRules(),
	}
}

func appBumpRules() map[eventlog.Type]rule {
	suspension := rule{
		Bumps: "the installation", Status: projection.Believed, Source: "webhooks.md W165",
		rows: installationBump,
	}
	return map[eventlog.Type]rule{
		orgdomain.TypeAppInstallationSuspended:   suspension,
		orgdomain.TypeAppInstallationUnsuspended: suspension,
		orgdomain.TypeAppRegistered:              none("creation sets it"),
		orgdomain.TypeAppInstalled:               none("creation sets it"),
		orgdomain.TypeAppInstallationChanged: {
			Bumps: "the installation", Status: projection.Believed, Source: "domain.md Apps: the installation's own updated_at",
			rows: installationBump,
		},
		orgdomain.TypeAppUninstalled: none("the installation is gone"),
		// Captured: the lab App's updated_at is when its permissions last
		// changed (org-apps 002), after its created_at.
		orgdomain.TypeAppPermissionsChanged: {
			Bumps: "the App", Status: projection.Captured, Source: "org-apps",
			rows: func(_ context.Context, _ projection.Tx, p eventlog.Payload) ([]bump, error) {
				c, ok := p.(orgdomain.AppPermissionsChanged)
				if !ok {
					return nil, fmt.Errorf("%w: %T", ErrPayload, p)
				}
				return []bump{{tblApps, slugKey, key(c.App)}}, nil
			},
		},
	}
}

// installationBump is the row of an event that changes an installation: its own.
func installationBump(ctx context.Context, tx projection.Tx, p eventlog.Payload) ([]bump, error) {
	var app, org string
	switch p := p.(type) {
	case orgdomain.AppInstallationChanged:
		app, org = p.App, p.Org
	case orgdomain.AppInstallationSuspended:
		app, org = p.App, p.Org
	case orgdomain.AppInstallationUnsuspended:
		app, org = p.App, p.Org
	default:
		return nil, fmt.Errorf("%w: %T", ErrPayload, p)
	}
	id, err := findInstallation(ctx, tx, app, org)
	if err != nil {
		return nil, err
	}
	return []bump{{tblInstallations, idColumn, id}}, nil
}

// applyAppRegistered creates the App and its bot, which share the event's ID
// and are different kinds, so their node IDs differ. The bot's login is
// "<slug>[bot]".
func applyAppRegistered(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.AppRegistered) error {
	login := p.Slug + orgdomain.BotSuffix
	if err := exec(ctx, tx, insertActor, ev.Seq, "Bot", login, key(login), nil, nil, nil, nil, ts(ev), ts(ev)); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO apps (id, slug, slug_key, name, description, owner_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, `+ownerID+`, ?, ?)`,
		ev.Seq, p.Slug, key(p.Slug), p.Name, null(p.Description), key(p.Owner), ts(ev), ts(ev)); err != nil {
		return err
	}
	clientID := p.ClientID
	if clientID == "" {
		clientID = ids.AppClientID(ev.Seq)
	}
	if err := execOne(ctx, tx, `INSERT INTO app_details (app_id, client_id, url, public_key, permissions_told, public) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.Seq, clientID, null(p.URL), null(p.PublicKey), p.Permissions != nil, p.Public); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(p.Permissions)) {
		if err := exec(ctx, tx, `INSERT INTO app_permissions (app_id, name, level) VALUES (?, ?, ?)`, ev.Seq, name, p.Permissions[name]); err != nil {
			return err
		}
	}
	return insertAppWebhook(ctx, tx, ev, p)
}

// applyAppPermissionsChanged replaces what the App asks for, and drops the
// webhook subscriptions that needed what it no longer does; its
// updated_at is its bump rule's.
func applyAppPermissionsChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.AppPermissionsChanged) error {
	const app = `(SELECT id FROM apps WHERE slug_key = ?)`
	if err := exec(ctx, tx, `DELETE FROM app_permissions WHERE app_id = `+app, key(p.App)); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE app_details SET permissions_told = 1 WHERE app_id = `+app, key(p.App)); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(p.Permissions)) {
		if err := exec(ctx, tx, `INSERT INTO app_permissions (app_id, name, level) VALUES (`+app+`, ?, ?)`, key(p.App), name, p.Permissions[name]); err != nil {
			return err
		}
	}
	return dropSubscriptions(ctx, tx, p)
}

const installationID = `(SELECT id FROM installations
	WHERE app_id = (SELECT id FROM apps WHERE slug_key = ?) AND org_id = ` + orgID + `)`

func applyAppInstalled(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.AppInstalled) error {
	if err := exec(ctx, tx, `INSERT INTO installations (id, app_id, org_id, selection, created_at, updated_at)
		VALUES (?, (SELECT id FROM apps WHERE slug_key = ?), `+orgID+`, ?, ?, ?)`,
		ev.Seq, key(p.App), key(p.Org), string(p.Selection), ts(ev), ts(ev)); err != nil {
		return err
	}
	return setInstallationDetails(ctx, tx, ev.Seq, p.Org, p.Repos, p.Permissions)
}

// findInstallation returns the installation's ID, which the log's validation
// guarantees exists.
func findInstallation(ctx context.Context, tx projection.Tx, app, org string) (int64, error) {
	var id sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT `+installationID, key(app), key(org)).Scan(&id); err != nil {
		return 0, notFoundErr(err)
	}
	if !id.Valid {
		return 0, notFoundErr(sql.ErrNoRows)
	}
	return id.Int64, nil
}

// applyAppInstallationChanged records the new selection and permissions; the
// installation's updated_at is its bump rule's.
func applyAppInstallationChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.AppInstallationChanged) error {
	id, err := findInstallation(ctx, tx, p.App, p.Org)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE installations SET selection = ? WHERE id = ?`, string(p.Selection), id); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM installation_repos WHERE installation_id = ?`, id); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM installation_permissions WHERE installation_id = ?`, id); err != nil {
		return err
	}
	return setInstallationDetails(ctx, tx, id, p.Org, p.Repos, p.Permissions)
}

func applyAppInstallationSuspended(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.AppInstallationSuspended) error {
	id, err := findInstallation(ctx, tx, p.App, p.Org)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE installations SET suspended_at = ?, suspended_by = (SELECT id FROM actors WHERE login_key = ?) WHERE id = ?`,
		ts(ev), key(ev.Actor), id)
}

func applyAppInstallationUnsuspended(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.AppInstallationUnsuspended) error {
	id, err := findInstallation(ctx, tx, p.App, p.Org)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE installations SET suspended_at = NULL, suspended_by = NULL WHERE id = ?`, id)
}

func applyAppUninstalled(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.AppUninstalled) error {
	id, err := findInstallation(ctx, tx, p.App, p.Org)
	if err != nil {
		return err
	}
	// An installation may have no repositories (selection all), so only the
	// installation itself must be found.
	for _, query := range []string{
		`DELETE FROM installation_repos WHERE installation_id = ?`,
		`DELETE FROM installation_permissions WHERE installation_id = ?`,
	} {
		if err := exec(ctx, tx, query, id); err != nil {
			return err
		}
	}
	return execOne(ctx, tx, `DELETE FROM installations WHERE id = ?`, id)
}

// setInstallationDetails writes an installation's repositories and
// permissions, in sorted order so the writes don't depend on map order.
func setInstallationDetails(ctx context.Context, tx projection.Tx, id int64, org string, repos []string, perms map[string]string) error {
	for _, name := range repos {
		if err := exec(ctx, tx, `INSERT INTO installation_repos (installation_id, repo_id) VALUES (?, `+repoID+`)`,
			id, key(org+"/"+name)); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(perms)) {
		if err := exec(ctx, tx, `INSERT INTO installation_permissions (installation_id, name, level) VALUES (?, ?, ?)`,
			id, name, perms[name]); err != nil {
			return err
		}
	}
	return nil
}
