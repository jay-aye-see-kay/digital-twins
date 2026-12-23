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
	rules, err := queryAll(ctx, e.db, func(rows *sql.Rows) (sql.NullInt64, error) {
		var id sql.NullInt64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT rule_id FROM branch_layers WHERE repo_id = ? AND branch = ? ORDER BY ruleset_id, rule_id`, repo.ID, branch)
	if err != nil || len(rules) == 0 {
		return none(err)
	}
	layers := make([]prdomain.Layer, len(rules))
	for i, id := range rules {
		p, ok, err := r.ProtectionByRule(ctx, v, repo.ID, id.Int64)
		if err != nil {
			return none(err)
		}
		if !ok { // a ruleset's, which nothing makes yet
			return none(fmt.Errorf("%w: layer %d of %s has no protection rule", ErrInconsistent, i+1, branch))
		}
		layers[i] = prdomain.ProtectionLayer(p.ID, p.Pattern, p.Rule)
	}
	slug, bot := strings.CutSuffix(string(v), orgdomain.BotSuffix)
	a := prdomain.RuleActor{Login: slug, Bot: bot, Role: repo.Permission}
	a.Teams, err = teamsOf(ctx, e.db, repo.Owner.ID, key(string(v)))
	return a, layers, err
}
