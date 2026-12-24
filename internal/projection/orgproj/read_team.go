package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Teams' reads (card 070), for REST's /orgs/{org}/teams operations, a
// repository's and the viewer's teams, and GraphQL's Team. Who may see a team
// is decided here, by teamVisible (docs/domain.md "Teams").

// Team is a team as a viewer sees it.
type Team struct {
	ID          int64
	Org         Actor
	Name, Slug  string
	Description *string
	Privacy     orgdomain.TeamPrivacy
	// Notifications is the team's notification setting.
	Notifications orgdomain.TeamNotifications
	// DefaultPermission is what a repository is given to the team at when
	// none is said (REST's permission attribute; GraphQL has none).
	DefaultPermission orgdomain.Permission
	// ParentID is the parent team's, nil for a top-level team.
	ParentID             *int64
	CreatedAt, UpdatedAt time.Time
	// MembersCount counts the team's own members and ReposCount its own
	// repositories, not its child teams' (believed: GitHub's members_count
	// and repos_count; the one capture is a new team, 1 and 0). ReposCount
	// counts every one, private ones the viewer can't read included, as
	// docs/domain.md "Repositories" says (believed: GitHub's counts are the
	// team's, not the viewer's; only someone who sees the team sees it).
	MembersCount, ReposCount int
	// ViewerRole is the viewer's role in the team itself, "" if they aren't
	// in it. ViewerIsOwner is true for an owner of the organisation.
	ViewerRole    orgdomain.TeamRole
	ViewerIsOwner bool
	// Review is the part of the team's review assignment settings GraphQL's
	// Team shows (card 077): whether it is on, the algorithm, how many
	// members, and whether the team is notified.
	Review TeamReview
}

// TeamReview is a team's review assignment as GraphQL's Team shows it.
type TeamReview struct {
	Enabled     bool
	Algorithm   orgdomain.TeamReviewAlgorithm
	MemberCount int
	NotifyTeam  bool
}

// NodeID is the team's node ID: [0, organisation, team].
func (t Team) NodeID() string { return ids.TeamNode(t.Org.ID, t.ID) }

// CanAdminister is true for an owner of the organisation and a maintainer of
// the team (believed: who may edit a team, GitHub's docs on team
// maintainers).
func (t Team) CanAdminister() bool {
	return t.ViewerIsOwner || t.ViewerRole == orgdomain.TeamMaintainer
}

// SQL of the team reads. viewerUser is the viewer as a user, one bind.
const (
	teamIDColumn = "t.id" // the teams' keyset column
	viewerUser   = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	teamColumns  = `t.id, o.id, o.kind, o.login, ` + legacyOwner + `, t.name, t.slug, t.description, t.privacy, t.notification_setting, t.default_permission,
		t.parent_id, t.created_at, t.updated_at,
		t.review_enabled, t.review_algorithm, t.review_member_count, t.review_notify_team,
		(SELECT COUNT(*) FROM team_members c WHERE c.team_id = t.id),
		(SELECT COUNT(*) FROM team_repos c WHERE c.team_id = t.id),
		COALESCE((SELECT vt.role FROM team_members vt WHERE vt.team_id = t.id AND vt.user_id = ` + viewerUser + `), ''),
		EXISTS (SELECT 1 FROM memberships vo WHERE vo.org_id = t.org_id AND vo.state = 'active' AND vo.role = 'admin'
			AND vo.user_id = ` + viewerUser + `)`
	teamFrom = `FROM teams t JOIN actors o ON o.id = t.org_id`

	// teamVisible keeps the teams t the viewer may see, two binds: the
	// viewer's login, and its AccessKey. An owner sees every team of the
	// organisation, a member every closed team and the secret teams they are
	// in, and an App's installation token every team of its installation's
	// organisation if it has the members permission (believed, from GitHub's
	// docs on team visibility: "Visible teams can be viewed and @mentioned by
	// every organization member", secret ones "only by the people on the
	// team and people with owner permissions"; an App's from its members
	// permission, which covers teams; the token's permissions, not its
	// installation's: security review M2). Nobody else sees any.
	teamVisible = `(EXISTS (SELECT 1 FROM memberships vm WHERE vm.org_id = t.org_id AND vm.state = 'active'
			AND vm.user_id = ` + viewerUser + ` AND (vm.role = 'admin' OR t.privacy = 'closed'
				OR EXISTS (SELECT 1 FROM team_members tv WHERE tv.team_id = t.id AND tv.user_id = vm.user_id)))
		OR EXISTS (SELECT 1 FROM viewer_installations vi
			WHERE vi.viewer_key = ? AND vi.org_id = t.org_id AND vi.name = 'members'))`
)

