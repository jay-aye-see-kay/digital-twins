package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/render"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The remaining Issue fields (card 101, docs/domain-issues.md): what the
// viewer can do (the same rules the causes check, prdomain.Standing, never a
// second copy), the thread subscription and its two forms, the participants,
// the rendered body, and the fields with no model behind them. Believed
// throughout, no capture read one but the pieces: viewerCanUpdate (issues-
// graphql 143 and 144: bravo with write true, charlie who only reads false),
// viewerCanReact (true for every signed-in caller), viewerSubscription
// (SUBSCRIBED for the author, a commenter, an assignee and a user a body
// mentions; UNSUBSCRIBED for charlie on the issue it had just opened, the
// flagged account, 012), participants' totalCount (1 for an issue with only
// its author, 2 once an assignee was added, 26), bodyText (142 to 144) and
// the actor of the payloads, which is the viewer.

// standingOf is the viewer's standing on the issue: the one set of rules the
// write causes check (prdomain.Standing), read from the issue as the viewer
// sees it.
func (ir issueResolver) standingOf(ctx context.Context, obj *model.Issue) (prdomain.Standing, prproj.Issue, error) {
	v := viewerOf(ctx)
	is, err := ir.issueOf(ctx, obj)
	if err != nil {
		return prdomain.Standing{}, is, err
	}
	return issueStanding(v, is), is, nil
}

// issueStanding is the viewer's standing on an issue read as they see it.
func issueStanding(v orgproj.Viewer, is prproj.Issue) prdomain.Standing {
	return prdomain.Standing{
		Perm: is.Repository.Permission, Author: authored(v, is.Author.Login),
		Archived: is.Repository.Archived, Locked: is.Locked, SignedIn: v != "" && !isBot(v),
	}
}

// unlessBlocked is can, which the issue's rules say of the field's write, or NOT_IMPLEMENTED
// if they would take the write and somebody has blocked the viewer, as the write itself is.
func (r *Resolver) unlessBlocked(ctx context.Context, can bool, repo orgproj.Repo, others ...blocks.Blocker) (bool, error) {
	if !can {
		return false, nil
	}
	who, err := blocks.Refused(ctx, r.reader, viewerOf(ctx), repo.Owner, others...)
	if err != nil {
		return false, fmt.Errorf("twin: %w", err)
	}
	if who != "" {
		return false, viewerNI(ctx, "for "+who)
	}
	return true, nil
}

// BodyHTML is the body rendered to HTML, as a comment's is (card 094's
// rule): certain only for one line of plain words. An empty body's rendering
// wasn't captured, so it stays not implemented.
func (ir issueResolver) BodyHTML(_ context.Context, obj *model.Issue) (string, error) {
	body := obj.Body // GraphQL's body is non-null: empty for none
	if !render.Plain(body) {
		return "", notImplementedArg("Issue.bodyHTML (a body whose rendering the twin doesn't know: internal/github/render)")
	}
	return render.HTML(body), nil
}

// BodyText is the body rendered to text (render.Text): the paragraphs'
// text joined by a newline, "" for an empty body (captured: issues-graphql
// 11 and the creates' answers), not implemented for a body that would render
// to more.
func (ir issueResolver) BodyText(_ context.Context, obj *model.Issue) (string, error) {
	text, ok := render.Text(obj.Body) // GraphQL's body is non-null: empty for none
	if !ok {
		return "", notImplementedArg("Issue.bodyText (a body whose rendering the twin doesn't know: internal/github/render)")
	}
	return text, nil
}

// IsReadByViewer is null: the twin has no notifications, so nothing has been
// read (a documented constant; the field is nullable, and null is GitHub's
// for a viewer with no thread history, believed).
func (issueResolver) IsReadByViewer(_ context.Context, _ *model.Issue) (*bool, error) {
	return nil, nil //nolint:nilnil // the twin has no notifications: nothing read, null
}

// emptyIssues is a connection of issues with nothing in it: relatesTo (no
// cause the twin models makes a relates-to link, and REST's side of it is
// milestone 4's) and the tracked issues (task lists, which GitHub retired:
// every repository's is empty, a documented constant). The arguments are
// validated as any connection's are.
func emptyIssues(ctx context.Context, a connArgs, node func(is prproj.Issue) (*model.Issue, error)) (*model.IssueConnection, error) {
	return serveConn(ctx, a, false,
		func(projection.PageArgs) (projection.Paged[prproj.Issue], error) {
			return projection.Paged[prproj.Issue]{}, nil
		},
		plainConn[model.IssueEdge, model.IssueConnection](node))
}

