package prproj

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Branches renamed and merged (card 110).

// checkBranchRenamed: the writer has write, and admin for the default branch or a protected one; the
// name is free; and what names the branch can go along.
func checkBranchRenamed(db projection.DB, ev eventlog.Event, p prdomain.BranchRenamed) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	tip, err := p.Fits(store)
	if err != nil {
		return err
	}
	admin := a.Role.AtLeast(orgdomain.Admin)
	if p.Branch == a.DefaultBranch && !admin {
		return fmt.Errorf("%w: %w: %q has %s on %s", eventlog.ErrNotAllowed, prdomain.ErrDefaultBranchNeedsAdmin, ev.Actor, a.Role, p.Repo)
	}
	if err := queueHoldsDeletion(db, a, p.Branch, "renaming"); err != nil {
		return err
	}
	from, err := layersIn(db, a, p.Branch)
	if err != nil {
		return err
	}
	to, err := layersIn(db, a, p.NewName)
	if err != nil {
		return err
	}
	if awaitsAutoMerge(db, a, p.Branch) {
		if err := noQueueForAutoMerge(to); err != nil {
			return err
		}
	}
	if !admin && slices.ContainsFunc(from, func(l prdomain.Layer) bool { return isProtection(l.Source) }) {
		return fmt.Errorf("%w: %w: %q has %s on %s", eventlog.ErrNotAllowed, prdomain.ErrProtectedBranchNeedsAdmin, ev.Actor, a.Role, p.Repo)
	}
	if err := checkRenameUnderRules(db, a, store, p, from, to); err != nil {
		return err
	}
	return checkCreation(db, ev, a, store, p.NewName, tip)
}

// checkRenameUnderRules is what the layers of the branch and of the name it is to have say of its
// renaming, and what GitHub does with the rule that names it.
func checkRenameUnderRules(db projection.DB, a orgproj.RepoAccess, store *gitmodel.Store, p prdomain.BranchRenamed, from, to []prdomain.Layer) error {
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	if err := p.UnlockedFor(by, from); err != nil {
		return err
	}
	if other, ok := store.RefConflict(gitmodel.HeadsPrefix + p.NewName); ok && other != gitmodel.HeadsPrefix+p.Branch {
		return fmt.Errorf("%w: %w: %s beside %s", eventlog.ErrInvalid, prdomain.ErrRefConflict, p.NewName, other)
	}
	// A rule can be for a branch that isn't there. Renaming onto a name with
	// its own would inherit or replace it, which the twin doesn't model. A
	// wildcard that matches the new name just applies to it.
	if db.Has(`SELECT 1 FROM branch_rules WHERE repo_id = ? AND pattern = ?`, a.ID, p.NewName) {
		return fmt.Errorf("%w: %w: renaming onto branch name %q with an existing protection rule", eventlog.ErrInvalid, prdomain.ErrRefUnmodelled, p.NewName)
	}
	for _, l := range from {
		if isProtection(l.Source) && l.Source.Name == p.Branch { // the rule that names it, whose queue goes along
			if err := checkRuleQueue(db, a, p.NewName, l.Rule.MergeQueue, nil); err != nil {
				return err
			}
		}
	}
	// Someone who isn't an admin renames only a branch without a rule, so none
	// moves with it: the new name's is a wildcard.
	if err := p.UnruledFor(by, p.Branch, from); err != nil {
		return err
	}
	return p.UnruledFor(by, p.NewName, to)
}

// applyBranchRenamed moves the branch to its new name and leaves the old
// name redirecting to it (captured git-rest 657: a 301 to the new name). A
// redirect to the old name now leads to the new one, so a chain of renames
// is one hop.
//
// What names the branch moves with it (card 135,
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

func checkBranchesMerged(db projection.DB, ev eventlog.Event, p prdomain.BranchesMerged) error {
	a, err := pushAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	c, err := prdomain.PlanBranchMerge(store, p, prdomain.ActorIdentity(ev.Actor, a.By.ID), ev)
	if err != nil {
		return err
	}
	return checkMove(db, ev, a, store, p.Base, c.SHA, c)
}

// applyBranchesMerged makes the merge commit and moves the base to it.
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

// checkForkSynced: the writer has write and sees the upstream, whose branch is ahead of theirs.
func checkForkSynced(db projection.DB, ev eventlog.Event, p prdomain.ForkSynced) error {
	a, err := pushAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	var parent string
	if !db.Get(`SELECT up.full_name_key FROM repos r JOIN repos up ON up.id = r.parent_id WHERE r.id = ?`, []any{a.ID}, &parent) {
		return fmt.Errorf("%w: %w: %s is no fork", eventlog.ErrInvalid, prdomain.ErrNoUpstream, p.Repo)
	}
	up, err := orgproj.InRepo(db, ev, parent)
	if err != nil {
		return err
	}
	if !up.Role.AtLeast(orgdomain.Read) {
		return fmt.Errorf("%w: %w: %q can't read its upstream", eventlog.ErrInvalid, prdomain.ErrSyncUnmodelled, ev.Actor)
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	upstream, err := loadStore(db.Context(), db, up.ID)
	if err != nil {
		return err
	}
	tip, err := prdomain.PlanSync(store, upstream, p.Branch)
	if err != nil {
		return err
	}
	return checkMove(db, ev, a, store, p.Branch, tip)
}

// applyForkSynced fetches the upstream's branch into the fork and moves the
// fork's to it, which the check found to be a fast-forward (PlanSync).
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

func checkCommitReverted(db projection.DB, ev eventlog.Event, p prdomain.CommitReverted) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if err := p.Fits(store); err != nil {
		return err
	}
	if err := checkNoPullOf(db, a, p.Branch); err != nil {
		return err
	}
	c, err := prdomain.PlanRevert(store, p, prdomain.ActorIdentity(ev.Actor, a.By.ID), ev)
	if err != nil {
		return err
	}
	if err := prdomain.CheckJobRef(ev.Job, store, gitmodel.HeadsPrefix+p.Branch, c.SHA, c); err != nil {
		return err
	}
	return checkCreation(db, ev, a, store, p.Branch, c.SHA, c)
}

// applyCommitReverted makes the revert commit and puts the new branch at it
// (card 124). The branch is new, so no pull request's head or base moves.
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
			prdomain.TypeBranchRenamed:   projection.Checked(checkBranchRenamed, applyBranchRenamed),
			prdomain.TypeCommitReverted:  projection.Checked(checkCommitReverted, applyCommitReverted),
			prdomain.TypeBranchesMerged:  projection.Checked(checkBranchesMerged, applyBranchesMerged),
			prdomain.TypeForkSynced:      projection.Checked(checkForkSynced, applyForkSynced),
			prdomain.TypeFileCommitted:   projection.Checked(checkFileWrite[prdomain.FileCommitted], applyFileWrite[prdomain.FileCommitted]),
			prdomain.TypeFileDeleted:     projection.Checked(checkFileWrite[prdomain.FileDeleted], applyFileWrite[prdomain.FileDeleted]),
			prdomain.TypeBranchCommitted: projection.Checked(checkFileWrite[prdomain.BranchCommitted], applyFileWrite[prdomain.BranchCommitted]),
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
