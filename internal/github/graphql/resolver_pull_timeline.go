package graphql

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/render"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// PullRequest.timelineItems (card 128, docs/domain-pull-requests.md#the-timeline):
// the issue events a pull request has (card 099's, with the item types
// Issue.timelineItems serves), its own events, its comments, its submitted
// reviews and its commits, oldest first, with Issue.timelineItems' cursors
// and filters. Believed, nothing of it captured: where a review and a commit
// sit (the cause that submitted or brought it), every pull request event's
// fields, and the force-push and base-change events' causes. Card 128b adds
// review threads (just after the review their first comment is in), the
// viewer's own pending review (at the cause that started it) and the
// dismissal a push makes of a stale approval, all believed. Not served: the
// connection's updatedAt, an empty itemTypes (what GitHub selects for it
// isn't known), and the legacy timeline field (out of scope). Card 133c
// adds the automatic base change a merged pull request's head deleted makes
// on the pull requests based on it (believed). The item types the twin can
// prove never happened (a failed automatic
// base change, a base ref deleted, a head ref restored, revision markers,
// commit comment threads, a project draft converted) select nothing.

// The REST kinds the resolver tells apart.
const (
	kindMerged             = "merged"
	kindReviewRequested    = "review_requested"
	kindHeadRefForcePushed = "head_ref_force_pushed"
	kindAutoMergeEnabled   = "auto_merge_enabled"
	kindAutoSquashEnabled  = "auto_squash_enabled"
	kindAutoRebaseEnabled  = "auto_rebase_enabled"
	kindAutoMergeDisabled  = "auto_merge_disabled"
)

// pullTimelineKinds are the REST event kinds of the item types only a pull
// request has; one with no kind never happens in the twin, as the refusals
// its causes meet prove (docs/domain-pull-requests.md#the-timeline).
var pullTimelineKinds = map[model.PullRequestTimelineItemsItemType][]string{ //nolint:gochecknoglobals // a constant table
	model.PullRequestTimelineItemsItemTypeMergedEvent:                {kindMerged},
	model.PullRequestTimelineItemsItemTypeReviewRequestedEvent:       {kindReviewRequested},
	model.PullRequestTimelineItemsItemTypeReviewRequestRemovedEvent:  {"review_request_removed"},
	model.PullRequestTimelineItemsItemTypeReviewDismissedEvent:       {"review_dismissed"},
	model.PullRequestTimelineItemsItemTypeReadyForReviewEvent:        {"ready_for_review"},
	model.PullRequestTimelineItemsItemTypeConvertToDraftEvent:        {"convert_to_draft"},
	model.PullRequestTimelineItemsItemTypeBaseRefChangedEvent:        {"base_ref_changed"},
	model.PullRequestTimelineItemsItemTypeHeadRefForcePushedEvent:    {kindHeadRefForcePushed},
	model.PullRequestTimelineItemsItemTypeBaseRefForcePushedEvent:    {"base_ref_force_pushed"},
	model.PullRequestTimelineItemsItemTypeHeadRefDeletedEvent:        {"head_ref_deleted"},
	model.PullRequestTimelineItemsItemTypeAutoMergeEnabledEvent:      {kindAutoMergeEnabled},
	model.PullRequestTimelineItemsItemTypeAutoSquashEnabledEvent:     {kindAutoSquashEnabled},
	model.PullRequestTimelineItemsItemTypeAutoRebaseEnabledEvent:     {kindAutoRebaseEnabled},
	model.PullRequestTimelineItemsItemTypeAutoMergeDisabledEvent:     {kindAutoMergeDisabled},
	model.PullRequestTimelineItemsItemTypeAddedToMergeQueueEvent:     {kindAddedToQueue}, // card 257
	model.PullRequestTimelineItemsItemTypeRemovedFromMergeQueueEvent: {kindRemovedFromQueue},
	// A merged pull request's head deleted retargets the open pull
	// requests based on it (card 133c); a retarget the twin can't make is
	// refused, as is deleting a branch another open pull request is based
	// on, so neither of the others happens.
	model.PullRequestTimelineItemsItemTypeAutomaticBaseChangeSucceededEvent: {"automatic_base_change_succeeded"},
	model.PullRequestTimelineItemsItemTypeAutomaticBaseChangeFailedEvent:    nil,
	model.PullRequestTimelineItemsItemTypeBaseRefDeletedEvent:               nil,
	// Restoring a head branch has no cause; nor do web visits, commit
	// comments or project drafts.
	model.PullRequestTimelineItemsItemTypeHeadRefRestoredEvent:           nil,
	model.PullRequestTimelineItemsItemTypePullRequestRevisionMarker:      nil,
	model.PullRequestTimelineItemsItemTypePullRequestCommitCommentThread: nil,
	model.PullRequestTimelineItemsItemTypeConvertedFromDraftEvent:        nil,
}

