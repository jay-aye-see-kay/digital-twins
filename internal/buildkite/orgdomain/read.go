package orgdomain

import (
	"database/sql"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// The requests a minute an organisation and each of its users have, unless
// rate_limits_set says otherwise (docs/buildkite.md, B5).
const (
	DefaultRESTLimit     = 200
	DefaultRESTUserLimit = 50
)

// User is a user account.
type User struct {
	ID                int64
	UUID, Email, Name string
	CreatedAt         time.Time
}

// Organization is an organisation.
type Organization struct {
	ID               int64
	UUID, Slug, Name string
	CreatedAt        time.Time
	// RESTLimit and RESTUserLimit are the requests a minute of the whole of it, and
	// of each of its users.
	RESTLimit, RESTUserLimit int
}

// Token is an API access token: whose it is, and what it reaches.
type Token struct {
	ID int64
	// Value is the token itself.
	Value, UUID, Description string
	Scopes                   []string
	CreatedAt                time.Time
	// ExpiresAt is nil for never.
	ExpiresAt    *time.Time
	User         User
	Organization Organization
}

// Has says whether the token has every one of the scopes.
func (t Token) Has(scopes []string) bool {
	return !slices.ContainsFunc(scopes, func(s string) bool { return !slices.Contains(t.Scopes, s) })
}

// Page is a page of a listing that has no cursor, which alone can be wrong.
func Page[T any](db statedb.DB, s statedb.Spec[T], page statedb.PageArgs) statedb.Paged[T] {
	s.Page = page
	return statedb.Must(statedb.Paginate(db.Context(), db, s))
}

// First is the first of a listing, and whether there is any.
func First[T any](db statedb.DB, s statedb.Spec[T]) (one T, there bool) {
	if got := Page(db, s, statedb.PageArgs{Size: 1}); len(got.Items) > 0 {
		return got.Items[0], true
	}
	return one, false
}

// The is First of what is there: that it isn't is a fault.
func The[T any](db statedb.DB, s statedb.Spec[T]) T {
	one, there := First(db, s)
	if !there {
		panic("no row: " + s.From)
	}
	return one
}

const (
	// UserColumns are what is selected of a user, whose table is joined as u, for User.Columns.
	UserColumns         = `u.id, u.uuid, u.email, u.name, u.created_at`
	organizationColumns = `o.id, o.uuid, o.slug, o.name, o.created_at, coalesce(o.rest_limit, ?), coalesce(o.rest_user_limit, ?)`
)

func defaults() []any { return []any{DefaultRESTLimit, DefaultRESTUserLimit} }

// Columns is where the row's UserColumns go.
func (u *User) Columns() []any {
	return []any{&u.ID, &u.UUID, &u.Email, &u.Name, statedb.ScanTime(&u.CreatedAt)}
}

func (o *Organization) columns() []any {
	return []any{&o.ID, &o.UUID, &o.Slug, &o.Name, statedb.ScanTime(&o.CreatedAt), &o.RESTLimit, &o.RESTUserLimit}
}

// TokenOf is what a token is, and false for one that nobody made or that was
// revoked. One that has expired is found: the clock is the caller's to ask.
func TokenOf(db statedb.DB, value string) (t Token, there bool) {
	t.Value = value
	there = db.Get(`SELECT t.id, t.uuid, t.description, t.scopes, t.created_at, t.expires_at, `+UserColumns+`, `+organizationColumns+`
		FROM api_tokens t JOIN users u ON u.id = t.user_id JOIN organizations o ON o.id = t.organization_id WHERE t.token = ? AND NOT t.revoked`, append(defaults(), value),
		slices.Concat([]any{&t.ID, &t.UUID, &t.Description, statedb.ScanJSON(&t.Scopes), statedb.ScanTime(&t.CreatedAt), statedb.ScanMaybeTime(&t.ExpiresAt)}, t.User.Columns(), t.Organization.columns())...)
	return t, there
}

// MemberByEmail is an organisation's member with an email address, in any case.
func MemberByEmail(db statedb.DB, organization int64, email string) (User, bool) {
	return member(db, organization, `u.email_key`, Fold(email))
}

// MemberByUUID is an organisation's member with a UUID.
func MemberByUUID(db statedb.DB, organization int64, uuid string) (User, bool) {
	return member(db, organization, `u.uuid`, uuid)
}

func member(db statedb.DB, organization int64, column, value string) (u User, there bool) {
	there = db.Get(`SELECT `+UserColumns+` FROM users u JOIN members m ON m.user_id = u.id WHERE m.organization_id = ? AND `+column+` = ?`, []any{organization, value}, u.Columns()...)
	return u, there
}

// TokenOrganizations are the organisations a token reaches, oldest first (believed:
// the pages give no order). It has one.
func TokenOrganizations(db statedb.DB, t Token, page statedb.PageArgs) statedb.Paged[Organization] {
	return Page(db, statedb.Spec[Organization]{
		Select: organizationColumns, SelectArgs: defaults(), From: `FROM api_tokens t JOIN organizations o ON o.id = t.organization_id`, Where: []string{`t.id = ?`}, Args: []any{t.ID}, ID: `o.id`,
		Scan: func(scan func(dest ...any) error) (o Organization, err error) { return o, scan(o.columns()...) },
	}, page)
}

// Organizations are all the organisations, oldest first.
func Organizations(db statedb.DB) []Organization {
	return statedb.All(db, func(row *sql.Rows) (o Organization, err error) { return o, row.Scan(o.columns()...) },
		`SELECT `+organizationColumns+` FROM organizations o ORDER BY o.id`, defaults()...)
}
