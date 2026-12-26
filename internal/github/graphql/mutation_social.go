package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The stars, watching and follows mutations (card 079): addStar, removeStar,
// updateSubscription, followUser, unfollowUser, followOrganization and
// unfollowOrganization, the command handlers REST's PUT and DELETE
// /user/starred/{owner}/{repo}, /repos/{owner}/{repo}/subscription and
// /user/following/{username} are (rest/service_social_write.go). Believed,
// none recorded (org-writes.sh's "stars, subscription and follows" block
// would): a node the viewer can't see is NOT_FOUND as node(id:) words it; a
// write that changes nothing (a second star, a follow twice, the state a
// subscription has) is the payload with nothing appended, as REST's 204; a
// block refuses as FORBIDDEN (msgBlockedSocial); following yourself is
// UNPROCESSABLE. A repository is starred and watched, and an issue's
// thread subscribed to (card 101); a topic's star (card 074's topics have no
// stars) and a pull request's, a commit's or a team's subscription are
// NOT_IMPLEMENTED.

// msgBlockedSocial is GitHub's refusal of a star, a watch or a follow a
// block forbids (believed: GitHub's wording for a blocked user's action on
// the web; the API's isn't recorded). REST's 403 says "Forbidden"
// (blockedSocial); both are believed.
const msgBlockedSocial = "You can't perform that action at this time."

func blockedSocial() error { return forbidden(msgBlockedSocial) }

// done is a refusal answered as success: the write changes nothing, so
// nothing is appended (as REST's done).
func done() error { return nil }

// unresolvable is node(id:)'s NOT_FOUND for an ID.
func unresolvable(id string) error {
	return notFound("Could not resolve to a node with the global id of '%s'.", id)
}

// socialRepo is the repository a star or subscription mutation's ID names,
// after the write gate: NOT_FOUND if the viewer can't see it, and
// NOT_IMPLEMENTED for a kind of node the twin can't star or subscribe to
// (unmodelled: what the input field allows that isn't a repository).
func (r *Resolver) socialRepo(ctx context.Context, id string, unmodelled map[ids.Kind]string) (orgproj.Repo, error) {
	if err := r.writeGate(ctx); err != nil {
		return orgproj.Repo{}, err
	}
	// A team's, a pull request's and a commit's IDs aren't [0, id] (ParseNode
	// refuses them), so the kind is the prefix.
	if prefix, _, _ := strings.Cut(id, "_"); unmodelled[ids.Kind(prefix)] != "" {
		return orgproj.Repo{}, notImplementedArg(unmodelled[ids.Kind(prefix)])
	}
	kind, n, err := ids.ParseNode(id)
	if err != nil || kind != ids.Repository {
		return orgproj.Repo{}, unresolvable(id)
	}
	repo, err := r.repoByNode(ctx, id, n)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return orgproj.Repo{}, unresolvable(id)
	case err != nil:
		return orgproj.Repo{}, fmt.Errorf("twin: %w", err)
	}
	return repo, nil
}

// unstarrable are the Starrable kinds that aren't a repository.
var unstarrable = map[ids.Kind]string{ //nolint:gochecknoglobals // a constant table
	ids.Topic: "starring a Topic",
}

// unsubscribable are the Subscribable kinds that aren't a repository.
var unsubscribable = map[ids.Kind]string{ //nolint:gochecknoglobals // a constant table
	ids.Commit: "a Commit's subscription",
	ids.Team:   "a Team's subscription",
}

// writeRepoRelation appends a star or subscription event (refusals as given)
// and reads the repository back for the payload.
func (r *Resolver) writeRepoRelation(ctx context.Context, field string, repo orgproj.Repo, p eventlog.Payload, rf refusals) (*model.Repository, error) {
	if err := r.command(ctx, field, p, rf); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the repository just written: %w", err)
	}
	return repoModel(repo, v)
}

// AddStar stars a repository.
func (m mutationResolver) AddStar(ctx context.Context, input model.AddStarInput) (*model.AddStarPayload, error) {
	repo, err := m.r.socialRepo(ctx, input.StarrableID, unstarrable)
	if err != nil {
		return nil, err
	}
	out, err := m.r.writeRepoRelation(ctx, "Mutation.addStar", repo, orgdomain.RepoStarred{Repo: repo.FullName()},
		refusals{exists: done, blocked: blockedSocial})
	if err != nil {
		return nil, err
	}
	return &model.AddStarPayload{ClientMutationID: input.ClientMutationID, Starrable: out}, nil
}

