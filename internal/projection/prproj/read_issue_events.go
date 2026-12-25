package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The issue event reads (card 099, docs/domain-issues.md#events-and-the-timeline):
// an issue's events, a repository's, one event, and an issue's timeline (its
// events and comments in the order they happened). Each starts from a read
// the viewer's AccessKey bound (requireIssue, or eventFrom with
// orgproj.RepoVisible), so none shows a repository the viewer can't read.

// IssueEvent is one event on an issue or a pull request.
type IssueEvent struct {
	// ID is the event's own database ID, and Seq the sequence of the cause.
	ID, Seq int64
	// Kind is REST's name for the event ("labeled", "closed").
	Kind string
	// Issue is the issue the event is on.
	Issue IssueRef
	// Actor is who did it (the user mentioned or subscribed, for those).
	Actor orgproj.Account
	At    time.Time
	// User is the assignee, the requested reviewer or who enqueued it, nil for
	// other kinds.
	User *orgproj.Account
	// OtherID is the other issue of a link event (0 for other kinds), and
	// Other that issue as the viewer sees it: nil when they can't read it.
	OtherID int64
	Other   *Issue
	// Name is the label's name, the milestone's title, the type's name, the
	// lock reason, a rename's new title, a dismissal's message or why auto-merge
	// was disabled, or the branch of a merge queue; Color the
	// label's or the type's colour; Prev a rename's old title or a type
	// change's old type; Reason a close's state_reason ("" for null), a
	// dismissed review's state or auto-merge's reason code ("" where it isn't
	// known), or why it left a merge queue (prdomain.QueueExit); TypeID the type's database ID; CommitSHA a
	// merge's commit, or that of the group one had in a merge queue; ReviewID the dismissed review's ID.
	Name, Color, Prev, Reason string
	TypeID, ReviewID          int64
	CommitSHA                 string
	// RefID is what GraphQL's item points at that REST doesn't carry (card
	// 100): the label of a labeled or unlabeled event, the issue a close as
	// duplicate names, the comment a pin or unpin is of, the previous type
	// of a type change. It may name something deleted since.
	RefID int64
}

// nodeKinds are the node ID prefixes of the event kinds.
var nodeKinds = map[string]ids.Kind{ //nolint:gochecknoglobals // a constant table
	evClosed: ids.EventClosed, evReopened: ids.EventReopened, evLabeled: ids.EventLabeled, evUnlabeled: ids.EventUnlabeled,
	evMilestoned: ids.EventMilestoned, evDemilestoned: ids.EventDemilestoned, evAssigned: ids.EventAssigned, evUnassigned: ids.EventUnassigned,
	evLocked: ids.EventLocked, evUnlocked: ids.EventUnlocked, evRenamed: ids.EventRenamed, evMentioned: ids.EventMentioned,
	evSubscribed: ids.EventSubscribed, evUnsubscribed: ids.EventUnsubscribed, evCommentDeleted: ids.EventCommentDeleted, evCommentPinned: ids.EventCommentPinned,
	evCommentUnpinned: ids.EventCommentUnpinned, evTypeAdded: ids.EventTypeAdded, evTypeChanged: ids.EventTypeChanged,
	evTypeRemoved: ids.EventTypeRemoved, evBlockedByAdded: ids.EventBlockedByAdded, evBlockedByRemoved: ids.EventBlockedByRemoved,
	evBlockingAdded: ids.EventBlockingAdded, evBlockingRemoved: ids.EventBlockingRemoved, evSubIssueAdded: ids.EventSubIssueAdded,
	evSubIssueRemoved: ids.EventSubIssueRemoved, evParentIssueAdded: ids.EventParentIssueAdded, evParentIssueRemoved: ids.EventParentIssueRemoved,
	evMerged: ids.EventMerged, evPinned: ids.EventPinned, evUnpinned: ids.EventUnpinned, evReviewRequested: ids.EventReviewRequested,
	evReviewRequestRemoved: ids.EventReviewRequestRemoved, evReadyForReview: ids.EventReadyForReview, evConvertToDraft: ids.EventConvertToDraft,
	evHeadRefDeleted: ids.EventHeadRefDeleted, evReviewDismissed: ids.EventReviewDismissed,
	evBaseRefChanged: ids.EventBaseRefChanged, evHeadRefForcePushed: ids.EventHeadRefForcePushed, evBaseRefForcePushed: ids.EventBaseRefForcePushed,
	evAutoMergeEnabled: ids.EventAutoMergeEnabled, evAutoSquashEnabled: ids.EventAutoSquashEnabled,
	evAutoRebaseEnabled: ids.EventAutoRebaseEnabled, evAutoMergeDisabled: ids.EventAutoMergeDisabled,
	evAddedToQueue: ids.EventAddedToMergeQueue, evRemovedFromQueue: ids.EventRemovedFromMergeQueue,
	evAutoBaseChanged: ids.EventAutomaticBaseChangeSucceeded,
}

// NodeID is the event's node ID, "" for a kind the twin doesn't give one
// (transferred).
func (e IssueEvent) NodeID() string {
	kind, ok := nodeKinds[e.Kind]
	if !ok {
		return ""
	}
	return ids.NodeEvent(kind, e.Issue.RepoID, e.Issue.ID, e.ID)
}

// eventAt is an event e's time as a read sees it.
const eventAt = `CASE WHEN e.lands_at <= ` + projection.ReadNow + ` THEN e.lands_at ELSE e.created_at END`

// eventColumns is the issue_events row a read takes, with the issue's
// reference, in scanEvent's order.
const eventColumns = `e.id, e.seq, e.kind, e.actor_id, ` + eventAt + `, e.user_id, e.other_id, e.name, e.color, e.prev, e.type_id, e.state_reason, e.commit_sha, e.review_id, e.ref_id,
	i.id, i.repo_id, o.login || '/' || r.name, i.number, COALESCE(i.pull_id, 0)`

// eventFrom joins an event to its issue and a viewer to the repositories they
// can see. It has one bind argument, orgproj.AccessKey.
const eventFrom = `FROM issue_events e JOIN issues i ON i.id = e.issue_id JOIN repos r ON r.id = i.repo_id JOIN actors o ON o.id = r.owner_id` + orgproj.ViewerJoin

type eventRow struct {
	IssueEvent
	actorID, userID, otherID, typeID, reviewID, refID sql.NullInt64
	at                                                string
	name, color, prev, reason, sha                    sql.NullString
}

func scanEvent(scan func(dest ...any) error) (eventRow, error) {
	var x eventRow
	err := scan(&x.ID, &x.Seq, &x.Kind, &x.actorID, &x.at, &x.userID, &x.otherID, &x.name, &x.color, &x.prev, &x.typeID, &x.reason, &x.sha, &x.reviewID, &x.refID,
		&x.Issue.ID, &x.Issue.RepoID, &x.Issue.Repo, &x.Issue.Number, &x.Issue.PullID)
	return x, scanErr(err)
}

// event turns a row into an IssueEvent, reading its actor, user and other
// issue.
func (e *env) event(ctx context.Context, x eventRow) (IssueEvent, error) {
	ev := x.IssueEvent
	var err error
	if ev.Actor, err = e.account(ctx, x.actorID.Int64); err != nil {
		return IssueEvent{}, err
	}
	if ev.At, err = parseTime(x.at, "created_at", ev.ID); err != nil {
		return IssueEvent{}, err
	}
	if ev.User, err = e.optionalAccount(ctx, x.userID); err != nil {
		return IssueEvent{}, err
	}
	ev.Name, ev.Color, ev.Prev, ev.Reason, ev.CommitSHA = x.name.String, x.color.String, x.prev.String, x.reason.String, x.sha.String
	ev.TypeID, ev.ReviewID, ev.OtherID, ev.RefID = x.typeID.Int64, x.reviewID.Int64, x.otherID.Int64, x.refID.Int64
	if x.otherID.Valid {
		others, err := e.visibleIssues(ctx, []int64{x.otherID.Int64})
		if err != nil {
			return IssueEvent{}, err
		}
		if len(others) == 1 {
			ev.Other = &others[0]
		}
	}
	return ev, nil
}

// events lists the events the conditions select, in the order of the ID.
func (e *env) events(ctx context.Context, conds []string, args []any, descending bool, page projection.PageArgs) (projection.Paged[IssueEvent], error) {
	spec := projection.Spec[eventRow]{
		Select: eventColumns, From: eventFrom, Where: append([]string{orgproj.RepoVisible}, conds...),
		Args: append([]any{orgproj.AccessKey(ctx, e.v)}, args...), ID: "e.id", Descending: descending, Page: page, Scan: scanEvent,
	}
	paged, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return projection.Paged[IssueEvent]{}, fmt.Errorf("list issue events: %w", err)
	}
	return mapPaged(paged, func(x eventRow) (IssueEvent, error) { return e.event(ctx, x) })
}

