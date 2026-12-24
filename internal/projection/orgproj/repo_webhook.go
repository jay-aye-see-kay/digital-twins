package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

const tblRepoWebhooks table = "repo_webhooks"

// repoWebhookFeature is a repository's own webhooks (card 251,
// docs/webhooks.md#a-repositorys-own-webhooks).
func repoWebhookFeature() feature {
	return feature{
		Name:   "repository webhooks",
		Tables: repoWebhookTables(),
		Handlers: map[eventlog.Type]handler{
			orgdomain.TypeRepoWebhookCreated: handle(applyRepoWebhookCreated),
			orgdomain.TypeRepoWebhookEdited:  handle(applyRepoWebhookEdited),
			orgdomain.TypeRepoWebhookDeleted: handle(func(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.RepoWebhookDeleted) error {
				return execOne(ctx, tx, `DELETE FROM repo_webhooks WHERE id = ?`, p.ID)
			}),
			// The deliveries they cause are the webhook outbox's.
			orgdomain.TypeRepoWebhookPinged: handle(func(context.Context, *sql.Tx, eventlog.Event, orgdomain.RepoWebhookPinged) error {
				return nil
			}),
			orgdomain.TypeRepoWebhookRedeliveryRequested: handle(func(context.Context, *sql.Tx, eventlog.Event, orgdomain.RepoWebhookRedeliveryRequested) error {
				return nil
			}),
		},
		Bumps: map[eventlog.Type]rule{
			orgdomain.TypeRepoWebhookCreated: none("no document says a webhook moves its repository's updated_at"),
			orgdomain.TypeRepoWebhookEdited: on("the webhook", "what updated_at means", func(p orgdomain.RepoWebhookEdited) bump {
				return bump{tblRepoWebhooks, idColumn, p.ID}
			}),
			orgdomain.TypeRepoWebhookDeleted:             none("the webhook is gone"),
			orgdomain.TypeRepoWebhookPinged:              none("a ping changes nothing"),
			orgdomain.TypeRepoWebhookRedeliveryRequested: none("a redelivery changes nothing"),
		},
	}
}

func repoWebhookTables() []string {
	return []string{
		// secret is NULL for none.
		`CREATE TABLE repo_webhooks (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		url TEXT NOT NULL,
		content_type TEXT NOT NULL CHECK (content_type IN ('json', 'form')),
		secret TEXT,
		insecure_ssl INTEGER NOT NULL,
		active INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	) STRICT`,
		`CREATE INDEX repo_webhooks_repo ON repo_webhooks (repo_id)`,
		// The events it subscribes to, in the order given, "*" for all.
		`CREATE TABLE repo_webhook_events (
		webhook_id INTEGER NOT NULL REFERENCES repo_webhooks (id) ON DELETE CASCADE,
		place INTEGER NOT NULL,
		name TEXT NOT NULL,
		PRIMARY KEY (webhook_id, place)
	) STRICT, WITHOUT ROWID`,
	}
}

func applyRepoWebhookCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.RepoWebhookCreated) error {
	id, h := orgdomain.RepoWebhookID(ev.Seq), p.Webhook
	if err := execOne(ctx, tx, `INSERT INTO repo_webhooks (id, repo_id, url, content_type, secret, insecure_ssl, active, created_at, updated_at)
		SELECT ?, id, ?, ?, ?, ?, ?, ?, ? FROM repos WHERE full_name_key = ?`,
		id, h.URL, string(h.ContentType), null(h.Secret), b2i(h.InsecureSSL), b2i(h.IsActive()), ts(ev), ts(ev), key(p.Repo)); err != nil {
		return err
	}
	return subscribeRepoWebhook(ctx, tx, id, p.Events)
}