// RemoveStar takes the viewer's star from a repository.
func (m mutationResolver) RemoveStar(ctx context.Context, input model.RemoveStarInput) (*model.RemoveStarPayload, error) {
	repo, err := m.r.socialRepo(ctx, input.StarrableID, unstarrable)
	if err != nil {
		return nil, err
	}
	out, err := m.r.writeRepoRelation(ctx, "Mutation.removeStar", repo, orgdomain.RepoUnstarred{Repo: repo.FullName()},
		refusals{reference: done})
	if err != nil {
		return nil, err
	}
	return &model.RemoveStarPayload{ClientMutationID: input.ClientMutationID, Starrable: out}, nil
}

// subscriptionStates are the twin's states for SubscriptionState.
var subscriptionStates = map[model.SubscriptionState]orgdomain.Subscription{ //nolint:gochecknoglobals // a constant table
	model.SubscriptionStateSubscribed:   orgdomain.Subscribed,
	model.SubscriptionStateIgnored:      orgdomain.Ignored,
	model.SubscriptionStateUnsubscribed: orgdomain.Unsubscribed,
}

// UpdateSubscription watches, ignores or stops watching a repository, or
// subscribes to or ignores an issue's thread, or removes that subscription
// (card 101). A write that changes nothing (the state the viewer's
// subscription already is) answers the payload and appends nothing.
func (m mutationResolver) UpdateSubscription(ctx context.Context, input model.UpdateSubscriptionInput) (*model.UpdateSubscriptionPayload, error) {
	state, ok := subscriptionStates[input.State]
	if !ok {
		return nil, notImplementedArg("UpdateSubscriptionInput.state " + string(input.State))
	}
	if kind, _, _, err := ids.ParseRepoNode(input.SubscribableID); err == nil && (kind == ids.Issue || kind == ids.PullRequest) {
		return m.updateIssueSubscription(ctx, input, state)
	}
	repo, err := m.r.socialRepo(ctx, input.SubscribableID, unsubscribable)
	if err != nil {
		return nil, err
	}
	// The domain's only ErrInvalid for a state from the table is "already
	// so".
	out, err := m.r.writeRepoRelation(ctx, "Mutation.updateSubscription", repo, orgdomain.RepoSubscriptionSet{Repo: repo.FullName(), State: state},
		refusals{invalid: done, blocked: blockedSocial})
	if err != nil {
		return nil, err
	}
	return &model.UpdateSubscriptionPayload{ClientMutationID: input.ClientMutationID, Subscribable: out}, nil
}

// updateIssueSubscription is updateSubscription on an issue's thread (card
// 101), or a pull request's (card 129, the same thread on its issue facet):
// anyone who can read it may subscribe, ignore or unsubscribe.
// Believed, none recorded (org-writes' block would cover a repository's):
// the refusals as the issue mutations' (FORBIDDEN for who may not, which
// none is, NOT_FOUND for an issue the viewer can't see, and nothing
// appended for a subscription that changes nothing).
func (m mutationResolver) updateIssueSubscription(ctx context.Context, input model.UpdateSubscriptionInput, state orgdomain.Subscription) (*model.UpdateSubscriptionPayload, error) {
	const mutation = "UpdateSubscription"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, read, err := m.r.threadOfNode(ctx, input.SubscribableID)
	if err != nil {
		return nil, err
	}
	if !is.Repository.Archived { // the domain refuses it there
		if err := m.r.notBlocked(ctx, lowerFirst(mutation), is.Repository, blocks.Author{}); err != nil {
			return nil, err
		}
	}
	// The domain keeps no subscriptions (a mention may have made one), so the
	// projection says whether this changes anything.
	cur := orgdomain.Unsubscribed
	if sub, err := m.r.pulls.IssueSubscription(ctx, viewerOf(ctx), is.ID); err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+input.SubscribableID+"'.")
	} else if sub != nil {
		cur = sub.State
	}
	if cur != state {
		if err := m.r.command(ctx, "Mutation.updateSubscription",
			prdomain.IssueSubscriptionSet{Repo: is.Repo, Number: is.Number, State: state},
			refusals{notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) }, reference: done, invalid: done}); err != nil {
			return nil, err
		}
	}
	out, err := read()
	if err != nil {
		return nil, err
	}
	return &model.UpdateSubscriptionPayload{ClientMutationID: input.ClientMutationID, Subscribable: out}, nil
}

