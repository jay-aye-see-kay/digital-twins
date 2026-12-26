package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Reads REST needs beyond what GraphQL shares with it: a user's memberships
// (including pending ones), who is a member, invitations, outside
// collaborators, one collaborator's permission, the viewer's own repositories
// and an installation's. The visibility rules are decided here, once, as for
// the reads GraphQL uses; the statuses they become are REST's.

// Membership states, as REST's state.
const (
	StateActive  = "active"
	StatePending = "pending"
)

// Membership is a user's relationship to an organisation, active or pending.
type Membership struct {
	Org, User Account
	Role      orgdomain.Role
	State     string
	// Public is true if the member made their membership public.
	Public bool
}

// MemberCheck is the answer to "is this user a member of the organisation".
type MemberCheck int

// Answers. MemberUnseen is for a viewer who can't see concealed members: they
// are sent to the public list (REST's 302), which says only whether the user
// is a public member.
const (
	MemberYes MemberCheck = iota + 1
	MemberNo
	MemberUnseen
)

// canSeeConcealed is true for an active member (an owner is one), and for a
// bot whose installation has the members permission: the viewers who see
// every membership, concealed or not.
func (r *Reader) canSeeConcealed(ctx context.Context, v Viewer, o Org) (bool, error) {
	if o.ViewerIsMember {
		return true, nil
	}
	return r.seesConcealedMembers(ctx, v, o.Login)
}

// Membership is a user's membership of an organisation, as the viewer may
// see it. Observed 2026-11-29: a member or an owner gets the membership of
// any user (404 for one with none, pending ones included); a non-member gets
// 403 for any user that exists but themselves, and 404 for one that doesn't.
// A pending invitee may read their own pending membership (captured
// 2026-12-03, org-users). An unknown
// organisation is ErrNotFound, and so is an unknown user.
func (r *Reader) Membership(ctx context.Context, v Viewer, org, user string) (Membership, error) {
	o, err := r.Org(ctx, v, org)
	if err != nil {
		return Membership{}, err
	}
	u, err := r.User(ctx, user)
	if err != nil {
		return Membership{}, err
	}
	sees, err := r.canSeeConcealed(ctx, v, o)
	if err != nil {
		return Membership{}, err
	}
	// Anyone may read their own membership, pending included (captured
	// 2026-12-03, org-users: charlie, a pending invitee, gets state
	// "pending"), as with CheckMember.
	if !sees && key(string(v)) != key(user) {
		return Membership{}, fmt.Errorf("%w: membership of %q in %q", ErrForbidden, user, org)
	}
	ms, err := r.memberships(ctx, `m.org_id = ? AND m.user_id = ?`, o.ID, u.ID)
	if err != nil {
		return Membership{}, err
	}
	if len(ms) == 0 {
		return Membership{}, fmt.Errorf("%w: membership of %q in %q", ErrNotFound, user, org)
	}
	m := ms[0]
	m.Org, m.User = o.Account, u
	return m, nil
}

// OwnMembership is the viewer's own membership of an organisation, pending
// included (observed 2026-11-29: a pending invitee gets state "pending").
// ErrNotFound if the organisation doesn't exist or they have no membership.
func (r *Reader) OwnMembership(ctx context.Context, user Account, org string) (Membership, error) {
	o, err := r.Owner(ctx, org)
	if err != nil || o.Kind != KindOrganization {
		return Membership{}, fmt.Errorf("%w: organization %q", ErrNotFound, org)
	}
	ms, err := r.memberships(ctx, `m.org_id = ? AND m.user_id = ?`, o.ID, user.ID)
	if err != nil {
		return Membership{}, err
	}
	if len(ms) == 0 {
		return Membership{}, fmt.Errorf("%w: membership of %q in %q", ErrNotFound, user.Login, org)
	}
	m := ms[0]
	m.Org, m.User = o, user
	return m, nil
}

// memberships runs a query on membership rows alone.
func (r *Reader) memberships(ctx context.Context, cond string, args ...any) ([]Membership, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read memberships: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (Membership, error) {
		var m Membership
		var role string
		var public int
		err := scanErr(rows.Scan(&role, &m.State, &public))
		m.Role, m.Public = orgdomain.Role(role), public != 0
		return m, err
	}, `SELECT m.role, m.state, m.public FROM memberships m WHERE `+liveMembership+` AND `+cond, args...)
}

