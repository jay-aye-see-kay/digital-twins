package orgdomain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Event types.
const (
	TypeUserCreated         eventlog.Type = "user_created"
	TypeOrganizationCreated eventlog.Type = "organization_created"
	TypeMemberAdded         eventlog.Type = "member_added"
	TypeAPITokenIssued      eventlog.Type = "api_token_issued"
	TypeAPITokenRevoked     eventlog.Type = "api_token_revoked"
	TypeRateLimitsSet       eventlog.Type = "rate_limits_set"
)

var (
	// emailPattern asks for no more than tells an address from a name.
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)
	// slugPattern is "only lowercase letters, numbers, and hyphens", as the pages
	// say of an organisation's slug (docs/buildkite.md, B56).
	slugPattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	// tokenPattern is loose on purpose. Buildkite's begin with bkua_, and a
	// fixture reads better with alice-token: what matters is that it is one word
	// a header can hold.
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,255}$`)
)

// UserCreated is a person signing up.
type UserCreated struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// EventType implements eventlog.Payload.
func (UserCreated) EventType() eventlog.Type { return TypeUserCreated }

func (p UserCreated) check(db projection.DB, ev eventlog.Event) error {
	if !emailPattern.MatchString(p.Email) {
		return fmt.Errorf("%w: %q is no email address", eventlog.ErrInvalid, p.Email)
	}
	if strings.HasPrefix(Fold(p.Email), AgentPrefix) {
		return fmt.Errorf("%w: an actor that begins with %q is an agent", eventlog.ErrInvalid, AgentPrefix)
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: a user has a name", eventlog.ErrInvalid)
	}
	if err := requireSelf(ev, p.Email, "sign up"); err != nil {
		return err
	}
	if isUser(db, p.Email) {
		return fmt.Errorf("%w: user %q", eventlog.ErrExists, p.Email)
	}
	return nil
}

func (p UserCreated) apply(tx projection.Tx, ev eventlog.Event) {
	tx.Exec(`INSERT INTO users (id, uuid, email, email_key, name, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Email, Fold(p.Email), p.Name, projection.FormatTime(ev.At))
}

// OrganizationCreated is an organisation being made. A user who makes one is its
// first administrator (believed); one the harness makes has no members yet.
type OrganizationCreated struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// EventType implements eventlog.Payload.
func (OrganizationCreated) EventType() eventlog.Type { return TypeOrganizationCreated }

func (p OrganizationCreated) check(db projection.DB, ev eventlog.Event) error {
	if !slugPattern.MatchString(p.Slug) {
		return fmt.Errorf("%w: the slug %q isn't lowercase letters, digits and hyphens", eventlog.ErrInvalid, p.Slug)
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: an organization has a name", eventlog.ErrInvalid)
	}
	if err := requireActor(db, ev); err != nil {
		return err
	}
	if RequireOrganization(db, p.Slug) == nil {
		return fmt.Errorf("%w: organization %q", eventlog.ErrExists, p.Slug)
	}
	return nil
}

