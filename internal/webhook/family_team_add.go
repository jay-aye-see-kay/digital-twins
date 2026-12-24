package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// teamAdd is the team_add event, which has no action: a repository told of a
// team it is given to. The organisation is told by team's added_to_repository.
func teamAdd() Family {
	owe := func(t *Tick, ctx context.Context, g given) error {
		if g.was != orgdomain.None {
			return nil // it was there already
		}
		return t.Owe(ctx, Notice{To: Repository(g.repo), About: AboutTeam{ID: g.team}})
	}
	return Family{Event: "team_add", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeTeamRepoAdded:    teamsGiven(oneTeam, owe),
		orgdomain.TypeTeamsRepoGranted: teamsGiven(someTeams, owe),
		orgdomain.TypeTeamCreated: after(func(ctx context.Context, t *Tick, _ orgdomain.TeamCreated) error {
			grants, err := t.Orgs.TeamGrants(ctx, ids.Database(t.Event.Seq))
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			for _, g := range grants {
				if err := t.Owe(ctx, Notice{To: Repository(g.Repo), Withheld: teamBornWith}); err != nil {
					return err
				}
			}
			return nil
		}),
	}}
}
