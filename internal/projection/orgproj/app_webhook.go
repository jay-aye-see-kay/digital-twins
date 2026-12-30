package orgproj

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// appWebhookFeature is an App's webhook and what it is subscribed to (card
// 181, docs/webhooks.md#configuration). app_registered and
// app_permissions_changed are the App's own events, so appFeature applies
// them and calls insertAppWebhook and dropSubscriptions here.
func appWebhookFeature() feature {
	const why = "as captured for the App's permissions (org-apps)"
	return feature{
		Name:   "App webhooks",
		Tables: appWebhookTables(),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeAppWebhookConfigured: projection.Checked(checkAppWebhookConfigured, applyAppWebhookConfigured),
			orgdomain.TypeAppWebhookChanged:    projection.Checked(checkAppWebhookChanged, applyAppWebhookChanged),
		},
		Bumps: map[eventlog.Type]rule{
			orgdomain.TypeAppWebhookConfigured: on("the App", why, func(p orgdomain.AppWebhookConfigured) bump {
				return bump{tblApps, slugKey, key(p.App)}
			}),
			orgdomain.TypeAppWebhookChanged: on("the App", why, func(p orgdomain.AppWebhookChanged) bump {
				return bump{tblApps, slugKey, key(p.App)}
			}),
		},
	}
}

func appWebhookTables() []string {
	return []string{
		// An App's webhook: one or none. id is its own (orgdomain.AppWebhookID);
		// secret is NULL for none.
		`CREATE TABLE app_webhooks (
		app_id INTEGER PRIMARY KEY REFERENCES apps (id) ON DELETE NO ACTION,
		id INTEGER NOT NULL UNIQUE,
		url TEXT NOT NULL,
		content_type TEXT NOT NULL CHECK (content_type IN ('json', 'form')),
		secret TEXT,
		insecure_ssl INTEGER NOT NULL,
		active INTEGER NOT NULL
	) STRICT`,
		// The events it subscribes to, without the automatic ones, which follow
		// from the permissions (orgdomain.AppEvents).
		`CREATE TABLE app_webhook_events (
		app_id INTEGER NOT NULL REFERENCES app_webhooks (app_id) ON DELETE NO ACTION,
		name TEXT NOT NULL,
		PRIMARY KEY (app_id, name)
	) STRICT, WITHOUT ROWID`,
	}
}

const appIDOf = `(SELECT id FROM apps WHERE slug_key = ?)`

