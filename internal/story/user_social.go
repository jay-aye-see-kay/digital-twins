package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Existing is a handle on a user the story has already created, for the
// steps a user takes (Follow, SSHKey and the rest).
func (w *World) Existing(login string) *User { return &User{w: w, login: login} }

// Follow has the user follow a user or an organisation (card 068).
func (u *User) Follow(target string) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.UserFollowed{Login: u.login, Target: target})
	return u
}

// Unfollow has the user stop following a user or an organisation.
func (u *User) Unfollow(target string) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.UserUnfollowed{Login: u.login, Target: target})
	return u
}

// SSHKey has the user add an SSH public key, for authentication or signing,
// and returns its database ID (for RemoveSSHKey), 0 once the story has
// failed.
func (u *User) SSHKey(use orgdomain.SSHKeyUse, title, key string) int64 {
	u.w.settle()
	ev := u.w.emitEvent(u.login, orgdomain.SSHKeyAdded{Login: u.login, Use: use, Title: title, Key: key})
	if ev.Seq == 0 {
		return 0
	}
	return ids.Database(ev.Seq)
}

// RemoveSSHKey has the user delete one of their SSH keys by its ID.
func (u *User) RemoveSSHKey(id int64) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.SSHKeyRemoved{Login: u.login, ID: id})
	return u
}

// RemoveSSHKeyText has the user delete their key in the given use, named by
// its text rather than its ID: for a story whose IDs may move under a
// fidelity replay (orgdomain.SSHKeyRemoved).
func (u *User) RemoveSSHKeyText(use orgdomain.SSHKeyUse, key string) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.SSHKeyRemoved{Login: u.login, Use: use, Key: key})
	return u
}

// SocialAccount has the user add a social account to their profile.
func (u *User) SocialAccount(url string) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.SocialAccountAdded{Login: u.login, URLs: []string{url}})
	return u
}

// RemoveSocialAccount has the user take a social account off their profile.
func (u *User) RemoveSocialAccount(url string) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.SocialAccountRemoved{Login: u.login, URLs: []string{url}})
	return u
}
