package graphql

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Issue.timelineItems (card 100, docs/domain-issues.md#events-and-the-timeline):
// the events the projection wrote for each cause (card 099) and the issue's
// comments, as the item types GraphQL names them. Captured in issues-graphql
// (150 to 152): the item types, with itemTypes, first and last, and
// totalCount counting only the kinds asked for. Believed: every type's
// other fields, since, skip, filteredCount and pageCount, and a mentioned or
// comment-deleted event's databaseId being the event's own ID. Not served:
// the connection's updatedAt (what GitHub means by it is not recorded), a
// transferred event (as REST's: where GitHub puts it is not recorded), the
// intent fields, and the item types for projects and issue fields, which the
// twin doesn't model. ReferencedEvent, ConnectedEvent, DisconnectedEvent,
// CrossReferencedEvent, MarkedAsDuplicateEvent and UnmarkedAsDuplicateEvent
// have every field implemented and no cause, so they never appear; card 101
// gave UnsubscribedEvent its cause (an explicit unsubscribe).

// The event kinds the timeline names, as REST does.
const (
	evAssigned         = "assigned"
	evUnassigned       = "unassigned"
	evBlockedByAdded   = "blocked_by_added"
	evBlockedByRemoved = "blocked_by_removed"
	evBlockingAdded    = "blocking_added"
	evBlockingRemoved  = "blocking_removed"
	evClosed           = "closed"
	evReopened         = "reopened"
	evCommentDeleted   = "comment_deleted"
	evDemilestoned     = "demilestoned"
	evMilestoned       = "milestoned"
	evCommentPinned    = "issue_comment_pinned"
	evCommentUnpinned  = "issue_comment_unpinned"
	evTypeAdded        = "issue_type_added"
	evTypeChanged      = "issue_type_changed"
	evTypeRemoved      = "issue_type_removed"
	evLabeled          = "labeled"
	evUnlabeled        = "unlabeled"
	evLocked           = "locked"
	evUnlocked         = "unlocked"
	evMentioned        = "mentioned"
	evParentAdded      = "parent_issue_added"
	evParentRemoved    = "parent_issue_removed"
	evPinned           = "pinned"
	evUnpinned         = "unpinned"
	evRenamed          = "renamed"
	evSubIssueAdded    = "sub_issue_added"
	evSubIssueRemoved  = "sub_issue_removed"
	evSubscribed       = "subscribed"
	evUnsubscribed     = "unsubscribed"
	evTransferred      = "transferred"
)

// timelineKinds are the REST event kinds each item type is, by its itemTypes
// name; an item type with no kind has no cause in the twin.
var timelineKinds = map[model.IssueTimelineItemsItemType][]string{ //nolint:gochecknoglobals // a constant table
	model.IssueTimelineItemsItemTypeAssignedEvent: {evAssigned}, model.IssueTimelineItemsItemTypeUnassignedEvent: {evUnassigned},
	model.IssueTimelineItemsItemTypeBlockedByAddedEvent: {evBlockedByAdded}, model.IssueTimelineItemsItemTypeBlockedByRemovedEvent: {evBlockedByRemoved},
	model.IssueTimelineItemsItemTypeBlockingAddedEvent: {evBlockingAdded}, model.IssueTimelineItemsItemTypeBlockingRemovedEvent: {evBlockingRemoved},
	model.IssueTimelineItemsItemTypeClosedEvent: {evClosed}, model.IssueTimelineItemsItemTypeReopenedEvent: {evReopened},
	model.IssueTimelineItemsItemTypeCommentDeletedEvent:       {evCommentDeleted},
	model.IssueTimelineItemsItemTypeDemilestonedEvent:         {evDemilestoned},
	model.IssueTimelineItemsItemTypeMilestonedEvent:           {evMilestoned},
	model.IssueTimelineItemsItemTypeIssueCommentPinnedEvent:   {evCommentPinned},
	model.IssueTimelineItemsItemTypeIssueCommentUnpinnedEvent: {evCommentUnpinned},
	model.IssueTimelineItemsItemTypeIssueTypeAddedEvent:       {evTypeAdded}, model.IssueTimelineItemsItemTypeIssueTypeChangedEvent: {evTypeChanged},
	model.IssueTimelineItemsItemTypeIssueTypeRemovedEvent: {evTypeRemoved},
	model.IssueTimelineItemsItemTypeLabeledEvent:          {evLabeled}, model.IssueTimelineItemsItemTypeUnlabeledEvent: {evUnlabeled},
	model.IssueTimelineItemsItemTypeLockedEvent: {evLocked}, model.IssueTimelineItemsItemTypeUnlockedEvent: {evUnlocked},
	model.IssueTimelineItemsItemTypeMentionedEvent:        {evMentioned},
	model.IssueTimelineItemsItemTypeParentIssueAddedEvent: {evParentAdded}, model.IssueTimelineItemsItemTypeParentIssueRemovedEvent: {evParentRemoved},
	model.IssueTimelineItemsItemTypePinnedEvent: {evPinned}, model.IssueTimelineItemsItemTypeUnpinnedEvent: {evUnpinned},
	model.IssueTimelineItemsItemTypeRenamedTitleEvent:  {evRenamed},
	model.IssueTimelineItemsItemTypeSubIssueAddedEvent: {evSubIssueAdded}, model.IssueTimelineItemsItemTypeSubIssueRemovedEvent: {evSubIssueRemoved},
	model.IssueTimelineItemsItemTypeSubscribedEvent:  {evSubscribed},
	model.IssueTimelineItemsItemTypeTransferredEvent: {evTransferred},
	// No cause yet: these never appear.
	model.IssueTimelineItemsItemTypeConnectedEvent: nil, model.IssueTimelineItemsItemTypeDisconnectedEvent: nil,
	model.IssueTimelineItemsItemTypeCrossReferencedEvent: nil, model.IssueTimelineItemsItemTypeReferencedEvent: nil,
	model.IssueTimelineItemsItemTypeMarkedAsDuplicateEvent: nil, model.IssueTimelineItemsItemTypeUnmarkedAsDuplicateEvent: nil,
	model.IssueTimelineItemsItemTypeUnsubscribedEvent: {evUnsubscribed},
	model.IssueTimelineItemsItemTypeUserBlockedEvent:  nil,
}

// timelineQuery reads the arguments as a query of the projection.
func timelineQuery(itemTypes []model.IssueTimelineItemsItemType, since *string, skip *int) (prproj.TimelineQuery, error) {
	var q prproj.TimelineQuery
	if itemTypes != nil {
		if len(itemTypes) == 0 {
			return q, notImplementedArg("Issue.timelineItems(itemTypes: [])")
		}
		q.Filter = true
		for _, t := range itemTypes {
			if t == model.IssueTimelineItemsItemTypeIssueComment {
				q.Comments = true
				continue
			}
			kinds, ok := timelineKinds[t]
			if !ok {
				return q, notImplementedArg("Issue.timelineItems(itemTypes: " + string(t) + ")")
			}
			q.Kinds = append(q.Kinds, kinds...)
		}
	}
	if since != nil {
		at, err := time.Parse(time.RFC3339, *since)
		if err != nil {
			return q, newError(ErrArgument, typeArgumentError, "Variable $since of type DateTime was provided invalid value")
		}
		q.Since = &at
	}
	if skip != nil {
		if *skip < 0 {
			return q, newError(ErrPagination, typeInvalidPagination, "`skip` on the `timelineItems` connection cannot be less than zero.")
		}
		q.Skip = *skip
	}
	return q, nil
}

// TimelineItems is the issue's timeline, oldest first.
func (ir issueResolver) TimelineItems(ctx context.Context, obj *model.Issue, after, before *string, first *int, itemTypes []model.IssueTimelineItemsItemType, last *int, since *string, skip *int) (*model.IssueTimelineItemsConnection, error) {
	id, err := issueIDOfModel(obj)
	if err != nil {
		return nil, err
	}
	q, err := timelineQuery(itemTypes, since, skip)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	conv := timelineConverter{ctx: ctx, r: ir.r, issue: obj, subject: obj}
	return serve(ctx, prArgs(first, last, after, before, "timelineItems"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.TimelineItem], error) {
			q.Page = p
			page, err := ir.r.pulls.IssueTimelineItems(ctx, v, id, q)
			if err != nil {
				return projection.Paged[prproj.TimelineItem]{}, fmt.Errorf("timeline: %w", err)
			}
			conv.window = page.Window
			return page.Paged, nil
		},
		func(page projection.Paged[prproj.TimelineItem], fault bool) (*model.IssueTimelineItemsConnection, error) {
			c := &model.IssueTimelineItemsConnection{
				TotalCount: page.Total, FilteredCount: conv.window, PageCount: len(page.Items), PageInfo: pageInfo(page),
			}
			if fault {
				c.FilteredCount, c.PageCount = 0, 0
				return c, nil
			}
			c.Nodes, c.Edges = []model.IssueTimelineItems{}, []*model.IssueTimelineItemsEdge{}
			for i, it := range page.Items {
				n, err := conv.item(it)
				if err != nil {
					return nil, err
				}
				c.Nodes = append(c.Nodes, n)
				c.Edges = append(c.Edges, &model.IssueTimelineItemsEdge{Cursor: page.Cursors[i], Node: n})
			}
			return c, nil
		})
}

