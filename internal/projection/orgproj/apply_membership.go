package orgproj

import (
	"context"
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// membershipFeature is who is in an organisation and who is invited. The
// memberships are with the organisations (orgTables).
func membershipFeature() feature {
	return feature{
		Name:   "memberships",
		Tables: invitationTables(),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeMemberInvited:                        projection.Checked(checkMemberInvited, applyMemberInvited),
			orgdomain.TypeInvitationAccepted:                   projection.Checked(checkInvitationAccepted, applyInvitationAccepted),
			orgdomain.TypeMemberRoleChanged:                    projection.Checked(checkMemberRoleChanged, applyMemberRoleChanged),
			orgdomain.TypeMembershipPublicised:                 projection.Checked(checkMembershipPublicised, applyMembershipPublicised),
			orgdomain.TypeMembershipConcealed:                  projection.Checked(checkMembershipConcealed, applyMembershipConcealed),
			orgdomain.TypeMemberRemoved:                        projection.Checked(checkMemberRemoved, applyMemberRemoved),
			orgdomain.TypeOrgInvitationCancelled:               projection.Checked(checkOrgInvitationCancelled, applyOrgInvitationCancelled),
			orgdomain.TypeMemberConvertedToOutsideCollaborator: projection.Checked(checkMemberConvertedToOutsideCollaborator, applyMemberConvertedToOutsideCollaborator),
			orgdomain.TypeOutsideCollaboratorRemoved:           projection.Checked(checkOutsideCollaboratorRemoved, applyOutsideCollaboratorRemoved),
			orgdomain.TypeInvitationLimitsSet:                  projection.Checked(checkInvitationLimitsSet, applyInvitationLimitsSet),
		},
		Bumps: membershipBumpRules(),
	}
}

func membershipBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeMemberInvited:                        none("open: domain.md question 8"),
		orgdomain.TypeInvitationAccepted:                   none("open: domain.md question 8"),
		orgdomain.TypeMemberRoleChanged:                    none("open: domain.md question 8"),
		orgdomain.TypeMembershipPublicised:                 none("open: domain.md question 8"),
		orgdomain.TypeMembershipConcealed:                  none("open: domain.md question 8"),
		orgdomain.TypeMemberRemoved:                        none("open: domain.md question 8"),
		orgdomain.TypeOrgInvitationCancelled:               none("open: domain.md question 8"),
		orgdomain.TypeMemberConvertedToOutsideCollaborator: none("open: domain.md question 8"),
		orgdomain.TypeOutsideCollaboratorRemoved:           none("open: domain.md question 8; a collaborator's removal bumps nothing"),
		orgdomain.TypeInvitationLimitsSet:                  none("the harness's setting, not GitHub's"),
	}
}

const (
	orgID  = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'Organization')`
	userID = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	// actorID is any actor's, by login: an invitation's inviter.
	actorID = `(SELECT id FROM actors WHERE login_key = ?)`
)

// invitationWindow is how long an invitation-type change counts against the
// organisation's invitation rate limit, or a repository's.
const invitationWindow = 24 * time.Hour

// applyMemberInvited records the invitation, replacing a failed one to the
// same invitee (orgdomain.MemberInvited), with its teams; a user's is also
// their pending membership. It counts against the rate limit.
func applyMemberInvited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.MemberInvited) error {
	id := ids.Database(ev.Seq)
	invite := insertUserInvitation
	if p.Email != "" {
		invite = insertEmailInvitation
	}
	if err := invite(ctx, tx, ev, p, id); err != nil {
		return err
	}
	for _, slug := range p.Teams {
		if err := execOne(ctx, tx, `INSERT INTO org_invitation_teams (invitation_id, team_id)
			SELECT ?, id FROM teams WHERE org_id = `+orgID+` AND slug_key = ?`, id, key(p.Org), key(slug)); err != nil {
			return err
		}
	}
	return countInvitationChange(ctx, tx, ev, p.Org)
}

// insertEmailInvitation records an invitation to an email address,
// replacing a failed one to it.
func insertEmailInvitation(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.MemberInvited, id int64) error {
	if err := exec(ctx, tx, `DELETE FROM org_invitations WHERE org_id = `+orgID+` AND email_key = ?`, key(p.Org), key(p.Email)); err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO org_invitations (id, org_id, email, email_key, role, inviter_id, created_at)
		VALUES (?, `+orgID+`, ?, ?, ?, `+actorID+`, ?)`,
		id, key(p.Org), p.Email, key(p.Email), string(p.Role), key(ev.Actor), ts(ev))
}

