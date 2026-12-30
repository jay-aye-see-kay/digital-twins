package orgproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Repository invitations (card 036): a pending row until the invitee accepts,
// which turns it into a collaborations row, or it is removed.

// repoInvitationFeature is card 036's: invitations to collaborate.
func repoInvitationFeature() feature {
	return feature{
		Name:   "repository invitations",
		Tables: repoInvitationTables(),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeCollaboratorInvited:            projection.Checked(checkCollaboratorInvited, applyCollaboratorInvited),
			orgdomain.TypeCollaboratorInvitationAccepted: projection.Checked(checkCollaboratorInvitationAccepted, applyCollaboratorInvitationAccepted),
			orgdomain.TypeCollaboratorInvitationRemoved:  projection.Checked(checkCollaboratorInvitationRemoved, applyCollaboratorInvitationRemoved),
			orgdomain.TypeCollaboratorInvitationChanged:  projection.Checked(checkCollaboratorInvitationChanged, applyCollaboratorInvitationChanged),
			orgdomain.TypeCollaboratorInvitationDeclined: projection.Checked(checkCollaboratorInvitationDeclined, applyCollaboratorInvitationDeclined),
		},
		Bumps: repoInvitationBumpRules(),
	}
}

func repoInvitationBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		// Captured (org-reads): neither the repository's nor the organisation's
		// updated_at moved through charlie's invitation and acceptance.
		orgdomain.TypeCollaboratorInvited:            {Bumps: bumpsNothing, Status: projection.Captured, Source: "org-reads"},
		orgdomain.TypeCollaboratorInvitationAccepted: {Bumps: bumpsNothing, Status: projection.Captured, Source: "org-reads"},
		orgdomain.TypeCollaboratorInvitationRemoved:  none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorInvitationChanged:  none("open: domain.md question 8"),
		orgdomain.TypeCollaboratorInvitationDeclined: none("open: domain.md question 8"),
	}
}

func applyCollaboratorInvited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.CollaboratorInvited) error {
	if err := execOne(ctx, tx, `INSERT INTO repo_invitations (id, repo_id, invitee_id, inviter_id, permission, created_at)
		VALUES (?, `+repoID+`, `+userID+`, (SELECT id FROM actors WHERE login_key = ?), ?, ?)`,
		ids.Database(ev.Seq), key(p.Repo), key(p.User), key(ev.Actor), string(p.Permission), ts(ev)); err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO repo_invitations_sent (seq, repo_id, ends_at) VALUES (?, `+repoID+`, ?)`,
		ev.Seq, key(p.Repo), projection.FormatTime(ev.At.Add(invitationWindow)))
}

func applyCollaboratorInvitationAccepted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.CollaboratorInvitationAccepted) error {
	if err := execOne(ctx, tx, `INSERT INTO collaborations (repo_id, user_id, permission)
		SELECT repo_id, invitee_id, permission FROM repo_invitations
		WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		key(p.Repo), key(p.User)); err != nil {
		return err
	}
	return deleteInvitation(ctx, tx, p.Repo, p.User)
}

func applyCollaboratorInvitationRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.CollaboratorInvitationRemoved) error {
	return deleteInvitation(ctx, tx, p.Repo, p.User)
}

func applyCollaboratorInvitationDeclined(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.CollaboratorInvitationDeclined) error {
	return deleteInvitation(ctx, tx, p.Repo, p.User)
}

func applyCollaboratorInvitationChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.CollaboratorInvitationChanged) error {
	return execOne(ctx, tx, `UPDATE repo_invitations SET permission = ? WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		string(p.Permission), key(p.Repo), key(p.User))
}

func deleteInvitation(ctx context.Context, tx projection.Tx, repo, user string) error {
	return execOne(ctx, tx, `DELETE FROM repo_invitations WHERE repo_id = `+repoID+` AND invitee_id = `+userID,
		key(repo), key(user))
}
