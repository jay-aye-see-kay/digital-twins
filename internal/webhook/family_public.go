package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// public is the public event: a private repository made public, beside
// repository's publicized.
func public() Family {
	return Family{Event: "public", Causes: map[write.Type]Rule{
		orgdomain.TypeRepoVisibilityChanged: after(func(ctx context.Context, c *Cause, p orgdomain.RepoVisibilityChanged) error {
			if p.Visibility != orgdomain.Public {
				return nil
			}
			return c.oweIn(ctx, p.Repo, Notice{})
		}),
	}}
}
