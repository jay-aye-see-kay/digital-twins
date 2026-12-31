package orgdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// App is a GitHub App as the API shows it (card 081).
type App struct {
	ID          int64
	Slug, Name  string
	Description *string
	// Owner is the user or organisation that owns it.
	Owner Actor
	// ClientID is "" for a built-in App whose client ID the twin doesn't
	// know (GitHub Actions'), which the APIs leave out or refuse.
	ClientID string
	// URL is its homepage, nil if not told.
	URL *string
	// PublicKey is the PEM of its JWT key, nil if it has none.
	PublicKey *string
	// Permissions are what it asks of an installation; nil if not told.
	Permissions map[string]string
	// Public is true for a public App: anyone sees it, and any
	// organisation may install it.
	Public bool
	// Events are the webhook events it gets, subscribed and automatic
	// (app_webhook.go), or a built-in App's published ones (builtin_app.go).
	// Never nil.
	Events               []string
	CreatedAt, UpdatedAt time.Time
}

// Installation is an App's installation on an organisation.
type Installation struct {
	ID                int64
	AppID             int64
	AppSlug, ClientID string
	Account           Account
	Selection         string
	Permissions       map[string]string
	// Events are the webhook events the App gets here: App.Events, by the
	// permissions this installation holds. Never nil.
	Events               []string
	CreatedAt, UpdatedAt time.Time
	// Suspension is nil for an installation that isn't suspended.
	Suspension *Suspension
}

// Suspension is when an installation was suspended, and by whom: an owner of
// the organisation, or the App's bot for the App itself.
type Suspension struct {
	At time.Time
	By Actor
}

const appColumns = `ap.id, ap.slug, ap.name, ap.description, ` + noActor + `, COALESCE(d.client_id, ''), d.url, d.public_key,
	d.permissions_told, d.public, ap.created_at, ap.updated_at`

// noActor is an actor joined as o, or for none the zero Actor.
const noActor = `COALESCE(o.id, 0), COALESCE(o.kind, ''), COALESCE(o.login, ''), COALESCE(` + legacyOwner + `, 0)`

const appFrom = ` FROM apps ap LEFT JOIN actors o ON o.id = ap.owner_id JOIN app_details d ON d.app_id = ap.id`