// pullTimelineQuery reads the arguments as a query of the projection.
func pullTimelineQuery(itemTypes []model.PullRequestTimelineItemsItemType, since *string, skip *int) (prproj.TimelineQuery, error) {
	q, err := timelineQuery(nil, since, skip)
	if err != nil || itemTypes == nil {
		return q, err
	}
	if len(itemTypes) == 0 {
		return q, notImplementedArg("PullRequest.timelineItems(itemTypes: [])")
	}
	q.Filter = true
	for _, t := range itemTypes {
		switch t { //nolint:exhaustive // the other types are looked up in the tables below
		case model.PullRequestTimelineItemsItemTypeIssueComment:
			q.Comments = true
			continue
		case model.PullRequestTimelineItemsItemTypePullRequestReview:
			q.Reviews = true
			continue
		case model.PullRequestTimelineItemsItemTypePullRequestCommit:
			q.Commits = true
			continue
		case model.PullRequestTimelineItemsItemTypePullRequestReviewThread:
			q.Threads = true
			continue
		}
		kinds, ok := pullTimelineKinds[t]
		if !ok {
			// The issue's item types are a pull request's too.
			kinds, ok = timelineKinds[model.IssueTimelineItemsItemType(t)]
		}
		if !ok {
			return q, notImplementedArg("PullRequest.timelineItems(itemTypes: " + string(t) + ")")
		}
		q.Kinds = append(q.Kinds, kinds...)
	}
	return q, nil
}

// TimelineItems is the pull request's timeline, oldest first.
func (pr pullRequestResolver) TimelineItems(ctx context.Context, obj *model.PullRequest, after, before *string, first *int, itemTypes []model.PullRequestTimelineItemsItemType, last *int, since *string, skip *int) (*model.PullRequestTimelineItemsConnection, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	q, err := pullTimelineQuery(itemTypes, since, skip)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	p, err := pr.r.pulls.PullByID(ctx, v, id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequest.")
	}
	conv := timelineConverter{ctx: ctx, r: pr.r, pull: obj, subject: obj, pr: &p}
	return serve(ctx, prArgs(first, last, after, before, "timelineItems"), false,
		func(pa projection.PageArgs) (projection.Paged[prproj.TimelineItem], error) {
			q.Page = pa
			page, err := pr.r.pulls.IssueTimelineItems(ctx, v, p.IssueID(), q)
			if errors.Is(err, prproj.ErrUnmodelled) {
				return projection.Paged[prproj.TimelineItem]{}, notImplementedArg("PullRequest.timelineItems: " + err.Error())
			}
			if err != nil {
				return projection.Paged[prproj.TimelineItem]{}, fmt.Errorf("timeline: %w", err)
			}
			conv.window = page.Window
			return page.Paged, nil
		},
		func(page projection.Paged[prproj.TimelineItem], fault bool) (*model.PullRequestTimelineItemsConnection, error) {
			c := &model.PullRequestTimelineItemsConnection{
				TotalCount: page.Total, FilteredCount: conv.window, PageCount: len(page.Items), PageInfo: pageInfo(page),
			}
			if fault {
				c.FilteredCount, c.PageCount = 0, 0
				return c, nil
			}
			c.Nodes, c.Edges = []model.PullRequestTimelineItems{}, []*model.PullRequestTimelineItemsEdge{}
			for i, it := range page.Items {
				n, err := conv.pullItem(it)
				if err != nil {
					return nil, err
				}
				c.Nodes = append(c.Nodes, n)
				c.Edges = append(c.Edges, &model.PullRequestTimelineItemsEdge{Cursor: page.Cursors[i], Node: n})
			}
			return c, nil
		})
}

