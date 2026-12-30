package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Credential is what a bearer token is: who it acts as, and for a user's
// OAuth token, what it was granted (card 028); for an App's installation
// token, its installation's grant (card 081); for an App's JWT, the App.
type Credential struct {
	Viewer Viewer
	// OAuth is true for a user's token, which has scopes (perhaps none). An
	// App's installation token has permissions instead (Installation), so it
	// has no scopes and no OAuth headers.
	OAuth bool
	// Scopes are the granted scopes, sorted.
	Scopes []string
	// ClientID is the OAuth app that minted the token, if any.
	ClientID string
	// Installation is an installation token's grant; nil for anything else.
	Installation *Grant
	// App is the slug of the App a JWT authenticates as (internal/github/auth
	// sets it, Viewer is then its bot); empty for a token.
	App string
}

// Grant is what an installation access token may reach: its installation,
// and the permissions and repositories it was narrowed to.
type Grant struct {
	// Token is the token itself, which DELETE /installation/token revokes;
	// empty for the installation itself (InstallationCredential).
	Token string
	// Installation is the installation's ID; Org its organisation's login,
	// and App its App's slug. A GitHub Actions job's token has none: Job is the job's
	// check run, 0 for any other token, and Org who owns its repository, maybe a user.
	Installation int64
	Job          int64
	Org, App     string
	// Selection is the installation's repository selection, "all" or
	// "selected".
	Selection string
	// Permissions are the token's: what it was narrowed to, each capped at
	// what the installation holds now (orgdomain.Capped), or the
	// installation's as they are now.
	Permissions map[string]string
	// Installed are the permissions the installation holds now, whatever the
	// token was narrowed to.
	Installed map[string]string
	// Repos are the IDs of the repositories the token was narrowed to; nil if
	// it wasn't, when it reaches every repository the installation does.
	Repos []int64
	// ExpiresAt is when the token stops working; nil if never.
	ExpiresAt *time.Time
	// Suspended says the installation is suspended now, so that the token is
	// good for nothing (internal/github/auth refuses it).
	Suspended bool
}

// Narrowed reports whether the token was narrowed to some repositories.
func (g *Grant) Narrowed() bool { return g != nil && g.Repos != nil }

// Reaches reports whether the token may act on the repository: one of its
// installation's organisation, and one it was narrowed to if it was (a
// token that wasn't narrowed reaches every one its installation does). A
// token is bounded by its own installation's account, though its bot is
// one actor for all its App's installations (security review H2). A nil
// grant (not an installation token) reaches every repository.
//
// It doesn't know which repositories a selected installation covers, so it
// is enough only for a repository already read as the token, which hides a
// private one that isn't covered. A write to a public one asks
// Reader.GrantCovers.
func (g *Grant) Reaches(owner string, repoID int64) bool {
	switch {
	case g == nil:
		return true
	case key(owner) != key(g.Org):
		return false
	case !g.Narrowed():
		return true
	}
	return slices.Contains(g.Repos, repoID)
}

// GrantCovers reports whether the token may write to the repository: one it
// reaches (Grant.Reaches), and one its installation covers now, which for a
// selected installation is only the repositories selected.
func (r *Reader) GrantCovers(ctx context.Context, g *Grant, repo Repo) (bool, error) {
	if !g.Reaches(repo.Owner.Login, repo.ID) {
		return false, nil
	}
	if g == nil || g.Job != 0 || g.Selection != string(orgdomain.SelectionSelected) {
		return true, nil
	}
	in, err := r.AppInstallationFor(ctx, g.App, repo.FullName())
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("the token's installation: %w", err)
	}
	return in.ID == g.Installation, nil
}

type credentialKey struct{}

// WithCredential returns ctx carrying the request's credential, which
// internal/github/auth puts there (auth.WithCredential) and reads take
// their AccessKey from.
func WithCredential(ctx context.Context, c Credential) context.Context {
	return context.WithValue(ctx, credentialKey{}, c)
}