// timelineSubject is what an issue's or a pull request's events name as
// the thing labeled, closed, assigned and so on: both are each of these.
type timelineSubject interface {
	model.Labelable
	model.Closable
	model.Assignable
	model.MilestoneItem
	model.Lockable
	model.RenamedTitleSubject
	model.Subscribable
}

// timelineConverter turns the items of one timeline into GraphQL's: an
// issue's (issue set) or a pull request's (pull set).
type timelineConverter struct {
	ctx     context.Context //nolint:containedctx // lives for one field's resolution
	r       *Resolver
	issue   *model.Issue
	pull    *model.PullRequest
	pr      *prproj.Pull
	subject timelineSubject
	window  int
}

func (c *timelineConverter) item(it prproj.TimelineItem) (model.IssueTimelineItems, error) {
	if it.Comment != nil {
		return issueCommentModel(*it.Comment), nil
	}
	n, err := c.event(*it.Event)
	if err != nil {
		return nil, err
	}
	item, ok := n.(model.IssueTimelineItems)
	if !ok {
		return nil, notImplementedArg("Issue.timelineItems of a " + it.Event.Kind + " event")
	}
	return item, nil
}

// eventURL is the page of an event on its issue, where it is linked.
func eventURL(ev prproj.IssueEvent) (url, path string) {
	path = ev.Issue.WebPath() + "#event-" + strconv.FormatInt(ev.ID, 10)
	return webURL + strings.TrimPrefix(path, "/"), path
}

