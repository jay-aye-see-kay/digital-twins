package orgproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrNotFound means there is no such thing, or none the token reaches: Buildkite
// answers both alike.
var ErrNotFound = errors.New("not found")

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

// Reader reads the projection. Every read is of the state at the clock's now.
type Reader struct{ p *projection.Projection }

// NewReader reads p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// Time scans a time column.
func Time(t *time.Time) sql.Scanner { return stored{t} }

type stored struct{ t *time.Time }

// Scan implements sql.Scanner.
func (s stored) Scan(v any) error {
	text, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: a time stored as %T", projection.ErrDatabase, v)
	}
	at, err := projection.ParseTime(text)
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	*s.t = at
	return nil
}

const (
	userColumns         = `u.id, u.uuid, u.email, u.name, u.created_at`
	organizationColumns = `o.id, o.uuid, o.slug, o.name, o.created_at, coalesce(o.rest_limit, ?), coalesce(o.rest_user_limit, ?)`
)

func defaults() []any { return []any{DefaultRESTLimit, DefaultRESTUserLimit} }

// UserColumns are what another projection selects of a user, whose table it joins as
// u, for UserScan.
const UserColumns = userColumns

// UserScan is where the row's UserColumns go.
func UserScan(u *User) []any { return u.columns() }

func (u *User) columns() []any { return []any{&u.ID, &u.UUID, &u.Email, &u.Name, stored{&u.CreatedAt}} }

func (o *Organization) columns() []any {
	return []any{&o.ID, &o.UUID, &o.Slug, &o.Name, stored{&o.CreatedAt}, &o.RESTLimit, &o.RESTUserLimit}
}

// Token is what a token is, or ErrNotFound for one that nobody made or that was
// revoked. One that has expired is found: the clock is the caller's to ask.
func (r *Reader) Token(ctx context.Context, value string) (Token, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Token{}, fmt.Errorf("token: %w", err)
	}
	t := Token{Value: value}
	var (
		scopes  string
		expires sql.NullString
	)
	dest := slices.Concat([]any{&t.ID, &t.UUID, &t.Description, &scopes, stored{&t.CreatedAt}, &expires}, t.User.columns(), t.Organization.columns())
	err = db.QueryRowContext(ctx, `SELECT t.id, t.uuid, t.description, t.scopes, t.created_at, t.expires_at, `+userColumns+`, `+organizationColumns+`
		FROM api_tokens t JOIN users u ON u.id = t.user_id JOIN organizations o ON o.id = t.organization_id WHERE t.token = ?`,
		append(defaults(), value)...).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, fmt.Errorf("token: %w", ErrNotFound)
	}
	if err != nil {
		return Token{}, fmt.Errorf("%w: token: %w", projection.ErrDatabase, err)
	}
	if err := json.Unmarshal([]byte(scopes), &t.Scopes); err != nil {
		return Token{}, fmt.Errorf("%w: a token's scopes: %w", projection.ErrDatabase, err)
	}
	if expires.Valid {
		at, err := projection.ParseTime(expires.String)
		if err != nil {
			return Token{}, err //nolint:wrapcheck // it says what it is
		}
		t.ExpiresAt = &at
	}
	return t, nil
}

// Member is an organisation's member with an email address, in any case, or
// ErrNotFound.
func (r *Reader) Member(ctx context.Context, organization int64, email string) (User, error) {
	return r.member(ctx, organization, `u.email_key`, orgdomain.Fold(email))
}

// MemberByID is an organisation's member with a UUID, or ErrNotFound.
func (r *Reader) MemberByID(ctx context.Context, organization int64, uuid string) (User, error) {
	return r.member(ctx, organization, `u.uuid`, uuid)
}

func (r *Reader) member(ctx context.Context, organization int64, column, value string) (User, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return User{}, fmt.Errorf("member: %w", err)
	}
	var u User
	err = db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users u JOIN members m ON m.user_id = u.id WHERE m.organization_id = ? AND `+column+` = ?`,
		organization, value).Scan(u.columns()...)
	if errors.Is(err, sql.ErrNoRows) {
		return u, fmt.Errorf("member: %w", ErrNotFound)
	}
	if err != nil {
		return u, fmt.Errorf("%w: member: %w", projection.ErrDatabase, err)
	}
	return u, nil
}

// TokenOrganizations are the organisations a token reaches, oldest first (believed:
// the pages give no order). It has one.
func (r *Reader) TokenOrganizations(ctx context.Context, t Token, page projection.PageArgs) (projection.Paged[Organization], error) {
	return r.organizations(ctx, `FROM api_tokens t JOIN organizations o ON o.id = t.organization_id`, []string{`t.id = ?`}, []any{t.ID}, page)
}

// Organizations are all the organisations, oldest first: the harness's view.
func (r *Reader) Organizations(ctx context.Context) ([]Organization, error) {
	all, err := r.organizations(ctx, `FROM organizations o`, nil, nil, projection.PageArgs{Size: math.MaxInt32})
	return all.Items, err
}

func (r *Reader) organizations(ctx context.Context, from string, where []string, args []any, page projection.PageArgs) (projection.Paged[Organization], error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Organization]{}, fmt.Errorf("organizations: %w", err)
	}
	got, err := projection.Paginate(ctx, db, projection.Spec[Organization]{
		Select: organizationColumns, SelectArgs: defaults(), From: from, Where: where, Args: args, ID: `o.id`, Page: page,
		Scan: func(scan func(dest ...any) error) (Organization, error) {
			var o Organization
			err := scan(o.columns()...)
			return o, err
		},
	})
	if err != nil {
		return got, fmt.Errorf("organizations: %w", err)
	}
	return got, nil
}
