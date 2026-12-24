package webhook

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutTeam is what a team or a team_add payload is about: the team, by its ID.
type AboutTeam struct {
	ID int64
	// Name, Description, Privacy and Notifications are edited's: the old values,
	// nil for what didn't change.
	Name, Description, Privacy, Notifications *string
	// Permission is edited's too: what the team had on the repository beside it,
	// None if that isn't what changed.
	Permission orgdomain.Permission
}

// Why the twin can't make a team or a team_add delivery.
const (
	teamBornWith  = "whether the repositories a team is made with are announced as added isn't documented (open question W146)"
	teamReparent  = "what changes says of another parent team isn't documented (open question W147)"
	teamDefault   = "what changes says of another permission for repositories given without one isn't documented (open question W206)"
	teamChildGone = "whether a team deleted with its parent is announced isn't documented (open question W148)"
)

// team is the team event: an organisation's teams, and the repositories each
// is given.
func team() Family {
	return Family{Event: "team", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeTeamCreated: after(func(ctx context.Context, t *Tick, p orgdomain.TeamCreated) error {
			about := AboutTeam{ID: ids.Database(t.Event.Seq)}
			if err := t.Owe(ctx, Notice{Action: created, To: Owner(p.Org), About: about}); err != nil {
				return err
			}
			grants, err := t.Orgs.TeamGrants(ctx, about.ID)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			for _, g := range grants {
				if err := t.Owe(ctx, Notice{Action: "added_to_repository", To: Owner(p.Org).Beside(g.Repo), Withheld: teamBornWith}); err != nil {
					return err
				}
			}
			return nil
		}),
		orgdomain.TypeTeamChanged:      before(teamChanged),
		orgdomain.TypeTeamDeleted:      before(teamDeleted),
		orgdomain.TypeTeamRepoAdded:    teamsGiven(oneTeam, (*Tick).oweGiven),
		orgdomain.TypeTeamsRepoGranted: teamsGiven(someTeams, (*Tick).oweGiven),
		orgdomain.TypeTeamRepoRemoved: after(func(ctx context.Context, t *Tick, p orgdomain.TeamRepoRemoved) error {
			team, err := t.teamOf(ctx, p.Org, p.Team)
			if err != nil {
				return err
			}
			repo, err := t.Orgs.RepoID(ctx, p.Repo)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			return t.Owe(ctx, Notice{Action: "removed_from_repository", To: Owner(p.Org).Beside(repo), About: AboutTeam{ID: team.ID}})
		}),
	}}
}

// teamChanged owes edited for what the schema's changes have a place for.
func teamChanged(ctx context.Context, t *Tick, p orgdomain.TeamChanged) (After, error) {
	was, err := t.teamOf(ctx, p.Org, p.Team)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		slug := p.Team
		if p.Name != nil {
			slug = orgdomain.TeamSlug(*p.Name)
		}
		now, err := t.teamOf(ctx, p.Org, slug)
		if err != nil {
			return err
		}
		about := AboutTeam{ID: was.ID}
		var reason string
		about.Description, reason = oldText(was.Description, now.Description)
		if was.Name != now.Name {
			about.Name = &was.Name
		}
		if was.Privacy != now.Privacy {
			about.Privacy = new(string(was.Privacy))
		}
		if was.Notifications != now.Notifications {
			about.Notifications = new(string(was.Notifications))
		}
		if about == (AboutTeam{ID: was.ID}) && reason == "" {
			switch {
			case was.Parent != now.Parent:
				reason = teamReparent
			case was.Default != now.Default:
				reason = teamDefault
			default:
				return nil // the same again, which no API makes an event of
			}
		}
		return t.Owe(ctx, Notice{Action: edited, To: Owner(p.Org), About: about, Withheld: reason})
	}, nil
}

// teamDeleted owes deleted, of the team as it was, so rendered before it goes.
// Its child teams go with it.
func teamDeleted(ctx context.Context, t *Tick, p orgdomain.TeamDeleted) (After, error) {
	gone, err := t.teamOf(ctx, p.Org, p.Team)
	if err != nil {
		return nil, err
	}
	was, err := t.Orgs.TeamStates(ctx, p.Org)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", t.event, err)
	}
	if err := t.Owe(ctx, Notice{Action: deleted, To: Owner(p.Org), About: AboutTeam{ID: gone.ID}}); err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		now, err := t.Orgs.TeamStates(ctx, p.Org)
		if err != nil {
			return fmt.Errorf("%s: %w", t.event, err)
		}
		// All but the team itself.
		for range len(was) - len(now) - 1 {
			if err := t.Owe(ctx, Notice{Action: deleted, To: Owner(p.Org), Withheld: teamChildGone}); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// given is a team's permission on a repository, before an event that gives it
// one: None for a team that is new there.
type given struct {
	org        string
	team, repo int64
	was        orgdomain.Permission
}

func oneTeam(p orgdomain.TeamRepoAdded) (org, repo string, teams []string) {
	return p.Org, p.Repo, []string{p.Team}
}

func someTeams(p orgdomain.TeamsRepoGranted) (org, repo string, teams []string) {
	return p.Org, p.Repo, p.Teams
}

// teamsGiven runs owe for each team whose permission on the repository the
// event changes, in the order it names them.
func teamsGiven[P eventlog.Payload](of func(P) (org, repo string, teams []string), owe func(t *Tick, ctx context.Context, g given) error) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		org, repo, slugs := of(p)
		id, err := t.Orgs.RepoID(ctx, repo)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		was := make([]given, len(slugs))
		for i, slug := range slugs {
			team, err := t.teamOf(ctx, org, slug)
			if err != nil {
				return nil, err
			}
			had, err := t.Orgs.TeamGrants(ctx, team.ID)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.event, err)
			}
			was[i] = given{org: org, team: team.ID, repo: id, was: grantOn(had, id)}
		}
		return func(ctx context.Context) error {
			for _, g := range was {
				has, err := t.Orgs.TeamGrants(ctx, g.team)
				if err != nil {
					return fmt.Errorf("%s: %w", t.event, err)
				}
				if grantOn(has, id) == g.was {
					continue // it had that already
				}
				if err := owe(t, ctx, g); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}

// oweGiven owes team's added_to_repository, or for a team that was there with
// another permission its edited.
func (t *Tick) oweGiven(ctx context.Context, g given) error {
	n := Notice{Action: "added_to_repository", To: Owner(g.org).Beside(g.repo), About: AboutTeam{ID: g.team}}
	if g.was != orgdomain.None {
		n.Action, n.About = edited, AboutTeam{ID: g.team, Permission: g.was}
	}
	return t.Owe(ctx, n)
}

// teamOf is an organisation's team by slug, as the world is now.
func (t *Tick) teamOf(ctx context.Context, org, slug string) (orgproj.TeamState, error) {
	teams, err := t.Orgs.TeamStates(ctx, org)
	if err != nil {
		return orgproj.TeamState{}, fmt.Errorf("%s: %w", t.event, err)
	}
	i := slices.IndexFunc(teams, func(s orgproj.TeamState) bool { return strings.EqualFold(s.Slug, slug) })
	if i < 0 {
		return orgproj.TeamState{}, fmt.Errorf("%w: %s of the team %s/%s, which there isn't", ErrRule, t.event, org, slug)
	}
	return teams[i], nil
}