// UserMemberships lists a user's own memberships, active and pending, ordered
// by the organisation's ID (believed: GitHub's order was not observed with
// more than one). state keeps one state; empty keeps both.
func (r *Reader) UserMemberships(ctx context.Context, user Account, state string, page projection.PageArgs) (projection.Paged[Membership], error) {
	conds := []string{`m.user_id = ?`, liveMembership}
	args := []any{user.ID}
	if state != "" {
		conds, args = append(conds, `m.state = ?`), append(args, state)
	}
	spec := projection.Spec[Membership]{
		Select: accountColumns + `, m.role, m.state, m.public`, From: `FROM memberships m JOIN actors a ON a.id = m.org_id`,
		Where: conds, Args: args, ID: "m.org_id", Page: page,
		Scan: func(scan func(dest ...any) error) (Membership, error) {
			var role string
			var public int
			m := Membership{User: user}
			a, err := scanAccount(scan, &role, &m.State, &public)
			m.Org, m.Role, m.Public = a, orgdomain.Role(role), public != 0
			return m, err
		},
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Membership]{}, fmt.Errorf("read memberships: %w", err)
	}
	out, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[Membership]{}, fmt.Errorf("list memberships: %w", err)
	}
	return out, nil
}

// CheckMember answers whether a user is a member of an organisation, for a
// viewer who can see concealed members or asks about themselves (MemberYes
// or MemberNo); anyone else
// gets MemberUnseen. A pending invitee is no member. An unknown organisation
// or user is ErrNotFound (observed 2026-11-29: also for a viewer who is sent
// to the public list).
func (r *Reader) CheckMember(ctx context.Context, v Viewer, org, user string) (MemberCheck, error) {
	o, err := r.Org(ctx, v, org)
	if err != nil {
		return 0, err
	}
	u, err := r.User(ctx, user)
	if err != nil {
		return 0, err
	}
	sees, err := r.canSeeConcealed(ctx, v, o)
	if err != nil {
		return 0, err
	}
	// Anyone may ask about themselves: a non-member asking whether they are
	// a member gets the 404, not the redirect (captured 2026-12-01, charlie,
	// a pending invitee).
	if !sees && key(string(v)) != key(user) {
		return MemberUnseen, nil
	}
	ms, err := r.memberships(ctx, `m.org_id = ? AND m.user_id = ? AND m.state = 'active'`, o.ID, u.ID)
	if err != nil {
		return 0, err
	}
	if len(ms) == 0 {
		return MemberNo, nil
	}
	return MemberYes, nil
}