// pullItem is one item of a pull request's timeline.
func (c *timelineConverter) pullItem(it prproj.TimelineItem) (model.PullRequestTimelineItems, error) {
	switch {
	case it.Comment != nil:
		return issueCommentModel(*it.Comment), nil
	case it.Review != nil:
		return reviewModel(*it.Review)
	case it.Commit != nil:
		return pullCommitModel(*it.Commit, c.pull), nil
	case it.Thread != nil:
		return threadModel(*it.Thread)
	}
	n, err := c.event(*it.Event)
	if err != nil {
		return nil, err
	}
	item, ok := n.(model.PullRequestTimelineItems)
	if !ok {
		return nil, notImplementedArg("PullRequest.timelineItems of a " + it.Event.Kind + " event")
	}
	return item, nil
}

// pullEvent is an event only a pull request has.
func (c *timelineConverter) pullEvent(ev prproj.IssueEvent, h eventHead) (any, error) {
	url, path := eventURL(ev)
	switch ev.Kind {
	case kindMerged:
		return c.mergedEvent(ev, h, url, path)
	case kindReviewRequested, "review_request_removed":
		who, err := c.requested(ev)
		if err != nil {
			return nil, err
		}
		if ev.Kind == kindReviewRequested {
			return &model.ReviewRequestedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, RequestedReviewer: who}, nil
		}
		return &model.ReviewRequestRemovedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, RequestedReviewer: who}, nil
	case "review_dismissed":
		return c.dismissedEvent(ev, h, url, path)
	case "ready_for_review":
		return &model.ReadyForReviewEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, URL: url, ResourcePath: path}, nil
	case "convert_to_draft":
		return &model.ConvertToDraftEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, URL: url, ResourcePath: path}, nil
	case "base_ref_changed":
		return &model.BaseRefChangedEvent{
			ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, DatabaseID: intp(ev.ID),
			CurrentRefName: ev.Name, PreviousRefName: ev.Prev,
		}, nil
	case "automatic_base_change_succeeded":
		return &model.AutomaticBaseChangeSucceededEvent{
			ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, NewBase: ev.Name, OldBase: ev.Prev,
		}, nil
	case kindHeadRefForcePushed, "base_ref_force_pushed":
		return c.forcePushEvent(ev, h)
	case "head_ref_deleted":
		ref, err := c.branchRef(c.pr.HeadRepository, c.pr.HeadBranch)
		if err != nil {
			return nil, err
		}
		return &model.HeadRefDeletedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, HeadRefName: c.pr.HeadBranch, HeadRef: ref}, nil
	case kindAutoMergeEnabled, kindAutoSquashEnabled, kindAutoRebaseEnabled, kindAutoMergeDisabled:
		return c.autoMergeEvent(ev, h)
	case kindAddedToQueue, kindRemovedFromQueue:
		return c.queueEvent(ev, h)
	}
	return nil, notImplementedArg("PullRequest.timelineItems of a " + ev.Kind + " event")
}

// autoMergeEvent is auto-merge enabled, by the method it was asked for, or
// disabled. The enabler or disabler is the actor: no App enables it here.
func (c *timelineConverter) autoMergeEvent(ev prproj.IssueEvent, h eventHead) (any, error) {
	user, _ := h.actor.(*model.User)
	switch ev.Kind {
	case kindAutoMergeEnabled:
		return &model.AutoMergeEnabledEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Enabler: user, PullRequest: c.pull}, nil
	case kindAutoSquashEnabled:
		return &model.AutoSquashEnabledEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Enabler: user, PullRequest: c.pull}, nil
	case kindAutoRebaseEnabled:
		return &model.AutoRebaseEnabledEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Enabler: user, PullRequest: c.pull}, nil
	}
	out := &model.AutoMergeDisabledEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, Disabler: user, PullRequest: c.pull, Reason: &ev.Name}
	if ev.Reason != "" {
		out.ReasonCode = &ev.Reason
	}
	return out, nil
}

