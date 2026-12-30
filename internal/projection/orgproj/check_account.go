package orgproj

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What users and organisations are held to: their accounts, what a user sets of their own, whom
// they follow and whom either blocks.

// checkLoginFree refuses a login that a user or an organisation has, or GitHub itself.
func checkLoginFree(db projection.DB, login string) error {
	if login == orgdomain.HarnessActor || orgdomain.IsWebFlow(login) || db.Has(`SELECT 1 FROM actors WHERE login_key = ?`, key(login)) {
		return fmt.Errorf("%w: login %q", eventlog.ErrExists, login)
	}
	return nil
}

func checkUserCreated(db projection.DB, ev eventlog.Event, p orgdomain.UserCreated) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if ev.Actor != p.Login {
		return fmt.Errorf("%w: a user is created by themselves, not %q", eventlog.ErrNotAllowed, ev.Actor)
	}
	return checkLoginFree(db, p.Login)
}

func checkOrgCreated(db projection.DB, ev eventlog.Event, p orgdomain.OrgCreated) error {
	if err := orgdomain.ValidLogin(p.Login); err != nil {
		return err
	}
	if ev.Actor != orgdomain.HarnessActor {
		if _, err := UserOf(db, ev); err != nil {
			return err
		}
	}
	return checkLoginFree(db, p.Login)
}

// self is the user whom a write names, or a refusal if there is none or somebody else does it.
// may is what only they can do.
func self(db projection.DB, ev eventlog.Event, login, may string) (user int64, err error) {
	user, _, err = userNamed(db, login)
	if err == nil && key(ev.Actor) != key(login) {
		err = fmt.Errorf("%w: only %q can %s, not %q", eventlog.ErrNotAllowed, login, may, ev.Actor)
	}
	return user, err
}

func checkUserProfileChanged(db projection.DB, ev eventlog.Event, p orgdomain.UserProfileChanged) error {
	if _, err := self(db, ev, p.Login, "edit their profile"); err != nil {
		return err
	}
	return checkChanges(p)
}

// checkChanges refuses a write that sets none of its fields.
func checkChanges(p any) error {
	if !orgdomain.AnySet(p) {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	return nil
}

func checkUserTwoFactorSet(db projection.DB, ev eventlog.Event, p orgdomain.UserTwoFactorSet) error {
	if _, err := self(db, ev, p.Login, "set their two-factor authentication"); err != nil {
		return err
	}
	return p.Method.Valid()
}

func checkUserFlagged(db projection.DB, ev eventlog.Event, p orgdomain.UserFlagged) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) flags an account, not %q", eventlog.ErrNotAllowed, orgdomain.HarnessActor, ev.Actor)
	}
	_, _, err := userNamed(db, p.Login)
	return err
}

func checkOrgProfileChanged(db projection.DB, ev eventlog.Event, p orgdomain.OrgProfileChanged) error {
	if _, err := ownedOrg(db, ev, p.Org); err != nil {
		return err
	}
	return checkChanges(p)
}

func checkOrgSettingChanged(db projection.DB, ev eventlog.Event, p orgdomain.OrgSettingChanged) error {
	if _, err := ownedOrg(db, ev, p.Org); err != nil {
		return err
	}
	return p.Valid()
}

// checkOrgPlanSet is all but the rules that the plan has to have, which prproj says.
func checkOrgPlanSet(db projection.DB, ev eventlog.Event, p orgdomain.OrgPlanSet) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness sets a plan, not %q", eventlog.ErrNotAllowed, ev.Actor)
	}
	if _, err := InOrg(db, ev, p.Org); err != nil {
		return err
	}
	return p.Valid()
}

func checkUserEmailSet(db projection.DB, ev eventlog.Event, p orgdomain.UserEmailSet) error {
	if _, err := self(db, ev, p.Login, "set their email addresses"); err != nil {
		return err
	}
	return p.Valid()
}