// IsPublicMember says whether the user is an active member who made their
// membership public. An unknown organisation is ErrNotFound; an unknown user
// is simply not one.
func (r *Reader) IsPublicMember(ctx context.Context, org, user string) (bool, error) {
	if err := r.requireOrg(ctx, org); err != nil {
		return false, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read members: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT EXISTS (SELECT 1 FROM memberships m JOIN actors u ON u.id = m.user_id
		WHERE m.org_id = `+orgByLogin+` AND m.state = 'active' AND m.public = 1 AND u.login_key = ? AND u.kind = 'User')`,
		key(org), key(user))
	if err != nil {
		return false, err
	}
	return n[0] != 0, nil
}

// OutsideCollaborators lists the users with a direct grant on a repository of
// the organisation who aren't active members, ordered by user ID. Only an
// owner may ask (observed 2026-11-29: ErrForbidden for a member and a
// non-member). tf keeps only those the two-factor filter keeps. An unknown
// organisation is ErrNotFound.
func (r *Reader) OutsideCollaborators(ctx context.Context, v Viewer, org string, tf TwoFactorFilter, page projection.PageArgs) (projection.Paged[Account], error) {
	o, err := r.Org(ctx, v, org)
	if err != nil {
		return projection.Paged[Account]{}, err
	}
	if !o.ViewerIsOwner {
		return projection.Paged[Account]{}, fmt.Errorf("%w: outside collaborators of %q", ErrForbidden, org)
	}
	where := []string{
		isUser,
		`EXISTS (SELECT 1 FROM collaborations c JOIN repos r ON r.id = c.repo_id WHERE c.user_id = a.id AND r.owner_id = ?)`,
		`NOT EXISTS (SELECT 1 FROM memberships m WHERE m.org_id = ? AND m.user_id = a.id AND m.state = 'active')`,
	}
	if c := tf.cond(); c != "" {
		where = append(where, c)
	}
	spec := projection.Spec[Account]{
		Select: accountColumns, From: fromActors,
		Where: where,
		Args:  []any{o.ID, o.ID}, ID: accountID, Page: page,
		Scan: func(scan func(dest ...any) error) (Account, error) { return scanAccount(scan) },
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Account]{}, fmt.Errorf("read outside collaborators: %w", err)
	}
	out, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[Account]{}, fmt.Errorf("list outside collaborators: %w", err)
	}
	return out, nil
}

// CollaboratorPermission is an account's permission on a repository, as REST's
// permission endpoint says it: anyone who exists has one, none included
// (observed 2026-11-29: an unrelated user on a private repository is "none",
// on a public one "read", and an organisation's login is a user with "none"
// even on a public one).
type CollaboratorPermission struct {
	Account
	Permission orgdomain.Permission
}

// CollaboratorPermission returns the permission of a user, organisation or
// bot on a repository. ErrNotFound if the viewer can't read the repository or
// the account doesn't exist, and ErrForbidden if the viewer lacks write
// access to the repository.
func (r *Reader) CollaboratorPermission(ctx context.Context, v Viewer, fullName, login string) (CollaboratorPermission, error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return CollaboratorPermission{}, err
	}
	if !repo.Permission.AtLeast(orgdomain.Write) {
		return CollaboratorPermission{}, fmt.Errorf("%w: collaborator permission on %q", ErrForbidden, fullName)
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return CollaboratorPermission{}, fmt.Errorf("read permission: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (CollaboratorPermission, error) {
		var perm sql.NullString
		a, err := scanAccount(rows.Scan, &perm)
		p := orgdomain.None
		switch {
		case perm.Valid:
			p = orgdomain.Permission(perm.String)
		case repo.Visibility == orgdomain.Public && a.Kind != KindOrganization:
			p = orgdomain.Read
		}
		return CollaboratorPermission{Account: a, Permission: p}, err
	}, `SELECT `+accountColumns+`, rp.permission FROM actors a
		LEFT JOIN repo_permissions rp ON rp.actor_id = a.id AND rp.repo_id = ?
		WHERE a.login_key = ?`, repo.ID, key(login))
	if err != nil {
		return CollaboratorPermission{}, err
	}
	if len(rows) == 0 {
		return CollaboratorPermission{}, fmt.Errorf("%w: account %q", ErrNotFound, login)
	}
	return rows[0], nil
}

// ViewerRepoQuery is a page of the viewer's own repositories.
type ViewerRepoQuery struct {
	RepoQuery
	// Affiliations are the ways a repository may relate to the viewer; an
	// empty list matches nothing (observed 2026-11-29: REST's affiliation
	// with no valid value lists nothing), so the caller applies the default.
	Affiliations []Affiliation
	// MembershipOnly keeps only the repositories the viewer reaches through
	// an organisation's membership alone: not owned, no direct grant. It is
	// what GET /user/repos lists with since or before (captured: org-reads
	// 41 to 45, believed in general), and applies after Affiliations.
	MembershipOnly bool
}

// ViewerRepos lists the repositories related to the viewer, as REST's
// GET /user/repos does, observed 2026-11-29 against the test org:
//
//   - owner: the viewer owns it;
//   - collaborator: the viewer has a direct grant on one they don't own (a
//     base permission is no grant, so a member's read-only repository isn't
//     listed here);
//   - organization_member: the viewer is an active member of the owning
//     organisation, which lists every repository of it they can see, public
//     ones included.
//
// An anonymous or unknown viewer has none.
func (r *Reader) ViewerRepos(ctx context.Context, v Viewer, q ViewerRepoQuery) (projection.Paged[Repo], error) {
	const viewer = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	var conds []string
	var args []any
	for _, a := range q.Affiliations {
		switch a {
		case AffiliationOwner:
			conds = append(conds, `r.owner_id = `+viewer)
		case AffiliationCollaborator:
			conds = append(conds, `(r.owner_id <> `+viewer+` AND EXISTS (SELECT 1 FROM collaborations c
				WHERE c.repo_id = r.id AND c.user_id = `+viewer+`))`)
			args = append(args, key(string(v)))
		case AffiliationOrganizationMember:
			conds = append(conds, `EXISTS (SELECT 1 FROM memberships vm WHERE vm.org_id = r.owner_id
				AND vm.user_id = `+viewer+` AND vm.state = 'active')`)
		}
		args = append(args, key(string(v)))
	}
	if len(conds) == 0 {
		conds, args = []string{`0`}, nil
	}
	where := []string{strings.Join(conds, ` OR `)}
	if q.MembershipOnly {
		where = append(where, `EXISTS (SELECT 1 FROM memberships vm WHERE vm.org_id = r.owner_id
				AND vm.user_id = `+viewer+` AND vm.state = 'active')`,
			`NOT EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = r.id AND c.user_id = `+viewer+`)`)
		args = append(args, key(string(v)), key(string(v)))
	}
	return r.listRepos(ctx, v, q.RepoQuery, where, args)
}

// ViewerKind is the kind of account the viewer is: KindUser, KindBot, or empty
// for an anonymous or unknown viewer.
func (r *Reader) ViewerKind(ctx context.Context, v Viewer) (string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", fmt.Errorf("read viewer: %w", err)
	}
	kinds, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var k string
		return k, scanErr(rows.Scan(&k))
	}, `SELECT kind FROM actors WHERE login_key = ? AND kind IN ('User', 'Bot')`, key(string(v)))
	if err != nil || len(kinds) == 0 {
		return "", err
	}
	return kinds[0], nil
}

// InstallationRepos lists the repositories an installation token reaches,
// ordered by repository ID (believed), and its installation's repository
// selection: the grant's installation's, narrowed to the grant's
// repositories if it was. A bot's token without a grant (a test's
// auth.WithViewer) reaches all its installations', with "all" if every one
// covers all repositories, else "selected". ErrNotFound if the viewer isn't
// a bot with an installation.
func (r *Reader) InstallationRepos(ctx context.Context, bot Viewer, g *Grant, page projection.PageArgs) (projection.Paged[Repo], string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Repo]{}, "", fmt.Errorf("read installation: %w", err)
	}
	if g != nil && g.Job != 0 { // its own repository, by an installation nobody made
		repos, err := r.VisibleRepos(ctx, bot, RepoQuery{Sort: SortID, Filter: RepoFilter{Only: g.Repos}, Page: page})
		return repos, g.Selection, err
	}
	selections, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT i.selection FROM installations i JOIN actors b ON b.id = i.app_id AND b.kind = 'Bot'
		WHERE b.login_key = ? ORDER BY i.id`, key(string(bot)))
	if err != nil {
		return projection.Paged[Repo]{}, "", err
	}
	if len(selections) == 0 {
		return projection.Paged[Repo]{}, "", fmt.Errorf("%w: installation of %q", ErrNotFound, bot)
	}
	selection := "all"
	for _, s := range selections {
		if s != "all" {
			selection = "selected"
		}
	}
	f := RepoFilter{Installed: true}
	if g != nil {
		f.Installation, f.Only, selection = g.Installation, g.Repos, g.Selection
		if g.Narrowed() {
			selection = "selected" // believed: a narrowed token's selection is its own
		}
	}
	repos, err := r.VisibleRepos(ctx, bot, RepoQuery{Sort: SortID, Filter: f, Page: page})
	if err != nil {
		return projection.Paged[Repo]{}, "", err
	}
	return repos, selection, nil
}