// insertAppWebhook writes the webhook an App is registered with, if any.
func insertAppWebhook(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.AppRegistered) error {
	h := p.Webhook
	if h == nil {
		return nil
	}
	if err := exec(ctx, tx, `INSERT INTO app_webhooks (app_id, id, url, content_type, secret, insecure_ssl, active) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ev.Seq, orgdomain.AppWebhookID(ev.Seq), h.URL, string(h.ContentType), null(h.Secret), b2i(h.InsecureSSL), b2i(h.IsActive())); err != nil {
		return err
	}
	return subscribe(ctx, tx, p.Slug, p.Events)
}

func subscribe(ctx context.Context, tx projection.Tx, app string, events []string) error {
	for _, name := range events {
		if err := exec(ctx, tx, `INSERT INTO app_webhook_events (app_id, name) VALUES (`+appIDOf+`, ?)`, key(app), name); err != nil {
			return err
		}
	}
	return nil
}

// Subscriptions are the events that an App subscribes to, without the automatic ones.
func Subscriptions(db projection.DB, app int64) []string {
	return projection.All(db, func(r *sql.Rows) (name string, err error) { return name, scanErr(r.Scan(&name)) },
		`SELECT name FROM app_webhook_events WHERE app_id = ? ORDER BY name`, app)
}

// dropSubscriptions removes the subscriptions an App's new permissions no
// longer allow (orgdomain.KeptSubscriptions).
func dropSubscriptions(ctx context.Context, tx projection.Tx, p orgdomain.AppPermissionsChanged) error {
	subscribed, err := queryAll(ctx, tx, func(rows *sql.Rows) (string, error) {
		var name string
		err := rows.Scan(&name)
		return name, scanErr(err)
	}, `SELECT name FROM app_webhook_events WHERE app_id = `+appIDOf+` ORDER BY name`, key(p.App))
	if err != nil {
		return err
	}
	kept := orgdomain.KeptSubscriptions(subscribed, p.Permissions)
	for _, name := range subscribed {
		if slices.Contains(kept, name) {
			continue
		}
		if err := execOne(ctx, tx, `DELETE FROM app_webhook_events WHERE app_id = `+appIDOf+` AND name = ?`, key(p.App), name); err != nil {
			return err
		}
	}
	return nil
}

func applyAppWebhookConfigured(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.AppWebhookConfigured) error {
	setURL, url := opt(p.URL)
	setType, contentType := false, ""
	if p.ContentType != nil {
		setType, contentType = true, string(*p.ContentType)
	}
	setSecret, secret := optStr(p.Secret)
	setSSL, insecure := optBool(p.InsecureSSL)
	return execOne(ctx, tx, `UPDATE app_webhooks SET
			url = CASE WHEN ? THEN ? ELSE url END,
			content_type = CASE WHEN ? THEN ? ELSE content_type END,
			secret = CASE WHEN ? THEN ? ELSE secret END,
			insecure_ssl = CASE WHEN ? THEN ? ELSE insecure_ssl END
		WHERE app_id = `+appIDOf,
		setURL, url, setType, contentType, setSecret, secret, setSSL, insecure, key(p.App))
}

func applyAppWebhookChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.AppWebhookChanged) error {
	if p.Active != nil {
		if err := execOne(ctx, tx, `UPDATE app_webhooks SET active = ? WHERE app_id = `+appIDOf, b2i(*p.Active), key(p.App)); err != nil {
			return err
		}
	}
	if p.Events == nil {
		return nil
	}
	if err := exec(ctx, tx, `DELETE FROM app_webhook_events WHERE app_id = `+appIDOf, key(p.App)); err != nil {
		return err
	}
	return subscribe(ctx, tx, p.App, p.Events)
}

// Webhook is a webhook as the twin holds it, an App's or a repository's or an
// organisation's own: the APIs mask the secret (orgdomain.HookSecretMask), and a delivery is signed
// with it.
type Webhook struct {
	// ID is the hook's own, not its App's.
	ID          int64
	URL         string
	ContentType orgdomain.HookContentType
	// Secret is nil for none.
	Secret      *string
	InsecureSSL bool
	Active      bool
}

// AppWebhook is the App's webhook, or ErrNotFound for an App without one.
// What it is subscribed to is App.Events, or for what an installation gets,
// Installation.Events.
func (r *Reader) AppWebhook(ctx context.Context, slug string) (Webhook, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Webhook{}, fmt.Errorf("read App webhook: %w", err)
	}
	var h Webhook
	var secret sql.NullString
	err = db.QueryRowContext(ctx, `SELECT id, url, content_type, secret, insecure_ssl, active FROM app_webhooks WHERE app_id = `+appIDOf, key(slug)).
		Scan(&h.ID, &h.URL, &h.ContentType, &secret, &h.InsecureSSL, &h.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return Webhook{}, fmt.Errorf("%w: a webhook of App %q", ErrNotFound, slug)
	}
	if err != nil {
		return Webhook{}, queryErr(err)
	}
	h.Secret = nullable(secret)
	return h, nil
}

// HookedApp is an App that has a webhook.
type HookedApp struct {
	AppID int64
	Slug  string
	Hook  Webhook
}

const hookedAppColumns = `ap.id, ap.slug, h.id, h.url, h.content_type, h.secret, h.insecure_ssl, h.active
	FROM app_webhooks h JOIN apps ap ON ap.id = h.app_id`

// HookedApps are the Apps that have a webhook, active or not, by App ID.
func (r *Reader) HookedApps(ctx context.Context) ([]HookedApp, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read App webhooks: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (HookedApp, error) {
		var a HookedApp
		var secret sql.NullString
		err := rows.Scan(&a.AppID, &a.Slug, &a.Hook.ID, &a.Hook.URL, &a.Hook.ContentType, &secret, &a.Hook.InsecureSSL, &a.Hook.Active)
		a.Hook.Secret = nullable(secret)
		return a, scanErr(err)
	}, `SELECT `+hookedAppColumns+` ORDER BY ap.id`)
}

// InstallationByID is the installation with the ID, of any App, or
// ErrNotFound.
func (r *Reader) InstallationByID(ctx context.Context, id int64) (Installation, error) {
	return one(r.installations(ctx, `i.id = ?`, id))
}

// InstallationsOver are the installations, of any App, that cover the
// repository with the ID, by App.
func (r *Reader) InstallationsOver(ctx context.Context, repoID int64) ([]Installation, error) {
	out, err := r.installations(ctx, `EXISTS (SELECT 1 FROM repos r WHERE r.id = ? AND r.owner_id = i.org_id
		AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = r.id)))`, repoID)
	slices.SortFunc(out, func(a, b Installation) int { return cmp.Compare(a.AppID, b.AppID) })
	return out, err
}

// InstallationCredential is an installation as a credential without a token:
// its App's bot, reaching what a token that isn't narrowed would, with the
// permissions the installation holds now. It is what an App's webhook payloads
// are read as (docs/webhooks.md#payloads), so only an App with a webhook has
// one to read private repositories with (systems.go loadInstallations).
func (r *Reader) InstallationCredential(ctx context.Context, id int64) (Credential, error) {
	in, err := r.InstallationByID(ctx, id)
	if err != nil {
		return Credential{}, err
	}
	return Credential{Viewer: Viewer(in.AppSlug + orgdomain.BotSuffix), Installation: &Grant{
		Installation: in.ID, Org: in.Account.Login, App: in.AppSlug, Selection: in.Selection,
		Permissions: in.Permissions, Installed: in.Permissions,
	}}, nil
}

// InstalledRepos are the repositories the installation covers, private ones
// included, by ID.
func (r *Reader) InstalledRepos(ctx context.Context, id int64) ([]InstalledRepo, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read installation: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (InstalledRepo, error) {
		var x InstalledRepo
		var visibility string
		err := rows.Scan(&x.ID, &x.Owner, &x.Name, &visibility)
		x.Private = visibility != string(orgdomain.Public)
		return x, scanErr(err)
	}, `SELECT r.id, o.login, r.name, r.visibility FROM installations i JOIN repos r ON r.owner_id = i.org_id JOIN actors o ON o.id = r.owner_id
		WHERE i.id = ? AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = r.id))
		ORDER BY r.id`, id)
}

// RepoID is the ID of the repository "owner/name", whoever can read it, or
// ErrNotFound: for the twin's own bookkeeping, never to answer a viewer.
func (r *Reader) RepoID(ctx context.Context, fullName string) (int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("read repository: %w", err)
	}
	ids, err := queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT id FROM repos WHERE full_name_key = ?`, key(fullName))
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, fmt.Errorf("%w: repository %q", ErrNotFound, fullName)
	}
	return ids[0], nil
}

// InstalledRepo is a repository as an installation's webhook payloads show it.
type InstalledRepo struct {
	ID          int64
	Owner, Name string
	Private     bool
}

// FullName is "owner/name".
func (r InstalledRepo) FullName() string { return r.Owner + "/" + r.Name }

// NodeID is the repository's node ID.
func (r InstalledRepo) NodeID() string { return ids.Node(ids.Repository, r.ID) }

// webhookEvents are the events the App gets with the permissions, subscribed
// and automatic (orgdomain.AppEvents), whether or not its webhook is active;
// none for an App without a webhook.
func webhookEvents(ctx context.Context, db projection.Querier, appID int64, permissions map[string]string) ([]string, error) {
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var name sql.NullString // NULL: a webhook subscribed to nothing
		err := rows.Scan(&name)
		return name.String, scanErr(err)
	}, `SELECT e.name FROM app_webhooks h LEFT JOIN app_webhook_events e ON e.app_id = h.app_id WHERE h.app_id = ? ORDER BY e.name`, appID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 { // no webhook
		return []string{}, nil
	}
	return orgdomain.AppEvents(rows, permissions), nil
}
