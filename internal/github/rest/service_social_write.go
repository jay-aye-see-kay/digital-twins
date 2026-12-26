package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Stars, watching and follows writes (card 079): the viewer's own star on a
// repository, subscription to it and follow of a user, as command handlers
// (write.go) appending card 069's RepoStarred, RepoUnstarred and
// RepoSubscriptionSet and card 068's UserFollowed and UserUnfollowed.
//
// GitHub's star, unstar, follow and unfollow are idempotent (its docs: each
// answers 204): the domain refuses a write that changes nothing (a second
// star, an unstar of nothing, a follow twice, the state a subscription
// already has), so each of those answers 204 (or the subscription) with
// nothing appended. All believed, none recorded: org-writes.sh's
// "watching, starring and following" pass would confirm each answer.

// The scopes a classic token needs are each write's row in the operations
// table (requireAccepted; that GitHub refuses a token without one is
// believed): a star as the starred check, a subscription as its read, a
// follow user:follow (which user includes). Deleting a subscription sends no
// X-Accepted-OAuth-Scopes at all (captured), so it names the scopes setting
// one takes itself (believed).
var subscribeScopes = []orgdomain.Scope{"notifications", scopeRepo} //nolint:gochecknoglobals // a constant list

// blockedSocial is the answer to a star, a watch, a fork or a follow that a block
// refuses: the repository's owner, or the user to follow, has blocked the
// viewer (believed: 403, from GitHub's docs on blocking, they cannot "Fork,
// watch, pin, or star your repositories" or "Follow you", whose API answer isn't
// recorded; org-writes.sh's block pass would). GraphQL's FORBIDDEN words
// it otherwise (msgBlockedSocial); both are believed.
func (x *exchange) blockedSocial() error { return x.fail(http.StatusForbidden, "Forbidden") }

// errNoSubscription means a subscription just set doesn't read back.
var errNoSubscription = errors.New("no subscription after setting one")

// done is a refusal answered as success: the write changes nothing, so
// nothing is appended (GitHub's idempotent writes).
func done() error { return nil }

// socialRepo is the repository a star or subscription write names, after the
// write gate: 404 without the token's scope (believed, as the reads' 404s)
// or if the viewer can't read it (believed: GitHub's description lists 404).
func (s *service) socialRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string, scope scopeCheck) (orgproj.Repo, error) {
	if _, err := s.user(ctx, x, v, genericDocs); err != nil {
		return orgproj.Repo{}, err
	}
	if err := scope(x.notFound); err != nil {
		return orgproj.Repo{}, err
	}
	return s.repo(ctx, x, v, owner, name)
}

// starAccepts narrows a star write's X-Accepted-OAuth-Scopes to repo alone
// on a private repository (captured: org-writes repo-1 and repo-2), leaving
// the table's public_repo and repo on a public one (captured: search 082
// and 086), as the starred check does.
func (x *exchange) starAccepts(r orgproj.Repo) {
	if r.Private() {
		repo := string(scopeRepo)
		x.acceptedScopes = &repo
	}
}

