package orgdb

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// profileFeature is card 080's: an address's visibility, which is a column of
// emails, and a user's status.
func profileFeature() feature {
	return feature{
		Name:   "user settings and status",
		Tables: profileTables(),
		Writes: map[write.Type]statedb.Change{
			orgdomain.TypeUserEmailVisibilitySet: statedb.Checked(checkUserEmailVisibilitySet, applyUserEmailVisibilitySet),
			orgdomain.TypeUserStatusChanged:      statedb.Checked(checkUserStatusChanged, applyUserStatusChanged),
		},
		Bumps: profileBumpRules(),
	}
}

// applyUserEmailVisibilitySet sets the primary address's visibility (the
// domain checked there is one).
func applyUserEmailVisibilitySet(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.UserEmailVisibilitySet) error {
	return execOne(ctx, tx, `UPDATE emails SET visibility = ? WHERE is_primary = 1 AND user_id = `+userByLogin,
		string(p.Visibility), key(p.Login))
}

// applyUserStatusChanged sets, changes or clears the user's status. A
// status that has expired by the write's time is gone: the new one starts
// afresh, with the write's ID and creation time.
func applyUserStatusChanged(ctx context.Context, tx statedb.Tx, w write.Write, p orgdomain.UserStatusChanged) error {
	at := ts(w)
	if err := exec(ctx, tx, `DELETE FROM user_statuses WHERE user_id = `+userByLogin+`
		AND (? OR (expires_at IS NOT NULL AND expires_at <= ?))`, key(p.Login), p.Clears(), at); err != nil {
		return err
	}
	if p.Clears() {
		return nil
	}
	var expires any
	if p.ExpiresAt != nil {
		expires = statedb.FormatTime(*p.ExpiresAt)
	}
	var org any
	if p.Org != "" {
		org = key(p.Org)
	}
	return execOne(ctx, tx, `INSERT INTO user_statuses (user_id, id, emoji, message, limited, expires_at, org_id, created_at, updated_at)
		SELECT u.id, ?, ?, ?, ?, ?, (SELECT id FROM actors WHERE login_key = ? AND kind = 'Organization'), ?, ?
		FROM actors u WHERE u.login_key = ? AND u.kind = 'User'
		ON CONFLICT (user_id) DO UPDATE SET emoji = excluded.emoji, message = excluded.message, limited = excluded.limited,
			expires_at = excluded.expires_at, org_id = excluded.org_id, updated_at = excluded.updated_at`,
		ids.Database(w.Seq), null(p.Emoji), null(p.Message), b2i(p.LimitedAvailability), expires, org, at, at, key(p.Login))
}
