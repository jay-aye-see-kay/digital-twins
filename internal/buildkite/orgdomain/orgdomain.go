// Package orgdomain is the domain of who there is on Buildkite: users,
// organisations, who is a member, and the API access tokens they call with. Its
// rules are in docs/buildkite.md, "Who there is".
//
// A user has no login on Buildkite, so a write's actor is the user's email
// address, or the harness (write.HarnessActor).
package orgdomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrNotImplemented means a write says what Buildkite allows and the twin doesn't
// model yet. The message names it.
var ErrNotImplemented = refusal.ErrNotImplemented

// AgentPrefix begins an actor that is an agent and no user: agent:acme/ci-1 is acme's
// agent called ci-1 (builddomain.AgentActor).
const AgentPrefix = "agent:"

// Module returns the module.
func Module() statedb.Module {
	all := []payload{UserCreated{}, OrganizationCreated{}, MemberAdded{}, APITokenIssued{}, APITokenRevoked{}, RateLimitsSet{}}
	m := statedb.Module{
		Name:   "organizations",
		Schema: schema(),
		Check: func(db statedb.DB, w write.Write) error {
			return w.Payload.(payload).check(db, w) //nolint:forcetypeassert // it is one of Payloads
		},
		Apply: func(tx statedb.Tx, w write.Write) error {
			w.Payload.(payload).apply(tx, w) //nolint:forcetypeassert // as above
			return nil
		},
	}
	for _, p := range all {
		m.Payloads = append(m.Payloads, p)
	}
	return m
}

// payload is one of this package: its rules, and what it does.
type payload interface {
	write.Payload
	check(db statedb.DB, w write.Write) error
	apply(tx statedb.Tx, w write.Write)
}

// schema has the tables. An id is the number of the write that made the thing, and orders
// it; a uuid is what Buildkite shows (internal/buildkite/ids).
func schema() []string {
	return []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			email TEXT NOT NULL,
			email_key TEXT NOT NULL UNIQUE, -- as Fold has it
			name TEXT NOT NULL,
			created_at TEXT NOT NULL
		) STRICT`,
		`CREATE TABLE organizations (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			slug TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			created_at TEXT NOT NULL,
			rest_limit INTEGER, -- null is Buildkite's default
			rest_user_limit INTEGER
		) STRICT`,
		`CREATE TABLE members (
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			user_id INTEGER NOT NULL REFERENCES users (id),
			role TEXT NOT NULL,
			PRIMARY KEY (organization_id, user_id)
		) STRICT`,
		`CREATE TABLE api_tokens (
			id INTEGER PRIMARY KEY,
			uuid TEXT NOT NULL UNIQUE,
			token TEXT NOT NULL UNIQUE,
			user_id INTEGER NOT NULL REFERENCES users (id),
			organization_id INTEGER NOT NULL REFERENCES organizations (id),
			description TEXT NOT NULL,
			scopes TEXT NOT NULL, -- a JSON list
			created_at TEXT NOT NULL,
			expires_at TEXT,
			revoked INTEGER NOT NULL DEFAULT 0 -- it stays, as only the harness gives its text again
		) STRICT`,
	}
}

// Fold is an email address as it is compared: two that differ in case are one
// (believed).
func Fold(email string) string { return strings.ToLower(email) }

func isUser(db statedb.DB, email string) bool {
	return db.Has(`SELECT 1 FROM users WHERE email_key = ?`, Fold(email))
}

// UserByEmail is what a user has, by their email address, and false for nobody's.
func UserByEmail(db statedb.DB, email string) (uuid, name string, there bool) {
	there = db.Get(`SELECT uuid, name FROM users WHERE email_key = ?`, []any{Fold(email)}, &uuid, &name)
	return uuid, name, there
}

// OrganizationBySlug is what an organisation has, by its slug, and false for none.
func OrganizationBySlug(db statedb.DB, slug string) (uuid, name string, there bool) {
	there = db.Get(`SELECT uuid, name FROM organizations WHERE slug = ?`, []any{slug}, &uuid, &name)
	return uuid, name, there
}

// Administrator is the first of an organisation's, for what one does and the harness tells of
// without saying who. One that nobody is in has the harness.
func Administrator(db statedb.DB, slug string) string {
	email := write.HarnessActor
	db.Get(`SELECT u.email FROM members m JOIN organizations o ON o.id = m.organization_id JOIN users u ON u.id = m.user_id WHERE o.slug = ? ORDER BY u.id LIMIT 1`, []any{slug}, &email)
	return email
}

func isMember(db statedb.DB, slug, email string) bool {
	return db.Has(`SELECT 1 FROM organizations o JOIN members m ON m.organization_id = o.id JOIN users u ON u.id = m.user_id WHERE o.slug = ? AND u.email_key = ?`,
		slug, Fold(email))
}

// requireActor refuses an actor who is neither a user nor the harness.
func requireActor(db statedb.DB, w write.Write) error {
	if w.Actor != write.HarnessActor && !isUser(db, w.Actor) {
		return fmt.Errorf("%w: the actor %q is no user", write.ErrReference, w.Actor)
	}
	return nil
}

func requireUser(db statedb.DB, email string) error {
	if !isUser(db, email) {
		return fmt.Errorf("%w: user %q", write.ErrReference, email)
	}
	return nil
}

// RequireMember refuses a user who isn't in the organisation, or an organisation there
// isn't.
func RequireMember(db statedb.DB, slug, email string) error {
	if err := RequireOrganization(db, slug); err != nil {
		return err
	}
	if !isMember(db, slug, email) {
		return fmt.Errorf("%w: %q is not a member of %s", write.ErrReference, email, slug)
	}
	return nil
}

// RequireOrganization refuses an organisation there isn't.
func RequireOrganization(db statedb.DB, slug string) error {
	if !db.Has(`SELECT 1 FROM organizations WHERE slug = ?`, slug) {
		return fmt.Errorf("%w: organization %q", write.ErrReference, slug)
	}
	return nil
}

// requireSelf refuses an actor who is neither the user nor the harness.
func requireSelf(w write.Write, email, what string) error {
	if w.Actor != write.HarnessActor && Fold(w.Actor) != Fold(email) {
		return fmt.Errorf("%w: %q can't %s for %q", write.ErrNotAllowed, w.Actor, what, email)
	}
	return nil
}

// RequireAdministrator refuses an actor who doesn't administer the organisation, the
// harness among them: for what Buildkite always says who did, and only a user can
// have. Every member administers, as no other role is modelled.
func RequireAdministrator(db statedb.DB, w write.Write, slug string) error {
	if err := RequireOrganization(db, slug); err != nil {
		return err
	}
	if !isMember(db, slug, w.Actor) {
		return fmt.Errorf("%w: %q doesn't administer %s", write.ErrNotAllowed, w.Actor, slug)
	}
	return nil
}
