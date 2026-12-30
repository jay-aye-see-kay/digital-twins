// Package orgproj is the reads of who there is on npm.
package orgproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrNotFound means there is no such thing.
var ErrNotFound = errors.New("not found")

// Token is a token that wasn't revoked: whose it is, and what it may do.
type Token struct {
	ID   int64
	User string
	Kind orgdomain.Kind
	// TwoFactor is its user's.
	TwoFactor orgdomain.TwoFactor
	// Packages may be orgdomain.AllPackages alone, and Scopes have no @. What they and
	// Orgs are over is Access and OrgAccess. A session has none of them: it may do what its
	// user may.
	Packages, Scopes, Orgs []string
	Access, OrgAccess      orgdomain.Permission
	Bypass2FA              bool
	// CIDR are the ranges it may be used from. None is anywhere.
	CIDR []netip.Prefix
	// ExpiresAt is nil for never.
	ExpiresAt *time.Time
}

// Expired is whether it has stopped working by itself.
func (t Token) Expired(now time.Time) bool { return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt) }

// From is whether it may be used from an address.
func (t Token) From(address netip.Addr) bool {
	return len(t.CIDR) == 0 || slices.ContainsFunc(t.CIDR, func(p netip.Prefix) bool { return p.Contains(address.Unmap()) })
}

// Over is what it may do with a package, by itself: its user may be allowed less.
func (t Token) Over(name npmdoc.Name) orgdomain.Permission {
	switch {
	case t.Kind == orgdomain.Session:
		return orgdomain.ReadWrite
	case slices.Contains(t.Packages, orgdomain.AllPackages), slices.Contains(t.Packages, name.String()), name.Scope != "" && slices.Contains(t.Scopes, name.Scope):
		return t.Access
	}
	return orgdomain.NoAccess
}

// Reader reads the projection. Every read is of the state at the clock's now.
type Reader struct{ p *projection.Projection }

// NewReader reads p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// Token is what a token is, or ErrNotFound for one that nobody made or that was revoked.
// One that has expired is found: the clock is the caller's to ask.
func (r *Reader) Token(ctx context.Context, value string) (Token, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Token{}, fmt.Errorf("token: %w", err)
	}
	var (
		t                            Token
		packages, scopes, orgs, cidr string
		expires                      sql.NullString
	)
	err = db.QueryRowContext(ctx, `SELECT t.id, u.name, u.two_factor, t.kind, t.packages, t.scopes, t.orgs, t.packages_permission, t.orgs_permission, t.bypass_2fa, t.cidr, t.expires_at
		FROM tokens t JOIN users u ON u.id = t.user_id WHERE t.token = ? AND t.revoked_at IS NULL`, value).
		Scan(&t.ID, &t.User, &t.TwoFactor, &t.Kind, &packages, &scopes, &orgs, &t.Access, &t.OrgAccess, &t.Bypass2FA, &cidr, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, fmt.Errorf("token: %w", ErrNotFound)
	}
	if err != nil {
		return Token{}, fmt.Errorf("%w: token: %w", projection.ErrDatabase, err)
	}
	if err := errors.Join(
		json.Unmarshal([]byte(packages), &t.Packages), json.Unmarshal([]byte(scopes), &t.Scopes),
		json.Unmarshal([]byte(orgs), &t.Orgs), json.Unmarshal([]byte(cidr), &t.CIDR),
	); err != nil {
		return Token{}, fmt.Errorf("%w: a token's lists: %w", projection.ErrDatabase, err)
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