// VisibleRepos lists the repositories the viewer can see, whoever owns
// them, with the query's filter and order.
func (r *Reader) VisibleRepos(ctx context.Context, v Viewer, q RepoQuery) (projection.Paged[Repo], error) {
	return r.listRepos(ctx, v, q, nil, nil)
}

// PublicRepoCount is how many public repositories an account owns, the
// public_repos of a user's profile.
func (r *Reader) PublicRepoCount(ctx context.Context, owner string) (int, error) {
	out, err := r.OwnerRepos(ctx, "", owner, RepoQuery{Sort: SortID, Filter: RepoFilter{Visibility: orgdomain.Public}})
	if err != nil {
		return 0, err
	}
	return out.Total, nil
}

// ForkCount is how many forks a repository has (every fork, whether or not
// the viewer can see it), the forks_count of its representation.
func (r *Reader) ForkCount(ctx context.Context, repoID int64) (int, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("read forks: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT count(*) FROM repos WHERE parent_id = ?`, repoID)
	if err != nil {
		return 0, err
	}
	return n[0], nil
}

// RateLimitSubject is who GitHub's rate-limit messages name for the viewer
// (card 021): a user by their ID, or an App's bot by its installation's ID.
// A bot's token belongs to one installation on GitHub, but the twin can't
// tell which, so it is the bot's first (believed). The kind is KindUser or
// KindBot; ErrNotFound for an anonymous or unknown viewer.
func (r *Reader) RateLimitSubject(ctx context.Context, v Viewer) (string, int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", 0, fmt.Errorf("read viewer: %w", err)
	}
	type subject struct {
		kind string
		id   int64
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (subject, error) {
		var s subject
		return s, scanErr(rows.Scan(&s.kind, &s.id))
	}, `SELECT a.kind, CASE a.kind WHEN 'Bot' THEN
			COALESCE((SELECT MIN(i.id) FROM installations i WHERE i.app_id = a.id), a.id)
		ELSE a.id END
		FROM actors a WHERE a.login_key = ? AND a.kind IN ('User', 'Bot')`, key(string(v)))
	if err != nil {
		return "", 0, err
	}
	if len(rows) == 0 {
		return "", 0, fmt.Errorf("%w: viewer %q", ErrNotFound, v)
	}
	return rows[0].kind, rows[0].id, nil
}
