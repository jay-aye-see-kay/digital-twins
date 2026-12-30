package orgdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The applies of card 068's writes: follows, SSH keys and social accounts.

// socialFeature is card 068's: follows, SSH keys and social accounts.
func socialFeature() feature {
	return feature{
		tables: socialTables(),
		// socialBumpRules are card 068's rules.
		writes: []change{
			// Card 068. A follow changes counts, not the profile; keys are
			// settings. Social accounts are edited with the profile, on its form.
			{statedb.Checked(checkUserFollowed, applyUserFollowed), none("the follow counts are derived, not the profile (believed)")},
			{statedb.Checked(checkUserUnfollowed, applyUserUnfollowed), none("the follow counts are derived, not the profile (believed)")},
			{statedb.Checked(checkSSHKeyAdded, applySSHKeyAdded), none("the account's settings, not its profile (believed)")},
			{statedb.Checked(checkSSHKeyRemoved, applySSHKeyRemoved), none("the account's settings, not its profile (believed)")},
			{statedb.Checked(checkSocialAccountAdded, applySocialAccountAdded), on("the user", "domain.md Actor: part of the profile (believed)",
				func(p orgdomain.SocialAccountAdded) bump { return actorBump(p.Login) })},
			{statedb.Checked(checkSocialAccountRemoved, applySocialAccountRemoved), on("the user", "domain.md Actor: part of the profile (believed)",
				func(p orgdomain.SocialAccountRemoved) bump { return actorBump(p.Login) })},
		},
	}
}

const (
	userByLogin    = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	accountByLogin = `(SELECT id FROM actors WHERE login_key = ? AND kind IN ('User', 'Organization'))`
)

func applyUserFollowed(tx statedb.Tx, w write.Write, p orgdomain.UserFollowed) {
	tx.Exec(`INSERT INTO follows (follower_id, target_id, seq) VALUES (`+userByLogin+`, `+accountByLogin+`, ?)`,
		key(p.Login), key(p.Target), w.Seq)
}

func applyUserUnfollowed(tx statedb.Tx, _ write.Write, p orgdomain.UserUnfollowed) {
	tx.Exec(`DELETE FROM follows WHERE follower_id = `+userByLogin+` AND target_id = `+accountByLogin,
		key(p.Login), key(p.Target))
}

func applySSHKeyAdded(tx statedb.Tx, w write.Write, p orgdomain.SSHKeyAdded) {
	k := statedb.Must(orgdomain.ParseSSHKey(p.Key))
	tx.Exec(`INSERT INTO ssh_keys (id, user_id, use, title, key, read_only, created_at)
		VALUES (?, `+userByLogin+`, ?, ?, ?, ?, ?)`,
		ids.Database(w.Seq), key(p.Login), string(p.Use), p.Title, string(k), b2i(p.ReadOnly), ts(w))
}

func applySSHKeyRemoved(tx statedb.Tx, _ write.Write, p orgdomain.SSHKeyRemoved) {
	if p.ID != 0 {
		tx.Exec(`DELETE FROM ssh_keys WHERE id = ? AND user_id = `+userByLogin, p.ID, key(p.Login))
		return
	}
	k := statedb.Must(orgdomain.ParseSSHKey(p.Key))
	tx.Exec(`DELETE FROM ssh_keys WHERE use = ? AND key = ? AND user_id = `+userByLogin,
		string(p.Use), string(k), key(p.Login))
}

func applySocialAccountAdded(tx statedb.Tx, w write.Write, p orgdomain.SocialAccountAdded) {
	// One write may add several (card 080), in the order given (ord).
	for i, u := range p.URLs {
		ord := w.Seq*orgdomain.MaxSocialAccounts + int64(i)
		tx.Exec(`INSERT INTO social_accounts (user_id, url, url_key, seq, ord) VALUES (`+userByLogin+`, ?, ?, ?, ?)`,
			key(p.Login), u, key(u), w.Seq, ord)
	}
}

func applySocialAccountRemoved(tx statedb.Tx, _ write.Write, p orgdomain.SocialAccountRemoved) {
	for _, u := range p.URLs {
		tx.Exec(`DELETE FROM social_accounts WHERE user_id = `+userByLogin+` AND url_key = ?`, key(p.Login), key(u))
	}
}