// mergedEvent is the merge: its commit, and the base branch it went into
// (null once that is gone).
func (c *timelineConverter) mergedEvent(ev prproj.IssueEvent, h eventHead, url, path string) (any, error) {
	commit, err := c.commitOrNull(c.pr.RepoID, ev.CommitSHA)
	if err != nil {
		return nil, err
	}
	ref, err := c.branchRef(&c.pr.Repository, c.pr.BaseBranch)
	if err != nil {
		return nil, err
	}
	return &model.MergedEvent{
		ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, Commit: commit,
		MergeRef: ref, MergeRefName: c.pr.BaseBranch, URL: url, ResourcePath: path,
	}, nil
}

// dismissedEvent is a review dismissed: the review as it reads now, and the
// state it had.
func (c *timelineConverter) dismissedEvent(ev prproj.IssueEvent, h eventHead, url, path string) (any, error) {
	prev, err := reviewState(prproj.ReviewState(strings.ToUpper(ev.Reason)))
	if err != nil {
		return nil, err
	}
	out := &model.ReviewDismissedEvent{
		ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, DatabaseID: intp(ev.ID),
		PreviousReviewState: prev, URL: url, ResourcePath: path,
	}
	if ev.Name != "" {
		out.DismissalMessage = &ev.Name
	}
	if ev.CommitSHA != "" {
		// A stale approval's, dismissed by the push of this commit (card
		// 128b); null once the pull request no longer has it (believed).
		pc, err := c.r.pulls.PullCommitOf(c.ctx, viewerOf(c.ctx), c.pr.ID, ev.CommitSHA)
		switch {
		case err == nil:
			out.PullRequestCommit = pullCommitModel(pc, c.pull)
		case !errors.Is(err, prproj.ErrNotFound):
			return nil, fmt.Errorf("twin: the dismissal's commit: %w", err)
		}
	}
	rv, err := c.r.pulls.ReviewByID(c.ctx, viewerOf(c.ctx), ev.ReviewID)
	if err != nil {
		return nil, fmt.Errorf("twin: the dismissed review: %w", err)
	}
	if out.Review, err = reviewModel(rv); err != nil {
		return nil, err
	}
	return out, nil
}

// requested is who a review request or its removal names: the user, the
// bot or the team, and nil for a team that an App's installation can't see
// (reviewerSeen). One that anyone else can't see, or one deleted since, is not
// implemented, as REST's (what GitHub shows isn't known).
func (c *timelineConverter) requested(ev prproj.IssueEvent) (model.RequestedReviewer, error) {
	if ev.User != nil {
		if ev.User.Kind == orgproj.KindBot {
			return botModel(*ev.User), nil
		}
		return userModel(*ev.User), nil
	}
	t, err := c.r.reader.TeamByID(c.ctx, viewerOf(c.ctx), ev.RefID)
	if errors.Is(err, orgproj.ErrNotFound) {
		there, err := c.r.reader.TeamIDExists(c.ctx, ev.RefID)
		if err != nil {
			return nil, fmt.Errorf("twin: the requested team: %w", err)
		}
		if there && orgproj.CredentialFrom(c.ctx).Installation != nil {
			return nil, nil //nolint:nilnil // reviewerSeen answers it
		}
		return nil, notImplementedArg("PullRequest.timelineItems of a team's review request, for a team the viewer can't see or one deleted")
	}
	if err != nil {
		return nil, fmt.Errorf("twin: the requested team: %w", err)
	}
	return teamModel(t), nil
}

