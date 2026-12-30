package orgproj

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What an organisation's teams are held to.

// team is a team as a write about it, or about one under it, finds it.
type team struct {
	id      int64
	slug    string
	privacy orgdomain.TeamPrivacy
	parent  sql.NullInt64
	// role is the writer's in it, "" for who isn't a member of the team itself.
	role orgdomain.TeamRole
}

// team is one of the organisation's by its slug, or a refusal that has both as the write spells
// them.
func (o OrgAccess) team(db projection.DB, org, slug string) (t team, err error) {
	if !db.Get(`SELECT id, slug, privacy, parent_id, COALESCE((SELECT role FROM team_members WHERE team_id = teams.id AND user_id = ?), '') FROM teams WHERE org_id = ? AND slug_key = ?`,
		[]any{o.By.ID, o.ID, key(slug)}, &t.id, &t.slug, &t.privacy, &t.parent, &t.role) {
		err = fmt.Errorf("%w: team %q of %s", eventlog.ErrReference, slug, org)
	}
	return t, err
}

// inTeam is a write's actor at a team.
func inTeam(db projection.DB, ev eventlog.Event, org, slug string) (o OrgAccess, t team, err error) {
	if o, err = InOrg(db, ev, org); err == nil {
		t, err = o.team(db, org, slug)
	}
	return o, t, err
}

// manages refuses who neither owns the organisation nor maintains the team (believed, from
// GitHub's docs on team maintainers: they manage the team's name, description, visibility,
// members and child teams).
func (o OrgAccess) manages(t team) error {
	if o.Role != orgdomain.RoleAdmin && t.role != orgdomain.TeamMaintainer {
		return fmt.Errorf("%w: %q is neither an owner of %s nor a maintainer of %s", eventlog.ErrNotAllowed, o.By.Login, o.Login, t.slug)
	}
	return nil
}

// managedTeam is inTeam for who manages it.
func managedTeam(db projection.DB, ev eventlog.Event, org, slug string) (OrgAccess, team, error) {
	o, t, err := inTeam(db, ev, org, slug)
	if err == nil {
		err = o.manages(t)
	}
	return o, t, err
}

// checkTeamName refuses a name with no slug, or whose slug another team of the organisation has
// (believed: GitHub's "Name must be unique for this org"). Names that differ in case alone have
// one slug. self is the team that is renamed, 0 for a new one.
func (o OrgAccess) checkTeamName(db projection.DB, org, name string, self int64) error {
	slug := orgdomain.TeamSlug(name)
	if strings.TrimSpace(name) == "" || slug == "" {
		return fmt.Errorf("%w: team name %q makes no slug", eventlog.ErrInvalid, name)
	}
	if db.Has(`SELECT 1 FROM teams WHERE org_id = ? AND slug_key = ? AND id <> ?`, o.ID, key(slug), self) {
		return fmt.Errorf("%w: team %q of %s (slug %s)", eventlog.ErrExists, name, org, slug)
	}
	return nil
}

// repo is a repository that a team of the organisation can be given, with the writer's role
// there: one that the organisation owns.
func (o OrgAccess) repo(db projection.DB, ev eventlog.Event, fullName string) (RepoAccess, error) {
	r, err := InRepo(db, ev, fullName)
	if err == nil && r.OwnerID != o.ID {
		err = fmt.Errorf("%w: %s isn't a repository of %s", eventlog.ErrInvalid, r.FullName, o.Login)
	}
	return r, err
}

// givenRepo is repo for who may give it to a team that they manage: an owner, or its admin.
func (o OrgAccess) givenRepo(db projection.DB, ev eventlog.Event, fullName string) (RepoAccess, error) {
	r, err := o.repo(db, ev, fullName)
	if err == nil && o.Role != orgdomain.RoleAdmin {
		err = r.RequireAdmin()
	}
	return r, err
}

func hasChildTeams(db projection.DB, team int64) bool {
	return db.Has(`SELECT 1 FROM teams WHERE parent_id = ?`, team)
}

var errSecretFamily = fmt.Errorf("%w: a secret team can't have a parent or children", eventlog.ErrInvalid)

