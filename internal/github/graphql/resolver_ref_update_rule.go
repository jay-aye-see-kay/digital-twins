package graphql

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Ref.refUpdateRule (card 176,
// docs/domain-branch-protection.md#reading-and-writing-rules): what a branch's
// effective rule asks, for anyone who sees the branch ("viewable by
// non-admins", the schema), and what it lets this viewer do. Believed: no
// capture has one.

// RefUpdateRule is a branch ref's effective rule in short, null for a branch
// without one, another kind of ref, or a ref that is gone. Not implemented where
// only a ruleset holds the branch, or the tag (R18).
func (rr refResolver) RefUpdateRule(ctx context.Context, obj *model.Ref) (*model.RefUpdateRule, error) {
	repo, branch, b, ok, err := rr.r.ruleOfRef(ctx, obj.ID)
	switch {
	case err != nil:
		return nil, err
	case branch == "":
		return nil, rr.r.tagWithoutRuleset(ctx, obj.ID)
	case !ok:
		return nil, rr.r.withoutRuleset(ctx, repo, branch)
	}
	full := branchRuleModel(b)
	return &model.RefUpdateRule{
		RefID: obj.ID, Pattern: full.Pattern,
		AllowsDeletions: full.AllowsDeletions, AllowsForcePushes: full.AllowsForcePushes, BlocksCreations: full.BlocksCreations,
		RequiredApprovingReviewCount: full.RequiredApprovingReviewCount, RequiredStatusCheckContexts: full.RequiredStatusCheckContexts,
		RequiresCodeOwnerReviews: full.RequiresCodeOwnerReviews, RequiresConversationResolution: full.RequiresConversationResolution,
		RequiresLinearHistory: full.RequiresLinearHistory, RequiresSignatures: full.RequiresCommitSignatures,
	}, nil
}

// withoutRuleset refuses by name a branch without a protection rule that a
// ruleset holds.
func (r *Resolver) withoutRuleset(ctx context.Context, repo orgproj.Repo, branch string) error {
	_, layers, err := r.pulls.LayersFor(ctx, viewerOf(ctx), repo, branch)
	switch {
	case err != nil:
		return fmt.Errorf("twin: the rule on %s: %w", branch, err)
	case len(layers) > 0:
		return notImplementedArg("Ref.refUpdateRule of a branch that only a ruleset holds (R18)")
	}
	return nil
}

// tagWithoutRuleset refuses by name a tag that a ruleset holds. Any other ref that
// isn't a branch has no ruleset.
func (r *Resolver) tagWithoutRuleset(ctx context.Context, id string) error {
	repo, g, ok, err := r.refOfNode(ctx, id)
	if err != nil || !ok {
		return err
	}
	matching, err := r.pulls.MatchingRulesets(ctx, viewerOf(ctx), repo.ID, g.Name)
	if err != nil {
		return fmt.Errorf("twin: the rulesets on %s: %w", g.Name, err)
	}
	if slices.ContainsFunc(matching, func(rs prproj.Ruleset) bool { return rs.Says.Holds(repo.DefaultBranch, g.Name) }) {
		return notImplementedArg("Ref.refUpdateRule of a tag that a ruleset holds (R18)")
	}
	return nil
}

// RefUpdateRule implements exec.ResolverRoot.
func (r *Resolver) RefUpdateRule() exec.RefUpdateRuleResolver { return refUpdateRuleResolver{r: r} }

type refUpdateRuleResolver struct {
	UnimplementedRefUpdateRule
	r *Resolver
}

// ViewerCanPush is whether the rule lets the viewer put commits on the branch
// themselves (prdomain.Violations). It is about the viewer, not about a commit
// (inferred): the update asked about is a fast-forward that meets what the rule
// asks of its commits, with the required checks passed, signed, and no merge
// among them. False without write, in an archived repository, and for an App's
// token without contents:write. Not implemented where whether they get past
// the rule isn't known (B12, B13).
func (u refUpdateRuleResolver) ViewerCanPush(ctx context.Context, obj *model.RefUpdateRule) (bool, error) {
	repo, branch, _, ok, err := u.r.ruleOfRef(ctx, obj.RefID)
	if err != nil || !ok {
		return false, err
	}
	if writes, err := u.r.writesContents(ctx, repo); err != nil || !writes {
		return false, err
	}
	by, layers, err := u.r.pulls.LayersFor(ctx, viewerOf(ctx), repo, branch)
	if err != nil {
		return false, fmt.Errorf("twin: the rule on %s: %w", branch, err)
	}
	held, err := prdomain.Violations(by, layers, prdomain.BranchChange{Kind: prdomain.BranchUpdate, FastForward: true})
	if err != nil {
		return false, viewerNI(ctx, "for "+prdomain.ProtectionCase(err))
	}
	return len(held) == 0, nil
}

// ViewerAllowedToDismissReviews is whether the viewer could dismiss a review of
// a pull request into the branch: with write, outside an archived repository,
// for an App with a token that may write pull requests there, and if the rule
// lets them (prdomain.MayDismiss). Not implemented where that isn't known (B13,
// B24), and for an App where its dismissal isn't (reviewwrite.AppDismissal).
func (u refUpdateRuleResolver) ViewerAllowedToDismissReviews(ctx context.Context, obj *model.RefUpdateRule) (bool, error) {
	repo, branch, _, ok, err := u.r.ruleOfRef(ctx, obj.RefID)
	if err != nil || !ok {
		return false, err
	}
	if g := auth.CredentialFrom(ctx).Installation; g != nil {
		covers, err := u.r.reader.GrantCovers(ctx, g, repo)
		if err != nil {
			return false, fmt.Errorf("twin: %w", err)
		}
		if repo.Archived || !covers || !pullsWrite.Permits(g.Permissions) {
			return false, nil
		}
		if no := reviewwrite.AppDismissal(g); no != nil {
			return false, viewerNI(ctx, "for "+no.What)
		}
	}
	if writes, err := u.r.writesContents(ctx, repo); err != nil || !writes {
		return false, err
	}
	by, layers, err := u.r.pulls.LayersFor(ctx, viewerOf(ctx), repo, branch)
	if err != nil {
		return false, fmt.Errorf("twin: the rule on %s: %w", branch, err)
	}
	may, err := prdomain.MayDismiss(by, layers)
	if err != nil {
		return false, viewerNI(ctx, "for "+prdomain.ProtectionCase(err))
	}
	return may, nil
}

// writesContents is whether the viewer may write the repository's contents, a
// rule aside: write on it, and for an App a token with contents:write that
// covers it. Not implemented for someone the owner blocked, as their writes
// aren't.
func (r *Resolver) writesContents(ctx context.Context, repo orgproj.Repo) (bool, error) {
	v := viewerOf(ctx)
	if repo.Archived || !repo.Permission.AtLeast(orgdomain.Write) {
		return false, nil
	}
	if g := auth.CredentialFrom(ctx).Installation; g != nil {
		if !contentsWrite.Permits(g.Permissions) {
			return false, nil
		}
		covers, err := r.reader.GrantCovers(ctx, g, repo)
		if err != nil {
			return false, fmt.Errorf("twin: %w", err)
		}
		return covers, nil
	}
	blocked, err := r.reader.IsBlocked(ctx, repo.Owner.ID, string(v))
	if err != nil {
		return false, fmt.Errorf("twin: checking repository owner block: %w", err)
	}
	if blocked {
		return false, viewerNI(ctx, "for a viewer the repository's owner blocked")
	}
	return true, nil
}
