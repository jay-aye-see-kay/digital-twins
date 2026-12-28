package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// What the viewer can do on a pull request, its reviews, review comments
// and threads (card 129, docs/graphql-pull-requests.md#what-the-viewer-can-do).
// Each viewerCan* says what the matching write would do, from the same rules
// (prdomain.Standing, reviewwrite, the mutations' own guards), never a second
// copy: true where the write is accepted, false where it is refused, and
// NOT_IMPLEMENTED where the write's own outcome isn't modelled. Believed
// throughout: no capture selects one of these fields. The rules:
//
//   - an App's installation token is NOT_IMPLEMENTED: a bot's writes here
//     aren't modelled (mutationWrites), so whether GitHub would accept one
//     isn't known. Those that speak for a write it may make, on a review
//     (card 155), a review comment or a thread (card 157), or a merge and an
//     update of the branch (card 171), ask the mutation's own gate and guards
//     (appMayReview, mayMerge);
//   - a viewer the repository's owner blocked is NOT_IMPLEMENTED, as the
//     mutations are (blocks.Refused), but for deleting what is theirs, which they
//     may, and for what takes a role, which they can't; one the author of the pull request or the comment blocked is where that
//     would refuse the write (unlessBlocked);
//   - an anonymous viewer, and anyone in an archived repository, is false:
//     every write needs a login, and an archived repository is read-only
//     (the domain refuses it; the mutations' answer is unrecorded);
//   - what a write refuses because the state is already so (closing a closed
//     pull request, resolving a resolved thread) is false.
//
// The tests ask each persona, then try the write (pr_viewer_test.go).

// viewerNI is a viewer field's NOT_IMPLEMENTED for a case it can't answer.
func viewerNI(ctx context.Context, why string) error {
	fc := gqlgen.GetFieldContext(ctx)
	return notImplementedArg(fc.Object + "." + fc.Field.Name + " " + why)
}

// pullStanding is the viewer's standing on a pull request.
type pullStanding struct {
	prdomain.Standing
	p prproj.Pull
	v orgproj.Viewer
	// unmodelled is why the viewer's writes aren't modelled ("" if they are).
	unmodelled string
}

// write says the viewer has write on the repository.
func (k pullStanding) write() bool { return k.Perm.AtLeast(orgdomain.Write) }

// writable says the viewer is signed in and the repository not archived.
func (k pullStanding) writable() bool { return k.SignedIn && !k.Archived }

// gate is NOT_IMPLEMENTED for a viewer whose writes aren't modelled.
func (k pullStanding) gate(ctx context.Context) error {
	if k.unmodelled != "" {
		return viewerNI(ctx, k.unmodelled)
	}
	return nil
}

// standingOn is the viewer's standing on p.
func (r *Resolver) standingOn(ctx context.Context, p prproj.Pull) (pullStanding, error) {
	v := viewerOf(ctx)
	k := pullStanding{
		Perm: p.Repository.Permission, Author: authored(v, p.Author.Login),
		Archived: p.Repository.Archived, Locked: p.Locked, SignedIn: v != "" && !isBot(v),
		p: p, v: v,
	}
	switch {
	case isBot(v):
		k.unmodelled = "for an App's installation token (a bot's pull request writes aren't modelled)"
	case v != "":
		who, err := blocks.Refused(ctx, r.reader, v, p.Repository.Owner)
		if err != nil {
			return pullStanding{}, fmt.Errorf("twin: %w", err)
		}
		if who != "" {
			k.unmodelled = "for " + who
		}
	}
	return k, nil
}

// authored says the viewer is the login's user.
func authored(v orgproj.Viewer, login string) bool {
	return v != "" && strings.EqualFold(login, string(v))
}

// pullOfModel is the pull request a model names, as the viewer sees it.
func (r *Resolver) pullOfModel(ctx context.Context, obj *model.PullRequest) (prproj.Pull, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return prproj.Pull{}, err
	}
	p, err := r.pulls.PullByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.Pull{}, fail(err, "Could not resolve to a PullRequest with the global id of '"+obj.ID+"'.")
	}
	return p, nil
}

// pullStandingOf is the viewer's standing on the pull request obj names.
func (pr pullRequestResolver) pullStandingOf(ctx context.Context, obj *model.PullRequest) (pullStanding, error) {
	p, err := pr.r.pullOfModel(ctx, obj)
	if err != nil {
		return pullStanding{}, err
	}
	return pr.r.standingOn(ctx, p)
}

