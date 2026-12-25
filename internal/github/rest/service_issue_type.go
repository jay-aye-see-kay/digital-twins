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

// Issue types (card 090): an organisation's, listed to its members and
// written by its owners; a repository's, its owner's enabled ones; and the
// viewer's own, which GitHub refuses. The writes are command handlers
// (write.go) appending orgdomain.IssueTypeCreated, IssueTypeUpdated and
// IssueTypeDeleted. docs/rest-organisation.md says what each answers and
// what of it was recorded (issues-rest, both versions).

// msgUserIssueTypes is GitHub's 403 for GET /user/issue-types, to every
// persona (captured: issues-rest, admin and bravo, both versions).
const msgUserIssueTypes = "Must have admin rights to Repository."

// The scopes the issue type operations take of a classic token
// (X-Accepted-OAuth-Scopes, captured): the list read:org, write:org or
// admin:org, the writes admin:org, which they check from their rows in the
// operations table (requireAccepted).
var issueTypeReadScopes = []orgdomain.Scope{scopeAdminOrg, "read:org", "write:org"} //nolint:gochecknoglobals // a constant list

// issueTypeBodyOp says whether op is one of the operations whose body GitHub
// checks against its schema with the wording "Invalid input: object is
// missing required key: is_enabled." (captured for create, both versions;
// believed for update, which takes the same body), not the "wasn't supplied"
// of older writes.
func issueTypeBodyOp(op string) bool {
	return op == "orgs/create-issue-type" || op == "orgs/update-issue-type" //nolint:goconst // operation IDs, as the generated tables spell them
}

// missingKey is that wording for a missing key.
func missingKey(name string) string {
	return "Invalid input: object is missing required key: " + name + "."
}

// issueTypeOrg is the organisation of an issue type operation as the viewer
// sees it: 401 anonymously (captured), 404 to anyone who can't see it, and
// to one who isn't a member (captured: charlie's list) or, for a write, an
// owner (captured: bravo's create), or whose token scope refuses (believed:
// a 404, as the blocks'). An App's read is not implemented.
func (s *service) issueTypeOrg(ctx context.Context, x *exchange, v auth.Viewer, login string, write bool, scope scopeCheck) (orgproj.Org, error) {
	if err := x.requireAuth(v, genericDocs); err != nil {
		return orgproj.Org{}, err
	}
	o, err := s.org(ctx, x, v, login)
	if err != nil {
		return orgproj.Org{}, err
	}
	if !write && auth.IsBot(v) {
		// An installation is never a member (orgColumns), so the member
		// check below would be a confident 404; GitHub's answer to an App
		// with issue_types:read wasn't recorded, so it is not implemented,
		// as GraphQL's Organization.issueTypes (believed).
		return orgproj.Org{}, x.notImplemented("an App's list of an organisation's issue types")
	}
	if write && !o.ViewerIsOwner {
		return orgproj.Org{}, x.notFound()
	}
	if !o.ViewerIsMember {
		return orgproj.Org{}, x.notFound()
	}
	if err := scope(x.notFound); err != nil {
		return orgproj.Org{}, err
	}
	return o, nil
}

// issueTypeOf is the type a path's ID names in the organisation, or 404
// (captured: a second delete of the same ID).
func (s *service) issueTypeOf(ctx context.Context, x *exchange, o orgproj.Org, id int) (orgproj.IssueType, error) {
	t, err := s.reader.IssueTypeByID(ctx, o.ID, int64(id))
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.IssueType{}, x.notFound()
	}
	if err != nil {
		return orgproj.IssueType{}, fmt.Errorf("issue type: %w", err)
	}
	return t, nil
}

// issueTypeObj is REST's issue-type. Every field is modelled; color is never
// null, as a type always has one (orgdomain.DefaultIssueTypeColor).
func issueTypeObj(t orgproj.IssueType) oas.IssueType {
	out := oas.IssueType{
		ID: int(t.ID), NodeID: t.NodeID(), Name: t.Name,
		Color:     oas.NewOptNilIssueTypeColor(oas.IssueTypeColor(t.Color)),
		CreatedAt: oas.NewOptDateTime(t.CreatedAt), UpdatedAt: oas.NewOptDateTime(t.UpdatedAt),
		IsEnabled: oas.NewOptBool(t.Enabled),
	}
	out.Description.Null = t.Description == nil
	if t.Description != nil {
		out.Description.Value = *t.Description
	}
	return out
}

func issueTypeList(ts []orgproj.IssueType) []oas.NilIssueType {
	out := make([]oas.NilIssueType, len(ts))
	for i, t := range ts {
		out[i] = oas.NewNilIssueType(issueTypeObj(t))
	}
	return out
}

// issueTypeRefusals are the domain's refusals of a type's name or colour.
// GitHub's 422s for them weren't captured, so they are not implemented
// rather than guessed (ogen's enum check catches a colour first).
func issueTypeRefusals(x *exchange) refusals {
	return refusals{
		exists:  func() error { return x.notImplemented("GitHub's answer to an issue type name already taken") },
		invalid: func() error { return x.notImplemented("GitHub's answer to an issue type name it refuses") },
	}
}

