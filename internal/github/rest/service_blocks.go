package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Blocks (card 078): an organisation's, for its owners, and the viewer's
// own, read and written. The writes are command handlers (write.go) that
// append orgdomain.UserBlocked and UserUnblocked; what a block does to the
// blocked user's access is the domain's rule. docs/rest-organisation.md
// says what each answers and what of it was observed.

// The scopes the block operations need of a classic token. The reads'
// are captured (X-Accepted-OAuth-Scopes, org-users, both versions: every
// persona's /user/blocks is a 404 without user); the writes' are believed
// to be the same, with admin:org alone for an organisation's (GitHub's
// docs).
const (
	scopeAdminOrg orgdomain.Scope = "admin:org"
	scopeRepo     orgdomain.Scope = "repo"
	scopeUser     orgdomain.Scope = "user"
)

// GitHub's 422 messages for a block it refuses (captured: org-writes
// blocks-1 003, 010 and 011, and blocks-2).
const (
	msgAlreadyBlocked = "Blocked user has already been blocked"
	msgBlockSelf      = "Blocked user cannot be the blocking user"
	msgBlockMember    = "Blocked user is an organization member"
)

// orgBlocker is the organisation the viewer, an owner with a token that
// may, blocks for: 404 to anyone else, as if it didn't exist (captured:
// org-users, alpha, bravo and charlie, a member, a member and a pending
// invitee, in both versions), and 401 anonymously (believed).
func (s *service) orgBlocker(ctx context.Context, x *exchange, v auth.Viewer, login string, scopes ...orgdomain.Scope) (orgproj.Org, error) {
	if err := x.requireAuth(v, genericDocs); err != nil {
		return orgproj.Org{}, err
	}
	o, err := s.org(ctx, x, v, login)
	if err != nil {
		return orgproj.Org{}, err
	}
	if !o.ViewerIsOwner {
		return orgproj.Org{}, x.notFound()
	}
	if err := x.requireScope(x.notFound, scopes...); err != nil {
		return orgproj.Org{}, err
	}
	return o, nil
}

// userBlocker is the viewer, a user whose token has the user scope: 404
// without it (captured: org-users, every persona, both versions). scope is
// the check: a read's own, a write's from its row (requireAccepted).
func (s *service) userBlocker(ctx context.Context, x *exchange, v auth.Viewer, scope scopeCheck) (orgproj.Account, error) {
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return orgproj.Account{}, err
	}
	if err := scope(x.notFound); err != nil {
		return orgproj.Account{}, err
	}
	return a, nil
}

// blockedPage is a page of the users blockerID has blocked, with its Link
// (GitHub's description gives these lists per_page and page but no Link
// header; believed to send one as its other lists do).
func (s *service) blockedPage(ctx context.Context, x *exchange, blockerID int64, path, perPage, page string) ([]oas.SimpleUser, error) {
	p, err := x.paginate(perPage, page)
	if err != nil {
		return nil, err
	}
	all, err := s.reader.Blocked(ctx, blockerID)
	if err != nil {
		return nil, fmt.Errorf("blocks: %w", err)
	}
	args := p.args()
	from, to := min(args.Offset, len(all)), min(args.Offset+args.Size, len(all))
	x.pageLink = x.link(path, p, len(all))
	return x.simpleUsers(all[from:to])
}

// checkBlocked is GitHub's answer to "is login blocked": 204 if so, 404 if
// not or if there is no such user (captured: the 404, org-users; the 204
// believed from GitHub's description).
func (s *service) checkBlocked(ctx context.Context, x *exchange, blockerID int64, login string) error {
	blocked, err := s.reader.IsBlocked(ctx, blockerID, login)
	if err != nil {
		return fmt.Errorf("block: %w", err)
	}
	if !blocked {
		return x.notFound()
	}
	return nil
}

// blockTarget is the user a block names: 404 if there is no such user (an
// organisation can't be blocked; believed).
func (s *service) blockTarget(ctx context.Context, x *exchange, login string) (orgproj.Account, error) {
	a, err := s.reader.User(ctx, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Account{}, x.notFound()
	}
	if err != nil {
		return orgproj.Account{}, fmt.Errorf("user: %w", err)
	}
	return a, nil
}

// OrgsListBlockedUsers is GET /orgs/{org}/blocks: to an owner, the users the
// organisation has blocked (captured: org-users, admin's [] in both
// versions, with an ETag).
func (s *service) OrgsListBlockedUsers(ctx context.Context, params oas.OrgsListBlockedUsersParams) ([]oas.SimpleUser, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgBlocker(ctx, x, v, params.Org, scopeAdminOrg, scopeRepo)
	if err != nil {
		return nil, err
	}
	return s.blockedPage(ctx, x, o.ID, "/orgs/"+params.Org+"/blocks", params.PerPage.Value, params.Page.Value)
}

