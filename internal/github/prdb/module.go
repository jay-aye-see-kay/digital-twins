// Package prdb is the pull request domain's part of the SQLite state
// (card 017): the tables for pull requests, their labels and milestones,
// comments, reviews, threads and reactions, and the commits they are made of;
// the code that applies each of prdomain's write types to them; and the
// systems that compute derived state (changed files, commits, counts,
// outdated threads, stale approvals, reviewDecision, updatedAt).
//
// It runs beside orgdb and reads its tables (repositories, actors). It
// writes none of them, except through orgdb.RecordPush, which records what a
// push does to a repository (docs/state.md "Who owns repos.pushed_at and
// is_empty").
package prdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/writetypes"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrPayload means a write's payload isn't the type registered for its write
// type, a mistake of ours; it guards the handler table.
var ErrPayload = errors.New("unexpected payload type")

// Module returns the pull request domain's module.
func Module() statedb.Module { return module(false) }

func module(everywhere bool) statedb.Module {
	w := wiring()
	return statedb.Module{
		Name:     "pr",
		Payloads: prdomain.Payloads(),
		Schema:   w.Tables,
		Check:    func(db statedb.DB, wr write.Write) error { return check(w, db, wr) },
		Objects:  objects,
		Apply:    func(tx statedb.Tx, wr write.Write) error { return apply(w, tx, wr) },
		Systems:  systems(w, everywhere),
		// What one write brings on, in this order: what it owes, which are the runs that it starts
		// and then the head branches that a merge leaves to delete; then the jobs of runs; then the
		// merges that waited; then what the merge queues land; and last the deployments that a later one
		// makes inactive.
		FollowUps: []statedb.FollowUp{followOwed, followRuns, followAutoMerges, followQueues, followDeployments},
		// And what time does at one second: a queue's landing, and a report by a rule's runner,
		// which is in time; then the end of a merge group's time; the runs that waited, and those of
		// schedules; and last the end of a run or a job.
		Deadlines: []statedb.Deadline{landingsDue, rulesDue, groupsDue, heldDue, schedulesDue, runsDue},
	}
}

// wiring is the features put together. It panics on ones that don't fit together
// (statedb.Wire), a mistake in this package that no input makes.
func wiring() statedb.Wiring[rule] {
	w, err := statedb.Wire(features())
	if err != nil {
		panic(fmt.Errorf("prdb: %w", err))
	}
	return w
}

// features are the module's features, in the order their tables are made: a
// feature comes after the ones whose tables its own reference or alter. A new
// feature is a line here.
func features() []feature {
	return []feature{
		gitFeature(),
		refFeature(),
		branchFeature(),
		repoFeature(),
		pullFeature(),
		lagFeature(),
		gateFeature(),
		reviewAskFeature(),
		autoMergeFeature(),
		testMergeFeature(),
		issueFeature(),
		issueLifecycleFeature(),
		issueMoveFeature(),
		commentFeature(),
		issueCommentFeature(),
		mentionFeature(),
		subscriptionFeature(),
		fileViewFeature(),
		statusFeature(),
		commitCommentFeature(),
		checkFeature(),
		checkSuiteFeature(),
		ruleFeature(),
		rulesetFeature(),
		layerFeature(),
		mergeQueueFeature(),
		actionsFeature(),
		actionsLogsFeature(),
		actionsArtifactsFeature(),
		workflowFileFeature(),
		deploymentFeature(),
		environmentFeature(),
		owedFeature(),
		runStartFeature(),
		runStepFeature(),
		issueLinkFeature(),
		issueEventFeature(),
		closingFeature(),
		onBehalfFeature(),
		latestPushFeature(),
		releaseFeature(),
		releaseAssetFeature(),
		releaseReactionFeature(),
	}
}

// check is why a write isn't taken: nobody who may act does it, or what its feature says.
func check(w statedb.Wiring[rule], db statedb.DB, wr write.Write) error {
	if _, ok := wr.Payload.(prdomain.ReleaseAssetDownloaded); ok {
		return w.Check(db, wr) //nolint:wrapcheck // the one write that nobody is known to have caused
	}
	if _, ok := wr.Payload.(prdomain.WorkflowRunsDismissed); ok {
		return w.Check(db, wr) //nolint:wrapcheck // the one write that is the harness's
	}
	if wr.Actor == orgdomain.HarnessActor {
		// Every write here is something an account does, GitHub's own included
		// (Actions', the merge queue's), and shows who did it.
		return fmt.Errorf("%w: %q is the harness, not an account, and %s needs one as its actor", write.ErrNotAllowed, wr.Actor, wr.Type())
	}
	if err := orgdb.CheckActing(db, wr); err != nil {
		return fmt.Errorf("acting installation: %w", err)
	}
	return w.Check(db, wr) //nolint:wrapcheck // the feature's refusal
}