func (r *Reader) apps(ctx context.Context, cond string, args ...any) ([]App, error) {
	type row struct {
		a    App
		told bool
	}
	rows, err := queryAll(ctx, r.db, func(rows *sql.Rows) (row, error) {
		var x row
		err := rows.Scan(&x.a.ID, &x.a.Slug, &x.a.Name, &x.a.Description, &x.a.Owner.ID, &x.a.Owner.Kind, &x.a.Owner.Login, &x.a.Owner.Legacy,
			&x.a.ClientID, &x.a.URL, &x.a.PublicKey, &x.told, &x.a.Public, statedb.ScanTime(&x.a.CreatedAt), statedb.ScanTime(&x.a.UpdatedAt))
		return x, err
	}, `SELECT `+appColumns+appFrom+` WHERE `+cond+` ORDER BY ap.id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]App, len(rows))
	for i, x := range rows {
		if x.told {
			if x.a.Permissions, err = levels(ctx, r.db, `SELECT name, level FROM app_permissions WHERE app_id = ? ORDER BY name`, x.a.ID); err != nil {
				return nil, err
			}
		}
		if x.a.Owner.ID == 0 { // a built-in App's
			x.a.Owner, x.a.Events = GitHubOrganization(), builtinEvents(x.a.ID)
		} else if x.a.Events, err = webhookEvents(ctx, r.db, x.a.ID, x.a.Permissions); err != nil {
			return nil, err
		}
		out[i] = x.a
	}
	return out, nil
}

// app is the one App that cond is of, or ErrNotFound, which says what.
func (r *Reader) app(ctx context.Context, what, cond string, args ...any) (App, error) {
	apps, err := r.apps(ctx, cond, args...)
	if err != nil {
		return App{}, err
	}
	if len(apps) == 0 {
		return App{}, fmt.Errorf("%w: App %s", ErrNotFound, what)
	}
	return apps[0], nil
}

// AppBySlug is the App with the slug, or ErrNotFound.
func (r *Reader) AppBySlug(ctx context.Context, slug string) (App, error) {
	return r.app(ctx, strconv.Quote(slug), `ap.slug_key = ?`, key(slug))
}

// AppByID is the App with the database ID (its bot's account ID), or
// ErrNotFound: what a check run or suite shows as its app (card 140).
func (r *Reader) AppByID(ctx context.Context, id int64) (App, error) {
	return r.app(ctx, strconv.FormatInt(id, 10), `ap.id = ?`, id)
}

// AppByIssuer is the App a JWT's iss names: its ID, or its client ID
// (GitHub takes either), or ErrNotFound.
func (r *Reader) AppByIssuer(ctx context.Context, iss string) (App, error) {
	if id, err := strconv.ParseInt(iss, 10, 64); err == nil {
		return r.AppByID(ctx, id)
	}
	return r.app(ctx, strconv.Quote(iss), `d.client_id = ?`, iss)
}

func (r *Reader) installations(ctx context.Context, cond string, args ...any) ([]Installation, error) {
	rows, err := queryAll(ctx, r.db, func(rows *sql.Rows) (Installation, error) {
		var in Installation
		var suspended *time.Time
		var by Actor
		a, err := scanAccountAnd(rows.Scan, &in.ID, &in.AppID, &in.AppSlug, &in.ClientID, &in.Selection, statedb.ScanTime(&in.CreatedAt), statedb.ScanTime(&in.UpdatedAt),
			statedb.ScanTimeOrNil(&suspended), &by.ID, &by.Kind, &by.Login, &by.Legacy)
		in.Account = a
		if suspended != nil {
			in.Suspension = &Suspension{At: *suspended, By: by}
		}
		return in, err
	}, `SELECT `+accountColumns+`, i.id, ap.id, ap.slug, COALESCE(d.client_id, ''), i.selection, i.created_at, i.updated_at,
			i.suspended_at, `+noActor+`
		FROM installations i JOIN apps ap ON ap.id = i.app_id JOIN app_details d ON d.app_id = ap.id
		JOIN actors a ON a.id = i.org_id LEFT JOIN actors o ON o.id = i.suspended_by
		WHERE `+cond+` ORDER BY i.id`, args...)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].Permissions, err = levels(ctx, r.db,
			`SELECT name, level FROM installation_permissions WHERE installation_id = ? ORDER BY name`, rows[i].ID); err != nil {
			return nil, err
		}
		if rows[i].Events, err = webhookEvents(ctx, r.db, rows[i].AppID, rows[i].Permissions); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// AppInstallations are the App's installations, by ID.
func (r *Reader) AppInstallations(ctx context.Context, slug string) ([]Installation, error) {
	return r.installations(ctx, `ap.slug_key = ?`, key(slug))
}

// AppInstallation is the App's installation with the ID, or ErrNotFound.
func (r *Reader) AppInstallation(ctx context.Context, slug string, id int64) (Installation, error) {
	return one(r.installations(ctx, `ap.slug_key = ? AND i.id = ?`, key(slug), id))
}

// AppInstallationOn is the App's installation on an account (by login), or
// ErrNotFound. The twin installs Apps on organisations only.
func (r *Reader) AppInstallationOn(ctx context.Context, slug, account string) (Installation, error) {
	return one(r.installations(ctx, `ap.slug_key = ? AND a.login_key = ?`, key(slug), key(account)))
}

// AppInstallationFor is the App's installation that covers the repository
// "owner/name", or ErrNotFound.
func (r *Reader) AppInstallationFor(ctx context.Context, slug, fullName string) (Installation, error) {
	return one(r.installations(ctx, `ap.slug_key = ? AND EXISTS (SELECT 1 FROM repos r
		WHERE r.full_name_key = ? AND r.owner_id = i.org_id
			AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = r.id)))`,
		key(slug), key(fullName)))
}

// OrgInstallations are the installations on an organisation, by ID.
func (r *Reader) OrgInstallations(ctx context.Context, org string) ([]Installation, error) {
	return r.installations(ctx, `a.login_key = ?`, key(org))
}

// SelectedRepos are the names, without their owner, of the repositories selected for an
// installation.
func SelectedRepos(db statedb.DB, installation int64) []string {
	return statedb.All(db, statedb.Column[string], `SELECT r.name FROM installation_repos i JOIN repos r ON r.id = i.repo_id WHERE i.installation_id = ? ORDER BY r.id`, installation)
}

// InstallationRepoIDs maps the names of repositories of the installation's
// organisation to their IDs, for narrowing a token; a name not there is
// absent.
func (r *Reader) InstallationRepoIDs(ctx context.Context, installation int64) (map[string]int64, error) {
	type nr struct {
		name string
		id   int64
	}
	rows, err := queryAll(ctx, r.db, func(rows *sql.Rows) (nr, error) {
		var x nr
		return x, rows.Scan(&x.name, &x.id)
	}, `SELECT r.name, r.id FROM repos r JOIN installations i ON i.org_id = r.owner_id WHERE i.id = ? ORDER BY r.id`, installation)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, x := range rows {
		out[key(x.name)] = x.id
	}
	return out, nil
}

func one[T any](rows []T, err error) (T, error) {
	var zero T
	if err != nil {
		return zero, err
	}
	if len(rows) == 0 {
		return zero, fmt.Errorf("%w: installation", ErrNotFound)
	}
	return rows[0], nil
}

// SeesApp reports whether the viewer may see the App (GET /apps/{slug},
// GraphQL's node). A private App (the default) installs only on its owner,
// and GitHub hides one from everyone else. Captured (org-apps 025 to 030):
// the App's own installation token, an owner of its organisation and a
// member see an organisation's private App, and an outside collaborator and
// an anonymous caller get 404. Believed: a user's private App is seen by
// that user alone; and anyone sees a public one (GitHub's docs: GET
// /apps/{app_slug} needs no authentication for a public App).
func (r *Reader) SeesApp(ctx context.Context, v Viewer, a App) (bool, error) {
	switch {
	case a.Public:
		return true, nil
	case v == "":
		return false, nil
	case key(string(v)) == key(a.Slug+"[bot]"):
		return true, nil
	case a.Owner.Kind == KindUser:
		return key(string(v)) == key(a.Owner.Login), nil
	}
	o, err := r.Org(ctx, v, a.Owner.Login)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return o.ViewerIsMember || o.ViewerIsOwner, nil
}