// RelatesTo is the issues related to this one: none, as no cause makes a
// relates-to link (empty with that reason; the orderBy is accepted and
// orders nothing).
func (ir issueResolver) RelatesTo(ctx context.Context, obj *model.Issue, after, before *string, first, last *int, _ *model.IssueRelatesToOrder) (*model.IssueConnection, error) {
	v := viewerOf(ctx)
	return emptyIssues(ctx, connArgs{first: first, last: last, after: after, before: before, field: "relatesTo", named: true},
		func(is prproj.Issue) (*model.Issue, error) { return issueModel(is, v) })
}

// TrackedIssues are the issues tracked in this one's task list, and
// TrackedInIssues the ones whose list tracks it: none, GitHub having retired
// task lists (a documented constant, both empty whatever their arguments).
func (ir issueResolver) TrackedIssues(ctx context.Context, obj *model.Issue, after, before *string, first, last *int) (*model.IssueConnection, error) {
	v := viewerOf(ctx)
	return emptyIssues(ctx, connArgs{first: first, last: last, after: after, before: before, field: "trackedIssues", named: true},
		func(is prproj.Issue) (*model.Issue, error) { return issueModel(is, v) })
}

func (ir issueResolver) TrackedInIssues(ctx context.Context, obj *model.Issue, after, before *string, first, last *int) (*model.IssueConnection, error) {
	v := viewerOf(ctx)
	return emptyIssues(ctx, connArgs{first: first, last: last, after: after, before: before, field: "trackedInIssues", named: true},
		func(is prproj.Issue) (*model.Issue, error) { return issueModel(is, v) })
}

// TrackedIssuesCount is 0: no issue tracks another (task lists are retired),
// whatever states are asked for.
func (issueResolver) TrackedIssuesCount(_ context.Context, _ *model.Issue, _ []*model.TrackedIssueStates) (int, error) {
	return 0, nil
}

// Participants are the users taking part in the conversation: its author,
// its commenters and its assignees, once each, in the order they first took
// part (believed, from the GitHub web page; the counts are captured:
// totalCount 1 for an issue only its author touched, 2 once an assignee went
// on, issues-graphql 011 and 026).
func (ir issueResolver) Participants(ctx context.Context, obj *model.Issue, after, before *string, first, last *int) (*model.UserConnection, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "participants"), true,
		func(p projection.PageArgs) (projection.Paged[orgproj.Account], error) {
			return ir.r.pulls.IssueParticipants(ctx, v, id, p)
		},
		plainConn[model.UserEdge, model.UserConnection](infallible(userModel)))
}

// ViewerCanUpdate is whether the viewer may edit the issue's title and body:
// its author, or write (the domain's rule, authorOrWrite).
func (ir issueResolver) ViewerCanUpdate(ctx context.Context, obj *model.Issue) (bool, error) {
	s, is, err := ir.standingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return ir.r.unlessBlocked(ctx, s.Edit(), is.Repository, blocks.Issue(is))
}

// ViewerCannotUpdateReasons is why not, when the viewer can't edit it, as a
// comment's (card 094's): LOGIN_REQUIRED without a login, ARCHIVED in an
// archived repository, else INSUFFICIENT_ACCESS.
func (ir issueResolver) ViewerCannotUpdateReasons(ctx context.Context, obj *model.Issue) ([]model.CommentCannotUpdateReason, error) {
	s, is, err := ir.standingOf(ctx, obj)
	if err != nil {
		return nil, err
	}
	can, err := ir.r.unlessBlocked(ctx, s.Edit(), is.Repository, blocks.Issue(is))
	switch {
	case err != nil:
		return nil, err
	case can:
		return []model.CommentCannotUpdateReason{}, nil
	case !s.SignedIn:
		return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonLoginRequired}, nil
	case s.Archived:
		return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonArchived}, nil
	}
	return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonInsufficientAccess}, nil
}

// ViewerCanClose is whether the viewer may close the issue while it is open;
// ViewerCanReopen whether they may reopen it while it is closed: its author,
// or triage, as the check does (changedIssueIn).
func (ir issueResolver) ViewerCanClose(ctx context.Context, obj *model.Issue) (bool, error) {
	s, is, err := ir.standingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return ir.r.unlessBlocked(ctx, s.ChangeState() && is.State == prdomain.Open, is.Repository)
}

func (ir issueResolver) ViewerCanReopen(ctx context.Context, obj *model.Issue) (bool, error) {
	s, is, err := ir.standingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return ir.r.unlessBlocked(ctx, s.ChangeState() && is.State == prdomain.Closed, is.Repository)
}

// ViewerCanLabel, ViewerCanSetMilestone, ViewerCanType and
// ViewerCanUpdateMetadata are whether the viewer may change the issue's
// labels, milestone, type or the rest of its metadata: triage, the one rule
// every facet's cause checks (ViewerCanType from card 090's types).
func (ir issueResolver) ViewerCanLabel(ctx context.Context, obj *model.Issue) (bool, error) {
	s, _, err := ir.standingOf(ctx, obj)
	return s.Metadata(), err
}