// OrgsCheckBlockedUser is GET /orgs/{org}/blocks/{username}.
func (s *service) OrgsCheckBlockedUser(ctx context.Context, params oas.OrgsCheckBlockedUserParams) (oas.OrgsCheckBlockedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.orgBlocker(ctx, x, v, params.Org, scopeAdminOrg, scopeRepo)
	if err != nil {
		return nil, err
	}
	if err := s.checkBlocked(ctx, x, o.ID, params.Username); err != nil {
		return nil, err
	}
	return &oas.OrgsCheckBlockedUserNoContent{}, nil
}

// OrgsBlockUser is PUT /orgs/{org}/blocks/{username}: an owner blocking a
// user who isn't a member (captured: org-writes blocks-1 and blocks-2).
func (s *service) OrgsBlockUser(ctx context.Context, params oas.OrgsBlockUserParams) (oas.OrgsBlockUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	o, err := s.orgBlocker(ctx, x, v, params.Org, scopeAdminOrg)
	if err != nil {
		return nil, err
	}
	u, err := s.blockTarget(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.UserBlocked{Blocker: o.Login, User: u.Login}, refusals{
		exists:  func() error { return x.validationFailed(msgAlreadyBlocked) },
		invalid: func() error { return x.validationFailed(msgBlockMember) },
	}); err != nil {
		return nil, err
	}
	return &oas.OrgsBlockUserNoContent{}, nil
}

// OrgsUnblockUser is DELETE /orgs/{org}/blocks/{username}: 204, and 204
// with nothing changed if the user isn't blocked (captured: org-writes
// blocks-1 005, a member never blocked).
func (s *service) OrgsUnblockUser(ctx context.Context, params oas.OrgsUnblockUserParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return err
	}
	o, err := s.orgBlocker(ctx, x, v, params.Org, scopeAdminOrg)
	if err != nil {
		return err
	}
	u, err := s.blockTarget(ctx, x, params.Username)
	if err != nil {
		return err
	}
	return s.unblock(ctx, x, v, o.ID, o.Login, u.Login)
}

// unblock appends the unblocking of user by blocker, if it is blocked:
// unblocking a user who isn't is a 204 that changes nothing (captured:
// org-writes blocks-1 005 and 013).
func (s *service) unblock(ctx context.Context, x *exchange, v auth.Viewer, blockerID int64, blocker, user string) error {
	blocked, err := s.reader.IsBlocked(ctx, blockerID, user)
	if err != nil {
		return fmt.Errorf("block: %w", err)
	}
	if !blocked {
		return nil
	}
	return s.command(x, v, orgdomain.UserUnblocked{Blocker: blocker, User: user}, refusals{reference: x.notFound})
}

// UsersListBlockedByAuthenticatedUser is GET /user/blocks.
func (s *service) UsersListBlockedByAuthenticatedUser(ctx context.Context, params oas.UsersListBlockedByAuthenticatedUserParams) (oas.UsersListBlockedByAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.userBlocker(ctx, x, v, x.scoped(scopeUser))
	if err != nil {
		return nil, err
	}
	items, err := s.blockedPage(ctx, x, a.ID, "/user/blocks", params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	out := oas.UsersListBlockedByAuthenticatedUserOKApplicationJSON(items)
	return &out, nil
}

// UsersCheckBlocked is GET /user/blocks/{username}.
func (s *service) UsersCheckBlocked(ctx context.Context, params oas.UsersCheckBlockedParams) (oas.UsersCheckBlockedRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.userBlocker(ctx, x, v, x.scoped(scopeUser))
	if err != nil {
		return nil, err
	}
	if err := s.checkBlocked(ctx, x, a.ID, params.Username); err != nil {
		return nil, err
	}
	return &oas.UsersCheckBlockedNoContent{}, nil
}

// UsersBlock is PUT /user/blocks/{username} (captured: org-writes
// blocks-1 and blocks-2).
func (s *service) UsersBlock(ctx context.Context, params oas.UsersBlockParams) (oas.UsersBlockRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	a, err := s.userBlocker(ctx, x, v, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	u, err := s.blockTarget(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.UserBlocked{Blocker: a.Login, User: u.Login}, refusals{
		exists:  func() error { return x.validationFailed(msgAlreadyBlocked) },
		invalid: func() error { return x.validationFailed(msgBlockSelf) },
	}); err != nil {
		return nil, err
	}
	return &oas.UsersBlockNoContent{}, nil
}

// UsersUnblock is DELETE /user/blocks/{username}: 204, and 204 with
// nothing changed if the user isn't blocked (captured: org-writes blocks-1
// 013, a second unblock).
func (s *service) UsersUnblock(ctx context.Context, params oas.UsersUnblockParams) (oas.UsersUnblockRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	a, err := s.userBlocker(ctx, x, v, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	u, err := s.blockTarget(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	if err := s.unblock(ctx, x, v, a.ID, a.Login, u.Login); err != nil {
		return nil, err
	}
	return &oas.UsersUnblockNoContent{}, nil
}