// cannotUpdate is a viewerCannotUpdateReasons from whether the viewer can
// update (ok) and their standing: [] when they can, else LOGIN_REQUIRED
// without a login, ARCHIVED in an archived repository, and
// INSUFFICIENT_ACCESS otherwise (as an issue's, card 101).
func cannotUpdate(ok bool, k pullStanding) []model.CommentCannotUpdateReason {
	switch {
	case ok:
		return []model.CommentCannotUpdateReason{}
	case k.v == "":
		return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonLoginRequired}
	case k.Archived:
		return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonArchived}
	}
	return []model.CommentCannotUpdateReason{model.CommentCannotUpdateReasonInsufficientAccess}
}

// reactGate is gate for a reaction, which an App's token makes (card 353).
func (k pullStanding) reactGate(ctx context.Context) error {
	if isBot(k.v) {
		return nil
	}
	return k.gate(ctx)
}

// canReact is whether the viewer may react to something on the pull
// request, the node id of kind: anyone signed in who can read it, outside an
// archived repository and a locked conversation (prdomain.Standing.React:
// documented, card 352), and an App's token as addReaction would answer it
// (appCanReact).
func (r *Resolver) canReact(ctx context.Context, k pullStanding, id string, kind prdomain.Subject) (bool, error) {
	if isBot(k.v) {
		return r.appCanReact(ctx, id, k.p.Repository, kind, false, k.Locked)
	}
	if err := k.reactGate(ctx); err != nil {
		return false, err
	}
	return k.React(), nil
}

// ViewerDidAuthor says the viewer opened the pull request.
func (pr pullRequestResolver) ViewerDidAuthor(ctx context.Context, obj *model.PullRequest) (bool, error) {
	p, err := pr.r.pullOfModel(ctx, obj)
	return err == nil && authored(viewerOf(ctx), p.Author.Login), err
}

// ViewerCanUpdate is whether updatePullRequest may change the title and
// body: the author, or write (pr_edited's authorOrWrite).
func (pr pullRequestResolver) ViewerCanUpdate(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return pr.canUpdate(ctx, k)
}

func (pr pullRequestResolver) canUpdate(ctx context.Context, k pullStanding) (bool, error) {
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	return pr.r.unlessBlocked(ctx, k.Edit(), k.p.Repository, blocks.Pull(k.p))
}

// ViewerCannotUpdateReasons is why not, as an issue's.
func (pr pullRequestResolver) ViewerCannotUpdateReasons(ctx context.Context, obj *model.PullRequest) ([]model.CommentCannotUpdateReason, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return nil, err
	}
	ok, err := pr.canUpdate(ctx, k)
	if err != nil {
		return nil, err
	}
	return cannotUpdate(ok, k), nil
}

// ViewerCanClose is whether closePullRequest would close it: the author or
// write (pr_closed), while it is open.
func (pr pullRequestResolver) ViewerCanClose(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return k.Edit() && k.p.State == prdomain.Open, k.gate(ctx)
}

// ViewerCanReopen is whether reopenPullRequest would reopen it: the author
// or write, while it is closed (not merged), its head branch wasn't deleted
// and still exists, and no open pull request joins the same branches
// (pr_reopened's rules). A head in a fork is not implemented: the fork's
// branch isn't read here.
func (pr pullRequestResolver) ViewerCanReopen(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	p := k.p
	switch {
	case !k.Edit() || p.State != prdomain.Closed || p.HeadDeleted:
		return false, nil
	case p.IsCrossRepository:
		return false, viewerNI(ctx, "of a pull request whose head is in a fork")
	}
	br, err := pr.r.pulls.Branches(ctx, k.v, p.Repo)
	if err != nil {
		return false, fmt.Errorf("twin: the repository's branches: %w", err)
	}
	if _, ok := br.Store.Tip(p.HeadBranch); !ok {
		return false, nil
	}
	open, err := pr.r.pulls.Pulls(ctx, k.v, p.Repo, prproj.PullQuery{
		Base: p.BaseBranch, Head: p.HeadBranch, States: []prdomain.State{prdomain.Open},
		Page: projection.PageArgs{Size: requestsPage},
	})
	if err != nil {
		return false, fmt.Errorf("twin: the open pull requests: %w", err)
	}
	for _, o := range open.Items {
		if !o.IsCrossRepository && o.ID != p.ID {
			return false, nil
		}
	}
	return true, nil
}

