package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutBlock is what an org_block payload is about: the blocked user, by login.
type AboutBlock struct{ Login string }

// orgBlock is the org_block event: a user blocked by an organisation, or no
// longer. A user's own block is nobody else's to know.
func orgBlock() Family {
	return Family{Event: "org_block", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeUserBlocked: after(func(ctx context.Context, t *Tick, p orgdomain.UserBlocked) error {
			return t.oweBlock(ctx, "blocked", p.Blocker, p.User)
		}),
		orgdomain.TypeUserUnblocked: after(func(ctx context.Context, t *Tick, p orgdomain.UserUnblocked) error {
			return t.oweBlock(ctx, "unblocked", p.Blocker, p.User)
		}),
	}}
}

func (t *Tick) oweBlock(ctx context.Context, action, blocker, user string) error {
	by, err := t.Orgs.Owner(ctx, blocker)
	if err != nil {
		return fmt.Errorf("%s: %w", t.event, err)
	}
	if by.Kind != orgproj.KindOrganization {
		return nil
	}
	return t.Owe(ctx, Notice{Action: action, To: Owner(blocker), About: AboutBlock{Login: user}})
}
