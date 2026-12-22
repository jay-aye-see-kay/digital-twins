package orgdomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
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

// social is the index of follows, keys and social accounts the rules read.
// Its maps are made on first use, so New needn't know them.
type social struct {
	follows  map[[2]string]bool // folded follower and target
	keys     map[int64]sshKey   // by database ID
	inUse    map[string]bool    // kind and key, as keyUse makes it
	accounts map[string][]string
}

type sshKey struct {
	owner string // folded
	use   string
}

func (d *Domain) socialIndex() *social {
	s := &d.social
	if s.follows == nil {
		s.follows, s.keys, s.inUse, s.accounts = map[[2]string]bool{}, map[int64]sshKey{}, map[string]bool{}, map[string][]string{}
	}
	return s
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

// checkFollow checks the parts of a follow and an unfollow they share: the
// follower is the actor, a user, and the target a user or an organisation
// other than the follower.
func checkFollow(d *Domain, ev eventlog.Event, login, target string) error {
	if _, err := d.user(login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(login) {
		return fmt.Errorf("%w: only %q can change whom they follow, not %q", eventlog.ErrNotAllowed, login, ev.Actor)
	}
	if d.users[fold(target)] == nil && d.orgs[fold(target)] == nil {
		return fmt.Errorf("%w: no user or organisation %q to follow", eventlog.ErrReference, target)
	}
	if fold(target) == fold(login) {
		return fmt.Errorf("%w: %q can't follow themselves", eventlog.ErrInvalid, login)
	}
	return nil
}

// FollowSelfMessage is both APIs' refusal to follow yourself, REST's 422
// and GraphQL's UNPROCESSABLE, in one place so they agree (believed:
// GitHub's description lists a 422 for users/follow, and no recording has
// the wording; it follows the block's, with no trailing period, as
// GitHub's REST messages have none).
const FollowSelfMessage = "You can't follow yourself"

func (p UserFollowed) check(d *Domain, ev eventlog.Event) error {
	if err := checkFollow(d, ev, p.Login, p.Target); err != nil {
		return err
	}
	if d.socialIndex().follows[[2]string{fold(p.Login), fold(p.Target)}] {
		return fmt.Errorf("%w: %q already follows %q", eventlog.ErrExists, p.Login, p.Target)
	}
	if d.Blocked(p.Target, p.Login) {
		// Believed (GitHub's docs on blocking a user: they can't follow you;
		// for an organisation's block, believed to hold the same).
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, ErrBlocked, p.Target, p.Login)
	}
	return nil
}

// unfollowBlocker is what a block does to follows: the blocked user stops
// following the blocker (GitHub's docs on blocking a user; believed for an
// organisation's block too). The blocker's own follow of the user stays
// (believed: the docs list only the blocked user's).
func (d *Domain) unfollowBlocker(blocker, user string) {
	delete(d.socialIndex().follows, [2]string{fold(user), fold(blocker)})
}

func (p UserFollowed) apply(d *Domain, _ eventlog.Event) {
	d.socialIndex().follows[[2]string{fold(p.Login), fold(p.Target)}] = true
}

// UserUnfollowed is a user no longer following a user or an organisation.
type UserUnfollowed struct {
	Login  string `json:"login"`
	Target string `json:"target"`
}

// EventType implements eventlog.Payload.
func (UserUnfollowed) EventType() eventlog.Type { return TypeUserUnfollowed }

func (p UserUnfollowed) check(d *Domain, ev eventlog.Event) error {
	if err := checkFollow(d, ev, p.Login, p.Target); err != nil {
		return err
	}
	if !d.socialIndex().follows[[2]string{fold(p.Login), fold(p.Target)}] {
		return fmt.Errorf("%w: %q doesn't follow %q", eventlog.ErrReference, p.Login, p.Target)
	}
	return nil
}

func (p UserUnfollowed) apply(d *Domain, _ eventlog.Event) {
	delete(d.socialIndex().follows, [2]string{fold(p.Login), fold(p.Target)})
}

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

// keyUse is a key in the use it was added for: GitHub refuses a key already
// in use for the same thing on any account ("key is already in use",
// GitHub's docs; believed for signing keys too).
func keyUse(use SSHKeyUse, k SSHKey) string { return string(use) + " " + string(k) }

func (p SSHKeyAdded) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.user(p.Login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.Login) {
		return fmt.Errorf("%w: only %q can add their keys, not %q", eventlog.ErrNotAllowed, p.Login, ev.Actor)
	}
	switch {
	case p.Use != SSHAuthentication && p.Use != SSHSigning:
		return fmt.Errorf("%w: an SSH key is for authentication or signing, not %q", eventlog.ErrInvalid, p.Use)
	case p.Use == SSHSigning && p.ReadOnly:
		return fmt.Errorf("%w: only an authentication key is read-only or not", eventlog.ErrInvalid)
	}
	k, err := ParseSSHKey(p.Key)
	if err != nil {
		return err
	}
	// A key in use is refused before a missing title is (captured:
	// org-writes-profile-1 014).
	if d.socialIndex().inUse[keyUse(p.Use, k)] {
		return fmt.Errorf("%w: the %s key is already in use", eventlog.ErrExists, p.Use)
	}
	if p.Title == "" {
		// GitHub's API takes a key without a title; what it then shows wasn't
		// seen, so the model doesn't take one (card 080 may).
		return fmt.Errorf("%w: a key has a title", eventlog.ErrInvalid)
	}
	return nil
}