// metadata is whether the viewer may change labels and assignees. That takes a role, so
// someone blocked can't, as the mutations say (docs/domain.md#blocks).
func (k pullStanding) metadata(ctx context.Context) (bool, error) {
	if isBot(k.v) {
		return false, k.gate(ctx)
	}
	return k.Metadata(), nil
}

// ViewerCanLabel and ViewerCanAssign are whether the label and assignee
// mutations may change it: triage (the issue facet's rule, Metadata).
func (pr pullRequestResolver) ViewerCanLabel(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return k.metadata(ctx)
}

func (pr pullRequestResolver) ViewerCanAssign(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return k.metadata(ctx)
}

// ViewerCanReact is whether addReaction would take the viewer's reaction
// (canReact).
func (pr pullRequestResolver) ViewerCanReact(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return pr.r.canReact(ctx, k, obj.ID, prdomain.OnIssue)
}

// ViewerCanSubscribe is whether updateSubscription may change the viewer's
// subscription to the thread: a signed-in user who can read it, outside an
// archived repository (as an issue's; an App's token is refused).
func (pr pullRequestResolver) ViewerCanSubscribe(ctx context.Context, obj *model.PullRequest) (bool, error) {
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	return pr.r.unlessBlocked(ctx, k.writable(), k.p.Repository)
}

// ViewerSubscription is the viewer's subscription to the thread, as an
// issue's: SUBSCRIBED, IGNORED or UNSUBSCRIBED, null for an anonymous viewer
// and an App's. The author, commenters, assignees, reviewers, requested
// reviewers and the mentioned are subscribed by what they did (prproj's
// subscribeIssue). Without a subscription of their own, while a team is
// asked to review, it is not implemented: which of its members GitHub
// subscribes isn't known.
func (pr pullRequestResolver) ViewerSubscription(ctx context.Context, obj *model.PullRequest) (*model.SubscriptionState, error) {
	v := viewerOf(ctx)
	if v == "" || isBot(v) {
		return nil, nil //nolint:nilnil // the viewer has none to read: null
	}
	id, err := pullIssueIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	sub, err := pr.r.pulls.IssueSubscription(ctx, v, id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequest with the global id of '"+obj.ID+"'.")
	}
	if sub == nil {
		pull, err := pullIDOf(obj.ID)
		if err != nil {
			return nil, err
		}
		team, err := pr.r.pulls.TeamEverAsked(ctx, v, pull)
		if err != nil {
			return nil, fmt.Errorf("twin: team review requests: %w", err)
		}
		if team {
			return nil, viewerNI(ctx, "once a team is asked to review (whether its members are subscribed, then and after the request ends, isn't modelled)")
		}
	}
	return subscriptionState(sub), nil
}

// subscriptionState is a thread subscription as a SubscriptionState:
// UNSUBSCRIBED with none.
func subscriptionState(sub *prproj.Subscription) *model.SubscriptionState {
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
	return &state
}

// IsReadByViewer is null: the twin has no notifications, so nothing has
// been read (a documented constant, as an issue's).
func (pullRequestResolver) IsReadByViewer(_ context.Context, _ *model.PullRequest) (*bool, error) {
	return nil, nil //nolint:nilnil // the twin has no notifications: nothing read, null
}

// ViewerLatestReview is the viewer's latest submitted review, dismissed
// included, null with none or for an anonymous viewer. While the viewer has
// a pending review it is not implemented: whether GitHub counts it isn't
// known.
func (pr pullRequestResolver) ViewerLatestReview(ctx context.Context, obj *model.PullRequest) (*model.PullRequestReview, error) {
	v := viewerOf(ctx)
	if v == "" {
		return nil, nil //nolint:nilnil // an anonymous viewer has no reviews: null
	}
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	pending, err := pr.r.pulls.Reviews(ctx, v, id, prproj.ReviewQuery{
		Page: projection.PageArgs{Size: 1}, States: []prproj.ReviewState{prproj.ReviewPending}, Author: string(v),
	})
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequest with the global id of '"+obj.ID+"'.")
	}
	if len(pending.Items) > 0 {
		return nil, viewerNI(ctx, "while the viewer has a pending review")
	}
	got, err := pr.r.pulls.Reviews(ctx, v, id, prproj.ReviewQuery{
		Page: projection.PageArgs{Size: 1, Backward: true}, Author: string(v),
		States: []prproj.ReviewState{prproj.ReviewApproved, prproj.ReviewChangesRequested, prproj.ReviewCommented, prproj.ReviewDismissed},
	})
	if err != nil {
		return nil, fail(err, "Could not resolve to a PullRequest with the global id of '"+obj.ID+"'.")
	}
	if len(got.Items) == 0 {
		return nil, nil //nolint:nilnil // no submitted review of the viewer's: null
	}
	return reviewModel(got.Items[len(got.Items)-1])
}

