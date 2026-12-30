package prproj

import (
	"context"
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
// believed from GitHub's docs "Renaming a branch"): the default branch, its
// exact-name protection rule, the base of each open pull request (a retarget,
// apply_retarget.go) and the head of each open pull request from it, a
// fork's into its parent included. A closed or merged pull request keeps the
// old names.
func applyBranchRenamed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.BranchRenamed) error {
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
	if err := renameRules(ctx, tx, ev.At, repoID, p.Branch, p.NewName); err != nil {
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
func applyBranchesMerged(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.BranchesMerged) error {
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
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	if err := insertCommit(ctx, tx, repoID, c); err != nil {
		return err
	}
	if err := moveBranch(ctx, tx, ev, repoID, p.Base, c.SHA); err != nil {
		return err
	}
	if err := fetchForkHeads(ctx, tx, repoID, p.Base); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// applyForkSynced fetches the upstream's branch into the fork and moves the
// fork's to it, which the domain's check found to be a fast-forward (PlanSync).
func applyForkSynced(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.ForkSynced) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	parentID, err := one[int64](ctx, tx, `SELECT parent_id FROM repos WHERE id = ?`, repoID)
	if err != nil {
		return err
	}
	upstream, err := loadStore(ctx, tx, parentID)
	if err != nil {
		return err
	}
	tip, ok := upstream.Tip(p.Branch)
	if !ok {
		return fmt.Errorf("%w: upstream branch %q of repository %d has no tip", projection.ErrFault, p.Branch, parentID)
	}
	if err := fetchHead(ctx, tx, repoID, parentID, p.Branch); err != nil {
		return err
	}
	if err := moveBranch(ctx, tx, ev, repoID, p.Branch, tip.SHA); err != nil {
		return err
	}
	if err := fetchForkHeads(ctx, tx, repoID, p.Branch); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// applyCommitReverted makes the revert commit and puts the new branch at it,
// as the domain's apply does with the same PlanRevert (card 124). The
// branch is new, so no pull request's head or base moves.
func applyCommitReverted(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CommitReverted) error {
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
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	if err := insertCommit(ctx, tx, repoID, c); err != nil {
		return err
	}
	if err := moveBranch(ctx, tx, ev, repoID, p.Branch, c.SHA); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// branchFeature is what else moves a branch: a rename, a merge, a revert
// (cards 110 and 124) and the contents writes, each the push of one commit
// (card 111). A branch's rows are the refs' (gitRefTables).
func branchFeature() feature {
	return feature{
		Name: "branches",
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeBranchRenamed:   projection.Unchecked(applyBranchRenamed),
			prdomain.TypeCommitReverted:  projection.Unchecked(applyCommitReverted),
			prdomain.TypeBranchesMerged:  projection.Unchecked(applyBranchesMerged),
			prdomain.TypeForkSynced:      projection.Unchecked(applyForkSynced),
			prdomain.TypeFileCommitted:   projection.Unchecked(applyFileWrite[prdomain.FileCommitted]),
			prdomain.TypeFileDeleted:     projection.Unchecked(applyFileWrite[prdomain.FileDeleted]),
			prdomain.TypeBranchCommitted: projection.Unchecked(applyFileWrite[prdomain.BranchCommitted]),
		},
		Bumps: branchBumpRules(),
	}
}

// branchBumpRules are the rules for them.
func branchBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeBranchRenamed: {
			Bumps: "the open pull requests it retargeted (based on it), not those whose head it is", Status: projection.Believed,
			Source: "domain-pull-requests.md retargets: a retarget by a rename is a base change (card 135); a head renamed records nothing",
			rows: rowsOf(func(p prdomain.BranchRenamed) []bump {
				return []bump{{query: bumpBasePulls, args: []any{p.NewName, key(p.Repo)}}}
			}),
		},
		prdomain.TypeCommitReverted: none(projection.Believed, "domain-git.md branches: a revert's commit goes on a new branch, which no pull request is from yet"),
		prdomain.TypeBranchesMerged: {
			Bumps: "the open pull requests whose head is the base, as commits_pushed", Status: projection.Believed,
			Source: "domain-git.md branches: a merge moves its base as a push does",
			rows: rowsOf(func(p prdomain.BranchesMerged) []bump {
				return []bump{pushedPullsBump(p.Repo, p.Base)}
			}),
		},
		prdomain.TypeForkSynced: {
			Bumps: pushedHeadBumps, Status: projection.Believed,
			Source: "domain-git.md syncing a fork: a sync moves its branch as a push does",
			rows:   rowsOf(func(p prdomain.ForkSynced) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
		// A contents write is the push of its one commit (card 111).
		prdomain.TypeFileCommitted: {
			Bumps: pushedHeadBumps, Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: commits_pushed (pr-bumps' pushes are contents API writes)",
			rows:   rowsOf(func(p prdomain.FileCommitted) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
		prdomain.TypeFileDeleted: {
			Bumps: pushedHeadBumps, Status: projection.Believed,
			Source: "domain-git.md contents: a delete is a push of its commit",
			rows:   rowsOf(func(p prdomain.FileDeleted) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
		prdomain.TypeBranchCommitted: {
			Bumps: pushedHeadBumps, Status: projection.Believed,
			Source: "domain-git.md contents: createCommitOnBranch is a push of its commit",
			rows:   rowsOf(func(p prdomain.BranchCommitted) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
	}
}
