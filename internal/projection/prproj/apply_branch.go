package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Branches renamed and merged (card 110).

// applyBranchRenamed moves the branch to its new name and leaves the old
// name redirecting to it (captured git-rest 657: a 301 to the new name). A
// redirect to the old name now leads to the new one, so a chain of renames
// is one hop.
//
// What names the branch moves with it, as the domain's apply does (card 135,
// believed from GitHub's docs "Renaming a branch"): the default branch, the
// review rules, the base of each open pull request (a retarget,
// apply_retarget.go) and the head of each open pull request from it, a
// fork's into its parent included. A closed or merged pull request keeps the
// old names.
func applyBranchRenamed(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.BranchRenamed) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	rts, err := retargetsOf(ctx, tx, ev)
	if err != nil {
		return err
	}
	if err := applyRetargets(ctx, tx, rts); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE pulls SET head_branch = ? WHERE head_repo_id = ? AND head_branch = ? AND `+pullIsOpen, p.NewName, repoID, p.Branch); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE repos SET default_branch = ? WHERE id = ? AND default_branch = ?`, p.NewName, repoID, p.Branch); err != nil {
		return err
	}
	if err := renameRules(ctx, tx, repoID, p.Branch, p.NewName); err != nil {
		return err
	}
	// While a push is pending, the visible test merge may still use the
	// old base after a retarget. Follow its renamed rule too.
	if err := exec(ctx, tx, `UPDATE pulls SET before_base_branch = ? WHERE repo_id = ? AND before_base_branch = ?
		AND before_visible_at > ? AND `+pullIsOpen, p.NewName, repoID, p.Branch, ts(ev)); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE git_branches SET name = ? WHERE repo_id = ? AND name = ?`, p.NewName, repoID, p.Branch); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE renamed_branches SET new_name = ? WHERE repo_id = ? AND new_name = ?`, p.NewName, repoID, p.Branch); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM renamed_branches WHERE repo_id = ? AND old_name = ?`, repoID, p.NewName); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO renamed_branches (repo_id, old_name, new_name) VALUES (?, ?, ?)
		ON CONFLICT (repo_id, old_name) DO UPDATE SET new_name = excluded.new_name`, repoID, p.Branch, p.NewName); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// applyBranchesMerged makes the merge commit and moves the base to it, as
// the domain's apply does with the same PlanBranchMerge.
func applyBranchesMerged(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.BranchesMerged) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	merger, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	store, err := loadStore(ctx, tx, repoID)
	if err != nil {
		return err
	}
	c, err := prdomain.PlanBranchMerge(store, p, prdomain.ActorIdentity(ev.Actor, merger), ev)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrApply, err)
	}
	if err := insertCommit(ctx, tx, repoID, c); err != nil {
		return err
	}
	if err := setBranch(ctx, tx, repoID, p.Base, c.SHA); err != nil {
		return err
	}
	if err := fetchForkHeads(ctx, tx, repoID, p.Base); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// applyCommitReverted makes the revert commit and puts the new branch at it,
// as the domain's apply does with the same PlanRevert (card 124). The
// branch is new, so no pull request's head or base moves.
func applyCommitReverted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.CommitReverted) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	reverter, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	store, err := loadStore(ctx, tx, repoID)
	if err != nil {
		return err
	}
	c, err := prdomain.PlanRevert(store, p, prdomain.ActorIdentity(ev.Actor, reverter), ev)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrApply, err)
	}
	if err := insertCommit(ctx, tx, repoID, c); err != nil {
		return err
	}
	if err := setBranch(ctx, tx, repoID, p.Branch, c.SHA); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// branchHandlers apply the branch events and the contents writes.
func branchHandlers() map[eventlog.Type]handler {
	return map[eventlog.Type]handler{
		prdomain.TypeBranchRenamed:  handle(applyBranchRenamed),
		prdomain.TypeBranchesMerged: handle(applyBranchesMerged),
		prdomain.TypeCommitReverted: handle(applyCommitReverted),
		// Contents writes (card 111), each the push of one commit.
		prdomain.TypeFileCommitted: handle(applyFileWrite[prdomain.FileCommitted]),
		prdomain.TypeFileDeleted:   handle(applyFileWrite[prdomain.FileDeleted]),
		// GraphQL's createCommitOnBranch, the push of its one commit too.
		prdomain.TypeBranchCommitted: handle(applyFileWrite[prdomain.BranchCommitted]),
	}
}
