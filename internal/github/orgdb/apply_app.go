package orgdb

import (
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// appFeature is GitHub Apps and their installations, and what their
// credentials reach (card 081).
func appFeature() feature {
	suspension := rule{
		Bumps: "the installation", Status: statedb.Believed, Source: "webhooks.md W165",
		row: installationBump,
	}
	return feature{
		tables: slices.Concat(appTables(), appAuthTables()),
		writes: []change{
			{statedb.Checked(checkAppRegistered, applyAppRegistered), none("creation sets it")},
			{statedb.Checked(checkAppInstalled, applyAppInstalled), none("creation sets it")},
			{statedb.Checked(checkAppInstallationChanged, applyAppInstallationChanged), rule{
				Bumps: "the installation", Status: statedb.Believed, Source: "domain.md Apps: the installation's own updated_at",
				row: installationBump,
			}},
			{statedb.Checked(checkAppInstallationSuspended, applyAppInstallationSuspended), suspension},
			{statedb.Checked(checkAppInstallationUnsuspended, applyAppInstallationUnsuspended), suspension},
			{statedb.Checked(checkAppUninstalled, applyAppUninstalled), none("the installation is gone")},
			// Captured: the lab App's updated_at is when its permissions last
			// changed (org-apps 002), after its created_at.
			{statedb.Checked(checkAppPermissionsChanged, applyAppPermissionsChanged), rule{
				Bumps: "the App", Status: statedb.Captured, Source: "org-apps",
				row: rowOf(func(_ statedb.Tx, c orgdomain.AppPermissionsChanged) bump { return bump{tblApps, slugKey, key(c.App)} }),
			}},
		},
	}
}

// installationBump is the row of a write that changes an installation: its own.
func installationBump(tx statedb.Tx, p write.Payload) bump {
	var app, org string
	switch p := p.(type) {
	case orgdomain.AppInstallationChanged:
		app, org = p.App, p.Org
	case orgdomain.AppInstallationSuspended:
		app, org = p.App, p.Org
	case orgdomain.AppInstallationUnsuspended:
		app, org = p.App, p.Org
	default:
		panic(fmt.Sprintf("%T", p))
	}
	return bump{tblInstallations, idColumn, findInstallation(tx, app, org)}
}

// applyAppRegistered creates the App and its bot, which share the write's ID
// and are different kinds, so their node IDs differ. The bot's login is
// "<slug>[bot]".
func applyAppRegistered(tx statedb.Tx, w write.Write, p orgdomain.AppRegistered) {
	login := p.Slug + orgdomain.BotSuffix
	tx.ExecAll(insertActor, w.Seq, "Bot", login, key(login), nil, nil, nil, nil, ts(w), ts(w))
	tx.Exec(`INSERT INTO apps (id, slug, slug_key, name, description, owner_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, `+ownerID+`, ?, ?)`,
		w.Seq, p.Slug, key(p.Slug), p.Name, null(p.Description), key(p.Owner), ts(w), ts(w))
	clientID := p.ClientID
	if clientID == "" {
		clientID = ids.AppClientID(w.Seq)
	}
	tx.Exec(`INSERT INTO app_details (app_id, client_id, url, public_key, permissions_told, public) VALUES (?, ?, ?, ?, ?, ?)`,
		w.Seq, clientID, null(p.URL), null(p.PublicKey), p.Permissions != nil, p.Public)
	for _, name := range slices.Sorted(maps.Keys(p.Permissions)) {
		tx.ExecAll(`INSERT INTO app_permissions (app_id, name, level) VALUES (?, ?, ?)`, w.Seq, name, p.Permissions[name])
	}
	insertAppWebhook(tx, w, p)
}

// applyAppPermissionsChanged replaces what the App asks for, and drops the
// webhook subscriptions that needed what it no longer does; its
// updated_at is its bump rule's.
func applyAppPermissionsChanged(tx statedb.Tx, _ write.Write, p orgdomain.AppPermissionsChanged) {
	const app = `(SELECT id FROM apps WHERE slug_key = ?)`
	tx.ExecAll(`DELETE FROM app_permissions WHERE app_id = `+app, key(p.App))
	tx.Exec(`UPDATE app_details SET permissions_told = 1 WHERE app_id = `+app, key(p.App))
	for _, name := range slices.Sorted(maps.Keys(p.Permissions)) {
		tx.ExecAll(`INSERT INTO app_permissions (app_id, name, level) VALUES (`+app+`, ?, ?)`, key(p.App), name, p.Permissions[name])
	}
	dropSubscriptions(tx, p)
}

const installationID = `(SELECT id FROM installations
	WHERE app_id = (SELECT id FROM apps WHERE slug_key = ?) AND org_id = ` + orgID + `)`

func applyAppInstalled(tx statedb.Tx, w write.Write, p orgdomain.AppInstalled) {
	tx.ExecAll(`INSERT INTO installations (id, app_id, org_id, selection, created_at, updated_at)
		VALUES (?, (SELECT id FROM apps WHERE slug_key = ?), `+orgID+`, ?, ?, ?)`,
		w.Seq, key(p.App), key(p.Org), string(p.Selection), ts(w), ts(w))
	setInstallationDetails(tx, w.Seq, p.Org, p.Repos, p.Permissions)
}

// findInstallation returns the installation's ID, which the check found.
func findInstallation(tx statedb.Tx, app, org string) int64 {
	return statedb.One[int64](tx.DB, `SELECT `+installationID, key(app), key(org))
}

// applyAppInstallationChanged records the new selection and permissions; the
// installation's updated_at is its bump rule's.
func applyAppInstallationChanged(tx statedb.Tx, _ write.Write, p orgdomain.AppInstallationChanged) {
	id := findInstallation(tx, p.App, p.Org)
	tx.Exec(`UPDATE installations SET selection = ? WHERE id = ?`, string(p.Selection), id)
	tx.ExecAll(`DELETE FROM installation_repos WHERE installation_id = ?`, id)
	tx.ExecAll(`DELETE FROM installation_permissions WHERE installation_id = ?`, id)
	setInstallationDetails(tx, id, p.Org, p.Repos, p.Permissions)
}

func applyAppInstallationSuspended(tx statedb.Tx, w write.Write, p orgdomain.AppInstallationSuspended) {
	id := findInstallation(tx, p.App, p.Org)
	tx.Exec(`UPDATE installations SET suspended_at = ?, suspended_by = (SELECT id FROM actors WHERE login_key = ?) WHERE id = ?`,
		ts(w), key(w.Actor), id)
}

func applyAppInstallationUnsuspended(tx statedb.Tx, _ write.Write, p orgdomain.AppInstallationUnsuspended) {
	id := findInstallation(tx, p.App, p.Org)
	tx.Exec(`UPDATE installations SET suspended_at = NULL, suspended_by = NULL WHERE id = ?`, id)
}

func applyAppUninstalled(tx statedb.Tx, _ write.Write, p orgdomain.AppUninstalled) {
	id := findInstallation(tx, p.App, p.Org)
	// An installation may have no repositories (selection all), so only the
	// installation itself must be found.
	for _, query := range []string{
		`DELETE FROM installation_repos WHERE installation_id = ?`,
		`DELETE FROM installation_permissions WHERE installation_id = ?`,
	} {
		tx.ExecAll(query, id)
	}
	tx.Exec(`DELETE FROM installations WHERE id = ?`, id)
}

// setInstallationDetails writes an installation's repositories and
// permissions, in sorted order so the writes don't depend on map order.
func setInstallationDetails(tx statedb.Tx, id int64, org string, repos []string, perms map[string]string) {
	for _, name := range repos {
		tx.ExecAll(`INSERT INTO installation_repos (installation_id, repo_id) VALUES (?, `+repoID+`)`,
			id, key(org+"/"+name))
	}
	for _, name := range slices.Sorted(maps.Keys(perms)) {
		tx.ExecAll(`INSERT INTO installation_permissions (installation_id, name, level) VALUES (?, ?, ?)`,
			id, name, perms[name])
	}
}
