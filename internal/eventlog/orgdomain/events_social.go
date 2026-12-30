package orgdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for a user's follows, SSH keys and social accounts (card 068).
// Their writes (follow, unfollow, add and delete a key or a social account)
// are cards 079 and 080; seeded, they are the same events.
const (
	TypeUserFollowed         eventlog.Type = "user_followed"
	TypeUserUnfollowed       eventlog.Type = "user_unfollowed"
	TypeSSHKeyAdded          eventlog.Type = "ssh_key_added"
	TypeSSHKeyRemoved        eventlog.Type = "ssh_key_removed"
	TypeSocialAccountAdded   eventlog.Type = "social_account_added"
	TypeSocialAccountRemoved eventlog.Type = "social_account_removed"
)

func socialPayloads() []eventlog.Payload {
	return []eventlog.Payload{UserFollowed{}, UserUnfollowed{}, SSHKeyAdded{}, SSHKeyRemoved{}, SocialAccountAdded{}, SocialAccountRemoved{}}
}

// UserFollowed is a user following a user or an organisation (GitHub lets
// a user follow an organisation: GraphQL's followOrganization). The actor
// is the follower.
type UserFollowed struct {
	Login  string `json:"login"`
	Target string `json:"target"`
}

// EventType implements eventlog.Payload.
func (UserFollowed) EventType() eventlog.Type { return TypeUserFollowed }

// FollowSelfMessage is both APIs' refusal to follow yourself, REST's 422
// and GraphQL's UNPROCESSABLE, in one place so they agree (believed:
// GitHub's description lists a 422 for users/follow, and no recording has
// the wording; it follows the block's, with no trailing period, as
// GitHub's REST messages have none).
const FollowSelfMessage = "You can't follow yourself"

func (UserFollowed) apply(*Domain, eventlog.Event) {}

// UserUnfollowed is a user no longer following a user or an organisation.
type UserUnfollowed struct {
	Login  string `json:"login"`
	Target string `json:"target"`
}

// EventType implements eventlog.Payload.
func (UserUnfollowed) EventType() eventlog.Type { return TypeUserUnfollowed }

func (UserUnfollowed) apply(*Domain, eventlog.Event) {}

// SSHKeyUse is what a user's SSH key is for: authenticating git over SSH
// (GET /user/keys, GraphQL's User.publicKeys) or signing commits
// (GET /user/ssh_signing_keys). The same key may be added for both.
type SSHKeyUse string

// SSH key uses.
const (
	SSHAuthentication SSHKeyUse = "authentication"
	SSHSigning        SSHKeyUse = "signing"
)

// SSHKeyAdded is a user adding an SSH public key to their account. The
// key's database ID is the event's. Key is OpenSSH's one-line form; its
// comment is dropped (SSHKey). ReadOnly is the authentication key's
// read_only, as GitHub's key schema has it; a signing key has none.
type SSHKeyAdded struct {
	Login    string    `json:"login"`
	Use      SSHKeyUse `json:"use"`
	Title    string    `json:"title"`
	Key      string    `json:"key"`
	ReadOnly bool      `json:"read_only,omitempty"`
}

// EventType implements eventlog.Payload.
func (SSHKeyAdded) EventType() eventlog.Type { return TypeSSHKeyAdded }

// Valid refuses a use that there isn't, and a signing key that says it is read-only.
func (p SSHKeyAdded) Valid() error {
	switch {
	case p.Use != SSHAuthentication && p.Use != SSHSigning:
		return fmt.Errorf("%w: an SSH key is for authentication or signing, not %q", eventlog.ErrInvalid, p.Use)
	case p.Use == SSHSigning && p.ReadOnly:
		return fmt.Errorf("%w: only an authentication key is read-only or not", eventlog.ErrInvalid)
	}
	return nil
}

func (SSHKeyAdded) apply(*Domain, eventlog.Event) {}

// SSHKeyRemoved is a user deleting one of their SSH keys: by its database
// ID, as the API names it, or by its use and key, as a story may (an ID is
// the sequence number of the event that added the key, and a fidelity
// replay that lands writes elsewhere in the order moves it; the key's text
// doesn't move). Exactly one of the two is given.
type SSHKeyRemoved struct {
	Login string    `json:"login"`
	ID    int64     `json:"id,omitempty"`
	Use   SSHKeyUse `json:"use,omitempty"`
	Key   string    `json:"key,omitempty"`
}

// EventType implements eventlog.Payload.
func (SSHKeyRemoved) EventType() eventlog.Type { return TypeSSHKeyRemoved }

func (SSHKeyRemoved) apply(*Domain, eventlog.Event) {}

// SocialAccountAdded is a user adding links to social accounts to their
// profile: one or more, as REST's POST /user/social_accounts takes a list
// (card 080; one cause, so one event). The provider of each is derived from
// its URL (SocialProviderOf), never told. A profile holds at most
// MaxSocialAccounts.
type SocialAccountAdded struct {
	Login string   `json:"login"`
	URLs  []string `json:"urls"`
}

// EventType implements eventlog.Payload.
func (SocialAccountAdded) EventType() eventlog.Type { return TypeSocialAccountAdded }

// ValidSocialAccounts refuses a list of none, and one that has something other than an http or
// https URL, or one twice.
func ValidSocialAccounts(urls []string) error {
	if len(urls) == 0 {
		return fmt.Errorf("%w: no social account", eventlog.ErrInvalid)
	}
	for i, raw := range urls {
		if _, err := parseSocialURL(raw); err != nil {
			return err
		}
		if slices.ContainsFunc(urls[:i], func(u string) bool { return fold(u) == fold(raw) }) {
			// Believed: GitHub's answer to a list naming one account twice
			// wasn't seen.
			return fmt.Errorf("%w: %q is listed twice", eventlog.ErrInvalid, raw)
		}
	}
	return nil
}

func (SocialAccountAdded) apply(*Domain, eventlog.Event) {}

// SocialAccountRemoved is a user taking social accounts off their profile,
// by their URLs (as GitHub's DELETE /user/social_accounts takes them),
// matched without regard to case.
type SocialAccountRemoved struct {
	Login string   `json:"login"`
	URLs  []string `json:"urls"`
}

// EventType implements eventlog.Payload.
func (SocialAccountRemoved) EventType() eventlog.Type { return TypeSocialAccountRemoved }

func (SocialAccountRemoved) apply(*Domain, eventlog.Event) {}
