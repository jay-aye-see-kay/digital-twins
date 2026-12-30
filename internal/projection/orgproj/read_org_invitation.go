package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Invitations to join an organisation (cards 036 and 076): pending ones,
// failed ones (expired: orgdomain.OrgInvitationLifetime, read against the
// clock), their teams, and the invitation rate limit's count.

// The invitation SQL, as constants.
const (
	// lifetime is the invitation lifetime in force, in seconds (0 never
	// expires): the harness's (invitation_settings), or GitHub's
	// orgdomain.OrgInvitationLifetime (TestInvitationLifetimeSQL checks the
	// number).
	lifetime = `COALESCE((SELECT lifetime FROM invitation_settings), 604800)`
	// invitationPending is a condition on org_invitations i: it hasn't
	// expired at the read's now. The lifetime is read at read time, as
	// orgdomain does at check time, so a change of it applies to the
	// invitations already made.
	invitationPending = `(` + lifetime + ` = 0 OR strftime('%Y-%m-%dT%H:%M:%SZ', i.created_at, '+' || ` + lifetime + ` || ' seconds') > ` + projection.ReadNow + `)`
	invitationFailed  = `NOT ` + invitationPending
	// liveMembership is a condition on memberships m: active, or pending on
	// an invitation that hasn't expired. A pending membership whose
	// invitation has failed is no membership to any read (believed:
	// GitHub's failed invitation leaves the user with none). The subquery's
	// i hides any outer one.
	liveMembership = `(m.state = 'active' OR EXISTS (SELECT 1 FROM org_invitations i
	WHERE i.org_id = m.org_id AND i.invitee_id = m.user_id AND ` + invitationPending + `))`
	// invitationOfOrg is the condition on i's organisation.
	invitationOfOrg = `i.org_id = ?`
)

// Invitation is an invitation to join an organisation, pending or failed.
type Invitation struct {
	// ID is the sequence of the event that made it.
	ID int64
	// Invitee is the invited user; zero (ID 0) for an invitation to an
	// email address.
	Invitee Account
	// Email is the address invited, empty for a user's invitation.
	Email   string
	Inviter Account
	Role    orgdomain.Role
	// CreatedAt is when it was made; FailedAt when it expired, zero for a
	// pending one.
	CreatedAt, FailedAt time.Time
	// Teams counts the teams it adds the invitee to.
	Teams int
}

// Invitations lists an organisation's pending invitations, oldest first (by
// invitation ID), keeping those for a role if one is given. Only an owner may
// ask (observed 2026-11-29: ErrForbidden for a member and for a non-member);
// an unknown organisation is ErrNotFound.
func (r *Reader) Invitations(ctx context.Context, v Viewer, org string, role orgdomain.Role, page projection.PageArgs) (projection.Paged[Invitation], error) {
	o, err := r.ownerOf(ctx, v, org, "invitations")
	if err != nil {
		return projection.Paged[Invitation]{}, err
	}
	conds := []string{invitationOfOrg, invitationPending}
	args := []any{o.ID}
	if role != "" {
		conds, args = append(conds, `i.role = ?`), append(args, string(role))
	}
	return r.invitations(ctx, conds, args, page)
}

// FailedInvitations lists an organisation's failed invitations, oldest
// first, for an owner (ErrForbidden for anyone else, as Invitations).
func (r *Reader) FailedInvitations(ctx context.Context, v Viewer, org string, page projection.PageArgs) (projection.Paged[Invitation], error) {
	o, err := r.ownerOf(ctx, v, org, "failed invitations")
	if err != nil {
		return projection.Paged[Invitation]{}, err
	}
	return r.invitations(ctx, []string{invitationOfOrg, invitationFailed}, []any{o.ID}, page)
}

// TeamInvitations lists the pending invitations that add their invitee to
// the team, oldest first.
func (r *Reader) TeamInvitations(ctx context.Context, t Team, page projection.PageArgs) (projection.Paged[Invitation], error) {
	return r.invitations(ctx, []string{
		`i.id IN (SELECT invitation_id FROM org_invitation_teams WHERE team_id = ?)`, invitationPending,
	}, []any{t.ID}, page)
}

