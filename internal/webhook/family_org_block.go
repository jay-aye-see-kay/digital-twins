package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutBlock is what an org_block payload is about: the blocked user, by login.
type AboutBlock struct{ Login string }

// orgBlock is the org_block event: a user blocked by an organisation, or no
// longer. A user's own block is nobody else's to know.
func orgBlock() Family {
	return Family{Event: "org_block", Causes: map[write.Type]Rule{
		orgdomain.TypeUserBlocked: after(func(ctx context.Context, c *Cause, p orgdomain.UserBlocked) error {
			return c.oweBlock(ctx, "blocked", p.Blocker, p.User)
		}),
		orgdomain.TypeUserUnblocked: after(func(ctx context.Context, c *Cause, p orgdomain.UserUnblocked) error {
			return c.oweBlock(ctx, "unblocked", p.Blocker, p.User)
		}),
	}}
}

func (c *Cause) oweBlock(ctx context.Context, action, blocker, user string) error {
	by, err := c.Orgs.Owner(ctx, blocker)
	if err != nil {
		return fmt.Errorf("%s: %w", c.event, err)
	}
	if by.Kind != orgdb.KindOrganization {
		return nil
	}
	return c.Owe(ctx, Notice{Action: action, To: Owner(blocker), About: AboutBlock{Login: user}})
}