func checkUserEmailVisibilitySet(db projection.DB, ev eventlog.Event, p orgdomain.UserEmailVisibilitySet) error {
	user, err := self(db, ev, p.Login, "set their email visibility")
	if err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM emails WHERE user_id = ? AND is_primary`, user) {
		return fmt.Errorf("%w: %q has no primary email address", eventlog.ErrReference, p.Login)
	}
	return nil
}

func checkUserStatusChanged(db projection.DB, ev eventlog.Event, p orgdomain.UserStatusChanged) error {
	if _, err := self(db, ev, p.Login, "set their status"); err != nil {
		return err
	}
	if err := p.Valid(); err != nil || p.Org == "" {
		return err
	}
	o, err := InOrg(db, ev, p.Org)
	if err == nil && o.Role == "" { // believed: GitHub offers only the user's own organisations to limit a status to
		err = fmt.Errorf("%w: %q isn't a member of %q", eventlog.ErrInvalid, p.Login, p.Org)
	}
	return err
}

// following is a user and whom they start or stop following, a user or an organisation, and
// whether they do now, or a refusal of what either is asked.
func following(db projection.DB, ev eventlog.Event, login, target string) (user, whom int64, follows bool, err error) {
	if user, err = self(db, ev, login, "change whom they follow"); err != nil {
		return 0, 0, false, err
	}
	if !db.Get(`SELECT id, EXISTS (SELECT 1 FROM follows WHERE follower_id = ? AND target_id = actors.id) FROM actors WHERE login_key = ? AND kind <> 'Bot'`,
		[]any{user, key(target)}, &whom, &follows) {
		return 0, 0, false, fmt.Errorf("%w: no user or organisation %q to follow", eventlog.ErrReference, target)
	}
	if whom == user {
		return 0, 0, false, fmt.Errorf("%w: %q can't follow themselves", eventlog.ErrInvalid, login)
	}
	return user, whom, follows, nil
}

func checkUserFollowed(db projection.DB, ev eventlog.Event, p orgdomain.UserFollowed) error {
	user, whom, follows, err := following(db, ev, p.Login, p.Target)
	switch {
	case err != nil:
		return err
	case follows:
		return fmt.Errorf("%w: %q already follows %q", eventlog.ErrExists, p.Login, p.Target)
	case blocked(db, whom, user):
		// Believed (GitHub's docs on blocking a user: they can't follow you;
		// for an organisation's block, believed to hold the same).
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, orgdomain.ErrBlocked, p.Target, p.Login)
	}
	return nil
}

func checkUserUnfollowed(db projection.DB, ev eventlog.Event, p orgdomain.UserUnfollowed) error {
	_, _, follows, err := following(db, ev, p.Login, p.Target)
	if err == nil && !follows {
		err = fmt.Errorf("%w: %q doesn't follow %q", eventlog.ErrReference, p.Login, p.Target)
	}
	return err
}

func checkSSHKeyAdded(db projection.DB, ev eventlog.Event, p orgdomain.SSHKeyAdded) error {
	if _, err := self(db, ev, p.Login, "add their keys"); err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	k, err := orgdomain.ParseSSHKey(p.Key)
	if err != nil {
		return err
	}
	// GitHub refuses a key in use for the same thing on any account ("key is already in use",
	// its docs; believed for signing keys too), and does so before it refuses a missing title
	// (captured: org-writes-profile-1 014).
	if db.Has(`SELECT 1 FROM ssh_keys WHERE key = ? AND use = ?`, string(k), string(p.Use)) {
		return fmt.Errorf("%w: the %s key is already in use", eventlog.ErrExists, p.Use)
	}
	if p.Title == "" {
		// GitHub's API takes a key without a title; what it then shows wasn't
		// seen, so the model doesn't take one (card 080 may).
		return fmt.Errorf("%w: a key has a title", eventlog.ErrInvalid)
	}
	return nil
}

func checkSSHKeyRemoved(db projection.DB, ev eventlog.Event, p orgdomain.SSHKeyRemoved) error {
	user, err := self(db, ev, p.Login, "delete their keys")
	switch {
	case err != nil:
		return err
	case (p.ID != 0) == (p.Key != ""):
		return fmt.Errorf("%w: a key is removed by its ID or by its use and key, one of them", eventlog.ErrInvalid)
	case p.ID != 0:
		if !db.Has(`SELECT 1 FROM ssh_keys WHERE id = ? AND user_id = ?`, p.ID, user) {
			return fmt.Errorf("%w: %q has no SSH key %d", eventlog.ErrReference, p.Login, p.ID)
		}
		return nil
	}
	k, err := orgdomain.ParseSSHKey(p.Key)
	if err == nil && !db.Has(`SELECT 1 FROM ssh_keys WHERE key = ? AND use = ? AND user_id = ?`, string(k), string(p.Use), user) {
		err = fmt.Errorf("%w: %q has no %s key %s", eventlog.ErrReference, p.Login, p.Use, p.Key)
	}
	return err
}

// firstSocialAccount is the first of the URLs that the user links already, or else that they don't.
func firstSocialAccount(db projection.DB, user int64, urls []string, linked bool) (which string, found bool) {
	for _, u := range urls {
		if db.Has(`SELECT 1 FROM social_accounts WHERE user_id = ? AND url_key = ?`, user, key(u)) == linked {
			return u, true
		}
	}
	return "", false
}

func checkSocialAccountAdded(db projection.DB, ev eventlog.Event, p orgdomain.SocialAccountAdded) error {
	user, err := self(db, ev, p.Login, "change their social accounts")
	if err != nil {
		return err
	}
	if err := orgdomain.ValidSocialAccounts(p.URLs); err != nil {
		return err
	}
	if u, found := firstSocialAccount(db, user, p.URLs, true); found {
		return fmt.Errorf("%w: %q already links %q", eventlog.ErrExists, p.Login, u)
	}
	var have int
	db.Get(`SELECT count(*) FROM social_accounts WHERE user_id = ?`, []any{user}, &have)
	if have+len(p.URLs) > orgdomain.MaxSocialAccounts {
		return fmt.Errorf("%w: a profile has at most %d social accounts", eventlog.ErrInvalid, orgdomain.MaxSocialAccounts)
	}
	return nil
}

func checkSocialAccountRemoved(db projection.DB, ev eventlog.Event, p orgdomain.SocialAccountRemoved) error {
	user, err := self(db, ev, p.Login, "change their social accounts")
	if err != nil {
		return err
	}
	if err := orgdomain.ValidSocialAccounts(p.URLs); err != nil {
		return err
	}
	if u, found := firstSocialAccount(db, user, p.URLs, false); found {
		return fmt.Errorf("%w: %q has no social account %q", eventlog.ErrReference, p.Login, u)
	}
	return nil
}

// block is who blocks, or stops blocking, and whom, and whether they do now.
type block struct {
	blocker, user int64
	name          string // the blocker's
	stands        bool
}

// blocking is the block that a write is about, or a refusal of who may not write it: an
// organisation's owner does, or the user for themselves.
func blocking(db projection.DB, ev eventlog.Event, blocker, user string) (b block, err error) {
	if db.Get(`SELECT id, login FROM actors WHERE login_key = ? AND kind = 'Organization'`, []any{key(blocker)}, &b.blocker, &b.name) {
		if _, err := ownedOrg(db, ev, blocker); err != nil {
			return b, err
		}
	} else {
		by, err := UserOf(db, ev)
		if err != nil {
			return b, err
		}
		if b.blocker, b.name, err = userNamed(db, blocker); err != nil {
			return b, err
		}
		if b.blocker != by.ID {
			return b, fmt.Errorf("%w: only %q can block for themselves, not %q", eventlog.ErrNotAllowed, blocker, ev.Actor)
		}
	}
	b.user, _, err = userNamed(db, user)
	b.stands = err == nil && blocked(db, b.blocker, b.user)
	return b, err
}

func checkUserBlocked(db projection.DB, ev eventlog.Event, p orgdomain.UserBlocked) error {
	b, err := blocking(db, ev, p.Blocker, p.User)
	switch {
	case err != nil:
		return err
	case b.user == b.blocker:
		return fmt.Errorf("%w: %q can't block themselves", eventlog.ErrInvalid, p.User)
	case b.stands:
		return fmt.Errorf("%w: %s has already blocked %q", eventlog.ErrExists, p.Blocker, p.User)
	case db.Has(`SELECT 1 FROM memberships WHERE org_id = ? AND user_id = ? AND state = 'active'`, b.blocker, b.user):
		return fmt.Errorf("%w: %q is a member of %s", eventlog.ErrInvalid, p.User, b.name)
	}
	return nil
}

func checkUserUnblocked(db projection.DB, ev eventlog.Event, p orgdomain.UserUnblocked) error {
	b, err := blocking(db, ev, p.Blocker, p.User)
	if err == nil && !b.stands {
		err = fmt.Errorf("%w: %s hasn't blocked %q", eventlog.ErrReference, p.Blocker, p.User)
	}
	return err
}
