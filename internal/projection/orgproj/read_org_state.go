package orgproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// What the webhooks about an organisation's people compare before an event and
// after (internal/webhook, docs/webhooks.md), for no viewer: never to answer
// one.

// TeamState is a team, whoever can see it.
type TeamState struct {
	ID            int64
	Slug, Name    string
	Description   *string
	Privacy       orgdomain.TeamPrivacy
	Notifications orgdomain.TeamNotifications
	Default       orgdomain.Permission // its default permission
	// Parent is the parent team's ID, 0 for none.
	Parent int64
}

// TeamStates are an organisation's teams, by ID.
func (r *Reader) TeamStates(ctx context.Context, org string) ([]TeamState, error) {
	return stateRows(ctx, r, "teams", func(rows *sql.Rows) (TeamState, error) {
		var t TeamState
		return t, scanErr(rows.Scan(&t.ID, &t.Slug, &t.Name, &t.Description, &t.Privacy, &t.Notifications, &t.Default, &t.Parent))
	}, `SELECT t.id, t.slug, t.name, t.description, t.privacy, t.notification_setting, t.default_permission, COALESCE(t.parent_id, 0)
		FROM teams t WHERE t.org_id = `+orgByLogin+` ORDER BY t.id`, key(org))
}

// TeamSeat is a user's place in a team itself, by their IDs.
type TeamSeat struct{ Team, User int64 }

// TeamSeats are who is in each of an organisation's teams, by team and then
// user.
func (r *Reader) TeamSeats(ctx context.Context, org string) ([]TeamSeat, error) {
	return stateRows(ctx, r, "team members", func(rows *sql.Rows) (TeamSeat, error) {
		var s TeamSeat
		return s, scanErr(rows.Scan(&s.Team, &s.User))
	}, `SELECT m.team_id, m.user_id FROM team_members m JOIN teams t ON t.id = m.team_id
		WHERE t.org_id = `+orgByLogin+` ORDER BY m.team_id, m.user_id`, key(org))
}

// GrantState is a permission given directly on a repository, by its ID.
type GrantState struct {
	Repo       int64
	Permission orgdomain.Permission
}

func scanGrant(rows *sql.Rows) (GrantState, error) {
	var g GrantState
	return g, scanErr(rows.Scan(&g.Repo, &g.Permission))
}

// TeamGrants are the team's own grants, by repository.
func (r *Reader) TeamGrants(ctx context.Context, team int64) ([]GrantState, error) {
	return stateRows(ctx, r, "team grants", scanGrant,
		`SELECT repo_id, permission FROM team_repos WHERE team_id = ? ORDER BY repo_id`, team)
}

// UserGrants are what a user was given as a collaborator, by repository.
func (r *Reader) UserGrants(ctx context.Context, login string) ([]GrantState, error) {
	return stateRows(ctx, r, "collaborations", scanGrant,
		`SELECT repo_id, permission FROM collaborations WHERE user_id = `+userIDOf+` ORDER BY repo_id`, key(login))
}

func stateRows[T any](ctx context.Context, r *Reader, what string, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	return queryAll(ctx, db, scan, query, args...)
}
