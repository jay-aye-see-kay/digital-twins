package orgproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The apply functions record an event's direct effect. updated_at is not set
// here beyond creation: the updated_at system bumps it (bump.go).

// accountFeature is users and organisations: the accounts, their settings and
// plans.
func accountFeature() feature {
	return feature{
		Name:   "accounts",
		Tables: slices.Concat(accountTables(), orgTables()),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeUserCreated:        projection.Checked(checkUserCreated, applyUserCreated),
			orgdomain.TypeUserProfileChanged: projection.Checked(checkUserProfileChanged, applyUserProfileChanged),
			orgdomain.TypeUserTwoFactorSet:   projection.Checked(checkUserTwoFactorSet, applyUserTwoFactorSet),
			orgdomain.TypeUserFlagged:        projection.Checked(checkUserFlagged, applyUserFlagged),
			orgdomain.TypeOrgCreated:         projection.Checked(checkOrgCreated, applyOrgCreated),
			orgdomain.TypeOrgProfileChanged:  projection.Checked(checkOrgProfileChanged, applyOrgProfileChanged),
			orgdomain.TypeOrgSettingChanged:  projection.Checked(checkOrgSettingChanged, applyOrgSettingChanged),
			orgdomain.TypeOrgPlanSet:         projection.Checked(checkOrgPlanSet, applyOrgPlanSet),
		},
		Bumps: accountBumpRules(),
	}
}

func accountBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeUserCreated: none("creation sets it"),
		orgdomain.TypeUserProfileChanged: on("the user", "domain.md Actor",
			func(p orgdomain.UserProfileChanged) bump { return actorBump(p.Login) }),
		orgdomain.TypeUserTwoFactorSet: none("security settings, not the profile (believed)"),
		orgdomain.TypeUserFlagged:      none("GitHub's decision about the account, not its profile (believed)"),
		orgdomain.TypeOrgCreated:       none("creation sets it"),
		orgdomain.TypeOrgProfileChanged: on("the organisation", "domain.md Organisation: profile changed",
			func(p orgdomain.OrgProfileChanged) bump { return actorBump(p.Org) }),
		orgdomain.TypeOrgSettingChanged: on("the organisation", "domain.md Organisation: setting changed",
			func(p orgdomain.OrgSettingChanged) bump { return actorBump(p.Org) }),
		orgdomain.TypeOrgPlanSet: none("billing, not the profile; the harness sets it"),
	}
}

