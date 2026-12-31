package prdb

import (
	"context"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
func (r *Reader) Bypassed(ctx context.Context, v Viewer, repo orgdb.Repo, p PushedRef, all []PushedRef) ([]prdomain.Violation, error) {
	e := r.env(ctx, v)
	layers := rulesetLayers(e.db, repo.ID, repo.DefaultBranch, p.Ref)
	if len(layers) == 0 {
		return nil, nil
	}
	a := e.ruleActor(ctx, v, repo)
	if strings.HasPrefix(p.Ref, gitmodel.TagsPrefix) {
		store := loadStore(e.db, repo.ID)
		return prdomain.Bypassed(a, layers, prdomain.TagChange(store, p.Old, p.New, tipsBefore(store, all)))
	}
	c := prdomain.BranchChange{Kind: prdomain.BranchDeletion}
	if p.New != "" {
		c.Kind = prdomain.BranchCreation
		c.Checks = e.layerChecks(ctx, repo.ID, layers, p.New)
	}
	if p.New != "" && (p.Old != "" || prdomain.AsksOf(layers).Signatures) {
		store := loadStore(e.db, repo.ID)
		if p.Old != "" {
			c.Kind = prdomain.BranchUpdate
			c = c.Brings(store, p.Old, p.New)
		} else {
			c = c.Starts(store, p.New, tipsBefore(store, all))
		}
	}
	return prdomain.Bypassed(a, layers, c)
}

// tipsBefore are the tips of a repository's branches before a push of these, as its check
// had them (tipsAsked).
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

// RenameLeavesRuleset says whether a branch the viewer may rename under its
// rulesets would be held by a ruleset and no protection rule by its new name: the
// answer to a rename says whether the branch is protected, which isn't known then
// (R18). False where a ruleset doesn't let them rename it, which the check
// refuses.
func (r *Reader) RenameLeavesRuleset(ctx context.Context, v Viewer, repo orgdb.Repo, from, to string) bool {
	e := r.env(ctx, v)
	a := e.ruleActor(ctx, v, repo)
	was := rulesetLayers(e.db, repo.ID, repo.DefaultBranch, gitmodel.HeadsPrefix+from)
	if repo.DefaultBranch == from {
		repo.DefaultBranch = to
	}
	now := rulesetLayers(e.db, repo.ID, repo.DefaultBranch, gitmodel.HeadsPrefix+to)
	held := func(l prdomain.Layer) bool {
		return prdomain.WhoPasses(a, l, prdomain.BlockUpdate, false) != prdomain.Skipped
	}
	if len(now) == 0 || slices.ContainsFunc(append(was, now...), held) {
		return false
	}
	patterns := statedb.All(e.db, statedb.Column[string], `SELECT pattern FROM branch_rules WHERE repo_id = ?`, repo.ID)
	return !slices.ContainsFunc(patterns, func(p string) bool { return p == from || prdomain.MatchesBranch(p, to) })
}