func (p SSHKeyAdded) apply(d *Domain, ev eventlog.Event) {
	k, _ := ParseSSHKey(p.Key) // checked
	s := d.socialIndex()
	s.keys[ids.Database(ev.Seq)] = sshKey{owner: fold(p.Login), use: keyUse(p.Use, k)}
	s.inUse[keyUse(p.Use, k)] = true
}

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

// keyID is the database ID of the key the event names, if the user has it.
func (p SSHKeyRemoved) keyID(d *Domain) (int64, error) {
	s := d.socialIndex()
	switch {
	case (p.ID != 0) == (p.Key != ""):
		return 0, fmt.Errorf("%w: a key is removed by its ID or by its use and key, one of them", eventlog.ErrInvalid)
	case p.ID != 0:
		if k, ok := s.keys[p.ID]; ok && k.owner == fold(p.Login) {
			return p.ID, nil
		}
		return 0, fmt.Errorf("%w: %q has no SSH key %d", eventlog.ErrReference, p.Login, p.ID)
	}
	k, err := ParseSSHKey(p.Key)
	if err != nil {
		return 0, err
	}
	use := keyUse(p.Use, k)
	for id, key := range s.keys {
		if key.use == use && key.owner == fold(p.Login) {
			return id, nil // a key is in one use once, so at most one matches
		}
	}
	return 0, fmt.Errorf("%w: %q has no %s key %s", eventlog.ErrReference, p.Login, p.Use, p.Key)
}

func (p SSHKeyRemoved) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.user(p.Login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.Login) {
		return fmt.Errorf("%w: only %q can delete their keys, not %q", eventlog.ErrNotAllowed, p.Login, ev.Actor)
	}
	_, err := p.keyID(d)
	return err
}

func (p SSHKeyRemoved) apply(d *Domain, _ eventlog.Event) {
	id, _ := p.keyID(d) // checked
	s := d.socialIndex()
	delete(s.inUse, s.keys[id].use)
	delete(s.keys, id)
}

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

// checkSocial checks the parts of adding and removing social accounts they
// share: the actor's own profile, at least one URL, each an http or https
// URL, none twice.
func checkSocial(d *Domain, ev eventlog.Event, login string, urls []string) error {
	if _, err := d.user(login); err != nil {
		return err
	}
	if fold(ev.Actor) != fold(login) {
		return fmt.Errorf("%w: only %q can change their social accounts, not %q", eventlog.ErrNotAllowed, login, ev.Actor)
	}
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

func (p SocialAccountAdded) check(d *Domain, ev eventlog.Event) error {
	if err := checkSocial(d, ev, p.Login, p.URLs); err != nil {
		return err
	}
	have := d.socialIndex().accounts[fold(p.Login)]
	for _, u := range p.URLs {
		if slices.Contains(have, fold(u)) {
			return fmt.Errorf("%w: %q already links %q", eventlog.ErrExists, p.Login, u)
		}
	}
	if len(have)+len(p.URLs) > MaxSocialAccounts {
		return fmt.Errorf("%w: a profile has at most %d social accounts", eventlog.ErrInvalid, MaxSocialAccounts)
	}
	return nil
}

func (p SocialAccountAdded) apply(d *Domain, _ eventlog.Event) {
	s := d.socialIndex()
	for _, u := range p.URLs {
		s.accounts[fold(p.Login)] = append(s.accounts[fold(p.Login)], fold(u))
	}
}

// SocialAccountRemoved is a user taking social accounts off their profile,
// by their URLs (as GitHub's DELETE /user/social_accounts takes them),
// matched without regard to case.
type SocialAccountRemoved struct {
	Login string   `json:"login"`
	URLs  []string `json:"urls"`
}

// EventType implements eventlog.Payload.
func (SocialAccountRemoved) EventType() eventlog.Type { return TypeSocialAccountRemoved }

func (p SocialAccountRemoved) check(d *Domain, ev eventlog.Event) error {
	if err := checkSocial(d, ev, p.Login, p.URLs); err != nil {
		return err
	}
	for _, u := range p.URLs {
		if !slices.Contains(d.socialIndex().accounts[fold(p.Login)], fold(u)) {
			return fmt.Errorf("%w: %q has no social account %q", eventlog.ErrReference, p.Login, u)
		}
	}
	return nil
}

func (p SocialAccountRemoved) apply(d *Domain, _ eventlog.Event) {
	s := d.socialIndex()
	s.accounts[fold(p.Login)] = slices.DeleteFunc(s.accounts[fold(p.Login)], func(have string) bool {
		return slices.ContainsFunc(p.URLs, func(u string) bool { return fold(u) == have })
	})
}