// IssueEvents lists an issue's events, oldest first, or ErrNotFound if the
// viewer can't read the issue.
func (r *Reader) IssueEvents(ctx context.Context, v Viewer, issueID int64, page projection.PageArgs) (projection.Paged[IssueEvent], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[IssueEvent]{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return projection.Paged[IssueEvent]{}, err
	}
	return e.events(ctx, []string{`e.issue_id = ?`}, []any{issueID}, false, page)
}

// RepoIssueEvents lists the events of every issue and pull request of the
// repository "owner/name", newest first. An unknown or hidden repository is
// ErrNotFound.
func (r *Reader) RepoIssueEvents(ctx context.Context, v Viewer, repo string, page projection.PageArgs) (projection.Paged[IssueEvent], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[IssueEvent]{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return projection.Paged[IssueEvent]{}, err
	}
	return e.events(ctx, []string{`i.repo_id = ?`}, []any{repoID}, true, page)
}

// IssueEventByID is the event of that ID in the repository "owner/name", or
// ErrNotFound if there is none, it is in another repository or the viewer
// can't read it.
func (r *Reader) IssueEventByID(ctx context.Context, v Viewer, repo string, id int64) (IssueEvent, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return IssueEvent{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return IssueEvent{}, err
	}
	page, err := e.events(ctx, []string{`i.repo_id = ?`, `e.id = ?`}, []any{repoID, id}, false, projection.PageArgs{Size: 1})
	if err != nil {
		return IssueEvent{}, err
	}
	if len(page.Items) == 0 {
		return IssueEvent{}, fmt.Errorf("%w: issue event %d", ErrNotFound, id)
	}
	return page.Items[0], nil
}

