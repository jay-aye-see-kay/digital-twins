package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// teamAdd is the team_add event, which has no action: a repository told of a
// team it is given to. The organisation is told by team's added_to_repository.
func teamAdd() Family {
	owe := func(c *Cause, ctx context.Context, g given) error {
		if g.was != orgdomain.None {
			return nil // it was there already
		}
		return c.Owe(ctx, Notice{To: Repository(g.repo), About: AboutTeam{ID: g.team}})
	}
	return Family{Event: "team_add", Causes: map[write.Type]Rule{
		orgdomain.TypeTeamRepoAdded:    teamsGiven(oneTeam, owe),
		orgdomain.TypeTeamsRepoGranted: teamsGiven(someTeams, owe),
		orgdomain.TypeTeamCreated: after(func(ctx context.Context, c *Cause, _ orgdomain.TeamCreated) error {
			grants, err := c.Orgs.TeamGrants(ctx, ids.Database(c.Write.Seq))
			if err != nil {
				return fmt.Errorf("%s: %w", c.event, err)
			}
			for _, g := range grants {
				if err := c.Owe(ctx, Notice{To: Repository(g.Repo), Withheld: teamBornWith}); err != nil {
					return err
				}
			}
			return nil
		}),
	}}
}
