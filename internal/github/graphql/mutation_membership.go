package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The membership mutations (card 076): removeOutsideCollaborator, the
// command handler REST's DELETE /orgs/{org}/outside_collaborators/{username}
// is. Believed until org-writes.sh's GraphQL block records it (it asks for
// a user who isn't one): an organisation the viewer can't see, or a user
// that isn't one, is NOT_FOUND as node(id:) words it; a viewer who isn't an
// owner is FORBIDDEN (noPermission); an active member is FORBIDDEN with
// REST's message (captured: org-writes-graphql 033); a user with nothing to remove is the payload, with nothing
// appended, as REST's 204.

// msgOutsideIsMember is REST's 422 for a member (GitHub's
// remove-outside-collaborator description), and GraphQL's FORBIDDEN
// (captured: org-writes-graphql 033).
const msgOutsideIsMember = "You cannot specify an organization member to remove as an outside collaborator."

// RemoveOutsideCollaborator removes a user who isn't a member from every
// repository of the organisation.
func (m mutationResolver) RemoveOutsideCollaborator(ctx context.Context, input model.RemoveOutsideCollaboratorInput) (*model.RemoveOutsideCollaboratorPayload, error) {
	const mutation = "RemoveOutsideCollaborator"
	o, err := m.r.ownedOrg(ctx, input.OrganizationID, mutation)
	if err != nil {
		return nil, err
	}
	u, err := m.r.nodeUser(ctx, input.UserID)
	if err != nil {
		return nil, err
	}
	member, err := m.r.reader.OwnMembership(ctx, u, o.Login)
	switch {
	case err == nil && member.State == orgproj.StateActive:
		return nil, forbidden(msgOutsideIsMember)
	case err != nil && !errors.Is(err, orgproj.ErrNotFound):
		return nil, fmt.Errorf("twin: %w", err)
	}
	outside, err := m.r.reader.HasOrgRepoAccess(ctx, o.ID, u.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	if outside {
		if fork, err := m.r.reader.HasPrivateForkOf(ctx, o.ID, u.ID); err != nil {
			return nil, fmt.Errorf("twin: %w", err)
		} else if fork {
			return nil, notImplementedArg("removing a user who has forks of the organization's private repositories (GitHub deletes them)")
		}
		if err := m.r.command(ctx, "Mutation.removeOutsideCollaborator", orgdomain.OutsideCollaboratorRemoved{Org: o.Login, User: u.Login}, refusals{}); err != nil {
			return nil, err
		}
	}
	return &model.RemoveOutsideCollaboratorPayload{ClientMutationID: input.ClientMutationID, RemovedUser: userModel(u)}, nil
}

// nodeUser is the user a mutation's user ID names, or node(id:)'s
// NOT_FOUND.
func (r *Resolver) nodeUser(ctx context.Context, id string) (orgproj.Account, error) {
	kind, n, err := ids.ParseNode(id)
	if err == nil && kind == ids.User {
		var a orgproj.Account
		if a, err = r.reader.AccountByID(ctx, n, orgproj.KindUser); err == nil {
			return a, nil
		}
		if !errors.Is(err, orgproj.ErrNotFound) {
			return orgproj.Account{}, fmt.Errorf("twin: %w", err)
		}
	}
	return orgproj.Account{}, notFound("Could not resolve to a node with the global id of '%s'.", id)
}
