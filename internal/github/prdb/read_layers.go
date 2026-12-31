package prdb

import (
	"context"
	"database/sql"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// LayersFor is a branch's layers, protection's first, and the viewer as each is
// asked about them (prdomain.WhoPasses), as a check asks when they merge or
// commit; no layers when nothing holds the branch. repo is as the viewer sees
// it.
func (r *Reader) LayersFor(ctx context.Context, v Viewer, repo orgdb.Repo, branch string) (prdomain.RuleActor, []prdomain.Layer, error) {
	none := func(err error) (prdomain.RuleActor, []prdomain.Layer, error) { return prdomain.RuleActor{}, nil, err }
	e := r.env(ctx, v)
	if _, err := e.repo(ctx, repo.ID); err != nil {
		return none(err)
	}
	layers := layersOf(e.db, repo.ID, repo.DefaultBranch, branch)
	if len(layers) == 0 {
		return none(nil)
	}
	return e.ruleActor(ctx, v, repo), layers, nil
}

// layersOf is what holds a branch of a repository, there or not: its protection rule, then its
// rulesets by ID. It is asked of the rules themselves, as branch_layers has only the branches
// that are there.
func layersOf(q statedb.DB, repo int64, defaultBranch, branch string) []prdomain.Layer {
	rules := statedb.All(q, func(r *sql.Rows) (ruled, error) {
		var x ruled
		return x, r.Scan(&x.id, &x.pattern)
	}, `SELECT id, pattern FROM branch_rules WHERE repo_id = ? ORDER BY id`, repo)
	var out []prdomain.Layer
	if i := effectiveRule(rules, branch); i >= 0 {
		p, _ := protectionOf(q, repo, `branch_rules WHERE repo_id = ? AND id = ?`, rules[i].id)
		out = append(out, prdomain.ProtectionLayer(p.ID, p.Pattern, p.Rule))
	}
	rulesets := rulesetLayers(q, repo, defaultBranch, gitmodel.HeadsPrefix+branch)
	return append(out, rulesets...)
}

// effectiveRule is which of a repository's rules, in the order they were made, a branch gets,
// -1 for none.
func effectiveRule(rules []ruled, branch string) int {
	patterns := make([]string, len(rules))
	for i, r := range rules {
		patterns[i] = r.pattern
	}
	return prdomain.EffectivePattern(patterns, branch)
}

// rulesetLayers are the layers that rulesets make of a branch or a tag, named in
// full, there or not: all that a tag has.
func rulesetLayers(q statedb.DB, repo int64, defaultBranch, ref string) []prdomain.Layer {
	all := rulesetsOf(q, `repo_id = ?`, repo)
	var out []prdomain.Layer
	for _, x := range all {
		if x.Says.Holds(defaultBranch, ref) {
			out = append(out, prdomain.RulesetLayer(x.ID, x.Says))
		}
	}
	return out
}

// ruleActor is the viewer as a branch's layers see them. repo is as the viewer sees it.
func (e *env) ruleActor(ctx context.Context, v Viewer, repo orgdb.Repo) prdomain.RuleActor {
	return ruleActorOf(e.db, string(v), repo.Permission, repo.Owner.ID)
}

// ruleActorOf is somebody with a role on a repository, of this owner, as its rules see them.
func ruleActorOf(q statedb.DB, login string, role orgdomain.Permission, owner int64) prdomain.RuleActor {
	slug, bot := strings.CutSuffix(login, orgdomain.BotSuffix)
	a := prdomain.RuleActor{Login: slug, Bot: bot, Role: role}
	a.Teams = teamsOf(q, owner, key(login))
	owns := statedb.All(q, statedb.Column[int64], `SELECT m.user_id FROM memberships m JOIN actors a ON a.id = m.user_id
		WHERE m.org_id = ? AND a.login_key = ? AND m.state = 'active' AND m.role = 'admin'`, owner, key(login))
	a.OrgOwner = len(owns) > 0
	return a
}
