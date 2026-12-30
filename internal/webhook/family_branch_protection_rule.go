package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutRule is what a branch_protection_rule payload is about: the rule, by its
// ID.
type AboutRule struct {
	ID int64
	// Was is edited's: the rule as it was.
	Was *prdb.BranchRule
}

const ruleRenamed = "whether renaming a branch, which takes its rule along, is announced as the rule edited isn't documented (open question W63)"

// branchProtectionRule is the branch_protection_rule event: a rule made, edited
// or deleted. The twin's types are the actions.
func branchProtectionRule() Family {
	return Family{Event: "branch_protection_rule", Causes: map[write.Type]Rule{
		prdomain.TypeBranchProtectionRuleCreated: after(func(ctx context.Context, c *Cause, p prdomain.BranchProtectionRuleCreated) error {
			return c.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutRule{ID: c.Write.Seq}})
		}),
		prdomain.TypeBranchProtectionRuleEdited: before(func(ctx context.Context, c *Cause, p prdomain.BranchProtectionRuleEdited) (After, error) {
			was, err := c.ruleOf(ctx, p.Repo, p.Pattern)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) error {
				return c.oweIn(ctx, p.Repo, Notice{Action: edited, About: AboutRule{ID: was.ID, Was: &was}})
			}, nil
		}),
		// The rule as it was, so rendered before it goes.
		prdomain.TypeBranchProtectionRuleDeleted: before(func(ctx context.Context, c *Cause, p prdomain.BranchProtectionRuleDeleted) (After, error) {
			was, err := c.ruleOf(ctx, p.Repo, p.Pattern)
			if err != nil {
				return nil, err
			}
			return nil, c.oweIn(ctx, p.Repo, Notice{Action: deleted, About: AboutRule{ID: was.ID}})
		}),
		prdomain.TypeBranchRenamed: before(func(ctx context.Context, c *Cause, p prdomain.BranchRenamed) (After, error) {
			_, ruled, err := c.Pulls.RuleState(ctx, p.Repo, p.Branch)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.event, err)
			}
			if !ruled {
				return nil, nil
			}
			return func(ctx context.Context) error {
				return c.oweIn(ctx, p.Repo, Notice{Action: edited, Withheld: ruleRenamed})
			}, nil
		}),
	}}
}

// ruleOf is a rule there is, by its pattern.
func (c *Cause) ruleOf(ctx context.Context, repo, pattern string) (prdb.BranchRule, error) {
	r, ok, err := c.Pulls.RuleState(ctx, repo, pattern)
	if err == nil && !ok {
		err = prdb.ErrNotFound
	}
	if err != nil {
		return prdb.BranchRule{}, fmt.Errorf("%s: the rule for %q of %s: %w", c.event, pattern, repo, err)
	}
	return r, nil
}