// issueByID is an issue as the viewer sees it, nil if they can't read it or
// it is a pull request (no Issue here).
func (c *timelineConverter) issueByID(id int64) (*model.Issue, error) {
	v := viewerOf(c.ctx)
	is, err := c.r.pulls.LinkedIssue(c.ctx, v, id)
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && is.IsPull()) {
		return nil, nil //nolint:nilnil // null: gone or unreadable
	}
	if err != nil {
		return nil, fmt.Errorf("twin: timeline issue: %w", err)
	}
	return issueModel(is, v)
}

// eventHead is what every event has: its node ID, time and actor.
type eventHead struct {
	id, at string
	actor  model.Actor
}

// event is an event as GraphQL's item type for it, which is an item of an
// issue's timeline, a pull request's, or both.
func (c *timelineConverter) event(ev prproj.IssueEvent) (any, error) {
	h := eventHead{id: ev.NodeID(), at: timestamp(ev.At), actor: actorModel(ev.Actor)}
	switch ev.Kind {
	case evClosed, evReopened:
		return c.stateEvent(ev, h)
	case evLabeled, evUnlabeled:
		label, err := c.label(ev)
		if err != nil {
			return nil, err
		}
		if ev.Kind == evLabeled {
			return &model.LabeledEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Label: label, Labelable: c.subject}, nil
		}
		return &model.UnlabeledEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Label: label, Labelable: c.subject}, nil
	case evMilestoned, evDemilestoned, evRenamed, evLocked, evUnlocked, evPinned, evUnpinned, evAssigned, evUnassigned:
		return c.facetEvent(ev, h)
	case evMentioned, evSubscribed, evUnsubscribed, evCommentDeleted, evCommentPinned, evCommentUnpinned:
		return c.discussionEvent(ev, h)
	case evTypeAdded, evTypeChanged, evTypeRemoved:
		return c.typeEvent(ev, h.id, h.at, h.actor)
	case evSubIssueAdded, evSubIssueRemoved, evParentAdded, evParentRemoved, evBlockedByAdded, evBlockedByRemoved, evBlockingAdded, evBlockingRemoved:
		return c.linkEvent(ev, h.id, h.at, h.actor)
	}
	if c.pull != nil {
		return c.pullEvent(ev, h)
	}
	return nil, notImplementedArg("Issue.timelineItems of a " + ev.Kind + " event")
}