const insertActor = `INSERT INTO actors (id, kind, login, login_key, name, description, email, location, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func applyUserCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.UserCreated) error {
	// A user's bio is their description.
	if err := execOne(ctx, tx, insertActor, ev.Seq, "User", p.Login, key(p.Login), null(p.Name), null(p.Bio), null(p.Email), nil, ts(ev), ts(ev)); err != nil {
		return err
	}
	if p.TimeZone == "" {
		return nil
	}
	return execOne(ctx, tx, `UPDATE actors SET time_zone = ? WHERE id = ?`, p.TimeZone, ev.Seq)
}

func applyUserProfileChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.UserProfileChanged) error {
	setName, name := optStr(p.Name)
	setEmail, email := optStr(p.Email)
	setBio, bio := optStr(p.Bio)
	setLoc, loc := optStr(p.Location)
	setZone, zone := optStr(p.TimeZone)
	if err := execOne(ctx, tx, `UPDATE actors SET
			name = CASE WHEN ? THEN ? ELSE name END,
			email = CASE WHEN ? THEN ? ELSE email END,
			description = CASE WHEN ? THEN ? ELSE description END,
			location = CASE WHEN ? THEN ? ELSE location END,
			time_zone = CASE WHEN ? THEN ? ELSE time_zone END
		WHERE login_key = ?`, setName, name, setEmail, email, setBio, bio, setLoc, loc, setZone, zone, key(p.Login)); err != nil {
		return err
	}
	return applyProfile(ctx, tx, p)
}

func applyUserTwoFactorSet(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.UserTwoFactorSet) error {
	return execOne(ctx, tx, `INSERT INTO two_factor (user_id, method)
		SELECT id, ? FROM actors WHERE login_key = ? AND kind = 'User'
		ON CONFLICT (user_id) DO UPDATE SET method = excluded.method`, string(p.Method), key(p.Login))
}

// applyUserFlagged records the flag for search, which hides a flagged
// account and refuses its repository searches; the domain refuses its
// acceptance of an invitation (orgdomain.UserFlagged).
func applyUserFlagged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.UserFlagged) error {
	if p.Lifted {
		return exec(ctx, tx, `DELETE FROM flagged WHERE user_id = (SELECT id FROM actors WHERE login_key = ?)`, key(p.Login))
	}
	return exec(ctx, tx, `INSERT INTO flagged (user_id)
		SELECT id FROM actors WHERE login_key = ? AND kind = 'User'
		ON CONFLICT (user_id) DO NOTHING`, key(p.Login))
}

func applyOrgCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.OrgCreated) error {
	if err := exec(ctx, tx, insertActor, ev.Seq, "Organization", p.Login, key(p.Login),
		null(p.Name), p.Description, null(p.Email), null(p.Location), ts(ev), ts(ev)); err != nil {
		return err
	}
	settings, err := settingsJSON(orgdomain.DefaultSettings())
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `INSERT INTO orgs (actor_id, settings) VALUES (?, ?)`, ev.Seq, settings); err != nil {
		return err
	}
	if err := insertDefaultIssueTypes(ctx, tx, ev); err != nil { // card 090
		return err
	}
	// The creator becomes the first owner; an organisation the harness
	// records has none (orgdomain.OrgCreated).
	if ev.Actor == orgdomain.HarnessActor {
		return nil
	}
	return execOne(ctx, tx, `INSERT INTO memberships (org_id, user_id, role, state, public)
		VALUES (?, (SELECT id FROM actors WHERE login_key = ?), 'admin', 'active', 0)`, ev.Seq, key(ev.Actor))
}

func applyOrgProfileChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.OrgProfileChanged) error {
	setName, name := optStr(p.Name)
	setDesc, desc := optStr(p.Description)
	setEmail, email := optStr(p.Email)
	setLoc, loc := optStr(p.Location)
	return execOne(ctx, tx, `UPDATE actors SET
			name = CASE WHEN ? THEN ? ELSE name END,
			description = CASE WHEN ? THEN ? ELSE description END,
			email = CASE WHEN ? THEN ? ELSE email END,
			location = CASE WHEN ? THEN ? ELSE location END
		WHERE login_key = ?`, setName, name, setDesc, desc, setEmail, email, setLoc, loc, key(p.Org))
}

func applyOrgSettingChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.OrgSettingChanged) error {
	return changeJSON(ctx, tx, `orgs`, `actor_id = (SELECT id FROM actors WHERE login_key = ?)`, key(p.Org), p.Change)
}

// changeJSON applies change to the settings JSON of the one row of table
// where cond holds.
func changeJSON[S any](ctx context.Context, tx projection.Tx, table, cond string, arg any, change func(*S)) error {
	rows, err := queryAll(ctx, tx, func(r *sql.Rows) (string, error) {
		var s string
		return s, scanErr(r.Scan(&s))
	}, `SELECT settings FROM `+table+` WHERE `+cond, arg)
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return fmt.Errorf("%w: expected to change 1 row, changed %d rows", projection.ErrFault, len(rows))
	}
	var s S
	if err := json.Unmarshal([]byte(rows[0]), &s); err != nil {
		return fmt.Errorf("%w: %s settings: %w", projection.ErrDatabase, table, err)
	}
	change(&s)
	out, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("%w: %s settings: %w", projection.ErrDatabase, table, err)
	}
	return execOne(ctx, tx, `UPDATE `+table+` SET settings = ? WHERE `+cond, string(out), arg)
}

func applyOrgPlanSet(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.OrgPlanSet) error {
	return execOne(ctx, tx, `UPDATE orgs SET plan_name = ?, plan_space = ?, plan_private_repos = ?, plan_seats = ?
		WHERE actor_id = (SELECT id FROM actors WHERE login_key = ?)`, p.Name, p.Space, p.PrivateRepos, p.Seats, key(p.Org))
}
