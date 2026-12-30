package orgdomain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// tokenPattern is loose on purpose: what matters is that a token is one word a header can
// hold. npm's are npm_ and 36 letters and digits, and older ones UUIDs; both are taken. A
// fixture has another shape (docs/npm.md, "Tokens").
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,255}$`)

// Kind is where a token is from, which decides what it may do.
type Kind string

const (
	// Granular is a token that says what it may do.
	Granular Kind = "granular"
	// Session is npm login's, which may do what its user may.
	Session Kind = "session"
)

// Permission is what a granular token, or a team, may do.
type Permission string

const (
	NoAccess  Permission = "no-access"
	ReadOnly  Permission = "read-only"
	ReadWrite Permission = "read-write"
	// StageOnly is ReadWrite, but for a new version, which it may only stage. It is a
	// token's, and of packages alone.
	StageOnly Permission = "read-write-stage-only"
)

func (p Permission) writes() bool { return p == ReadWrite || p == StageOnly }

// AllPackages, alone in a token's packages, is all that its user has.
const AllPackages = "*"

// The limits of a granular token.
const (
	maxNamed  = 50 // of packages and scopes together, and of organisations
	day       = 24 * time.Hour
	maxWrites = 90 * day // how long one that writes lasts at most
	forWrites = 7 * day  // and if it doesn't say
	forReads  = 30 * day // one that only reads, if it doesn't say
)

// TokenIssued is a token being made: by the user it acts as, or by the harness for one.
// It is a fixture, kept as it is, and never a real credential.
type TokenIssued struct {
	Token string `json:"token"`
	User  string `json:"user"`
	Kind  Kind   `json:"kind"`

	// The rest but ExpiresAt are a granular token's, under the names that npm's API has.

	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Packages and Scopes are what Access is over. A scope may have its @.
	Packages []string `json:"packages,omitempty"`
	Scopes   []string `json:"scopes,omitempty"`
	// Access is ReadOnly if it isn't said and there is a package or a scope.
	Access Permission `json:"packages_and_scopes_permission,omitempty"`
	// Orgs are those that OrgAccess lets it manage, which gives it none of their packages.
	Orgs      []string   `json:"orgs,omitempty"`
	OrgAccess Permission `json:"orgs_permission,omitempty"`
	Bypass2FA bool       `json:"bypass_2fa,omitempty"`
	// CIDR are the IPv4 ranges it may be used from. None is anywhere.
	CIDR []string `json:"cidr,omitempty"`

	// ExpiresAt is when it stops working. Ends says when that is if it is nil.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// WriteType implements write.Payload.
func (TokenIssued) WriteType() write.Type { return TypeTokenIssued }

// PackagesPermission is what the token may do with its packages and scopes.
func (p TokenIssued) PackagesPermission() Permission {
	return defaulted(p.Access, len(p.Packages)+len(p.Scopes))
}

// OrgsPermission is what the token may do with its organisations.
func (p TokenIssued) OrgsPermission() Permission { return defaulted(p.OrgAccess, len(p.Orgs)) }

func defaulted(said Permission, named int) Permission {
	switch {
	case said != "":
		return said
	case named > 0:
		return ReadOnly
	}
	return NoAccess
}

func (p TokenIssued) writes() bool {
	return p.PackagesPermission().writes() || p.OrgsPermission().writes()
}

// Ends is when a token issued at a time stops working, or nil for never, which is a
// session that doesn't say.
func (p TokenIssued) Ends(issued time.Time) *time.Time {
	switch {
	case p.ExpiresAt != nil || p.Kind == Session:
		return p.ExpiresAt
	case p.writes():
		return new(issued.Add(forWrites))
	}
	return new(issued.Add(forReads))
}

// ScopeName is a scope without its @.
func ScopeName(s string) string { return strings.TrimPrefix(s, "@") }

func checkTokenIssued(db statedb.DB, w write.Write, p TokenIssued) error {
	if !tokenPattern.MatchString(p.Token) {
		return fmt.Errorf("%w: a token is 1 to 255 letters, digits, '_', '.' or '-'", write.ErrInvalid)
	}
	switch p.Kind {
	case Granular:
		if err := p.checkGranular(); err != nil {
			return err
		}
	case Session:
		if p.Limited() {
			return fmt.Errorf("%w: a session has a token, a user and perhaps an expires_at: it may do what its user may", write.ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: the kind %q is neither granular nor session", write.ErrInvalid, p.Kind)
	}
	if err := p.checkEnd(p.made(db, w), w.At); err != nil {
		return err
	}
	if err := requireUser(db, p.User); err != nil {
		return err
	}
	if err := requireSelf(w, p.User, "make a token"); err != nil {
		return err
	}
	if err := checkNamed(db, p); err != nil {
		return err
	}
	// The harness may say anew what a token of the user's is, or give one that is over.
	if db.Has(`SELECT 1 FROM tokens t JOIN users u ON u.id = t.user_id WHERE t.token = ? AND NOT (? AND (t.revoked_at IS NOT NULL OR u.name = ?))`, p.Token, w.Actor == write.HarnessActor, p.User) {
		return fmt.Errorf("%w: token %q", write.ErrExists, p.Token)
	}
	return nil
}

func applyTokenIssued(tx statedb.Tx, w write.Write, p TokenIssued) {
	made := p.made(tx.DB, w)
	tx.Exec(`INSERT OR REPLACE INTO tokens (id, user_id, `+tokenColumns+`) SELECT ?, id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM users WHERE name = ?`,
		slices.Concat([]any{w.Seq}, p.columns(made), []any{p.User})...)
}

// made is when the token was made: now, or for one that is told anew when it was.
func (p TokenIssued) made(db statedb.DB, w write.Write) time.Time {
	at := w.At
	db.Get(`SELECT created_at FROM tokens WHERE token = ? AND revoked_at IS NULL`, []any{p.Token}, statedb.ScanTime(&at))
	return at
}

// TokenNow is what would make a token as it is, the zero one for none and for one revoked.
func TokenNow(db statedb.DB, token string) (p TokenIssued) {
	var expires sql.NullString
	if !db.Get(`SELECT t.token, u.name, t.kind, t.name, t.description, t.packages, t.scopes, t.orgs, t.packages_permission, t.orgs_permission, t.bypass_2fa, t.cidr, t.expires_at
		FROM tokens t JOIN users u ON u.id = t.user_id WHERE t.token = ? AND t.revoked_at IS NULL`, []any{token},
		&p.Token, &p.User, &p.Kind, &p.Name, &p.Description, statedb.ScanJSON(&p.Packages), statedb.ScanJSON(&p.Scopes), statedb.ScanJSON(&p.Orgs),
		&p.Access, &p.OrgAccess, &p.Bypass2FA, statedb.ScanJSON(&p.CIDR), &expires) {
		return p
	}
	if at, err := statedb.ParseTime(expires.String); expires.Valid && err == nil {
		p.ExpiresAt = &at
	}
	for _, none := range []*Permission{&p.Access, &p.OrgAccess} { // which goes without saying
		if *none == NoAccess {
			*none = ""
		}
	}
	return p
}

const tokenColumns = `token, kind, name, description, packages, scopes, orgs, packages_permission, orgs_permission, bypass_2fa, cidr, created_at, expires_at` //nolint:gosec // G101: columns, and no credential

// columns are the tokenColumns of one that is issued at a time.
func (p TokenIssued) columns(issued time.Time) []any {
	scopes := make([]string, len(p.Scopes))
	for i, s := range p.Scopes {
		scopes[i] = ScopeName(s)
	}
	list := func(all []string) string {
		raw, _ := json.Marshal(append([]string{}, all...)) //nolint:errchkjson // it is texts
		return string(raw)
	}
	var expires any
	if ends := p.Ends(issued); ends != nil {
		expires = statedb.FormatTime(*ends)
	}
	return []any{
		p.Token, string(p.Kind), p.Name, p.Description, list(p.Packages), list(scopes), list(p.Orgs), string(p.PackagesPermission()), string(p.OrgsPermission()),
		p.Bypass2FA, list(p.CIDR), statedb.FormatTime(issued), expires,
	}
}

// Limited is whether it says anything that only a granular token has.
func (p TokenIssued) Limited() bool {
	return p.Name != "" || p.Description != "" || p.Access != "" || p.OrgAccess != "" || p.Bypass2FA ||
		len(p.Packages)+len(p.Scopes)+len(p.Orgs)+len(p.CIDR) > 0
}

// checkGranular has the rules of npm's API for a token's request, and its words where it
// has any (docs/npm.md, "Tokens").
func (p TokenIssued) checkGranular() error {
	switch {
	case !slices.Contains([]Permission{"", NoAccess, ReadOnly, ReadWrite, StageOnly}, p.Access):
		return fmt.Errorf("%w: the packages_and_scopes_permission %q is none of no-access, read-only, read-write and read-write-stage-only", write.ErrInvalid, p.Access)
	case !slices.Contains([]Permission{"", NoAccess, ReadOnly, ReadWrite}, p.OrgAccess):
		return fmt.Errorf("%w: the orgs_permission %q is none of no-access, read-only and read-write", write.ErrInvalid, p.OrgAccess)
	}
	packages, orgs := len(p.Packages)+len(p.Scopes), len(p.Orgs)
	switch {
	case strings.TrimSpace(p.Name) == "":
		return fmt.Errorf("%w: a granular token has a name", write.ErrInvalid)
	case p.PackagesPermission() == NoAccess && p.OrgsPermission() == NoAccess:
		return fmt.Errorf("%w: a granular token has access to a package, a scope or an organization", write.ErrInvalid)
	case p.PackagesPermission() != NoAccess && packages == 0:
		return fmt.Errorf("%w: a token with a permission for packages and scopes names one, or \"*\" for all packages", write.ErrInvalid)
	case p.OrgsPermission() != NoAccess && orgs == 0:
		return fmt.Errorf("%w: a token with a permission for organizations names one", write.ErrInvalid)
	case packages > maxNamed || orgs > maxNamed:
		return fmt.Errorf("%w: a token names at most %d packages and scopes, and %d organizations", write.ErrInvalid, maxNamed, maxNamed)
	}
	return p.checkLists()
}

func (p TokenIssued) checkLists() error {
	seen := map[string]bool{}
	for _, name := range p.Packages {
		if _, ok := npmdoc.ParseName(name); !ok && (name != AllPackages || len(p.Packages) > 1) {
			return fmt.Errorf("%w: %q is no package's name, nor \"*\" by itself", write.ErrInvalid, name)
		}
		if seen[name] {
			return fmt.Errorf("%w: the package %q is given twice", write.ErrInvalid, name)
		}
		seen[name] = true
	}
	for _, list := range [][]string{p.Scopes, p.Orgs} {
		seen := map[string]bool{}
		for _, name := range list {
			if seen[ScopeName(name)] {
				return fmt.Errorf("%w: %q is given twice", write.ErrInvalid, name)
			}
			seen[ScopeName(name)] = true
		}
	}
	for _, r := range p.CIDR {
		if at, err := netip.ParsePrefix(r); err != nil || !at.Addr().Is4() {
			return fmt.Errorf("%w: %q is no range of IPv4 addresses such as 10.0.0.0/8", write.ErrInvalid, r)
		}
	}
	return nil
}

// checkEnd has the rules of when a token ends, which no log can say of a time past the
// year 9999.
func (p TokenIssued) checkEnd(issued, now time.Time) error {
	ends := p.Ends(issued)
	if ends == nil {
		return nil
	}
	switch {
	case ends.UTC().Year() > 9999: // which an offset can make of the last day of it
		return fmt.Errorf("%w: the token would end past the year 9999", write.ErrInvalid)
	case !ends.Equal(ends.Truncate(time.Second)):
		return fmt.Errorf("%w: expires_at isn't a whole second", write.ErrInvalid)
	case !ends.After(now):
		return fmt.Errorf("%w: a token expiring at %s is dead when issued", write.ErrInvalid, ends.Format(time.RFC3339))
	case p.Kind == Granular && ends.Before(issued.Add(day)):
		return fmt.Errorf("%w: a granular token lasts a day or more", write.ErrInvalid)
	case p.Kind == Granular && p.writes() && ends.After(issued.Add(maxWrites)):
		return fmt.Errorf("%w: read-write tokens cannot have an expiration longer than 90 days", write.ErrInvalid)
	}
	return nil
}

// checkNamed refuses a scope that nobody has, and an organisation the user isn't in. A
// package may be yet to come.
func checkNamed(db statedb.DB, p TokenIssued) error {
	for _, s := range p.Scopes {
		if name := ScopeName(s); !IsUser(db, name) && !IsOrg(db, name) {
			return fmt.Errorf("%w: the scope %q is nobody's", write.ErrReference, s)
		}
	}
	for _, name := range p.Orgs {
		if err := requireOrg(db, name); err != nil {
			return err
		}
		if err := requireMember(db, name, p.User); err != nil {
			return err
		}
	}
	return nil
}

// TokenRevoked is a token being revoked for good, by its user or by the harness.
type TokenRevoked struct {
	Token string `json:"token"`
}

// WriteType implements write.Payload.
func (TokenRevoked) WriteType() write.Type { return TypeTokenRevoked }

func checkTokenRevoked(db statedb.DB, w write.Write, p TokenRevoked) error {
	var user string
	var revoked bool
	if !db.Get(`SELECT u.name, t.revoked_at IS NOT NULL FROM tokens t JOIN users u ON u.id = t.user_id WHERE t.token = ?`, []any{p.Token}, &user, &revoked) {
		return fmt.Errorf("%w: token %q", write.ErrReference, p.Token)
	}
	if revoked {
		return fmt.Errorf("%w: token %q is already revoked", write.ErrInvalid, p.Token)
	}
	return requireSelf(w, user, "revoke a token")
}

func applyTokenRevoked(tx statedb.Tx, w write.Write, p TokenRevoked) {
	tx.Exec(`UPDATE tokens SET revoked_at = ? WHERE token = ?`, statedb.FormatTime(w.At), p.Token)
}
