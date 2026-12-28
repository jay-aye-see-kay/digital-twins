// Package prproj is the pull request domain's part of the SQLite projection
// (card 017): the tables for pull requests, their labels and milestones,
// comments, reviews, threads and reactions, and the commits they are made of;
// the code that applies each of prdomain's event types to them; and the
// systems that compute derived state (changed files, commits, counts,
// outdated threads, stale approvals, reviewDecision, updatedAt).
//
// It runs beside orgproj and reads its tables (repositories, actors). It
// writes none of them, except through orgproj.RecordPush, which records what a
// push does to a repository (docs/projection.md "Who owns repos.pushed_at and
// is_empty").
package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its event
// type, which the log prevents; it guards the handler table.
var ErrPayload = errors.New("unexpected payload type")

// Module is the pull request domain's projection module. Create one with New.
type Module struct {
	wiring projection.Wiring[rule]
	// everywhere has the systems skip nothing, for the test of what they skip (scope.go).
	everywhere bool
}

var _ projection.Module = (*Module)(nil)

// New returns the pull request domain's module. It panics on features that
// don't fit together (projection.Wire), a mistake in this package that no
// input makes.
func New() *Module {
	w, err := projection.Wire(features())
	if err != nil {
		panic(fmt.Errorf("prproj: %w", err))
	}
	return &Module{wiring: w}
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
		issueLinkFeature(),
		issueEventFeature(),
		closingFeature(),
		onBehalfFeature(),
		latestPushFeature(),
		deploymentFeature(),
		environmentFeature(),
		releaseFeature(),
		releaseAssetFeature(),
		releaseReactionFeature(),
	}
}

// Name implements projection.Module.
func (*Module) Name() string { return "pr" }

// Types implements projection.Module: every event type of prdomain.
func (m *Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(m.wiring.Handlers)) }

// Apply implements projection.Module.
func (m *Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	h, ok := m.wiring.Handlers[ev.Type()]
	if !ok {
		return fmt.Errorf("%w: %s", projection.ErrNoModule, ev.Type())
	}
	pre, err := preIssueEvents(ctx, tx, ev)
	if err != nil {
		return err
	}
	push, pushed, err := prePush(ctx, tx, ev)
	if err != nil {
		return err
	}
	if err := h(ctx, tx, ev); err != nil {
		return err
	}
	if pushed {
		// The push system (card 141): in the push's tick, from what the
		// push left, with the branch's tip before it.
		if err := runPushSuites(ctx, tx, ev, push); err != nil {
			return err
		}
	}
	if err := recordIssueEvents(ctx, tx, ev, pre); err != nil {
		return err
	}
	return mergeReached(ctx, tx, ev)
}

