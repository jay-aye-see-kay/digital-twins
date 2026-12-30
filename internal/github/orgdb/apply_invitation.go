package orgdb

import (
	"context"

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
		Name:   "repository invitations",
		Tables: repoInvitationTables(),
		Writes: map[write.Type]statedb.Change{
			orgdomain.TypeCollaboratorInvited:            statedb.Checked(checkCollaboratorInvited, applyCollaboratorInvited),
			orgdomain.TypeCollaboratorInvitationAccepted: statedb.Checked(checkCollaboratorInvitationAccepted, applyCollaboratorInvitationAccepted),
			orgdomain.TypeCollaboratorInvitationRemoved:  statedb.Checked(checkCollaboratorInvitationRemoved, applyCollaboratorInvitationRemoved),
			orgdomain.TypeCollaboratorInvitationChanged:  statedb.Checked(checkCollaboratorInvitationChanged, applyCollaboratorInvitationChanged),
			orgdomain.TypeCollaboratorInvitationDeclined: statedb.Checked(checkCollaboratorInvitationDeclined, applyCollaboratorInvitationDeclined),
		},
		Bumps: repoInvitationBumpRules(),
	}
}

func repoInvitationBumpRules() map[write.Type]rule {
	return map[write.Type]rule{
		// Captured (org-reads): neither the repository's nor the organisation's
		// updated_at moved through charlie's invitation and acceptance.
		orgdomain.TypeCollaboratorInvited:            {Bumps: bumpsNothing, Status: statedb.Captured, Source: "org-reads"},
		orgdomain.TypeCollaboratorInvitationAccepted: {Bumps: bumpsNothing, Status: statedb.Captured, Source: "org-reads"},
		orgdomain.TypeCollaboratorInvitationRemoved:  none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorInvitationChanged:  none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorInvitationDeclined: none("open: domain.md question 8"),
	}
}

func applyCollaboratorInvited(ctx context.Context, tx statedb.Tx, w write.Write, p orgdomain.CollaboratorInvited) error {
	if err := execOne(ctx, tx, `INSERT INTO repo_invitations (id, repo_id, invitee_id, inviter_id, permission, created_at)
		VALUES (?, `+repoID+`, `+userID+`, (SELECT id FROM actors WHERE login_key = ?), ?, ?)`,
		ids.Database(w.Seq), key(p.Repo), key(p.User), key(w.Actor), string(p.Permission), ts(w)); err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO repo_invitations_sent (seq, repo_id, ends_at) VALUES (?, `+repoID+`, ?)`,
		w.Seq, key(p.Repo), statedb.FormatTime(w.At.Add(invitationWindow)))
}

func applyCollaboratorInvitationAccepted(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationAccepted) error {
	if err := execOne(ctx, tx, `INSERT INTO collaborations (repo_id, user_id, permission)
		SELECT repo_id, invitee_id, permission FROM repo_invitations
		WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		key(p.Repo), key(p.User)); err != nil {
		return err
	}
	return deleteInvitation(ctx, tx, p.Repo, p.User)
}

func applyCollaboratorInvitationRemoved(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationRemoved) error {
	return deleteInvitation(ctx, tx, p.Repo, p.User)
}

func applyCollaboratorInvitationDeclined(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationDeclined) error {
	return deleteInvitation(ctx, tx, p.Repo, p.User)
}

func applyCollaboratorInvitationChanged(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.CollaboratorInvitationChanged) error {
	return execOne(ctx, tx, `UPDATE repo_invitations SET permission = ? WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		string(p.Permission), key(p.Repo), key(p.User))
}

func deleteInvitation(ctx context.Context, tx statedb.Tx, repo, user string) error {
	return execOne(ctx, tx, `DELETE FROM repo_invitations WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		key(repo), key(user))
}