func (p OrganizationCreated) apply(tx projection.Tx, ev eventlog.Event) {
	tx.Exec(`INSERT INTO organizations (id, uuid, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Slug, p.Name, projection.FormatTime(ev.At))
	if ev.Actor != eventlog.HarnessActor {
		addMember(tx, p.Slug, ev.Actor, Admin)
	}
}

func addMember(tx projection.Tx, slug, email string, role Role) {
	tx.Exec(`INSERT INTO members (organization_id, user_id, role) SELECT o.id, u.id, ? FROM organizations o, users u WHERE o.slug = ? AND u.email_key = ?`,
		string(role), slug, Fold(email))
}

// Role is what a member is in an organisation.
type Role string

// The roles Buildkite has. The twin models an administrator alone: what a member
// may do depends on teams, which are to come (docs/buildkite.md, "Refusals").
const (
	Admin  Role = "admin"
	Member Role = "member"
)

// MemberAdded is a user joining an organisation, by an administrator's doing or
// the harness's. The invitation that Buildkite sends first isn't modelled.
type MemberAdded struct {
	Organization string `json:"organization"`
	User         string `json:"user"`
	Role         Role   `json:"role"`
}

// EventType implements eventlog.Payload.
func (MemberAdded) EventType() eventlog.Type { return TypeMemberAdded }

func (p MemberAdded) check(db projection.DB, ev eventlog.Event) error {
	switch p.Role {
	case Admin:
	case Member:
		return fmt.Errorf("%w: %w: a member who isn't an administrator", eventlog.ErrInvalid, ErrNotImplemented)
	default:
		return fmt.Errorf("%w: the role %q is neither admin nor member", eventlog.ErrInvalid, p.Role)
	}
	if err := RequireOrganization(db, p.Organization); err != nil {
		return err
	}
	if err := requireActor(db, ev); err != nil {
		return err
	}
	if ev.Actor != eventlog.HarnessActor && !isMember(db, p.Organization, ev.Actor) {
		return fmt.Errorf("%w: %q doesn't administer %s", eventlog.ErrNotAllowed, ev.Actor, p.Organization)
	}
	if err := requireUser(db, p.User); err != nil {
		return err
	}
	if isMember(db, p.Organization, p.User) {
		return fmt.Errorf("%w: %q is a member of %s", eventlog.ErrExists, p.User, p.Organization)
	}
	return nil
}

func (p MemberAdded) apply(tx projection.Tx, _ eventlog.Event) {
	addMember(tx, p.Organization, p.User, p.Role)
}

// APITokenIssued is an API access token being made: by the user it acts as, or by
// the harness for one. A token is a fixture, kept as it is, and never a real
// credential.
type APITokenIssued struct {
	Token string `json:"token"`
	User  string `json:"user"`
	// Organization is the one organisation the token reaches.
	Organization string `json:"organization"`
	Description  string `json:"description"`
	// Scopes are what the token may do, and must be given: an empty list is none.
	Scopes []string `json:"scopes"`
	// ExpiresAt is when it stops working, or nil for never.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// EventType implements eventlog.Payload.
func (APITokenIssued) EventType() eventlog.Type { return TypeAPITokenIssued }

func (p APITokenIssued) check(db projection.DB, ev eventlog.Event) error {
	if !tokenPattern.MatchString(p.Token) {
		return fmt.Errorf("%w: a token is 1 to 255 letters, digits, '_', '.' or '-'", eventlog.ErrInvalid)
	}
	if strings.TrimSpace(p.Description) == "" {
		return fmt.Errorf("%w: a token has a description", eventlog.ErrInvalid)
	}
	if err := checkScopes(p.Scopes); err != nil {
		return err
	}
	if p.ExpiresAt != nil {
		if !p.ExpiresAt.Equal(p.ExpiresAt.Truncate(time.Second)) {
			return fmt.Errorf("%w: expires_at isn't a whole second", eventlog.ErrInvalid)
		}
		if p.ExpiresAt.UTC().Year() > 9999 { // which an offset can make of the last day of it
			return fmt.Errorf("%w: expires_at is past the year 9999", eventlog.ErrInvalid)
		}
		if !p.ExpiresAt.After(ev.At) {
			return fmt.Errorf("%w: a token expiring at %s is dead when issued", eventlog.ErrInvalid, p.ExpiresAt.Format(time.RFC3339))
		}
	}
	if err := requireUser(db, p.User); err != nil {
		return err
	}
	if err := requireSelf(ev, p.User, "make a token"); err != nil {
		return err
	}
	if err := RequireMember(db, p.Organization, p.User); err != nil {
		return err
	}
	// The harness may say anew what a token of the user's is, or give one that is over.
	if db.Has(`SELECT 1 FROM api_tokens t JOIN users u ON u.id = t.user_id WHERE t.token = ? AND NOT (? AND (t.revoked OR u.email_key = ?))`, p.Token, ev.Actor == eventlog.HarnessActor, Fold(p.User)) {
		return fmt.Errorf("%w: token %q", eventlog.ErrExists, p.Token)
	}
	return nil
}

func (p APITokenIssued) apply(tx projection.Tx, ev eventlog.Event) {
	scopes, _ := json.Marshal(p.Scopes) //nolint:errchkjson // texts always do
	var expires any
	if p.ExpiresAt != nil {
		expires = projection.FormatTime(*p.ExpiresAt)
	}
	tx.Exec(`INSERT INTO api_tokens (id, uuid, token, user_id, organization_id, description, scopes, created_at, expires_at)
		SELECT ?, ?, ?, u.id, o.id, ?, ?, ?, ? FROM organizations o, users u WHERE o.slug = ? AND u.email_key = ?
		ON CONFLICT (token) DO UPDATE SET user_id = excluded.user_id, organization_id = excluded.organization_id, description = excluded.description,
			scopes = excluded.scopes, expires_at = excluded.expires_at, revoked = 0`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), p.Token, p.Description, string(scopes), projection.FormatTime(ev.At), expires, p.Organization, Fold(p.User))
}

func checkScopes(scopes []string) error {
	if scopes == nil {
		return fmt.Errorf("%w: a token gives its scopes (an empty list for none)", eventlog.ErrInvalid)
	}
	for i, s := range scopes {
		if !slices.Contains(Scopes(), s) {
			return fmt.Errorf("%w: %q isn't a scope of Buildkite's", eventlog.ErrInvalid, s)
		}
		if slices.Contains(scopes[:i], s) {
			return fmt.Errorf("%w: the scope %q is given twice", eventlog.ErrInvalid, s)
		}
	}
	return nil
}

// APITokenRevoked is a token being revoked, for good but for the harness: only by its user, as the
// pages say, or by the harness.
type APITokenRevoked struct {
	Token string `json:"token"`
}

// EventType implements eventlog.Payload.
func (APITokenRevoked) EventType() eventlog.Type { return TypeAPITokenRevoked }

func (p APITokenRevoked) check(db projection.DB, ev eventlog.Event) error {
	var (
		user    string
		revoked bool
	)
	if !db.Get(`SELECT u.email_key, t.revoked FROM api_tokens t JOIN users u ON u.id = t.user_id WHERE t.token = ?`, []any{p.Token}, &user, &revoked) {
		return fmt.Errorf("%w: token %q", eventlog.ErrReference, p.Token)
	}
	if revoked {
		return fmt.Errorf("%w: token %q is already revoked", eventlog.ErrInvalid, p.Token)
	}
	return requireSelf(ev, user, "revoke a token")
}

func (p APITokenRevoked) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`UPDATE api_tokens SET revoked = 1 WHERE token = ?`, p.Token)
}

// RateLimitsSet is Buildkite giving an organisation other limits than the default,
// as it does by plan and on request. Only the harness causes it, and it doesn't
// step the clock. One left out stays as it is.
type RateLimitsSet struct {
	Organization string `json:"organization"`
	// REST is the requests a minute of the whole organisation.
	REST *int `json:"rest,omitempty"`
	// RESTUser is the requests a minute of each of its users.
	RESTUser *int `json:"rest_user,omitempty"`
}

// EventType implements eventlog.Payload.
func (RateLimitsSet) EventType() eventlog.Type { return TypeRateLimitsSet }

// Unstepped implements eventlog.Unstepped.
func (RateLimitsSet) Unstepped() {}

func (p RateLimitsSet) check(db projection.DB, ev eventlog.Event) error {
	if ev.Actor != eventlog.HarnessActor {
		return fmt.Errorf("%w: only the harness sets rate limits", eventlog.ErrNotAllowed)
	}
	if err := RequireOrganization(db, p.Organization); err != nil {
		return err
	}
	if p.REST == nil && p.RESTUser == nil {
		return fmt.Errorf("%w: no limit is given", eventlog.ErrInvalid)
	}
	for _, limit := range []*int{p.REST, p.RESTUser} {
		if limit != nil && *limit < 1 {
			return fmt.Errorf("%w: a limit is at least 1", eventlog.ErrInvalid)
		}
	}
	return nil
}

func (p RateLimitsSet) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`UPDATE organizations SET rest_limit = coalesce(?, rest_limit), rest_user_limit = coalesce(?, rest_user_limit) WHERE slug = ?`,
		p.REST, p.RESTUser, p.Organization)
}