// TimelineItem is one entry of an issue's timeline: an event, or a comment,
// or on a pull request's a review, a review thread (card 128b) or a commit
// (card 128).
type TimelineItem struct {
	Event   *IssueEvent
	Comment *IssueComment
	Review  *Review
	Thread  *Thread
	Commit  *PullCommit
}

// IssueTimeline lists an issue's timeline (IssueTimelineItems) a page at
// REST's offset at a time, oldest first, or ErrNotFound if the viewer can't
// read the issue.
func (r *Reader) IssueTimeline(ctx context.Context, v Viewer, issueID int64, page projection.PageArgs) (projection.Paged[TimelineItem], error) {
	p, err := r.IssueTimelineItems(ctx, v, issueID, TimelineQuery{Skip: page.Offset, Page: projection.PageArgs{Size: page.Size}})
	return p.Paged, err
}

// eventByID reads one event of an issue the caller has checked.
func (e *env) eventByID(ctx context.Context, id int64) (IssueEvent, error) {
	page, err := e.events(ctx, []string{`e.id = ?`}, []any{id}, false, projection.PageArgs{Size: 1})
	if err != nil {
		return IssueEvent{}, err
	}
	if len(page.Items) == 0 {
		return IssueEvent{}, fmt.Errorf("%w: issue event %d", ErrNotFound, id)
	}
	return page.Items[0], nil
}
