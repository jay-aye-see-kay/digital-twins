package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// AboutFork is what a fork payload is about: the new repository, by its ID.
type AboutFork struct{ Forkee int64 }

// fork is the fork event: the Apps on the repository that was forked hear of
// it, not those where the fork is.
func fork() Family {
	return Family{Event: "fork", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeRepoForked: after(func(ctx context.Context, t *Tick, p orgdomain.RepoForked) error {
			return t.oweIn(ctx, p.Source, Notice{About: AboutFork{Forkee: t.Event.Seq}})
		}),
	}}
}
