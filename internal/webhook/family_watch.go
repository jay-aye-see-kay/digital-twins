package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

const (
	started      = "started"
	watchStarted = "whether subscribing to a repository, which the webhook's description names, sends what starring it does isn't documented (open question W119)"
)

// watch is the watch event, which, despite its name, means a star: GitHub's
// docs for the workflow trigger of the same name say so (docs/webhooks.md,
// [S16]). Taking a star back sends none.
func watch() Family {
	return Family{Event: "watch", Causes: map[write.Type]Rule{
		orgdomain.TypeRepoStarred: onRepo(started),
		orgdomain.TypeRepoSubscriptionSet: after(func(ctx context.Context, c *Cause, p orgdomain.RepoSubscriptionSet) error {
			if p.State != orgdomain.Subscribed {
				return nil // only started is an action
			}
			return c.oweIn(ctx, p.Repo, Notice{Action: started, Withheld: watchStarted})
		}),
	}}
}
