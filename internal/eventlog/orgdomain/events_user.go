package orgdomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TypeUserEmailSet is the event type of a user's email address (card 067).
const TypeUserEmailSet eventlog.Type = "user_email_set"

func userPayloads() []eventlog.Payload {
	return []eventlog.Payload{UserEmailSet{}}
}

// EmailVisibility is whether a user's primary address is shown to others,
// as GET /user/emails names it. Only the primary address has one.
type EmailVisibility string

// Email visibilities.
const (
	EmailPublic  EmailVisibility = "public"
	EmailPrivate EmailVisibility = "private"
)

func (v EmailVisibility) valid() bool { return v == EmailPublic || v == EmailPrivate }

// NoreplyDomain is the domain of the address GitHub gives every account,
// <id>+<login>@users.noreply.github.com: derived from the account, never
// set (docs/rest-organisation.md).
const NoreplyDomain = "users.noreply.github.com"

// UserEmailSet is a user's email address as GitHub holds it: added and,
// if Verified, confirmed. How it got there (adding it, the mail GitHub sends,
// the click) is outside the model: GitHub's verification mail goes to a
// mailbox no test controls (docs/milestones-scope.md keeps adding one out).
// Telling the same address again replaces it.
//
// Primary makes it the account's primary address: the one before stops being
// primary and loses its visibility. A primary address must be verified and
// has a Visibility; any other has none.
type UserEmailSet struct {
	Login      string          `json:"login"`
	Email      string          `json:"email"`
	Primary    bool            `json:"primary,omitempty"`
	Verified   bool            `json:"verified,omitempty"`
	Visibility EmailVisibility `json:"visibility,omitempty"`
}

// EventType implements eventlog.Payload.
func (UserEmailSet) EventType() eventlog.Type { return TypeUserEmailSet }

// Valid refuses what is no address, or none that a user has, and one that is told to be what it
// can't be.
func (p UserEmailSet) Valid() error {
	local, domain, ok := strings.Cut(p.Email, "@")
	if !ok || local == "" || domain == "" || strings.ContainsAny(p.Email, " <>,") {
		return fmt.Errorf("%w: email address %q", eventlog.ErrInvalid, p.Email)
	}
	if strings.EqualFold(domain, NoreplyDomain) {
		return fmt.Errorf("%w: %q: the noreply address is derived from the account", eventlog.ErrInvalid, p.Email)
	}
	switch {
	case p.Primary && !p.Verified:
		return fmt.Errorf("%w: a primary address must be verified", eventlog.ErrInvalid)
	case p.Primary && !p.Visibility.valid():
		return fmt.Errorf("%w: a primary address is public or private, not %q", eventlog.ErrInvalid, p.Visibility)
	case !p.Primary && p.Visibility != "":
		return fmt.Errorf("%w: only the primary address has a visibility", eventlog.ErrInvalid)
	}
	return nil
}

// apply keeps who verified an address (OwnerByEmail).
func (p UserEmailSet) apply(d *Domain, _ eventlog.Event) {
	if d.verified[fold(p.Email)] == nil {
		d.verified[fold(p.Email)] = map[string]bool{}
	}
	d.verified[fold(p.Email)][fold(p.Login)] = p.Verified
}
