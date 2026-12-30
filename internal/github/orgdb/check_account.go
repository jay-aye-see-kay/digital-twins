package orgdb

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What users and organisations are held to: their accounts, what a user sets of their own, whom
// they follow and whom either blocks.

// checkLoginFree refuses a login that a user or an organisation has, or GitHub itself.
func checkLoginFree(db statedb.DB, login string) error {
	if login == orgdomain.HarnessActor || orgdomain.IsWebFlow(login) || db.Has(`SELECT 1 FROM actors WHERE login_key = ?`, key(login)) {
		return fmt.Errorf("%w: login %q", write.ErrExists, login)
	}
	return nil
}

func checkUserCreated(db statedb.DB, w write.Write, p orgdomain.UserCreated) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if w.Actor != p.Login {
		return fmt.Errorf("%w: a user is created by themselves, not %q", write.ErrNotAllowed, w.Actor)
	}
	return checkLoginFree(db, p.Login)
}

func checkOrgCreated(db statedb.DB, w write.Write, p orgdomain.OrgCreated) error {
	if err := orgdomain.ValidLogin(p.Login); err != nil {
		return err
	}
	if w.Actor != orgdomain.HarnessActor {
		if _, err := UserOf(db, w); err != nil {
			return err
		}
	}
	return checkLoginFree(db, p.Login)
}

// self is the user whom a write names, or a refusal if there is none or somebody else does it.
// may is what only they can do.
func self(db statedb.DB, w write.Write, login, may string) (user int64, err error) {
	user, _, err = userNamed(db, login)
	if err == nil && key(w.Actor) != key(login) {
		err = fmt.Errorf("%w: only %q can %s, not %q", write.ErrNotAllowed, login, may, w.Actor)
	}
	return user, err
}

func checkUserProfileChanged(db statedb.DB, w write.Write, p orgdomain.UserProfileChanged) error {
	if _, err := self(db, w, p.Login, "edit their profile"); err != nil {
		return err
	}
	return p.Valid()
}

// checkChanges refuses a write that sets none of its fields.
func checkChanges(p any) error {
	if !orgdomain.AnySet(p) {
		return fmt.Errorf("%w: changes nothing", write.ErrInvalid)
	}
	return nil
}

func checkUserTwoFactorSet(db statedb.DB, w write.Write, p orgdomain.UserTwoFactorSet) error {
	if _, err := self(db, w, p.Login, "set their two-factor authentication"); err != nil {
		return err
	}
	return p.Method.Valid()
}

func checkUserFlagged(db statedb.DB, w write.Write, p orgdomain.UserFlagged) error {
	if w.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) flags an account, not %q", write.ErrNotAllowed, orgdomain.HarnessActor, w.Actor)
	}
	_, _, err := userNamed(db, p.Login)
	return err
}

func checkOrgProfileChanged(db statedb.DB, w write.Write, p orgdomain.OrgProfileChanged) error {
	if _, err := ownedOrg(db, w, p.Org); err != nil {
		return err
	}
	return checkChanges(p)
}

func checkOrgSettingChanged(db statedb.DB, w write.Write, p orgdomain.OrgSettingChanged) error {
	if _, err := ownedOrg(db, w, p.Org); err != nil {
		return err
	}
	return p.Valid()
}

// checkOrgPlanSet is all but the rules that the plan has to have, which prdb says.
func checkOrgPlanSet(db statedb.DB, w write.Write, p orgdomain.OrgPlanSet) error {
	if w.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness sets a plan, not %q", write.ErrNotAllowed, w.Actor)
	}
	if _, err := InOrg(db, w, p.Org); err != nil {
		return err
	}
	return p.Valid()
}

func checkUserEmailSet(db statedb.DB, w write.Write, p orgdomain.UserEmailSet) error {
	if _, err := self(db, w, p.Login, "set their email addresses"); err != nil {
		return err
	}
	return p.Valid()
}

