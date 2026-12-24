package prproj

import (
	"context"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What a ruleset's bypass actor has got past (card 232,
// docs/rulesets.md#who-gets-past), read once it is done.

// PushedRef is a branch or a tag, named in full, as a push moved it, made it (no
// Old) or deleted it (no New).
type PushedRef struct{ Ref, Old, New string }

// Bypassed is what a push the viewer has made went against in the rulesets that
// let them past on one of its refs, by prdomain.Bypassed, whose
// ErrProtectionUnmodelled comes beside the violations. all are every ref it
// moved, that one too. repo is as the viewer sees it. It reads the rulesets
// themselves, not branch_layers, which has no row for a branch that is gone.
func (r *Reader) Bypassed(ctx context.Context, v Viewer, repo orgproj.Repo, p PushedRef, all []PushedRef) ([]prdomain.Violation, error) {
	layers, err := r.rulesetLayers(ctx, v, repo, p.Ref)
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
	if strings.HasPrefix(p.Ref, gitmodel.TagsPrefix) {
		store, err := loadStore(ctx, e.db, repo.ID)
		if err != nil {
			return nil, err
		}
		return prdomain.Bypassed(a, layers, prdomain.TagChange(store, p.Old, p.New, tipsBefore(store, all))) //nolint:wrapcheck // as below
	}
	c := prdomain.BranchChange{Kind: prdomain.BranchDeletion}
	if p.New != "" {
		c.Kind = prdomain.BranchCreation
		if c.Checks, err = e.layerChecks(ctx, repo.ID, layers, p.New); err != nil {
			return nil, err
		}
	}
	if p.New != "" && (p.Old != "" || prdomain.AsksOf(layers).Signatures) {
		store, err := loadStore(ctx, e.db, repo.ID)
		if err != nil {
			return nil, err
		}
		if p.Old != "" {
			c.Kind = prdomain.BranchUpdate
			c = c.Brings(store, p.Old, p.New)
		} else {
			c = c.Starts(store, p.New, tipsBefore(store, all))
		}
	}
	return prdomain.Bypassed(a, layers, c) //nolint:wrapcheck // the domain's own sentinel, for the caller
}

// tipsBefore are the tips of a repository's branches before a push of these, as the
// domain had them (R130).
func tipsBefore(store *gitmodel.Store, pushed []PushedRef) []string {
	var out []string
	for _, b := range store.Branches() {
		if tip, ok := store.Tip(b); ok && !slices.ContainsFunc(pushed, func(p PushedRef) bool { return p.Ref == gitmodel.HeadsPrefix+b }) {
			out = append(out, tip.SHA)
		}
	}
	for _, p := range pushed {
		if p.Old != "" && strings.HasPrefix(p.Ref, gitmodel.HeadsPrefix) {
			out = append(out, p.Old)
		}
	}
	return out
}

// rulesetLayers are the layers that rulesets make of a branch or a tag, named in
// full, there or not.
func (r *Reader) rulesetLayers(ctx context.Context, v Viewer, repo orgproj.Repo, ref string) ([]prdomain.Layer, error) {
	matching, err := r.MatchingRulesets(ctx, v, repo.ID, ref)
	var out []prdomain.Layer
	for _, x := range matching {
		if x.Says.Holds(repo.DefaultBranch, ref) {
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
	was, err := r.rulesetLayers(ctx, v, repo, gitmodel.HeadsPrefix+from)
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
		if x.Says.Holds(repo.DefaultBranch, gitmodel.HeadsPrefix+to) {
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
