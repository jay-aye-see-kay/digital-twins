package orgproj

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// teamFeature is an organisation's teams (cards 070 and 077).
func teamFeature() feature {
	return feature{
		Name:   "teams",
		Tables: teamTables(),
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeTeamCreated:                 projection.Checked(checkTeamCreated, applyTeamCreated),
			orgdomain.TypeTeamChanged:                 projection.Checked(checkTeamChanged, applyTeamChanged),
			orgdomain.TypeTeamDeleted:                 projection.Checked(checkTeamDeleted, applyTeamDeleted),
			orgdomain.TypeTeamMemberAdded:             projection.Checked(checkTeamMemberAdded, applyTeamMemberAdded),
			orgdomain.TypeTeamMemberRemoved:           projection.Checked(checkTeamMemberRemoved, applyTeamMemberRemoved),
			orgdomain.TypeTeamRepoAdded:               projection.Checked(checkTeamRepoAdded, applyTeamRepoAdded),
			orgdomain.TypeTeamRepoRemoved:             projection.Checked(checkTeamRepoRemoved, applyTeamRepoRemoved),
			orgdomain.TypeTeamsRepoGranted:            projection.Checked(checkTeamsRepoGranted, applyTeamsRepoGranted),
			orgdomain.TypeTeamReviewAssignmentChanged: projection.Checked(checkTeamReviewAssignmentChanged, applyTeamReviewAssignmentChanged),
		},
		Bumps: teamBumpRules(),
	}
}

// teamID is a team's ID by its organisation's login and its slug.
const teamID = `(SELECT t.id FROM teams t WHERE t.org_id = ` + orgID + ` AND t.slug_key = ?)`