// ViewerLatestReviewRequest is the request for the viewer's review, null
// with none or for an anonymous viewer. Without a request of the viewer by
// name, one of a team they may be in is not implemented: whether GitHub
// answers with a team's request isn't known.
func (pr pullRequestResolver) ViewerLatestReviewRequest(ctx context.Context, obj *model.PullRequest) (*model.ReviewRequest, error) {
	v := viewerOf(ctx)
	if v == "" {
		return nil, nil //nolint:nilnil // an anonymous viewer is never asked: null
	}
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	page := projection.PageArgs{Size: requestsPage}
	for {
		got, err := pr.r.pulls.ReviewRequests(ctx, v, id, page)
		if err != nil {
			return nil, fail(err, "Could not resolve to a PullRequest with the global id of '"+obj.ID+"'.")
		}
		for _, q := range got.Items {
			if q.Team == nil && authored(v, q.Reviewer.Login) {
				return reviewRequestModel(q, obj), nil
			}
		}
		if !got.HasNext {
			break
		}
		page.After = got.EndCursor
	}
	team, err := pr.r.pulls.TeamReviewRequested(ctx, v, id)
	if err != nil {
		return nil, fmt.Errorf("twin: team review requests: %w", err)
	}
	if team {
		return nil, viewerNI(ctx, "while a team is asked to review")
	}
	return nil, nil //nolint:nilnil // the viewer is not asked: null
}

