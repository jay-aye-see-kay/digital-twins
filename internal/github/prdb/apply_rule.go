package prdb

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Branch protection rules (card 166, docs/domain-branch-protection.md): one
// per pattern of a repository, GraphQL's BranchProtectionRule. The rule's
// tables hold what the writes say, and its ID is its created write's
// sequence. Which rule a branch gets is derived, as one of its layers (apply_layers.go), and
// the view branch_protection has it by repository and name.

const branchRulesTable = `CREATE TABLE branch_rules (
		-- the sequence of the write that made it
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
		-- its merge queue, NULL for none, and the queue's other parameters
		queue_method TEXT,
		queue_grouping TEXT NOT NULL,
		queue_max_build INTEGER NOT NULL,
		queue_min_merge INTEGER NOT NULL,
		queue_min_merge_wait INTEGER NOT NULL,
		queue_max_merge INTEGER NOT NULL,
		queue_check_timeout INTEGER NOT NULL,
		UNIQUE (repo_id, pattern)
	) STRICT`

func ruleTables() []string {
	return []string{
		branchRulesTable,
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
	}
}

// ruleFeature is card 166's: a repository's branch protection rules, what
// they require and who they name.
func ruleFeature() feature {
	const source = "domain-pull-requests.md updatedAt: a branch protection change"
	return feature{
		tables: ruleTables(),
		// What they bump: a rule moves no pull request's updatedAt (captured for its review part
		// changed, review-decision; believed for the rest of it).
		writes: []change{
			{statedb.Checked(checkRuleCreated, applyRuleCreated), none(statedb.Captured, source)},
			{statedb.Checked(checkRuleEdited, applyRuleEdited), none(statedb.Captured, source)},
			{statedb.Checked(checkRuleDeleted, applyRuleDeleted), none(statedb.Captured, source)},
		},
	}
}

func applyRuleCreated(tx statedb.Tx, w write.Write, p prdomain.BranchProtectionRuleCreated) {
	repoID := repoIDOf(tx, p.Repo)
	creator := actorIDOf(tx, w.Actor)
	at := statedb.FormatTime(w.At)
	writeRule(tx, ruleRow{id: w.Seq, repo: repoID, creator: creator, pattern: p.Pattern, created: at, updated: at}, p.Repo, p.Rule)
}

func applyRuleEdited(tx statedb.Tx, w write.Write, p prdomain.BranchProtectionRuleEdited) {
	repoID := repoIDOf(tx, p.Repo)
	id := statedb.One[int64](tx.DB, `SELECT id FROM branch_rules WHERE repo_id = ? AND pattern = ?`, repoID, p.Pattern)
	creator := statedb.One[int64](tx.DB, `SELECT creator_id FROM branch_rules WHERE id = ?`, id)
	created := statedb.One[string](tx.DB, `SELECT created_at FROM branch_rules WHERE id = ?`, id)
	pattern := p.Pattern
	if p.NewPattern != "" {
		pattern = p.NewPattern
	}
	// The write is the whole rule, so the row is made again: only its ID,
	// creator and when it was made stay.
	tx.Exec(`DELETE FROM branch_rules WHERE id = ?`, id)
	writeRule(tx, ruleRow{id: id, repo: repoID, creator: creator, pattern: pattern, created: created, updated: statedb.FormatTime(w.At)}, p.Repo, p.Rule)
}

func applyRuleDeleted(tx statedb.Tx, _ write.Write, p prdomain.BranchProtectionRuleDeleted) {
	repoID := repoIDOf(tx, p.Repo)
	tx.Exec(`DELETE FROM branch_rules WHERE repo_id = ? AND pattern = ?`, repoID, p.Pattern)
}

// ruleRow is what a rule's row has beside its settings.
type ruleRow struct {
	id, repo, creator         int64
	pattern, created, updated string
}

