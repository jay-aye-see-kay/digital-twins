package orgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The applies of card 068's writes: follows, SSH keys and social accounts.

// socialFeature is card 068's: follows, SSH keys and social accounts.
func socialFeature() feature {
	return feature{
		Name:   "social",
		Tables: socialTables(),
		Writes: map[write.Type]statedb.Change{
			orgdomain.TypeUserFollowed:         statedb.Checked(checkUserFollowed, applyUserFollowed),
			orgdomain.TypeUserUnfollowed:       statedb.Checked(checkUserUnfollowed, applyUserUnfollowed),
			orgdomain.TypeSSHKeyAdded:          statedb.Checked(checkSSHKeyAdded, applySSHKeyAdded),
			orgdomain.TypeSSHKeyRemoved:        statedb.Checked(checkSSHKeyRemoved, applySSHKeyRemoved),
			orgdomain.TypeSocialAccountAdded:   statedb.Checked(checkSocialAccountAdded, applySocialAccountAdded),
			orgdomain.TypeSocialAccountRemoved: statedb.Checked(checkSocialAccountRemoved, applySocialAccountRemoved),
		},
		Bumps: socialBumpRules(),
	}
}

const (
	userByLogin    = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	accountByLogin = `(SELECT id FROM actors WHERE login_key = ? AND kind IN ('User', 'Organization'))`
)

func applyUserFollowed(ctx context.Context, tx statedb.Tx, w write.Write, p orgdomain.UserFollowed) error {
	return execOne(ctx, tx, `INSERT INTO follows (follower_id, target_id, seq) VALUES (`+userByLogin+`, `+accountByLogin+`, ?)`,
		key(p.Login), key(p.Target), w.Seq)
}

func applyUserUnfollowed(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.UserUnfollowed) error {
	return execOne(ctx, tx, `DELETE FROM follows WHERE follower_id = `+userByLogin+` AND target_id = `+accountByLogin,
		key(p.Login), key(p.Target))
}

func applySSHKeyAdded(ctx context.Context, tx statedb.Tx, w write.Write, p orgdomain.SSHKeyAdded) error {
	k, err := orgdomain.ParseSSHKey(p.Key)
	if err != nil {
		return fmt.Errorf("ssh key: %w", err) // which the check read
	}
	return execOne(ctx, tx, `INSERT INTO ssh_keys (id, user_id, use, title, key, read_only, created_at)
		VALUES (?, `+userByLogin+`, ?, ?, ?, ?, ?)`,
		ids.Database(w.Seq), key(p.Login), string(p.Use), p.Title, string(k), b2i(p.ReadOnly), ts(w))
}

func applySSHKeyRemoved(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.SSHKeyRemoved) error {
	if p.ID != 0 {
		return execOne(ctx, tx, `DELETE FROM ssh_keys WHERE id = ? AND user_id = `+userByLogin, p.ID, key(p.Login))
	}
	k, err := orgdomain.ParseSSHKey(p.Key)
	if err != nil {
		return fmt.Errorf("ssh key: %w", err) // which the check read
	}
	return execOne(ctx, tx, `DELETE FROM ssh_keys WHERE use = ? AND key = ? AND user_id = `+userByLogin,
		string(p.Use), string(k), key(p.Login))
}

func applySocialAccountAdded(ctx context.Context, tx statedb.Tx, w write.Write, p orgdomain.SocialAccountAdded) error {
	// One write may add several (card 080), in the order given (ord).
	for i, u := range p.URLs {
		ord := w.Seq*orgdomain.MaxSocialAccounts + int64(i)
		if err := execOne(ctx, tx, `INSERT INTO social_accounts (user_id, url, url_key, seq, ord) VALUES (`+userByLogin+`, ?, ?, ?, ?)`,
			key(p.Login), u, key(u), w.Seq, ord); err != nil {
			return err
		}
	}
	return nil
}

func applySocialAccountRemoved(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.SocialAccountRemoved) error {
	for _, u := range p.URLs {
		if err := execOne(ctx, tx, `DELETE FROM social_accounts WHERE user_id = `+userByLogin+` AND url_key = ?`, key(p.Login), key(u)); err != nil {
			return err
		}
	}
	return nil
}
