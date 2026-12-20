package graphql

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A plain issue over GraphQL (card 092, docs/domain-issues.md): its core
// fields, Repository.issue and issueOrPullRequest, and node(id:) of an I_
// ID. Visibility is the repository's, through prproj's issue reads. A pull
// request's number is not an Issue here (captured: issue(number:) of a pull
// request's number is NOT_FOUND, issues-graphql 147); issueOrPullRequest
// answers it as the PullRequest.

// Issue implements exec.ResolverRoot.
func (r *Resolver) Issue() exec.IssueResolver { return issueResolver{r: r} }

type issueResolver struct {
	UnimplementedIssue
	r *Resolver
}

const missingIssue = "Could not resolve to an Issue with the number of %d."

// issueState maps a plain issue's state to GraphQL's enum.
func issueState(s prdomain.State) (model.IssueState, error) {
	switch s {
	case prdomain.Open:
		return model.IssueStateOpen, nil
	case prdomain.Closed:
		return model.IssueStateClosed, nil
	case prdomain.Merged:
	}
	return "", fmt.Errorf("%w: plain issue state %q", ErrUnexpected, s)
}

// issueStateReason is GraphQL's stateReason: null until first closed.
func issueStateReason(r prdomain.StateReason) (*model.IssueStateReason, error) {
	if r == "" {
		return nil, nil //nolint:nilnil // never closed
	}
	m := model.IssueStateReason(strings.ToUpper(string(r)))
	if !m.IsValid() {
		return nil, fmt.Errorf("%w: state reason %q", ErrUnexpected, r)
	}
	return &m, nil
}

// titleHTML is the title as GitHub renders it: escaped. GitHub also renders
// emoji shortcodes and code spans in a title (believed), which the twin
// doesn't, so a title that could hold either is not implemented rather than
// shown unrendered.
func titleHTML(field, title string) (string, error) {
	if strings.ContainsAny(title, "`:") {
		return "", notImplementedArg(field + " of a title with a code span or an emoji shortcode")
	}
	return html.EscapeString(title), nil
}

// TitleHTML is Issue.titleHTML (titleHTML).
func (issueResolver) TitleHTML(_ context.Context, obj *model.Issue) (string, error) {
	return titleHTML("Issue.titleHTML", obj.Title)
}

// issueModel is a plain issue as the viewer sees it. A pull request's issue
// facet is its PullRequest, never an Issue.
func issueModel(is prproj.Issue, v orgproj.Viewer) (*model.Issue, error) {
	if is.IsPull() {
		return nil, fmt.Errorf("%w: issue %d is a pull request's", ErrUnexpected, is.ID)
	}
	state, err := issueState(is.State)
	if err != nil {
		return nil, err
	}
	reason, err := issueStateReason(is.StateReason)
	if err != nil {
		return nil, err
	}
	lock, err := lockReason(is.LockReason)
	if err != nil {
		return nil, err
	}
	repo, err := repoModel(is.Repository, v)
	if err != nil {
		return nil, err
	}
	path := is.WebPath()
	url := webURL + strings.TrimPrefix(path, "/")
	m := &model.Issue{
		ID: is.NodeID(), DatabaseID: intp(is.ID), FullDatabaseID: new(strconv.FormatInt(is.ID, 10)), Number: is.Number,
		Title: is.Title, State: state, StateReason: reason, Closed: is.State != prdomain.Open, ClosedAt: optionalTimestamp(is.ClosedAt),
		CreatedAt: timestamp(is.CreatedAt), UpdatedAt: timestamp(is.UpdatedAt), PublishedAt: new(timestamp(is.CreatedAt)),
		LastEditedAt: optionalTimestamp(is.LastEditedAt), IncludesCreatedEdit: is.LastEditedAt != nil,
		Author: actorModel(is.Author), AuthorAssociation: association(is.AuthorAssociation),
		Locked: is.Locked, ActiveLockReason: lock, Repository: repo,
		URL: url, ResourcePath: path, BodyURL: url, BodyResourcePath: path,
		ViewerDidAuthor: v != "" && strings.EqualFold(is.Author.Login, string(v)),
		CreatedViaEmail: false, // the twin has no email
	}
	if is.Body != nil {
		m.Body = *is.Body // GraphQL's body is non-null: empty for none
	}
	if is.Editor != nil {
		m.Editor = actorModel(*is.Editor)
	}
	if is.Milestone != nil {
		m.Milestone = milestoneModel(*is.Milestone)
	}
	return m, nil
}

// plainIssue reads an issue by number for Repository.issue: NOT_FOUND for a
// pull request's number, as for none.
func (r *Resolver) plainIssue(ctx context.Context, repo string, number int) (prproj.Issue, error) {
	is, err := r.pulls.Issue(ctx, viewerOf(ctx), repo, number)
	if err == nil && is.IsPull() {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return prproj.Issue{}, fail(err, fmt.Sprintf(missingIssue, number))
	}
	return is, nil
}

