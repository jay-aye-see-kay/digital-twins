package orgdb

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// Reads of users beyond their account (card 067): the rest of the profile,
// GitHub's list of every account, the email addresses and the organisations
// a viewer may see a user in.

// Profile is the part of a user's profile that actors has no column for,
// each nil until set: GET /users/{username}'s company, blog,
// twitter_username and hireable, and GraphQL's pronouns. An organisation and
// a bot have none set.
type Profile struct {
	Company, Blog, TwitterUsername, Pronouns *string
	Hireable                                 *bool
}

// Profile returns the profile of the account with the database ID: the zero
// Profile for one that never set these fields, an organisation or a bot.
func (r *Reader) Profile(ctx context.Context, id int64) (Profile, error) {
	var p Profile
	_, err := queryAll(ctx, r.db, func(rows *sql.Rows) (any, error) {
		return nil, rows.Scan(&p.Company, &p.Blog, &p.TwitterUsername, &p.Hireable, &p.Pronouns)
	}, `SELECT company, blog, twitter_username, hireable, pronouns FROM profiles WHERE user_id = ?`, id)
	return p, err
}

// AllAccounts is GitHub's list of every account, users and organisations
// alike ("This list includes personal user accounts and organization
// accounts", GitHub's description of GET /users), in the order of their IDs,
// from the first with an ID above since: at most limit of them, and whether
// there are more. Bots aren't listed (believed: no capture lists one, and a
// bot shares its App's ID in the twin).
func (r *Reader) AllAccounts(ctx context.Context, since int64, limit int) ([]Account, bool, error) {
	rows, err := queryAll(ctx, r.db, byRow(scanAccount),
		`SELECT `+accountColumns+` FROM actors a WHERE a.kind IN ('User', 'Organization') AND a.id > ? ORDER BY a.id LIMIT ?`,
		since, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list all accounts: %w", err)
	}
	if len(rows) > limit {
		return rows[:limit], true, nil
	}
	return rows, false, nil
}

// Email is one of a user's email addresses as GET /user/emails lists it.
// Visibility is the primary address's ("public" or "private") and nil for
// every other.
type Email struct {
	Email             string
	Primary, Verified bool
	Visibility        *string
}

// Noreply is the address GitHub gives every account, from its ID and login:
// <id>+<login>@users.noreply.github.com (believed, GitHub's documented form
// for accounts created since July 2017; older accounts have
// <login>@users.noreply.github.com, which no account the twin tells needs).
func Noreply(a Actor) string {
	return strconv.FormatInt(a.ID, 10) + "+" + a.Login + "@" + orgdomain.NoreplyDomain
}

// Emails lists a user's email addresses: the primary first, then the others
// in the order they were told. The noreply address isn't one of them
// (captured: PATCH /user/email/visibility lists only alpha's own address,
// public or private, org-writes-profile-1 008 and 009).
func (r *Reader) Emails(ctx context.Context, a Account) ([]Email, error) {
	return queryAll(ctx, r.db, func(rows *sql.Rows) (Email, error) {
		var e Email
		return e, rows.Scan(&e.Email, &e.Primary, &e.Verified, &e.Visibility)
	}, `SELECT email, is_primary, verified, visibility FROM emails WHERE user_id = ? ORDER BY is_primary DESC, seq`, a.ID)
}

// PublicEmails is the user's primary address if its visibility is public,
// else none: what GET /user/public_emails lists (believed from GitHub's
// description; captured only empty).
func (r *Reader) PublicEmails(ctx context.Context, a Account) ([]Email, error) {
	all, err := r.Emails(ctx, a)
	if err != nil {
		return nil, err
	}
	var out []Email
	for _, e := range all {
		if e.Visibility != nil && *e.Visibility == string(orgdomain.EmailPublic) {
			out = append(out, e)
		}
	}
	return out, nil
}

// UserOrg is the organisation with the login if the user is an active member
// of it that the viewer may see them in, as UserOrgs decides, and ErrNotFound
// otherwise: GraphQL's User.organization(login:).
func (r *Reader) UserOrg(ctx context.Context, v Viewer, user, login string) (Org, error) {
	const viewer = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	cond := strings.Join([]string{
		`a.login_key = ?`,
		`EXISTS (SELECT 1 FROM memberships m WHERE m.org_id = a.id AND m.state = 'active'
			AND m.user_id = (SELECT id FROM actors WHERE login_key = ? AND kind = 'User')
			AND (m.public = 1 OR m.user_id = ` + viewer + ` OR EXISTS (SELECT 1 FROM memberships vm
				WHERE vm.org_id = m.org_id AND vm.user_id = ` + viewer + ` AND vm.state = 'active')))`,
	}, " AND ")
	return lookup(ctx, r.db, fmt.Sprintf("organization %q of user %q", login, user), scanOrg, `SELECT `+orgColumns+orgFrom+` WHERE `+cond,
		key(string(v)), key(string(v)), key(login), key(user), key(string(v)), key(string(v)))
}

// UserPrivate is what GitHub shows a user of their own account beyond the
// profile, on GET /user and PATCH /user to a token with the user scope
// (captured: org-writes profile-1, alpha).
type UserPrivate struct {
	// PrivateRepos counts the private repositories the user owns: REST's
	// total_private_repos and owned_private_repos (believed equal: no
	// capture tells them apart).
	PrivateRepos int
	// Collaborators counts the distinct users with a direct grant on any of
	// the user's private repositories (believed, as an organisation's).
	Collaborators int
	// DiskUsage is the sum of the user's repositories' sizes, in KB (as an
	// organisation's).
	DiskUsage int
	// TwoFactor is whether the user has two-factor authentication on.
	TwoFactor bool
}

// UserPrivate reads the user id's private counts.
func (r *Reader) UserPrivate(ctx context.Context, id int64) (UserPrivate, error) {
	return lookup(ctx, r.db, fmt.Sprintf("user %d", id), func(scan scanFunc) (UserPrivate, error) {
		var u UserPrivate
		var method orgdomain.TwoFactor
		err := scan(&u.PrivateRepos, &u.Collaborators, &u.DiskUsage, &method)
		u.TwoFactor = method != orgdomain.TwoFactorOff
		return u, err
	}, `SELECT
			(SELECT COUNT(*) FROM repos WHERE owner_id = a.id AND visibility = 'private'),
			(SELECT COUNT(DISTINCT c.user_id) FROM collaborations c JOIN repos r ON r.id = c.repo_id
				WHERE r.owner_id = a.id AND r.visibility = 'private' AND c.user_id != a.id),
			(SELECT COALESCE(SUM(size), 0) FROM repos WHERE owner_id = a.id),
			`+twoFactorOf+`
		FROM actors a WHERE a.id = ?`, id)
}