func (ir issueResolver) ViewerCanSetMilestone(ctx context.Context, obj *model.Issue) (bool, error) {
	s, _, err := ir.standingOf(ctx, obj)
	return s.Metadata(), err
}

func (ir issueResolver) ViewerCanType(ctx context.Context, obj *model.Issue) (*bool, error) {
	s, _, err := ir.standingOf(ctx, obj)
	if err != nil {
		return nil, err
	}
	ok := s.Metadata()
	return &ok, nil
}

func (ir issueResolver) ViewerCanUpdateMetadata(ctx context.Context, obj *model.Issue) (*bool, error) {
	s, _, err := ir.standingOf(ctx, obj)
	if err != nil {
		return nil, err
	}
	ok := s.Metadata()
	return &ok, nil
}

// ViewerCanAssign is whether the viewer may change the issue's assignees:
// triage, as the assignee causes check.
func (ir issueResolver) ViewerCanAssign(ctx context.Context, obj *model.Issue) (bool, error) {
	s, _, err := ir.standingOf(ctx, obj)
	return s.Metadata(), err
}

// ViewerCanDelete is whether the viewer may delete the issue: admin, as
// deleteIssue's rule (captured: anyone less is refused as for an issue they
// can't see, 166 and 167).
func (ir issueResolver) ViewerCanDelete(ctx context.Context, obj *model.Issue) (bool, error) {
	s, _, err := ir.standingOf(ctx, obj)
	return s.Delete(), err
}

// ViewerCanReact is whether the viewer may react: anyone signed in, except
// that a locked conversation and an archived repository take none
// (Standing.React: documented, card 352).
func (ir issueResolver) ViewerCanReact(ctx context.Context, obj *model.Issue) (bool, error) {
	s, is, err := ir.standingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	if isBot(viewerOf(ctx)) { // what addReaction answers an App: nothing yet on a plain issue
		return ir.r.appCanReact(ctx, obj.ID, is.Repository, prdomain.OnIssue, true, is.Locked)
	}
	return ir.r.unlessBlocked(ctx, s.React(), is.Repository)
}

// ViewerCanSetFields is false: the twin models no issue fields (with the
// reason; issue fields are later). ViewerCanSetStatus is false: a status is
// only read (a documented constant on REST's reads, and the write of one is
// not implemented).
func (ir issueResolver) ViewerCanSetFields(ctx context.Context, obj *model.Issue) (*bool, error) {
	if _, _, err := ir.standingOf(ctx, obj); err != nil {
		return nil, err
	}
	ok := false
	return &ok, nil
}

func (ir issueResolver) ViewerCanSetStatus(ctx context.Context, obj *model.Issue) (bool, error) {
	_, _, err := ir.standingOf(ctx, obj)
	return false, err
}

// ViewerCanSubscribe is whether the viewer may change their subscription to
// the thread: a signed-in user who can read the issue (every viewer who
// resolved it), false for an anonymous viewer and an App's (believed, as the
// repository's, card 069's).
func (ir issueResolver) ViewerCanSubscribe(ctx context.Context, obj *model.Issue) (bool, error) {
	s, is, err := ir.standingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return ir.r.unlessBlocked(ctx, s.SignedIn && !s.Archived, is.Repository)
}

// threadSubscription is the viewer's thread subscription, read only for a
// signed-in user (an anonymous viewer or an App's is null where a user's is
// UNSUBSCRIBED, believed as the repository's, card 069's): nil when they
// neither watch nor ignore the thread.
func (ir issueResolver) threadSubscription(ctx context.Context, obj *model.Issue) (*prproj.Subscription, error) {
	v := viewerOf(ctx)
	if v == "" || isBot(v) {
		return nil, nil //nolint:nilnil // the viewer has none to read: null
	}
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	sub, err := ir.r.pulls.IssueSubscription(ctx, v, id)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Issue with the global id of '"+obj.ID+"'.")
	}
	return sub, nil
}

// issueSubscribed is the thread subscription as a SubscriptionState:
// UNSUBSCRIBED with no row, SUBSCRIBED or IGNORED.
func (ir issueResolver) issueSubscribed(ctx context.Context, obj *model.Issue) (*model.SubscriptionState, error) {
	sub, err := ir.threadSubscription(ctx, obj)
	if err != nil {
		return nil, err
	}
	state := model.SubscriptionStateUnsubscribed
	if sub != nil {
		switch sub.State {
		case orgdomain.Subscribed:
			state = model.SubscriptionStateSubscribed
		case orgdomain.Ignored:
			state = model.SubscriptionStateIgnored
		case orgdomain.Unsubscribed: // no row says this
		}
	}
	return &state, nil
}

