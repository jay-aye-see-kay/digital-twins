package prproj

import (
	"context"
	"database/sql"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Card 144: a branch's rule. review_rule_set (review_rules) and
// branch_checks_rule_set (checks_rules, required_checks) are one rule,
// GraphQL's BranchProtectionRule, which exists while either part does.
// branch_rules keeps its identity: the database ID is the sequence of the
// first event that gave the branch a rule. The ID survives clearing a
// part only if the other part remains (believed: GitHub keeps a rule's ID
// while it exists).

func ruleTables() []string {
	return []string{
		`CREATE TABLE branch_rules (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		-- the sequence of the first event that gave the branch a rule
		id INTEGER NOT NULL,
		PRIMARY KEY (repo_id, branch)
	) STRICT, WITHOUT ROWID`,
		// What a branch requires of statuses and check runs.
		`CREATE TABLE checks_rules (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		strict INTEGER NOT NULL,
		PRIMARY KEY (repo_id, branch)
	) STRICT, WITHOUT ROWID`,
		`CREATE TABLE required_checks (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		-- the order the event named them in
		position INTEGER NOT NULL,
		context TEXT NOT NULL,
		-- the App that must report it, NULL for any
		app_id INTEGER,
		PRIMARY KEY (repo_id, branch, position)
	) STRICT, WITHOUT ROWID`,
	}
}

// ruleExists is an SQL condition: the branch (repo_id, branch columns
// named by the caller) has a rule, a review rule or a checks rule.
func ruleExists(repoCol, branchCol string) string {
	return `(EXISTS (SELECT 1 FROM review_rules rr WHERE rr.repo_id = ` + repoCol + ` AND rr.branch = ` + branchCol + `)
		OR EXISTS (SELECT 1 FROM checks_rules cr WHERE cr.repo_id = ` + repoCol + ` AND cr.branch = ` + branchCol + `))`
}

// noteRule gives a branch its rule's identity, if it has none yet.
func noteRule(ctx context.Context, tx *sql.Tx, ev eventlog.Event, repoID int64, branch string) error {
	return exec(ctx, tx, `INSERT INTO branch_rules (repo_id, branch, id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, repoID, branch, ev.Seq)
}

func applyBranchChecksRuleSet(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.BranchChecksRuleSet) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM required_checks WHERE repo_id = ? AND branch = ?`, repoID, p.Branch); err != nil {
		return err
	}
	if len(p.Checks) == 0 && !p.Strict {
		if err := exec(ctx, tx, `DELETE FROM checks_rules WHERE repo_id = ? AND branch = ?`, repoID, p.Branch); err != nil {
			return err
		}
		return exec(ctx, tx, `DELETE FROM branch_rules WHERE repo_id = ? AND branch = ? AND NOT `+
			ruleExists("branch_rules.repo_id", "branch_rules.branch"), repoID, p.Branch)
	}
	if err := noteRule(ctx, tx, ev, repoID, p.Branch); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO checks_rules (repo_id, branch, strict) VALUES (?, ?, ?)
		ON CONFLICT (repo_id, branch) DO UPDATE SET strict = excluded.strict`, repoID, p.Branch, b2i(p.Strict)); err != nil {
		return err
	}
	for i, c := range p.Checks {
		if err := execOne(ctx, tx, `INSERT INTO required_checks (repo_id, branch, position, context, app_id) VALUES (?, ?, ?, ?, ?)`,
			repoID, p.Branch, i, c.Context, c.AppID); err != nil {
			return err
		}
	}
	return nil
}

// renameRules moves a branch's rule to its new name (applyBranchRenamed).
func renameRules(ctx context.Context, tx *sql.Tx, repoID int64, from, to string) error {
	for _, table := range []string{"review_rules", "branch_rules", "checks_rules", "required_checks"} {
		if err := exec(ctx, tx, `UPDATE `+table+` SET branch = ? WHERE repo_id = ? AND branch = ?`, to, repoID, from); err != nil {
			return err
		}
	}
	return nil
}

// ruleFeature is card 144's: a branch's required checks, and the identity its
// rule has. What it requires of reviews is with the repository (repoTables).
func ruleFeature() feature {
	return feature{
		Name:   "branch rules",
		Tables: ruleTables(),
		Handlers: map[eventlog.Type]handler{
			prdomain.TypeBranchChecksRuleSet: handle(applyBranchChecksRuleSet),
		},
		Bumps: ruleBumpRules(),
	}
}

// ruleBumpRules: a rule moves no pull request's updatedAt, as a review rule
// doesn't (captured for review_rule_set; believed for checks).
func ruleBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeBranchChecksRuleSet: none(projection.Believed, "domain-checks.md: a branch protection change, as review_rule_set"),
	}
}

// RequiredCheck is a context a branch's rule requires; App is nil when any
// source satisfies it.
type RequiredCheck struct {
	Context string
	App     *orgproj.App
}

// BranchRule is a branch's rule as GraphQL's BranchProtectionRule shows it:
// its review part (review_rule_set) and its checks part
// (branch_checks_rule_set), either of which may be absent.
type BranchRule struct {
	ID, RepoID int64
	// Branch is the branch it protects: GitHub's pattern, which in the
	// twin is always one branch's name.
	Branch string
	// Reviews is whether review_rule_set set the review part.
	Reviews           bool
	RequiredApprovals int
	DismissStale      bool
	// Checks is whether branch_checks_rule_set set the checks part.
	Checks   bool
	Strict   bool
	Required []RequiredCheck
}

// NodeID is the rule's node ID (ids.BranchProtectionRule).
func (b BranchRule) NodeID() string { return ids.NodeInRepo(ids.BranchProtectionRule, b.RepoID, b.ID) }

// RequiresApprovingReviews is GraphQL's requiresApprovingReviews: the
// review part requires at least one approval (believed: a count of 0 keeps
// only the dismissal of stale approvals).
func (b BranchRule) RequiresApprovingReviews() bool { return b.Reviews && b.RequiredApprovals > 0 }

// Contexts are the required contexts' names, in the rule's order.
func (b BranchRule) Contexts() []string {
	out := make([]string, len(b.Required))
	for i, c := range b.Required {
		out[i] = c.Context
	}
	return out
}

// RequiresStatus says whether the rule requires a status of this context by
// this creator (believed, docs/domain-checks.md "isRequired"): a context
// the rule names, compared ignoring case as statuses' contexts are, and if
// the rule names an App, a status its bot posted.
func (b BranchRule) RequiresStatus(st Status) bool {
	for _, c := range b.Required {
		if !strings.EqualFold(c.Context, st.Context) {
			continue
		}
		if c.App == nil || (st.Creator.Kind == orgproj.KindBot && strings.EqualFold(st.Creator.Login, c.App.Slug+orgdomain.BotSuffix)) {
			return true
		}
	}
	return false
}

// RequiresRun says whether the rule requires a check run of this name by
// this App (believed): a context the rule names, exactly, and if the rule
// names an App, the run's App.
func (b BranchRule) RequiresRun(run CheckRun) bool {
	for _, c := range b.Required {
		if c.Context == run.Name && (c.App == nil || c.App.ID == run.App.ID) {
			return true
		}
	}
	return false
}
