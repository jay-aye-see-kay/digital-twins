package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// LayersFor is a branch's layers, protection's first, and the viewer as each is
// asked about them (prdomain.WhoPasses), as the domain asks when they merge or
// commit; no layers when nothing holds the branch. repo is as the viewer sees
// it.
func (r *Reader) LayersFor(ctx context.Context, v Viewer, repo orgproj.Repo, branch string) (prdomain.RuleActor, []prdomain.Layer, error) {
	none := func(err error) (prdomain.RuleActor, []prdomain.Layer, error) { return prdomain.RuleActor{}, nil, err }
	e, err := r.env(ctx, v)
	if err != nil {
		return none(err)
	}
	if _, err := e.repo(ctx, repo.ID); err != nil {
		return none(err)
	}
	type source struct{ rule, ruleset sql.NullInt64 } // one of them
	from, err := queryAll(ctx, e.db, func(rows *sql.Rows) (source, error) {
		var s source
		return s, scanErr(rows.Scan(&s.rule, &s.ruleset))
	}, `SELECT rule_id, ruleset_id FROM branch_layers WHERE repo_id = ? AND branch = ? ORDER BY ruleset_id, rule_id`, repo.ID, branch)
	if err != nil || len(from) == 0 {
		return none(err)
	}
	layers := make([]prdomain.Layer, len(from))
	for i, s := range from {
		var ok bool
		if s.ruleset.Valid {
			var x Ruleset
			x, ok, err = r.RulesetByID(ctx, v, repo.ID, s.ruleset.Int64)
			layers[i] = prdomain.RulesetLayer(x.ID, x.Says)
		} else {
			var p Protection
			p, ok, err = r.ProtectionByRule(ctx, v, repo.ID, s.rule.Int64)
			layers[i] = prdomain.ProtectionLayer(p.ID, p.Pattern, p.Rule)
		}
		if err != nil {
			return none(err)
		}
		if !ok {
			return none(fmt.Errorf("%w: layer %d of %s has no source", ErrInconsistent, i+1, branch))
		}
	}
	a, err := e.ruleActor(ctx, v, repo)
	return a, layers, err
}

// ruleActor is the viewer as a branch's layers see them, as the domain's
// ruleActor. repo is as the viewer sees it.
func (e *env) ruleActor(ctx context.Context, v Viewer, repo orgproj.Repo) (prdomain.RuleActor, error) {
	slug, bot := strings.CutSuffix(string(v), orgdomain.BotSuffix)
	a := prdomain.RuleActor{Login: slug, Bot: bot, Role: repo.Permission}
	var err error
	if a.Teams, err = teamsOf(ctx, e.db, repo.Owner.ID, key(string(v))); err != nil {
		return a, err
	}
	owns, err := queryAll(ctx, e.db, scanOne[int64], `SELECT m.user_id FROM memberships m JOIN actors a ON a.id = m.user_id
		WHERE m.org_id = ? AND a.login_key = ? AND m.state = 'active' AND m.role = 'admin'`, repo.Owner.ID, key(string(v)))
	a.OrgOwner = len(owns) > 0
	return a, err
}
