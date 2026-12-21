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
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ErrPayload means an event's payload isn't the type registered for its event
// type, which the log prevents; it guards the handler table.
var ErrPayload = errors.New("unexpected payload type")

// Module is the pull request domain's projection module. Create one with New.
type Module struct {
	handlers map[eventlog.Type]handler
	bumps    map[eventlog.Type]rule // bump.go's table
}

var _ projection.Module = (*Module)(nil)

// New returns the pull request domain's module.
func New() *Module { return &Module{handlers: handlers(), bumps: bumpRules()} }

// Name implements projection.Module.
func (*Module) Name() string { return "pr" }

// Types implements projection.Module: every event type of prdomain.
func (m *Module) Types() []eventlog.Type { return slices.Sorted(maps.Keys(m.handlers)) }

// Schema implements projection.Module. It must come after orgproj's, whose
// tables it references.
func (*Module) Schema() []string { return schema() }

// Apply implements projection.Module.
func (m *Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	h, ok := m.handlers[ev.Type()]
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
	return recordIssueEvents(ctx, tx, ev, pre)
}

// Systems implements projection.Module. They run after the event is applied,
// in this order, each reading what the ones above it wrote:
//
//  1. initial_commits: a new auto-initialised repository (or a fork of one)
//     gets its initial commit and default branch, and default_labels: a new
//     repository (not a fork) gets GitHub's default labels. They react to the
//     organisation domain's events, so they run for those; the rest run only
//     for this module's events. repo_size: the size of a repository an event
//     added commits to (size.go).
//  2. pull_git: for every open pull request, the commits it spans, its changed
//     files, and the counts that come from them.
//  3. threads: whether each open pull request's review threads are outdated,
//     and the lines they sit on now.
//  4. counts: comment and review counts.
//  5. total_comments: totalCommentsCount, recounted only by the events that
//     recount it on GitHub (systems.go).
//  6. reviews: the approvals a push makes stale, and every pull request's
//     reviewDecision (decision.go). It runs for every event, because a
//     reviewer's permission, which the organisation domain changes, decides
//     whether their review counts.
//  7. updated_at: bumps, by the table in bump.go (one rule per event type),
//     delayed when the consistency settings say so.
//  8. mergeable: the test merge, made again after an open, reopen, base
//     change or a head or base move, and when mergeable reads null after it
//     (mergeable.go).
//     checks_gate: the base branch's checks rule's verdict on the head
//     (gate.go, card 145), after a status, a run, a rule, a branch move
//     and the pull request events the test merge follows.
//  9. deleted_labels: removes a label label_deleted marked, after the
//     updated_at system has bumped the pull requests that carried it.
//  10. issue_types_cleared: an organisation's issue type deleted
//     (orgdomain's issue_type_deleted) leaves the issues that had it with
//     none (card 091).
//  11. deleted_milestones: removes a milestone milestone_deleted marked,
//     after the updated_at system has bumped the issues in it (card 095).
//  12. mentions: the users an issue's, pull request's or comment's text
//     names, recorded for the issue lists' mentioned filters (card 093).
//  13. closing_refs: the issues a pull request's body says it closes
//     (card 130b, apply_closing.go), and on_behalf_of: the asked teams a
//     submitted review was made for (apply_on_behalf.go).
//
// The subscriptions a cause makes (an issue's author, commenters, assignees
// and mentioned users) are written with the event itself
// (apply_issue_subscription.go), as its issue events are.
func (m *Module) Systems() []projection.System {
	own := func(ev eventlog.Event) bool { _, ok := m.handlers[ev.Type()]; return ok }
	return []projection.System{
		{Name: "initial_commits", Run: runInitialCommits},
		{Name: "default_labels", Run: runDefaultLabels},
		{Name: "repo_size", Run: runRepoSize},
		{Name: "pull_git", Run: ifOwn(own, runPullGit)},
		{Name: "threads", Run: ifOwn(own, runThreads)},
		{Name: "counts", Run: ifOwn(own, runCounts)},
		{Name: "total_comments", Run: ifOwn(own, runTotalComments)},
		{Name: "reviews", Run: runReviews},
		{Name: "updated_at", Run: runBumps(m.bumps)},
		{Name: "mergeable", Run: ifOwn(own, runMergeability)},
		{Name: "checks_gate", Run: ifOwn(own, runChecksGate)},
		{Name: "deleted_labels", Run: ifOwn(own, runDeletedLabels)},
		{Name: "deleted_milestones", Run: ifOwn(own, runDeletedMilestones)},
		{Name: "issue_types_cleared", Run: runIssueTypesCleared},
		{Name: "mentions", Run: ifOwn(own, runMentions)},
		{Name: "closing_refs", Run: ifOwn(own, runClosingRefs)},
		{Name: "on_behalf_of", Run: ifOwn(own, runOnBehalf)},
	}
}

// handler applies one event type.
type handler func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error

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

