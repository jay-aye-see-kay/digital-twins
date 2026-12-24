package rest

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An issue event as REST gives it (card 099, docs/domain-issues.md#events-and-the-timeline):
// the nine fields every event has, then the kind's own. Captured (issues-rest
// 207 to 220 and 545 to 556, merge-ok 31 to 74, new-repos 74 and 75) for the
// kinds the lab caused; the rest are GitHub's description's, believed.

// The kinds of event, as REST names them.
const (
	eventClosed            = "closed"
	eventReopened          = "reopened"
	eventLabeled           = "labeled"
	eventUnlabeled         = "unlabeled"
	eventMilestoned        = "milestoned"
	eventDemilestoned      = "demilestoned"
	eventAssigned          = "assigned"
	eventUnassigned        = "unassigned"
	eventLocked            = "locked"
	eventRenamed           = "renamed"
	eventTypeAdded         = "issue_type_added"
	eventTypeChanged       = "issue_type_changed"
	eventTypeRemoved       = "issue_type_removed"
	eventBlockedByAdded    = "blocked_by_added"
	eventBlockedByRemoved  = "blocked_by_removed"
	eventBlockingAdded     = "blocking_added"
	eventBlockingRemoved   = "blocking_removed"
	eventSubIssueAdded     = "sub_issue_added"
	eventSubIssueRemoved   = "sub_issue_removed"
	eventParentAdded       = "parent_issue_added"
	eventParentRemoved     = "parent_issue_removed"
	eventMerged            = "merged"
	eventReviewRequested   = "review_requested"
	eventReviewRequestGone = "review_request_removed"
	eventReviewDismissed   = "review_dismissed"
	eventTransferred       = "transferred"
	eventHeadForcePushed   = "head_ref_force_pushed"
	eventBaseForcePushed   = "base_ref_force_pushed"
	eventRemovedFromQueue  = "removed_from_merge_queue"
)

// eventURL is the URL of an event: /repos/{owner}/{repo}/issues/events/{id}.
func (x *exchange) eventURL(ev prproj.IssueEvent) string {
	return x.repoAPI(ev.Issue.Repo) + "/issues/events/" + strconv.FormatInt(ev.ID, 10)
}

// eventObj builds an event as issues/list-events-for-repo and get-event
// give it, which is the one an issue's own events list gives as well, with
// the issue and the assigner on it where timeline is false, and without the
// issue and the assigner where it is the timeline's.
func (s *service) eventObj(ctx context.Context, x *exchange, ev prproj.IssueEvent, timeline bool) (*obj, error) {
	if ev.Kind == eventTransferred {
		return nil, x.notImplemented("a transferred event (GitHub's shape for it isn't recorded)")
	}
	var commitID, commitURL any
	// A force push's commits are the event's own in GraphQL (before and
	// after), as a group's is, and REST's commit_id is believed null for it, as for every
	// event that isn't about one commit.
	if ev.CommitSHA != "" && ev.Kind != eventHeadForcePushed && ev.Kind != eventBaseForcePushed && ev.Kind != eventReviewDismissed && ev.Kind != eventRemovedFromQueue {
		commitID, commitURL = ev.CommitSHA, x.repoAPI(ev.Issue.Repo)+"/commits/"+ev.CommitSHA
	}
	// An assignment's actor is the assignee in an events list and the
	// assigner in the timeline (captured: issues-rest 211 against 216).
	actor := ev.Actor
	if (ev.Kind == eventAssigned || ev.Kind == eventUnassigned) && !timeline {
		actor = *ev.User
	}
	// performed_via_github_app is null for a bot's event too, a dismissal's
	// included, where the same bot's comment names its App (observed on public
	// repositories in both versions, 2026-12-22: docs/app-writers.md#public-observations).
	o := newObj().
		set("id", ev.ID).set("node_id", ev.NodeID()).set("url", x.eventURL(ev)).set("actor", x.simpleUser(actor.Actor)).
		set("event", ev.Kind).set("commit_id", commitID).set("commit_url", commitURL).
		set("created_at", timestamp(ev.At)).set("performed_via_github_app", nil)
	if err := s.eventKind(ctx, x, o, ev, timeline); err != nil {
		return nil, err
	}
	return o, nil
}

// eventKind adds what the kind of event has of its own.
func (s *service) eventKind(ctx context.Context, x *exchange, o *obj, ev prproj.IssueEvent, timeline bool) error {
	switch ev.Kind {
	case eventLabeled, eventUnlabeled:
		o.set("label", newObj().set("name", ev.Name).set("color", ev.Color)).set("intent", nil)
	case eventMilestoned, eventDemilestoned:
		o.set("milestone", newObj().set("title", ev.Name))
	case eventAssigned, eventUnassigned:
		x.assignEvent(o, ev, timeline)
	case eventClosed:
		o.set("state_reason", nullIf(ev.Reason)).set("intent", nil)
	case eventReopened:
		o.set("state_reason", nullIf(ev.Reason))
	case eventLocked:
		o.set("lock_reason", nullIf(ev.Name))
	case eventRenamed:
		o.set("rename", newObj().set("from", ev.Prev).set("to", ev.Name))
	case eventTypeAdded, eventTypeChanged, eventTypeRemoved:
		x.typeEvent(o, ev)
	case eventBlockedByAdded, eventBlockedByRemoved, eventParentAdded, eventParentRemoved:
		return s.linkEvent(ctx, x, o, ev)
	case eventBlockingAdded, eventBlockingRemoved:
		// null, as GitHub sends it for the side that is blocking (captured:
		// issues-rest 548, four of them).
		o.set("blocking", nil)
	case eventSubIssueAdded, eventSubIssueRemoved:
		o.set("sub_issue", nil)
	case eventReviewRequested, eventReviewRequestGone:
		o.set("review_requester", x.simpleUser(ev.Actor.Actor))
		if ev.User == nil {
			return s.teamRequestEvent(ctx, x, o, ev)
		}
		o.set("requested_reviewer", x.simpleUser(ev.User.Actor))
	case eventReviewDismissed:
		// A stale approval's dismissal names the commit that made it stale
		// (card 128b, believed: the description's dismissal_commit_id), with
		// no message.
		d := newObj().set("state", ev.Reason).set("review_id", ev.ReviewID).set("dismissal_message", nullIf(ev.Name))
		o.set("dismissed_review", d.setIf(ev.CommitSHA != "", "dismissal_commit_id", ev.CommitSHA))
	}
	return nil
}

// teamRequestEvent adds a team's review request event's team, as
// requested_team (issue-event's schema; believed: no team's event is
// captured). A team the viewer can't see, or deleted since, is not
// implemented: what GitHub shows for it isn't known.
func (s *service) teamRequestEvent(ctx context.Context, x *exchange, o *obj, ev prproj.IssueEvent) error {
	v := auth.ViewerFrom(ctx)
	t, err := s.reader.TeamByID(ctx, v, ev.RefID)
	if errors.Is(err, orgproj.ErrNotFound) {
		return x.notImplemented("the event of a team's review request, for a team the viewer can't see or one deleted")
	}
	if err != nil {
		return fmt.Errorf("requested team: %w", err)
	}
	team, err := s.teamInList(ctx, x, v, t)
	if err != nil {
		return err
	}
	o.set("requested_team", team)
	return nil
}

// nullIf is null for the empty string.
func nullIf(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// assignEvent adds the assignee, and the assigner where it isn't the
// timeline's (captured: issues-rest 216 against 212), with the intent of an
// assignment (null).
func (x *exchange) assignEvent(o *obj, ev prproj.IssueEvent, timeline bool) {
	o.set("assignee", x.simpleUser(ev.User.Actor))
	if !timeline {
		o.set("assigner", x.simpleUser(ev.Actor.Actor))
	}
	if ev.Kind == eventAssigned {
		o.set("intent", nil)
	}
}

// typeEvent adds the type an issue got, left or changed, as its colour, ID
// and name.
func (x *exchange) typeEvent(o *obj, ev prproj.IssueEvent) {
	now := newObj().set("color", ev.Color).set("id", ev.TypeID).set("name", ev.Name)
	switch ev.Kind {
	case eventTypeAdded:
		o.set("issue_type", now)
	case eventTypeRemoved:
		o.set("prev_issue_type", now)
	default:
		// believed: the previous type is known by its name only here, as its
		// colour and ID aren't kept.
		o.set("issue_type", now).set("prev_issue_type", newObj().set("name", ev.Prev))
	}
	o.set("intent", nil)
}

// linkEvent adds the other issue of a dependency or parent event, as
// GitHub's summary of it: its type, number, repository, state and title
// (captured: issues-rest 548).
func (s *service) linkEvent(ctx context.Context, x *exchange, o *obj, ev prproj.IssueEvent) error {
	if ev.Other == nil {
		return x.notImplemented("an event that names an issue the viewer can't read")
	}
	typ, err := s.typeOfIssue(ctx, *ev.Other)
	if err != nil {
		return err
	}
	sum := newObj().set("issue_type", typ).set("number", ev.Other.Number).
		set("repository", x.simpleRepoObj(ev.Other.Repository)).
		set("state", restState(ev.Other.State)).set("state_reason", stateReason(*ev.Other)).set("title", ev.Other.Title)
	key := "blocked_by"
	if ev.Kind == eventParentAdded || ev.Kind == eventParentRemoved {
		key = "parent_issue"
	}
	o.set(key, sum)
	return nil
}

// eventWithIssue is an event of a repository's list: the event, and the
// issue it is on as the issue reads (without who closed it, captured).
func (s *service) eventWithIssue(ctx context.Context, x *exchange, v auth.Viewer, ev prproj.IssueEvent, issues map[int64]*obj) (*obj, error) {
	o, err := s.eventObj(ctx, x, ev, false)
	if err != nil {
		return nil, err
	}
	is, ok := issues[ev.Issue.ID]
	if !ok {
		issue, err := s.pulls.IssueByID(ctx, v, ev.Issue.ID)
		if err != nil {
			return nil, fmt.Errorf("event's issue: %w", err)
		}
		if is, err = s.issueObj(ctx, x, v, issue); err != nil {
			return nil, err
		}
		is.without("closed_by")
		// The issue an event carries has assignee, its first assignee, in
		// both API versions (captured: issues-rest 545, in 2026-03-10).
		var first any
		if users, err := s.assignees(ctx, x, v, issue.ID); err != nil {
			return nil, err
		} else if len(users) > 0 {
			first = users[0]
		}
		is.set("assignee", first)
		issues[ev.Issue.ID] = is
	}
	return o.set("issue", is), nil
}