// TeamInvitationTo is the user's pending invitation to the team's
// organisation if it adds them to the team (card 077: a team membership
// that is pending, teams/get-membership-for-user-in-org's state), ok false
// otherwise.
func (r *Reader) TeamInvitationTo(ctx context.Context, t Team, userID int64) (Invitation, bool, error) {
	page, err := r.invitations(ctx, []string{
		`i.invitee_id = ?`, `i.id IN (SELECT invitation_id FROM org_invitation_teams WHERE team_id = ?)`, invitationPending,
	}, []any{userID, t.ID}, projection.PageArgs{Size: 1})
	if err != nil || len(page.Items) == 0 {
		return Invitation{}, false, err
	}
	return page.Items[0], true, nil
}

// OrgInvitation is the organisation's invitation with the ID, pending or
// failed, for the write that names it (which has checked the viewer).
// cancelled is true, with ErrNotFound, for one that was cancelled; an ID
// that was never one of its invitations, or was accepted, is ErrNotFound.
func (r *Reader) OrgInvitation(ctx context.Context, orgID, id int64) (in Invitation, cancelled bool, err error) {
	page, err := r.invitations(ctx, []string{invitationOfOrg, `i.id = ?`}, []any{orgID, id}, projection.PageArgs{Size: 1})
	if err != nil {
		return Invitation{}, false, err
	}
	if len(page.Items) == 1 {
		return page.Items[0], false, nil
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return Invitation{}, false, fmt.Errorf("read invitation: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM cancelled_org_invitations WHERE org_id = ? AND id = ?`, orgID, id)
	if err != nil {
		return Invitation{}, false, err
	}
	return Invitation{}, n[0] != 0, fmt.Errorf("%w: invitation %d", ErrNotFound, id)
}

// PendingInvitationTo is the user's pending (unexpired) invitation to the
// organisation, if any (ok false otherwise).
func (r *Reader) PendingInvitationTo(ctx context.Context, orgID, userID int64) (Invitation, bool, error) {
	page, err := r.invitations(ctx, []string{invitationOfOrg, `i.invitee_id = ?`, invitationPending}, []any{orgID, userID}, projection.PageArgs{Size: 1})
	if err != nil || len(page.Items) == 0 {
		return Invitation{}, false, err
	}
	return page.Items[0], true, nil
}

// PendingEmailInvitation is the pending invitation to the email address, if
// any.
func (r *Reader) PendingEmailInvitation(ctx context.Context, orgID int64, email string) (Invitation, bool, error) {
	page, err := r.invitations(ctx, []string{invitationOfOrg, `i.email_key = ?`, invitationPending}, []any{orgID, key(email)}, projection.PageArgs{Size: 1})
	if err != nil || len(page.Items) == 0 {
		return Invitation{}, false, err
	}
	return page.Items[0], true, nil
}

// InvitationTeams lists the teams an invitation to the organisation, pending
// or failed, adds its invitee to, by team ID. Only an owner may ask
// (captured: org-users 113, a non-owner's 403), so anyone else is
// ErrForbidden; an unknown organisation, or an invitation that isn't one of
// its own, is ErrNotFound (believed: not captured).
func (r *Reader) InvitationTeams(ctx context.Context, v Viewer, org string, invitation int64, page projection.PageArgs) (projection.Paged[Team], error) {
	o, err := r.ownerOf(ctx, v, org, "invitation teams")
	if err != nil {
		return projection.Paged[Team]{}, err
	}
	if _, _, err := r.OrgInvitation(ctx, o.ID, invitation); err != nil {
		return projection.Paged[Team]{}, err
	}
	return r.teamList(ctx, v, "invitation teams",
		[]string{`t.id IN (SELECT team_id FROM org_invitation_teams WHERE invitation_id = ?)`}, []any{invitation}, page)
}

// ownerOf is the organisation, for its owner: ErrForbidden for anyone else.
func (r *Reader) ownerOf(ctx context.Context, v Viewer, org, what string) (Org, error) {
	o, err := r.Org(ctx, v, org)
	if err != nil {
		return Org{}, err
	}
	if !o.ViewerIsOwner {
		return Org{}, fmt.Errorf("%w: %s of %q", ErrForbidden, what, org)
	}
	return o, nil
}

func (r *Reader) invitations(ctx context.Context, conds []string, args []any, page projection.PageArgs) (projection.Paged[Invitation], error) {
	type row struct {
		inv              Invitation
		invitee, inviter sql.NullInt64
	}
	spec := projection.Spec[row]{
		Select: `i.id, i.invitee_id, i.email, i.inviter_id, i.role, i.created_at, ` + lifetime + `, ` + projection.ReadNow + `,
			(SELECT COUNT(*) FROM org_invitation_teams it WHERE it.invitation_id = i.id)`,
		From:  `FROM org_invitations i`,
		Where: conds, Args: args, ID: "i.id", Page: page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var (
				rw            row
				email         sql.NullString
				role, at, now string
				seconds       int64
			)
			if err := scan(&rw.inv.ID, &rw.invitee, &email, &rw.inviter, &role, &at, &seconds, &now, &rw.inv.Teams); err != nil {
				return row{}, err
			}
			rw.inv.Email, rw.inv.Role = email.String, orgdomain.Role(role)
			created, err := projection.ParseTime(at)
			if err != nil {
				return row{}, fmt.Errorf("%w: invitation %d created_at: %w", projection.ErrDatabase, rw.inv.ID, err)
			}
			readAt, err := projection.ParseTime(now)
			if err != nil {
				return row{}, fmt.Errorf("%w: the read clock: %w", projection.ErrDatabase, err)
			}
			rw.inv.CreatedAt = created
			if expires := created.Add(time.Duration(seconds) * time.Second); seconds != 0 && !readAt.Before(expires) {
				rw.inv.FailedAt = expires
			}
			return rw, nil
		},
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Invitation]{}, fmt.Errorf("read invitations: %w", err)
	}
	raw, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[Invitation]{}, fmt.Errorf("list invitations: %w", err)
	}
	out := projection.Paged[Invitation]{Cursors: raw.Cursors, Total: raw.Total, PageInfo: raw.PageInfo}
	for _, rw := range raw.Items {
		inv := rw.inv
		if rw.invitee.Valid {
			if inv.Invitee, err = r.AccountByID(ctx, rw.invitee.Int64, KindUser); err != nil {
				return projection.Paged[Invitation]{}, err
			}
		}
		if inv.Inviter, err = r.AccountByID(ctx, rw.inviter.Int64, KindUser); err != nil {
			return projection.Paged[Invitation]{}, err
		}
		out.Items = append(out.Items, inv)
	}
	return out, nil
}