// forcePushEvent is a branch moved to a commit its old tip isn't an
// ancestor of: the head's, in the head repository, or the base's.
func (c *timelineConverter) forcePushEvent(ev prproj.IssueEvent, h eventHead) (any, error) {
	repo := &c.pr.Repository
	if ev.Kind == kindHeadRefForcePushed {
		repo = c.pr.HeadRepository
	}
	var before, after *model.Commit
	var ref *model.Ref
	if repo != nil {
		var err error
		if before, err = c.commitOrNull(repo.ID, ev.Prev); err != nil {
			return nil, err
		}
		if after, err = c.commitOrNull(repo.ID, ev.CommitSHA); err != nil {
			return nil, err
		}
		if ref, err = c.branchRef(repo, ev.Name); err != nil {
			return nil, err
		}
	}
	if ev.Kind == kindHeadRefForcePushed {
		return &model.HeadRefForcePushedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, BeforeCommit: before, AfterCommit: after, Ref: ref}, nil
	}
	return &model.BaseRefForcePushedEvent{ID: h.id, CreatedAt: h.at, Actor: h.actor, PullRequest: c.pull, BeforeCommit: before, AfterCommit: after, Ref: ref}, nil
}

// commitOrNull is a commit of a repository, null if the repository no
// longer has it.
func (c *timelineConverter) commitOrNull(repoID int64, sha string) (*model.Commit, error) {
	if sha == "" {
		return nil, nil //nolint:nilnil // null: none
	}
	pc, err := c.r.pulls.Commit(c.ctx, viewerOf(c.ctx), repoID, sha)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // null: gone
	}
	if err != nil {
		return nil, fmt.Errorf("twin: the event's commit: %w", err)
	}
	return commitModel(pc), nil
}

// branchRef is a branch of a repository as a Ref, null if the repository or
// the branch is gone (believed: GitHub's event fields read the ref now).
func (c *timelineConverter) branchRef(repo *orgproj.Repo, branch string) (*model.Ref, error) {
	if repo == nil {
		return nil, nil //nolint:nilnil // null: the repository is gone
	}
	ref, err := c.r.readRef(c.ctx, *repo, headsPrefix+branch)
	if errors.Is(err, errRefGone) {
		return nil, nil //nolint:nilnil // null: the branch is gone
	}
	return ref, err
}

// reviewDismissedEventResolver resolves what a dismissal reads besides its
// own fields (card 128b).
type reviewDismissedEventResolver struct{ r *Resolver }

// AutoMergeDisabledEvent resolves a disabling's fields.
func (r *Resolver) AutoMergeDisabledEvent() exec.AutoMergeDisabledEventResolver {
	return autoMergeDisabledEventResolver{}
}

type autoMergeDisabledEventResolver struct{}

// ReasonCode is why GitHub disabled it, not implemented for a push or a draft:
// their reason's words are observed, their code isn't.
func (autoMergeDisabledEventResolver) ReasonCode(_ context.Context, obj *model.AutoMergeDisabledEvent) (*string, error) {
	if obj.ReasonCode == nil {
		return nil, notImplementedArg("AutoMergeDisabledEvent.reasonCode where the reason is " + strconv.Quote(deref(obj.Reason)))
	}
	return obj.ReasonCode, nil
}

// ReviewDismissedEvent resolves a dismissal's fields.
func (r *Resolver) ReviewDismissedEvent() exec.ReviewDismissedEventResolver {
	return reviewDismissedEventResolver{r}
}

// DismissalMessageHTML is the message rendered as a comment's body is: null
// without one, and not implemented for a message that isn't plain
// single-line text.
func (reviewDismissedEventResolver) DismissalMessageHTML(_ context.Context, obj *model.ReviewDismissedEvent) (*string, error) {
	if obj.DismissalMessage == nil {
		return nil, nil //nolint:nilnil // null: no message
	}
	if !render.Plain(*obj.DismissalMessage) {
		return nil, notImplementedArg("ReviewDismissedEvent.dismissalMessageHTML of a message with Markdown, a mention, a link or more than one line")
	}
	return new(render.HTML(*obj.DismissalMessage)), nil
}
