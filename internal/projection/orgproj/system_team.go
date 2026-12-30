package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// TeamAncestry is a recursive table for a WITH clause: each team with itself and
// every team above it, whose grants its members have too.
const TeamAncestry = `ancestry (team_id, ancestor_id) AS (
		SELECT id, id FROM teams
		UNION ALL
		SELECT a.team_id, t.parent_id FROM ancestry a JOIN teams t ON t.id = a.ancestor_id WHERE t.parent_id IS NOT NULL
	)`

// teamGrants pairs each team member with every repository their teams grant,
// and the team whose grant it is, through each team and every ancestor of it:
// a child team inherits its parent's repositories (orgdomain.Access.Team,
// docs/domain.md "Teams"). Collaborators reads it too.
const teamGrants = `WITH RECURSIVE ` + TeamAncestry + `
	SELECT tr.repo_id, tm.user_id, tr.permission, tr.team_id
	FROM team_members tm
	JOIN ancestry a ON a.team_id = tm.team_id
	JOIN team_repos tr ON tr.team_id = a.ancestor_id`

// loadTeamGrants reads the best team grant of every (repository, user).
func loadTeamGrants(ctx context.Context, tx projection.Tx, g *grants) error {
	type row struct {
		repo, user int64
		perm       string
	}
	rows, err := queryAll(ctx, tx, func(r *sql.Rows) (row, error) {
		var x row
		var team int64
		return x, scanErr(r.Scan(&x.repo, &x.user, &x.perm, &team))
	}, teamGrants)
	if err != nil {
		return err
	}
	for _, r := range rows {
		k, p := pair{r.repo, r.user}, orgdomain.Permission(r.perm)
		if p.Rank() > g.team[k].Rank() {
			g.team[k] = p
		}
	}
	return nil
}

// teamGrant is the user's best team grant on the repository, or None.
func (g *grants) teamGrant(repo, user int64) orgdomain.Permission {
	if p, ok := g.team[pair{repo, user}]; ok {
		return p
	}
	return orgdomain.None
}

// teamAccess is a condition on repo_permissions rp and actors a: the user has
// access to the repository through a team (Collaborators' affiliation all).
const teamAccess = `EXISTS (SELECT 1 FROM (` + teamGrants + `) g WHERE g.repo_id = rp.repo_id AND g.user_id = a.id)`

// teamSources is a column on repo_permissions rp and actors a: the team grants
// behind the user's access, "team:permission" joined by commas in team order,
// or "".
const teamSources = `COALESCE((SELECT group_concat(s, ',') FROM (SELECT DISTINCT g.team_id || ':' || g.permission AS s
	FROM (` + teamGrants + `) g WHERE g.repo_id = rp.repo_id AND g.user_id = a.id ORDER BY g.team_id)), '')`

// withTeamSources adds a collaborator's team grants (teamSources) to their
// other sources, after them (believed: GraphQL's permissionSources was
// captured with no teams, an organisation's grant first and the repository's
// after).
func withTeamSources(sources []PermissionSource, teams string) ([]PermissionSource, error) {
	if teams == "" {
		return sources, nil
	}
	for item := range strings.SplitSeq(teams, ",") {
		id, perm, ok := strings.Cut(item, ":")
		n, err := strconv.ParseInt(id, 10, 64)
		if !ok || err != nil {
			return nil, fmt.Errorf("%w: team source %q", projection.ErrDatabase, item)
		}
		sources = append(sources, PermissionSource{Permission: orgdomain.Permission(perm), Team: n})
	}
	return sources, nil
}
