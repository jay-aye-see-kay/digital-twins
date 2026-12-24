package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutRuleset is what a repository_ruleset payload is about: the ruleset, by
// its ID.
type AboutRuleset struct {
	ID int64
	// Was is edited's: the ruleset as it was.
	Was *prproj.Ruleset
}

// repositoryRuleset is the repository_ruleset event: a ruleset made, edited or
// deleted. The events of the log are the actions.
func repositoryRuleset() Family {
	return Family{Event: "repository_ruleset", Causes: map[eventlog.Type]Rule{
		prdomain.TypeRepositoryRulesetCreated: after(func(ctx context.Context, t *Tick, p prdomain.RepositoryRulesetCreated) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutRuleset{ID: t.Event.Seq}})
		}),
		prdomain.TypeRepositoryRulesetEdited: before(func(ctx context.Context, t *Tick, p prdomain.RepositoryRulesetEdited) (After, error) {
			was, ok, err := t.Pulls.RulesetState(ctx, p.Repo, p.ID)
			if err == nil && !ok {
				err = prproj.ErrNotFound
			}
			if err != nil {
				return nil, fmt.Errorf("%s: ruleset %d of %s: %w", t.event, p.ID, p.Repo, err)
			}
			return func(ctx context.Context) error {
				return t.oweIn(ctx, p.Repo, Notice{Action: edited, About: AboutRuleset{ID: p.ID, Was: &was}})
			}, nil
		}),
		// The ruleset as it was, so rendered before it goes.
		prdomain.TypeRepositoryRulesetDeleted: before(func(ctx context.Context, t *Tick, p prdomain.RepositoryRulesetDeleted) (After, error) {
			return nil, t.oweIn(ctx, p.Repo, Notice{Action: deleted, About: AboutRuleset{ID: p.ID}})
		}),
	}}
}
