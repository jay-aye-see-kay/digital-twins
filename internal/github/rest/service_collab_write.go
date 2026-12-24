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

// Collaborator and repository invitation writes (card 075), as command
// handlers (write.go). docs/rest-organisation.md#writes says what each
// answers and what of it was observed: org-reads recorded admin inviting
// ghtwin-charlie (201), charlie accepting (204), admin removing charlie (204)
// and cancelling the accepted invitation (404); the issue and git captures
// recorded admin adding the member bravo (204). The rest is believed.

// msgOwnerNotCollaborator is GitHub's 422 for adding a user's repository's
// owner as its collaborator (believed: GitHub's answer outside the captures).
const msgOwnerNotCollaborator = "Repository owner cannot be a collaborator"

// msgBlockedCollaborator is the 422 for adding or inviting a user the
// repository's owner has blocked, or who and the admin have blocked one
// another (orgdomain.ErrBlocked, card 078). Believed: GitHub's docs say a
// blocked user can't be added as a collaborator, and its wording isn't
// captured.
const msgBlockedCollaborator = "User is blocked"

// msgBelowBaseFmt is GitHub's refusal of a permission below the
// organisation's base one, for a member (add-collaborator's description:
// "Cannot assign {member} permission of {role name}"). Believed: that the
// member is named by login and the role as role_name has it.
const msgBelowBaseFmt = "Cannot assign %s permission of %s"

// permPull is read as REST names it, and permPush write: add-collaborator's
// default (GitHub's description).
const (
	permPull = "pull"
	permPush = "push"
)

// addPermission reads add-collaborator's permission names (GitHub's
// description: pull, triage, moderate, push, maintain, admin, or a custom
// role), as the list's permission filter reads them (collaboratorQuery).
func addPermission(name string) (orgdomain.Permission, bool) {
	switch name {
	case permPull:
		return orgdomain.Read, true
	case "triage":
		return orgdomain.Triage, true
	case permPush:
		return orgdomain.Write, true
	case "maintain":
		return orgdomain.Maintain, true
	case wordAdmin:
		return orgdomain.Admin, true
	}
	return "", false
}

// repoAdmin finds the repository an invitation write names: its 404 for a
// viewer who can't see it, and GitHub's 403 for one who sees it but isn't an
// admin (captured: org-writes repo-2 049, alpha cancelling an invitation with
// read, and the invitation list's in org-reads).
func (s *service) repoAdmin(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	return s.repoAdminOr(ctx, x, v, owner, name, func() error { return x.fail(http.StatusForbidden, msgNeedRepoAdmin) })
}

// repoAdminOr is repoAdmin with refuse for a viewer who sees the repository
// but isn't an admin: a collaborator write's is the 404 (captured: org-writes
// repo-2 025, alpha with read adding a collaborator).
func (s *service) repoAdminOr(ctx context.Context, x *exchange, v auth.Viewer, owner, name string, refuse func() error) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return orgproj.Repo{}, err
	}
	if !r.Permission.AtLeast(orgdomain.Admin) {
		return orgproj.Repo{}, refuse()
	}
	return r, nil
}

// targetUser is the user a collaborator write names: GitHub's 404 if there
// is none (believed; org-writes.sh asks for nobody-ghtwin-404).
func (s *service) targetUser(ctx context.Context, x *exchange, login string) (orgproj.Account, error) {
	u, err := s.reader.User(ctx, login)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Account{}, x.notFound()
	}
	if err != nil {
		return orgproj.Account{}, fmt.Errorf("user: %w", err)
	}
	return u, nil
}