func checkTeamCreated(db projection.DB, ev eventlog.Event, p orgdomain.TeamCreated) error {
	if _, err := UserOf(db, ev); err != nil {
		return err
	}
	o, err := InOrg(db, ev, p.Org)
	if err != nil {
		return err
	}
	if _, err := o.activeMember(db, ev.Actor); err != nil {
		return fmt.Errorf("%w: only a member of %s can create a team: %w", eventlog.ErrNotAllowed, o.Login, err)
	}
	if o.Role != orgdomain.RoleAdmin && !o.Settings.MembersCanCreateTeams {
		return fmt.Errorf("%w: %s doesn't let members create teams", eventlog.ErrNotAllowed, o.Login)
	}
	if err := o.checkTeamName(db, p.Org, p.Name, 0); err != nil {
		return err
	}
	p = p.Defaults()
	if err := p.Valid(); err != nil {
		return err
	}
	for _, m := range p.Maintainers {
		if _, err := o.activeMember(db, m); err != nil {
			return err
		}
	}
	for _, name := range p.Repos {
		if _, err := o.givenRepo(db, ev, name); err != nil {
			return err
		}
	}
	if p.Parent == "" {
		return nil
	}
	parent, err := o.team(db, p.Org, p.Parent)
	switch {
	case err != nil:
		return err
	case p.Privacy == orgdomain.TeamSecret || parent.privacy == orgdomain.TeamSecret:
		return errSecretFamily
	case o.manages(parent) != nil: // believed
		return fmt.Errorf("%w: %q can't nest a team under %s", eventlog.ErrNotAllowed, ev.Actor, parent.slug)
	}
	return nil
}

func checkTeamChanged(db projection.DB, ev eventlog.Event, p orgdomain.TeamChanged) error {
	o, t, err := managedTeam(db, ev, p.Org, p.Team)
	if err != nil {
		return err
	}
	if err := checkChanges(p); err != nil {
		return err
	}
	if p.Name != nil {
		if err := o.checkTeamName(db, p.Org, *p.Name, t.id); err != nil {
			return err
		}
	}
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Privacy != nil {
		t.privacy = *p.Privacy
	}
	if p.Parent != nil {
		if t.parent, err = o.newParent(db, p.Org, *p.Parent, t); err != nil {
			return err
		}
	}
	if t.privacy == orgdomain.TeamSecret && (t.parent.Valid || hasChildTeams(db, t.id)) ||
		db.Has(`SELECT 1 FROM teams WHERE id = ? AND privacy = 'secret'`, t.parent) {
		return errSecretFamily
	}
	return nil
}

// newParent is the team that a change would nest t under, none for "", or a refusal if that is t
// or under it.
func (o OrgAccess) newParent(db projection.DB, org, slug string, t team) (parent sql.NullInt64, err error) {
	if slug == "" {
		return parent, nil
	}
	p, err := o.team(db, org, slug)
	if err == nil && db.Has(`SELECT 1 FROM (`+teamsUnder+`) WHERE id = ?`, t.id, p.id) {
		err = fmt.Errorf("%w: %s can't be nested under itself or its own child team", eventlog.ErrInvalid, t.slug)
	}
	return sql.NullInt64{Int64: p.id, Valid: true}, err
}

// teamsUnder are the IDs of a team and of all under it.
const teamsUnder = `WITH RECURSIVE under (id) AS (SELECT ? UNION SELECT t.id FROM under JOIN teams t ON t.parent_id = under.id) SELECT id FROM under`

func checkTeamDeleted(db projection.DB, ev eventlog.Event, p orgdomain.TeamDeleted) error {
	o, t, err := managedTeam(db, ev, p.Org, p.Team)
	if err == nil && o.Role != orgdomain.RoleAdmin && hasChildTeams(db, t.id) {
		err = fmt.Errorf("%w: only an owner of %s can delete %s with its child teams", eventlog.ErrNotAllowed, o.Login, t.slug)
	}
	return err
}

func checkTeamMemberAdded(db projection.DB, ev eventlog.Event, p orgdomain.TeamMemberAdded) error {
	o, t, err := managedTeam(db, ev, p.Org, p.Team)
	if err != nil {
		return err
	}
	if err := p.Role.Valid(); err != nil {
		return err
	}
	m, err := o.activeMember(db, p.Member)
	if err == nil && db.Has(`SELECT 1 FROM team_members WHERE team_id = ? AND user_id = ? AND role = ?`, t.id, m.user, string(p.Role)) {
		err = fmt.Errorf("%w: %q is already a %s of %s", eventlog.ErrExists, p.Member, p.Role, t.slug)
	}
	return err
}

