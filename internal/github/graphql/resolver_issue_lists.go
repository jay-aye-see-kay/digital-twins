package graphql

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The issue lists (card 093, docs/domain-issues.md#issue-lists):
// Repository.issues, User.issues, Label.issues, Milestone.issues and
// IssueType.issues, one connection of plain issues each (a pull request is
// never an Issue here). Recorded in issues-graphql 122 to 141 and 157:
// states, orderBy, filterBy, labels, first 100 and 101, last, after, a bad
// cursor, and viewer.issues. Visibility is the repository's, bound once in
// the reader's join, so a list never holds an issue the viewer couldn't read
// by number.

// Label implements exec.ResolverRoot.
func (r *Resolver) Label() exec.LabelResolver { return labelResolver{r: r} }

// Milestone implements exec.ResolverRoot.
func (r *Resolver) Milestone() exec.MilestoneResolver { return milestoneResolver{r: r} }

// IssueType implements exec.ResolverRoot.
func (r *Resolver) IssueType() exec.IssueTypeResolver { return issueTypeResolver{r: r} }

type labelResolver struct {
	UnimplementedLabel
	r *Resolver
}

type milestoneResolver struct {
	UnimplementedMilestone
	r *Resolver
}

type issueTypeResolver struct {
	UnimplementedIssueType
	r *Resolver
}

// issueListArgs are the arguments every issues connection takes.
type issueListArgs struct {
	connArgs
	labels   []string
	states   []model.IssueState
	orderBy  *model.IssueOrder
	filterBy *model.IssueFilters
}

// issueStatesOf maps the states a client filters by to the reader's.
func issueStatesOf(in []model.IssueState) []prdomain.State {
	var out []prdomain.State
	for _, s := range in {
		switch s {
		case model.IssueStateOpen:
			out = append(out, prdomain.Open)
		case model.IssueStateClosed:
			out = append(out, prdomain.Closed)
		}
	}
	return out
}

// issueQuery is what the arguments ask for. Believed, as no capture sent
// one: the `labels` argument keeps the issues with any of the names, as
// pullRequests(labels:) does (observed there), where filterBy.labels keeps
// those with all of them (the rule of REST's list and of search's label
// qualifiers); filterBy.states, when given, replaces states; a null
// assignee, createdBy or milestone is no filter. Recorded: states, orderBy
// (oldest first, by createdAt, without one), createdBy, assignee, mentioned,
// labels, since and viewerSubscribed's null answer for admin (not served:
// see below).
//
// Not implemented: filterBy.issueFieldValues (the twin has no issue fields),
// viewerSubscribed (card 101 models the thread subscriptions, but
// issues-graphql 134 listed none for admin though admin wrote four of the
// issues and reads #1 as SUBSCRIBED, 142: no root cause explains it), and a
// milestoneNumber that isn't a whole number or *.
func (a issueListArgs) issueQuery(coord string) (q prproj.PullQuery, comments bool, err error) {
	q = prproj.PullQuery{PlainOnly: true, Labels: a.labels, Sort: prproj.SortCreated}
	states := a.states
	if f := a.filterBy; f != nil && f.States != nil {
		states = f.States
	}
	q.States = issueStatesOf(states)
	if o := a.orderBy; o != nil {
		switch o.Field {
		case model.IssueOrderFieldCreatedAt:
		case model.IssueOrderFieldUpdatedAt:
			q.Sort = prproj.SortUpdated
		case model.IssueOrderFieldComments:
			q.Sort, comments = prproj.SortIssueComments, true
		}
		q.Descending = o.Direction == model.OrderDirectionDesc
	}
	return q, comments, a.filterQuery(coord, &q)
}

// filterQuery adds what filterBy asks for to q.
func (a issueListArgs) filterQuery(coord string, q *prproj.PullQuery) error {
	f := a.filterBy
	if f == nil {
		return nil
	}
	if len(f.IssueFieldValues) > 0 {
		return notImplementedArg(coord + "(filterBy: {issueFieldValues})")
	}
	if f.ViewerSubscribed != nil && *f.ViewerSubscribed {
		return notImplementedArg(coord + "(filterBy: {viewerSubscribed}) (the one capture contradicts the thread subscriptions the twin models: docs/domain-issues.md#what-the-viewer-can-do)")
	}
	q.AllLabels = f.Labels
	if f.Assignee != nil {
		q.Assignee = *f.Assignee
		if q.Assignee == "*" {
			q.Assignee = prproj.FilterAny
		}
	}
	q.Creator = deref(f.CreatedBy)
	q.Mentioned = deref(f.Mentioned)
	q.Type = deref(f.Type)
	if f.Since != nil {
		t, err := time.Parse(time.RFC3339, *f.Since)
		if err != nil {
			return notImplementedArg(coord + "(filterBy: {since}) that isn't an RFC 3339 time")
		}
		q.Since = &t
	}
	return milestoneFilter(coord, f, q)
}

// milestoneFilter is filterBy's milestone (a database ID, or * for any) and
// milestoneNumber (a number, or *).
func milestoneFilter(coord string, f *model.IssueFilters, q *prproj.PullQuery) error {
	if m := deref(f.Milestone); m != "" {
		switch n, err := strconv.ParseInt(m, 10, 64); {
		case m == "*":
			q.Milestone = prproj.FilterAny
		case err == nil && n > 0:
			q.MilestoneID = n
		default:
			return notImplementedArg(coord + "(filterBy: {milestone}) that isn't a database ID or *")
		}
	}
	if m := deref(f.MilestoneNumber); m != "" {
		switch n, err := strconv.ParseInt(m, 10, 64); {
		case m == "*":
			q.Milestone = prproj.FilterAny
		case err == nil && n > 0:
			q.Milestone = strconv.FormatInt(n, 10)
		default:
			return notImplementedArg(coord + "(filterBy: {milestoneNumber}) that isn't a number or *")
		}
	}
	return nil
}

// issueConnection serves one issues connection: the reader's page in the
// scope for the query (with with's condition, which a label, milestone or
// type puts on its own list), with cursors as GitHub's: [createdAt or
// updatedAt, id] for the time orders and the default, and [comment count, id]
// for COMMENTS (issues-graphql 122 and 127, unlike pullRequests', whose count
// cursors can't page).
func (r *Resolver) issueConnection(ctx context.Context, coord string, scope prproj.IssueScope, a issueListArgs, with func(*prproj.PullQuery)) (*model.IssueConnection, error) {
	q, comments, err := a.issueQuery(coord)
	if err != nil {
		return nil, err
	}
	if with != nil {
		with(&q)
	}
	v := viewerOf(ctx)
	read := func(p projection.PageArgs) (projection.Paged[prproj.Issue], error) {
		q.Page = p
		return r.pulls.IssuesIn(ctx, v, scope, q)
	}
	if comments {
		read = countKeyed(read)
	}
	if a.field == "" {
		a.field = "issues"
	}
	a.named = true
	return serveConn(ctx, a.connArgs, false, read,
		plainConn[model.IssueEdge, model.IssueConnection](func(is prproj.Issue) (*model.Issue, error) { return issueModel(is, v) }))
}

func newIssueListArgs(first, last *int, after, before *string, labels []string, states []model.IssueState, orderBy *model.IssueOrder, filterBy *model.IssueFilters) issueListArgs {
	return issueListArgs{
		first: first, last: last, after: after, before: before,
		labels: labels, states: states, orderBy: orderBy, filterBy: filterBy,
	}
}

// Issues is Repository.issues: the repository's plain issues, oldest first
// without an orderBy.
func (rr repositoryResolver) Issues(ctx context.Context, obj *model.Repository, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	return rr.r.issueConnection(ctx, "Repository.issues", prproj.IssueScope{Repo: obj.NameWithOwner},
		newIssueListArgs(first, last, after, before, labels, states, orderBy, filterBy), nil)
}

// Issues is User.issues: the issues the user wrote, in the repositories the
// viewer can read (captured: viewer.issues listed admin's own, not the one
// assigned to admin, issues-graphql 157).
func (u userResolver) Issues(ctx context.Context, obj *model.User, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	if filterBy != nil && filterBy.CreatedBy != nil {
		return nil, notImplementedArg("User.issues(filterBy: {createdBy}) (the connection's own author)")
	}
	f := model.IssueFilters{}
	if filterBy != nil {
		f = *filterBy
	}
	f.CreatedBy = &obj.Login
	return u.r.issueConnection(ctx, "User.issues", prproj.IssueScope{},
		newIssueListArgs(first, last, after, before, labels, states, orderBy, &f), nil)
}

// entityOfNode is the entity ID a Label's, Milestone's or IssueType's node ID
// holds (the repository's or organisation's is the one before it).
func entityOfNode(nodeID string, kind ids.Kind) (int64, error) {
	k, _, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || k != kind {
		return 0, fmt.Errorf("%w: %q is not a %s node ID", ErrUnexpected, nodeID, kind)
	}
	return id, nil
}

// Issues is Label.issues: the plain issues with the label.
func (l labelResolver) Issues(ctx context.Context, obj *model.Label, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	id, err := entityOfNode(obj.ID, ids.Label)
	if err != nil {
		return nil, err
	}
	a := newIssueListArgs(first, last, after, before, labels, states, orderBy, filterBy)
	return l.r.issueConnection(ctx, "Label.issues", prproj.IssueScope{}, a, func(q *prproj.PullQuery) { q.LabelID = id })
}

// Issues is Milestone.issues: the plain issues in the milestone.
func (m milestoneResolver) Issues(ctx context.Context, obj *model.Milestone, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, states []model.IssueState) (*model.IssueConnection, error) {
	id, err := entityOfNode(obj.ID, ids.Milestone)
	if err != nil {
		return nil, err
	}
	a := newIssueListArgs(first, last, after, before, labels, states, orderBy, filterBy)
	return m.r.issueConnection(ctx, "Milestone.issues", prproj.IssueScope{}, a, func(q *prproj.PullQuery) { q.MilestoneID = id })
}

// Issues is IssueType.issues: the plain issues with the type in the
// repository the argument names. A repository the viewer can't read is
// NOT_FOUND (believed).
func (t issueTypeResolver) Issues(ctx context.Context, obj *model.IssueType, after, before *string, filterBy *model.IssueFilters, first *int, labels []string, last *int, orderBy *model.IssueOrder, repositoryID string, states []model.IssueState) (*model.IssueConnection, error) {
	typeID, err := entityOfNode(obj.ID, ids.IssueType)
	if err != nil {
		return nil, err
	}
	kind, repoID, err := ids.ParseNode(repositoryID)
	if err != nil || kind != ids.Repository {
		return nil, newError(ErrNotFound, typeNotFound, "Could not resolve to a Repository with the global id of '%s'.", repositoryID)
	}
	if _, err := t.r.repoByNode(ctx, repositoryID, repoID); err != nil {
		return nil, fail(err, fmt.Sprintf("Could not resolve to a Repository with the global id of '%s'.", repositoryID))
	}
	// The type may have been reached from a public repository, and this one be private.
	if err := t.r.requirePermissions(ctx, repoID, needIssues); err != nil {
		return nil, err
	}
	a := newIssueListArgs(first, last, after, before, labels, states, orderBy, filterBy)
	return t.r.issueConnection(ctx, "IssueType.issues", prproj.IssueScope{RepoID: repoID}, a, func(q *prproj.PullQuery) { q.TypeID = typeID })
}

// countKeyed makes the reader's cursors for a comment-count order (a
// zero-padded count as text) GitHub's [count, id] (a number), and reads
// GitHub's back (issues-graphql 127: [3, id] and [0, id] for COMMENTS).
func countKeyed[T any](read func(projection.PageArgs) (projection.Paged[T], error)) func(projection.PageArgs) (projection.Paged[T], error) {
	return func(p projection.PageArgs) (projection.Paged[T], error) {
		var err error
		if p.After != "" {
			if p.After, err = fromCountCursor(p.After); err != nil {
				return projection.Paged[T]{}, err
			}
		}
		if p.Before != "" {
			if p.Before, err = fromCountCursor(p.Before); err != nil {
				return projection.Paged[T]{}, err
			}
		}
		page, err := read(p)
		if err != nil {
			return page, err
		}
		for i, c := range page.Cursors {
			if page.Cursors[i], err = toCountCursor(c); err != nil {
				return projection.Paged[T]{}, err
			}
		}
		if n := len(page.Cursors); n > 0 {
			page.StartCursor, page.EndCursor = page.Cursors[0], page.Cursors[n-1]
		}
		return page, nil
	}
}

// countCursorPrefix starts GitHub's count cursor: "cursor:v2:" and a
// two-element MessagePack array (msgpack.Array2).
const countCursorPrefix = "cursor:v2:\x92"

// errCountCursor is a cursor that isn't one of a comment-count order.
var errCountCursor = errors.New("not a comment count cursor")

func toCountCursor(s string) (string, error) {
	c, err := projection.DecodeCursor(s)
	if err != nil {
		return "", fmt.Errorf("count cursor: %w", err)
	}
	n, err := strconv.ParseUint(c.Key, 10, 64)
	if err != nil {
		return "", fmt.Errorf("%w: %w: key %q", errCountCursor, projection.ErrCursor, c.Key)
	}
	buf := msgpack.AppendUint([]byte(countCursorPrefix), n)
	buf = msgpack.AppendUint(buf, uint64(c.ID)) //nolint:gosec // database IDs are positive sequence numbers
	return base64.URLEncoding.EncodeToString(buf), nil
}

// fromCountCursor reads what toCountCursor made; anything else is a cursor
// of another order.
func fromCountCursor(s string) (string, error) {
	raw, err := base64.URLEncoding.DecodeString(s)
	if err != nil || !strings.HasPrefix(string(raw), countCursorPrefix) {
		return "", fmt.Errorf("%w: %w: %q", errCountCursor, projection.ErrCursor, s)
	}
	n, rest, err := msgpack.ReadUint(raw[len(countCursorPrefix):])
	if err != nil {
		return "", fmt.Errorf("%w: %w: %q", errCountCursor, projection.ErrCursor, s)
	}
	id, rest, err := msgpack.ReadUint(rest)
	if err != nil || len(rest) != 0 || id > 1<<62 {
		return "", fmt.Errorf("%w: %w: %q", errCountCursor, projection.ErrCursor, s)
	}
	return projection.Cursor{HasKey: true, Key: fmt.Sprintf("%010d", n), ID: int64(id)}.Encode(), nil
}