// ReposAddCollaborator is PUT /repos/{owner}/{repo}/collaborators/{username}.
// What it does depends on where the user stands (orgproj.Standing):
//
//   - already a collaborator: the permission changes, or nothing does, and
//     the answer is 204 either way (GitHub's description);
//   - invited and pending: 201 with the existing invitation, and nothing
//     changes (believed, from GitHub answering a repeated organisation
//     invitation so, docs/raw-captures.md#card-049-progress);
//   - an active member of the owning organisation: added directly, 204
//     (captured: issues-rest, issues-graphql and git-rest, admin adding
//     bravo);
//   - anyone else: invited, 201 with the invitation and its URL in Location
//     (captured: org-reads 056, admin inviting charlie).
//
// An active member can't be given less than the organisation's base
// permission: 422 (GitHub's description; believed). An invitation past
// orgdomain.RepoInvitationLimit in 24 hours is 422 too (the same: "You are
// limited to sending 50 invitations to a repository per 24 hour period", and
// its 422 "validation failed, or the endpoint has been spammed"; the wording
// is believed).
//
// The permission is only read on an organisation's repository (GitHub's
// description); a user's repository has write collaborators only, so it is
// write there whatever was sent (believed).
func (s *service) ReposAddCollaborator(ctx context.Context, req oas.OptReposAddCollaboratorReq, params oas.ReposAddCollaboratorParams) (oas.ReposAddCollaboratorRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repoAdminOr(ctx, x, v, params.Owner, params.Repo, x.notFound)
	if err != nil {
		return nil, err
	}
	perm, err := x.permissionToAdd(r, req)
	if err != nil {
		return nil, err
	}
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	st, err := s.reader.Standing(ctx, r.ID, u)
	if err != nil {
		return nil, fmt.Errorf("standing: %w", err)
	}
	ref := refusals{
		notAllowed: x.notFound,
		invalid:    func() error { return x.validationFailed(msgOwnerNotCollaborator) },
		blocked:    func() error { return x.validationFailed(msgBlockedCollaborator) },
	}
	full := r.FullName()
	switch {
	case st.Member && orgdomain.BelowBase(perm, st.Base):
		return nil, x.validationFailed(fmt.Sprintf(msgBelowBaseFmt, u.Login, roleName(perm)))
	case st.Direct != orgdomain.None:
		if st.Direct != perm {
			p := orgdomain.CollaboratorPermissionChanged{Repo: full, User: u.Login, Permission: perm}
			if err := s.command(x, v, p, ref); err != nil {
				return nil, err
			}
		}
		return &oas.ReposAddCollaboratorNoContent{}, nil
	case st.Invitation != 0:
		return s.existingInvitation(ctx, x, v, st.Invitation, perm)
	case st.Member:
		if err := s.command(x, v, orgdomain.CollaboratorAdded{Repo: full, User: u.Login, Permission: perm}, ref); err != nil {
			return nil, err
		}
		return &oas.ReposAddCollaboratorNoContent{}, nil
	}
	sent, err := s.reader.RepoInvitationsSent(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("invitations sent: %w", err)
	}
	if sent >= orgdomain.RepoInvitationLimit {
		return nil, x.validationFailed(msgValidationFailed)
	}
	if err := s.command(x, v, orgdomain.CollaboratorInvited{Repo: full, User: u.Login, Permission: perm}, ref); err != nil {
		return nil, err
	}
	if st, err = s.reader.Standing(ctx, r.ID, u); err != nil {
		return nil, fmt.Errorf("the invitation just made: %w", err)
	}
	return s.createdInvitation(ctx, x, v, st.Invitation)
}

// permissionToAdd is the permission add-collaborator's body asks for: push
// (GitHub's default, and ogen's when the body leaves it out) unless it says
// otherwise, and write whatever it says on a user's repository.
func (x *exchange) permissionToAdd(r orgproj.Repo, req oas.OptReposAddCollaboratorReq) (orgdomain.Permission, error) {
	name := permPush
	if b, ok := req.Get(); ok {
		name = b.Permission.Or(name)
	}
	perm, ok := addPermission(name)
	switch {
	case r.Owner.Kind != orgproj.KindOrganization:
		return orgdomain.Write, nil
	case name == "moderate":
		return "", x.notImplemented("permission moderate (the twin has no moderator role)")
	case !ok:
		return "", x.notImplemented(fmt.Sprintf("permission %q (a custom repository role, or GitHub's answer to one that isn't)", name))
	}
	return perm, nil
}

// existingInvitation is add-collaborator's answer for a user already invited:
// the invitation, unchanged. Inviting again at another permission, or after
// the invitation expired, isn't modelled: whether GitHub changes or renews
// the invitation wasn't captured, so the twin says so rather than guess.
func (s *service) existingInvitation(ctx context.Context, x *exchange, v auth.Viewer, id int64, perm orgdomain.Permission) (oas.ReposAddCollaboratorRes, error) {
	in, err := s.reader.RepoInvitationByID(ctx, v, id)
	if err != nil {
		return nil, fmt.Errorf("invitation: %w", err)
	}
	switch {
	case in.Expired:
		return nil, x.notImplemented("inviting a user again after their invitation expired")
	case in.Permission != perm:
		return nil, x.notImplemented("inviting a pending invitee again at another permission")
	}
	return s.createdInvitation(ctx, x, v, id)
}