func checkTeamMemberRemoved(db projection.DB, ev eventlog.Event, p orgdomain.TeamMemberRemoved) error {
	o, t, err := inTeam(db, ev, p.Org, p.Team)
	if err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM team_members m JOIN actors u ON u.id = m.user_id WHERE m.team_id = ? AND u.login_key = ?`, t.id, key(p.Member)) {
		return fmt.Errorf("%w: %q is not a member of %s", eventlog.ErrReference, p.Member, t.slug)
	}
	if key(ev.Actor) == key(p.Member) {
		return nil
	}
	return o.manages(t)
}

func checkTeamRepoAdded(db projection.DB, ev eventlog.Event, p orgdomain.TeamRepoAdded) error {
	o, t, err := managedTeam(db, ev, p.Org, p.Team)
	if err != nil {
		return err
	}
	r, err := o.givenRepo(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := p.Permission.ValidCollaborator(); err != nil {
		return err
	}
	if db.Has(`SELECT 1 FROM team_repos WHERE team_id = ? AND repo_id = ? AND permission = ?`, t.id, r.ID, string(p.Permission)) {
		return fmt.Errorf("%w: %s already has %s on %s", eventlog.ErrExists, t.slug, p.Permission, r.FullName)
	}
	return nil
}

func checkTeamsRepoGranted(db projection.DB, ev eventlog.Event, p orgdomain.TeamsRepoGranted) error {
	if len(p.Teams) == 0 || len(p.Teams) > orgdomain.MaxTeamsPerGrant {
		return fmt.Errorf("%w: %d teams (want 1 to %d)", eventlog.ErrInvalid, len(p.Teams), orgdomain.MaxTeamsPerGrant)
	}
	for i, slug := range p.Teams {
		if slices.ContainsFunc(p.Teams[:i], func(before string) bool { return key(before) == key(slug) }) {
			return fmt.Errorf("%w: team %q named twice", eventlog.ErrInvalid, slug)
		}
		// One that has the permission already keeps it.
		one := orgdomain.TeamRepoAdded{Org: p.Org, Team: slug, Repo: p.Repo, Permission: p.Permission}
		if err := checkTeamRepoAdded(db, ev, one); err != nil && !errors.Is(err, eventlog.ErrExists) {
			return err
		}
	}
	return nil
}

func checkTeamRepoRemoved(db projection.DB, ev eventlog.Event, p orgdomain.TeamRepoRemoved) error {
	o, t, err := inTeam(db, ev, p.Org, p.Team)
	if err != nil {
		return err
	}
	r, noRepo := o.repo(db, ev, p.Repo)
	// A member who administers the repository may take it from a team they can see too
	// (captured: org-writes teams-1 and -2, alpha, a plain member of the team that gave her
	// admin, 204; GitHub's description of the operation says the same).
	sees := o.Role != "" && (t.privacy == orgdomain.TeamClosed || t.role != "")
	if err := o.manages(t); err != nil && (!sees || noRepo != nil || r.Role != orgdomain.Admin) {
		return err
	}
	if noRepo != nil {
		return noRepo
	}
	if !db.Has(`SELECT 1 FROM team_repos WHERE team_id = ? AND repo_id = ?`, t.id, r.ID) {
		return fmt.Errorf("%w: %s has no access to %s", eventlog.ErrReference, t.slug, r.FullName)
	}
	return nil
}

func checkTeamReviewAssignmentChanged(db projection.DB, ev eventlog.Event, p orgdomain.TeamReviewAssignmentChanged) error {
	_, t, err := managedTeam(db, ev, p.Org, p.Team)
	if err != nil {
		return err
	}
	if err := p.Settings().Valid(); err != nil {
		return err
	}
	for i, login := range p.Excluded {
		if slices.ContainsFunc(p.Excluded[:i], func(before string) bool { return key(before) == key(login) }) {
			return fmt.Errorf("%w: %q excluded twice", eventlog.ErrInvalid, login)
		}
		if !db.Has(`SELECT 1 FROM (`+teamsUnder+`) t JOIN team_members m ON m.team_id = t.id JOIN actors u ON u.id = m.user_id WHERE u.login_key = ?`, t.id, key(login)) {
			return fmt.Errorf("%w: %q is not a member of %s or its child teams", eventlog.ErrReference, login, t.slug)
		}
	}
	return nil
}
