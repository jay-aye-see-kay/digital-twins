package story

import "github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"

// Profile has the user edit their profile: the fields p sets change (its
// Login is the user's).
func (u *User) Profile(p orgdomain.UserProfileChanged) *User {
	u.w.settle()
	p.Login = u.login
	u.w.emit(u.login, p)
	return u
}

// PrimaryEmail gives the user a verified primary address, public or private.
func (u *User) PrimaryEmail(email string, visibility orgdomain.EmailVisibility) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.UserEmailSet{Login: u.login, Email: email, Primary: true, Verified: true, Visibility: visibility})
	return u
}

// OtherEmail gives the user another address, verified or not.
func (u *User) OtherEmail(email string, verified bool) *User {
	u.w.settle()
	u.w.emit(u.login, orgdomain.UserEmailSet{Login: u.login, Email: email, Verified: verified})
	return u
}