func applyRepoWebhookEdited(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p orgdomain.RepoWebhookEdited) error {
	h := p.Webhook
	if err := execOne(ctx, tx, `UPDATE repo_webhooks SET url = ?, content_type = ?, secret = ?, insecure_ssl = ?, active = ? WHERE id = ?`,
		h.URL, string(h.ContentType), null(h.Secret), b2i(h.InsecureSSL), b2i(h.IsActive()), p.ID); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM repo_webhook_events WHERE webhook_id = ?`, p.ID); err != nil {
		return err
	}
	return subscribeRepoWebhook(ctx, tx, p.ID, p.Events)
}

func subscribeRepoWebhook(ctx context.Context, tx *sql.Tx, id int64, events []string) error {
	for place, name := range events {
		if err := exec(ctx, tx, `INSERT INTO repo_webhook_events (webhook_id, place, name) VALUES (?, ?, ?)`, id, place, name); err != nil {
			return err
		}
	}
	return nil
}

// RepoWebhook is one of a repository's own webhooks.
type RepoWebhook struct {
	Webhook
	RepoID int64
	// Events are what it is subscribed to, in the order given
	// (orgdomain.AnyWebhookEvent alone for all).
	Events               []string
	CreatedAt, UpdatedAt time.Time
}

// RepoWebhooks are the repository's own webhooks, active or not, by ID. They are
// whoever's asking: only someone who administers the repository may be shown
// them.
func (r *Reader) RepoWebhooks(ctx context.Context, repoID int64) ([]RepoWebhook, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read repository webhooks: %w", err)
	}
	out, err := queryAll(ctx, db, func(rows *sql.Rows) (RepoWebhook, error) {
		h := RepoWebhook{RepoID: repoID}
		var secret sql.NullString
		var created, updated string
		if err := rows.Scan(&h.ID, &h.URL, &h.ContentType, &secret, &h.InsecureSSL, &h.Active, &created, &updated); err != nil {
			return h, scanErr(err)
		}
		h.Secret = nullable(secret)
		var err error
		if h.CreatedAt, err = projection.ParseTime(created); err != nil {
			return h, scanErr(err)
		}
		h.UpdatedAt, err = projection.ParseTime(updated)
		return h, scanErr(err)
	}, `SELECT id, url, content_type, secret, insecure_ssl, active, created_at, updated_at FROM repo_webhooks WHERE repo_id = ? ORDER BY id`, repoID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Events, err = queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
			var name string
			return name, scanErr(rows.Scan(&name))
		}, `SELECT name FROM repo_webhook_events WHERE webhook_id = ? ORDER BY place`, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RepoWebhook is the repository's webhook with the ID, or ErrNotFound.
func (r *Reader) RepoWebhook(ctx context.Context, repoID, id int64) (RepoWebhook, error) {
	all, err := r.RepoWebhooks(ctx, repoID)
	if err != nil {
		return RepoWebhook{}, err
	}
	for _, h := range all {
		if h.ID == id {
			return h, nil
		}
	}
	return RepoWebhook{}, fmt.Errorf("%w: webhook %d of repository %d", ErrNotFound, id, repoID)
}

// RepoOwnerCredential is whoever owns the repository, as a credential without a
// token: the user, or of an organisation the owner with the lowest ID. It is
// what a payload for the repository's own webhook is read as
// (docs/webhooks.md#payloads), as it reads all of the repository whoever made
// the webhook and whatever has become of them.
func (r *Reader) RepoOwnerCredential(ctx context.Context, repoID int64) (Credential, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Credential{}, fmt.Errorf("read repository owner: %w", err)
	}
	logins, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var login string
		return login, scanErr(rows.Scan(&login))
	}, `SELECT a.login FROM repos r JOIN actors a ON a.id = r.owner_id AND a.kind = 'User' WHERE r.id = ?1
		UNION ALL SELECT login FROM (SELECT a.login FROM repos r
			JOIN memberships m ON m.org_id = r.owner_id AND m.state = 'active' AND m.role = 'admin'
			JOIN actors a ON a.id = m.user_id WHERE r.id = ?1 ORDER BY a.id LIMIT 1)`, repoID)
	if err != nil {
		return Credential{}, err
	}
	if len(logins) != 1 {
		return Credential{}, fmt.Errorf("%w: an owner of repository %d", ErrNotFound, repoID)
	}
	return Credential{Viewer: Viewer(logins[0])}, nil
}