// handlers has one entry for every event type prdomain owns; a test checks it
// against prdomain's Payloads.
func handlers() map[eventlog.Type]handler {
	h := map[eventlog.Type]handler{
		prdomain.TypeLabelCreated:           handle(applyLabelCreated),
		prdomain.TypeLabelChanged:           handle(applyLabelChanged),
		prdomain.TypeLabelDeleted:           handle(applyLabelDeleted),
		prdomain.TypeMilestoneCreated:       handle(applyMilestoneCreated),
		prdomain.TypeMilestoneChanged:       handle(applyMilestoneChanged),
		prdomain.TypeMilestoneDeleted:       handle(applyMilestoneDeleted),
		prdomain.TypeReviewRuleSet:          handle(applyReviewRuleSet),
		prdomain.TypeCommitsPushed:          handle(applyCommitsPushed),
		prdomain.TypeIssueOpened:            handle(applyIssueOpened),
		prdomain.TypeIssueEdited:            handle(applyIssueEdited),
		prdomain.TypeIssueClosed:            handle(applyIssueClosed),
		prdomain.TypeIssueReopened:          handle(applyIssueReopened),
		prdomain.TypeIssueReasonChanged:     handle(applyIssueReasonChanged),
		prdomain.TypeIssueTypeChanged:       handle(applyIssueTypeChanged),
		prdomain.TypePROpened:               handle(applyPROpened),
		prdomain.TypePREdited:               handle(applyPREdited),
		prdomain.TypePRClosed:               handle(applyPRClosed),
		prdomain.TypePRReopened:             handle(applyPRReopened),
		prdomain.TypePRMerged:               handle(applyPRMerged),
		prdomain.TypePRReadyForReview:       handle(applyPRReady),
		prdomain.TypePRConvertedToDraft:     handle(applyPRDraft),
		prdomain.TypeIssueLabeled:           handle(applyIssueLabeled),
		prdomain.TypeIssueUnlabeled:         handle(applyIssueUnlabeled),
		prdomain.TypeIssueMilestoned:        handle(applyIssueMilestoned),
		prdomain.TypeIssueDemilestoned:      handle(applyIssueDemilestoned),
		prdomain.TypeIssueAssigned:          handle(applyIssueAssigned),
		prdomain.TypeIssueUnassigned:        handle(applyIssueUnassigned),
		prdomain.TypePRReviewRequested:      handle(applyPRReviewRequested),
		prdomain.TypePRReviewRequestRemoved: handle(applyPRReviewRequestRemoved),
		prdomain.TypeIssueLocked:            handle(applyIssueLocked),
		prdomain.TypeIssueUnlocked:          handle(applyIssueUnlocked),
		prdomain.TypeIssueDeleted:           handle(applyIssueDeleted),
		prdomain.TypeIssueTransferred:       handle(applyIssueTransferred),
		prdomain.TypeHeadRefDeleted:         handle(applyHeadRefDeleted),
		prdomain.TypeIssueCommentPosted:     handle(applyIssueCommentPosted),
		prdomain.TypeIssueCommentEdited:     handle(applyIssueCommentEdited),
		prdomain.TypeIssueCommentDeleted:    handle(applyIssueCommentDeleted),
		prdomain.TypeIssueCommentPinned:     handle(applyIssueCommentPinned),
		prdomain.TypeIssueCommentUnpinned:   handle(applyIssueCommentUnpinned),
		prdomain.TypeCommentMinimized:       handle(applyCommentMinimized),
		prdomain.TypeCommentUnminimized:     handle(applyCommentUnminimized),
		prdomain.TypeReviewSubmitted:        handle(applyReviewSubmitted),
		prdomain.TypeReviewStarted:          handle(applyReviewStarted),
		prdomain.TypeReviewDeleted:          handle(applyReviewDeleted),
		prdomain.TypeReviewCommentDrafted:   handle(applyReviewCommentDrafted),
		prdomain.TypeReviewDismissed:        handle(applyReviewDismissed),
		prdomain.TypeReviewEdited:           handle(applyReviewEdited),
		prdomain.TypeReviewThreadResolved:   handle(applyThreadResolved),
		prdomain.TypeReviewThreadUnresolved: handle(applyThreadUnresolved),
		prdomain.TypeReviewCommentEdited:    handle(applyReviewCommentEdited),
		prdomain.TypeReviewCommentDeleted:   handle(applyReviewCommentDeleted),
		prdomain.TypeReactionAdded:          handle(applyReactionAdded),
		prdomain.TypeReactionRemoved:        handle(applyReactionRemoved),
	}
	for _, more := range []map[eventlog.Type]handler{linkHandlers(), gitObjectHandlers(), branchHandlers(), subscriptionHandlers(), fileViewHandlers(), statusHandlers(), checkHandlers(), checkSuiteHandlers(), ruleHandlers()} {
		maps.Copy(h, more)
	}
	return h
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
func one[T any](ctx context.Context, tx *sql.Tx, query string, args ...any) (T, error) {
	var v T
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&v); err != nil {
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
