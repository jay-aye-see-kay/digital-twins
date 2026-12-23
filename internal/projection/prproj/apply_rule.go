package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Branch protection rules (card 166, docs/domain-branch-protection.md): one
// per pattern of a repository, GraphQL's BranchProtectionRule. The rule's
// tables hold what the events say, and its ID is its created event's
// sequence. Which rule a branch gets is derived: the effective_rules system
// keeps it in the table of that name for every branch the module knows, and
// the view branch_protection joins the two, so SQL asks a branch for its rule
// by repository and name.

func ruleTables() []string {
	return []string{
		`CREATE TABLE branch_rules (
		-- the sequence of the event that made it
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		pattern TEXT NOT NULL,
		creator_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		created_at TEXT NOT NULL,
		-- when it last changed, its pattern by a branch's renaming included
		updated_at TEXT NOT NULL,
		-- a pull request required, and what that asks
		reviews INTEGER NOT NULL,
		approvals INTEGER NOT NULL,
		dismiss_stale INTEGER NOT NULL,
		code_owners INTEGER NOT NULL,
		last_push INTEGER NOT NULL,
		restrict_dismissals INTEGER NOT NULL,
		-- status checks required (required_checks)
		checks INTEGER NOT NULL,
		strict INTEGER NOT NULL,
		conversations INTEGER NOT NULL,
		signatures INTEGER NOT NULL,
		linear_history INTEGER NOT NULL,
		enforce_admins INTEGER NOT NULL,
		lock INTEGER NOT NULL,
		fork_syncing INTEGER NOT NULL,
		restrict_pushes INTEGER NOT NULL,
		block_creations INTEGER NOT NULL,
		force_pushes INTEGER NOT NULL,
		deletions INTEGER NOT NULL,
		UNIQUE (repo_id, pattern)
	) STRICT`,
		`CREATE TABLE required_checks (
		rule_id INTEGER NOT NULL REFERENCES branch_rules (id) ON DELETE CASCADE,
		-- the order the event named them in
		position INTEGER NOT NULL,
		context TEXT NOT NULL,
		-- the App that must report it, NULL for any
		app_id INTEGER,
		PRIMARY KEY (rule_id, position)
	) STRICT, WITHOUT ROWID`,
		// Who a rule's lists name, by ID: an actor's (a user, or an App's
		// bot) or a team's.
		`CREATE TABLE branch_rule_actors (
		rule_id INTEGER NOT NULL REFERENCES branch_rules (id) ON DELETE CASCADE,
		-- which one, by prdomain's name for it
		list TEXT NOT NULL,
		position INTEGER NOT NULL,
		actor_id INTEGER REFERENCES actors (id) ON DELETE CASCADE,
		team_id INTEGER REFERENCES teams (id) ON DELETE CASCADE,
		PRIMARY KEY (rule_id, list, position),
		CHECK ((actor_id IS NULL) <> (team_id IS NULL))
	) STRICT, WITHOUT ROWID`,
		// The rule each branch gets, for the branches that get one: those
		// there are, and those a pull request has as its base.
		`CREATE TABLE effective_rules (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		branch TEXT NOT NULL,
		rule_id INTEGER NOT NULL REFERENCES branch_rules (id) ON DELETE CASCADE,
		PRIMARY KEY (repo_id, branch)
	) STRICT, WITHOUT ROWID`,
		`CREATE VIEW branch_protection AS SELECT e.branch, r.* FROM effective_rules e JOIN branch_rules r ON r.id = e.rule_id`,
	}
}

// ruleFeature is card 166's: a repository's branch protection rules, what
// they require and who they name.
func ruleFeature() feature {
	return feature{
		Name:   "branch rules",
		Tables: ruleTables(),
		Handlers: map[eventlog.Type]handler{
			prdomain.TypeBranchProtectionRuleCreated: handle(applyRuleCreated),
			prdomain.TypeBranchProtectionRuleEdited:  handle(applyRuleEdited),
			prdomain.TypeBranchProtectionRuleDeleted: handle(applyRuleDeleted),
		},
		Bumps: ruleBumpRules(),
	}
}

