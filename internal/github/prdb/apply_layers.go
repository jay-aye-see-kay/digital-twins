package prdb

import (
	"context"
	"database/sql"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A branch's layers (card 225, docs/rulesets.md#how-they-combine): the protection rule that it
// gets (prdomain.EffectivePattern), and every ruleset that matches it (prdomain.Ruleset.AppliesTo),
// as prdomain.Layer. The branch_layers system keeps a row for each, with what the systems below it
// ask, for the branches that there are, and those that a pull request has as its base, or had
// before a push still on its way (lag.go), there or not. They read the strictest of a branch's
// rows from the view branch_asks, as prdomain.AsksOf works it out, and what each requires of the
// checks from branch_layer_checks. A ruleset without rules asks nothing and has no row.

func layerFeature() feature {
	return feature{tables: []string{
		`CREATE TABLE branch_layers (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		-- where it comes from: a protection rule, or a ruleset by its ID
		rule_id INTEGER REFERENCES branch_rules (id) ON DELETE CASCADE,
		ruleset_id INTEGER REFERENCES rulesets (id) ON DELETE CASCADE,
		approvals INTEGER NOT NULL,
		dismiss_stale INTEGER NOT NULL,
		code_owners INTEGER NOT NULL,
		last_push INTEGER NOT NULL,
		-- as prdomain.AsksOf reads it: a ruleset's only where it requires a check
		strict INTEGER NOT NULL,
		conversations INTEGER NOT NULL,
		signatures INTEGER NOT NULL,
		lock INTEGER NOT NULL,
		-- a ruleset's alone: nobody moves the branch
		updates INTEGER NOT NULL DEFAULT 0,
		UNIQUE (repo_id, branch, rule_id),
		UNIQUE (repo_id, branch, ruleset_id),
		CHECK ((rule_id IS NULL) <> (ruleset_id IS NULL))
	) STRICT`,
		// The protection rule that each branch gets, for those that get one.
		`CREATE VIEW branch_protection AS SELECT l.branch, r.* FROM branch_layers l JOIN branch_rules r ON r.id = l.rule_id`,
		`CREATE VIEW branch_asks AS SELECT repo_id, branch, MAX(approvals) AS approvals, MAX(dismiss_stale) AS dismiss_stale,
			MAX(code_owners) AS code_owners, MAX(last_push) AS last_push, MAX(strict) AS strict,
			MAX(conversations) AS conversations, MAX(signatures) AS signatures, MAX(lock) AS lock, MAX(updates) AS updates
		FROM branch_layers GROUP BY repo_id, branch`,
		// Every context a branch's layers require. In their order: by ruleset_id,
		// whose NULL, protection, is first in SQLite, then position.
		`CREATE VIEW branch_layer_checks AS SELECT l.repo_id, l.branch, l.rule_id, l.ruleset_id, c.position, c.context, c.app_id
		FROM branch_layers l JOIN required_checks c ON c.rule_id = l.rule_id
		UNION ALL SELECT l.repo_id, l.branch, l.rule_id, l.ruleset_id, c.position, c.context, c.app_id
		FROM branch_layers l JOIN ruleset_checks c ON c.ruleset_id = l.ruleset_id`,
		// The merge queue each layer that has one asks for, in the same order.
		`CREATE VIEW branch_layer_queues AS SELECT l.repo_id, l.branch, l.ruleset_id, s.queue_method, s.queue_grouping, s.queue_max_build, s.queue_min_merge, s.queue_min_merge_wait, s.queue_max_merge, s.queue_check_timeout
		FROM branch_layers l JOIN branch_rules s ON s.id = l.rule_id WHERE s.queue_method IS NOT NULL
		UNION ALL SELECT l.repo_id, l.branch, l.ruleset_id, s.queue_method, s.queue_grouping, s.queue_max_build, s.queue_min_merge, s.queue_min_merge_wait, s.queue_max_merge, s.queue_check_timeout
		FROM branch_layers l JOIN rulesets s ON s.id = l.ruleset_id WHERE s.queue_method IS NOT NULL`,
	}}
}

// The branches of the repository in ?1, as SQL.
const (
	// layeredBranches are all that can have a layer.
	layeredBranches = `SELECT name AS branch FROM git_branches WHERE repo_id = ?1 UNION SELECT base_branch FROM pulls WHERE repo_id = ?1
		UNION SELECT before_base_branch FROM pulls WHERE repo_id = ?1 AND before_base_branch IS NOT NULL`
	// touchedBranches are those that the write has made, moved, renamed or deleted
	// (apply_latest_push.go), and goneBranches those of them that can have none.
	touchedBranches = `SELECT substr(name, 1 + length('refs/heads/')) AS branch FROM touched_refs WHERE repo_id = ?1 AND name GLOB 'refs/heads/*'`
	goneBranches    = `SELECT branch FROM (` + touchedBranches + `) t WHERE NOT EXISTS (SELECT 1 FROM git_branches WHERE repo_id = ?1 AND name = t.branch)
		AND NOT EXISTS (SELECT 1 FROM pulls WHERE repo_id = ?1 AND base_branch = t.branch)
		AND NOT EXISTS (SELECT 1 FROM pulls WHERE repo_id = ?1 AND before_base_branch = t.branch)`
)

// runBranchLayers is the branch_layers system. It looks at every branch where a rule, a ruleset or
// the default branch changes, and else at those that the write touched: a pull request's new base
// is there already. An edited rule or ruleset is written anew (applyRuleEdited,
// applyRulesetEdited), which takes its rows with it, so a row that is there says what its source
// says. The rows of a branch that is gone go with it, or, where a pull request names it still,
// stay: nobody asks for the layers of a name that nothing has.
func runBranchLayers(tx statedb.Tx, w write.Write, everywhere bool) {
	branches, repos := touchedBranches+` EXCEPT `+goneBranches, `repo_id IN (SELECT repo_id FROM touched_refs)`
	if _, ok := layerScope(w); ok || everywhere {
		branches, repos = layeredBranches, `TRUE`
	}
	for _, repo := range statedb.All(tx.DB, statedb.Column[int64], `SELECT repo_id FROM branch_rules WHERE `+repos+` UNION SELECT repo_id FROM rulesets WHERE `+repos+` ORDER BY repo_id`) {
		rules := statedb.All(tx.DB, func(r *sql.Rows) (x ruled, err error) { return x, r.Scan(&x.id, &x.pattern) }, `SELECT id, pattern FROM branch_rules WHERE repo_id = ? ORDER BY id`, repo)
		rulesets := layerRulesets(tx, repo)
		main := statedb.One[string](tx.DB, `SELECT default_branch FROM repos WHERE id = ?`, repo)
		for _, b := range layersNow(tx, repo, branches) {
			rule, sets := int64(0), []int64{}
			if i := effectiveRule(rules, b.name); i >= 0 {
				rule = rules[i].id
			}
			for _, x := range rulesets {
				if x.says.AppliesTo(main, gitmodel.HeadsPrefix+b.name) {
					sets = append(sets, x.id)
				}
			}
			b.write(tx, repo, rule, sets)
		}
		tx.ExecAll(`DELETE FROM branch_layers WHERE repo_id = ?1 AND branch IN (`+goneBranches+`)`, repo)
	}
}

// ruled is a protection rule and what it matches.
type ruled struct {
	id      int64
	pattern string
}

// layerRuleset is an active ruleset with rules, and where it applies.
type layerRuleset struct {
	id   int64
	says prdomain.Ruleset // only what says where
}

func layerRulesets(tx statedb.Tx, repo int64) []layerRuleset {
	out := statedb.All(tx.DB, func(r *sql.Rows) (x layerRuleset, err error) {
		return x, r.Scan(&x.id, &x.says.Target, &x.says.Enforcement)
	}, `SELECT id, target, enforcement FROM rulesets WHERE repo_id = ? AND enforcement = 'active'
		AND (pull_request OR checks OR deletion OR non_fast_forward OR linear_history OR signatures OR creation OR updates OR queue_method IS NOT NULL)
		ORDER BY id`, repo)
	for i, x := range out {
		out[i].says.Include = statedb.Must(conditionsOf(tx.Context(), tx, x.id, false))
		out[i].says.Exclude = statedb.Must(conditionsOf(tx.Context(), tx, x.id, true))
	}
	return out
}

// layeredBranch is a branch and the sources whose rows it has: a rule, 0 for none, and rulesets.
type layeredBranch struct {
	name     string
	rule     int64
	rulesets []int64
}

// layersNow are these branches of a repository as the rows have them, by name.
func layersNow(tx statedb.Tx, repo int64, branches string) []layeredBranch {
	var out []layeredBranch
	statedb.All(tx.DB, func(r *sql.Rows) (none struct{}, err error) {
		var name string
		var rule, ruleset sql.NullInt64
		if err := r.Scan(&name, &rule, &ruleset); err != nil {
			return none, err
		}
		if len(out) == 0 || out[len(out)-1].name != name {
			out = append(out, layeredBranch{name: name})
		}
		b := &out[len(out)-1]
		if rule.Valid {
			b.rule = rule.Int64
		}
		if ruleset.Valid {
			b.rulesets = append(b.rulesets, ruleset.Int64)
		}
		return none, nil
	}, `SELECT b.branch, l.rule_id, l.ruleset_id FROM (`+branches+`) b LEFT JOIN branch_layers l ON l.repo_id = ?1 AND l.branch = b.branch ORDER BY b.branch, l.ruleset_id`, repo)
	return out
}

// write writes the branch's rows that aren't there of the sources that it has now, and takes the
// others away.
func (b layeredBranch) write(tx statedb.Tx, repo, rule int64, rulesets []int64) {
	if b.rule != rule {
		tx.ExecAll(`DELETE FROM branch_layers WHERE repo_id = ? AND branch = ? AND rule_id IS NOT NULL`, repo, b.name)
		tx.ExecAll(`INSERT INTO branch_layers (repo_id, branch, rule_id, approvals, dismiss_stale, code_owners, last_push, strict, conversations, signatures, lock)
			SELECT repo_id, ?1, id, approvals, dismiss_stale, code_owners, last_push, strict, conversations, signatures, lock FROM branch_rules WHERE id = ?2`, b.name, rule)
	}
	for _, id := range b.rulesets {
		if !slices.Contains(rulesets, id) {
			tx.Exec(`DELETE FROM branch_layers WHERE repo_id = ? AND branch = ? AND ruleset_id = ?`, repo, b.name, id)
		}
	}
	for _, id := range rulesets {
		if !slices.Contains(b.rulesets, id) {
			tx.Exec(`INSERT INTO branch_layers (repo_id, branch, ruleset_id, approvals, dismiss_stale, code_owners, last_push, strict, conversations, signatures, lock, updates)
				SELECT repo_id, ?1, id, approvals, dismiss_stale, code_owners, last_push,
					strict AND EXISTS (SELECT 1 FROM ruleset_checks c WHERE c.ruleset_id = s.id), conversations, signatures, 0, updates
				FROM rulesets s WHERE id = ?2`, b.name, id)
		}
	}
}

// conditionsOf are the patterns a ruleset includes, or those it excludes, in
// their order.
func conditionsOf(ctx context.Context, q statedb.Querier, id int64, exclude bool) ([]string, error) {
	return queryAll(ctx, q, statedb.Column[string], `SELECT pattern FROM ruleset_conditions WHERE ruleset_id = ? AND exclude = ? ORDER BY position`, id, b2i(exclude))
}
