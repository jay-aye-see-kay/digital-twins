package graphql

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Issue types (card 090): Organization.issueTypes to its members,
// Repository.issueTypes and issueType (its owner's enabled ones) to whoever
// reads the repository, and node(id:) of a type to the organisation's
// members. Recorded (issues-graphql): the lab's three defaults through both
// lists, to admin and bravo, members. Believed: what a non-member gets from
// Organization.issueTypes (not implemented, rather than a guess), the
// connections paging by position (no capture read a cursor), and the colour
// in upper case for every type (the capture's were created and read in upper
// case).

// needIssueTypes is what an installation token needs to list an
// organisation's types, as REST's orgs/list-issue-types (believed).
var needIssueTypes = auth.Permissions{{"issue_types": levelRead}} //nolint:gochecknoglobals // a constant set

// issueTypeModel is GraphQL's IssueType. isPrivate (deprecated), issues
// (card 093) and pinnedFields are not served.
func issueTypeModel(t orgdb.IssueType) *model.IssueType {
	return &model.IssueType{
		ID: t.NodeID(), Name: t.Name, Description: t.Description,
		Color: model.IssueTypeColor(strings.ToUpper(string(t.Color))), IsEnabled: t.Enabled,
	}
}

// issueTypeConnection pages a list of types by position, ordered as
// orderBy asks: creation (ID) order by default, or by name.
func issueTypeConnection(ctx context.Context, ts []orgdb.IssueType, after, before *string, first, last *int, orderBy *model.IssueTypeOrder) (*model.IssueTypeConnection, error) {
	if orderBy != nil {
		ts = slices.Clone(ts)
		if orderBy.Field == model.IssueTypeOrderFieldName {
			slices.SortStableFunc(ts, func(a, b orgdb.IssueType) int {
				return cmp.Or(cmp.Compare(orgdomain.Fold(a.Name), orgdomain.Fold(b.Name)), cmp.Compare(a.ID, b.ID))
			})
		}
		if orderBy.Direction == model.OrderDirectionDesc {
			slices.Reverse(ts)
		}
	}
	return serveConn(ctx, prArgs(first, last, after, before, "issueTypes"), true,
		func(p statedb.PageArgs) (statedb.Paged[orgdb.IssueType], error) {
			return statedb.PaginatePositions(ts, p)
		},
		plainConn[model.IssueTypeEdge, model.IssueTypeConnection](infallible(issueTypeModel)))
}

// IssueTypes is Organization.issueTypes: every type, disabled ones too, to
// a member (recorded: bravo's and admin's). A non-member's answer wasn't
// recorded (REST's list is a 404 to one), so it is not implemented.
func (o organizationResolver) IssueTypes(ctx context.Context, obj *model.Organization, after, before *string, first, last *int, orderBy *model.IssueTypeOrder) (*model.IssueTypeConnection, error) {
	org, err := o.r.reader.Org(ctx, viewerOf(ctx), obj.Login)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Organization with the login of '"+obj.Login+"'.")
	}
	if !org.ViewerIsMember {
		return nil, notImplementedArg("Organization.issueTypes for a viewer who isn't a member")
	}
	ts, err := o.r.reader.IssueTypes(ctx, org.ID, false)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return issueTypeConnection(ctx, ts, after, before, first, last, orderBy)
}

// repoIssueTypes are the repository's owner's enabled types, none for a
// user's repository (believed: a user account has none).
func (rr repositoryResolver) repoIssueTypes(ctx context.Context, obj *model.Repository) ([]orgdb.IssueType, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("twin: %w: a repository without its database ID", orgdb.ErrNotFound)
	}
	repo, err := rr.r.reader.RepoByID(ctx, viewerOf(ctx), int64(*obj.DatabaseID))
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	if repo.Owner.Kind != orgdb.KindOrganization {
		return nil, nil
	}
	ts, err := rr.r.reader.IssueTypes(ctx, repo.Owner.ID, true)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return ts, nil
}

// IssueTypes is Repository.issueTypes (recorded: bravo's, the lab's three).
func (rr repositoryResolver) IssueTypes(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, orderBy *model.IssueTypeOrder) (*model.IssueTypeConnection, error) {
	ts, err := rr.repoIssueTypes(ctx, obj)
	if err != nil {
		return nil, err
	}
	return issueTypeConnection(ctx, ts, after, before, first, last, orderBy)
}

// IssueType is Repository.issueType(name:): one of its enabled types, in any
// case, or null (believed, as Repository.label's).
func (rr repositoryResolver) IssueType(ctx context.Context, obj *model.Repository, name string) (*model.IssueType, error) {
	ts, err := rr.repoIssueTypes(ctx, obj)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		if orgdomain.Fold(t.Name) == orgdomain.Fold(name) {
			return issueTypeModel(t), nil
		}
	}
	return nil, nil //nolint:nilnil // GraphQL's null: no type of that name
}

// memberIssueType is the type a node ID names, for a member of its
// organisation: ErrNotFound for anyone else, as if it didn't exist
// (believed, as REST's list), and for an ID of another shape.
func (r *Resolver) memberIssueType(ctx context.Context, id string) (orgdb.IssueType, orgdb.Org, error) {
	kind, orgID, typeID, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.IssueType {
		return orgdb.IssueType{}, orgdb.Org{}, orgdb.ErrNotFound
	}
	org, err := r.reader.OrgByID(ctx, viewerOf(ctx), orgID)
	if err != nil {
		return orgdb.IssueType{}, orgdb.Org{}, fmt.Errorf("twin: %w", err)
	}
	if !org.ViewerIsMember {
		return orgdb.IssueType{}, orgdb.Org{}, orgdb.ErrNotFound
	}
	t, err := r.reader.IssueTypeByID(ctx, org.ID, typeID)
	if err != nil {
		return orgdb.IssueType{}, orgdb.Org{}, fmt.Errorf("twin: %w", err)
	}
	return t, org, nil
}

// issueTypeNode is node(id:) of an issue type.
func (r *Resolver) issueTypeNode(ctx context.Context, id string) (model.Node, error) {
	t, _, err := r.memberIssueType(ctx, id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return issueTypeModel(t), nil
}

// ownedIssueType is the type a mutation's ID names, for a mutation past its
// write gate: NOT_FOUND as node(id:) words it if the viewer can't see it
// (recorded: deleteIssueType of a deleted type), FORBIDDEN unless they own
// its organisation (believed).
func (r *Resolver) ownedIssueType(ctx context.Context, id, mutation string) (orgdb.IssueType, orgdb.Org, error) {
	t, org, err := r.memberIssueType(ctx, id)
	switch {
	case errors.Is(err, orgdb.ErrNotFound):
		return t, org, notFound("Could not resolve to a node with the global id of '%s'.", id)
	case err != nil:
		return t, org, fmt.Errorf("twin: %w", err)
	case !org.ViewerIsOwner:
		return t, org, noPermission(viewerOf(ctx), mutation)
	}
	return t, org, nil
}