// apply has a write's feature change the rows, and records what is seen from both sides of
// that.
func apply(w statedb.Wiring[rule], tx statedb.Tx, wr write.Write) error {
	ctx := tx.Context()
	pre, err := preIssueEvents(ctx, tx, wr)
	if err != nil {
		return err
	}
	push, pushed, err := prePush(ctx, tx, wr)
	if err != nil {
		return err
	}
	if err := noteBefore(tx, wr); err != nil {
		return err
	}
	if err := w.Apply(tx, wr); err != nil {
		return err //nolint:wrapcheck // the feature says what it is
	}
	if pushed {
		// The push system (card 141): in the push's write, from what the
		// push left, with the branch's tip before it.
		if err := runPushSuites(ctx, tx, wr, push); err != nil {
			return err
		}
	}
	if err := recordIssueEvents(ctx, tx, wr, pre); err != nil {
		return err
	}
	return mergeReached(ctx, tx, wr)
}

// systems are the module's. They run after the event is applied,
// in this order, each reading what the ones above it wrote:
//
//  1. forget_stores: the git stores kept in memory of deleted repositories
//     go too (store.go). initial_commits: a new auto-initialised repository (or a fork of one)
//     gets its initial commit and default branch, and default_labels: a new
//     repository (not a fork) gets GitHub's default labels. They react to the
//     organisation domain's events, so they run for those; the rest run only
//     for this module's events. repo_size: the size of a repository an event
//     added commits to (size.go). effective_rules: the protection rule each
//     branch gets (apply_rule.go, card 166). branch_layers: what holds each
//     branch, by where it comes from (apply_layers.go, card 225), which reviews
//     and checks_gate read. repo_size and those two run after the types that the
//     event type table says.
//     merge_queue: the entries, their groups and the groups' branches, whose
//     layers it works out again (apply_queue.go, card 255).
//  2. pull_git: for every open pull request, the commits it spans, its changed
//     files, and the counts that come from them, and the pushes that moved it
//     (head_moves.go, card 179). code_owners: the owners of
//     those files asked to review one just opened or marked ready, or that a
//     push, a new base or a reopening brings in (apply_code_owners.go, cards
//     178 and 194). auto_merge: the auto-merges the event ends
//     (apply_auto_merge.go, card 222).
//  3. threads: whether each open pull request's review threads are outdated,
//     and the lines they sit on now.
//  4. counts: comment and review counts.
//  5. total_comments: totalCommentsCount, recounted only by the events that
//     recount it on GitHub (systems.go).
//  6. reviews: the approvals a push makes stale, and every pull request's
//     reviewDecision (decision.go). It runs after the organisation domain's
//     events that the table says too, because a
//     reviewer's permission, which the organisation domain changes, decides
//     whether their review counts, as their teams and the base's CODEOWNERS
//     file decide which files it counts for.
//  7. updated_at: bumps, by the features' bump rules (bump.go),
//     delayed when the consistency settings say so.
//  8. mergeable: the test merge, made again after an open, reopen, base
//     change or a head or base move, and when mergeable reads null after it
//     (mergeable.go).
//     latest_push: the last event that moved a ref of each repository, and
//     what was there before it (apply_latest_push.go, card 268). It runs for
//     every event, a new repository's too.
//     workflow_files: which workflow files each default branch has
//     (apply_workflow_files.go, card 310), after an event that can move it or
//     choose another.
//     owed: a write that was owed is made (owed.go). run_steps: what comes next
//     of the workflow runs that the write changed (run_steps.go). run_starts:
//     the workflow runs that the write starts, one that is over with it
//     included, owed next, and those that can't be started, which the gate
//     counts (run_starts.go). schedules: those of the default branches that
//     moved (run_schedules.go). landed_heads: the deletion of a
//     head that auto-merge landed, owed after the runs (check_merge.go).
//     checks_gate: the base branch's checks rule's verdict on the head
//     (gate.go, card 145), and whether its rule holds a merge for an
//     unresolved review thread (card 170), after a status, a run, a rule, a
//     branch move, a thread's changes and the pull request events the test
//     merge follows.
//  9. deleted_labels: removes a label label_deleted marked, after the
//     updated_at system has bumped the pull requests that carried it.
//  10. issue_types_cleared: an organisation's issue type deleted
//     (orgdomain's issue_type_deleted) leaves the issues that had it with
//     none (card 091).
//     collaborator_unassigned: a repository's removed collaborator (orgdomain's
//     collaborator_removed) is no longer assigned to its issues (card 272),
//     nor is someone blocked to those of the blocker's repositories.
//  11. deleted_milestones: removes a milestone milestone_deleted marked,
//     after the updated_at system has bumped the issues in it (card 095).
//  12. mentions: the users an issue's, pull request's or comment's text
//     names, recorded for the issue lists' mentioned filters (card 093).
//  13. closing_refs: the issues a pull request's body says it closes
//     (card 130b, apply_closing.go), and on_behalf_of: the asked teams a
//     submitted review was made for, whose requests it ends
//     (apply_on_behalf.go).
//
// The subscriptions a cause makes (an issue's author, commenters, assignees
// and mentioned users) are written with the event itself
// (apply_issue_subscription.go), as its issue events are.
//
// everywhere has them skip nothing, for the test of what they skip (scope.go).
func systems(w statedb.Wiring[rule], everywhere bool) []statedb.System {
	all := func(run handler) func(statedb.Tx, write.Write) error {
		return func(tx statedb.Tx, wr write.Write) error {
			ctx := tx.Context()
			if everywhere {
				ctx = context.WithValue(ctx, everywhereKey{}, true)
			}
			return run(ctx, tx, wr)
		}
	}
	own := func(run handler) func(statedb.Tx, write.Write) error { // for this module's writes alone
		return func(tx statedb.Tx, wr write.Write) error {
			if w.Writes[wr.Type()].Apply == nil {
				return nil
			}
			return all(run)(tx, wr)
		}
	}
	types := writetypes.Must()
	rules := types.Runs(func(r writetypes.Row) bool { return r.Rules })
	return []statedb.System{
		{Name: "forget_stores", Run: all(runForgetStores)},
		{Name: "initial_commits", Run: all(runInitialCommits)},
		{Name: "default_labels", Run: all(runDefaultLabels)},
		{Name: "repo_size", Runs: types.Runs(func(r writetypes.Row) bool { return r.Size }), Run: all(runRepoSize)},
		{Name: "effective_rules", Runs: rules, Run: own(runEffectiveRules)},
		{Name: "branch_layers", Runs: rules, Run: all(runBranchLayers)},
		{Name: "merge_queue", Run: own(runMergeQueue)},
		{Name: "pull_git", Run: own(runPullGit)},
		{Name: "code_owners", Run: own(runCodeOwners)},
		{Name: "auto_merge", Run: own(runAutoMerge)},
		{Name: "threads", Run: own(runThreads)},
		{Name: "counts", Run: own(runCounts)},
		{Name: "total_comments", Run: own(runTotalComments)},
		{Name: "reviews", Runs: rules, Run: all(runReviews)},
		{Name: "updated_at", Run: all(runBumps(w.Bumps))},
		{Name: "mergeable", Run: own(runMergeability)},
		{Name: "latest_push", Run: all(runLatestPush)},
		{Name: "workflow_files", Run: all(runWorkflowFiles)},
		{Name: "owed", Run: runOwed},
		{Name: "run_steps", Run: runRunSteps},
		{Name: "run_starts", Run: runRunStarts},
		{Name: "schedules", Run: runSchedules},
		{Name: "landed_heads", Run: runLandedHeads},
		{Name: "checks_gate", Runs: types.Runs(func(r writetypes.Row) bool { return r.Gate }), Run: all(runChecksGate)},
		{Name: "deleted_labels", Run: own(runDeletedLabels)},
		{Name: "deleted_milestones", Run: own(runDeletedMilestones)},
		{Name: "issue_types_cleared", Run: all(runIssueTypesCleared)},
		{Name: "collaborator_unassigned", Run: all(runCollaboratorUnassigned)},
		{Name: "mentions", Run: own(runMentions)},
		{Name: "closing_refs", Run: own(runClosingRefs)},
		{Name: "on_behalf_of", Run: own(runOnBehalf)},
	}
}

