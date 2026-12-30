package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutFork is what a fork payload is about: the new repository, by its ID.
type AboutFork struct{ Forkee int64 }

// fork is the fork event: the Apps on the repository that was forked hear of
// it, not those where the fork is.
func fork() Family {
	return Family{Event: "fork", Causes: map[write.Type]Rule{
		orgdomain.TypeRepoForked: after(func(ctx context.Context, c *Cause, p orgdomain.RepoForked) error {
			return c.oweIn(ctx, p.Source, Notice{About: AboutFork{Forkee: c.Write.Seq}})
		}),
	}}
}