// CredentialFrom is the credential in ctx: the zero one (anonymous) if
// there is none.
func CredentialFrom(ctx context.Context) Credential {
	c, _ := ctx.Value(credentialKey{}).(Credential)
	return c
}

// AccessKey is what a read binds to say who reads (ViewerJoin, and the
// installation checks of member and team reads): the viewer's lowercase
// login, or for a read as the caller with an installation token, the
// token's own key, so it reaches only its installation's account, narrowed
// as it was, with its permissions as they hold now (security review H2, M1
// and M2). A read as anyone else (another viewer, or a bot known by login
// only) reads as that login.
func AccessKey(ctx context.Context, v Viewer) string {
	if g := GrantOf(ctx, v); g != nil {
		if g.Token == "" {
			return "installation " + strconv.FormatInt(g.Installation, 10)
		}
		return "token " + g.Token
	}
	return key(string(v))
}

// GrantOf is the grant of the installation token that a read as the viewer is made with,
// nil for a read as anyone else. AccessKey says which repositories it reaches; what it may
// read of a private one is its permissions' to say.
func GrantOf(ctx context.Context, v Viewer) *Grant {
	if c := CredentialFrom(ctx); c.Installation != nil && key(string(c.Viewer)) == key(string(v)) {
		return c.Installation
	}
	return nil
}

// ViewerForToken is who a bearer token acts as: the holder's login, as the
// Viewer the other reads take. A token nobody issued is ErrNotFound. The
// server maps that to GitHub's 401 "Bad credentials", and an absent token to
// the anonymous Viewer, which is the empty one.
func (r *Reader) ViewerForToken(ctx context.Context, token string) (Viewer, error) {
	c, err := r.CredentialForToken(ctx, token)
	return c.Viewer, err
}