// insertUserInvitation records an invitation to a user, replacing a failed
// one to them, and their pending membership.
func insertUserInvitation(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.MemberInvited, id int64) error {
	if err := exec(ctx, tx, `DELETE FROM org_invitations WHERE org_id = `+orgID+` AND invitee_id = `+userID, key(p.Org), key(p.Invitee)); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO org_invitations (id, org_id, invitee_id, role, inviter_id, created_at)
		VALUES (?, `+orgID+`, `+userID+`, ?, `+actorID+`, ?)`,
		id, key(p.Org), key(p.Invitee), string(p.Role), key(ev.Actor), ts(ev)); err != nil {
		return err
	}
	// A failed invitation's pending row is renewed.
	return execOne(ctx, tx, `INSERT INTO memberships (org_id, user_id, role, state, public)
		VALUES (`+orgID+`, `+userID+`, ?, 'pending', 0)
		ON CONFLICT (org_id, user_id) DO UPDATE SET role = excluded.role`,
		key(p.Org), key(p.Invitee), string(p.Role))
}

// countInvitationChange records an invitation-type change for the rate
// limit.
func countInvitationChange(ctx context.Context, tx projection.Tx, ev eventlog.Event, org string) error {
	return execOne(ctx, tx, `INSERT INTO invitation_changes (seq, org_id, ends_at) VALUES (?, `+orgID+`, ?)`,
		ev.Seq, key(org), projection.FormatTime(ev.At.Add(invitationWindow)))
}

// applyInvitationAccepted makes the membership active and adds the invitee
// to the invitation's teams as a member (orgdomain.InvitationAccepted).
func applyInvitationAccepted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.InvitationAccepted) error {
	if err := execOne(ctx, tx, `UPDATE memberships SET state = 'active' WHERE org_id = `+orgID+` AND user_id = `+userID,
		key(p.Org), key(p.Invitee)); err != nil {
		return err
	}
	const invitation = `(SELECT id FROM org_invitations WHERE org_id = ` + orgID + ` AND invitee_id = ` + userID + `)`
	if err := exec(ctx, tx, `INSERT INTO team_members (team_id, org_id, user_id, role)
		SELECT it.team_id, `+orgID+`, `+userID+`, 'member' FROM org_invitation_teams it WHERE it.invitation_id = `+invitation+`
		ON CONFLICT DO NOTHING`,
		key(p.Org), key(p.Invitee), key(p.Org), key(p.Invitee)); err != nil {
		return err
	}
	return dropInvitation(ctx, tx, p.Org, p.Invitee, false)
}

// dropInvitation deletes a user's invitation to the organisation, if any,
// remembering its ID as cancelled when it was.
func dropInvitation(ctx context.Context, tx projection.Tx, org, user string, cancelled bool) error {
	if cancelled {
		if err := exec(ctx, tx, `INSERT INTO cancelled_org_invitations (id, org_id)
			SELECT id, org_id FROM org_invitations WHERE org_id = `+orgID+` AND invitee_id = `+userID,
			key(org), key(user)); err != nil {
			return err
		}
	}
	return exec(ctx, tx, `DELETE FROM org_invitations WHERE org_id = `+orgID+` AND invitee_id = `+userID, key(org), key(user))
}

func applyMemberRoleChanged(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.MemberRoleChanged) error {
	if err := execOne(ctx, tx, `UPDATE memberships SET role = ? WHERE org_id = `+orgID+` AND user_id = `+userID,
		string(p.Role), key(p.Org), key(p.Member)); err != nil {
		return err
	}
	return countInvitationChange(ctx, tx, ev, p.Org)
}

func applyMembershipPublicised(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.MembershipPublicised) error {
	return setPublic(ctx, tx, p.Org, p.Member, 1)
}

func applyMembershipConcealed(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.MembershipConcealed) error {
	return setPublic(ctx, tx, p.Org, p.Member, 0)
}

func setPublic(ctx context.Context, tx projection.Tx, org, member string, public int) error {
	return execOne(ctx, tx, `UPDATE memberships SET public = ? WHERE org_id = `+orgID+` AND user_id = `+userID,
		public, key(org), key(member))
}

// A removed member's direct grants stay (believed, as in orgdomain), so only
// the membership row goes (with their team memberships, by the foreign key);
// the permissions system drops their base access. A pending member's
// invitation is cancelled.
func applyMemberRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.MemberRemoved) error {
	if err := dropInvitation(ctx, tx, p.Org, p.Member, true); err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM memberships WHERE org_id = `+orgID+` AND user_id = `+userID,
		key(p.Org), key(p.Member))
}