// descendants is a team and every team under it, one bind: the team's ID.
const descendants = `(WITH RECURSIVE sub (id) AS (SELECT ? UNION ALL SELECT c.id FROM teams c JOIN sub ON c.parent_id = sub.id)
	SELECT id FROM sub)`

// ancestors is a team and every team above it, one bind: the team's ID.
const ancestors = `(WITH RECURSIVE up (id) AS (SELECT ? UNION ALL SELECT p.parent_id FROM teams p JOIN up ON p.id = up.id
	WHERE p.parent_id IS NOT NULL) SELECT id FROM up)`

// TeamVisible is teamVisible for another package's query that joins teams
// as t (a pull request's teams asked to review), with TeamVisibleArgs' two
// binds.
const TeamVisible = teamVisible

// TeamVisibleArgs are TeamVisible's binds.
func TeamVisibleArgs(ctx context.Context, v Viewer) []any { return teamArgs(ctx, v) }

// teamColumnArgs are teamColumns' two binds, and teamArgs teamVisible's.
func teamColumnArgs(v Viewer) []any { return []any{key(string(v)), key(string(v))} }

func teamArgs(ctx context.Context, v Viewer) []any { return []any{key(string(v)), AccessKey(ctx, v)} }

func scanTeam(scan func(dest ...any) error, extra ...any) (Team, error) {
	var (
		t                     Team
		desc                  sql.NullString
		privacy, notify, role string
		parent                sql.NullInt64
		created, updated      string
		owner                 int
		algorithm             string
	)
	dest := append([]any{&t.ID, &t.Org.ID, &t.Org.Kind, &t.Org.Login, &t.Org.Legacy, &t.Name, &t.Slug, &desc, &privacy, &notify, &t.DefaultPermission,
		&parent, &created, &updated, &t.Review.Enabled, &algorithm, &t.Review.MemberCount, &t.Review.NotifyTeam,
		&t.MembersCount, &t.ReposCount, &role, &owner}, extra...)
	if err := scan(dest...); err != nil {
		return Team{}, scanErr(err)
	}
	t.Description = nullable(desc)
	t.Privacy, t.Notifications = orgdomain.TeamPrivacy(privacy), orgdomain.TeamNotifications(notify)
	t.ViewerRole, t.ViewerIsOwner = orgdomain.TeamRole(role), owner != 0
	t.Review.Algorithm = orgdomain.TeamReviewAlgorithm(algorithm)
	if parent.Valid {
		t.ParentID = &parent.Int64
	}
	var err error
	if t.CreatedAt, err = projection.ParseTime(created); err != nil {
		return Team{}, fmt.Errorf("%w: team %d created_at: %w", projection.ErrDatabase, t.ID, err)
	}
	if t.UpdatedAt, err = projection.ParseTime(updated); err != nil {
		return Team{}, fmt.Errorf("%w: team %d updated_at: %w", projection.ErrDatabase, t.ID, err)
	}
	return t, nil
}

// teamList runs a paginated listing of teams t.
func (r *Reader) teamList(ctx context.Context, v Viewer, what string, conds []string, args []any, page projection.PageArgs) (projection.Paged[Team], error) {
	spec := projection.Spec[Team]{
		Select: teamColumns, SelectArgs: teamColumnArgs(v), From: teamFrom,
		Where: append(conds, teamVisible), Args: append(args, teamArgs(ctx, v)...),
		ID: teamIDColumn, Page: page,
		Scan: func(scan func(dest ...any) error) (Team, error) { return scanTeam(scan) },
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Team]{}, fmt.Errorf("read %s: %w", what, err)
	}
	out, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[Team]{}, fmt.Errorf("list %s: %w", what, err)
	}
	return out, nil
}

