package orgdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// teamFeature is an organisation's teams (cards 070 and 077).
func teamFeature() feature {
	return feature{
		tables: teamTables(),
		// Believed: an
		// edit bumps the team (GitHub's team updated_at, which teams/create's answer
		// starts at created_at); whether its members, repositories or a child team
		// bump it is open, and nothing is bumped until a capture says so.
		writes: []change{
			{statedb.Checked(checkTeamCreated, applyTeamCreated), none("creation sets it")},
			{statedb.Checked(checkTeamChanged, applyTeamChanged), rule{
				Bumps: "the team", Status: statedb.Believed, Source: "domain.md Teams: editing a team",
				row: rowOf(func(tx statedb.Tx, c orgdomain.TeamChanged) bump {
					slug := c.Team
					if c.Name != nil { // the system runs after the rename
						slug = orgdomain.TeamSlug(*c.Name)
					}
					return bump{"teams", idColumn, findTeam(tx, c.Org, slug)}
				}),
			}},
			{statedb.Checked(checkTeamDeleted, applyTeamDeleted), none("the team is gone")},
			{statedb.Checked(checkTeamMemberAdded, applyTeamMemberAdded), none("open: domain.md Teams")},
			{statedb.Checked(checkTeamMemberRemoved, applyTeamMemberRemoved), none("open: domain.md Teams")},
			{statedb.Checked(checkTeamRepoAdded, applyTeamRepoAdded), none("open: domain.md Teams")},
			{statedb.Checked(checkTeamRepoRemoved, applyTeamRepoRemoved), none("open: domain.md Teams")},
			// Card 077: believed none, as a repository's grant and a member
			// are; review assignment is a code review setting, not the team's
			// profile.
			{statedb.Checked(checkTeamsRepoGranted, applyTeamsRepoGranted), none("open: domain.md Teams")},
			{statedb.Checked(checkTeamReviewAssignmentChanged, applyTeamReviewAssignmentChanged), none("open: domain.md Teams")},
		},
	}
}

// teamID is a team's ID by its organisation's login and its slug.
const teamID = `(SELECT t.id FROM teams t WHERE t.org_id = ` + orgID + ` AND t.slug_key = ?)`

// findTeam is a team's ID, which the check found.
func findTeam(tx statedb.Tx, org, slug string) int64 {
	return statedb.One[int64](tx.DB, `SELECT `+teamID, key(org), key(slug))
}

