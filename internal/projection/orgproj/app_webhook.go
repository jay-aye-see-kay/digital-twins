package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
		Handlers: map[eventlog.Type]handler{
			orgdomain.TypeAppWebhookConfigured: handle(applyAppWebhookConfigured),
			orgdomain.TypeAppWebhookChanged:    handle(applyAppWebhookChanged),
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
func insertAppWebhook(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.AppRegistered) error {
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

func subscribe(ctx context.Context, tx *sql.Tx, app string, events []string) error {
	for _, name := range events {
		if err := exec(ctx, tx, `INSERT INTO app_webhook_events (app_id, name) VALUES (`+appIDOf+`, ?)`, key(app), name); err != nil {
			return err
		}
	}
	return nil
}

// dropSubscriptions removes the subscriptions an App's new permissions no
// longer allow (orgdomain.KeptSubscriptions).
func dropSubscriptions(ctx context.Context, tx *sql.Tx, p orgdomain.AppPermissionsChanged) error {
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

func applyAppWebhookConfigured(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.AppWebhookConfigured) error {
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

func applyAppWebhookChanged(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.AppWebhookChanged) error {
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

// AppWebhook is an App's webhook as the twin holds it: the APIs mask the
// secret (orgdomain.HookSecretMask), and a delivery is signed with it.
type AppWebhook struct {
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
func (r *Reader) AppWebhook(ctx context.Context, slug string) (AppWebhook, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return AppWebhook{}, fmt.Errorf("read App webhook: %w", err)
	}
	var h AppWebhook
	var secret sql.NullString
	err = db.QueryRowContext(ctx, `SELECT id, url, content_type, secret, insecure_ssl, active FROM app_webhooks WHERE app_id = `+appIDOf, key(slug)).
		Scan(&h.ID, &h.URL, &h.ContentType, &secret, &h.InsecureSSL, &h.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return AppWebhook{}, fmt.Errorf("%w: a webhook of App %q", ErrNotFound, slug)
	}
	if err != nil {
		return AppWebhook{}, queryErr(err)
	}
	h.Secret = nullable(secret)
	return h, nil
}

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
