package prdb

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
)

// RulesetBypass is how a ruleset lets the viewer past it, "" for not at all, by
// the domain's one rule (prdomain.RulesetBypass), whose error it may be. repo is
// as the viewer sees it.
func (r *Reader) RulesetBypass(ctx context.Context, v Viewer, repo orgdb.Repo, x Ruleset) (prdomain.BypassMode, error) {
	if v == "" || len(x.Says.Bypass) == 0 {
		return "", nil
	}
	e := r.env(ctx, v)
	a := e.ruleActor(ctx, v, repo)
	return prdomain.RulesetBypass(a, x.Says.Bypass)
}
