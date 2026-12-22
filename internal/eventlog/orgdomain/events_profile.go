package orgdomain

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of a user's own settings that card 080 writes: the primary
// email address's visibility, and the user's status.
const (
	TypeUserEmailVisibilitySet eventlog.Type = "user_email_visibility_set"
	TypeUserStatusChanged      eventlog.Type = "user_status_changed"
)

func profilePayloads() []eventlog.Payload {
	return []eventlog.Payload{UserEmailVisibilitySet{}, UserStatusChanged{}}
}

// UserEmailVisibilitySet is a user making their primary email address public
// or private (REST's PATCH /user/email/visibility). The user must have a
// primary address (UserEmailSet). What it does beyond GET /user/emails'
// visibility (GitHub's "Keep my email addresses private" also changes the
// address of web commits, and may refuse pushes that expose it) isn't
// modelled.
type UserEmailVisibilitySet struct {
	Login      string          `json:"login"`
	Visibility EmailVisibility `json:"visibility"`
}

// EventType implements eventlog.Payload.
func (UserEmailVisibilitySet) EventType() eventlog.Type { return TypeUserEmailVisibilitySet }

func (p UserEmailVisibilitySet) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.user(p.Login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.Login) {
		return fmt.Errorf("%w: only %q can set their email visibility, not %q", eventlog.ErrNotAllowed, p.Login, ev.Actor)
	}
	if p.Visibility != EmailPublic && p.Visibility != EmailPrivate {
		return fmt.Errorf("%w: an address is public or private, not %q", eventlog.ErrInvalid, p.Visibility)
	}
	if d.primaries[fold(p.Login)] == "" {
		return fmt.Errorf("%w: %q has no primary email address", eventlog.ErrReference, p.Login)
	}
	return nil
}

func (UserEmailVisibilitySet) apply(*Domain, eventlog.Event) {}

// UserStatusChanged is a user setting their status (GraphQL's
// changeUserStatus): an emoji, a message, whether they are of limited
// availability, when it stops showing (ExpiresAt, a visibility rule on the
// clock: the status is there, unread, once the clock passes it), and the
// organisation whose members alone may see it (Org, empty for everyone).
// A status with no emoji, no message and full availability clears it, and
// then has no expiry or organisation (believed: GitHub's docs on setting a
// status clear it by emptying it).
type UserStatusChanged struct {
	Login               string     `json:"login"`
	Emoji               string     `json:"emoji,omitempty"`
	Message             string     `json:"message,omitempty"`
	LimitedAvailability bool       `json:"limited_availability,omitempty"`
	ExpiresAt           *time.Time `json:"expires_at,omitempty"`
	Org                 string     `json:"org,omitempty"`
}

// Clears says whether the change clears the status.
func (p UserStatusChanged) Clears() bool {
	return p.Emoji == "" && p.Message == "" && !p.LimitedAvailability
}

// EventType implements eventlog.Payload.
func (UserStatusChanged) EventType() eventlog.Type { return TypeUserStatusChanged }

func (p UserStatusChanged) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.user(p.Login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.Login) {
		return fmt.Errorf("%w: only %q can set their status, not %q", eventlog.ErrNotAllowed, p.Login, ev.Actor)
	}
	// No length limit on the message: GitHub took one of 81 characters,
	// past its status form's 80 (org-writes-graphql 040); where it stops
	// isn't known.
	if p.Clears() && (p.ExpiresAt != nil || p.Org != "") {
		return fmt.Errorf("%w: a cleared status has no expiry or organisation", eventlog.ErrInvalid)
	}
	if p.Org == "" {
		return nil
	}
	o, err := d.org(p.Org)
	if err != nil {
		return err
	}
	// Believed: GitHub offers only the user's own organisations to limit a
	// status to.
	if m := o.members[fold(p.Login)]; m == nil || m.pending {
		return fmt.Errorf("%w: %q isn't a member of %q", eventlog.ErrInvalid, p.Login, p.Org)
	}
	return nil
}

func (UserStatusChanged) apply(*Domain, eventlog.Event) {}
