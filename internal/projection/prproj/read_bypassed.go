package prproj

import (
	"context"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What a ruleset's bypass actor has got past (card 232,
// docs/rulesets.md#who-gets-past), read once it is done.

// PushedBranch is a branch as a push moved it, made it (no Old) or deleted it (no
// New).
type PushedBranch struct{ Branch, Old, New string }

// Bypassed is what a push the viewer has made went against in the rulesets that
// let them past, by prdomain.Bypassed. repo is as the viewer sees it. It reads the
// rulesets themselves, not branch_layers, which has no row for a branch that is
// gone.
func (r *Reader) Bypassed(ctx context.Context, v Viewer, repo orgproj.Repo, p PushedBranch) ([]prdomain.Violation, error) {
	layers, err := r.rulesetLayers(ctx, v, repo, p.Branch)
	if err != nil || len(layers) == 0 {
		return nil, err
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	a, err := e.ruleActor(ctx, v, repo)
	if err != nil {
		return nil, err
	}
	c := prdomain.BranchChange{Kind: prdomain.BranchDeletion}
	if p.New != "" {
		c.Kind = prdomain.BranchCreation
		if c.Checks, err = e.layerChecks(ctx, repo.ID, layers, p.New); err != nil {
			return nil, err
		}
	}
	if p.New != "" && p.Old != "" {
		store, err := loadStore(ctx, e.db, repo.ID)
		if err != nil {
			return nil, err
		}
		c.Kind = prdomain.BranchUpdate
		c = c.Brings(store, p.Old, p.New)
	}
	return prdomain.Bypassed(a, layers, c) //nolint:wrapcheck // the domain's own, which has none here
}

// rulesetLayers are the layers that rulesets make of a branch, there or not.
func (r *Reader) rulesetLayers(ctx context.Context, v Viewer, repo orgproj.Repo, branch string) ([]prdomain.Layer, error) {
	matching, err := r.MatchingRulesets(ctx, v, repo.ID, branch)
	var out []prdomain.Layer
	for _, x := range matching {
		if x.Says.HoldsBranch(repo.DefaultBranch, branch) {
			out = append(out, prdomain.RulesetLayer(x.ID, x.Says))
		}
	}
	return out, err
}

// RenameLeavesRuleset says whether a branch the viewer may rename under its
// rulesets would be held by a ruleset and no protection rule by its new name: the
// answer to a rename says whether the branch is protected, which isn't known then
// (R18). False where a ruleset doesn't let them rename it, which the domain
// refuses.
func (r *Reader) RenameLeavesRuleset(ctx context.Context, v Viewer, repo orgproj.Repo, from, to string) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	a, err := e.ruleActor(ctx, v, repo)
	if err != nil {
		return false, err
	}
	was, err := r.rulesetLayers(ctx, v, repo, from)
	if err != nil {
		return false, err
	}
	if repo.DefaultBranch == from {
		repo.DefaultBranch = to
	}
	all, err := r.Rulesets(ctx, v, repo.ID)
	if err != nil {
		return false, err
	}
	var now []prdomain.Layer
	for _, x := range all {
		if x.Says.HoldsBranch(repo.DefaultBranch, to) {
			now = append(now, prdomain.RulesetLayer(x.ID, x.Says))
		}
	}
	held := func(l prdomain.Layer) bool {
		return prdomain.WhoPasses(a, l, prdomain.BlockUpdate, false) != prdomain.Skipped
	}
	if len(now) == 0 || slices.ContainsFunc(append(was, now...), held) {
		return false, nil
	}
	patterns, err := queryAll(ctx, e.db, scanOne[string], `SELECT pattern FROM branch_rules WHERE repo_id = ?`, repo.ID)
	return !slices.ContainsFunc(patterns, func(p string) bool { return p == from || prdomain.MatchesBranch(p, to) }), err
}