// team looks one team up by a condition on teams t, as the viewer sees it.
func (r *Reader) team(ctx context.Context, v Viewer, what, cond string, args ...any) (Team, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Team{}, fmt.Errorf("read team: %w", err)
	}
	all := append(append(teamColumnArgs(v), args...), teamArgs(ctx, v)...)
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (Team, error) { return scanTeam(rows.Scan) },
		`SELECT `+teamColumns+` `+teamFrom+` WHERE `+cond+` AND `+teamVisible, all...)
	if err != nil {
		return Team{}, err
	}
	if len(rows) == 0 {
		return Team{}, fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return rows[0], nil
}

// TeamExists says whether the organisation has a team with the slug,
// whoever asks: GitHub's 404 for a team says it, in the scopes it accepts
// (captured: org-users' missing team's "repo", org-writes teams-1 011's
// hidden one's five), so the REST layer needs it past the viewer's sight.
func (r *Reader) TeamExists(ctx context.Context, org, slug string) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read team: %w", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM teams t WHERE t.org_id = `+orgByLogin+` AND t.slug_key = ?`,
		key(org), key(slug)).Scan(&n); err != nil {
		return false, fmt.Errorf("team exists: %w", err)
	}
	return n > 0, nil
}

// TeamIDExists says whether there is a team with the ID, whoever asks: what tells
// a team hidden from the viewer from one deleted since.
func (r *Reader) TeamIDExists(ctx context.Context, id int64) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read team: %w", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM teams WHERE id = ?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("team exists: %w", err)
	}
	return n > 0, nil
}

// TeamQuery is one page of an organisation's teams, and its filters
// (GraphQL's Organization.teams arguments).
type TeamQuery struct {
	// RootOnly keeps the teams with no parent.
	RootOnly bool
	// Privacy and Notifications keep only teams with that setting; empty
	// keeps all.
	Privacy       orgdomain.TeamPrivacy
	Notifications orgdomain.TeamNotifications
	// Query keeps the teams whose name or slug contains it, ignoring case
	// (believed: GitHub's "If non-null, filters teams with query on team name
	// and team slug").
	Query string
	// Members keeps the teams any of these users is in, themselves (not
	// through a child team; believed).
	Members []string
	// ByName orders by name, then ID; otherwise by ID alone.
	ByName, Descending bool
	Page               projection.PageArgs
}

// Teams lists an organisation's teams the viewer may see, ordered by ID or
// by name (REST's order: see rest's OrgsListTeams). An
// unknown organisation is ErrNotFound; a viewer who sees none of its teams,
// not being a member, is ErrForbidden (captured: org-users 124, a pending
// invitee's 403 "Must have admin rights to Repository.").
func (r *Reader) Teams(ctx context.Context, v Viewer, org string, q TeamQuery) (projection.Paged[Team], error) {
	if err := r.requireOrg(ctx, org); err != nil {
		return projection.Paged[Team]{}, err
	}
	sees, err := r.seesConcealedMembers(ctx, v, org)
	if err != nil {
		return projection.Paged[Team]{}, err
	}
	if !sees {
		return projection.Paged[Team]{}, fmt.Errorf("%w: teams of %q", ErrForbidden, org)
	}
	conds, args := []string{`t.org_id = ` + orgByLogin}, []any{key(org)}
	if q.RootOnly {
		conds = append(conds, `t.parent_id IS NULL`)
	}
	if q.Privacy != "" {
		conds, args = append(conds, `t.privacy = ?`), append(args, string(q.Privacy))
	}
	if q.Notifications != "" {
		conds, args = append(conds, `t.notification_setting = ?`), append(args, string(q.Notifications))
	}
	if q.Query != "" {
		conds = append(conds, `instr(lower(t.name), ?) > 0 OR instr(t.slug_key, ?) > 0`)
		args = append(args, key(q.Query), key(q.Query))
	}
	if len(q.Members) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(q.Members)), ", ")
		conds = append(conds, `EXISTS (SELECT 1 FROM team_members tm JOIN actors u ON u.id = tm.user_id
			WHERE tm.team_id = t.id AND u.login_key IN (`+marks+`))`)
		for _, m := range q.Members {
			args = append(args, key(m))
		}
	}
	spec := projection.Spec[Team]{
		Select: teamColumns, SelectArgs: teamColumnArgs(v), From: teamFrom,
		Where: append(conds, teamVisible), Args: append(args, teamArgs(ctx, v)...),
		ID: teamIDColumn, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (Team, error) { return scanTeam(scan) },
	}
	if q.ByName {
		spec.Key = "t.name"
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Team]{}, fmt.Errorf("read teams: %w", err)
	}
	out, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[Team]{}, fmt.Errorf("list teams: %w", err)
	}
	return out, nil
}

