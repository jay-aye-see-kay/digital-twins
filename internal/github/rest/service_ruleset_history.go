package rest

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The rules of a branch, and a ruleset's versions (card 229,
// docs/rulesets.md#rest). All believed.

// ReposGetBranchRules is GET /repos/{owner}/{repo}/rules/branches/{branch}:
// every rule of every active ruleset that matches the branch, there or not, each
// with the ruleset it is of. Rules of one type are never combined, and branch
// protection's aren't there. Everyone who can read the repository reads the same.
func (s *service) ReposGetBranchRules(ctx context.Context, params oas.ReposGetBranchRulesParams) (jx.Raw, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	who, err := s.readsRulesets(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(params.Branch, "*?[") {
		return nil, x.notImplemented(fmt.Sprintf("GitHub's answer to the rules of %q, a branch name with a wildcard character (R62)", params.Branch))
	}
	matching, err := s.pulls.MatchingRulesets(ctx, v, who.repo.ID, gitmodel.HeadsPrefix+params.Branch)
	if err != nil {
		return nil, fmt.Errorf("rulesets of the branch %s: %w", params.Branch, err)
	}
	rules, err := branchRules(who.repo, matching, s.dismissersNamed(ctx, x, v, who.repo))
	if err != nil {
		return nil, err
	}
	shown, err := paged(x, rules, params.PerPage.Value, params.Page.Value, fmt.Sprintf("/repositories/%d/rules/branches/%s", who.repo.ID, url.PathEscape(params.Branch)))
	if err != nil {
		return nil, err
	}
	return nil, x.writeJSONText(shown)
}

// paged is the page of a whole list that was asked for, whose links it sets.
func paged[T any](x *exchange, all []T, perPage, page, path string) ([]T, error) {
	p, err := x.paginate(perPage, page)
	if err != nil {
		return nil, err
	}
	x.pageLink = x.link(path, p, len(all))
	args := p.args()
	return all[min(args.Offset, len(all)):min(args.Offset+args.Size, len(all))], nil
}

// branchRules are the rules of the rulesets that match a branch, by ruleset, in
// the order one shows its own (R12). The key order is the description's
// example's.
func branchRules(r orgproj.Repo, matching []prproj.Ruleset, dismissers dismissersOf) ([]*obj, error) {
	out := []*obj{}
	for _, rs := range matching {
		rules, err := rulesShown(rs.Says.Rules, dismissers)
		if err != nil {
			return nil, err
		}
		for _, rule := range rules {
			o := newObj().set(fieldType, rule.vals[fieldType]).
				set("ruleset_source_type", rulesetSourceRepo).set("ruleset_source", r.FullName()).set("ruleset_id", rs.ID)
			parameters, has := rule.vals[keyParameters]
			out = append(out, o.setIf(has, keyParameters, parameters))
		}
	}
	return out, nil
}

// readsHistory finds a ruleset for a read of its history, which takes what a
// write does (docs/rulesets.md#rest). Someone who may not is answered as for a
// read of branch protection.
func (s *service) readsHistory(ctx context.Context, x *exchange, v auth.Viewer, owner, name string, id int) (orgproj.Repo, prproj.Ruleset, error) {
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return orgproj.Repo{}, prproj.Ruleset{}, err
	}
	if err := s.administers(ctx, x, r, false); err != nil {
		return orgproj.Repo{}, prproj.Ruleset{}, err
	}
	if err := s.planHasRulesets(ctx, x, r); err != nil {
		return orgproj.Repo{}, prproj.Ruleset{}, err
	}
	rs, err := s.rulesetByID(ctx, x, v, r, id)
	return r, rs, err
}

// ReposGetRepoRulesetHistory is GET
// /repos/{owner}/{repo}/rulesets/{ruleset_id}/history: a version for each event
// that left the ruleset, the newest first, as the description's example has them.
func (s *service) ReposGetRepoRulesetHistory(ctx context.Context, params oas.ReposGetRepoRulesetHistoryParams) (oas.ReposGetRepoRulesetHistoryRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, rs, err := s.readsHistory(ctx, x, v, params.Owner, params.Repo, params.RulesetID)
	if err != nil {
		return nil, err
	}
	all, err := s.pulls.RulesetVersions(ctx, v, r.ID, rs.ID)
	if err != nil {
		return nil, fmt.Errorf("ruleset history: %w", err)
	}
	shown, err := paged(x, all, params.PerPage.Value, params.Page.Value, fmt.Sprintf("/repositories/%d/rulesets/%d/history", r.ID, rs.ID))
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, len(shown))
	for i, version := range shown {
		if objs[i], err = x.rulesetVersion(version); err != nil {
			return nil, err
		}
	}
	return nil, x.writeJSONText(objs)
}

// ReposGetRepoRulesetVersion is GET
// /repos/{owner}/{repo}/rulesets/{ruleset_id}/history/{version_id}: a version,
// with the ruleset as it stood.
func (s *service) ReposGetRepoRulesetVersion(ctx context.Context, params oas.ReposGetRepoRulesetVersionParams) (oas.ReposGetRepoRulesetVersionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, rs, err := s.readsHistory(ctx, x, v, params.Owner, params.Repo, params.RulesetID)
	if err != nil {
		return nil, err
	}
	version, ok, err := s.pulls.RulesetVersion(ctx, v, r.ID, rs.ID, int64(params.VersionID))
	if err != nil {
		return nil, fmt.Errorf("ruleset version: %w", err)
	}
	if !ok {
		return nil, x.notFound()
	}
	o, err := x.rulesetVersion(version)
	if err != nil {
		return nil, err
	}
	state, err := x.rulesetState(r, version)
	if err != nil {
		return nil, err
	}
	return nil, x.writeJSONText(o.set("state", state))
}

// rulesetVersion is a version as the history lists it. One an App left is
// refused by name (R60).
func (x *exchange) rulesetVersion(version prproj.RulesetVersion) (*obj, error) {
	if version.By.Kind != actorUser {
		return nil, x.notImplemented("the actor of a ruleset's version that an App made (R60)")
	}
	return newObj().set("version_id", version.ID).
		set("actor", newObj().set("id", version.By.ID).set(fieldType, version.By.Kind)).
		set("updated_at", timestamp(version.At)), nil
}

// rulesetState is the ruleset a version holds, with what the description's
// example has: no node ID, links or times.
func (x *exchange) rulesetState(r orgproj.Repo, version prproj.RulesetVersion) (*obj, error) {
	return x.rulesetBody(r, version.Ruleset, rulesetShown{bypassActors: true}, func(l prdomain.ActorList) ([]*obj, error) {
		if len(l.Apps) > 0 {
			return nil, x.dismisserApp()
		}
		out := make([]*obj, len(version.DismisserIDs))
		for i, id := range version.DismisserIDs {
			kind := actorUser
			if i >= len(l.Users) {
				kind = actorTeam
			}
			out[i] = newObj().set("id", id).set(fieldType, kind)
		}
		return out, nil
	})
}