// ViewerSubscription is the viewer's subscription to the thread: SUBSCRIBED
// (captured: an author's, a commenter's and a mentioned user's), IGNORED,
// or UNSUBSCRIBED with none; null for an anonymous viewer and an App's.
func (ir issueResolver) ViewerSubscription(ctx context.Context, obj *model.Issue) (*model.SubscriptionState, error) {
	return ir.issueSubscribed(ctx, obj)
}

// ViewerThreadSubscriptionStatus is the same subscription as the web form's
// status: SUBSCRIBED_TO_THREAD, IGNORING_THREAD, or NONE without a
// subscription (believed: no capture read it).
func (ir issueResolver) ViewerThreadSubscriptionStatus(ctx context.Context, obj *model.Issue) (*model.ThreadSubscriptionState, error) {
	sub, err := ir.threadSubscription(ctx, obj)
	if err != nil {
		return nil, err
	}
	state := model.ThreadSubscriptionStateNone
	if sub != nil {
		switch sub.State {
		case orgdomain.Subscribed:
			state = model.ThreadSubscriptionStateSubscribedToThread
		case orgdomain.Ignored:
			state = model.ThreadSubscriptionStateIgnoringThread
		case orgdomain.Unsubscribed: // no row says this
		}
	}
	return &state, nil
}

// ViewerThreadSubscriptionFormAction is what the web form would do:
// UNSUBSCRIBE for a subscriber, SUBSCRIBE for anyone else signed in, and
// NONE where the viewer can't change it (an archived repository's threads
// are closed); null for an anonymous viewer and an App's (believed).
func (ir issueResolver) ViewerThreadSubscriptionFormAction(ctx context.Context, obj *model.Issue) (*model.ThreadSubscriptionFormAction, error) {
	s, is, err := ir.standingOf(ctx, obj)
	if err != nil {
		return nil, err
	}
	if _, err := ir.r.unlessBlocked(ctx, s.SignedIn && !s.Archived, is.Repository); err != nil {
		return nil, err
	}
	sub, err := ir.threadSubscription(ctx, obj)
	if err != nil {
		return nil, err
	}
	action := model.ThreadSubscriptionFormActionSubscribe
	switch {
	case s.Archived:
		action = model.ThreadSubscriptionFormActionNone
	case sub != nil && sub.State == orgdomain.Subscribed:
		action = model.ThreadSubscriptionFormActionUnsubscribe
	}
	return &action, nil
}

// viewerActor is the viewer as GraphQL's Actor: the actor of the mutation
// they just ran, which is themselves, an App's bot too (believed: no capture
// selected a payload's actor).
func (r *Resolver) viewerActor(ctx context.Context) (model.Actor, error) {
	v := viewerOf(ctx)
	read := r.reader.User
	if isBot(v) {
		read = r.reader.Bot
	}
	a, err := read(ctx, string(v))
	if err != nil {
		return nil, fail(err, "Could not resolve to a User with the login of '"+string(v)+"'.")
	}
	return actorModel(a), nil
}

// LockLockablePayload implements exec.ResolverRoot.
func (r *Resolver) LockLockablePayload() exec.LockLockablePayloadResolver {
	return lockPayloadResolver{r: r}
}

type lockPayloadResolver struct {
	UnimplementedLockLockablePayload
	r *Resolver
}

// Actor is who locked the conversation: the viewer, who just did.
func (l lockPayloadResolver) Actor(ctx context.Context, _ *model.LockLockablePayload) (model.Actor, error) {
	return l.r.viewerActor(ctx)
}

// UnlockLockablePayload implements exec.ResolverRoot.
func (r *Resolver) UnlockLockablePayload() exec.UnlockLockablePayloadResolver {
	return unlockPayloadResolver{r: r}
}

type unlockPayloadResolver struct {
	UnimplementedUnlockLockablePayload
	r *Resolver
}

// Actor is who unlocked the conversation: the viewer, who just did.
func (u unlockPayloadResolver) Actor(ctx context.Context, _ *model.UnlockLockablePayload) (model.Actor, error) {
	return u.r.viewerActor(ctx)
}

// UpdateIssuePayload implements exec.ResolverRoot.
func (r *Resolver) UpdateIssuePayload() exec.UpdateIssuePayloadResolver {
	return updateIssuePayloadResolver{r: r}
}

type updateIssuePayloadResolver struct {
	UnimplementedUpdateIssuePayload
	r *Resolver
}

// Actor is who updated the issue: the viewer, who just did.
func (u updateIssuePayloadResolver) Actor(ctx context.Context, _ *model.UpdateIssuePayload) (model.Actor, error) {
	return u.r.viewerActor(ctx)
}