// Issue is Repository.issue(number:): a plain issue (captured: a missing
// number, and a pull request's, NOT_FOUND "Could not resolve to an Issue
// with the number of n."). A deleted issue's number is NOT_FOUND (captured,
// issues-graphql 169); a transferred one's is too (believed: GitHub answered
// the old number a second after the transfer, 165, which the twin takes to
// be the transfer still under way).
func (rr repositoryResolver) Issue(ctx context.Context, obj *model.Repository, number int) (*model.Issue, error) {
	is, err := rr.r.plainIssue(ctx, obj.NameWithOwner, number)
	if err != nil {
		return nil, err
	}
	return issueModel(is, viewerOf(ctx))
}

// IssueOrPullRequest is Repository.issueOrPullRequest(number:): the plain
// issue or the pull request with the number (captured, issues-graphql 146
// and 147), or null with NOT_FOUND (believed, as issue's, worded for
// either).
func (rr repositoryResolver) IssueOrPullRequest(ctx context.Context, obj *model.Repository, number int) (model.IssueOrPullRequest, error) {
	v := viewerOf(ctx)
	is, err := rr.r.pulls.Issue(ctx, v, obj.NameWithOwner, number)
	if err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to an issue or pull request with the number of %d.", number))
	}
	if is.IsPull() {
		return pullModel(*is.Pull, v)
	}
	return issueModel(is, v)
}

// issueOf is the plain issue a model holds, read again as the viewer sees
// it.
func (ir issueResolver) issueOf(ctx context.Context, obj *model.Issue) (prproj.Issue, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return prproj.Issue{}, err
	}
	is, err := ir.r.pulls.IssueByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return prproj.Issue{}, fail(err, "Could not resolve to an Issue.")
	}
	return is, nil
}

// Labels are the issue's labels, as a pull request's are.
func (ir issueResolver) Labels(ctx context.Context, obj *model.Issue, after, before *string, first, last *int, orderBy *model.LabelOrder) (*model.LabelConnection, error) {
	id, err := entityIDOf(obj.ID, ids.Issue)
	if err != nil {
		return nil, err
	}
	sortBy, descending, err := labelOrder(orderBy, "Issue.labels(orderBy: ISSUE_COUNT)")
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	return serveConn(ctx, prArgs(first, last, after, before, "labels"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.Label], error) {
			return ir.r.pulls.Labels(ctx, v, id, sortBy, descending, p)
		},
		plainConn[model.LabelEdge, model.LabelConnection](infallible(labelModel)))
}

// IssueType is the issue's type, its organisation's (null for none), read
// whatever the viewer's membership: anyone who can read the issue sees its
// type (captured: charlie, an outside collaborator, read Bug, issues-graphql
// 144).
func (ir issueResolver) IssueType(ctx context.Context, obj *model.Issue) (*model.IssueType, error) {
	is, err := ir.issueOf(ctx, obj)
	if err != nil || is.TypeID == 0 {
		return nil, err
	}
	t, err := ir.r.reader.IssueTypeByID(ctx, is.Repository.Owner.ID, is.TypeID)
	if err != nil {
		return nil, fmt.Errorf("twin: issue %d's type %d: %w", is.ID, is.TypeID, err)
	}
	return issueTypeModel(t), nil
}

// DuplicateOf is the issue a duplicate duplicates, as the viewer sees it
// (null if it is gone; believed).
func (ir issueResolver) DuplicateOf(ctx context.Context, obj *model.Issue) (*model.Issue, error) {
	is, err := ir.issueOf(ctx, obj)
	if err != nil || is.DuplicateOf == 0 {
		return nil, err
	}
	v := viewerOf(ctx)
	dup, err := ir.r.pulls.Issue(ctx, v, is.Repo, is.DuplicateOf)
	switch {
	case errors.Is(err, prproj.ErrNotFound):
		return nil, nil //nolint:nilnil // gone, or a pull request's number
	case err != nil:
		return nil, fmt.Errorf("twin: %w", err)
	case dup.IsPull():
		return nil, nil //nolint:nilnil // a pull request is no Issue
	}
	return issueModel(dup, v)
}

// issueNode is node(id:) of a plain issue's I_ ID: the issue in the
// repository the ID names, as the viewer sees it.
func (r *Resolver) issueNode(ctx context.Context, n int64) (model.Node, int64, error) {
	v := viewerOf(ctx)
	is, err := r.pulls.IssueByID(ctx, v, n)
	if err == nil && is.IsPull() {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("issue: %w", err)
	}
	m, err := issueModel(is, v)
	if err != nil {
		return nil, 0, err
	}
	return m, is.RepoID, nil
}
