package orgdb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The apply functions record a write's direct effect. updated_at is not set
// here beyond creation: the updated_at system bumps it (bump.go).

// accountFeature is users and organisations: the accounts, their settings and
// plans.
func accountFeature() feature {
	return feature{
		tables: slices.Concat(accountTables(), orgTables()),
		writes: []change{
			{statedb.Checked(checkUserCreated, applyUserCreated), none("creation sets it")},
			{statedb.Checked(checkUserProfileChanged, applyUserProfileChanged), on("the user", "domain.md Actor",
				func(p orgdomain.UserProfileChanged) bump { return actorBump(p.Login) })},
			{statedb.Checked(checkUserTwoFactorSet, applyUserTwoFactorSet), none("security settings, not the profile (believed)")},
			{statedb.Checked(checkUserFlagged, applyUserFlagged), none("GitHub's decision about the account, not its profile (believed)")},
			{statedb.Checked(checkOrgCreated, applyOrgCreated), none("creation sets it")},
			{statedb.Checked(checkOrgProfileChanged, applyOrgProfileChanged), on("the organisation", "domain.md Organisation: profile changed",
				func(p orgdomain.OrgProfileChanged) bump { return actorBump(p.Org) })},
			{statedb.Checked(checkOrgSettingChanged, applyOrgSettingChanged), on("the organisation", "domain.md Organisation: setting changed",
				func(p orgdomain.OrgSettingChanged) bump { return actorBump(p.Org) })},
			{statedb.Checked(checkOrgPlanSet, applyOrgPlanSet), none("billing, not the profile; the harness sets it")},
		},
	}
}

const insertActor = `INSERT INTO actors (id, kind, login, login_key, name, description, email, location, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func applyUserCreated(tx statedb.Tx, w write.Write, p orgdomain.UserCreated) {
	// A user's bio is their description.
	tx.Exec(insertActor, w.Seq, "User", p.Login, key(p.Login), null(p.Name), null(p.Bio), null(p.Email), nil, ts(w), ts(w))
	if p.TimeZone == "" {
		return
	}
	tx.Exec(`UPDATE actors SET time_zone = ? WHERE id = ?`, p.TimeZone, w.Seq)
}

func applyUserProfileChanged(tx statedb.Tx, _ write.Write, p orgdomain.UserProfileChanged) {
	setName, name := optStr(p.Name)
	setEmail, email := optStr(p.Email)
	setBio, bio := optStr(p.Bio)
	setLoc, loc := optStr(p.Location)
	setZone, zone := optStr(p.TimeZone)
	tx.Exec(`UPDATE actors SET
			name = CASE WHEN ? THEN ? ELSE name END,
			email = CASE WHEN ? THEN ? ELSE email END,
			description = CASE WHEN ? THEN ? ELSE description END,
			location = CASE WHEN ? THEN ? ELSE location END,
			time_zone = CASE WHEN ? THEN ? ELSE time_zone END
		WHERE login_key = ?`, setName, name, setEmail, email, setBio, bio, setLoc, loc, setZone, zone, key(p.Login))
	applyProfile(tx, p)
}

func applyUserTwoFactorSet(tx statedb.Tx, _ write.Write, p orgdomain.UserTwoFactorSet) {
	tx.Exec(`INSERT INTO two_factor (user_id, method)
		SELECT id, ? FROM actors WHERE login_key = ? AND kind = 'User'
		ON CONFLICT (user_id) DO UPDATE SET method = excluded.method`, string(p.Method), key(p.Login))
}

// applyUserFlagged records the flag for search, which hides a flagged
// account and refuses its repository searches; it can't accept an invitation
// (orgdomain.UserFlagged).
func applyUserFlagged(tx statedb.Tx, _ write.Write, p orgdomain.UserFlagged) {
	if p.Lifted {
		tx.ExecAll(`DELETE FROM flagged WHERE user_id = (SELECT id FROM actors WHERE login_key = ?)`, key(p.Login))
		return
	}
	tx.ExecAll(`INSERT INTO flagged (user_id)
		SELECT id FROM actors WHERE login_key = ? AND kind = 'User'
		ON CONFLICT (user_id) DO NOTHING`, key(p.Login))
}

func applyOrgCreated(tx statedb.Tx, w write.Write, p orgdomain.OrgCreated) {
	tx.ExecAll(insertActor, w.Seq, "Organization", p.Login, key(p.Login),
		null(p.Name), p.Description, null(p.Email), null(p.Location), ts(w), ts(w))
	settings := settingsJSON(orgdomain.DefaultSettings())
	tx.ExecAll(`INSERT INTO orgs (actor_id, settings) VALUES (?, ?)`, w.Seq, settings)
	insertDefaultIssueTypes(tx, w) // card 090
	// The creator becomes the first owner; an organisation the harness
	// records has none (orgdomain.OrgCreated).
	if w.Actor == orgdomain.HarnessActor {
		return
	}
	tx.Exec(`INSERT INTO memberships (org_id, user_id, role, state, public)
		VALUES (?, (SELECT id FROM actors WHERE login_key = ?), 'admin', 'active', 0)`, w.Seq, key(w.Actor))
}

func applyOrgProfileChanged(tx statedb.Tx, _ write.Write, p orgdomain.OrgProfileChanged) {
	setName, name := optStr(p.Name)
	setDesc, desc := optStr(p.Description)
	setEmail, email := optStr(p.Email)
	setLoc, loc := optStr(p.Location)
	tx.Exec(`UPDATE actors SET
			name = CASE WHEN ? THEN ? ELSE name END,
			description = CASE WHEN ? THEN ? ELSE description END,
			email = CASE WHEN ? THEN ? ELSE email END,
			location = CASE WHEN ? THEN ? ELSE location END
		WHERE login_key = ?`, setName, name, setDesc, desc, setEmail, email, setLoc, loc, key(p.Org))
}

func applyOrgSettingChanged(tx statedb.Tx, _ write.Write, p orgdomain.OrgSettingChanged) {
	changeJSON(tx, `orgs`, `actor_id = (SELECT id FROM actors WHERE login_key = ?)`, key(p.Org), p.Change)
}

// changeJSON applies change to the settings JSON of the one row of table
// where cond holds.
func changeJSON[S any](tx statedb.Tx, table, cond string, arg any, change func(*S)) {
	rows := statedb.All(tx.DB, func(r *sql.Rows) (string, error) {
		var s string
		return s, r.Scan(&s)
	}, `SELECT settings FROM `+table+` WHERE `+cond, arg)
	if len(rows) != 1 {
		panic(fmt.Sprintf("expected to change 1 row, changed %d rows", len(rows)))
	}
	var s S
	if err := json.Unmarshal([]byte(rows[0]), &s); err != nil {
		panic(fmt.Sprintf("%s settings: %v", table, err))
	}
	change(&s)
	out := statedb.Must(json.Marshal(s))
	tx.Exec(`UPDATE `+table+` SET settings = ? WHERE `+cond, string(out), arg)
}

func applyOrgPlanSet(tx statedb.Tx, _ write.Write, p orgdomain.OrgPlanSet) {
	tx.Exec(`UPDATE orgs SET plan_name = ?, plan_space = ?, plan_private_repos = ?, plan_seats = ?
		WHERE actor_id = (SELECT id FROM actors WHERE login_key = ?)`, p.Name, p.Space, p.PrivateRepos, p.Seats, key(p.Org))
}