// Team is an organisation's team by slug, or ErrNotFound if there is none or
// the viewer can't see it (believed for an existing team: captured only for a
// missing one, a 404 to every persona).
func (r *Reader) Team(ctx context.Context, v Viewer, org, slug string) (Team, error) {
	return r.team(ctx, v, fmt.Sprintf("team %q of %q", slug, org),
		`t.org_id = `+orgByLogin+` AND t.slug_key = ?`, key(org), key(slug))
}

// TeamByID is the team with the database ID, as Team.
func (r *Reader) TeamByID(ctx context.Context, v Viewer, id int64) (Team, error) {
	return r.team(ctx, v, fmt.Sprintf("team %d", id), `t.id = ?`, id)
}

// ChildTeams lists a team's child teams the viewer may see, ordered by ID:
// its own children, or with all every team under it.
func (r *Reader) ChildTeams(ctx context.Context, v Viewer, parent Team, all bool, page projection.PageArgs) (projection.Paged[Team], error) {
	if all {
		return r.teamList(ctx, v, "child teams", []string{`t.id IN ` + descendants, `t.id <> ?`}, []any{parent.ID, parent.ID}, page)
	}
	return r.teamList(ctx, v, "child teams", []string{`t.parent_id = ?`}, []any{parent.ID}, page)
}

// Ancestors lists the teams above a team that the viewer may see, ordered by
// ID (believed).
func (r *Reader) Ancestors(ctx context.Context, v Viewer, t Team, page projection.PageArgs) (projection.Paged[Team], error) {
	return r.teamList(ctx, v, "ancestor teams", []string{`t.id IN ` + ancestors, `t.id <> ?`}, []any{t.ID, t.ID}, page)
}

// ViewerTeams lists the teams the viewer is in, themselves, across every
// organisation, ordered by ID (GET /user/teams).
func (r *Reader) ViewerTeams(ctx context.Context, v Viewer, page projection.PageArgs) (projection.Paged[Team], error) {
	return r.teamList(ctx, v, "the viewer's teams", []string{
		`EXISTS (SELECT 1 FROM team_members tm WHERE tm.team_id = t.id AND tm.user_id = ` + viewerUser + `)`,
	}, []any{key(string(v))}, page)
}

// TeamMember is a user in a team, or in one of its child teams.
type TeamMember struct {
	Account
	// Role is their role in the team if they are in it, otherwise their
	// highest role in the child teams they are in (believed).
	Role orgdomain.TeamRole
	// Inherited is true for someone only in a child team.
	Inherited bool
}

// TeamMembership says whose membership a team member list holds.
type TeamMembership string

// Memberships, as GraphQL's TeamMembershipType.
const (
	MembersAll       TeamMembership = "all"
	MembersImmediate TeamMembership = "immediate"
	MembersChildTeam TeamMembership = "child_team"
)

