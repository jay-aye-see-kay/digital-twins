package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Repository invitations and the collaborator check (card 036), captured in
// org-reads: admin invites ghtwin-charlie to the private private-collab, the
// invitation is pending, charlie accepts.

// ReposCheckCollaborator is GET /repos/{owner}/{repo}/collaborators/{username}:
// 204 if the user is among the repository's collaborators (every affiliation:
// owners, members let in by the base permission, direct grants), else 404.
// It needs push access, as the list does, and answers a viewer without it
// as the list does (needsPush). Captured: a member with read on a private
// repository gets a 404, and a pending invitee is not a collaborator (404)
// (org-reads); a non-member on a public repository gets the list's 403,
// "Must have push access to view repository collaborators.", though the
// description gives this operation no 403 (org-users 549 and 550).
func (s *service) ReposCheckCollaborator(ctx context.Context, params oas.ReposCheckCollaboratorParams) (oas.ReposCheckCollaboratorRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.needsPush(r, collaboratorsNeedPush)
	}
	page, err := s.reader.Collaborators(ctx, v, r.FullName(), orgdb.CollaboratorQuery{Login: params.Username})
	if errors.Is(err, orgdb.ErrForbidden) {
		return nil, x.needsPush(r, collaboratorsNeedPush)
	}
	if err != nil {
		return nil, fmt.Errorf("collaborator: %w", err)
	}
	if page.Total == 0 { // a page of no rows still counts them
		return nil, x.notFound()
	}
	return &oas.ReposCheckCollaboratorNoContent{}, nil
}

// repoInvitation is repository-invitation. The repository is its identity and
// URL templates only (captured: org-reads), the invitee and inviter are
// simple users, and permissions is the invited level's name.
func (x *exchange) repoInvitation(in orgdb.RepoInvitation) *obj {
	return newObj().
		set("id", in.ID).set("repository", x.simpleRepoObj(in.Repo)).
		set("invitee", x.simpleUser(in.Invitee.Actor)).set("inviter", x.simpleUser(in.Inviter.Actor)).
		set("permissions", string(in.Permission)).set("created_at", timestamp(in.CreatedAt)).
		set("expired", in.Expired).
		set("url", fmt.Sprintf("%s/user/repository_invitations/%d", x.api, in.ID)).
		set("html_url", webURL+in.Repo.FullName()+"/invitations").
		set("node_id", ids.RepositoryInvitationNode(in.Repo.ID, in.ID))
}

func (x *exchange) repoInvitations(items []orgdb.RepoInvitation) ([]oas.RepositoryInvitation, error) {
	objs := make([]*obj, len(items))
	for i, in := range items {
		objs[i] = x.repoInvitation(in)
	}
	return decodeAll[oas.RepositoryInvitation](objs)
}

// ReposListInvitations is GET /repos/{owner}/{repo}/invitations: the pending
// invitations, for the repository's admins. Captured (org-reads): admin gets
// charlie's invitation, then an empty list once it is accepted; a member with
// read gets a 403 "Must have admin rights to Repository." Believed: a viewer
// who can't read the repository gets its 404, and an anonymous caller a 401.
func (s *service) ReposListInvitations(ctx context.Context, params oas.ReposListInvitationsParams) (*oas.ReposListInvitationsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.RepoInvitations(ctx, v, r.FullName(), p.args())
	switch {
	case errors.Is(err, orgdb.ErrForbidden):
		return nil, x.fail(http.StatusForbidden, "Must have admin rights to Repository.")
	case err != nil:
		return nil, fmt.Errorf("invitations: %w", err)
	}
	items, err := x.repoInvitations(page.Items)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/invitations", r.ID)
	return &oas.ReposListInvitationsOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}

// ReposListInvitationsForAuthenticatedUser is GET /user/repository_invitations:
// the viewer's own pending invitations, naming repositories they can't read
// yet (captured: org-reads, charlie's invitation to the private
// private-collab).
func (s *service) ReposListInvitationsForAuthenticatedUser(ctx context.Context, params oas.ReposListInvitationsForAuthenticatedUserParams) (oas.ReposListInvitationsForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, genericDocs); err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.ViewerRepoInvitations(ctx, v, p.args())
	if err != nil {
		return nil, fmt.Errorf("invitations: %w", err)
	}
	items, err := x.repoInvitations(page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListInvitationsForAuthenticatedUserOKHeaders{
		Link: optLink(x.link("/user/repository_invitations", p, page.Total)), Response: items,
	}, nil
}
