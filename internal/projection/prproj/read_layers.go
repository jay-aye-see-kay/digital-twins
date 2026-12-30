package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// LayersFor is a branch's layers, protection's first, and the viewer as each is
// asked about them (prdomain.WhoPasses), as a check asks when they merge or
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
	layers, err := layersOf(ctx, e.db, repo.ID, repo.DefaultBranch, branch)
	if err != nil || len(layers) == 0 {
		return none(err)
	}
	a, err := e.ruleActor(ctx, v, repo)
	return a, layers, err
}

// layersOf is what holds a branch of a repository, there or not: its protection rule, then its
// rulesets by ID. It is asked of the rules themselves, as branch_layers has only the branches
// that are there.
func layersOf(ctx context.Context, q projection.Querier, repo int64, defaultBranch, branch string) ([]prdomain.Layer, error) {
	rules, err := queryAll(ctx, q, func(r *sql.Rows) (ruled, error) {
		x := ruled{repo: repo}
		return x, scanErr(r.Scan(&x.id, &x.pattern))
	}, `SELECT id, pattern FROM branch_rules WHERE repo_id = ? ORDER BY id`, repo)
	if err != nil {
		return nil, err
	}
	var out []prdomain.Layer
	if i := effectiveRule(rules, branch); i >= 0 {
		p, ok, err := protectionOf(ctx, q, repo, `branch_rules WHERE repo_id = ? AND id = ?`, rules[i].id)
		if err != nil || !ok {
			return nil, fmt.Errorf("the rule %q of %s: %w", rules[i].pattern, branch, err)
		}
		out = append(out, prdomain.ProtectionLayer(p.ID, p.Pattern, p.Rule))
	}
	rulesets, err := rulesetLayers(ctx, q, repo, defaultBranch, gitmodel.HeadsPrefix+branch)
	return append(out, rulesets...), err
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
func rulesetLayers(ctx context.Context, q projection.Querier, repo int64, defaultBranch, ref string) ([]prdomain.Layer, error) {
	all, err := rulesetsOf(ctx, q, `repo_id = ?`, repo)
	var out []prdomain.Layer
	for _, x := range all {
		if x.Says.Holds(defaultBranch, ref) {
			out = append(out, prdomain.RulesetLayer(x.ID, x.Says))
		}
	}
	return out, err
}

// ruleActor is the viewer as a branch's layers see them. repo is as the viewer sees it.
func (e *env) ruleActor(ctx context.Context, v Viewer, repo orgproj.Repo) (prdomain.RuleActor, error) {
	return ruleActorOf(ctx, e.db, string(v), repo.Permission, repo.Owner.ID)
}

// ruleActorOf is somebody with a role on a repository, of this owner, as its rules see them.
func ruleActorOf(ctx context.Context, q projection.Querier, login string, role orgdomain.Permission, owner int64) (prdomain.RuleActor, error) {
	slug, bot := strings.CutSuffix(login, orgdomain.BotSuffix)
	a := prdomain.RuleActor{Login: slug, Bot: bot, Role: role}
	var err error
	if a.Teams, err = teamsOf(ctx, q, owner, key(login)); err != nil {
		return a, err
	}
	owns, err := queryAll(ctx, q, scanOne[int64], `SELECT m.user_id FROM memberships m JOIN actors a ON a.id = m.user_id
		WHERE m.org_id = ? AND a.login_key = ? AND m.state = 'active' AND m.role = 'admin'`, owner, key(login))
	a.OrgOwner = len(owns) > 0
	return a, err
}
