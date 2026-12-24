package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// public is the public event: a private repository made public, beside
// repository's publicized.
func public() Family {
	return Family{Event: "public", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeRepoVisibilityChanged: after(func(ctx context.Context, t *Tick, p orgdomain.RepoVisibilityChanged) error {
			if p.Visibility != orgdomain.Public {
				return nil
			}
			return t.oweIn(ctx, p.Repo, Notice{})
		}),
	}}
}