// stateEvent is a close or a reopen.
func (c *timelineConverter) stateEvent(ev prproj.IssueEvent, h eventHead) (any, error) {
	if ev.Kind == evReopened {
		reason := model.IssueStateReasonReopened
		return &model.ReopenedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Closable: c.subject, StateReason: &reason}, nil
	}
	reason := model.IssueStateReasonCompleted
	switch ev.Reason {
	case "not_planned":
		reason = model.IssueStateReasonNotPlanned
	case "duplicate":
		reason = model.IssueStateReasonDuplicate
	}
	url, path := eventURL(ev)
	out := &model.ClosedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Closable: c.subject, StateReason: &reason, URL: url, ResourcePath: path}
	if ev.RefID != 0 {
		dup, err := c.duplicate(ev.RefID)
		if err != nil {
			return nil, err
		}
		out.DuplicateOf = dup
	}
	return out, nil
}

// facetEvent is an event of the issue's milestone, title, lock, pin or
// assignee.
func (c *timelineConverter) facetEvent(ev prproj.IssueEvent, h eventHead) (any, error) {
	is := c.subject
	switch ev.Kind {
	case evMilestoned:
		return &model.MilestonedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, MilestoneTitle: ev.Name, Subject: is}, nil
	case evDemilestoned:
		return &model.DemilestonedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, MilestoneTitle: ev.Name, Subject: is}, nil
	case evAssigned:
		return &model.AssignedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Assignable: is, Assignee: assigneeModel(*ev.User)}, nil
	case evUnassigned:
		return &model.UnassignedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Assignable: is, Assignee: assigneeModel(*ev.User)}, nil
	case evLocked:
		var raw *string
		if ev.Name != "" {
			raw = &ev.Name
		}
		reason, err := lockReason(raw)
		if err != nil {
			return nil, err
		}
		return &model.LockedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, LockReason: reason, Lockable: is}, nil
	case evUnlocked:
		return &model.UnlockedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Lockable: is}, nil
	case evRenamed:
		return &model.RenamedTitleEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, CurrentTitle: ev.Name, PreviousTitle: ev.Prev, Subject: is}, nil
	}
	if c.issue == nil {
		return nil, notImplementedArg("PullRequest.timelineItems of a " + ev.Kind + " event")
	}
	if ev.Kind == evPinned {
		return &model.PinnedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Issue: c.issue}, nil
	}
	return &model.UnpinnedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Issue: c.issue}, nil
}