// OrgsListIssueTypes is GET /orgs/{org}/issue-types: every type, disabled
// ones included, in creation order, unpaginated (GitHub's description has
// no page parameters; captured: the lab's three defaults, then a created
// type).
func (s *service) OrgsListIssueTypes(ctx context.Context, params oas.OrgsListIssueTypesParams) (oas.OrgsListIssueTypesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.issueTypeOrg(ctx, x, v, params.Org, false, x.scoped(issueTypeReadScopes...))
	if err != nil {
		return nil, err
	}
	ts, err := s.reader.IssueTypes(ctx, o.ID, false)
	if err != nil {
		return nil, fmt.Errorf("issue types: %w", err)
	}
	out := oas.OrgsListIssueTypesOKApplicationJSON(issueTypeList(ts))
	return &out, nil
}

// OrgsCreateIssueType is POST /orgs/{org}/issue-types: 200 with the type
// (captured; not 201).
func (s *service) OrgsCreateIssueType(ctx context.Context, req *oas.IssueTypeRequest, params oas.OrgsCreateIssueTypeParams) (oas.OrgsCreateIssueTypeRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	o, err := s.issueTypeOrg(ctx, x, v, params.Org, true, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	p := orgdomain.IssueTypeCreated{Org: o.Login, Name: req.Name, Enabled: req.IsEnabled}
	if d, ok := req.Description.Get(); ok {
		p.Description = d
	}
	if c, ok := req.Color.Get(); ok {
		p.Color = orgdomain.IssueTypeColor(c)
	}
	ev, err := s.commandEvent(x, v, p, issueTypeRefusals(x))
	if err != nil {
		return nil, err
	}
	t, err := s.issueTypeOf(ctx, x, o, int(orgdomain.IssueTypeID(ev.Seq)))
	if err != nil {
		return nil, err
	}
	out := oas.NewNilIssueType(issueTypeObj(t))
	return &out, nil
}

// OrgsUpdateIssueType is PUT /orgs/{org}/issue-types/{issue_type_id}: the
// name and enabled state always (the body requires them), the description
// and colour when sent, a null description removing it (believed). A null
// colour keeps the type's (believed: a type always has one).
func (s *service) OrgsUpdateIssueType(ctx context.Context, req *oas.IssueTypeRequest, params oas.OrgsUpdateIssueTypeParams) (oas.OrgsUpdateIssueTypeRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	o, err := s.issueTypeOrg(ctx, x, v, params.Org, true, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	t, err := s.issueTypeOf(ctx, x, o, params.IssueTypeID)
	if err != nil {
		return nil, err
	}
	p := orgdomain.IssueTypeUpdated{Org: o.Login, ID: t.ID, Name: &req.Name, Enabled: &req.IsEnabled}
	if req.Description.Set {
		d := req.Description.Value // "" when null: removed
		p.Description = &d
	}
	if c, ok := req.Color.Get(); ok {
		color := orgdomain.IssueTypeColor(c)
		p.Color = &color
	}
	r := issueTypeRefusals(x)
	r.reference = x.notFound
	if err := s.command(x, v, p, r); err != nil {
		return nil, err
	}
	if t, err = s.issueTypeOf(ctx, x, o, params.IssueTypeID); err != nil {
		return nil, err
	}
	out := oas.NewNilIssueType(issueTypeObj(t))
	return &out, nil
}

// OrgsDeleteIssueType is DELETE /orgs/{org}/issue-types/{issue_type_id}:
// 204, then 404 for the same ID (captured).
func (s *service) OrgsDeleteIssueType(ctx context.Context, params oas.OrgsDeleteIssueTypeParams) (oas.OrgsDeleteIssueTypeRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	o, err := s.issueTypeOrg(ctx, x, v, params.Org, true, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	t, err := s.issueTypeOf(ctx, x, o, params.IssueTypeID)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.IssueTypeDeleted{Org: o.Login, ID: t.ID}, refusals{reference: x.notFound}); err != nil {
		return nil, err
	}
	return &oas.OrgsDeleteIssueTypeNoContent{}, nil
}

// ReposListIssueTypes is GET /repos/{owner}/{repo}/issue-types: to a user
// who can read the repository (404 otherwise, and anonymously even on a
// public one, captured), its organisation's enabled types (GitHub's description: "enabled
// issue types inherited from the repository owner"; captured: the lab's
// three, all enabled). A user's repository has none: [] (believed: a user
// account has no issue types).
func (s *service) ReposListIssueTypes(ctx context.Context, params oas.ReposListIssueTypesParams) (oas.ReposListIssueTypesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if v == "" { // captured: anonymous on a public repository, a 404
		return nil, x.notFound()
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	out := oas.ReposListIssueTypesOKApplicationJSON{}
	if r.Owner.Kind != orgproj.KindOrganization {
		return &out, nil
	}
	ts, err := s.reader.IssueTypes(ctx, r.Owner.ID, true)
	if err != nil {
		return nil, fmt.Errorf("issue types: %w", err)
	}
	out = issueTypeList(ts)
	return &out, nil
}

// UsersListIssueTypesForAuthenticatedUser is GET /user/issue-types: GitHub's
// 403 to every user (captured: admin and bravo, both versions), 401
// anonymously and the integration 403 to an App (believed, as other
// /user operations).
func (s *service) UsersListIssueTypesForAuthenticatedUser(ctx context.Context) (oas.UsersListIssueTypesForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, genericDocs); err != nil {
		return nil, err
	}
	return nil, x.fail(http.StatusForbidden, msgUserIssueTypes)
}
