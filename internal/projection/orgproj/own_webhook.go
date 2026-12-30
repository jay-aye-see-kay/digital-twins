package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

const tblOwnWebhooks table = "own_webhooks"

// ownWebhookFeature is the webhooks a repository or an organisation has of its own
// (cards 251 and 263, docs/webhooks.md#a-repositorys-own-webhooks).
func ownWebhookFeature() feature {
	return feature{
		Name:   "own webhooks",
		Tables: ownWebhookTables(),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeRepoWebhookCreated: projection.Checked(checkHook(func(p orgdomain.RepoWebhookCreated) hookWrite {
				return hookWrite{repo: p.Repo, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.RepoWebhookCreated) error {
				return insertOwnWebhook(ctx, tx, ev, orgdomain.RepoWebhookID(ev.Seq), p.Webhook, p.Events,
					`id, NULL FROM repos WHERE full_name_key = ?`, p.Repo)
			}),
			orgdomain.TypeRepoWebhookEdited: projection.Checked(checkHook(func(p orgdomain.RepoWebhookEdited) hookWrite {
				return hookWrite{repo: p.Repo, id: &p.ID, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.RepoWebhookEdited) error {
				return updateOwnWebhook(ctx, tx, p.ID, p.Webhook, p.Events)
			}),
			orgdomain.TypeRepoWebhookDeleted: projection.Checked(checkHook(func(p orgdomain.RepoWebhookDeleted) hookWrite { return hookWrite{repo: p.Repo, id: &p.ID} }), func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.RepoWebhookDeleted) error {
				return deleteOwnWebhook(ctx, tx, p.ID)
			}),
			orgdomain.TypeOrgWebhookCreated: projection.Checked(checkHook(func(p orgdomain.OrgWebhookCreated) hookWrite {
				return hookWrite{org: p.Org, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.OrgWebhookCreated) error {
				return insertOwnWebhook(ctx, tx, ev, orgdomain.OrgWebhookID(ev.Seq), p.Webhook, p.Events,
					`NULL, id FROM actors WHERE login_key = ?`, p.Org)
			}),
			orgdomain.TypeOrgWebhookEdited: projection.Checked(checkHook(func(p orgdomain.OrgWebhookEdited) hookWrite {
				return hookWrite{org: p.Org, id: &p.ID, to: &orgdomain.OwnWebhook{Webhook: p.Webhook, Events: p.Events}}
			}), func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.OrgWebhookEdited) error {
				return updateOwnWebhook(ctx, tx, p.ID, p.Webhook, p.Events)
			}),
			orgdomain.TypeOrgWebhookDeleted: projection.Checked(checkHook(func(p orgdomain.OrgWebhookDeleted) hookWrite { return hookWrite{org: p.Org, id: &p.ID} }), func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.OrgWebhookDeleted) error {
				return deleteOwnWebhook(ctx, tx, p.ID)
			}),
			// The deliveries these cause are the webhook outbox's.
			orgdomain.TypeRepoWebhookPinged: projection.Checked(checkHook(func(p orgdomain.RepoWebhookPinged) hookWrite { return hookWrite{repo: p.Repo, id: &p.ID} }), changesNothing[orgdomain.RepoWebhookPinged]),
			orgdomain.TypeRepoWebhookTested: projection.Checked(checkHook(func(p orgdomain.RepoWebhookTested) hookWrite { return hookWrite{repo: p.Repo, id: &p.ID} }), changesNothing[orgdomain.RepoWebhookTested]),
			orgdomain.TypeRepoWebhookRedeliveryRequested: projection.Checked(checkHook(func(p orgdomain.RepoWebhookRedeliveryRequested) hookWrite {
				return hookWrite{repo: p.Repo, id: &p.ID, delivery: &p.Delivery}
			}), changesNothing[orgdomain.RepoWebhookRedeliveryRequested]),
			orgdomain.TypeOrgWebhookPinged: projection.Checked(checkHook(func(p orgdomain.OrgWebhookPinged) hookWrite { return hookWrite{org: p.Org, id: &p.ID} }), changesNothing[orgdomain.OrgWebhookPinged]),
			orgdomain.TypeOrgWebhookRedeliveryRequested: projection.Checked(checkHook(func(p orgdomain.OrgWebhookRedeliveryRequested) hookWrite {
				return hookWrite{org: p.Org, id: &p.ID, delivery: &p.Delivery}
			}), changesNothing[orgdomain.OrgWebhookRedeliveryRequested]),
		},
		Bumps: ownWebhookBumps(),
	}
}

func ownWebhookBumps() map[eventlog.Type]rule {
	const means = "what updated_at means"
	return map[eventlog.Type]rule{
		orgdomain.TypeRepoWebhookCreated: none("no document says a webhook moves its repository's updated_at"),
		orgdomain.TypeRepoWebhookEdited: on("the webhook", means, func(p orgdomain.RepoWebhookEdited) bump {
			return bump{tblOwnWebhooks, idColumn, p.ID}
		}),
		orgdomain.TypeRepoWebhookDeleted:             none("the webhook is gone"),
		orgdomain.TypeRepoWebhookPinged:              none("a ping changes nothing"),
		orgdomain.TypeRepoWebhookTested:              none("a test changes nothing"),
		orgdomain.TypeRepoWebhookRedeliveryRequested: none("a redelivery changes nothing"),
		orgdomain.TypeOrgWebhookCreated:              none("no document says a webhook moves its organisation's updated_at"),
		orgdomain.TypeOrgWebhookEdited: on("the webhook", means, func(p orgdomain.OrgWebhookEdited) bump {
			return bump{tblOwnWebhooks, idColumn, p.ID}
		}),
		orgdomain.TypeOrgWebhookDeleted:             none("the webhook is gone"),
		orgdomain.TypeOrgWebhookPinged:              none("a ping changes nothing"),
		orgdomain.TypeOrgWebhookRedeliveryRequested: none("a redelivery changes nothing"),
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
func checkHook[P eventlog.Payload](says func(p P) hookWrite) func(projection.DB, eventlog.Event, P) error {
	return func(db projection.DB, ev eventlog.Event, p P) error { return says(p).check(db, ev) }
}

func (w hookWrite) check(db projection.DB, ev eventlog.Event) error {
	where, owner, name, err := w.writable(db, ev)
	if err != nil {
		return err
	}
	all, err := ownWebhooks(db.Context(), db, where, owner)
	if err != nil {
		return err
	}
	if w.id != nil && !slices.ContainsFunc(all, func(h OwnWebhook) bool { return h.ID == *w.id }) {
		return fmt.Errorf("%w: webhook %d of %s", eventlog.ErrReference, *w.id, name)
	}
	if w.delivery != nil {
		return orgdomain.CausedBefore(*w.delivery, ev)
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
func (w hookWrite) writable(db projection.DB, ev eventlog.Event) (where string, owner int64, name string, err error) {
	if w.org != "" {
		o, err := orgSetting(db, ev, w.org, "organization_hooks")
		return `org_id = ?`, o.ID, o.Login, err
	}
	a, err := InRepo(db, ev, w.repo)
	switch {
	case err != nil:
	case a.By.Bot:
		err = a.holds(db, "repository_hooks")
	default:
		err = a.RequireAdmin()
	}
	if err == nil && a.Archived {
		err = fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, orgdomain.ErrWebhookArchived, a.FullName)
	}
	return `repo_id = ?`, a.ID, a.FullName, err
}

func changesNothing[P eventlog.Payload](context.Context, projection.Tx, eventlog.Event, P) error {
	return nil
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
func insertOwnWebhook(ctx context.Context, tx projection.Tx, ev eventlog.Event, id int64, h orgdomain.Webhook, events []string, owner, name string) error {
	if err := execOne(ctx, tx, `INSERT INTO own_webhooks (id, url, content_type, secret, insecure_ssl, active, created_at, updated_at, repo_id, org_id)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, `+owner,
		id, h.URL, string(h.ContentType), null(h.Secret), b2i(h.InsecureSSL), b2i(h.IsActive()), ts(ev), ts(ev), key(name)); err != nil {
		return err
	}
	return subscribeOwnWebhook(ctx, tx, id, events)
}

func updateOwnWebhook(ctx context.Context, tx projection.Tx, id int64, h orgdomain.Webhook, events []string) error {
	if err := execOne(ctx, tx, `UPDATE own_webhooks SET url = ?, content_type = ?, secret = ?, insecure_ssl = ?, active = ? WHERE id = ?`,
		h.URL, string(h.ContentType), null(h.Secret), b2i(h.InsecureSSL), b2i(h.IsActive()), id); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM own_webhook_events WHERE webhook_id = ?`, id); err != nil {
		return err
	}
	return subscribeOwnWebhook(ctx, tx, id, events)
}

func deleteOwnWebhook(ctx context.Context, tx projection.Tx, id int64) error {
	return execOne(ctx, tx, `DELETE FROM own_webhooks WHERE id = ?`, id)
}

func subscribeOwnWebhook(ctx context.Context, tx projection.Tx, id int64, events []string) error {
	for place, name := range events {
		if err := exec(ctx, tx, `INSERT INTO own_webhook_events (webhook_id, place, name) VALUES (?, ?, ?)`, id, place, name); err != nil {
			return err
		}
	}
	return nil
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

func ownWebhooks(ctx context.Context, db projection.Querier, where string, arg any) ([]OwnWebhook, error) {
	out, err := queryAll(ctx, db, func(rows *sql.Rows) (OwnWebhook, error) {
		var h OwnWebhook
		var repo, org sql.NullInt64
		var secret sql.NullString
		var created, updated string
		if err := rows.Scan(&h.ID, &repo, &org, &h.URL, &h.ContentType, &secret, &h.InsecureSSL, &h.Active, &created, &updated); err != nil {
			return h, scanErr(err)
		}
		h.RepoID, h.OrgID, h.Secret = repo.Int64, org.Int64, nullable(secret)
		var err error
		if h.CreatedAt, err = projection.ParseTime(created); err != nil {
			return h, scanErr(err)
		}
		h.UpdatedAt, err = projection.ParseTime(updated)
		return h, scanErr(err)
	}, `SELECT id, repo_id, org_id, url, content_type, secret, insecure_ssl, active, created_at, updated_at FROM own_webhooks WHERE `+where+` ORDER BY id`, arg)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Events, err = queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
			var name string
			return name, scanErr(rows.Scan(&name))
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
		return login, scanErr(rows.Scan(&login))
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