func checkUserEmailVisibilitySet(db statedb.DB, w write.Write, p orgdomain.UserEmailVisibilitySet) error {
	user, err := self(db, w, p.Login, "set their email visibility")
	if err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM emails WHERE user_id = ? AND is_primary`, user) {
		return fmt.Errorf("%w: %q has no primary email address", write.ErrReference, p.Login)
	}
	return nil
}

func checkUserStatusChanged(db statedb.DB, w write.Write, p orgdomain.UserStatusChanged) error {
	if _, err := self(db, w, p.Login, "set their status"); err != nil {
		return err
	}
	if err := p.Valid(); err != nil || p.Org == "" {
		return err
	}
	o, err := InOrg(db, w, p.Org)
	if err == nil && o.Role == "" { // believed: GitHub offers only the user's own organisations to limit a status to
		err = fmt.Errorf("%w: %q isn't a member of %q", write.ErrInvalid, p.Login, p.Org)
	}
	return err
}

// following is a user and whom they start or stop following, a user or an organisation, and
// whether they do now, or a refusal of what either is asked.
func following(db statedb.DB, w write.Write, login, target string) (user, whom int64, follows bool, err error) {
	if user, err = self(db, w, login, "change whom they follow"); err != nil {
		return 0, 0, false, err
	}
	if !db.Get(`SELECT id, EXISTS (SELECT 1 FROM follows WHERE follower_id = ? AND target_id = actors.id) FROM actors WHERE login_key = ? AND kind <> 'Bot'`,
		[]any{user, key(target)}, &whom, &follows) {
		return 0, 0, false, fmt.Errorf("%w: no user or organisation %q to follow", write.ErrReference, target)
	}
	if whom == user {
		return 0, 0, false, fmt.Errorf("%w: %q can't follow themselves", write.ErrInvalid, login)
	}
	return user, whom, follows, nil
}

func checkUserFollowed(db statedb.DB, w write.Write, p orgdomain.UserFollowed) error {
	user, whom, follows, err := following(db, w, p.Login, p.Target)
	switch {
	case err != nil:
		return err
	case follows:
		return fmt.Errorf("%w: %q already follows %q", write.ErrExists, p.Login, p.Target)
	case blocked(db, whom, user):
		// Believed (GitHub's docs on blocking a user: they can't follow you;
		// for an organisation's block, believed to hold the same).
		return fmt.Errorf("%w: %w: %s has blocked %q", write.ErrInvalid, orgdomain.ErrBlocked, p.Target, p.Login)
	}
	return nil
}

func checkUserUnfollowed(db statedb.DB, w write.Write, p orgdomain.UserUnfollowed) error {
	_, _, follows, err := following(db, w, p.Login, p.Target)
	if err == nil && !follows {
		err = fmt.Errorf("%w: %q doesn't follow %q", write.ErrReference, p.Login, p.Target)
	}
	return err
}

func checkSSHKeyAdded(db statedb.DB, w write.Write, p orgdomain.SSHKeyAdded) error {
	if _, err := self(db, w, p.Login, "add their keys"); err != nil {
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
		return fmt.Errorf("%w: the %s key is already in use", write.ErrExists, p.Use)
	}
	if p.Title == "" {
		// GitHub's API takes a key without a title; what it then shows wasn't
		// seen, so the model doesn't take one (card 080 may).
		return fmt.Errorf("%w: a key has a title", write.ErrInvalid)
	}
	return nil
}

func checkSSHKeyRemoved(db statedb.DB, w write.Write, p orgdomain.SSHKeyRemoved) error {
	user, err := self(db, w, p.Login, "delete their keys")
	switch {
	case err != nil:
		return err
	case (p.ID != 0) == (p.Key != ""):
		return fmt.Errorf("%w: a key is removed by its ID or by its use and key, one of them", write.ErrInvalid)
	case p.ID != 0:
		if !db.Has(`SELECT 1 FROM ssh_keys WHERE id = ? AND user_id = ?`, p.ID, user) {
			return fmt.Errorf("%w: %q has no SSH key %d", write.ErrReference, p.Login, p.ID)
		}
		return nil
	}
	k, err := orgdomain.ParseSSHKey(p.Key)
	if err == nil && !db.Has(`SELECT 1 FROM ssh_keys WHERE key = ? AND use = ? AND user_id = ?`, string(k), string(p.Use), user) {
		err = fmt.Errorf("%w: %q has no %s key %s", write.ErrReference, p.Login, p.Use, p.Key)
	}
	return err
}

// firstSocialAccount is the first of the URLs that the user links already, or else that they don't.
func firstSocialAccount(db statedb.DB, user int64, urls []string, linked bool) (which string, found bool) {
	for _, u := range urls {
		if db.Has(`SELECT 1 FROM social_accounts WHERE user_id = ? AND url_key = ?`, user, key(u)) == linked {
			return u, true
		}
	}
	return "", false
}

func checkSocialAccountAdded(db statedb.DB, w write.Write, p orgdomain.SocialAccountAdded) error {
	user, err := self(db, w, p.Login, "change their social accounts")
	if err != nil {
		return err
	}
	if err := orgdomain.ValidSocialAccounts(p.URLs); err != nil {
		return err
	}
	if u, found := firstSocialAccount(db, user, p.URLs, true); found {
		return fmt.Errorf("%w: %q already links %q", write.ErrExists, p.Login, u)
	}
	var have int
	db.Get(`SELECT count(*) FROM social_accounts WHERE user_id = ?`, []any{user}, &have)
	if have+len(p.URLs) > orgdomain.MaxSocialAccounts {
		return fmt.Errorf("%w: a profile has at most %d social accounts", write.ErrInvalid, orgdomain.MaxSocialAccounts)
	}
	return nil
}

func checkSocialAccountRemoved(db statedb.DB, w write.Write, p orgdomain.SocialAccountRemoved) error {
	user, err := self(db, w, p.Login, "change their social accounts")
	if err != nil {
		return err
	}
	if err := orgdomain.ValidSocialAccounts(p.URLs); err != nil {
		return err
	}
	if u, found := firstSocialAccount(db, user, p.URLs, false); found {
		return fmt.Errorf("%w: %q has no social account %q", write.ErrReference, p.Login, u)
	}
	return nil
}

// blockerOf is an organisation or a user, for who may write its blocks: an owner, or the user
// themselves.
func blockerOf(db statedb.DB, w write.Write, login string) (id int64, name string, err error) {
	if db.Has(`SELECT 1 FROM orgs g JOIN actors o ON o.id = g.actor_id WHERE o.login_key = ?`, key(login)) {
		o, err := ownedOrg(db, w, login)
		return o.ID, o.Login, err
	}
	by, err := UserOf(db, w)
	if err != nil {
		return 0, "", err
	}
	id, name, err = userNamed(db, login)
	if err == nil && id != by.ID {
		err = fmt.Errorf("%w: only %q can block for themselves, not %q", write.ErrNotAllowed, login, w.Actor)
	}
	return id, name, err
}

func checkUserBlocked(db statedb.DB, w write.Write, p orgdomain.UserBlocked) error {
	blocker, name, err := blockerOf(db, w, p.Blocker)
	if err != nil {
		return err
	}
	user, _, err := userNamed(db, p.User)
	switch {
	case err != nil:
		return err
	case user == blocker:
		return fmt.Errorf("%w: %q can't block themselves", write.ErrInvalid, p.User)
	case blocked(db, blocker, user):
		return fmt.Errorf("%w: %s has already blocked %q", write.ErrExists, p.Blocker, p.User)
	case db.Has(`SELECT 1 FROM memberships WHERE org_id = ? AND user_id = ? AND state = 'active'`, blocker, user):
		return fmt.Errorf("%w: %q is a member of %s", write.ErrInvalid, p.User, name)
	}
	return nil
}

func checkUserUnblocked(db statedb.DB, w write.Write, p orgdomain.UserUnblocked) error {
	blocker, _, err := blockerOf(db, w, p.Blocker)
	if err != nil {
		return err
	}
	user, _, err := userNamed(db, p.User)
	if err == nil && !blocked(db, blocker, user) {
		err = fmt.Errorf("%w: %s hasn't blocked %q", write.ErrReference, p.Blocker, p.User)
	}
	return err
}