// invitationLimit is SQL for the invitation rate limit in force for the
// organisation o: the harness's, or GitHub's (set-membership-for-user's
// description: 50, or 500 "if the organization is more than one month old or
// on a paid plan"). No plan set reads as the free one.
func invitationLimit() string {
	return fmt.Sprintf(`COALESCE((SELECT rate_limit FROM invitation_settings),
	CASE WHEN COALESCE(o.plan_name, 'free') <> 'free'
		OR (SELECT datetime(a.created_at, '+1 month') < datetime(%s) FROM actors a WHERE a.id = o.actor_id)
	THEN %d ELSE %d END)`, projection.ReadNow, orgdomain.RaisedInvitationLimit, orgdomain.DefaultInvitationLimit)
}

// InvitationBudget is the organisation's invitation rate limit at the read's
// now (invitationLimit) and how many invitation-type changes of the last 24
// hours count against it (card 076; the window slides on the simulated
// clock).
func (r *Reader) InvitationBudget(ctx context.Context, orgID int64) (used, limit int, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("read invitation budget: %w", err)
	}
	type budget struct{ used, limit int }
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (budget, error) {
		var b budget
		return b, scanErr(rows.Scan(&b.used, &b.limit))
	}, `SELECT (SELECT COUNT(*) FROM invitation_changes c WHERE c.org_id = o.actor_id AND c.ends_at > `+projection.ReadNow+`),
		`+invitationLimit()+` FROM orgs o WHERE o.actor_id = ?`, orgID)
	if err != nil {
		return 0, 0, err
	}
	if len(rows) == 0 {
		return 0, 0, fmt.Errorf("%w: organisation %d", ErrNotFound, orgID)
	}
	return rows[0].used, rows[0].limit, nil
}