// Systems implements projection.Module. They run after the event is applied,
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
//  14. latest_push: the last event that moved a ref of each repository, and
//     what was there before it (apply_latest_push.go, card 268). It runs for
//     every event, a new repository's too.
//  15. workflow_files: which workflow files each default branch has
//     (apply_workflow_files.go, card 310), after an event that can move it or
//     choose another.
//
// The subscriptions a cause makes (an issue's author, commenters, assignees
// and mentioned users) are written with the event itself
// (apply_issue_subscription.go), as its issue events are.
func (m *Module) Systems() []projection.System {
	own := func(ev eventlog.Event) bool { _, ok := m.wiring.Handlers[ev.Type()]; return ok }
	types := typetable.Must()
	rules := types.Runs(func(r typetable.Row) bool { return r.Rules })
	systems := []projection.System{
		{Name: "forget_stores", Run: runForgetStores},
		{Name: "initial_commits", Run: runInitialCommits},
		{Name: "default_labels", Run: runDefaultLabels},
		{Name: "repo_size", Runs: types.Runs(func(r typetable.Row) bool { return r.Size }), Run: runRepoSize},
		{Name: "effective_rules", Runs: rules, Run: ifOwn(own, runEffectiveRules)},
		{Name: "branch_layers", Runs: rules, Run: runBranchLayers},
		{Name: "merge_queue", Run: ifOwn(own, runMergeQueues)},
		{Name: "pull_git", Run: ifOwn(own, runPullGit)},
		{Name: "code_owners", Run: ifOwn(own, runCodeOwners)},
		{Name: "auto_merge", Run: ifOwn(own, runAutoMerge)},
		{Name: "threads", Run: ifOwn(own, runThreads)},
		{Name: "counts", Run: ifOwn(own, runCounts)},
		{Name: "total_comments", Run: ifOwn(own, runTotalComments)},
		{Name: "reviews", Runs: rules, Run: runReviews},
		{Name: "updated_at", Run: runBumps(m.wiring.Bumps)},
		{Name: "mergeable", Run: ifOwn(own, runMergeability)},
		{Name: "checks_gate", Runs: types.Runs(func(r typetable.Row) bool { return r.Gate }), Run: runChecksGate},
		{Name: "deleted_labels", Run: ifOwn(own, runDeletedLabels)},
		{Name: "deleted_milestones", Run: ifOwn(own, runDeletedMilestones)},
		{Name: "issue_types_cleared", Run: runIssueTypesCleared},
		{Name: "collaborator_unassigned", Run: runCollaboratorUnassigned},
		{Name: "mentions", Run: ifOwn(own, runMentions)},
		{Name: "closing_refs", Run: ifOwn(own, runClosingRefs)},
		{Name: "on_behalf_of", Run: ifOwn(own, runOnBehalf)},
		{Name: "latest_push", Run: runLatestPush},
		{Name: "workflow_files", Run: runWorkflowFiles},
	}
	if !m.everywhere {
		return systems
	}
	for i, s := range systems {
		systems[i].Runs = nil
		systems[i].Run = func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
			return s.Run(context.WithValue(ctx, everywhereKey{}, true), tx, ev)
		}
	}
	return systems
}

// feature is one part of the domain: its event types' applies and bump rules,
// and its tables.
type feature = projection.Feature[rule]

// handler applies one event type.
type handler = projection.Handler

// handle adapts a typed apply function to a handler.
func handle[P eventlog.Payload](f func(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p P) error) handler {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		p, ok := ev.Payload.(P)
		if !ok {
			return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
		}
		return f(ctx, tx, ev, p)
	}
}

// exec runs a statement that must succeed.
func exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return nil
}

// execOne runs an apply statement that must change exactly one row: the log's
// validation guarantees its target exists, so finding none means the
// projection and the log disagree, which fails the tick (orgproj's rule).
func execOne(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: rows affected: %w", projection.ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: expected to change 1 row, changed %d rows", projection.ErrApply, n)
	}
	return nil
}

// queryAll is projection.QueryAll with this package's context.
func queryAll[T any](ctx context.Context, q projection.Querier, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	out, err := projection.QueryAll(ctx, q, scan, query, args...)
	if err != nil {
		return nil, fmt.Errorf("pull request projection: %w", err)
	}
	return out, nil
}

// one runs a query for a single value an apply needs; no row is the
// projection and the log disagreeing.
func one[T any](ctx context.Context, q rowQuerier, query string, args ...any) (T, error) {
	var v T
	if err := q.QueryRowContext(ctx, query, args...).Scan(&v); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return v, fmt.Errorf("%w: lookup found no row", projection.ErrApply)
		}
		return v, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return v, nil
}

// scanErr wraps a failed row scan.
func scanErr(err error) error {
	if err != nil {
		return fmt.Errorf("%w: scan: %w", projection.ErrDatabase, err)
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

func ts(ev eventlog.Event) string { return projection.FormatTime(ev.At) }

// ifOwn runs a system only for this module's own event types.
func ifOwn(own func(eventlog.Event) bool, run func(context.Context, *sql.Tx, eventlog.Event) error) func(context.Context, *sql.Tx, eventlog.Event) error {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		if !own(ev) {
			return nil
		}
		return run(ctx, tx, ev)
	}
}