// ViewerCanEnableAutoMerge is what enablePullRequestAutoMerge would do with a
// method the repository allows (pullwrite.EnableAutoMerge), adding it to a merge queue
// included: false where it refuses,
// where it is enabled already, and where GitHub can't enable it (no login, an
// archived repository, without write, not open, a draft, a conflict); not
// implemented where the mutation isn't, and for includeStack.
func (pr pullRequestResolver) ViewerCanEnableAutoMerge(ctx context.Context, obj *model.PullRequest, includeStack *bool) (bool, error) {
	if includeStack != nil && *includeStack {
		return false, viewerNI(ctx, "with includeStack")
	}
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil {
		return false, err
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	p := k.p
	if !k.writable() || !k.write() || p.State != prdomain.Open || p.IsDraft || p.MergeState() == prproj.MergeStateDirty {
		return false, nil
	}
	method, err := pullwrite.AutoMergeMethod(ctx, pr.r.pulls, k.v, p)
	if err != nil {
		return false, fmt.Errorf("twin: %w", err)
	}
	answer, err := pullwrite.EnableAutoMerge(ctx, pr.r.pulls, k.v, p, method)
	switch {
	case err != nil:
		return false, fmt.Errorf("twin: %w", err)
	case answer.Off:
		return false, nil
	case answer.Unsupported != nil:
		return false, viewerNI(ctx, "where it turns on GitHub's answer to "+answer.Unsupported.What)
	}
	return !answer.On && answer.Message == "", nil
}

// ViewerCanDisableAutoMerge is what disablePullRequestAutoMerge would do: the
// author or anyone with write, while it is enabled on an open pull request.
// includeStack is not implemented.
func (pr pullRequestResolver) ViewerCanDisableAutoMerge(ctx context.Context, obj *model.PullRequest, includeStack *bool) (bool, error) {
	if includeStack != nil && *includeStack {
		return false, viewerNI(ctx, "with includeStack")
	}
	k, err := pr.pullStandingOf(ctx, obj)
	if err != nil || k.p.AutoMerge == nil || k.p.State != prdomain.Open {
		return false, err // nothing to disable, whoever asks
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	return k.writable() && pullwrite.DisableAutoMerge(k.p, k.Author) == nil, nil
}

// reviewStanding is the viewer's standing on a review and its pull request.
func (rr reviewResolver) reviewStanding(ctx context.Context, obj *model.PullRequestReview) (pullStanding, prproj.Review, error) {
	rv, err := rr.review(ctx, obj)
	if err != nil {
		return pullStanding{}, rv, err
	}
	p, err := rr.r.pulls.PullByID(ctx, viewerOf(ctx), rv.PullRef.ID)
	if err != nil {
		return pullStanding{}, rv, fmt.Errorf("twin: the review's pull request: %w", err)
	}
	k, err := rr.r.standingOn(ctx, p)
	return k, rv, err
}

// ViewerDidAuthor says the viewer wrote the review.
func (rr reviewResolver) ViewerDidAuthor(ctx context.Context, obj *model.PullRequestReview) (bool, error) {
	rv, err := rr.review(ctx, obj)
	return err == nil && authored(viewerOf(ctx), rv.Author.Login), err
}

// appMayReview is whether the review mutation would take an App's token as far
// as its own rules for the review: false where its gate or its guards say
// FORBIDDEN, and their NOT_IMPLEMENTED where the write isn't modelled for an
// App (a locked conversation, an App REST can't serve). An archived repository
// is false, as for a person.
func (r *Resolver) appMayReview(ctx context.Context, mutation string, p prproj.Pull) (bool, error) {
	return r.appMayWrite(ctx, mutation, p, p.Locked)
}

// appMayWrite is appMayReview for any mutation of a pull request, locked as
// writablePull takes it.
func (r *Resolver) appMayWrite(ctx context.Context, mutation string, p prproj.Pull, locked bool) (bool, error) {
	if p.Repository.Archived {
		return false, nil
	}
	err := r.writeGateOf(ctx, mutation)
	if err == nil {
		// Its own record of reach, as issueCommentResolver.mayWrite's.
		err = r.writablePull(withReached(ctx), mutation, p, locked)
	}
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// reviewUpdate is whether updatePullRequestReview would change the review's
// body (reviewwrite.Edit): its author's submitted review; their pending one
// and, for someone with write, another's are not implemented (the mutation
// isn't); anyone else can't. To an App it is the mutation's own answer, so
// another actor's review is not implemented whatever the App's role.
func (rr reviewResolver) reviewUpdate(ctx context.Context, k pullStanding, rv prproj.Review) (bool, error) {
	if isBot(k.v) {
		const mutation = "updatePullRequestReview"
		if ok, err := rr.r.appMayReview(ctx, mutation, k.p); !ok {
			return false, err
		}
		if u := reviewwrite.Edit(string(k.v), rv, "a body"); u != nil {
			return false, unsupportedArg(mutation, u)
		}
		return true, nil
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	mine := authored(k.v, rv.Author.Login)
	switch {
	case !k.writable():
		return false, nil
	case mine && rv.State == prproj.ReviewPending:
		return false, viewerNI(ctx, "of a pending review (its body is given when it is submitted)")
	case mine:
		return true, nil
	case k.write():
		return false, viewerNI(ctx, "of someone else's review by a viewer with write")
	}
	return false, nil
}

// ViewerCanUpdate is reviewUpdate.
func (rr reviewResolver) ViewerCanUpdate(ctx context.Context, obj *model.PullRequestReview) (bool, error) {
	k, rv, err := rr.reviewStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	return rr.reviewUpdate(ctx, k, rv)
}

// ViewerCannotUpdateReasons is why not, as a pull request's.
func (rr reviewResolver) ViewerCannotUpdateReasons(ctx context.Context, obj *model.PullRequestReview) ([]model.CommentCannotUpdateReason, error) {
	k, rv, err := rr.reviewStanding(ctx, obj)
	if err != nil {
		return nil, err
	}
	ok, err := rr.reviewUpdate(ctx, k, rv)
	if err != nil {
		return nil, err
	}
	return cannotUpdate(ok, k), nil
}

// ViewerCanDelete is whether deletePullRequestReview would delete it: its
// author's pending review only (a submitted review can't be deleted).
func (rr reviewResolver) ViewerCanDelete(ctx context.Context, obj *model.PullRequestReview) (bool, error) {
	k, rv, err := rr.reviewStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	mine := authored(k.v, rv.Author.Login) && rv.State == prproj.ReviewPending
	if isBot(k.v) {
		ok, err := rr.r.appMayReview(ctx, "deletePullRequestReview", k.p)
		return ok && mine, err
	}
	return k.writable() && mine, nil // whoever has blocked them
}

// ViewerCanReact is whether addReaction would take the viewer's reaction: a
// submitted review only (a pending one has none), as the pull request's.
func (rr reviewResolver) ViewerCanReact(ctx context.Context, obj *model.PullRequestReview) (bool, error) {
	k, rv, err := rr.reviewStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	if rv.State == prproj.ReviewPending {
		return false, k.reactGate(ctx)
	}
	can, err := rr.r.canReact(ctx, k, obj.ID, prdomain.OnReview)
	if err != nil {
		return false, err
	}
	return rr.r.unlessBlocked(ctx, can, k.p.Repository, blocks.Review(rv))
}

// canMinimize is whether the viewer could hide a published review or review
// comment: false for anyone who isn't its author and lacks write (an issue
// comment's rule), and not implemented for the rest, as minimizeComment
// hides only issue comments in the twin.
func canMinimize(ctx context.Context, k pullStanding, author string, published bool) (bool, error) {
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	if !k.writable() || !published || (!authored(k.v, author) && !k.write()) {
		return false, nil
	}
	return false, viewerNI(ctx, "(minimizeComment hides only issue comments in the twin)")
}

// ViewerCanMinimize is canMinimize.
func (rr reviewResolver) ViewerCanMinimize(ctx context.Context, obj *model.PullRequestReview) (bool, error) {
	k, rv, err := rr.reviewStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	return canMinimize(ctx, k, rv.Author.Login, rv.State != prproj.ReviewPending)
}

// ViewerCanUnminimize is false: no review is minimized in the twin.
func (rr reviewResolver) ViewerCanUnminimize(ctx context.Context, obj *model.PullRequestReview) (bool, error) {
	_, err := rr.review(ctx, obj)
	return false, err
}

// commentStanding is the viewer's standing on a review comment and its pull
// request.
func (cr reviewCommentResolver) commentStanding(ctx context.Context, obj *model.PullRequestReviewComment) (pullStanding, prproj.ReviewComment, error) {
	c, err := cr.comment(ctx, obj)
	if err != nil {
		return pullStanding{}, c, err
	}
	p, err := cr.r.pulls.PullByID(ctx, viewerOf(ctx), c.PullRef.ID)
	if err != nil {
		return pullStanding{}, c, fmt.Errorf("twin: the comment's pull request: %w", err)
	}
	k, err := cr.r.standingOn(ctx, p)
	return k, c, err
}

// ViewerDidAuthor says the viewer wrote the comment.
func (cr reviewCommentResolver) ViewerDidAuthor(ctx context.Context, obj *model.PullRequestReviewComment) (bool, error) {
	c, err := cr.comment(ctx, obj)
	return err == nil && authored(viewerOf(ctx), c.Author.Login), err
}

// appMayChange is appMayReview for a mutation that changes the comment, which
// only its own author's App may (reviewwrite.AppWrite).
func (cr reviewCommentResolver) appMayChange(ctx context.Context, mutation string, k pullStanding, c prproj.ReviewComment) (bool, error) {
	if ok, err := cr.r.appMayReview(ctx, mutation, k.p); !ok {
		return false, err
	}
	err := appWrite(ctx, mutation, c.Author.Login, k.p.Locked)
	return err == nil, err
}

// commentUpdate is whether updatePullRequestReviewComment would change the
// body (reviewwrite.CommentEdit, review_comment_edited): its author's
// published comment; a pending one, and an admin editing someone else's, are
// not implemented (the mutation isn't); anyone else can't.
// To an App it is the mutation's own answer.
func (cr reviewCommentResolver) commentUpdate(ctx context.Context, k pullStanding, c prproj.ReviewComment) (bool, error) {
	if isBot(k.v) {
		const mutation = "updatePullRequestReviewComment"
		if ok, err := cr.appMayChange(ctx, mutation, k, c); !ok {
			return false, err
		}
		if u := reviewwrite.CommentEdit(string(k.v), k.Perm.AtLeast(orgdomain.Admin), c, "a body"); u != nil {
			return false, unsupportedArg(mutation, u)
		}
		return true, nil
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	mine := authored(k.v, c.Author.Login)
	switch {
	case !k.writable():
		return false, nil
	case c.PublishedAt == nil:
		return false, viewerNI(ctx, "of a comment of a pending review")
	case mine:
		return true, nil
	case k.Perm.AtLeast(orgdomain.Admin):
		return false, viewerNI(ctx, "of someone else's comment by an admin")
	}
	return false, nil
}

// ViewerCanUpdate is commentUpdate.
func (cr reviewCommentResolver) ViewerCanUpdate(ctx context.Context, obj *model.PullRequestReviewComment) (bool, error) {
	k, c, err := cr.commentStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	return cr.commentUpdate(ctx, k, c)
}

// ViewerCannotUpdateReasons is why not, as a pull request's.
func (cr reviewCommentResolver) ViewerCannotUpdateReasons(ctx context.Context, obj *model.PullRequestReviewComment) ([]model.CommentCannotUpdateReason, error) {
	k, c, err := cr.commentStanding(ctx, obj)
	if err != nil {
		return nil, err
	}
	ok, err := cr.commentUpdate(ctx, k, c)
	if err != nil {
		return nil, err
	}
	return cannotUpdate(ok, k), nil
}

// ViewerCanDelete is whether deletePullRequestReviewComment would delete it:
// its author or write (review_comment_deleted), a published comment; a
// pending one, and a thread's first comment while it has replies, are not
// implemented (reviewwrite.CommentDeletion). To an App it is the mutation's own
// answer.
func (cr reviewCommentResolver) ViewerCanDelete(ctx context.Context, obj *model.PullRequestReviewComment) (bool, error) {
	k, c, err := cr.commentStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	if isBot(k.v) {
		return cr.appMayDelete(ctx, k, c)
	}
	switch { // whoever has blocked them

	case !k.writable() || (!authored(k.v, c.Author.Login) && !k.write()):
		return false, nil
	case c.PublishedAt == nil:
		return false, viewerNI(ctx, "of a comment of a pending review")
	case c.ReplyToID == 0:
		replies, err := cr.r.hasReplies(ctx, c)
		if err != nil {
			return false, err
		}
		if replies {
			return false, viewerNI(ctx, "of a thread's first comment while it has replies")
		}
	}
	return true, nil
}

// appMayDelete is ViewerCanDelete for an App's token: what
// deletePullRequestReviewComment would do.
func (cr reviewCommentResolver) appMayDelete(ctx context.Context, k pullStanding, c prproj.ReviewComment) (bool, error) {
	const mutation = "deletePullRequestReviewComment"
	if ok, err := cr.appMayChange(ctx, mutation, k, c); !ok {
		return false, err
	}
	replies, err := cr.r.hasReplies(ctx, c)
	if err != nil {
		return false, err
	}
	if u := reviewwrite.CommentDeletion(c, replies); u != nil {
		return false, unsupportedArg(mutation, u)
	}
	return true, nil
}

// ViewerCanReact is whether addReaction would take the viewer's reaction: a
// published comment only, as the pull request's.
func (cr reviewCommentResolver) ViewerCanReact(ctx context.Context, obj *model.PullRequestReviewComment) (bool, error) {
	k, c, err := cr.commentStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	if c.PublishedAt == nil {
		return false, k.reactGate(ctx)
	}
	can, err := cr.r.canReact(ctx, k, obj.ID, prdomain.OnReviewComment)
	if err != nil {
		return false, err
	}
	return cr.r.unlessBlocked(ctx, can, k.p.Repository, blocks.Comment(c.Author))
}

// ViewerCanMinimize is canMinimize.
func (cr reviewCommentResolver) ViewerCanMinimize(ctx context.Context, obj *model.PullRequestReviewComment) (bool, error) {
	k, c, err := cr.commentStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	return canMinimize(ctx, k, c.Author.Login, c.PublishedAt != nil)
}

// ViewerCanUnminimize is false: no review comment is minimized in the twin.
func (cr reviewCommentResolver) ViewerCanUnminimize(ctx context.Context, obj *model.PullRequestReviewComment) (bool, error) {
	_, err := cr.comment(ctx, obj)
	return false, err
}

// threadStanding is the viewer's standing on a thread's pull request, with
// the thread and its first comment.
func (tr threadResolver) threadStanding(ctx context.Context, obj *model.PullRequestReviewThread) (pullStanding, prproj.Thread, prproj.ReviewComment, error) {
	t, err := tr.thread(ctx, obj)
	if err != nil {
		return pullStanding{}, t, prproj.ReviewComment{}, err
	}
	v := viewerOf(ctx)
	root, err := tr.r.pulls.ReviewCommentByID(ctx, v, t.ID)
	if err != nil {
		return pullStanding{}, t, root, fmt.Errorf("twin: the thread's first comment: %w", err)
	}
	p, err := tr.r.pulls.PullByID(ctx, v, t.PullRef.ID)
	if err != nil {
		return pullStanding{}, t, root, fmt.Errorf("twin: the thread's pull request: %w", err)
	}
	k, err := tr.r.standingOn(ctx, p)
	return k, t, root, err
}

// resolvable is whether resolveReviewThread (resolve) or
// unresolveReviewThread would change the thread: the pull request's author
// or write, while it is the other way (review_thread_resolved and
// _unresolved); a thread of a pending review is not implemented
// (reviewwrite.Resolution). To an App it is the mutation's own answer, but that
// a thread already as asked is false, as for a person.
func (tr threadResolver) resolvable(ctx context.Context, obj *model.PullRequestReviewThread, resolve bool) (bool, error) {
	k, t, root, err := tr.threadStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	if isBot(k.v) {
		return tr.appMayResolve(ctx, k, t, root, resolve)
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	if root.PublishedAt == nil {
		return false, viewerNI(ctx, "of a thread of a pending review")
	}
	return k.Edit() && t.IsResolved != resolve, nil
}

// appMayResolve is resolvable for an App's token.
func (tr threadResolver) appMayResolve(ctx context.Context, k pullStanding, t prproj.Thread, root prproj.ReviewComment, resolve bool) (bool, error) {
	mutation := "unresolveReviewThread"
	if resolve {
		mutation = "resolveReviewThread"
	}
	if ok, err := tr.r.appMayReview(ctx, mutation, k.p); !ok {
		return false, err
	}
	if err := appResolution(ctx, mutation, root); err != nil {
		return false, err
	}
	u := reviewwrite.Resolution(t, root, resolve)
	if u != nil && root.PublishedAt == nil {
		return false, unsupportedArg(mutation, u)
	}
	return u == nil, nil
}

// appMayReply is ViewerCanReply for an App's token: what
// addPullRequestReviewThreadReply would do.
func (tr threadResolver) appMayReply(ctx context.Context, k pullStanding, root prproj.ReviewComment) (bool, error) {
	const mutation = "addPullRequestReviewThreadReply"
	if ok, err := tr.r.appMayReview(ctx, mutation, k.p); !ok {
		return false, err
	}
	if u := reviewwrite.Reply(root); u != nil {
		return false, unsupportedArg(mutation, u)
	}
	_, joins, err := tr.r.replyPending(ctx, mutation, k.p, nil)
	if err == nil && !joins {
		err = tr.r.teamAsked(ctx, mutation, k.p, true, "a reply")
	}
	return err == nil, err
}

// ViewerCanResolve and ViewerCanUnresolve are resolvable.
func (tr threadResolver) ViewerCanResolve(ctx context.Context, obj *model.PullRequestReviewThread) (bool, error) {
	return tr.resolvable(ctx, obj, true)
}

func (tr threadResolver) ViewerCanUnresolve(ctx context.Context, obj *model.PullRequestReviewThread) (bool, error) {
	return tr.resolvable(ctx, obj, false)
}

// ViewerCanReply is whether addPullRequestReviewThreadReply would add the
// viewer's reply: anyone signed in who can read the pull request, a locked
// one only with write (canComment). As the mutation, a thread of a pending
// review, a reply into the viewer's pending review started on an earlier
// head (reviewwrite.Draft), and a reply published by someone in a team asked
// to review, or in one under it (reviewwrite.TeamAsked), are not implemented.
func (tr threadResolver) ViewerCanReply(ctx context.Context, obj *model.PullRequestReviewThread) (bool, error) {
	k, _, root, err := tr.threadStanding(ctx, obj)
	if err != nil {
		return false, err
	}
	if isBot(k.v) {
		return tr.appMayReply(ctx, k, root)
	}
	if err := k.gate(ctx); err != nil {
		return false, err
	}
	if can, err := tr.r.unlessBlocked(ctx, k.Comment(), k.p.Repository, blocks.Pull(k.p)); !can {
		return false, err
	}
	if u := reviewwrite.Reply(root); u != nil {
		return false, viewerNI(ctx, "of a thread of a pending review")
	}
	rv, pending, err := tr.r.pendingOf(ctx, k.p)
	if err != nil {
		return false, err
	}
	if pending {
		if u := reviewwrite.Draft(k.p, rv); u != nil {
			return false, viewerNI(ctx, "with "+u.What)
		}
		return true, nil
	}
	in, err := tr.r.pulls.InTeamsAsked(ctx, k.v, k.p.ID)
	if err != nil {
		return false, fmt.Errorf("twin: teams asked to review: %w", err)
	}
	if u := reviewwrite.TeamAsked(k.p, k.v, in, true, "a reply"); u != nil {
		return false, viewerNI(ctx, "for "+u.What)
	}
	return true, nil
}