// writeRule writes a rule, as GitHub keeps it, and what it lists.
func writeRule(tx statedb.Tx, row ruleRow, repo string, r prdomain.ProtectionRule) {
	r = r.Kept()
	var rv prdomain.ReviewRule
	if r.Reviews != nil {
		rv = *r.Reviews
	}
	var checks prdomain.ChecksRule
	if r.Checks != nil {
		checks = *r.Checks
	}
	queue := orZero(r.MergeQueue)
	tx.Exec(`INSERT INTO branch_rules (id, repo_id, pattern, creator_id, created_at, updated_at,
			reviews, approvals, dismiss_stale, code_owners, last_push, restrict_dismissals, checks, strict,
			conversations, signatures, linear_history, enforce_admins, lock, fork_syncing,
			restrict_pushes, block_creations, force_pushes, deletions,
			queue_method, queue_grouping, queue_max_build, queue_min_merge, queue_min_merge_wait, queue_max_merge, queue_check_timeout)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, row.id, row.repo, row.pattern, row.creator, row.created, row.updated,
		b2i(r.Reviews != nil), rv.Approvals, b2i(rv.DismissStale), b2i(rv.CodeOwners), b2i(rv.LastPush), b2i(rv.Dismissers != nil),
		b2i(r.Checks != nil), b2i(checks.Strict),
		b2i(r.Conversations), b2i(r.Signatures), b2i(r.LinearHistory), b2i(r.EnforceAdmins), b2i(r.Lock), b2i(r.ForkSyncing),
		b2i(r.Pushers != nil), b2i(r.BlockCreations), b2i(r.ForcePushes), b2i(r.Deletions),
		null(string(queue.Method)), string(queue.Grouping), queue.MaxBuild, queue.MinMerge, queue.MinMergeWait, queue.MaxMerge, queue.CheckTimeout)
	for i, c := range checks.Required {
		tx.Exec(`INSERT INTO required_checks (rule_id, position, context, app_id) VALUES (?, ?, ?, ?)`, row.id, i, c.Context, c.AppID)
	}
	owner, _, err := orgdomain.SplitRepo(repo)
	if err != nil {
		panic(err)
	}
	for _, l := range r.ActorLists() {
		if l.Who != nil {
			writeRuleActors(tx, row.id, owner, l)
		}
	}
}

// writeRuleActors writes who one list names: users, then Apps, then teams.
func writeRuleActors(tx statedb.Tx, ruleID int64, owner string, l prdomain.NamedList) {
	for i, b := range listedActors(*l.Who) {
		actor, team := namedIDs(tx.DB, owner, b)
		tx.Exec(`INSERT INTO branch_rule_actors (rule_id, list, position, actor_id, team_id) VALUES (?, ?, ?, ?, ?)`, ruleID, l.Name, i+1, actor, team)
	}
}

// renameRules moves a branch's exact-name rule to its new name
// (applyBranchRenamed). A wildcard stays: no branch is called one.
func renameRules(tx statedb.Tx, at time.Time, repoID int64, from, to string) {
	tx.ExecAll(`UPDATE branch_rules SET pattern = ?, updated_at = ? WHERE repo_id = ? AND pattern = ?`, to, statedb.FormatTime(at), repoID, from)
}

// RequiredCheck is a context a branch's rule requires; App is nil when any
// source satisfies it.
type RequiredCheck struct {
	Context string
	App     *orgdb.App
}

// BranchRule is a protection rule as GraphQL's BranchProtectionRule shows it.
// Who its lists name is RuleAllowances', but for
// Pushers.
type BranchRule struct {
	ID, RepoID int64
	// Pattern is what it protects: a branch's name, or a wildcard.
	Pattern string
	// Creator is who made it, a person or an App's bot; an edit keeps them.
	Creator orgdb.Account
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
	// RestrictPushes is whether it says who may push, and Pushers who, nil for
	// a rule that doesn't. BlockCreations keeps the rest from making a branch it
	// matches.
	RestrictPushes bool
	Pushers        *prdomain.ActorList
	BlockCreations bool
	// ForcePushes and Deletions are whether it allows them to everyone who can
	// push.
	ForcePushes bool
	Deletions   bool
	// MergeQueue is whether it has a merge queue. No API has it: its webhook does.
	MergeQueue bool
}

// NodeID is the rule's node ID (ids.BranchProtectionRule).
func (b BranchRule) NodeID() string { return ids.NodeInRepo(ids.BranchProtectionRule, b.RepoID, b.ID) }

// Contexts are the required contexts' names, in the rule's order.
func (b BranchRule) Contexts() []string {
	out := make([]string, len(b.Required))
	for i, c := range b.Required {
		out[i] = c.Context
	}
	return out
}
