package orgdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Repository invitations (card 036): a pending row until the invitee accepts,
// which turns it into a collaborations row, or it is removed.

// repoInvitationFeature is card 036's: invitations to collaborate.
func repoInvitationFeature() feature {
	return feature{
		tables: repoInvitationTables(),
		writes: []change{
			// Captured (org-reads): neither the repository's nor the organisation's
			// updated_at moved through charlie's invitation and acceptance.
			{statedb.Checked(checkCollaboratorInvited, applyCollaboratorInvited), rule{Bumps: bumpsNothing, Status: statedb.Captured, Source: "org-reads"}},
			{statedb.Checked(checkCollaboratorInvitationAccepted, applyCollaboratorInvitationAccepted), rule{Bumps: bumpsNothing, Status: statedb.Captured, Source: "org-reads"}},
			{statedb.Checked(checkCollaboratorInvitationRemoved, applyCollaboratorInvitationRemoved), none("open: domain.md question 8")},
			{statedb.Checked(checkCollaboratorInvitationChanged, applyCollaboratorInvitationChanged), none("open: domain.md question 8")},
			{statedb.Checked(checkCollaboratorInvitationDeclined, applyCollaboratorInvitationDeclined), none("open: domain.md question 8")},
		},
	}
}

func applyCollaboratorInvited(tx statedb.Tx, w write.Write, p orgdomain.CollaboratorInvited) {
	tx.Exec(`INSERT INTO repo_invitations (id, repo_id, invitee_id, inviter_id, permission, created_at)
		VALUES (?, `+repoID+`, `+userID+`, (SELECT id FROM actors WHERE login_key = ?), ?, ?)`,
		ids.Database(w.Seq), key(p.Repo), key(p.User), key(w.Actor), string(p.Permission), ts(w))
	tx.Exec(`INSERT INTO repo_invitations_sent (seq, repo_id, ends_at) VALUES (?, `+repoID+`, ?)`,
		w.Seq, key(p.Repo), statedb.FormatTime(w.At.Add(invitationWindow)))
}

func applyCollaboratorInvitationAccepted(tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationAccepted) {
	tx.Exec(`INSERT INTO collaborations (repo_id, user_id, permission)
		SELECT repo_id, invitee_id, permission FROM repo_invitations
		WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		key(p.Repo), key(p.User))
	deleteInvitation(tx, p.Repo, p.User)
}

func applyCollaboratorInvitationRemoved(tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationRemoved) {
	deleteInvitation(tx, p.Repo, p.User)
}

func applyCollaboratorInvitationDeclined(tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationDeclined) {
	deleteInvitation(tx, p.Repo, p.User)
}

func applyCollaboratorInvitationChanged(tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationChanged) {
	tx.Exec(`UPDATE repo_invitations SET permission = ? WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		string(p.Permission), key(p.Repo), key(p.User))
}

func deleteInvitation(tx statedb.Tx, repo, user string) {
	tx.Exec(`DELETE FROM repo_invitations WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		key(repo), key(user))
}