// ruleBumpRules: a rule moves no pull request's updatedAt (captured for its
// review part changed, review-decision; believed for the rest of it).
func ruleBumpRules() map[eventlog.Type]rule {
	const source = "domain-pull-requests.md updatedAt: a branch protection change"
	return map[eventlog.Type]rule{
		prdomain.TypeBranchProtectionRuleCreated: none(projection.Captured, source),
		prdomain.TypeBranchProtectionRuleEdited:  none(projection.Captured, source),
		prdomain.TypeBranchProtectionRuleDeleted: none(projection.Captured, source),
	}
}

func applyRuleCreated(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.BranchProtectionRuleCreated) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	creator, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	at := projection.FormatTime(ev.At)
	return writeRule(ctx, tx, ruleRow{id: ev.Seq, repo: repoID, creator: creator, pattern: p.Pattern, created: at, updated: at}, p.Repo, p.Rule)
}

func applyRuleEdited(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.BranchProtectionRuleEdited) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	id, err := one[int64](ctx, tx, `SELECT id FROM branch_rules WHERE repo_id = ? AND pattern = ?`, repoID, p.Pattern)
	if err != nil {
		return err
	}
	creator, err := one[int64](ctx, tx, `SELECT creator_id FROM branch_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	created, err := one[string](ctx, tx, `SELECT created_at FROM branch_rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	pattern := p.Pattern
	if p.NewPattern != "" {
		pattern = p.NewPattern
	}
	// The event is the whole rule, so the row is made again: only its ID,
	// creator and when it was made stay.
	if err := execOne(ctx, tx, `DELETE FROM branch_rules WHERE id = ?`, id); err != nil {
		return err
	}
	return writeRule(ctx, tx, ruleRow{id: id, repo: repoID, creator: creator, pattern: pattern, created: created, updated: projection.FormatTime(ev.At)}, p.Repo, p.Rule)
}

func applyRuleDeleted(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p prdomain.BranchProtectionRuleDeleted) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM branch_rules WHERE repo_id = ? AND pattern = ?`, repoID, p.Pattern)
}

// ruleRow is what a rule's row has beside its settings.
type ruleRow struct {
	id, repo, creator         int64
	pattern, created, updated string
}

// writeRule writes a rule and what it lists.
func writeRule(ctx context.Context, tx *sql.Tx, row ruleRow, repo string, r prdomain.ProtectionRule) error {
	var rv prdomain.ReviewRule
	if r.Reviews != nil {
		rv = *r.Reviews
	}
	var checks prdomain.ChecksRule
	if r.Checks != nil {
		checks = *r.Checks
	}
	if err := execOne(ctx, tx, `INSERT INTO branch_rules (id, repo_id, pattern, creator_id, created_at, updated_at,
			reviews, approvals, dismiss_stale, code_owners, last_push, restrict_dismissals, checks, strict,
			conversations, signatures, linear_history, enforce_admins, lock, fork_syncing,
			restrict_pushes, block_creations, force_pushes, deletions)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, row.id, row.repo, row.pattern, row.creator, row.created, row.updated,
		b2i(r.Reviews != nil), rv.Approvals, b2i(rv.DismissStale), b2i(rv.CodeOwners), b2i(rv.LastPush), b2i(rv.Dismissers != nil),
		b2i(r.Checks != nil), b2i(checks.Strict),
		b2i(r.Conversations), b2i(r.Signatures), b2i(r.LinearHistory), b2i(r.EnforceAdmins), b2i(r.Lock), b2i(r.ForkSyncing),
		b2i(r.Pushers != nil), b2i(r.BlockCreations), b2i(r.ForcePushes), b2i(r.Deletions)); err != nil {
		return err
	}
	for i, c := range checks.Required {
		if err := execOne(ctx, tx, `INSERT INTO required_checks (rule_id, position, context, app_id) VALUES (?, ?, ?, ?)`, row.id, i, c.Context, c.AppID); err != nil {
			return err
		}
	}
	owner, _, err := orgdomain.SplitRepo(repo)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrApply, err)
	}
	for _, l := range r.ActorLists() {
		if l.Who == nil {
			continue
		}
		if err := writeRuleActors(ctx, tx, row.id, owner, l); err != nil {
			return err
		}
	}
	return nil
}