// discussionEvent is a mention, a subscription, a comment deleted, or a
// comment pinned or unpinned.
func (c *timelineConverter) discussionEvent(ev prproj.IssueEvent, h eventHead) (any, error) {
	switch ev.Kind {
	case evMentioned:
		return &model.MentionedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, DatabaseID: intp(ev.ID)}, nil
	case evSubscribed:
		return &model.SubscribedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Subscribable: c.subject}, nil
	case evUnsubscribed:
		return &model.UnsubscribedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Subscribable: c.subject}, nil
	case evCommentDeleted:
		out := &model.CommentDeletedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, DatabaseID: intp(ev.ID)}
		if ev.User != nil {
			out.DeletedCommentAuthor = actorModel(*ev.User)
		}
		return out, nil
	}
	var comment *model.IssueComment
	cm, err := c.r.pulls.IssueCommentByID(c.ctx, viewerOf(c.ctx), ev.RefID)
	switch {
	case err == nil:
		comment = issueCommentModel(cm)
	case !errors.Is(err, prproj.ErrNotFound):
		return nil, fmt.Errorf("twin: the event's comment: %w", err)
	}
	if ev.Kind == evCommentPinned {
		return &model.IssueCommentPinnedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, IssueComment: comment}, nil
	}
	return &model.IssueCommentUnpinnedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, IssueComment: comment}, nil
}

// label is the label of a labeled or unlabeled event. One deleted since is
// still the event's (captured: issues-graphql 150, GitHub's timeline names
// it): the twin keeps its ID, name and colour on the event, so it has those
// and the paths, and none of the rest (Label.description, isDefault and the
// times are not implemented for it, deletedLabel).
func (c *timelineConverter) label(ev prproj.IssueEvent) (*model.Label, error) {
	l, err := c.r.pulls.RepoLabelByID(c.ctx, viewerOf(c.ctx), ev.Issue.Repo, ev.RefID)
	switch {
	case err == nil:
		return labelModel(l), nil
	case !errors.Is(err, prproj.ErrNotFound):
		return nil, fmt.Errorf("twin: the event's label: %w", err)
	}
	l = prproj.Label{ID: ev.RefID, RepoID: ev.Issue.RepoID, Repo: ev.Issue.Repo, Name: ev.Name, Color: ev.Color}
	m := labelModel(l)
	m.CreatedAt, m.UpdatedAt = nil, nil // what marks it (deletedLabel)
	return m, nil
}

// deletedLabel says whether a label model is one made from an event, whose
// label has been deleted: it has no creation time.
func deletedLabel(l *model.Label) bool { return l.CreatedAt == nil }

func (labelResolver) CreatedAt(_ context.Context, obj *model.Label) (*string, error) {
	if deletedLabel(obj) {
		return nil, notImplementedArg("Label.createdAt of a deleted label")
	}
	return obj.CreatedAt, nil
}

func (labelResolver) UpdatedAt(_ context.Context, obj *model.Label) (*string, error) {
	if deletedLabel(obj) {
		return nil, notImplementedArg("Label.updatedAt of a deleted label")
	}
	return obj.UpdatedAt, nil
}

func (labelResolver) Description(_ context.Context, obj *model.Label) (*string, error) {
	if deletedLabel(obj) {
		return nil, notImplementedArg("Label.description of a deleted label")
	}
	return obj.Description, nil
}

func (labelResolver) IsDefault(_ context.Context, obj *model.Label) (bool, error) {
	if deletedLabel(obj) {
		return false, notImplementedArg("Label.isDefault of a deleted label")
	}
	return obj.IsDefault, nil
}

// duplicate is the issue or pull request a close names as the original.
func (c *timelineConverter) duplicate(id int64) (model.IssueOrPullRequest, error) {
	v := viewerOf(c.ctx)
	is, err := c.r.pulls.LinkedIssue(c.ctx, v, id)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // gone or unreadable
	}
	if err != nil {
		return nil, fmt.Errorf("twin: the duplicated issue: %w", err)
	}
	if is.IsPull() {
		return pullModel(*is.Pull, v)
	}
	return issueModel(is, v)
}

