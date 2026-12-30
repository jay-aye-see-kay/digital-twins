package orgproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// userFeature is card 067's: a user's profile beyond their account, which
// user_profile_changed also writes, and their email addresses.
func userFeature() feature {
	return feature{
		Name:   "user profiles",
		Tables: userTables(),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeUserEmailSet: projection.Checked(checkUserEmailSet, applyUserEmailSet),
		},
		Bumps: userBumpRules(),
	}
}

func userBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeUserEmailSet: none("the addresses are the account's settings, not its profile (believed)"),
	}
}

// applyProfile records the profile fields of a user_profile_changed that
// live in profiles (card 067), creating the user's row the first time.
func applyProfile(ctx context.Context, tx projection.Tx, p orgdomain.UserProfileChanged) error {
	if p.Company == nil && p.Blog == nil && p.TwitterUsername == nil && p.Hireable == nil && p.Pronouns == nil {
		return nil
	}
	setCompany, company := optStr(p.Company)
	setBlog, blog := optStr(p.Blog)
	setTwitter, twitter := optStr(p.TwitterUsername)
	var hireable *int
	if p.Hireable != nil {
		hireable = new(b2i(*p.Hireable))
	}
	setHireable, hire := opt(hireable)
	setPronouns, pronouns := optStr(p.Pronouns)
	if err := exec(ctx, tx, `INSERT INTO profiles (user_id) SELECT id FROM actors WHERE login_key = ? AND kind = 'User'
		ON CONFLICT (user_id) DO NOTHING`, key(p.Login)); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE profiles SET
			company = CASE WHEN ? THEN ? ELSE company END,
			blog = CASE WHEN ? THEN ? ELSE blog END,
			twitter_username = CASE WHEN ? THEN ? ELSE twitter_username END,
			hireable = CASE WHEN ? THEN ? ELSE hireable END,
			pronouns = CASE WHEN ? THEN ? ELSE pronouns END
		WHERE user_id = (SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`,
		setCompany, company, setBlog, blog, setTwitter, twitter, setHireable, hire, setPronouns, pronouns, key(p.Login))
}

// applyUserEmailSet records an address, replacing the one with the same
// address (keeping its place); a new primary demotes the old one, which
// loses its visibility.
func applyUserEmailSet(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.UserEmailSet) error {
	const user = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	if p.Primary {
		if err := exec(ctx, tx, `UPDATE emails SET is_primary = 0, visibility = NULL WHERE user_id = `+user, key(p.Login)); err != nil {
			return err
		}
	}
	return execOne(ctx, tx, `INSERT INTO emails (user_id, email, email_key, seq, is_primary, verified, visibility)
		SELECT id, ?, ?, ?, ?, ?, ? FROM actors WHERE login_key = ? AND kind = 'User'
		ON CONFLICT (user_id, email_key) DO UPDATE SET email = excluded.email, is_primary = excluded.is_primary,
			verified = excluded.verified, visibility = excluded.visibility`,
		p.Email, key(p.Email), ev.Seq, b2i(p.Primary), b2i(p.Verified), null(string(p.Visibility)), key(p.Login))
}