// ActivityStarRepoForAuthenticatedUser is PUT /user/starred/{owner}/{repo}:
// 204, starred already or not.
func (s *service) ActivityStarRepoForAuthenticatedUser(ctx context.Context, params oas.ActivityStarRepoForAuthenticatedUserParams) (oas.ActivityStarRepoForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.socialRepo(ctx, x, v, params.Owner, params.Repo, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	x.starAccepts(r)
	if err := s.command(x, v, orgdomain.RepoStarred{Repo: r.FullName()}, refusals{exists: done, blocked: x.blockedSocial}); err != nil {
		return nil, err
	}
	return &oas.ActivityStarRepoForAuthenticatedUserNoContent{}, nil
}

// ActivityUnstarRepoForAuthenticatedUser is DELETE
// /user/starred/{owner}/{repo}: 204, starred or not.
func (s *service) ActivityUnstarRepoForAuthenticatedUser(ctx context.Context, params oas.ActivityUnstarRepoForAuthenticatedUserParams) (oas.ActivityUnstarRepoForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.socialRepo(ctx, x, v, params.Owner, params.Repo, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	x.starAccepts(r)
	if err := s.command(x, v, orgdomain.RepoUnstarred{Repo: r.FullName()}, refusals{reference: done}); err != nil {
		return nil, err
	}
	return &oas.ActivityUnstarRepoForAuthenticatedUserNoContent{}, nil
}

// subscriptionState is the state a PUT's body asks for: ignored, or
// subscribed. A body asking for neither (GitHub's "not watching" with a
// subscription, or no body at all) or for both isn't modelled: the twin's
// subscription is watching, ignoring or none (orgdomain.Subscription).
func (x *exchange) subscriptionState(req oas.OptActivitySetRepoSubscriptionReq) (orgdomain.Subscription, error) {
	sub, ign := req.Value.Subscribed.Value && req.Value.Subscribed.Set, req.Value.Ignored.Value && req.Value.Ignored.Set
	switch {
	case ign && !sub:
		return orgdomain.Ignored, nil
	case sub && !ign:
		return orgdomain.Subscribed, nil
	case sub && ign:
		return "", x.notImplemented("a subscription both subscribed and ignored")
	}
	return "", x.notImplemented("a subscription neither subscribed nor ignored")
}

// ActivitySetRepoSubscription is PUT /repos/{owner}/{repo}/subscription:
// the viewer watches or ignores the repository, and gets the subscription
// back, as GET reads it.
func (s *service) ActivitySetRepoSubscription(ctx context.Context, req oas.OptActivitySetRepoSubscriptionReq, params oas.ActivitySetRepoSubscriptionParams) (*oas.RepositorySubscription, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.socialRepo(ctx, x, v, params.Owner, params.Repo, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	state, err := x.subscriptionState(req)
	if err != nil {
		return nil, err
	}
	// The domain's only ErrInvalid for a state the twin makes is "already
	// so": the subscription is answered as it stands.
	if err := s.command(x, v, orgdomain.RepoSubscriptionSet{Repo: r.FullName(), State: state}, refusals{invalid: done, blocked: x.blockedSocial}); err != nil {
		return nil, err
	}
	sub, err := s.reader.ViewerSubscription(ctx, v, r.FullName())
	if err != nil {
		return nil, fmt.Errorf("subscription just written: %w", err)
	}
	if sub == nil {
		return nil, errNoSubscription
	}
	return x.subscriptionBody(r, *sub)
}

// subscriptionBody is a repository subscription as GET and PUT
// /repos/{owner}/{repo}/subscription answer it.
func (x *exchange) subscriptionBody(r orgproj.Repo, sub orgproj.Subscription) (*oas.RepositorySubscription, error) {
	api := x.repoAPI(r.FullName())
	o := newObj().set("subscribed", sub.State == orgdomain.Subscribed).set("ignored", sub.State == orgdomain.Ignored).
		set("reason", nil).set("created_at", timestamp(sub.CreatedAt)).
		set("url", api+"/subscription").set("repository_url", api)
	var out oas.RepositorySubscription
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ActivityDeleteRepoSubscription is DELETE /repos/{owner}/{repo}/subscription:
// 204, subscribed or not. A repository the viewer can't read is a 404
// (believed), though the domain lets a user who lost access drop theirs.
func (s *service) ActivityDeleteRepoSubscription(ctx context.Context, params oas.ActivityDeleteRepoSubscriptionParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return err
	}
	r, err := s.socialRepo(ctx, x, v, params.Owner, params.Repo, x.scoped(subscribeScopes...))
	if err != nil {
		return err
	}
	return s.command(x, v, orgdomain.RepoSubscriptionSet{Repo: r.FullName(), State: orgdomain.Unsubscribed}, refusals{invalid: done})
}

// followTarget is the viewer and the user a follow write names, after the
// write gate: 404 without user:follow (believed, as the key reads' 404s),
// and 404 if there is no such user. An organisation is a 404 too (believed:
// the operation follows a user, and REST's following lists leave
// organisations out; GraphQL's followOrganization follows one).
func (s *service) followTarget(ctx context.Context, x *exchange, v auth.Viewer, login string) (orgproj.Account, orgproj.Account, error) {
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return orgproj.Account{}, orgproj.Account{}, err
	}
	if err := x.requireAccepted(x.notFound); err != nil {
		return orgproj.Account{}, orgproj.Account{}, err
	}
	u, err := s.reader.User(ctx, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Account{}, orgproj.Account{}, x.notFound()
	}
	if err != nil {
		return orgproj.Account{}, orgproj.Account{}, fmt.Errorf("user: %w", err)
	}
	return a, u, nil
}

// UsersFollow is PUT /user/following/{username}: 204, followed already or
// not; 422 for the viewer themselves.
func (s *service) UsersFollow(ctx context.Context, params oas.UsersFollowParams) (oas.UsersFollowRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	a, u, err := s.followTarget(ctx, x, v, params.Username)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.UserFollowed{Login: a.Login, Target: u.Login}, refusals{
		exists:  done,
		invalid: func() error { return x.validationFailed(orgdomain.FollowSelfMessage) },
		blocked: x.blockedSocial,
	}); err != nil {
		return nil, err
	}
	return &oas.UsersFollowNoContent{}, nil
}

// UsersUnfollow is DELETE /user/following/{username}: 204, followed or not,
// the viewer themselves included (believed: nothing to undo).
func (s *service) UsersUnfollow(ctx context.Context, params oas.UsersUnfollowParams) (oas.UsersUnfollowRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	a, u, err := s.followTarget(ctx, x, v, params.Username)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.UserUnfollowed{Login: a.Login, Target: u.Login}, refusals{reference: done, invalid: done}); err != nil {
		return nil, err
	}
	return &oas.UsersUnfollowNoContent{}, nil
}
