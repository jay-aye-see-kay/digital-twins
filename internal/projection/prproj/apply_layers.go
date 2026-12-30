package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// A branch's layers (card 225, docs/rulesets.md#how-they-combine): its
// effective protection rule, and every ruleset that matches it, as
// prdomain.Layer. The branch_layers system keeps a row for each, for the branches
// effective_rules knows (ruledBranches), with what the systems below it ask. They read the
// strictest of a branch's rows from the view branch_asks, as prdomain.AsksOf
// works it out, and what each requires of the checks from branch_layer_checks.
// A ruleset without rules asks nothing and has no row.

func layerFeature() feature {
	return feature{Name: "branch layers", Tables: []string{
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
		checks INTEGER NOT NULL,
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
		`CREATE VIEW branch_asks AS SELECT repo_id, branch, MAX(approvals) AS approvals, MAX(dismiss_stale) AS dismiss_stale,
			MAX(code_owners) AS code_owners, MAX(last_push) AS last_push, MAX(checks) AS checks, MAX(strict) AS strict,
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

// runBranchLayers is the branch_layers system. An edited rule or ruleset is
// written anew (applyRuleEdited, applyRulesetEdited), which takes its rows with
// it, so a row that is there is right. It runs for the organisation domain's
// events too: a new default branch is one a ruleset may match.
func runBranchLayers(ctx context.Context, tx projection.Tx, _ eventlog.Event) error {
	if err := exec(ctx, tx, `DELETE FROM branch_layers WHERE rule_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM effective_rules e
		WHERE e.repo_id = branch_layers.repo_id AND e.branch = branch_layers.branch AND e.rule_id = branch_layers.rule_id)`); err != nil {
		return err
	}
	if err := exec(ctx, tx, `INSERT INTO branch_layers (repo_id, branch, rule_id, approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock)
		SELECT bp.repo_id, bp.branch, bp.id, bp.approvals, bp.dismiss_stale, bp.code_owners, bp.last_push, bp.checks, bp.strict, bp.conversations, bp.signatures, bp.lock
		FROM branch_protection bp WHERE NOT EXISTS (SELECT 1 FROM branch_layers l WHERE l.repo_id = bp.repo_id AND l.branch = bp.branch AND l.rule_id = bp.id)
		ORDER BY bp.repo_id, bp.branch`); err != nil {
		return err
	}
	return writeRulesetLayers(ctx, tx)
}

// layerRuleset is an active ruleset with rules, as the system reads it.
type layerRuleset struct {
	id, repo      int64
	defaultBranch string
	says          prdomain.Ruleset // only what says where it applies
}

// writeRulesetLayers writes the rows of the rulesets with rules that have begun
// to match a branch, and takes away those that match no more. Which they match
// is prdomain.Ruleset.AppliesTo's to say, as for the domain's layers.
func writeRulesetLayers(ctx context.Context, tx projection.Tx) error {
	rulesets, err := queryAll(ctx, tx, func(r *sql.Rows) (layerRuleset, error) {
		var x layerRuleset
		return x, scanErr(r.Scan(&x.id, &x.repo, &x.defaultBranch, &x.says.Target, &x.says.Enforcement))
	}, `SELECT s.id, s.repo_id, r.default_branch, s.target, s.enforcement FROM rulesets s JOIN repos r ON r.id = s.repo_id
		WHERE s.enforcement = 'active' AND (s.pull_request OR s.checks OR s.deletion OR s.non_fast_forward OR s.linear_history OR s.signatures OR s.creation OR s.updates OR s.queue_method IS NOT NULL)
		ORDER BY s.id`)
	if err != nil {
		return err
	}
	for _, x := range rulesets {
		if x.says.Include, err = conditionsOf(ctx, tx, x.id, false); err != nil {
			return err
		}
		if x.says.Exclude, err = conditionsOf(ctx, tx, x.id, true); err != nil {
			return err
		}
		if err := x.write(ctx, tx); err != nil {
			return err
		}
	}
	return nil
}

// write is writeRulesetLayers for one.
func (x layerRuleset) write(ctx context.Context, tx projection.Tx) error {
	type branch struct {
		name string
		had  bool
	}
	branches, err := queryAll(ctx, tx, func(r *sql.Rows) (branch, error) {
		var b branch
		return b, scanErr(r.Scan(&b.name, &b.had))
	}, `SELECT b.branch, l.branch IS NOT NULL FROM (`+ruledBranches+`) b
		LEFT JOIN branch_layers l ON l.repo_id = ?1 AND l.branch = b.branch AND l.ruleset_id = ?2 ORDER BY b.branch`, x.repo, x.id)
	if err != nil {
		return err
	}
	for _, b := range branches {
		switch now := x.says.AppliesTo(x.defaultBranch, gitmodel.HeadsPrefix+b.name); {
		case now == b.had:
		case !now:
			err = execOne(ctx, tx, `DELETE FROM branch_layers WHERE repo_id = ? AND branch = ? AND ruleset_id = ?`, x.repo, b.name, x.id)
		default:
			err = execOne(ctx, tx, `INSERT INTO branch_layers (repo_id, branch, ruleset_id, approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock, updates)
				SELECT repo_id, ?1, id, approvals, dismiss_stale, code_owners, last_push, checks,
					strict AND EXISTS (SELECT 1 FROM ruleset_checks c WHERE c.ruleset_id = s.id), conversations, signatures, 0, updates
				FROM rulesets s WHERE id = ?2`, b.name, x.id)
		}
		if err != nil {
			return err
		}
	}
	return exec(ctx, tx, `DELETE FROM branch_layers WHERE ruleset_id = ?2 AND branch NOT IN (`+ruledBranches+`)`, x.repo, x.id)
}

// conditionsOf are the patterns a ruleset includes, or those it excludes, in
// their order.
func conditionsOf(ctx context.Context, q projection.Querier, id int64, exclude bool) ([]string, error) {
	return queryAll(ctx, q, scanOne[string], `SELECT pattern FROM ruleset_conditions WHERE ruleset_id = ? AND exclude = ? ORDER BY position`, id, b2i(exclude))
}
