package orgdb

import (
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What Apps, their webhooks, their installations and what suspends those are held to.

func checkAppRegistered(db statedb.DB, w write.Write, p orgdomain.AppRegistered) error {
	if err := p.CheckNames(); err != nil {
		return err
	}
	by, err := UserOf(db, w)
	if err != nil {
		return err
	}
	if org, err := InOrg(db, w, p.Owner); err == nil {
		if err := org.RequireOwner(); err != nil {
			return err
		}
	} else if owner, login, err := userNamed(db, p.Owner); err != nil {
		return fmt.Errorf("owner of the App: %w", err)
	} else if owner != by.ID {
		return fmt.Errorf("%w: %q can't register an App for %q", write.ErrNotAllowed, w.Actor, login)
	}
	if db.Has(`SELECT 1 FROM apps WHERE slug_key = ?`, key(p.Slug)) {
		return fmt.Errorf("%w: App %q", write.ErrExists, p.Slug)
	}
	return p.CheckSettings(p.ClientID != "" && db.Has(`SELECT 1 FROM app_details WHERE client_id = ?`, p.ClientID))
}

// app is an App as a write about it finds it.
type app struct {
	id, ownerID int64
	slug, owner string
	ofOrg       bool // whose owner is an organisation
	public      bool
	hooked      bool // that has a webhook
}

// registeredApp is the App with the slug, which a world registered: not one of GitHub's own.
func registeredApp(db statedb.DB, slug string) (app, error) {
	var a app
	var owner sql.NullInt64
	if !db.Get(`SELECT ap.id, ap.slug, ap.owner_id, COALESCE(o.login, ''), COALESCE(o.kind = 'Organization', 0), d.public, EXISTS (SELECT 1 FROM app_webhooks h WHERE h.app_id = ap.id)
		FROM apps ap JOIN app_details d ON d.app_id = ap.id LEFT JOIN actors o ON o.id = ap.owner_id WHERE ap.slug_key = ?`, []any{key(slug)},
		&a.id, &a.slug, &owner, &a.owner, &a.ofOrg, &a.public, &a.hooked) {
		return a, fmt.Errorf("%w: App %q", write.ErrReference, slug)
	}
	if !owner.Valid {
		return a, fmt.Errorf("%w: %s", orgdomain.ErrBuiltinApp, a.slug)
	}
	a.ownerID = owner.Int64
	return a, nil
}

// ownedApp is the registered App with the slug, for who may change its settings: the user who
// owns it, or an owner of the organisation that does.
func ownedApp(db statedb.DB, w write.Write, slug string) (app, error) {
	a, err := registeredApp(db, slug)
	if err != nil {
		return a, err
	}
	by, err := UserOf(db, w)
	switch {
	case err != nil:
		return a, err
	case a.ofOrg && !IsOwner(db, a.ownerID, by.ID):
		return a, fmt.Errorf("%w: %q is not an owner of %s", write.ErrNotAllowed, w.Actor, a.owner)
	case !a.ofOrg && a.ownerID != by.ID:
		return a, fmt.Errorf("%w: %q can't change %s, %s's App", write.ErrNotAllowed, w.Actor, a.slug, a.owner)
	}
	return a, nil
}

// asks are the permissions that the App asks of an installation, nil if nobody told.
func (a app) asks(db statedb.DB) map[string]string {
	if !db.Has(`SELECT 1 FROM app_details WHERE app_id = ? AND permissions_told`, a.id) {
		return nil
	}
	return heldLevels(db, `SELECT name, level FROM app_permissions WHERE app_id = ?`, a.id)
}

// heldLevels is levels for a check.
func heldLevels(db statedb.DB, query string, args ...any) map[string]string {
	held := map[string]string{}
	statedb.All(db, func(r *sql.Rows) (bool, error) {
		var name, level string
		err := r.Scan(&name, &level)
		held[name] = level
		return true, scanErr(err)
	}, query, args...)
	return held
}

// requireWebhook refuses an App with no webhook. GitHub's settings page can give it one; the
// twin takes one only with app_registered.
func (a app) requireWebhook() error {
	if !a.hooked {
		return fmt.Errorf("%w: %s has no webhook, and gets none once it is registered", write.ErrReference, a.slug)
	}
	return nil
}

func checkAppPermissionsChanged(db statedb.DB, w write.Write, p orgdomain.AppPermissionsChanged) error {
	if _, err := ownedApp(db, w, p.App); err != nil {
		return err
	}
	if p.Permissions == nil {
		return fmt.Errorf("%w: the App's permissions are given, an empty map for none", write.ErrInvalid)
	}
	return orgdomain.CheckLevels(p.Permissions)
}

func checkAppWebhookConfigured(db statedb.DB, w write.Write, p orgdomain.AppWebhookConfigured) error {
	a, err := registeredApp(db, p.App)
	if err != nil {
		return err
	}
	if bot := a.slug + orgdomain.BotSuffix; key(w.Actor) != key(bot) {
		return fmt.Errorf("%w: %q can't configure %s's webhook: the App does, as %s", write.ErrNotAllowed, w.Actor, a.slug, bot)
	}
	if w.Installation != 0 {
		return fmt.Errorf("%w: an App configures its webhook as itself, not through an installation", write.ErrNotAllowed)
	}
	if err := a.requireWebhook(); err != nil {
		return err
	}
	if p.URL == nil && p.ContentType == nil && p.Secret == nil && p.InsecureSSL == nil {
		return fmt.Errorf("%w: a webhook's configuration changes something", write.ErrInvalid)
	}
	return orgdomain.CheckHook(p.URL, p.ContentType, p.Secret)
}

func checkAppWebhookChanged(db statedb.DB, w write.Write, p orgdomain.AppWebhookChanged) error {
	a, err := ownedApp(db, w, p.App)
	if err != nil {
		return err
	}
	if err := a.requireWebhook(); err != nil {
		return err
	}
	if p.Active == nil && p.Events == nil {
		return fmt.Errorf("%w: a change to a webhook changes something", write.ErrInvalid)
	}
	return orgdomain.CheckSubscriptions(p.Events, a.asks(db))
}

func checkAppInstalled(db statedb.DB, w write.Write, p orgdomain.AppInstalled) error {
	o, err := ownedOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	a, err := registeredApp(db, p.App)
	if err != nil {
		return err
	}
	if !a.public && a.ownerID != o.ID {
		return fmt.Errorf("%w: %s is a private App of %s, which only its owner may install", write.ErrNotAllowed, a.slug, a.owner)
	}
	if db.Has(`SELECT 1 FROM installations WHERE app_id = ? AND org_id = ?`, a.id, o.ID) {
		return fmt.Errorf("%w: %s is already installed on %s", write.ErrExists, p.App, p.Org)
	}
	return checkInstallation(db, a, p.Org, p.Selection, p.Repos, p.Permissions)
}

func checkAppInstallationChanged(db statedb.DB, w write.Write, p orgdomain.AppInstallationChanged) error {
	if err := checkAppUninstalled(db, w, orgdomain.AppUninstalled{App: p.App, Org: p.Org}); err != nil {
		return err
	}
	a, err := registeredApp(db, p.App)
	if err != nil {
		return err
	}
	return checkInstallation(db, a, p.Org, p.Selection, p.Repos, p.Permissions)
}

func checkAppUninstalled(db statedb.DB, w write.Write, p orgdomain.AppUninstalled) error {
	if _, err := ownedOrg(db, w, p.Org); err != nil {
		return err
	}
	_, _, err := installed(db, p.App, p.Org)
	return err
}

// installed refuses an App that isn't on the organisation. suspended is whether its
// installation there is, and byApp that the App did it, whose bot has its ID.
func installed(db statedb.DB, app, org string) (suspended, byApp bool, err error) {
	if !db.Get(`SELECT i.suspended_by IS NOT NULL, COALESCE(i.suspended_by = i.app_id, 0)
		FROM installations i JOIN apps a ON a.id = i.app_id JOIN actors o ON o.id = i.org_id WHERE a.slug_key = ? AND o.login_key = ?`,
		[]any{key(app), key(org)}, &suspended, &byApp) {
		return false, false, fmt.Errorf("%w: %s is not installed on %s", write.ErrReference, app, org)
	}
	return suspended, byApp, nil
}

// checkInstallation refuses what an installation of the App is told to hold.
func checkInstallation(db statedb.DB, a app, org string, sel orgdomain.Selection, repos []string, permissions map[string]string) error {
	if err := orgdomain.CheckSelection(sel, repos); err != nil {
		return err
	}
	if err := checkReposNamed(db, org, repos, 0); err != nil {
		return err
	}
	if len(permissions) == 0 {
		return fmt.Errorf("%w: an installation needs permissions", write.ErrInvalid)
	}
	if err := orgdomain.CheckLevels(permissions); err != nil {
		return err
	}
	asks := a.asks(db)
	if name, ok := orgdomain.Within(permissions, asks); asks != nil && !ok {
		return fmt.Errorf("%w: the installation's %s is more than %s asks for", write.ErrInvalid, name, a.slug)
	}
	return nil
}

// checkReposNamed refuses names, each once, that aren't of an organisation's repositories, and
// of those that an installation covers unless that is 0.
func checkReposNamed(db statedb.DB, org string, names []string, installation int64) error {
	for i, name := range names {
		if slices.ContainsFunc(names[:i], func(before string) bool { return key(before) == key(name) }) {
			return fmt.Errorf("%w: repository %q listed twice", write.ErrInvalid, name)
		}
		var covered bool
		if !db.Get(`SELECT ?2 = 0 OR EXISTS (SELECT 1 FROM installations i WHERE i.id = ?2
				AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = r.id)))
			FROM repos r WHERE r.full_name_key = ?1`, []any{key(org + "/" + name), installation}, &covered) {
			return fmt.Errorf("%w: repository %s/%s", write.ErrReference, org, name)
		}
		if !covered {
			return fmt.Errorf("%w: %s/%s is not in the installation", write.ErrNotAllowed, org, name)
		}
	}
	return nil
}

func checkAppInstallationSuspended(db statedb.DB, w write.Write, p orgdomain.AppInstallationSuspended) error {
	suspended, _, err := suspendable(db, w, p.App, p.Org)
	if err == nil && suspended {
		err = fmt.Errorf("%w: %s on %s: %w", orgdomain.ErrAlreadySuspended, p.App, p.Org, write.ErrInvalid)
	}
	return err
}

func checkAppInstallationUnsuspended(db statedb.DB, w write.Write, p orgdomain.AppInstallationUnsuspended) error {
	suspended, ours, err := suspendable(db, w, p.App, p.Org)
	switch {
	case err != nil:
		return err
	case !suspended:
		return fmt.Errorf("%w: %s on %s: %w", orgdomain.ErrNotSuspended, p.App, p.Org, write.ErrInvalid)
	case !ours:
		return fmt.Errorf("%w: %s on %s: %w", orgdomain.ErrOthersSuspension, p.App, p.Org, write.ErrInvalid)
	}
	return nil
}

// suspendable refuses who may neither suspend nor unsuspend the App's installation on the
// organisation. Its App may, as itself, and an owner of the organisation. suspended is whether
// it is now, and ours that the side which the actor is on did it.
func suspendable(db statedb.DB, w write.Write, app, org string) (suspended, ours bool, err error) {
	asApp := key(w.Actor) == key(app+orgdomain.BotSuffix)
	if !asApp {
		if _, err := ownedOrg(db, w, org); err != nil {
			return false, false, err
		}
	} else if w.Installation != 0 {
		return false, false, fmt.Errorf("%w: an App suspends its installation as itself, not through one", write.ErrNotAllowed)
	}
	suspended, byApp, err := installed(db, app, org)
	return suspended, byApp == asApp, err
}
