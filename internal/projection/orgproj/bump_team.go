package orgproj

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

const tblTeams table = "teams"

// teamBumpRules are the teams' rows of the table (card 070). Believed: an
// edit bumps the team (GitHub's team updated_at, which teams/create's answer
// starts at created_at); whether its members, repositories or a child team
// bump it is open, and nothing is bumped until a capture says so.
func teamBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeTeamCreated: none("creation sets it"),
		orgdomain.TypeTeamChanged: {
			Bumps: "the team", Status: projection.Believed, Source: "domain.md Teams: editing a team",
			rows: func(ctx context.Context, tx projection.Tx, p eventlog.Payload) ([]bump, error) {
				c, ok := p.(orgdomain.TeamChanged)
				if !ok {
					return nil, fmt.Errorf("%w: %T", ErrPayload, p)
				}
				id, err := findTeam(ctx, tx, c.Org, c.Team)
				if c.Name != nil { // the system runs after the rename
					id, err = findTeam(ctx, tx, c.Org, orgdomain.TeamSlug(*c.Name))
				}
				if err != nil {
					return nil, err
				}
				return []bump{{tblTeams, idColumn, id}}, nil
			},
		},
		orgdomain.TypeTeamDeleted:       none("the team is gone"),
		orgdomain.TypeTeamMemberAdded:   none("open: domain.md Teams"),
		orgdomain.TypeTeamMemberRemoved: none("open: domain.md Teams"),
		orgdomain.TypeTeamRepoAdded:     none("open: domain.md Teams"),
		orgdomain.TypeTeamRepoRemoved:   none("open: domain.md Teams"),
		// Card 077: believed none, as a repository's grant and a member
		// are; review assignment is a code review setting, not the team's
		// profile.
		orgdomain.TypeTeamsRepoGranted:            none("open: domain.md Teams"),
		orgdomain.TypeTeamReviewAssignmentChanged: none("open: domain.md Teams"),
	}
}
