package prproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// RulesetBypass is how a ruleset lets the viewer past it, "" for not at all, by
// the domain's one rule (prdomain.RulesetBypass), whose error it may be. repo is
// as the viewer sees it.
func (r *Reader) RulesetBypass(ctx context.Context, v Viewer, repo orgproj.Repo, x Ruleset) (prdomain.BypassMode, error) {
	if v == "" || len(x.Says.Bypass) == 0 {
		return "", nil
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return "", err
	}
	a, err := e.ruleActor(ctx, v, repo)
	if err != nil {
		return "", err
	}
	return prdomain.RulesetBypass(a, x.Says.Bypass) //nolint:wrapcheck // the domain's refusal, for the API to name
}
