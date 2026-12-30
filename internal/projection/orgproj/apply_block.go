package orgproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// blockFeature is card 078's: accounts blocked by an organisation or a user.
func blockFeature() feature {
	return feature{
		Name:   "blocks",
		Tables: blockTables(),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeUserBlocked:   projection.Checked(checkUserBlocked, applyUserBlocked),
			orgdomain.TypeUserUnblocked: projection.Checked(checkUserUnblocked, applyUserUnblocked),
		},
		Bumps: blockBumpRules(),
	}
}

func blockBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeUserBlocked:   none("a block is the blocker's settings, not a profile; what it takes bumps nothing either (card 078)"),
		orgdomain.TypeUserUnblocked: none("a block is the blocker's settings, not a profile (card 078)"),
	}
}

// applyUserBlocked records a block and applies what it does, the rule in
// orgdomain.UserBlocked's doc: an organisation's block takes the user's
// direct grants and pending invitations on its repositories (and the
// invitations they sent there, as a removed collaborator's) and their
// pending invitation to join; a user's takes the blocked user's grants and
// invitations on the blocker's own repositories, and the blocker's grants on
// and invitations to the blocked user's. The permissions system then recomputes
// what each can see, and prproj's unassigns the user.
func applyUserBlocked(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.UserBlocked) error {
	const blocker = `(SELECT id FROM actors WHERE login_key = ?)`
	if err := execOne(ctx, tx, `INSERT INTO blocks (blocker_id, user_id, seq, created_at)
		VALUES (`+blocker+`, `+userID+`, ?, ?)`, key(p.Blocker), key(p.User), ev.Seq, ts(ev)); err != nil {
		return err
	}
	ownRepos := `SELECT id FROM repos WHERE owner_id = ` + blocker
	for _, s := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM collaborations WHERE user_id = ` + userID + ` AND repo_id IN (` + ownRepos + `)`, []any{key(p.User), key(p.Blocker)}},
		{`DELETE FROM repo_invitations WHERE invitee_id = ` + userID + ` AND repo_id IN (` + ownRepos + `)`, []any{key(p.User), key(p.Blocker)}},
		// Their stars and watches there (card 069).
		{`DELETE FROM stars WHERE user_id = ` + userID + ` AND repo_id IN (` + ownRepos + `)`, []any{key(p.User), key(p.Blocker)}},
		{`DELETE FROM subscriptions WHERE user_id = ` + userID + ` AND repo_id IN (` + ownRepos + `)`, []any{key(p.User), key(p.Blocker)}},
		// The invitations they sent there, as a removed collaborator's
		// (applyCollaboratorRemoved, card 075).
		{`DELETE FROM repo_invitations WHERE inviter_id = ` + userID + ` AND repo_id IN (` + ownRepos + `)`, []any{key(p.User), key(p.Blocker)}},
		// An organisation's pending invitation to join; a user has no
		// members, so this matches nothing for a user's block.
		{`DELETE FROM org_invitations WHERE org_id = ` + blocker + ` AND invitee_id = ` + userID, []any{key(p.Blocker), key(p.User)}},
		{`DELETE FROM memberships WHERE org_id = ` + blocker + ` AND user_id = ` + userID + ` AND state = 'pending'`, []any{key(p.Blocker), key(p.User)}},
		// The blocked user's follow of the blocker (card 068,
		// orgdomain.UserBlocked).
		{`DELETE FROM follows WHERE follower_id = ` + userID + ` AND target_id = ` + blocker, []any{key(p.User), key(p.Blocker)}},
		// The blocker's invitations to the blocked user's own repositories:
		// an organisation is never invited, so this matches nothing for one.
		// Nor is it a collaborator, whose grants there go the same way.
		{`DELETE FROM repo_invitations WHERE invitee_id = ` + blocker + ` AND repo_id IN (SELECT id FROM repos WHERE owner_id = ` + userID + `)`, []any{key(p.Blocker), key(p.User)}},
		{`DELETE FROM collaborations WHERE user_id = ` + blocker + ` AND repo_id IN (SELECT id FROM repos WHERE owner_id = ` + userID + `)`, []any{key(p.Blocker), key(p.User)}},
	} {
		if err := exec(ctx, tx, s.query, s.args...); err != nil {
			return err
		}
	}
	return nil
}

func applyUserUnblocked(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.UserUnblocked) error {
	return execOne(ctx, tx, `DELETE FROM blocks WHERE blocker_id = (SELECT id FROM actors WHERE login_key = ?)
		AND user_id = `+userID, key(p.Blocker), key(p.User))
}
