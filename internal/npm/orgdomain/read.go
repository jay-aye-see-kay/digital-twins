package orgdomain

import (
	"net/netip"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Token is a token that wasn't revoked: whose it is, and what it may do.
type Token struct {
	ID   int64
	User string
	Kind Kind
	// TwoFactor is its user's.
	TwoFactor TwoFactor
	// Packages may be AllPackages alone, and Scopes have no @. What they and
	// Orgs are over is Access and OrgAccess. A session has none of them: it may do what its
	// user may.
	Packages, Scopes, Orgs []string
	Access, OrgAccess      Permission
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
func (t Token) Over(name npmdoc.Name) Permission {
	switch {
	case t.Kind == Session:
		return ReadWrite
	case slices.Contains(t.Packages, AllPackages), slices.Contains(t.Packages, name.String()), name.Scope != "" && slices.Contains(t.Scopes, name.Scope):
		return t.Access
	}
	return NoAccess
}

// TokenOf is what a token is, and false for one that nobody made or that was revoked.
// One that has expired is found: the clock is the caller's to ask.
func TokenOf(db statedb.DB, value string) (t Token, there bool) {
	var expires *string
	there = db.Get(`SELECT t.id, u.name, u.two_factor, t.kind, t.packages, t.scopes, t.orgs, t.packages_permission, t.orgs_permission, t.bypass_2fa, t.cidr, t.expires_at
		FROM tokens t JOIN users u ON u.id = t.user_id WHERE t.token = ? AND t.revoked_at IS NULL`, []any{value},
		&t.ID, &t.User, &t.TwoFactor, &t.Kind, statedb.ScanJSON(&t.Packages), statedb.ScanJSON(&t.Scopes), statedb.ScanJSON(&t.Orgs), &t.Access, &t.OrgAccess, &t.Bypass2FA,
		statedb.ScanJSON(&t.CIDR), &expires)
	if expires != nil {
		t.ExpiresAt = new(statedb.Must(statedb.ParseTime(*expires)))
	}
	return t, there
}
