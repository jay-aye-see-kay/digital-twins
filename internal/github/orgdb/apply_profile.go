package orgdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// profileFeature is card 080's: an address's visibility, which is a column of
// emails, and a user's status.
func profileFeature() feature {
	return feature{
		tables: profileTables(),
		// profileBumpRules are card 080's rules. Believed: the email
		// visibility is a setting of the account, as its addresses are
		// (user_email_set), and a status has times of its own (UserStatus's
		// createdAt and updatedAt), not the profile's.
		writes: []change{
			{statedb.Checked(checkUserEmailVisibilitySet, applyUserEmailVisibilitySet), none("the addresses are the account's settings, not its profile (believed)")},
			{statedb.Checked(checkUserStatusChanged, applyUserStatusChanged), none("a status has its own updatedAt, not the profile's (believed)")},
		},
	}
}

// applyUserEmailVisibilitySet sets the primary address's visibility (the
// domain checked there is one).
func applyUserEmailVisibilitySet(tx statedb.Tx, _ write.Write, p orgdomain.UserEmailVisibilitySet) {
	tx.Exec(`UPDATE emails SET visibility = ? WHERE is_primary = 1 AND user_id = `+userByLogin,
		string(p.Visibility), key(p.Login))
}

// applyUserStatusChanged sets, changes or clears the user's status. A
// status that has expired by the write's time is gone: the new one starts
// afresh, with the write's ID and creation time.
func applyUserStatusChanged(tx statedb.Tx, w write.Write, p orgdomain.UserStatusChanged) {
	at := ts(w)
	tx.ExecAll(`DELETE FROM user_statuses WHERE user_id = `+userByLogin+`
		AND (? OR (expires_at IS NOT NULL AND expires_at <= ?))`, key(p.Login), p.Clears(), at)
	if p.Clears() {
		return
	}
	var expires any
	if p.ExpiresAt != nil {
		expires = statedb.FormatTime(*p.ExpiresAt)
	}
	var org any
	if p.Org != "" {
		org = key(p.Org)
	}
	tx.Exec(`INSERT INTO user_statuses (user_id, id, emoji, message, limited, expires_at, org_id, created_at, updated_at)
		SELECT u.id, ?, ?, ?, ?, ?, (SELECT id FROM actors WHERE login_key = ? AND kind = 'Organization'), ?, ?
		FROM actors u WHERE u.login_key = ? AND u.kind = 'User'
		ON CONFLICT (user_id) DO UPDATE SET emoji = excluded.emoji, message = excluded.message, limited = excluded.limited,
			expires_at = excluded.expires_at, org_id = excluded.org_id, updated_at = excluded.updated_at`,
		ids.Database(w.Seq), null(p.Emoji), null(p.Message), b2i(p.LimitedAvailability), expires, org, at, at, key(p.Login))
}
