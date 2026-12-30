package orgproj

import (
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What Apps, their webhooks, their installations and what suspends those are held to.

func checkAppRegistered(db projection.DB, ev eventlog.Event, p orgdomain.AppRegistered) error {
	if err := p.CheckNames(); err != nil {
		return err
	}
	by, err := UserOf(db, ev)
	if err != nil {
		return err
	}
	if org, err := InOrg(db, ev, p.Owner); err == nil {
		if err := org.RequireOwner(); err != nil {
			return err
		}
	} else if owner, login, err := userNamed(db, p.Owner); err != nil {
		return fmt.Errorf("owner of the App: %w", err)
	} else if owner != by.ID {
		return fmt.Errorf("%w: %q can't register an App for %q", eventlog.ErrNotAllowed, ev.Actor, login)
	}
	if db.Has(`SELECT 1 FROM apps WHERE slug_key = ?`, key(p.Slug)) {
		return fmt.Errorf("%w: App %q", eventlog.ErrExists, p.Slug)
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
func registeredApp(db projection.DB, slug string) (app, error) {
	var a app
	var owner sql.NullInt64
	if !db.Get(`SELECT ap.id, ap.slug, ap.owner_id, COALESCE(o.login, ''), COALESCE(o.kind = 'Organization', 0), d.public, EXISTS (SELECT 1 FROM app_webhooks h WHERE h.app_id = ap.id)
		FROM apps ap JOIN app_details d ON d.app_id = ap.id LEFT JOIN actors o ON o.id = ap.owner_id WHERE ap.slug_key = ?`, []any{key(slug)},
		&a.id, &a.slug, &owner, &a.owner, &a.ofOrg, &a.public, &a.hooked) {
		return a, fmt.Errorf("%w: App %q", eventlog.ErrReference, slug)
	}
	if !owner.Valid {
		return a, fmt.Errorf("%w: %s", orgdomain.ErrBuiltinApp, a.slug)
	}
	a.ownerID = owner.Int64
	return a, nil
}

// ownedApp is the registered App with the slug, for who may change its settings: the user who
// owns it, or an owner of the organisation that does.
func ownedApp(db projection.DB, ev eventlog.Event, slug string) (app, error) {
	a, err := registeredApp(db, slug)
	if err != nil {
		return a, err
	}
	by, err := UserOf(db, ev)
	switch {
	case err != nil:
		return a, err
	case a.ofOrg && !IsOwner(db, a.ownerID, by.ID):
		return a, fmt.Errorf("%w: %q is not an owner of %s", eventlog.ErrNotAllowed, ev.Actor, a.owner)
	case !a.ofOrg && a.ownerID != by.ID:
		return a, fmt.Errorf("%w: %q can't change %s, %s's App", eventlog.ErrNotAllowed, ev.Actor, a.slug, a.owner)
	}
	return a, nil
}

// asks are the permissions that the App asks of an installation, nil if nobody told.
func (a app) asks(db projection.DB) map[string]string {
	if !db.Has(`SELECT 1 FROM app_details WHERE app_id = ? AND permissions_told`, a.id) {
		return nil
	}
	return heldLevels(db, `SELECT name, level FROM app_permissions WHERE app_id = ?`, a.id)
}

// heldLevels is levels for a check.
func heldLevels(db projection.DB, query string, args ...any) map[string]string {
	held := map[string]string{}
	projection.All(db, func(r *sql.Rows) (bool, error) {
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
		return fmt.Errorf("%w: %s has no webhook, and gets none once it is registered", eventlog.ErrReference, a.slug)
	}
	return nil
}

func checkAppPermissionsChanged(db projection.DB, ev eventlog.Event, p orgdomain.AppPermissionsChanged) error {
	if _, err := ownedApp(db, ev, p.App); err != nil {
		return err
	}
	if p.Permissions == nil {
		return fmt.Errorf("%w: the App's permissions are given, an empty map for none", eventlog.ErrInvalid)
	}
	return orgdomain.CheckLevels(p.Permissions)
}

func checkAppWebhookConfigured(db projection.DB, ev eventlog.Event, p orgdomain.AppWebhookConfigured) error {
	a, err := registeredApp(db, p.App)
	if err != nil {
		return err
	}
	if bot := a.slug + orgdomain.BotSuffix; key(ev.Actor) != key(bot) {
		return fmt.Errorf("%w: %q can't configure %s's webhook: the App does, as %s", eventlog.ErrNotAllowed, ev.Actor, a.slug, bot)
	}
	if ev.Installation != 0 {
		return fmt.Errorf("%w: an App configures its webhook as itself, not through an installation", eventlog.ErrNotAllowed)
	}
	if err := a.requireWebhook(); err != nil {
		return err
	}
	if p.URL == nil && p.ContentType == nil && p.Secret == nil && p.InsecureSSL == nil {
		return fmt.Errorf("%w: a webhook's configuration changes something", eventlog.ErrInvalid)
	}
	return orgdomain.CheckHook(p.URL, p.ContentType, p.Secret)
}

func checkAppWebhookChanged(db projection.DB, ev eventlog.Event, p orgdomain.AppWebhookChanged) error {
	a, err := ownedApp(db, ev, p.App)
	if err != nil {
		return err
	}
	if err := a.requireWebhook(); err != nil {
		return err
	}
	if p.Active == nil && p.Events == nil {
		return fmt.Errorf("%w: a change to a webhook changes something", eventlog.ErrInvalid)
	}
	return orgdomain.CheckSubscriptions(p.Events, a.asks(db))
}

func checkAppInstalled(db projection.DB, ev eventlog.Event, p orgdomain.AppInstalled) error {
	o, err := ownedOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	a, err := registeredApp(db, p.App)
	if err != nil {
		return err
	}
	if !a.public && a.ownerID != o.ID {
		return fmt.Errorf("%w: %s is a private App of %s, which only its owner may install", eventlog.ErrNotAllowed, a.slug, a.owner)
	}
	if db.Has(`SELECT 1 FROM installations WHERE app_id = ? AND org_id = ?`, a.id, o.ID) {
		return fmt.Errorf("%w: %s is already installed on %s", eventlog.ErrExists, p.App, p.Org)
	}
	return checkInstallation(db, a, p.Org, p.Selection, p.Repos, p.Permissions)
}

func checkAppInstallationChanged(db projection.DB, ev eventlog.Event, p orgdomain.AppInstallationChanged) error {
	if err := checkAppUninstalled(db, ev, orgdomain.AppUninstalled{App: p.App, Org: p.Org}); err != nil {
		return err
	}
	a, err := registeredApp(db, p.App)
	if err != nil {
		return err
	}
	return checkInstallation(db, a, p.Org, p.Selection, p.Repos, p.Permissions)
}

func checkAppUninstalled(db projection.DB, ev eventlog.Event, p orgdomain.AppUninstalled) error {
	if _, err := ownedOrg(db, ev, p.Org); err != nil {
		return err
	}
	_, _, err := installed(db, p.App, p.Org)
	return err
}

// installed refuses an App that isn't on the organisation. suspended is whether its
// installation there is, and byApp that the App did it, whose bot has its ID.
func installed(db projection.DB, app, org string) (suspended, byApp bool, err error) {
	if !db.Get(`SELECT i.suspended_by IS NOT NULL, COALESCE(i.suspended_by = i.app_id, 0)
		FROM installations i JOIN apps a ON a.id = i.app_id JOIN actors o ON o.id = i.org_id WHERE a.slug_key = ? AND o.login_key = ?`,
		[]any{key(app), key(org)}, &suspended, &byApp) {
		return false, false, fmt.Errorf("%w: %s is not installed on %s", eventlog.ErrReference, app, org)
	}
	return suspended, byApp, nil
}

// checkInstallation refuses what an installation of the App is told to hold.
func checkInstallation(db projection.DB, a app, org string, sel orgdomain.Selection, repos []string, permissions map[string]string) error {
	if err := orgdomain.CheckSelection(sel, repos); err != nil {
		return err
	}
	if err := checkReposNamed(db, org, repos, 0); err != nil {
		return err
	}
	if len(permissions) == 0 {
		return fmt.Errorf("%w: an installation needs permissions", eventlog.ErrInvalid)
	}
	if err := orgdomain.CheckLevels(permissions); err != nil {
		return err
	}
	asks := a.asks(db)
	if name, ok := orgdomain.Within(permissions, asks); asks != nil && !ok {
		return fmt.Errorf("%w: the installation's %s is more than %s asks for", eventlog.ErrInvalid, name, a.slug)
	}
	return nil
}

// checkReposNamed refuses names, each once, that aren't of an organisation's repositories, and
// of those that an installation covers unless that is 0.
func checkReposNamed(db projection.DB, org string, names []string, installation int64) error {
	for i, name := range names {
		if slices.ContainsFunc(names[:i], func(before string) bool { return key(before) == key(name) }) {
			return fmt.Errorf("%w: repository %q listed twice", eventlog.ErrInvalid, name)
		}
		var covered bool
		if !db.Get(`SELECT ?2 = 0 OR EXISTS (SELECT 1 FROM installations i WHERE i.id = ?2
				AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = r.id)))
			FROM repos r WHERE r.full_name_key = ?1`, []any{key(org + "/" + name), installation}, &covered) {
			return fmt.Errorf("%w: repository %s/%s", eventlog.ErrReference, org, name)
		}
		if !covered {
			return fmt.Errorf("%w: %s/%s is not in the installation", eventlog.ErrNotAllowed, org, name)
		}
	}
	return nil
}

func checkAppInstallationSuspended(db projection.DB, ev eventlog.Event, p orgdomain.AppInstallationSuspended) error {
	suspended, _, err := suspendable(db, ev, p.App, p.Org)
	if err == nil && suspended {
		err = fmt.Errorf("%w: %s on %s: %w", orgdomain.ErrAlreadySuspended, p.App, p.Org, eventlog.ErrInvalid)
	}
	return err
}

func checkAppInstallationUnsuspended(db projection.DB, ev eventlog.Event, p orgdomain.AppInstallationUnsuspended) error {
	suspended, ours, err := suspendable(db, ev, p.App, p.Org)
	switch {
	case err != nil:
		return err
	case !suspended:
		return fmt.Errorf("%w: %s on %s: %w", orgdomain.ErrNotSuspended, p.App, p.Org, eventlog.ErrInvalid)
	case !ours:
		return fmt.Errorf("%w: %s on %s: %w", orgdomain.ErrOthersSuspension, p.App, p.Org, eventlog.ErrInvalid)
	}
	return nil
}

// suspendable refuses who may neither suspend nor unsuspend the App's installation on the
// organisation. Its App may, as itself, and an owner of the organisation. suspended is whether
// it is now, and ours that the side which the actor is on did it.
func suspendable(db projection.DB, ev eventlog.Event, app, org string) (suspended, ours bool, err error) {
	asApp := key(ev.Actor) == key(app+orgdomain.BotSuffix)
	if !asApp {
		if _, err := ownedOrg(db, ev, org); err != nil {
			return false, false, err
		}
	} else if ev.Installation != 0 {
		return false, false, fmt.Errorf("%w: an App suspends its installation as itself, not through one", eventlog.ErrNotAllowed)
	}
	suspended, byApp, err := installed(db, app, org)
	return suspended, byApp == asApp, err
}