func applyTeamCreated(tx statedb.Tx, w write.Write, p orgdomain.TeamCreated) {
	p = p.Defaults()
	slug := orgdomain.TeamSlug(p.Name)
	var parent any
	if p.Parent != "" {
		parent = findTeam(tx, p.Org, p.Parent)
	}
	tx.Exec(`INSERT INTO teams (id, org_id, name, slug, slug_key, description, privacy, notification_setting, default_permission, parent_id, created_at, updated_at)
		VALUES (?, `+orgID+`, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.Database(w.Seq), key(p.Org), p.Name, slug, key(slug), null(p.Description),
		string(p.Privacy), string(p.NotificationSetting), string(p.DefaultPermission), parent, ts(w), ts(w))
	// The creator is the team's maintainer, and so is each of Maintainers;
	// Repos are given at its default permission (orgdomain.TeamCreated).
	for _, m := range append([]string{w.Actor}, p.Maintainers...) {
		tx.ExecAll(`INSERT INTO team_members (team_id, org_id, user_id, role)
			VALUES (?, `+orgID+`, `+userID+`, 'maintainer') ON CONFLICT (team_id, user_id) DO NOTHING`,
			ids.Database(w.Seq), key(p.Org), key(m))
	}
	for _, r := range p.Repos {
		tx.ExecAll(`INSERT INTO team_repos (team_id, repo_id, permission)
			VALUES (?, (SELECT id FROM repos WHERE full_name_key = ?), ?)
			ON CONFLICT (team_id, repo_id) DO NOTHING`, ids.Database(w.Seq), key(r), string(p.DefaultPermission))
	}
}

func applyTeamChanged(tx statedb.Tx, _ write.Write, p orgdomain.TeamChanged) {
	id := findTeam(tx, p.Org, p.Team)
	if p.Name != nil {
		slug := orgdomain.TeamSlug(*p.Name)
		tx.Exec(`UPDATE teams SET name = ?, slug = ?, slug_key = ? WHERE id = ?`, *p.Name, slug, key(slug), id)
	}
	if set, v := optStr(p.Description); set {
		tx.Exec(`UPDATE teams SET description = ? WHERE id = ?`, v, id)
	}
	if p.Privacy != nil {
		tx.Exec(`UPDATE teams SET privacy = ? WHERE id = ?`, string(*p.Privacy), id)
	}
	if p.NotificationSetting != nil {
		tx.Exec(`UPDATE teams SET notification_setting = ? WHERE id = ?`, string(*p.NotificationSetting), id)
	}
	if p.DefaultPermission != nil {
		tx.Exec(`UPDATE teams SET default_permission = ? WHERE id = ?`, string(*p.DefaultPermission), id)
	}
	if p.Parent != nil {
		var parent any
		if *p.Parent != "" {
			parent = findTeam(tx, p.Org, *p.Parent)
		}
		tx.Exec(`UPDATE teams SET parent_id = ? WHERE id = ?`, parent, id)
	}
}

// Deleting the row deletes its child teams, and every team's members and
// repositories (the references cascade).
func applyTeamDeleted(tx statedb.Tx, _ write.Write, p orgdomain.TeamDeleted) {
	tx.Exec(`DELETE FROM teams WHERE id = `+teamID, key(p.Org), key(p.Team))
}

func applyTeamMemberAdded(tx statedb.Tx, _ write.Write, p orgdomain.TeamMemberAdded) {
	tx.Exec(`INSERT INTO team_members (team_id, org_id, user_id, role)
		VALUES (`+teamID+`, `+orgID+`, `+userID+`, ?)
		ON CONFLICT (team_id, user_id) DO UPDATE SET role = excluded.role`,
		key(p.Org), key(p.Team), key(p.Org), key(p.Member), string(p.Role))
}

func applyTeamMemberRemoved(tx statedb.Tx, _ write.Write, p orgdomain.TeamMemberRemoved) {
	tx.Exec(`DELETE FROM team_members WHERE team_id = `+teamID+` AND user_id = `+userID,
		key(p.Org), key(p.Team), key(p.Member))
}

func applyTeamRepoAdded(tx statedb.Tx, _ write.Write, p orgdomain.TeamRepoAdded) {
	tx.Exec(`INSERT INTO team_repos (team_id, repo_id, permission)
		VALUES (`+teamID+`, (SELECT id FROM repos WHERE full_name_key = ?), ?)
		ON CONFLICT (team_id, repo_id) DO UPDATE SET permission = excluded.permission`,
		key(p.Org), key(p.Team), key(p.Repo), string(p.Permission))
}

func applyTeamRepoRemoved(tx statedb.Tx, _ write.Write, p orgdomain.TeamRepoRemoved) {
	tx.Exec(`DELETE FROM team_repos WHERE team_id = `+teamID+` AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`,
		key(p.Org), key(p.Team), key(p.Repo))
}

func applyTeamReviewAssignmentChanged(tx statedb.Tx, _ write.Write, p orgdomain.TeamReviewAssignmentChanged) {
	id := findTeam(tx, p.Org, p.Team)
	s := p.Settings()
	tx.Exec(`UPDATE teams SET review_enabled = ?, review_algorithm = ?, review_member_count = ?,
		review_notify_team = ?, review_count_requested = ?, review_include_children = ?, review_remove_request = ?
		WHERE id = ?`, s.Enabled, string(s.Algorithm), s.MemberCount, s.NotifyTeam, s.CountMembersAlreadyRequested,
		s.IncludeChildTeamMembers, s.RemoveTeamRequest, id)
	tx.ExecAll(`DELETE FROM team_review_excluded WHERE team_id = ?`, id)
	for _, login := range p.Excluded {
		tx.Exec(`INSERT INTO team_review_excluded (team_id, user_id) VALUES (?, `+userID+`)`, id, key(login))
	}
}

func applyTeamsRepoGranted(tx statedb.Tx, w write.Write, p orgdomain.TeamsRepoGranted) {
	for _, slug := range p.Teams {
		applyTeamRepoAdded(tx, w, orgdomain.TeamRepoAdded{Org: p.Org, Team: slug, Repo: p.Repo, Permission: p.Permission})
	}
}
