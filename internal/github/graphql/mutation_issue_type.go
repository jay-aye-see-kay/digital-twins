package graphql

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// The issue type mutations (card 090): createIssueType, updateIssueType and
// deleteIssueType, REST's orgs/create-, update- and delete-issue-type.
// Recorded (issues-graphql): an owner's create, update and delete, the
// delete of a deleted type (NOT_FOUND), and a token without admin:org or
// user refused before it runs (INSUFFICIENT_SCOPES, fieldScopes). Believed:
// a member who isn't an owner is FORBIDDEN (noPermission); a user as the
// owner, and a name or colour the check refuses, are not implemented
// (GitHub's answers weren't recorded).

// issueTypeColor is the domain's colour of GraphQL's, which takes either
// case.
func issueTypeColor(c model.IssueTypeColor) orgdomain.IssueTypeColor {
	return orgdomain.IssueTypeColor(strings.ToLower(string(c)))
}

// issueTypeMutationRefusals are the check's refusals of a type's name.
func issueTypeMutationRefusals(ctx context.Context, mutation string) refusals {
	return refusals{
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		exists:     func() error { return notImplementedArg(mutation + " with an issue type name already taken") },
		invalid:    func() error { return notImplementedArg(mutation + " with an issue type name GitHub refuses") },
	}
}

// CreateIssueType creates a type in an organisation the viewer owns.
func (m mutationResolver) CreateIssueType(ctx context.Context, input model.CreateIssueTypeInput) (*model.CreateIssueTypePayload, error) {
	const mutation = "CreateIssueType"
	if kind, _, err := ids.ParseNode(input.OwnerID); err == nil && kind == ids.User {
		if err := m.r.writeGate(ctx); err != nil {
			return nil, err
		}
		return nil, notImplementedArg("Mutation.createIssueType for a user")
	}
	org, err := m.r.ownedOrg(ctx, input.OwnerID, mutation)
	if err != nil {
		return nil, err
	}
	p := orgdomain.IssueTypeCreated{Org: org.Login, Name: input.Name, Enabled: input.IsEnabled}
	if input.Description != nil {
		p.Description = *input.Description
	}
	if input.Color != nil {
		p.Color = issueTypeColor(*input.Color)
	}
	if err := m.r.command(ctx, "Mutation.createIssueType", p, issueTypeMutationRefusals(ctx, mutation)); err != nil {
		return nil, err
	}
	t, err := m.r.reader.IssueTypeByName(ctx, org.ID, input.Name)
	if err != nil {
		return nil, fmt.Errorf("twin: the issue type just created: %w", err)
	}
	return &model.CreateIssueTypePayload{ClientMutationID: input.ClientMutationID, IssueType: issueTypeModel(t)}, nil
}

// UpdateIssueType changes the fields the input sets.
func (m mutationResolver) UpdateIssueType(ctx context.Context, input model.UpdateIssueTypeInput) (*model.UpdateIssueTypePayload, error) {
	const mutation = "UpdateIssueType"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	t, org, err := m.r.ownedIssueType(ctx, input.IssueTypeID, mutation)
	if err != nil {
		return nil, err
	}
	p := orgdomain.IssueTypeUpdated{Org: org.Login, ID: t.ID, Name: input.Name, Description: input.Description, Enabled: input.IsEnabled}
	if input.Color != nil {
		c := issueTypeColor(*input.Color)
		p.Color = &c
	}
	if err := m.r.command(ctx, "Mutation.updateIssueType", p, issueTypeMutationRefusals(ctx, mutation)); err != nil {
		return nil, err
	}
	return &model.UpdateIssueTypePayload{ClientMutationID: input.ClientMutationID, IssueType: m.r.issueTypeRead(ctx, org, t.ID)}, nil
}

// issueTypeRead reads a type just written back, nil if it is gone.
func (r *Resolver) issueTypeRead(ctx context.Context, org orgdb.Org, id int64) *model.IssueType {
	t, err := r.reader.IssueTypeByID(ctx, org.ID, id)
	if err != nil {
		return nil
	}
	return issueTypeModel(t)
}

// DeleteIssueType deletes a type; the issues that carry it lose it (card
// 091). deletedIssueTypeId is the type's ID (believed: the capture asked
// only for clientMutationId, null).
func (m mutationResolver) DeleteIssueType(ctx context.Context, input model.DeleteIssueTypeInput) (*model.DeleteIssueTypePayload, error) {
	const mutation = "DeleteIssueType"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	t, org, err := m.r.ownedIssueType(ctx, input.IssueTypeID, mutation)
	if err != nil {
		return nil, err
	}
	if err := m.r.command(ctx, "Mutation.deleteIssueType", orgdomain.IssueTypeDeleted{Org: org.Login, ID: t.ID}, refusals{
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		reference: func() error {
			return notFound("Could not resolve to a node with the global id of '%s'.", input.IssueTypeID)
		},
	}); err != nil {
		return nil, err
	}
	id := t.NodeID()
	return &model.DeleteIssueTypePayload{ClientMutationID: input.ClientMutationID, DeletedIssueTypeID: &id}, nil
}
