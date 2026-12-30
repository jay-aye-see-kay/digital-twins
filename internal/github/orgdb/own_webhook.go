package orgdb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

const tblOwnWebhooks table = "own_webhooks"

// ownWebhookFeature is the webhooks a repository or an organisation has of its own
// (cards 251 and 263, docs/webhooks.md#a-repositorys-own-webhooks).
func ownWebhookFeature() feature {
	const means = "what updated_at means"
	return feature{
		tables: ownWebhookTables(),
		writes: []change{
			{statedb.Checked(checkHook(func(p orgdomain.RepoWebhookCreated) hookWrite {
				return hookWrite{repo: p.Repo, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(tx statedb.Tx, w write.Write, p orgdomain.RepoWebhookCreated) {
				insertOwnWebhook(tx, w, orgdomain.RepoWebhookID(w.Seq), p.Webhook, p.Events,
					`id, NULL FROM repos WHERE full_name_key = ?`, p.Repo)
			}), none("no document says a webhook moves its repository's updated_at")},
			{statedb.Checked(checkHook(func(p orgdomain.RepoWebhookEdited) hookWrite {
				return hookWrite{repo: p.Repo, id: &p.ID, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(tx statedb.Tx, _ write.Write, p orgdomain.RepoWebhookEdited) {
				updateOwnWebhook(tx, p.ID, p.Webhook, p.Events)
			}), on("the webhook", means, func(p orgdomain.RepoWebhookEdited) bump {
				return bump{tblOwnWebhooks, idColumn, p.ID}
			})},
			{statedb.Checked(checkHook(func(p orgdomain.RepoWebhookDeleted) hookWrite { return hookWrite{repo: p.Repo, id: &p.ID} }), func(tx statedb.Tx, _ write.Write, p orgdomain.RepoWebhookDeleted) {
				deleteOwnWebhook(tx, p.ID)
			}), none("the webhook is gone")},
			{statedb.Checked(checkHook(func(p orgdomain.OrgWebhookCreated) hookWrite {
				return hookWrite{org: p.Org, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(tx statedb.Tx, w write.Write, p orgdomain.OrgWebhookCreated) {
				insertOwnWebhook(tx, w, orgdomain.OrgWebhookID(w.Seq), p.Webhook, p.Events,
					`NULL, id FROM actors WHERE login_key = ?`, p.Org)
			}), none("no document says a webhook moves its organisation's updated_at")},
			{statedb.Checked(checkHook(func(p orgdomain.OrgWebhookEdited) hookWrite {
				return hookWrite{org: p.Org, id: &p.ID, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(tx statedb.Tx, _ write.Write, p orgdomain.OrgWebhookEdited) {
				updateOwnWebhook(tx, p.ID, p.Webhook, p.Events)
			}), on("the webhook", means, func(p orgdomain.OrgWebhookEdited) bump {
				return bump{tblOwnWebhooks, idColumn, p.ID}
			})},
			{statedb.Checked(checkHook(func(p orgdomain.OrgWebhookDeleted) hookWrite { return hookWrite{org: p.Org, id: &p.ID} }), func(tx statedb.Tx, _ write.Write, p orgdomain.OrgWebhookDeleted) {
				deleteOwnWebhook(tx, p.ID)
			}), none("the webhook is gone")},
			// The deliveries these cause are the webhook outbox's.
			{statedb.Checked(checkHook(func(p orgdomain.RepoWebhookPinged) hookWrite { return hookWrite{repo: p.Repo, id: &p.ID} }), nil), none("a ping changes nothing")},
			{statedb.Checked(checkHook(func(p orgdomain.RepoWebhookTested) hookWrite { return hookWrite{repo: p.Repo, id: &p.ID} }), nil), none("a test changes nothing")},
			{statedb.Checked(checkHook(func(p orgdomain.RepoWebhookRedeliveryRequested) hookWrite {
				return hookWrite{repo: p.Repo, id: &p.ID, delivery: &p.Delivery}
			}), nil), none("a redelivery changes nothing")},
			{statedb.Checked(checkHook(func(p orgdomain.OrgWebhookPinged) hookWrite { return hookWrite{org: p.Org, id: &p.ID} }), nil), none("a ping changes nothing")},
			{statedb.Checked(checkHook(func(p orgdomain.OrgWebhookRedeliveryRequested) hookWrite {
				return hookWrite{org: p.Org, id: &p.ID, delivery: &p.Delivery}
			}), nil), none("a redelivery changes nothing")},
		},
	}
}

// hookWrite is what a write about a repository's or an organisation's own webhooks says.
type hookWrite struct {
	// repo or org is whose they are, and id which, nil for a new one.
	repo, org string
	id        *int64
	// to is what it is to be, and delivery the one of its to send again, nil for a write that
	// says nothing of it.
	to       *orgdomain.OwnWebhook
	delivery *int64
}

// checkHook refuses a write about own webhooks, by what its type says of them.
func checkHook[P write.Payload](says func(p P) hookWrite) func(statedb.DB, write.Write, P) error {
	return func(db statedb.DB, w write.Write, p P) error { return says(p).check(db, w) }
}

func (w hookWrite) check(db statedb.DB, wr write.Write) error {
	where, owner, name, err := w.writable(db, wr)
	if err != nil {
		return err
	}
	all, err := ownWebhooks(db.Context(), db, where, owner)
	if err != nil {
		return err
	}
	if w.id != nil && !slices.ContainsFunc(all, func(h OwnWebhook) bool { return h.ID == *w.id }) {
		return fmt.Errorf("%w: webhook %d of %s", write.ErrReference, *w.id, name)
	}
	if w.delivery != nil {
		return orgdomain.CausedBefore(*w.delivery, wr)
	}
	if w.to == nil {
		return nil
	}
	var others []orgdomain.OwnWebhook
	for _, h := range all {
		if w.id == nil || h.ID != *w.id {
			others = append(others, h.told())
		}
	}
	return w.to.Check(w.org != "", others)
}

// writable refuses who may not write whoever's webhooks: a repository's are for a person who
// administers it, and for an App with repository_hooks: write there (believed), and an
// organisation's for an owner (documented) and organization_hooks: write (believed). where and
// owner are the condition of its webhooks.
func (w hookWrite) writable(db statedb.DB, wr write.Write) (where string, owner int64, name string, err error) {
	if w.org != "" {
		o, err := orgSetting(db, wr, w.org, "organization_hooks")
		return `org_id = ?`, o.ID, o.Login, err
	}
	a, err := InRepo(db, wr, w.repo)
	switch {
	case err != nil:
	case a.By.Bot:
		err = a.holds(db, "repository_hooks")
	default:
		err = a.RequireAdmin()
	}
	if err == nil && a.Archived {
		err = fmt.Errorf("%w: %w: %s", write.ErrInvalid, orgdomain.ErrWebhookArchived, a.FullName)
	}
	return `repo_id = ?`, a.ID, a.FullName, err
}

func ownWebhookTables() []string {
	return []string{
		// One of repo_id and org_id is whose it is. secret is NULL for none.
		`CREATE TABLE own_webhooks (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER REFERENCES repos (id) ON DELETE CASCADE,
		org_id INTEGER REFERENCES orgs (actor_id) ON DELETE NO ACTION,
		url TEXT NOT NULL,
		content_type TEXT NOT NULL CHECK (content_type IN ('json', 'form')),
		secret TEXT,
		insecure_ssl INTEGER NOT NULL,
		active INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		CHECK ((repo_id IS NULL) <> (org_id IS NULL))
	) STRICT`,
		`CREATE INDEX own_webhooks_repo ON own_webhooks (repo_id)`,
		`CREATE INDEX own_webhooks_org ON own_webhooks (org_id)`,
		// The events it subscribes to, in the order given, "*" for all.
		`CREATE TABLE own_webhook_events (
		webhook_id INTEGER NOT NULL REFERENCES own_webhooks (id) ON DELETE CASCADE,
		place INTEGER NOT NULL,
		name TEXT NOT NULL,
		PRIMARY KEY (webhook_id, place)
	) STRICT, WITHOUT ROWID`,
	}
}

// insertOwnWebhook writes a new webhook: owner is the end of a SELECT of its
// repo_id and org_id, by the owner's key.
func insertOwnWebhook(tx statedb.Tx, w write.Write, id int64, h orgdomain.Webhook, events []string, owner, name string) {
	tx.Exec(`INSERT INTO own_webhooks (id, url, content_type, secret, insecure_ssl, active, created_at, updated_at, repo_id, org_id)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, `+owner,
		id, h.URL, string(h.ContentType), null(h.Secret), b2i(h.InsecureSSL), b2i(h.IsActive()), ts(w), ts(w), key(name))
	subscribeOwnWebhook(tx, id, events)
}

func updateOwnWebhook(tx statedb.Tx, id int64, h orgdomain.Webhook, events []string) {
	tx.Exec(`UPDATE own_webhooks SET url = ?, content_type = ?, secret = ?, insecure_ssl = ?, active = ? WHERE id = ?`,
		h.URL, string(h.ContentType), null(h.Secret), b2i(h.InsecureSSL), b2i(h.IsActive()), id)
	tx.ExecAll(`DELETE FROM own_webhook_events WHERE webhook_id = ?`, id)
	subscribeOwnWebhook(tx, id, events)
}

func deleteOwnWebhook(tx statedb.Tx, id int64) {
	tx.Exec(`DELETE FROM own_webhooks WHERE id = ?`, id)
}

func subscribeOwnWebhook(tx statedb.Tx, id int64, events []string) {
	for place, name := range events {
		tx.ExecAll(`INSERT INTO own_webhook_events (webhook_id, place, name) VALUES (?, ?, ?)`, id, place, name)
	}
}

// OwnWebhook is a webhook of a repository's or an organisation's own.
type OwnWebhook struct {
	Webhook
	// RepoID or OrgID is whose it is, and the other 0.
	RepoID, OrgID int64
	// Events are what it is subscribed to, in the order given
	// (orgdomain.AnyWebhookEvent alone for all).
	Events               []string
	CreatedAt, UpdatedAt time.Time
}

// told is the webhook as somebody told it.
func (h OwnWebhook) told() orgdomain.OwnWebhook {
	to := orgdomain.OwnWebhook{URL: h.URL, ContentType: h.ContentType, InsecureSSL: h.InsecureSSL, Events: h.Events}
	if h.Secret != nil {
		to.Secret = *h.Secret
	}
	return to
}

// RepoWebhooks are the repository's own webhooks, active or not, by ID. They are
// whoever's asking: only someone who administers the repository may be shown
// them.
func (r *Reader) RepoWebhooks(ctx context.Context, repoID int64) ([]OwnWebhook, error) {
	return r.ownWebhooks(ctx, `repo_id = ?`, repoID)
}

// OrgWebhooks are the organisation's own webhooks, active or not, by ID,
// whoever's asking: only an owner may be shown them.
func (r *Reader) OrgWebhooks(ctx context.Context, orgID int64) ([]OwnWebhook, error) {
	return r.ownWebhooks(ctx, `org_id = ?`, orgID)
}

// OrgWebhooksOver are the own webhooks of the organisation the repository is in,
// none for a user's repository.
func (r *Reader) OrgWebhooksOver(ctx context.Context, repoID int64) ([]OwnWebhook, error) {
	return r.ownWebhooks(ctx, `org_id = (SELECT owner_id FROM repos WHERE id = ?)`, repoID)
}

// OrgWebhooksOf are the own webhooks of the organisation with the login, none for
// a user.
func (r *Reader) OrgWebhooksOf(ctx context.Context, login string) ([]OwnWebhook, error) {
	return r.ownWebhooks(ctx, `org_id = (SELECT id FROM actors WHERE login_key = ?)`, key(login))
}

func (r *Reader) ownWebhooks(ctx context.Context, where string, arg any) ([]OwnWebhook, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read own webhooks: %w", err)
	}
	return ownWebhooks(ctx, db, where, arg)
}

func ownWebhooks(ctx context.Context, db statedb.Querier, where string, arg any) ([]OwnWebhook, error) {
	out, err := queryAll(ctx, db, func(rows *sql.Rows) (OwnWebhook, error) {
		var h OwnWebhook
		var repo, org sql.NullInt64
		var secret sql.NullString
		var created, updated string
		if err := rows.Scan(&h.ID, &repo, &org, &h.URL, &h.ContentType, &secret, &h.InsecureSSL, &h.Active, &created, &updated); err != nil {
			return h, err
		}
		h.RepoID, h.OrgID, h.Secret = repo.Int64, org.Int64, nullable(secret)
		var err error
		if h.CreatedAt, err = statedb.ParseTime(created); err != nil {
			return h, err
		}
		h.UpdatedAt, err = statedb.ParseTime(updated)
		return h, err
	}, `SELECT id, repo_id, org_id, url, content_type, secret, insecure_ssl, active, created_at, updated_at FROM own_webhooks WHERE `+where+` ORDER BY id`, arg)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Events, err = queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
			var name string
			return name, rows.Scan(&name)
		}, `SELECT name FROM own_webhook_events WHERE webhook_id = ? ORDER BY place`, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RepoWebhook is the repository's webhook with the ID, or ErrNotFound.
func (r *Reader) RepoWebhook(ctx context.Context, repoID, id int64) (OwnWebhook, error) {
	return withID(id)(r.RepoWebhooks(ctx, repoID))
}

// OrgWebhook is the organisation's webhook with the ID, or ErrNotFound.
func (r *Reader) OrgWebhook(ctx context.Context, orgID, id int64) (OwnWebhook, error) {
	return withID(id)(r.OrgWebhooks(ctx, orgID))
}

func withID(id int64) func([]OwnWebhook, error) (OwnWebhook, error) {
	return func(all []OwnWebhook, err error) (OwnWebhook, error) {
		if err != nil {
			return OwnWebhook{}, err
		}
		if i := slices.IndexFunc(all, func(h OwnWebhook) bool { return h.ID == id }); i >= 0 {
			return all[i], nil
		}
		return OwnWebhook{}, fmt.Errorf("%w: webhook %d", ErrNotFound, id)
	}
}

// RepoOwnerCredential is whoever owns the repository, as a credential without a
// token: the user, or of an organisation the owner with the lowest ID. It is
// what a payload for the repository's own webhook is read as
// (docs/webhooks.md#payloads), as it reads all of the repository whoever made
// the webhook and whatever has become of them.
func (r *Reader) RepoOwnerCredential(ctx context.Context, repoID int64) (Credential, error) {
	return r.ownerCredential(ctx, `(SELECT owner_id FROM repos WHERE id = ?1)`, repoID)
}

// OrgOwnerCredential is the organisation's owner with the lowest ID, likewise:
// what a payload for its own webhook is read as.
func (r *Reader) OrgOwnerCredential(ctx context.Context, orgID int64) (Credential, error) {
	return r.ownerCredential(ctx, `?1`, orgID)
}

// ownerCredential is the user, or the organisation's owner with the lowest ID.
// account is the SQL of its ID, from arg.
func (r *Reader) ownerCredential(ctx context.Context, account string, arg int64) (Credential, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Credential{}, fmt.Errorf("read owner: %w", err)
	}
	logins, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var login string
		return login, rows.Scan(&login)
	}, `SELECT login FROM actors WHERE id = `+account+` AND kind = 'User'
		UNION ALL SELECT login FROM (SELECT a.login FROM memberships m
			JOIN actors a ON a.id = m.user_id
			WHERE m.org_id = `+account+` AND m.state = 'active' AND m.role = 'admin' ORDER BY a.id LIMIT 1)`, arg)
	if err != nil {
		return Credential{}, err
	}
	if len(logins) != 1 {
		return Credential{}, fmt.Errorf("%w: an owner, by %d", ErrNotFound, arg)
	}
	return Credential{Viewer: Viewer(logins[0])}, nil
}
