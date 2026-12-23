package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// A branch's layers (card 225, docs/rulesets.md#how-they-combine): its
// effective protection rule, and every ruleset that matches it, as
// prdomain.Layer. The branch_layers system keeps a row for each, for the branches
// effective_rules knows, with what the systems below it ask. They read the
// strictest of a branch's rows from the view branch_asks, as prdomain.AsksOf
// works it out, and what each requires of the checks from branch_layer_checks.
// No ruleset has a
// row yet: one with rules is refused, and one without asks nothing.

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
		UNIQUE (repo_id, branch, rule_id),
		UNIQUE (repo_id, branch, ruleset_id),
		CHECK ((rule_id IS NULL) <> (ruleset_id IS NULL))
	) STRICT`,
		`CREATE VIEW branch_asks AS SELECT repo_id, branch, MAX(approvals) AS approvals, MAX(dismiss_stale) AS dismiss_stale,
			MAX(code_owners) AS code_owners, MAX(last_push) AS last_push, MAX(checks) AS checks, MAX(strict) AS strict,
			MAX(conversations) AS conversations, MAX(signatures) AS signatures, MAX(lock) AS lock
		FROM branch_layers GROUP BY repo_id, branch`,
		// Every context a branch's layers require. In their order: by ruleset_id,
		// whose NULL, protection, is first in SQLite, then position.
		`CREATE VIEW branch_layer_checks AS SELECT l.repo_id, l.branch, l.rule_id, l.ruleset_id, c.position, c.context, c.app_id
		FROM branch_layers l JOIN required_checks c ON c.rule_id = l.rule_id`,
	}}
}

// runBranchLayers is the branch_layers system. An edited rule is written anew
// (applyRuleEdited), which takes its rows with it, so a row that is there is
// right.
func runBranchLayers(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
	if err := exec(ctx, tx, `DELETE FROM branch_layers WHERE rule_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM effective_rules e
		WHERE e.repo_id = branch_layers.repo_id AND e.branch = branch_layers.branch AND e.rule_id = branch_layers.rule_id)`); err != nil {
		return err
	}
	return exec(ctx, tx, `INSERT INTO branch_layers (repo_id, branch, rule_id, approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock)
		SELECT bp.repo_id, bp.branch, bp.id, bp.approvals, bp.dismiss_stale, bp.code_owners, bp.last_push, bp.checks, bp.strict, bp.conversations, bp.signatures, bp.lock
		FROM branch_protection bp WHERE NOT EXISTS (SELECT 1 FROM branch_layers l WHERE l.repo_id = bp.repo_id AND l.branch = bp.branch AND l.rule_id = bp.id)
		ORDER BY bp.repo_id, bp.branch`)
}