// TeamMemberQuery is one page of a team's members.
type TeamMemberQuery struct {
	// Membership defaults to MembersAll: the team's own members and its child
	// teams' (REST's "Team members will include the members of child
	// teams", teams/list-members-in-org; believed for every level below).
	Membership TeamMembership
	// Role keeps those with the role; empty keeps all.
	Role orgdomain.TeamRole
	// Query keeps those whose login or name contains it, ignoring case, and
	// Login only the user with that login.
	Query, Login string
	// ByLogin orders by login, then ID; otherwise by user ID.
	ByLogin, Descending bool
	Page                projection.PageArgs
}

// teamRole is a user a's role in team ? (immediate) or the highest in its
// descendants: two binds, the team's ID twice.
const teamRole = `COALESCE((SELECT im.role FROM team_members im WHERE im.team_id = ? AND im.user_id = a.id),
	(SELECT CASE MAX(CASE dm.role WHEN 'maintainer' THEN 2 ELSE 1 END) WHEN 2 THEN 'maintainer' ELSE 'member' END
		FROM team_members dm WHERE dm.user_id = a.id AND dm.team_id IN ` + descendants + `))`

// TeamMembers lists a team's members, ordered by user ID (believed, as
// organisation members are) or login.
func (r *Reader) TeamMembers(ctx context.Context, t Team, q TeamMemberQuery) (projection.Paged[TeamMember], error) {
	inTeam := `a.id IN (SELECT tm.user_id FROM team_members tm WHERE tm.team_id IN ` + descendants + `)`
	immediate := `EXISTS (SELECT 1 FROM team_members im WHERE im.team_id = ? AND im.user_id = a.id)`
	conds, args := []string{inTeam}, []any{t.ID}
	switch q.Membership {
	case MembersImmediate:
		conds, args = append(conds, immediate), append(args, t.ID)
	case MembersChildTeam:
		conds, args = append(conds, `NOT `+immediate), append(args, t.ID)
	case MembersAll, "":
	default:
		return projection.Paged[TeamMember]{}, fmt.Errorf("%w: team membership %q", ErrFilter, q.Membership)
	}
	if q.Role != "" {
		conds, args = append(conds, teamRole+` = ?`), append(args, t.ID, t.ID, string(q.Role))
	}
	if q.Query != "" {
		conds = append(conds, `instr(a.login_key, ?) > 0 OR instr(lower(COALESCE(a.name, '')), ?) > 0`)
		args = append(args, key(q.Query), key(q.Query))
	}
	if q.Login != "" {
		conds, args = append(conds, `a.login_key = ?`), append(args, key(q.Login))
	}
	spec := projection.Spec[TeamMember]{
		Select: accountColumns + `, ` + teamRole + `, NOT ` + immediate, SelectArgs: []any{t.ID, t.ID, t.ID},
		From: fromActors, Where: conds, Args: args, ID: accountID, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (TeamMember, error) {
			var role string
			var inherited int
			a, err := scanAccount(scan, &role, &inherited)
			return TeamMember{Account: a, Role: orgdomain.TeamRole(role), Inherited: inherited != 0}, err
		},
	}
	if q.ByLogin {
		spec.Key = "a.login_key"
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[TeamMember]{}, fmt.Errorf("read team members: %w", err)
	}
	out, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[TeamMember]{}, fmt.Errorf("list team members: %w", err)
	}
	return out, nil
}

// TeamMembershipOf is a user's role in a team, through a child team too:
// maintainer for an owner of the organisation ("The role for organization
// owners is set to maintainer", teams/get-membership-for-user-in-org). A
// user in neither the team nor its child teams is ErrNotFound. Every
// membership here is active: a pending one is an invitation to the
// organisation with the team (TeamInvitationTo).
func (r *Reader) TeamMembershipOf(ctx context.Context, t Team, user string) (Account, orgdomain.TeamRole, error) {
	page, err := r.TeamMembers(ctx, t, TeamMemberQuery{Login: user, Page: projection.PageArgs{Size: 1}})
	if err != nil {
		return Account{}, "", err
	}
	if len(page.Items) == 0 {
		return Account{}, "", fmt.Errorf("%w: %q in team %q", ErrNotFound, user, t.Slug)
	}
	m := page.Items[0]
	owner, err := r.isOwner(ctx, t.Org.ID, m.ID)
	if err != nil {
		return Account{}, "", err
	}
	if owner {
		return m.Account, orgdomain.TeamMaintainer, nil
	}
	return m.Account, m.Role, nil
}

