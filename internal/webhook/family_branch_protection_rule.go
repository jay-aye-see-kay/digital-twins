package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutRule is what a branch_protection_rule payload is about: the rule, by its
// ID.
type AboutRule struct {
	ID int64
	// Was is edited's: the rule as it was.
	Was *prproj.BranchRule
}

const ruleRenamed = "whether renaming a branch, which takes its rule along, is announced as the rule edited isn't documented (open question W63)"

// branchProtectionRule is the branch_protection_rule event: a rule made, edited
// or deleted. The events of the log are the actions.
func branchProtectionRule() Family {
	return Family{Event: "branch_protection_rule", Causes: map[eventlog.Type]Rule{
		prdomain.TypeBranchProtectionRuleCreated: after(func(ctx context.Context, t *Tick, p prdomain.BranchProtectionRuleCreated) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutRule{ID: t.Event.Seq}})
		}),
		prdomain.TypeBranchProtectionRuleEdited: before(func(ctx context.Context, t *Tick, p prdomain.BranchProtectionRuleEdited) (After, error) {
			was, err := t.ruleOf(ctx, p.Repo, p.Pattern)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context) error {
				return t.oweIn(ctx, p.Repo, Notice{Action: edited, About: AboutRule{ID: was.ID, Was: &was}})
			}, nil
		}),
		// The rule as it was, so rendered before it goes.
		prdomain.TypeBranchProtectionRuleDeleted: before(func(ctx context.Context, t *Tick, p prdomain.BranchProtectionRuleDeleted) (After, error) {
			was, err := t.ruleOf(ctx, p.Repo, p.Pattern)
			if err != nil {
				return nil, err
			}
			return nil, t.oweIn(ctx, p.Repo, Notice{Action: "deleted", About: AboutRule{ID: was.ID}})
		}),
		prdomain.TypeBranchRenamed: before(func(ctx context.Context, t *Tick, p prdomain.BranchRenamed) (After, error) {
			_, ruled, err := t.Pulls.RuleState(ctx, p.Repo, p.Branch)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.event, err)
			}
			if !ruled {
				return nil, nil
			}
			return func(ctx context.Context) error {
				return t.oweIn(ctx, p.Repo, Notice{Action: edited, Withheld: ruleRenamed})
			}, nil
		}),
	}}
}

// ruleOf is a rule there is, by its pattern.
func (t *Tick) ruleOf(ctx context.Context, repo, pattern string) (prproj.BranchRule, error) {
	r, ok, err := t.Pulls.RuleState(ctx, repo, pattern)
	if err == nil && !ok {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return prproj.BranchRule{}, fmt.Errorf("%s: the rule for %q of %s: %w", t.event, pattern, repo, err)
	}
	return r, nil
}