// TokenTaken says whether a token was ever issued with the string, revoked since or not.
func (r *Reader) TokenTaken(ctx context.Context, token string) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read token: %w", err)
	}
	var taken bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tokens WHERE token = ?)`, token).Scan(&taken); err != nil {
		return false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return taken, nil
}

// CredentialForToken is the token's holder and grant, or ErrNotFound for a
// token nobody issued, one revoked, and a bot's token whose installation is
// gone (uninstalled, or never there). An expired token is returned with its
// expiry, and one of a suspended installation as such: the caller has the
// clock, and GitHub's answer.
func (r *Reader) CredentialForToken(ctx context.Context, token string) (Credential, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Credential{}, fmt.Errorf("read token: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (tokenRow, error) {
		var x tokenRow
		var scopes sql.NullString
		if err := rows.Scan(&x.c.Viewer, &x.kind, &scopes, &x.c.ClientID, &x.inst, &x.expires, &x.permsT, &x.reposT,
			&x.org, &x.app, &x.sel, &x.suspended, &x.job, &x.ended); err != nil {
			return x, scanErr(err)
		}
		if scopes.Valid {
			x.c.OAuth = true
			x.c.Scopes = []string{}
			if scopes.String != "" {
				x.c.Scopes = strings.Split(scopes.String, ", ")
			}
		}
		return x, nil
	}, `SELECT a.login, a.kind, t.scopes, t.oauth_client_id, i.id, it.expires_at, it.permissions_told, it.repos_told,
			COALESCE(o.login, (SELECT jo.login FROM installation_token_repos tr JOIN repos r ON r.id = tr.repo_id JOIN actors jo ON jo.id = r.owner_id
				WHERE tr.token = it.token AND it.job_id IS NOT NULL)),
			ap.slug, i.selection, i.suspended_at IS NOT NULL, it.job_id, COALESCE(it.ended, 0)
		FROM tokens t JOIN actors a ON a.id = t.actor_id
		LEFT JOIN installation_tokens it ON it.token = t.token
		LEFT JOIN installations i ON i.id = it.installation_id
		LEFT JOIN actors o ON o.id = i.org_id
		LEFT JOIN apps ap ON ap.id = i.app_id
		WHERE t.token = ? AND NOT EXISTS (SELECT 1 FROM revoked_tokens rt WHERE rt.token = t.token)`, token)
	if err != nil {
		return Credential{}, err
	}
	if len(rows) == 0 {
		return Credential{}, fmt.Errorf("%w: token", ErrNotFound)
	}
	x := rows[0]
	if x.kind != KindBot {
		return x.c, nil
	}
	if x.job.Valid {
		x.c.Installation, err = x.jobGrant(ctx, db, token)
		return x.c, err
	}
	if !x.inst.Valid {
		return Credential{}, fmt.Errorf("%w: the token's installation", ErrNotFound)
	}
	g, err := x.grant(ctx, db, token)
	if err != nil {
		return Credential{}, err
	}
	x.c.Installation = g
	return x.c, nil
}

// Narrowed is what an installation token was narrowed to, as it was told: some of its
// installation's permissions, and the names of some of its repositories. Nil is all.
func Narrowed(db projection.DB, token string) (permissions map[string]*string, repositories []string) {
	var perms, repos bool
	db.Get(`SELECT permissions_told, repos_told FROM installation_tokens WHERE token = ?`, []any{token}, &perms, &repos)
	if perms {
		permissions = map[string]*string{}
		for name, level := range heldLevels(db, `SELECT name, level FROM installation_token_permissions WHERE token = ?`, token) {
			permissions[name] = &level
		}
	}
	if repos {
		repositories = append([]string{}, projection.All(db, func(r *sql.Rows) (name string, err error) { return name, scanErr(r.Scan(&name)) },
			`SELECT r.name FROM installation_token_repos t JOIN repos r ON r.id = t.repo_id WHERE t.token = ? ORDER BY r.id`, token)...)
	}
	return permissions, repositories
}

// tokenRow is a token's row: its holder and, for a bot's, its installation.
type tokenRow struct {
	c       Credential
	kind    string
	inst    sql.NullInt64
	expires sql.NullString
	permsT  sql.NullBool
	reposT  sql.NullBool
	org     sql.NullString
	app     sql.NullString
	sel     sql.NullString
	// suspended is whether the installation is.
	suspended bool
	// job is whose token it is, for a GitHub Actions job's, and ended whether that is over.
	job   sql.NullInt64
	ended bool
}

// grant is a bot's token's grant: its installation, expiry, and the
// permissions and repositories it was narrowed to, or the installation's.
func (x tokenRow) grant(ctx context.Context, db projection.Querier, token string) (*Grant, error) {
	var err error
	g := &Grant{Token: token, Installation: x.inst.Int64, Org: x.org.String, App: x.app.String, Selection: x.sel.String, Suspended: x.suspended}
	if x.expires.Valid {
		at, err := projection.ParseTime(x.expires.String)
		if err != nil {
			return nil, fmt.Errorf("token expiry: %w", err)
		}
		g.ExpiresAt = &at
	}
	if g.Permissions, err = levels(ctx, db, `SELECT name, level FROM installation_permissions WHERE installation_id = ? ORDER BY name`, g.Installation); err != nil {
		return nil, err
	}
	g.Installed = g.Permissions
	if x.permsT.Bool {
		told, err := levels(ctx, db, `SELECT name, level FROM installation_token_permissions WHERE token = ? ORDER BY name`, token)
		if err != nil {
			return nil, err
		}
		g.Permissions = orgdomain.Capped(told, g.Permissions)
	}
	if x.reposT.Bool {
		g.Repos, err = queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
			var id int64
			return id, scanErr(rows.Scan(&id))
		}, `SELECT repo_id FROM installation_token_repos WHERE token = ? ORDER BY repo_id`, token)
		if err != nil {
			return nil, err
		}
		if g.Repos == nil {
			g.Repos = []int64{} // narrowed to repositories since deleted: it reaches none
		}
	}
	return g, nil
}

// levels reads name and level rows as a map.
func levels(ctx context.Context, db projection.Querier, query string, args ...any) (map[string]string, error) {
	type pl struct{ name, level string }
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (pl, error) {
		var x pl
		return x, scanErr(rows.Scan(&x.name, &x.level))
	}, query, args...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, x := range rows {
		out[x.name] = x.level
	}
	return out, nil
}
