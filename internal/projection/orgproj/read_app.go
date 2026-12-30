package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

const appColumns = `ap.id, ap.slug, ap.name, ap.description, o.id, o.kind, o.login, ` + legacyOwner + `, d.client_id, d.url, d.public_key,
	d.permissions_told, d.public, ap.created_at, ap.updated_at`

const appFrom = ` FROM apps ap LEFT JOIN actors o ON o.id = ap.owner_id JOIN app_details d ON d.app_id = ap.id`

func (r *Reader) apps(ctx context.Context, cond string, args ...any) ([]App, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read App: %w", err)
	}
	type row struct {
		a    App
		told bool
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (row, error) {
		var x row
		var desc, url, key, client, ownerKind, ownerLogin sql.NullString
		var ownerID sql.NullInt64
		var ownerLegacy sql.NullBool
		var created, updated string
		if err := rows.Scan(&x.a.ID, &x.a.Slug, &x.a.Name, &desc, &ownerID, &ownerKind, &ownerLogin, &ownerLegacy,
			&client, &url, &key, &x.told, &x.a.Public, &created, &updated); err != nil {
			return x, scanErr(err)
		}
		x.a.Description, x.a.URL, x.a.PublicKey = nullable(desc), nullable(url), nullable(key)
		x.a.ClientID = client.String
		x.a.Owner = Actor{ID: ownerID.Int64, Kind: ownerKind.String, Login: ownerLogin.String, Legacy: ownerLegacy.Bool}
		if !ownerID.Valid {
			x.a.Owner, x.a.Events = GitHubOrganization(), builtinEvents(x.a.ID)
		}
		var err error
		if x.a.CreatedAt, err = projection.ParseTime(created); err != nil {
			return x, fmt.Errorf("%w: App created_at: %w", projection.ErrDatabase, err)
		}
		if x.a.UpdatedAt, err = projection.ParseTime(updated); err != nil {
			return x, fmt.Errorf("%w: App updated_at: %w", projection.ErrDatabase, err)
		}
		return x, nil
	}, `SELECT `+appColumns+appFrom+` WHERE `+cond+` ORDER BY ap.id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]App, len(rows))
	for i, x := range rows {
		if x.told {
			if x.a.Permissions, err = levels(ctx, db, `SELECT name, level FROM app_permissions WHERE app_id = ? ORDER BY name`, x.a.ID); err != nil {
				return nil, err
			}
		}
		if x.a.Events == nil {
			if x.a.Events, err = webhookEvents(ctx, db, x.a.ID, x.a.Permissions); err != nil {
				return nil, err
			}
		}
		out[i] = x.a
	}
	return out, nil
}

// AppBySlug is the App with the slug, or ErrNotFound.
func (r *Reader) AppBySlug(ctx context.Context, slug string) (App, error) {
	apps, err := r.apps(ctx, `ap.slug_key = ?`, key(slug))
	if err != nil {
		return App{}, err
	}
	if len(apps) == 0 {
		return App{}, fmt.Errorf("%w: App %q", ErrNotFound, slug)
	}
	return apps[0], nil
}

// AppByID is the App with the database ID (its bot's account ID), or
// ErrNotFound: what a check run or suite shows as its app (card 140).
func (r *Reader) AppByID(ctx context.Context, id int64) (App, error) {
	apps, err := r.apps(ctx, `ap.id = ?`, id)
	if err != nil {
		return App{}, err
	}
	if len(apps) == 0 {
		return App{}, fmt.Errorf("%w: App %d", ErrNotFound, id)
	}
	return apps[0], nil
}

// AppByIssuer is the App a JWT's iss names: its ID, or its client ID
// (GitHub takes either), or ErrNotFound.
func (r *Reader) AppByIssuer(ctx context.Context, iss string) (App, error) {
	cond, arg := `d.client_id = ?`, any(iss)
	if id, err := strconv.ParseInt(iss, 10, 64); err == nil {
		cond, arg = `ap.id = ?`, id
	}
	apps, err := r.apps(ctx, cond, arg)
	if err != nil {
		return App{}, err
	}
	if len(apps) == 0 {
		return App{}, fmt.Errorf("%w: App %q", ErrNotFound, iss)
	}
	return apps[0], nil
}

func (r *Reader) installations(ctx context.Context, cond string, args ...any) ([]Installation, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read installation: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (Installation, error) {
		var in Installation
		var created, updated string
		var suspended, byKind, byLogin sql.NullString
		var byID sql.NullInt64
		var byLegacy sql.NullBool
		a, err := scanAccount(rows.Scan, &in.ID, &in.AppID, &in.AppSlug, &in.ClientID, &in.Selection, &created, &updated,
			&suspended, &byID, &byKind, &byLogin, &byLegacy)
		if err != nil {
			return in, err
		}
		in.Account = a
		if in.CreatedAt, err = projection.ParseTime(created); err != nil {
			return in, fmt.Errorf("%w: installation created_at: %w", projection.ErrDatabase, err)
		}
		if in.UpdatedAt, err = projection.ParseTime(updated); err != nil {
			return in, fmt.Errorf("%w: installation updated_at: %w", projection.ErrDatabase, err)
		}
		if suspended.Valid {
			at, err := projection.ParseTime(suspended.String)
			if err != nil {
				return in, fmt.Errorf("%w: installation suspended_at: %w", projection.ErrDatabase, err)
			}
			in.Suspension = &Suspension{At: at, By: Actor{ID: byID.Int64, Kind: byKind.String, Login: byLogin.String, Legacy: byLegacy.Bool}}
		}
		return in, nil
	}, `SELECT `+accountColumns+`, i.id, ap.id, ap.slug, d.client_id, i.selection, i.created_at, i.updated_at,
			i.suspended_at, o.id, o.kind, o.login, `+legacyOwner+`
		FROM installations i JOIN apps ap ON ap.id = i.app_id JOIN app_details d ON d.app_id = ap.id
		JOIN actors a ON a.id = i.org_id LEFT JOIN actors o ON o.id = i.suspended_by
		WHERE `+cond+` ORDER BY i.id`, args...)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].Permissions, err = levels(ctx, db,
			`SELECT name, level FROM installation_permissions WHERE installation_id = ? ORDER BY name`, rows[i].ID); err != nil {
			return nil, err
		}
		if rows[i].Events, err = webhookEvents(ctx, db, rows[i].AppID, rows[i].Permissions); err != nil {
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
func SelectedRepos(db projection.DB, installation int64) []string {
	return projection.All(db, func(r *sql.Rows) (name string, err error) {
		return name, scanErr(r.Scan(&name))
	}, `SELECT r.name FROM installation_repos i JOIN repos r ON r.id = i.repo_id WHERE i.installation_id = ? ORDER BY r.id`, installation)
}

// InstallationRepoIDs maps the names of repositories of the installation's
// organisation to their IDs, for narrowing a token; a name not there is
// absent.
func (r *Reader) InstallationRepoIDs(ctx context.Context, installation int64) (map[string]int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read installation: %w", err)
	}
	type nr struct {
		name string
		id   int64
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (nr, error) {
		var x nr
		return x, scanErr(rows.Scan(&x.name, &x.id))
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
