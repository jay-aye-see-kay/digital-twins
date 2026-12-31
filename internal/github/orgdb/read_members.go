package orgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Member is an active member of an organisation.
type Member struct {
	Account
	Role orgdomain.Role
	// TwoFactor is the member's two-factor method; who may see it is the
	// caller's rule (an owner's, on GitHub).
	TwoFactor orgdomain.TwoFactor
}

// TwoFactorFilter keeps people by their two-factor method: REST's
// filter=2fa_disabled and filter=2fa_insecure. The zero value keeps
// everyone. Who may use it is the caller's rule.
type TwoFactorFilter string

// Two-factor filters. Insecure is SMS (believed, from GitHub's docs: "members
// with insecure 2FA methods"; SMS is the method GitHub calls less secure).
const (
	TwoFactorAll      TwoFactorFilter = ""
	TwoFactorDisabled TwoFactorFilter = "2fa_disabled"
	TwoFactorInsecure TwoFactorFilter = "2fa_insecure"
)

// twoFactorOf is a user's two-factor method; a.id is the user.
const twoFactorOf = `COALESCE((SELECT t.method FROM two_factor t WHERE t.user_id = a.id), 'off')`

// cond is the filter as a condition on a.id, or "" for none.
func (f TwoFactorFilter) cond() string {
	switch f {
	case TwoFactorAll:
		return ""
	case TwoFactorDisabled:
		return twoFactorOf + ` = 'off'`
	case TwoFactorInsecure:
		return twoFactorOf + ` = 'sms'`
	}
	return ""
}

// activeMembership keeps the active memberships m: not pending invitations.
const activeMembership = `m.state = 'active'`

// orgByLogin is an organisation's account ID by login, or NULL.
const orgByLogin = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'Organization')`

// Members lists an organisation's active members, ordered by user ID (which
// is the order they joined the twin; observed 2026-11-29 that GitHub orders
// by user ID, with ID-only cursors). A member sees everyone, concealed
// memberships included (observed for a member without admin rights); anyone
// else sees only the public ones (believed: the only non-member observed saw
// an empty list, and no membership of the test org is public), and so does an
// App's bot unless its installation has the members permission (believed).
// An unknown organisation is ErrNotFound.
func (r *Reader) Members(ctx context.Context, v Viewer, org string, page statedb.PageArgs) (statedb.Paged[Member], error) {
	return r.MembersFiltered(ctx, v, org, "", TwoFactorAll, page)
}

// MembersFiltered is Members keeping only members with the role, or all of them if it is
// empty (REST's role=admin and role=member), and of those the ones that the two-factor
// filter keeps.
func (r *Reader) MembersFiltered(ctx context.Context, v Viewer, org string, role orgdomain.Role, tf TwoFactorFilter, page statedb.PageArgs) (statedb.Paged[Member], error) {
	if err := r.requireOrg(ctx, org); err != nil {
		return statedb.Paged[Member]{}, err
	}
	seeAll, err := r.seesConcealedMembers(ctx, v, org)
	if err != nil {
		return statedb.Paged[Member]{}, err
	}
	return r.members(ctx, org, seeAll, role, tf, page)
}

// PublicMembers lists the members who made their membership public, whoever
// asks: an owner included (observed 2026-11-29: REST's public_members is
// empty for the owner of an organisation with only concealed members).
func (r *Reader) PublicMembers(ctx context.Context, org string, page statedb.PageArgs) (statedb.Paged[Member], error) {
	if err := r.requireOrg(ctx, org); err != nil {
		return statedb.Paged[Member]{}, err
	}
	return r.members(ctx, org, false, "", TwoFactorAll, page)
}

func (r *Reader) members(ctx context.Context, org string, seeAll bool, role orgdomain.Role, tf TwoFactorFilter, page statedb.PageArgs) (statedb.Paged[Member], error) {
	conds := []string{`m.org_id = ` + orgByLogin, activeMembership}
	args := []any{key(org)}
	if !seeAll {
		conds = append(conds, `m.public = 1`)
	}
	if role != "" {
		conds, args = append(conds, `m.role = ?`), append(args, string(role))
	}
	if c := tf.cond(); c != "" {
		conds = append(conds, c)
	}
	spec := statedb.Spec[Member]{
		Select: accountColumns + `, m.role, ` + twoFactorOf, From: fromMemberUsers,
		Where: conds, Args: args, ID: "m.user_id", Page: page,
		Scan: func(scan scanFunc) (Member, error) {
			var m Member
			a, err := scanAccountAnd(scan, &m.Role, &m.TwoFactor)
			m.Account = a
			return m, err
		},
	}
	return paginate(ctx, r, spec)
}

// PendingMembers lists the users invited to an organisation who haven't
// accepted, ordered by user ID. A user who isn't an owner is not refused:
// behind a fragment that skips the token-scope check, a member got a
// connection, not an error (captured 2026-12-01). That it holds what an owner
// sees is believed: both saw none there, as GitHub hides flagged charlie's
// invitation. An App's bot that isn't an owner is still refused (ErrForbidden;
// believed, never observed: card 081). An unknown organisation
// is ErrNotFound.
func (r *Reader) PendingMembers(ctx context.Context, v Viewer, org string, page statedb.PageArgs) (statedb.Paged[Account], error) {
	o, err := r.Org(ctx, v, org)
	if err != nil {
		return statedb.Paged[Account]{}, err
	}
	kind, err := r.ViewerKind(ctx, v)
	if err != nil {
		return statedb.Paged[Account]{}, err
	}
	if kind == KindBot && !o.ViewerIsOwner {
		return statedb.Paged[Account]{}, fmt.Errorf("%w: pending members of %q", ErrForbidden, org)
	}
	spec := statedb.Spec[Account]{
		Select: accountColumns, From: fromMemberUsers,
		Where: []string{`m.org_id = ` + orgByLogin, `m.state = 'pending'`, liveMembership}, Args: []any{key(org)},
		ID: "m.user_id", Page: page,
		Scan: scanAccount,
	}
	return paginate(ctx, r, spec)
}

// requireOrg is ErrNotFound unless the organisation exists.
func (r *Reader) requireOrg(ctx context.Context, org string) error {
	_, err := r.account(ctx, fmt.Sprintf("organization %q", org), `a.login_key = ? AND a.kind = 'Organization'`, key(org))
	return err
}

// seesConcealedMembers is true for an active member of the organisation, and
// for an installation token of it with the members permission (AccessKey:
// the token's own installation and permissions).
func (r *Reader) seesConcealedMembers(ctx context.Context, v Viewer, org string) (bool, error) {
	return value[bool](ctx, r.db, `SELECT
		EXISTS (SELECT 1 FROM memberships m JOIN actors u ON u.id = m.user_id
			WHERE m.org_id = `+orgByLogin+` AND m.state = 'active' AND u.login_key = ? AND u.kind = 'User')
		OR EXISTS (SELECT 1 FROM viewer_installations vi
			WHERE vi.viewer_key = ? AND vi.org_id = `+orgByLogin+` AND vi.name = 'members')`,
		key(org), key(string(v)), AccessKey(ctx, v), key(org))
}
