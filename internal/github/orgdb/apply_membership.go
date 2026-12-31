package orgdb

import (
	"database/sql"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// membershipFeature is who is in an organisation and who is invited. The
// memberships are with the organisations (orgTables).
func membershipFeature() feature {
	return feature{
		tables: invitationTables(),
		writes: []change{
			{statedb.Checked(checkMemberInvited, applyMemberInvited), none("open: domain.md question 8")},
			{statedb.Checked(checkInvitationAccepted, applyInvitationAccepted), none("open: domain.md question 8")},
			{statedb.Checked(checkMemberRoleChanged, applyMemberRoleChanged), none("open: domain.md question 8")},
			{statedb.Checked(checkMembershipPublicised, applyMembershipPublicised), none("open: domain.md question 8")},
			{statedb.Checked(checkMembershipConcealed, applyMembershipConcealed), none("open: domain.md question 8")},
			{statedb.Checked(checkMemberRemoved, applyMemberRemoved), none("open: domain.md question 8")},
			{statedb.Checked(checkOrgInvitationCancelled, applyOrgInvitationCancelled), none("open: domain.md question 8")},
			{statedb.Checked(checkMemberConvertedToOutsideCollaborator, applyMemberConvertedToOutsideCollaborator), none("open: domain.md question 8")},
			{statedb.Checked(checkOutsideCollaboratorRemoved, applyOutsideCollaboratorRemoved), none("open: domain.md question 8; a collaborator's removal bumps nothing")},
			{statedb.Checked(checkInvitationLimitsSet, applyInvitationLimitsSet), none("the harness's setting, not GitHub's")},
		},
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
func applyMemberInvited(tx statedb.Tx, w write.Write, p orgdomain.MemberInvited) {
	id := ids.Database(w.Seq)
	invite := insertUserInvitation
	if p.Email != "" {
		invite = insertEmailInvitation
	}
	invite(tx, w, p, id)
	for _, slug := range p.Teams {
		tx.Exec(`INSERT INTO org_invitation_teams (invitation_id, team_id)
			SELECT ?, id FROM teams WHERE org_id = `+orgID+` AND slug_key = ?`, id, key(p.Org), key(slug))
	}
	countInvitationChange(tx, w, p.Org)
}

// insertEmailInvitation records an invitation to an email address,
// replacing a failed one to it.
func insertEmailInvitation(tx statedb.Tx, w write.Write, p orgdomain.MemberInvited, id int64) {
	tx.ExecAll(`DELETE FROM org_invitations WHERE org_id = `+orgID+` AND email_key = ?`, key(p.Org), key(p.Email))
	tx.Exec(`INSERT INTO org_invitations (id, org_id, email, email_key, role, inviter_id, created_at)
		VALUES (?, `+orgID+`, ?, ?, ?, `+actorID+`, ?)`,
		id, key(p.Org), p.Email, key(p.Email), string(p.Role), key(w.Actor), ts(w))
}

// insertUserInvitation records an invitation to a user, replacing a failed
// one to them, and their pending membership.
func insertUserInvitation(tx statedb.Tx, w write.Write, p orgdomain.MemberInvited, id int64) {
	tx.ExecAll(`DELETE FROM org_invitations WHERE org_id = `+orgID+` AND invitee_id = `+userID, key(p.Org), key(p.Invitee))
	tx.Exec(`INSERT INTO org_invitations (id, org_id, invitee_id, role, inviter_id, created_at)
		VALUES (?, `+orgID+`, `+userID+`, ?, `+actorID+`, ?)`,
		id, key(p.Org), key(p.Invitee), string(p.Role), key(w.Actor), ts(w))
	// A failed invitation's pending row is renewed.
	tx.Exec(`INSERT INTO memberships (org_id, user_id, role, state, public)
		VALUES (`+orgID+`, `+userID+`, ?, 'pending', 0)
		ON CONFLICT (org_id, user_id) DO UPDATE SET role = excluded.role`,
		key(p.Org), key(p.Invitee), string(p.Role))
}

// countInvitationChange records an invitation-type change for the rate
// limit.
func countInvitationChange(tx statedb.Tx, w write.Write, org string) {
	tx.Exec(`INSERT INTO invitation_changes (seq, org_id, ends_at) VALUES (?, `+orgID+`, ?)`,
		w.Seq, key(org), statedb.FormatTime(w.At.Add(invitationWindow)))
}

// applyInvitationAccepted makes the membership active and adds the invitee
// to the invitation's teams as a member (orgdomain.InvitationAccepted).
func applyInvitationAccepted(tx statedb.Tx, _ write.Write, p orgdomain.InvitationAccepted) {
	tx.Exec(`UPDATE memberships SET state = 'active' WHERE org_id = `+orgID+` AND user_id = `+userID,
		key(p.Org), key(p.Invitee))
	const invitation = `(SELECT id FROM org_invitations WHERE org_id = ` + orgID + ` AND invitee_id = ` + userID + `)`
	tx.ExecAll(`INSERT INTO team_members (team_id, org_id, user_id, role)
		SELECT it.team_id, `+orgID+`, `+userID+`, 'member' FROM org_invitation_teams it WHERE it.invitation_id = `+invitation+`
		ON CONFLICT DO NOTHING`,
		key(p.Org), key(p.Invitee), key(p.Org), key(p.Invitee))
	dropInvitation(tx, p.Org, p.Invitee, false)
}

// dropInvitation deletes a user's invitation to the organisation, if any,
// remembering its ID as cancelled when it was.
func dropInvitation(tx statedb.Tx, org, user string, cancelled bool) {
	if cancelled {
		tx.ExecAll(`INSERT INTO cancelled_org_invitations (id, org_id)
			SELECT id, org_id FROM org_invitations WHERE org_id = `+orgID+` AND invitee_id = `+userID,
			key(org), key(user))
	}
	tx.ExecAll(`DELETE FROM org_invitations WHERE org_id = `+orgID+` AND invitee_id = `+userID, key(org), key(user))
}

func applyMemberRoleChanged(tx statedb.Tx, w write.Write, p orgdomain.MemberRoleChanged) {
	tx.Exec(`UPDATE memberships SET role = ? WHERE org_id = `+orgID+` AND user_id = `+userID,
		string(p.Role), key(p.Org), key(p.Member))
	countInvitationChange(tx, w, p.Org)
}

func applyMembershipPublicised(tx statedb.Tx, _ write.Write, p orgdomain.MembershipPublicised) {
	setPublic(tx, p.Org, p.Member, 1)
}

func applyMembershipConcealed(tx statedb.Tx, _ write.Write, p orgdomain.MembershipConcealed) {
	setPublic(tx, p.Org, p.Member, 0)
}

func setPublic(tx statedb.Tx, org, member string, public int) {
	tx.Exec(`UPDATE memberships SET public = ? WHERE org_id = `+orgID+` AND user_id = `+userID,
		public, key(org), key(member))
}

// A removed member's direct grants stay (believed, as in orgdomain), so only
// the membership row goes (with their team memberships, by the foreign key);
// the permissions system drops their base access. A pending member's
// invitation is cancelled.
func applyMemberRemoved(tx statedb.Tx, _ write.Write, p orgdomain.MemberRemoved) {
	dropInvitation(tx, p.Org, p.Member, true)
	tx.Exec(`DELETE FROM memberships WHERE org_id = `+orgID+` AND user_id = `+userID,
		key(p.Org), key(p.Member))
}

// applyOrgInvitationCancelled deletes the invitation, and a user's pending
// membership, remembering its ID (orgdomain.OrgInvitationCancelled).
func applyOrgInvitationCancelled(tx statedb.Tx, _ write.Write, p orgdomain.OrgInvitationCancelled) {
	if p.Email != "" {
		tx.Exec(`INSERT INTO cancelled_org_invitations (id, org_id)
			SELECT id, org_id FROM org_invitations WHERE org_id = `+orgID+` AND email_key = ?`, key(p.Org), key(p.Email))
		tx.Exec(`DELETE FROM org_invitations WHERE org_id = `+orgID+` AND email_key = ?`, key(p.Org), key(p.Email))
		return
	}
	dropInvitation(tx, p.Org, p.Invitee, true)
	tx.Exec(`DELETE FROM memberships WHERE org_id = `+orgID+` AND user_id = `+userID+` AND state = 'pending'`,
		key(p.Org), key(p.Invitee))
}

// orgRepoIDs selects the organisation's repositories, by its login.
const orgRepoIDs = `SELECT id FROM repos WHERE owner_id = ` + orgID

// applyMemberConvertedToOutsideCollaborator gives the member a direct grant
// at their best team grant on each of the organisation's repositories, kept
// where their direct grant is higher, then removes the membership and with
// it their team memberships (orgdomain.MemberConvertedToOutsideCollaborator).
func applyMemberConvertedToOutsideCollaborator(tx statedb.Tx, _ write.Write, p orgdomain.MemberConvertedToOutsideCollaborator) {
	type grant struct {
		repo int64
		perm orgdomain.Permission
	}
	rows := statedb.All(tx.DB, func(r *sql.Rows) (grant, error) {
		var g grant
		var perm string
		err := r.Scan(&g.repo, &perm)
		g.perm = orgdomain.Permission(perm)
		return g, err
	}, `SELECT g.repo_id, g.permission FROM (`+teamGrants+`) g
		WHERE g.user_id = `+userID+` AND g.repo_id IN (`+orgRepoIDs+`) ORDER BY g.repo_id`, key(p.Member), key(p.Org))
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
		tx.ExecAll(`INSERT INTO collaborations (repo_id, user_id, permission) VALUES (?, `+userID+`, ?)
			ON CONFLICT (repo_id, user_id) DO UPDATE SET permission = excluded.permission
			WHERE `+permRank("excluded.permission")+` > `+permRank("collaborations.permission"),
			repo, key(p.Member), string(best[repo]))
	}
	tx.Exec(`DELETE FROM memberships WHERE org_id = `+orgID+` AND user_id = `+userID,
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
func applyOutsideCollaboratorRemoved(tx statedb.Tx, _ write.Write, p orgdomain.OutsideCollaboratorRemoved) {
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
		tx.ExecAll(s.query, s.args...)
	}
}

// applyInvitationLimitsSet records the harness's invitation limits, keeping
// a value it leaves out.
func applyInvitationLimitsSet(tx statedb.Tx, _ write.Write, p orgdomain.InvitationLimitsSet) {
	tx.Exec(`INSERT INTO invitation_settings (only, rate_limit, lifetime) VALUES (1, ?, ?)
		ON CONFLICT (only) DO UPDATE SET rate_limit = COALESCE(excluded.rate_limit, rate_limit),
		lifetime = COALESCE(excluded.lifetime, lifetime)`, p.RateLimit, p.Lifetime)
}