// createdInvitation is add-collaborator's 201: the invitation as the lists
// show it but without expired, and its URL for the invitee in Location
// (captured: org-reads 056).
func (s *service) createdInvitation(ctx context.Context, x *exchange, v auth.Viewer, id int64) (*oas.RepositoryInvitation, error) {
	body, err := s.invitationBody(ctx, x, v, id)
	if err != nil {
		return nil, err
	}
	body.Expired = oas.OptBool{}
	x.location = fmt.Sprintf("%s/user/repository_invitations/%d", x.api, id)
	return body, nil
}

// invitationBody is the invitation as the lists show it, read back after a
// write (believed for update-invitation's 200, expired included).
func (s *service) invitationBody(ctx context.Context, x *exchange, v auth.Viewer, id int64) (*oas.RepositoryInvitation, error) {
	in, err := s.reader.RepoInvitationByID(ctx, v, id)
	if err != nil {
		return nil, fmt.Errorf("invitation: %w", err)
	}
	var body oas.RepositoryInvitation
	if err := decodeInto(x.repoInvitation(in), &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// ReposRemoveCollaborator is DELETE
// /repos/{owner}/{repo}/collaborators/{username} (captured: org-reads 079,
// admin removing charlie, 204). An admin may remove anyone, and a
// collaborator themselves (GitHub's description); anyone else who sees the
// repository gets the 404 (captured: org-writes repo-2 032, alpha with read). Removing a user who isn't a
// collaborator is 204 with nothing changed (believed: org-writes.sh asks it);
// one with a pending invitation instead isn't modelled, because whether
// GitHub cancels it wasn't captured. Nor is one with a fork of a private
// repository, which GitHub deletes ("If the user had their own fork of the
// repository, the fork will be deleted", the description; a public one's fork
// is kept, believed from GitHub's docs on forks).
func (s *service) ReposRemoveCollaborator(ctx context.Context, params oas.ReposRemoveCollaboratorParams) (oas.ReposRemoveCollaboratorRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	needAdmin := x.notFound
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	self := orgdomain.Fold(string(v)) == orgdomain.Fold(u.Login)
	if !self && !r.Permission.AtLeast(orgdomain.Admin) {
		return nil, needAdmin()
	}
	st, err := s.reader.Standing(ctx, r.ID, u)
	if err != nil {
		return nil, fmt.Errorf("standing: %w", err)
	}
	switch {
	case st.Direct != orgdomain.None:
	case st.Invitation != 0:
		return nil, x.notImplemented("removing a pending invitee as a collaborator (cancel the invitation)")
	default:
		return &oas.ReposRemoveCollaboratorNoContent{}, nil
	}
	forked, err := s.reader.HasForkOfPrivate(ctx, r.ID, u.ID)
	if err != nil {
		return nil, fmt.Errorf("forks: %w", err)
	}
	if forked {
		return nil, x.notImplemented("removing a collaborator who has a fork of the private repository (GitHub deletes it)")
	}
	if err := s.command(x, v, orgdomain.CollaboratorRemoved{Repo: r.FullName(), User: u.Login}, refusals{notAllowed: needAdmin}); err != nil {
		return nil, err
	}
	return &oas.ReposRemoveCollaboratorNoContent{}, nil
}

// repoInvitationIn is the invitation an admin's write names, if it is one of
// the repository's: GitHub's 404 otherwise, as for one already accepted
// (captured: org-reads 080, with the operation's documentation_url).
func (s *service) repoInvitationIn(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, id int) (orgproj.RepoInvitation, error) {
	in, err := s.reader.RepoInvitationByID(ctx, v, int64(id))
	if errors.Is(err, orgproj.ErrNotFound) || err == nil && in.Repo.ID != r.ID {
		return orgproj.RepoInvitation{}, x.notFound()
	}
	if err != nil {
		return orgproj.RepoInvitation{}, fmt.Errorf("invitation: %w", err)
	}
	return in, nil
}

// ReposUpdateInvitation is PATCH /repos/{owner}/{repo}/invitations/{id}: an
// admin changing the permission a pending invitation grants, expired or not,
// answered with the invitation (believed: not captured; org-writes.sh has
// it). No permissions, or the same one, changes nothing. On a user's
// repository the only permission is write, and asking for another isn't
// modelled (GitHub's answer wasn't captured).
func (s *service) ReposUpdateInvitation(ctx context.Context, req oas.OptReposUpdateInvitationReq, params oas.ReposUpdateInvitationParams) (*oas.RepositoryInvitation, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repoAdmin(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	in, err := s.repoInvitationIn(ctx, x, v, r, params.InvitationID)
	if err != nil {
		return nil, err
	}
	var asked oas.ReposUpdateInvitationReqPermissions
	if b, ok := req.Get(); ok {
		asked = b.Permissions.Or("")
	}
	perm := orgdomain.Permission(asked)
	switch {
	case asked == oas.ReposUpdateInvitationReqPermissionsModerate:
		return nil, x.notImplemented("permissions moderate (the twin has no moderator role)")
	case asked != "" && perm != in.Permission:
		p := orgdomain.CollaboratorInvitationChanged{Repo: r.FullName(), User: in.Invitee.Login, Permission: perm}
		if err := s.command(x, v, p, refusals{notAllowed: func() error {
			return x.notImplemented("an invitation to a user's repository at a permission other than write")
		}}); err != nil {
			return nil, err
		}
	}
	return s.invitationBody(ctx, x, v, in.ID)
}

// ReposDeleteInvitation is DELETE /repos/{owner}/{repo}/invitations/{id}: an
// admin cancelling a pending invitation, expired or not, 204 (believed: the
// only capture is org-reads 080's 404 for one already accepted, which a
// second cancel also gets). The invitee declining is the user's own DELETE.
func (s *service) ReposDeleteInvitation(ctx context.Context, params oas.ReposDeleteInvitationParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repoAdmin(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return err
	}
	in, err := s.repoInvitationIn(ctx, x, v, r, params.InvitationID)
	if err != nil {
		return err
	}
	needAdmin := func() error { return x.fail(http.StatusForbidden, msgNeedRepoAdmin) }
	return s.command(x, v, orgdomain.CollaboratorInvitationRemoved{Repo: r.FullName(), User: in.Invitee.Login}, refusals{notAllowed: needAdmin})
}

// viewerInvitation is the invitation the invitee's write names. The domain
// decides who may accept or decline it (the invitee, before it expires for an
// accept); GitHub hides another's invitation, so every refusal is its 404
// (believed, as is the 404 for an expired one: no capture asked).
func (s *service) viewerInvitation(ctx context.Context, x *exchange, v auth.Viewer, id int) (orgproj.RepoInvitation, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.RepoInvitation{}, err
	}
	if _, err := s.user(ctx, x, v, genericDocs); err != nil {
		return orgproj.RepoInvitation{}, err
	}
	// The accepted scopes are captured (org-reads 066); the 404 without them
	// is believed, as for a repository the token can't reach.
	if err := x.requireScope(x.notFound, "repo", "public_repo", "repo:invite"); err != nil {
		return orgproj.RepoInvitation{}, err
	}
	in, err := s.reader.RepoInvitationByID(ctx, v, int64(id))
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.RepoInvitation{}, x.notFound()
	}
	if err != nil {
		return orgproj.RepoInvitation{}, fmt.Errorf("invitation: %w", err)
	}
	return in, nil
}

// ReposAcceptInvitationForAuthenticatedUser is PATCH
// /user/repository_invitations/{id}: the invitee accepting, 204, and they are
// a collaborator at the invited permission (captured: org-reads 066, charlie
// accepting; Deprecation and Sunset on 2022-11-28).
func (s *service) ReposAcceptInvitationForAuthenticatedUser(ctx context.Context, params oas.ReposAcceptInvitationForAuthenticatedUserParams) (oas.ReposAcceptInvitationForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	in, err := s.viewerInvitation(ctx, x, v, params.InvitationID)
	if err != nil {
		return nil, err
	}
	p := orgdomain.CollaboratorInvitationAccepted{Repo: in.Repo.FullName(), User: in.Invitee.Login}
	if err := s.command(x, v, p, refusals{notAllowed: x.notFound}); err != nil {
		return nil, err
	}
	return &oas.ReposAcceptInvitationForAuthenticatedUserNoContent{}, nil
}

// ReposDeclineInvitationForAuthenticatedUser is DELETE
// /user/repository_invitations/{id}: the invitee declining, expired or not,
// 204 (believed: not captured; org-writes.sh has it).
func (s *service) ReposDeclineInvitationForAuthenticatedUser(ctx context.Context, params oas.ReposDeclineInvitationForAuthenticatedUserParams) (oas.ReposDeclineInvitationForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	in, err := s.viewerInvitation(ctx, x, v, params.InvitationID)
	if err != nil {
		return nil, err
	}
	p := orgdomain.CollaboratorInvitationDeclined{Repo: in.Repo.FullName(), User: in.Invitee.Login}
	if err := s.command(x, v, p, refusals{notAllowed: x.notFound}); err != nil {
		return nil, err
	}
	return &oas.ReposDeclineInvitationForAuthenticatedUserNoContent{}, nil
}