// writeRuleActors writes who one list names: users, then Apps, then teams.
func writeRuleActors(ctx context.Context, tx *sql.Tx, ruleID int64, owner string, l prdomain.NamedList) error {
	position := 0
	add := func(column string, id int64) error {
		position++
		return execOne(ctx, tx, `INSERT INTO branch_rule_actors (rule_id, list, position, `+column+`) VALUES (?, ?, ?, ?)`, ruleID, l.Name, position, id)
	}
	actors := slices.Clone(l.Who.Users)
	for _, slug := range l.Who.Apps {
		actors = append(actors, slug+orgdomain.BotSuffix)
	}
	for _, login := range actors {
		id, err := actorIDOf(ctx, tx, login)
		if err != nil {
			return err
		}
		if err := add("actor_id", id); err != nil {
			return err
		}
	}
	for _, slug := range l.Who.Teams {
		id, err := one[int64](ctx, tx, `SELECT t.id FROM teams t JOIN actors o ON o.id = t.org_id WHERE o.login_key = ? AND t.slug_key = ?`, key(owner), key(slug))
		if err != nil {
			return err
		}
		if err := add("team_id", id); err != nil {
			return err
		}
	}
	return nil
}

// renameRules moves a branch's exact-name rule to its new name
// (applyBranchRenamed). A wildcard stays: no branch is called one.
func renameRules(ctx context.Context, tx *sql.Tx, at time.Time, repoID int64, from, to string) error {
	return exec(ctx, tx, `UPDATE branch_rules SET pattern = ?, updated_at = ? WHERE repo_id = ? AND pattern = ?`, to, projection.FormatTime(at), repoID, from)
}

// ruled is a rule as the effective_rules system reads it.
type ruled struct {
	repo, id int64
	pattern  string
}

// runEffectiveRules is the effective_rules system: which rule each branch
// gets, by prdomain.EffectivePattern, the rule the domain asks too. The
// branches are those of each repository with a rule, and those its pull
// requests have, or had before a push still on its way (lag.go), as their
// base, there or not. A rule, a branch or a base can come, go or change its
// name by many events, so it is worked out again after each (brute force: the
// twin runs at test scale, and a repository without rules costs nothing).
func runEffectiveRules(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
	rules, err := queryAll(ctx, tx, func(r *sql.Rows) (ruled, error) {
		var x ruled
		return x, scanErr(r.Scan(&x.repo, &x.id, &x.pattern))
	}, `SELECT repo_id, id, pattern FROM branch_rules ORDER BY repo_id, id`)
	if err != nil {
		return err
	}
	// Deleting a rule takes its branches' rows with it, so without rules
	// there is nothing to do.
	for len(rules) > 0 {
		repo, n := rules[0].repo, 0
		for n < len(rules) && rules[n].repo == repo {
			n++
		}
		if err := writeEffectiveRules(ctx, tx, repo, rules[:n]); err != nil {
			return err
		}
		rules = rules[n:]
	}
	return nil
}

// ruledBranches is the branches of the repository in ?1 that have a rule to
// get, in SQL.
const ruledBranches = `SELECT name AS branch FROM git_branches WHERE repo_id = ?1 UNION SELECT base_branch FROM pulls WHERE repo_id = ?1
	UNION SELECT before_base_branch FROM pulls WHERE repo_id = ?1 AND before_base_branch IS NOT NULL`