// applyOrgInvitationCancelled deletes the invitation, and a user's pending
// membership, remembering its ID (orgdomain.OrgInvitationCancelled).
func applyOrgInvitationCancelled(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.OrgInvitationCancelled) error {
	if p.Email != "" {
		if err := execOne(ctx, tx, `INSERT INTO cancelled_org_invitations (id, org_id)
			SELECT id, org_id FROM org_invitations WHERE org_id = `+orgID+` AND email_key = ?`, key(p.Org), key(p.Email)); err != nil {
			return err
		}
		return execOne(ctx, tx, `DELETE FROM org_invitations WHERE org_id = `+orgID+` AND email_key = ?`, key(p.Org), key(p.Email))
	}
	if err := dropInvitation(ctx, tx, p.Org, p.Invitee, true); err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM memberships WHERE org_id = `+orgID+` AND user_id = `+userID+` AND state = 'pending'`,
		key(p.Org), key(p.Invitee))
}

// orgRepoIDs selects the organisation's repositories, by its login.
const orgRepoIDs = `SELECT id FROM repos WHERE owner_id = ` + orgID

// applyMemberConvertedToOutsideCollaborator gives the member a direct grant
// at their best team grant on each of the organisation's repositories, kept
// where their direct grant is higher, then removes the membership and with
// it their team memberships (orgdomain.MemberConvertedToOutsideCollaborator).
func applyMemberConvertedToOutsideCollaborator(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.MemberConvertedToOutsideCollaborator) error {
	type grant struct {
		repo int64
		perm orgdomain.Permission
	}
	rows, err := queryAll(ctx, tx, func(r *sql.Rows) (grant, error) {
		var g grant
		var perm string
		err := r.Scan(&g.repo, &perm)
		g.perm = orgdomain.Permission(perm)
		return g, scanErr(err)
	}, `SELECT g.repo_id, g.permission FROM (`+teamGrants+`) g
		WHERE g.user_id = `+userID+` AND g.repo_id IN (`+orgRepoIDs+`) ORDER BY g.repo_id`, key(p.Member), key(p.Org))
	if err != nil {
		return err
	}
	best := map[int64]orgdomain.Permission{}
	var order []int64
	for _, g := range rows {
		if _, seen := best[g.repo]; !seen {
			order = append(order, g.repo)
		}
		if g.perm.Rank() > best[g.repo].Rank() {
			best[g.repo] = g.perm
		}
	}
	for _, repo := range order {
		if err := exec(ctx, tx, `INSERT INTO collaborations (repo_id, user_id, permission) VALUES (?, `+userID+`, ?)
			ON CONFLICT (repo_id, user_id) DO UPDATE SET permission = excluded.permission
			WHERE `+permRank("excluded.permission")+` > `+permRank("collaborations.permission"),
			repo, key(p.Member), string(best[repo])); err != nil {
			return err
		}
	}
	return execOne(ctx, tx, `DELETE FROM memberships WHERE org_id = `+orgID+` AND user_id = `+userID,
		key(p.Org), key(p.Member))
}

// permRank is SQL for a permission column's orgdomain.Permission.Rank.
func permRank(col string) string {
	return `(CASE ` + col + ` WHEN 'read' THEN 1 WHEN 'triage' THEN 2 WHEN 'write' THEN 3 WHEN 'maintain' THEN 4 WHEN 'admin' THEN 5 ELSE 0 END)`
}

// applyOutsideCollaboratorRemoved does what removing them as a collaborator
// does on each of the organisation's repositories they had a grant on (the
// grant, the invitations they sent, their star), and cancels their own
// pending repository invitations there (orgdomain.OutsideCollaboratorRemoved).
func applyOutsideCollaboratorRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.OutsideCollaboratorRemoved) error {
	granted := `SELECT repo_id FROM collaborations WHERE user_id = ` + userID + ` AND repo_id IN (` + orgRepoIDs + `)`
	for _, s := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM stars WHERE user_id = ` + userID + ` AND repo_id IN (` + granted + `)`, []any{key(p.User), key(p.User), key(p.Org)}},
		{`DELETE FROM repo_invitations WHERE inviter_id = ` + userID + ` AND repo_id IN (` + granted + `)`, []any{key(p.User), key(p.User), key(p.Org)}},
		{`DELETE FROM collaborations WHERE user_id = ` + userID + ` AND repo_id IN (` + orgRepoIDs + `)`, []any{key(p.User), key(p.Org)}},
		{`DELETE FROM repo_invitations WHERE invitee_id = ` + userID + ` AND repo_id IN (` + orgRepoIDs + `)`, []any{key(p.User), key(p.Org)}},
	} {
		if err := exec(ctx, tx, s.query, s.args...); err != nil {
			return err
		}
	}
	return nil
}

// applyInvitationLimitsSet records the harness's invitation limits, keeping
// a value it leaves out.
func applyInvitationLimitsSet(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.InvitationLimitsSet) error {
	return execOne(ctx, tx, `INSERT INTO invitation_settings (only, rate_limit, lifetime) VALUES (1, ?, ?)
		ON CONFLICT (only) DO UPDATE SET rate_limit = COALESCE(excluded.rate_limit, rate_limit),
		lifetime = COALESCE(excluded.lifetime, lifetime)`, p.RateLimit, p.Lifetime)
}
