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

// Module returns the pull request domain's module.
func Module() statedb.Module { return module(false) }

func module(everywhere bool) statedb.Module {
	m := statedb.Module{
		Name:    "pr",
		Check:   check,
		Objects: objects,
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
	rules := map[write.Type]rule{}
	for _, f := range features() {
		m.Schema = append(m.Schema, f.tables...)
		for _, c := range f.writes {
			m.Writes = append(m.Writes, seen(c.Change))
			rules[c.Payload.WriteType()] = c.bumps
		}
	}
	m.Systems = systems(rules, everywhere)
	return m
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

// check is why a write isn't taken, whatever it says: nobody who may act does it.
func check(db statedb.DB, w write.Write) error {
	switch w.Payload.(type) {
	case prdomain.ReleaseAssetDownloaded, // which nobody is known to have caused
		prdomain.WorkflowRunsDismissed: // and which is the harness's
		return nil
	}
	if w.Actor == orgdomain.HarnessActor {
		// Every write here is something an account does, GitHub's own included
		// (Actions', the merge queue's), and shows who did it.
		return fmt.Errorf("%w: %q is the harness, not an account, and %s needs one as its actor", write.ErrNotAllowed, w.Actor, w.Type())
	}
	if err := orgdb.CheckActing(db, w); err != nil {
		return fmt.Errorf("acting installation: %w", err)
	}
	return nil
}

// seen is a change with what is recorded from both sides of it.
func seen(c statedb.Change) statedb.Change {
	change := c.Apply
	c.Apply = func(tx statedb.Tx, w write.Write) {
		pre := preIssueEvents(tx, w)
		push, pushed := prePush(tx, w)
		noteBefore(tx, w)
		if change != nil {
			change(tx, w)
		}
		if pushed {
			// The push system (card 141): in the push's write, from what the
			// push left, with the branch's tip before it.
			runPushSuites(tx, w, push)
		}
		recordIssueEvents(tx, w, pre)
		mergeReached(tx, w)
	}
	return c
}

// systems are the module's. They run after the write is applied,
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
//     write type table says.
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
func systems(bumps map[write.Type]rule, everywhere bool) []statedb.System {
	own := func(run func(statedb.Tx, write.Write)) func(statedb.Tx, write.Write) { // for this module's writes alone
		return func(tx statedb.Tx, w write.Write) {
			if _, ok := bumps[w.Type()]; ok {
				run(tx, w)
			}
		}
	}
	narrow := func(run func(tx statedb.Tx, w write.Write, everywhere bool)) func(statedb.Tx, write.Write) {
		return func(tx statedb.Tx, w write.Write) { run(tx, w, everywhere) }
	}
	types := writetypes.Must()
	rules := types.Runs(func(r writetypes.Row) bool { return r.Rules })
	return []statedb.System{
		{Name: "forget_stores", Run: runForgetStores},
		{Name: "initial_commits", Run: runInitialCommits},
		{Name: "default_labels", Run: runDefaultLabels},
		{Name: "repo_size", Runs: types.Runs(func(r writetypes.Row) bool { return r.Size }), Run: narrow(runRepoSize)},
		{Name: "effective_rules", Runs: rules, Run: own(runEffectiveRules)},
		{Name: "branch_layers", Runs: rules, Run: runBranchLayers},
		{Name: "merge_queue", Run: own(narrow(runMergeQueue))},
		{Name: "pull_git", Run: own(narrow(runPullGit))},
		{Name: "code_owners", Run: own(runCodeOwners)},
		{Name: "auto_merge", Run: own(runAutoMerge)},
		{Name: "threads", Run: own(runThreads)},
		{Name: "counts", Run: own(narrow(runCounts))},
		{Name: "total_comments", Run: own(runTotalComments)},
		{Name: "reviews", Runs: rules, Run: runReviews},
		{Name: "updated_at", Run: runBumps(bumps)},
		{Name: "mergeable", Run: own(runMergeability)},
		{Name: "latest_push", Run: narrow(runLatestPush)},
		{Name: "workflow_files", Run: runWorkflowFiles},
		{Name: "owed", Run: runOwed},
		{Name: "run_steps", Run: runRunSteps},
		{Name: "run_starts", Run: runRunStarts},
		{Name: "schedules", Run: runSchedules},
		{Name: "landed_heads", Run: runLandedHeads},
		{Name: "checks_gate", Runs: types.Runs(func(r writetypes.Row) bool { return r.Gate }), Run: narrow(runChecksGate)},
		{Name: "deleted_labels", Run: own(runDeletedLabels)},
		{Name: "deleted_milestones", Run: own(runDeletedMilestones)},
		{Name: "issue_types_cleared", Run: runIssueTypesCleared},
		{Name: "collaborator_unassigned", Run: runCollaboratorUnassigned},
		{Name: "mentions", Run: own(runMentions)},
		{Name: "closing_refs", Run: own(runClosingRefs)},
		{Name: "on_behalf_of", Run: own(runOnBehalf)},
	}
}

// feature is one part of the domain: its tables, and the types of write that it has.
type feature struct {
	tables []string
	writes []change
}

// change is a type of write, with what it moves updated_at on.
type change struct {
	statedb.Change

	bumps rule
}

// queryAll is statedb.QueryAll with this package's context.
func queryAll[T any](ctx context.Context, q statedb.Querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	out, err := statedb.QueryAll(ctx, q, scan, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pull request state: %w", err)
	}
	return out, nil
}

// one is a query's one value, for who reads it with an error to look at (statedb.One). That
// there is none is a fault.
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
