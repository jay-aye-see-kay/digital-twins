package prproj

import (
	"context"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
	slug, bot := strings.CutSuffix(string(v), orgdomain.BotSuffix)
	a := prdomain.RuleActor{Login: slug, Bot: bot, Role: repo.Permission}
	if a.Teams, err = teamsOf(ctx, e.db, repo.Owner.ID, key(string(v))); err != nil {
		return "", err
	}
	owns, err := queryAll(ctx, e.db, scanOne[int64], `SELECT m.user_id FROM memberships m JOIN actors a ON a.id = m.user_id
		WHERE m.org_id = ? AND a.login_key = ? AND m.state = 'active' AND m.role = 'admin'`, repo.Owner.ID, key(string(v)))
	if err != nil {
		return "", err
	}
	return prdomain.RulesetBypass(a, len(owns) > 0, x.Says.Bypass) //nolint:wrapcheck // the domain's refusal, for the API to name
}