// writeEffectiveRules writes the rows of a repository's branches that
// changed. rules are all the repository has, in the order they were made.
func writeEffectiveRules(ctx context.Context, tx *sql.Tx, repo int64, rules []ruled) error {
	patterns := make([]string, len(rules))
	for i, r := range rules {
		patterns[i] = r.pattern
	}
	type branch struct {
		name string
		rule int64 // the one it had, 0 for none
	}
	branches, err := queryAll(ctx, tx, func(r *sql.Rows) (branch, error) {
		var b branch
		return b, scanErr(r.Scan(&b.name, &b.rule))
	}, `SELECT b.branch, COALESCE(e.rule_id, 0) FROM (`+ruledBranches+`) b
		LEFT JOIN effective_rules e ON e.repo_id = ?1 AND e.branch = b.branch ORDER BY b.branch`, repo)
	if err != nil {
		return err
	}
	for _, b := range branches {
		var now int64
		if i := prdomain.EffectivePattern(patterns, b.name); i >= 0 {
			now = rules[i].id
		}
		switch now {
		case b.rule:
		case 0:
			err = execOne(ctx, tx, `DELETE FROM effective_rules WHERE repo_id = ? AND branch = ?`, repo, b.name)
		default:
			err = execOne(ctx, tx, `INSERT INTO effective_rules (repo_id, branch, rule_id) VALUES (?, ?, ?)
				ON CONFLICT (repo_id, branch) DO UPDATE SET rule_id = excluded.rule_id`, repo, b.name, now)
		}
		if err != nil {
			return err
		}
	}
	return exec(ctx, tx, `DELETE FROM effective_rules WHERE repo_id = ?1 AND branch NOT IN (`+ruledBranches+`)`, repo)
}

// RequiredCheck is a context a branch's rule requires; App is nil when any
// source satisfies it.
type RequiredCheck struct {
	Context string
	App     *orgproj.App
}

// BranchRule is a protection rule as GraphQL's BranchProtectionRule shows it.
// Who its lists name is RuleAllowances'. A setting the domain still refuses
// (prdomain's unbuilt) is off in every rule there is.
type BranchRule struct {
	ID, RepoID int64
	// Pattern is what it protects: a branch's name, or a wildcard.
	Pattern string
	// Creator is who made it, a person or an App's bot; an edit keeps them.
	Creator orgproj.Account
	// CreatedAt and UpdatedAt are of its first event and its latest. No API
	// has them: its webhook does.
	CreatedAt, UpdatedAt time.Time
	// Reviews is whether it requires a pull request, and the rest what that
	// asks: RestrictDismissals is whether it says who may dismiss a review.
	Reviews            bool
	RequiredApprovals  int
	DismissStale       bool
	CodeOwners         bool
	LastPush           bool
	RestrictDismissals bool
	// Checks is whether it requires status checks.
	Checks   bool
	Strict   bool
	Required []RequiredCheck
	// EnforceAdmins is whether it holds admins too.
	EnforceAdmins bool
	Conversations bool
	Signatures    bool
	LinearHistory bool
	// Lock makes the branch read-only, but for a fork's syncing with
	// ForkSyncing.
	Lock        bool
	ForkSyncing bool
	// RestrictPushes is whether it says who may push.
	RestrictPushes bool
	BlockCreations bool
	// ForcePushes and Deletions are whether it allows them to everyone who can
	// push.
	ForcePushes bool
	Deletions   bool
}

// NodeID is the rule's node ID (ids.BranchProtectionRule).
func (b BranchRule) NodeID() string { return ids.NodeInRepo(ids.BranchProtectionRule, b.RepoID, b.ID) }

// RequiresApprovingReviews is GraphQL's requiresApprovingReviews: the
// rule requires at least one approval (believed: a count of 0 asks for a pull
// request, not for a review).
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