// RepoInvitationsSent is how many invitations sent to the repository in the
// last 24 hours count against orgdomain.RepoInvitationLimit, accepted and
// cancelled ones included (believed, as the organisation's).
func (r *Reader) RepoInvitationsSent(ctx context.Context, repoID int64) (int, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("read repository invitations sent: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM repo_invitations_sent WHERE repo_id = ? AND ends_at > `+projection.ReadNow, repoID)
	if err != nil {
		return 0, err
	}
	return n[0], nil
}

// InvitationLimits are the invitation rate limit the harness set, nil while
// GitHub's applies (it differs by organisation), and the lifetime in force (in
// seconds, 0 for never).
func (r *Reader) InvitationLimits(ctx context.Context) (rateLimit *int, lifetimeSeconds int, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("read invitation limits: %w", err)
	}
	type limits struct {
		rate *int
		life int
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (limits, error) {
		var l limits
		return l, scanErr(rows.Scan(&l.rate, &l.life))
	}, `SELECT (SELECT rate_limit FROM invitation_settings), `+lifetime)
	if err != nil {
		return nil, 0, err
	}
	return n[0].rate, n[0].life, nil
}

// HasPrivateForkOf reports whether the user owns a fork of one of the
// organisation's private repositories (what removing them would take away,
// which the twin doesn't model: card 076).
func (r *Reader) HasPrivateForkOf(ctx context.Context, orgID, userID int64) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read forks: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT EXISTS (SELECT 1 FROM repos f JOIN repos s ON s.id = f.parent_id
		WHERE f.owner_id = ? AND s.owner_id = ? AND s.visibility = 'private')`, userID, orgID)
	if err != nil {
		return false, err
	}
	return n[0] != 0, nil
}

// HasForkOfPrivate reports whether the user owns a fork of the repository, a
// private one (what removing them as its collaborator would take away: card
// 272).
func (r *Reader) HasForkOfPrivate(ctx context.Context, repoID, userID int64) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read forks: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT EXISTS (SELECT 1 FROM repos f JOIN repos s ON s.id = f.parent_id
		WHERE f.owner_id = ? AND s.id = ? AND s.visibility = 'private')`, userID, repoID)
	if err != nil {
		return false, err
	}
	return n[0] != 0, nil
}

// onOrgRepos has a row if an organisation's repository has the user as a collaborator, or invited.
const onOrgRepos = `SELECT 1 FROM collaborations c JOIN repos r ON r.id = c.repo_id WHERE r.owner_id = ?1 AND c.user_id = ?2
	UNION ALL SELECT 1 FROM repo_invitations i JOIN repos r ON r.id = i.repo_id WHERE r.owner_id = ?1 AND i.invitee_id = ?2`

// HasOrgRepoAccess reports whether the user has a direct grant, or a pending
// invitation, on a repository of the organisation: what removing an outside
// collaborator removes.
func (r *Reader) HasOrgRepoAccess(ctx context.Context, orgID, userID int64) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read collaborations: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT EXISTS (`+onOrgRepos+`)`, orgID, userID)
	if err != nil {
		return false, err
	}
	return n[0] != 0, nil
}

// OwnersInvitation is the organisation's pending invitation with the ID, for
// an owner of it, as Invitations lists them (card 085: node(id:) of an
// OrganizationInvitation). Anyone else gets ErrNotFound, as do a failed,
// cancelled or accepted invitation and one of another organisation. Keyed
// off OrgByID, which reads the organisation as the viewer (binding
// AccessKey), and then the organisation's ID.
func (r *Reader) OwnersInvitation(ctx context.Context, v Viewer, orgID, id int64) (Org, Invitation, error) {
	o, err := r.OrgByID(ctx, v, orgID)
	if err != nil {
		return Org{}, Invitation{}, err
	}
	if !o.ViewerIsOwner {
		return Org{}, Invitation{}, fmt.Errorf("%w: invitation %d", ErrNotFound, id)
	}
	page, err := r.invitations(ctx, []string{invitationOfOrg, `i.id = ?`, invitationPending}, []any{o.ID, id}, projection.PageArgs{Size: 1})
	if err != nil {
		return Org{}, Invitation{}, err
	}
	if len(page.Items) == 0 {
		return Org{}, Invitation{}, fmt.Errorf("%w: invitation %d", ErrNotFound, id)
	}
	return o, page.Items[0], nil
}