func (r *Reader) isOwner(ctx context.Context, orgID, userID int64) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read membership: %w", err)
	}
	n, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM memberships WHERE org_id = ? AND user_id = ? AND state = 'active' AND role = 'admin'`, orgID, userID)
	if err != nil {
		return false, err
	}
	return n[0] != 0, nil
}

// TeamRepo is a repository a team has, as the viewer sees it, and the team's
// permission on it.
type TeamRepo struct {
	Repo
	TeamPermission orgdomain.Permission
}

// TeamRepos lists the repositories given to the team itself that the viewer
// can see, ordered by ID (believed: a child team's list doesn't show its
// parent's repositories, though it has their access; teams/list-repos-in-org
// says only "a team's repositories visible to the authenticated user").
func (r *Reader) TeamRepos(ctx context.Context, v Viewer, t Team, page projection.PageArgs) (projection.Paged[TeamRepo], error) {
	spec := projection.Spec[TeamRepo]{
		Select: repoColumns + `, tr.permission`,
		From:   `FROM team_repos tr JOIN repos r ON r.id = tr.repo_id JOIN actors o ON o.id = r.owner_id` + ViewerJoin,
		Where:  []string{`tr.team_id = ?`, repoVisible}, Args: []any{AccessKey(ctx, v), t.ID},
		ID: "r.id", Page: page,
		Scan: func(scan func(dest ...any) error) (TeamRepo, error) {
			var perm string
			repo, err := scanRepo(func(dest ...any) error { return scan(append(dest, &perm)...) })
			return TeamRepo{Repo: repo, TeamPermission: orgdomain.Permission(perm)}, err
		},
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[TeamRepo]{}, fmt.Errorf("read team repositories: %w", err)
	}
	out, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[TeamRepo]{}, fmt.Errorf("list team repositories: %w", err)
	}
	return out, nil
}

// TeamRepoPermission is a team's permission on a repository the viewer can
// see: the highest of its own grant and its ancestors' ("Repositories
// inherited through a parent team will also be checked",
// teams/check-permissions-for-repo-in-org). ErrNotFound if it has none, or
// the viewer can't read the repository.
func (r *Reader) TeamRepoPermission(ctx context.Context, v Viewer, t Team, fullName string) (orgdomain.Permission, error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return orgdomain.None, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return orgdomain.None, fmt.Errorf("read team permission: %w", err)
	}
	perms, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var p string
		return p, scanErr(rows.Scan(&p))
	}, `SELECT permission FROM team_repos WHERE repo_id = ? AND team_id IN `+ancestors, repo.ID, t.ID)
	if err != nil {
		return orgdomain.None, err
	}
	best := orgdomain.None
	for _, p := range perms {
		if q := orgdomain.Permission(p); q.Rank() > best.Rank() {
			best = q
		}
	}
	if best == orgdomain.None {
		return orgdomain.None, fmt.Errorf("%w: %s has no access to %s", ErrNotFound, t.Slug, fullName)
	}
	return best, nil
}

// RepoTeam is a team with a grant on a repository, and the grant.
type RepoTeam struct {
	Team
	Permission orgdomain.Permission
}

// RepoTeams lists the teams given the repository that the viewer may see,
// ordered by ID: only their own grants ("For a public repository, a team is
// listed only if that team added the public repository explicitly",
// repos/list-teams; believed for a private one). A viewer without admin on
// the repository gets ErrNotFound, as for a repository they can't see
// (captured: org-users 486 and 501, members with read; believed for triage
// to maintain).
func (r *Reader) RepoTeams(ctx context.Context, v Viewer, fullName string, page projection.PageArgs) (projection.Paged[RepoTeam], error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return projection.Paged[RepoTeam]{}, err
	}
	if !repo.CanAdminister() {
		return projection.Paged[RepoTeam]{}, fmt.Errorf("%w: teams of %q", ErrNotFound, fullName)
	}
	spec := projection.Spec[RepoTeam]{
		Select: teamColumns + `, tr.permission`, SelectArgs: teamColumnArgs(v),
		From:  `FROM team_repos tr JOIN teams t ON t.id = tr.team_id JOIN actors o ON o.id = t.org_id`,
		Where: []string{`tr.repo_id = ?`, teamVisible}, Args: append([]any{repo.ID}, teamArgs(ctx, v)...),
		ID: teamIDColumn, Page: page,
		Scan: func(scan func(dest ...any) error) (RepoTeam, error) {
			var perm string
			t, err := scanTeam(scan, &perm)
			return RepoTeam{Team: t, Permission: orgdomain.Permission(perm)}, err
		},
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[RepoTeam]{}, fmt.Errorf("read repository teams: %w", err)
	}
	out, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[RepoTeam]{}, fmt.Errorf("list repository teams: %w", err)
	}
	return out, nil
}

// TeamGrant is the team's own grant on the repository, not its ancestors',
// None for none, for a write that has found both as the viewer (card 077).
func (r *Reader) TeamGrant(ctx context.Context, t Team, repoID int64) (orgdomain.Permission, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return orgdomain.None, fmt.Errorf("read team grant: %w", err)
	}
	perms, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var p string
		return p, scanErr(rows.Scan(&p))
	}, `SELECT permission FROM team_repos WHERE team_id = ? AND repo_id = ?`, t.ID, repoID)
	if err != nil || len(perms) == 0 {
		return orgdomain.None, err
	}
	return orgdomain.Permission(perms[0]), nil
}

// TeamReviewAssignment is the team's whole review assignment as last set:
// every setting, and the excluded members' logins in lower case, sorted,
// for a write that has found the team as the viewer and changes nothing if
// it sets them again.
func (r *Reader) TeamReviewAssignment(ctx context.Context, t Team) (orgdomain.TeamReviewSettings, []string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return orgdomain.TeamReviewSettings{}, nil, fmt.Errorf("read team review assignment: %w", err)
	}
	all, err := queryAll(ctx, db, func(rows *sql.Rows) (orgdomain.TeamReviewSettings, error) {
		var s orgdomain.TeamReviewSettings
		var algorithm string
		err := rows.Scan(&s.Enabled, &algorithm, &s.MemberCount, &s.NotifyTeam, &s.CountMembersAlreadyRequested,
			&s.IncludeChildTeamMembers, &s.RemoveTeamRequest)
		s.Algorithm = orgdomain.TeamReviewAlgorithm(algorithm)
		return s, scanErr(err)
	}, `SELECT review_enabled, review_algorithm, review_member_count, review_notify_team, review_count_requested,
		review_include_children, review_remove_request FROM teams WHERE id = ?`, t.ID)
	if err != nil {
		return orgdomain.TeamReviewSettings{}, nil, err
	}
	if len(all) == 0 {
		return orgdomain.TeamReviewSettings{}, nil, fmt.Errorf("%w: team %d", ErrNotFound, t.ID)
	}
	excluded, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var login string
		return login, scanErr(rows.Scan(&login))
	}, `SELECT a.login_key FROM team_review_excluded x JOIN actors a ON a.id = x.user_id WHERE x.team_id = ? ORDER BY a.login_key`, t.ID)
	if err != nil {
		return orgdomain.TeamReviewSettings{}, nil, err
	}
	return all[0], excluded, nil
}

// RepoExists says whether a repository by this full name exists, whoever
// asks: a git object write's 404 names the repo scope for a repository
// that doesn't exist and none for one hidden from the caller (captured:
// git-rest 075 and 044), so the REST layer needs it past the viewer's sight.
func (r *Reader) RepoExists(ctx context.Context, fullName string) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read repository: %w", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM repos WHERE full_name_key = ?`, key(fullName)).Scan(&n); err != nil {
		return false, fmt.Errorf("repository exists: %w", err)
	}
	return n > 0, nil
}
