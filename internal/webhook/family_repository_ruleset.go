package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutRuleset is what a repository_ruleset payload is about: the ruleset, by
// its ID.
type AboutRuleset struct {
	ID int64
	// Was is edited's: the ruleset as it was.
	Was *prdb.Ruleset
}

// repositoryRuleset is the repository_ruleset event: a ruleset made, edited or
// deleted. The twin's types are the actions.
func repositoryRuleset() Family {
	return Family{Event: "repository_ruleset", Causes: map[write.Type]Rule{
		prdomain.TypeRepositoryRulesetCreated: after(func(ctx context.Context, c *Cause, p prdomain.RepositoryRulesetCreated) error {
			return c.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutRuleset{ID: c.Write.Seq}})
		}),
		prdomain.TypeRepositoryRulesetEdited: before(func(ctx context.Context, c *Cause, p prdomain.RepositoryRulesetEdited) (After, error) {
			was, ok, err := c.Pulls.RulesetState(ctx, p.Repo, p.ID)
			if err == nil && !ok {
				err = prdb.ErrNotFound
			}
			if err != nil {
				return nil, fmt.Errorf("%s: ruleset %d of %s: %w", c.event, p.ID, p.Repo, err)
			}
			return func(ctx context.Context) error {
				return c.oweIn(ctx, p.Repo, Notice{Action: edited, About: AboutRuleset{ID: p.ID, Was: &was}})
			}, nil
		}),
		// The ruleset as it was, so rendered before it goes.
		prdomain.TypeRepositoryRulesetDeleted: before(func(ctx context.Context, c *Cause, p prdomain.RepositoryRulesetDeleted) (After, error) {
			return nil, c.oweIn(ctx, p.Repo, Notice{Action: deleted, About: AboutRuleset{ID: p.ID}})
		}),
	}}
}