// threadOfNode is the issue whose thread a Subscribable ID names: a plain
// issue, or a pull request's issue facet, and how to read the subscribable
// back for the payload.
func (r *Resolver) threadOfNode(ctx context.Context, id string) (prproj.Issue, func() (model.Subscribable, error), error) {
	if kind, _, _, err := ids.ParseRepoNode(id); err == nil && kind == ids.PullRequest {
		p, err := r.draftSubject(ctx, "updateSubscription", id)
		if err != nil {
			return prproj.Issue{}, nil, err
		}
		is, err := r.pulls.IssueByID(ctx, viewerOf(ctx), p.IssueID())
		if err != nil {
			return prproj.Issue{}, nil, fmt.Errorf("twin: the pull request's issue: %w", err)
		}
		return is, func() (model.Subscribable, error) { return r.pullByID(ctx, p.ID) }, nil
	}
	is, err := r.issueOfNode(ctx, id)
	if err != nil {
		return prproj.Issue{}, nil, err
	}
	return is, func() (model.Subscribable, error) { return r.issueRead(ctx, is.ID) }, nil
}

// follow appends a follow or an unfollow of target by the viewer.
func (r *Resolver) follow(ctx context.Context, field, target string, followed bool) error {
	v := string(viewerOf(ctx))
	if followed {
		return r.command(ctx, field, orgdomain.UserFollowed{Login: v, Target: target}, refusals{
			exists:  done,
			invalid: func() error { return unprocessable(orgdomain.FollowSelfMessage) },
			blocked: blockedSocial,
		})
	}
	// Unfollowing someone not followed, or yourself, changes nothing.
	return r.command(ctx, field, orgdomain.UserUnfollowed{Login: v, Target: target}, refusals{reference: done, invalid: done})
}

// followUser follows or unfollows the user an ID names, after the write
// gate, and reads them back.
func (r *Resolver) followUser(ctx context.Context, field, id string, followed bool) (*model.User, error) {
	if err := r.writeGate(ctx); err != nil {
		return nil, err
	}
	u, err := r.nodeUser(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := r.follow(ctx, field, u.Login, followed); err != nil {
		return nil, err
	}
	return userModel(u), nil
}

// FollowUser follows a user.
func (m mutationResolver) FollowUser(ctx context.Context, input model.FollowUserInput) (*model.FollowUserPayload, error) {
	u, err := m.r.followUser(ctx, "Mutation.followUser", input.UserID, true)
	if err != nil {
		return nil, err
	}
	return &model.FollowUserPayload{ClientMutationID: input.ClientMutationID, User: u}, nil
}

// UnfollowUser stops following a user.
func (m mutationResolver) UnfollowUser(ctx context.Context, input model.UnfollowUserInput) (*model.UnfollowUserPayload, error) {
	u, err := m.r.followUser(ctx, "Mutation.unfollowUser", input.UserID, false)
	if err != nil {
		return nil, err
	}
	return &model.UnfollowUserPayload{ClientMutationID: input.ClientMutationID, User: u}, nil
}

// followOrg follows or unfollows the organisation an ID names, after the
// write gate, and reads it back.
func (r *Resolver) followOrg(ctx context.Context, field, id string, followed bool) (*model.Organization, error) {
	if err := r.writeGate(ctx); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	kind, n, err := ids.ParseNode(id)
	var o orgproj.Org
	if err == nil && kind == ids.Organization {
		o, err = r.reader.OrgByID(ctx, v, n)
	} else {
		err = orgproj.ErrNotFound
	}
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, unresolvable(id)
	case err != nil:
		return nil, fmt.Errorf("twin: %w", err)
	}
	if err := r.follow(ctx, field, o.Login, followed); err != nil {
		return nil, err
	}
	if o, err = r.reader.OrgByID(ctx, v, o.ID); err != nil {
		return nil, fmt.Errorf("twin: the organization just followed: %w", err)
	}
	return orgModel(o), nil
}

// FollowOrganization follows an organisation.
func (m mutationResolver) FollowOrganization(ctx context.Context, input model.FollowOrganizationInput) (*model.FollowOrganizationPayload, error) {
	o, err := m.r.followOrg(ctx, "Mutation.followOrganization", input.OrganizationID, true)
	if err != nil {
		return nil, err
	}
	return &model.FollowOrganizationPayload{ClientMutationID: input.ClientMutationID, Organization: o}, nil
}

// UnfollowOrganization stops following an organisation.
func (m mutationResolver) UnfollowOrganization(ctx context.Context, input model.UnfollowOrganizationInput) (*model.UnfollowOrganizationPayload, error) {
	o, err := m.r.followOrg(ctx, "Mutation.unfollowOrganization", input.OrganizationID, false)
	if err != nil {
		return nil, err
	}
	return &model.UnfollowOrganizationPayload{ClientMutationID: input.ClientMutationID, Organization: o}, nil
}