// findTeam is a team's ID, which the log's validation guarantees exists.
func findTeam(ctx context.Context, tx projection.Tx, org, slug string) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT `+teamID, key(org), key(slug)).Scan(&id); err != nil {
		return 0, notFoundErr(err)
	}
	return id, nil
}

func applyTeamCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.TeamCreated) error {
	p = p.Defaults()
	slug := orgdomain.TeamSlug(p.Name)
	var parent any
	if p.Parent != "" {
		id, err := findTeam(ctx, tx, p.Org, p.Parent)
		if err != nil {
			return err
		}
		parent = id
	}
	if err := execOne(ctx, tx, `INSERT INTO teams (id, org_id, name, slug, slug_key, description, privacy, notification_setting, default_permission, parent_id, created_at, updated_at)
		VALUES (?, `+orgID+`, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.Database(ev.Seq), key(p.Org), p.Name, slug, key(slug), null(p.Description),
		string(p.Privacy), string(p.NotificationSetting), string(p.DefaultPermission), parent, ts(ev), ts(ev)); err != nil {
		return err
	}
	// The creator is the team's maintainer, and so is each of Maintainers;
	// Repos are given at its default permission (orgdomain.TeamCreated).
	for _, m := range append([]string{ev.Actor}, p.Maintainers...) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO team_members (team_id, org_id, user_id, role)
			VALUES (?, `+orgID+`, `+userID+`, 'maintainer') ON CONFLICT (team_id, user_id) DO NOTHING`,
			ids.Database(ev.Seq), key(p.Org), key(m)); err != nil {
			return fmt.Errorf("%w: team maintainer %s: %w", projection.ErrDatabase, m, err)
		}
	}
	for _, r := range p.Repos {
		if _, err := tx.ExecContext(ctx, `INSERT INTO team_repos (team_id, repo_id, permission)
			VALUES (?, (SELECT id FROM repos WHERE full_name_key = ?), ?)
			ON CONFLICT (team_id, repo_id) DO NOTHING`, ids.Database(ev.Seq), key(r), string(p.DefaultPermission)); err != nil {
			return fmt.Errorf("%w: team repository %s: %w", projection.ErrDatabase, r, err)
		}
	}
	return nil
}

func applyTeamChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.TeamChanged) error {
	id, err := findTeam(ctx, tx, p.Org, p.Team)
	if err != nil {
		return err
	}
	if p.Name != nil {
		slug := orgdomain.TeamSlug(*p.Name)
		if err := execOne(ctx, tx, `UPDATE teams SET name = ?, slug = ?, slug_key = ? WHERE id = ?`, *p.Name, slug, key(slug), id); err != nil {
			return err
		}
	}
	if set, v := optStr(p.Description); set {
		if err := execOne(ctx, tx, `UPDATE teams SET description = ? WHERE id = ?`, v, id); err != nil {
			return err
		}
	}
	if p.Privacy != nil {
		if err := execOne(ctx, tx, `UPDATE teams SET privacy = ? WHERE id = ?`, string(*p.Privacy), id); err != nil {
			return err
		}
	}
	if p.NotificationSetting != nil {
		if err := execOne(ctx, tx, `UPDATE teams SET notification_setting = ? WHERE id = ?`, string(*p.NotificationSetting), id); err != nil {
			return err
		}
	}
	if p.DefaultPermission != nil {
		if err := execOne(ctx, tx, `UPDATE teams SET default_permission = ? WHERE id = ?`, string(*p.DefaultPermission), id); err != nil {
			return err
		}
	}
	if p.Parent != nil {
		var parent any
		if *p.Parent != "" {
			pid, err := findTeam(ctx, tx, p.Org, *p.Parent)
			if err != nil {
				return err
			}
			parent = pid
		}
		if err := execOne(ctx, tx, `UPDATE teams SET parent_id = ? WHERE id = ?`, parent, id); err != nil {
			return err
		}
	}
	return nil
}

// Deleting the row deletes its child teams, and every team's members and
// repositories (the references cascade).
func applyTeamDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.TeamDeleted) error {
	return execOne(ctx, tx, `DELETE FROM teams WHERE id = `+teamID, key(p.Org), key(p.Team))
}

func applyTeamMemberAdded(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.TeamMemberAdded) error {
	return execOne(ctx, tx, `INSERT INTO team_members (team_id, org_id, user_id, role)
		VALUES (`+teamID+`, `+orgID+`, `+userID+`, ?)
		ON CONFLICT (team_id, user_id) DO UPDATE SET role = excluded.role`,
		key(p.Org), key(p.Team), key(p.Org), key(p.Member), string(p.Role))
}

func applyTeamMemberRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.TeamMemberRemoved) error {
	return execOne(ctx, tx, `DELETE FROM team_members WHERE team_id = `+teamID+` AND user_id = `+userID,
		key(p.Org), key(p.Team), key(p.Member))
}

func applyTeamRepoAdded(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.TeamRepoAdded) error {
	return execOne(ctx, tx, `INSERT INTO team_repos (team_id, repo_id, permission)
		VALUES (`+teamID+`, (SELECT id FROM repos WHERE full_name_key = ?), ?)
		ON CONFLICT (team_id, repo_id) DO UPDATE SET permission = excluded.permission`,
		key(p.Org), key(p.Team), key(p.Repo), string(p.Permission))
}

func applyTeamRepoRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.TeamRepoRemoved) error {
	return execOne(ctx, tx, `DELETE FROM team_repos WHERE team_id = `+teamID+` AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`,
		key(p.Org), key(p.Team), key(p.Repo))
}

func applyTeamReviewAssignmentChanged(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.TeamReviewAssignmentChanged) error {
	id, err := findTeam(ctx, tx, p.Org, p.Team)
	if err != nil {
		return err
	}
	s := p.Settings()
	if err := execOne(ctx, tx, `UPDATE teams SET review_enabled = ?, review_algorithm = ?, review_member_count = ?,
		review_notify_team = ?, review_count_requested = ?, review_include_children = ?, review_remove_request = ?
		WHERE id = ?`, s.Enabled, string(s.Algorithm), s.MemberCount, s.NotifyTeam, s.CountMembersAlreadyRequested,
		s.IncludeChildTeamMembers, s.RemoveTeamRequest, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM team_review_excluded WHERE team_id = ?`, id); err != nil {
		return fmt.Errorf("%w: team review exclusions: %w", projection.ErrDatabase, err)
	}
	for _, login := range p.Excluded {
		if err := execOne(ctx, tx, `INSERT INTO team_review_excluded (team_id, user_id) VALUES (?, `+userID+`)`, id, key(login)); err != nil {
			return err
		}
	}
	return nil
}

func applyTeamsRepoGranted(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.TeamsRepoGranted) error {
	for _, slug := range p.Teams {
		if err := applyTeamRepoAdded(ctx, tx, ev, orgdomain.TeamRepoAdded{Org: p.Org, Team: slug, Repo: p.Repo, Permission: p.Permission}); err != nil {
			return err
		}
	}
	return nil
}