// feature is one part of the domain: its write types' applies and bump rules,
// and its tables.
type feature = statedb.Feature[rule]

// handler is what a system runs, with the context of its Tx.
type handler = func(ctx context.Context, tx statedb.Tx, w write.Write) error

// exec runs a statement that must succeed.
func exec(ctx context.Context, tx statedb.Tx, query string, args ...any) error {
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
	}
	return nil
}

// execOne runs an apply statement that must change exactly one row: the check found its target, so
// finding none is a fault of the twin's (orgdb's rule).
func execOne(ctx context.Context, tx statedb.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: rows affected: %w", statedb.ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: expected to change 1 row, changed %d rows", statedb.ErrFault, n)
	}
	return nil
}

// queryAll is statedb.QueryAll with this package's context.
func queryAll[T any](ctx context.Context, q statedb.Querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	out, err := statedb.QueryAll(ctx, q, scan, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pull request projection: %w", err)
	}
	return out, nil
}

// one runs a query for a single value an apply needs; no row is a fault of the twin's.
func one[T any](ctx context.Context, q rowQuerier, query string, args ...any) (T, error) {
	var v T
	if err := q.QueryRowContext(ctx, query, args...).Scan(&v); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return v, fmt.Errorf("%w: lookup found no row", statedb.ErrFault)
		}
		return v, fmt.Errorf("%w: %w", statedb.ErrDatabase, err)
	}
	return v, nil
}

// scanErr wraps a failed row scan.
func scanErr(err error) error {
	if err != nil {
		return fmt.Errorf("%w: scan: %w", statedb.ErrDatabase, err)
	}
	return nil
}

// key is the lookup form of a login or repository name.
func key(s string) string { return orgdomain.Fold(s) }

// null stores an empty string as NULL ("not set").
func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func ts(w write.Write) string { return statedb.FormatTime(w.At) }