// typeEvent is an issue-type event: the type is the organisation's, read
// now (null if it is deleted).
func (c *timelineConverter) typeEvent(ev prproj.IssueEvent, id, at string, act model.Actor) (model.IssueTimelineItems, error) {
	v := viewerOf(c.ctx)
	is, err := c.r.pulls.IssueByID(c.ctx, v, ev.Issue.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the event's issue: %w", err)
	}
	read := func(typeID int64) (*model.IssueType, error) {
		if typeID == 0 {
			return nil, nil //nolint:nilnil // none
		}
		t, err := c.r.reader.IssueTypeByID(c.ctx, is.Repository.Owner.ID, typeID)
		if err != nil {
			if errors.Is(err, prproj.ErrNotFound) {
				return nil, nil //nolint:nilnil // deleted since
			}
			return nil, fmt.Errorf("twin: the event's type: %w", err)
		}
		return issueTypeModel(t), nil
	}
	cur, err := read(ev.TypeID)
	if err != nil {
		return nil, err
	}
	switch ev.Kind {
	case evTypeAdded:
		return &model.IssueTypeAddedEvent{ID: id, CreatedAt: at, Actor: act, IssueType: cur}, nil
	case evTypeRemoved:
		return &model.IssueTypeRemovedEvent{ID: id, CreatedAt: at, Actor: act, IssueType: cur}, nil
	}
	prev, err := read(ev.RefID)
	if err != nil {
		return nil, err
	}
	return &model.IssueTypeChangedEvent{ID: id, CreatedAt: at, Actor: act, IssueType: cur, PrevIssueType: prev}, nil
}

// linkEvent is a sub-issue, parent or dependency event, naming the other
// issue as the viewer sees it (null if they can't read it).
func (c *timelineConverter) linkEvent(ev prproj.IssueEvent, id, at string, act model.Actor) (model.IssueTimelineItems, error) {
	var other *model.Issue
	if ev.Other != nil {
		var err error
		if other, err = c.issueByID(ev.Other.ID); err != nil {
			return nil, err
		}
	}
	switch ev.Kind {
	case evSubIssueAdded:
		return &model.SubIssueAddedEvent{ID: id, CreatedAt: at, Actor: act, SubIssue: other}, nil
	case evSubIssueRemoved:
		return &model.SubIssueRemovedEvent{ID: id, CreatedAt: at, Actor: act, SubIssue: other}, nil
	case evParentAdded:
		return &model.ParentIssueAddedEvent{ID: id, CreatedAt: at, Actor: act, Parent: other}, nil
	case evParentRemoved:
		return &model.ParentIssueRemovedEvent{ID: id, CreatedAt: at, Actor: act, Parent: other}, nil
	case evBlockedByAdded:
		return &model.BlockedByAddedEvent{ID: id, CreatedAt: at, Actor: act, BlockingIssue: other}, nil
	case evBlockedByRemoved:
		return &model.BlockedByRemovedEvent{ID: id, CreatedAt: at, Actor: act, BlockingIssue: other}, nil
	case evBlockingAdded:
		return &model.BlockingAddedEvent{ID: id, CreatedAt: at, Actor: act, BlockedIssue: other}, nil
	}
	return &model.BlockingRemovedEvent{ID: id, CreatedAt: at, Actor: act, BlockedIssue: other}, nil
}

// AddCommentPayload implements exec.ResolverRoot.
func (r *Resolver) AddCommentPayload() exec.AddCommentPayloadResolver {
	return addCommentPayloadResolver{r: r}
}

type addCommentPayloadResolver struct {
	UnimplementedAddCommentPayload
	r *Resolver
}

// TimelineEdge is the new comment's edge in its issue's timeline: its
// cursor there, and the comment. A pull request's timeline is milestone 4's.
func (addCommentPayloadResolver) TimelineEdge(_ context.Context, obj *model.AddCommentPayload) (*model.IssueTimelineItemEdge, error) {
	if _, ok := obj.Subject.(*model.Issue); !ok {
		return nil, notImplementedArg("AddCommentPayload.timelineEdge of a comment on a pull request")
	}
	if obj.CommentEdge == nil || obj.CommentEdge.Node == nil || obj.CommentEdge.Node.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a comment payload without its comment", ErrUnexpected)
	}
	return &model.IssueTimelineItemEdge{
		Cursor: prproj.TimelineCursor(int64(*obj.CommentEdge.Node.DatabaseID)), Node: obj.CommentEdge.Node,
	}, nil
}
