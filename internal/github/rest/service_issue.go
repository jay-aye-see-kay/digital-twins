package rest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// REST's issues endpoints (card 026, docs/rest-pull-requests.md#issues, and
// card 089, docs/domain-issues.md): plain issues and pull requests share the
// numbers, and the issue list has both, a pull request as GitHub's issue with
// its pull_request object (observed 2026-12-01, captures/…-issues) and a
// plain issue as issues-rest recorded it (captured 2026-12-03). A number
// with neither is a 404.

// The issue list's documentation URLs: GitHub's old one on its validation
// failures, the current one on the since error (observed).
const (
	issuesValidationDocs = "https://docs.github.com/v3/issues/#list-issues"
	issuesListDocs       = "https://docs.github.com/rest/issues/issues#list-repository-issues"
	errIssuesSince       = "The since parameter needs to be in ISO 8601 format: YYYY-MM-DDTHH:MM:SSZ"
)

// msgRepoMentioned is why this list's mentioned parameter is not implemented.
// GitHub answered it with no issues for ghtwin-admin, who the first issue's
// body names (issues-rest 309 and 638, both versions), while GET /issues with
// filter=mentioned and GraphQL's filterBy.mentioned listed that issue
// (331, 657, and issues-graphql 131). The twin has the mention (and answers
// those two with it), but no rule gives the per-repository list's answer.
const msgRepoMentioned = "mentioned on a repository's issue list (GitHub listed no issue for a user an issue names, though the lists across repositories and GraphQL did: issues-rest 309)"

// The issue list's cursor parameters.
const (
	paramAfter  = "after"
	paramBefore = "before"
)

// errIssueCursor is an after or before the twin didn't give.
var errIssueCursor = errors.New("not an issue list cursor")

// issue finds an issue, plain or a pull request's, by repository and number,
// or answers 404 (also for a hidden repository, as for a pull request).
func (s *service) issue(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Issue, error) {
	is, err := s.pulls.Issue(ctx, v, owner+"/"+repo, number)
	if errors.Is(err, prproj.ErrNotFound) {
		return prproj.Issue{}, x.notFound()
	}
	if err != nil {
		return prproj.Issue{}, fmt.Errorf("issue: %w", err)
	}
	return is, nil
}

// IssuesGet is GET /repos/{owner}/{repo}/issues/{issue_number}: an issue,
// with Last-Modified its updated_at (observed).
func (s *service) IssuesGet(ctx context.Context, params oas.IssuesGetParams) (oas.IssuesGetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	o, err := s.issueObj(ctx, x, v, p)
	if err != nil {
		return nil, err
	}
	x.lastModified = p.UpdatedAt
	var out oas.Issue
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesListForRepo is GET /repos/{owner}/{repo}/issues. Observed 2026-12-01:
//
//   - state is open (the default), closed (closed and merged) or all, and
//     anything else is a 422;
//   - sort is created (the default), updated or comments (by
//     totalCommentsCount), and anything else is created; direction is asc,
//     and anything else is descending;
//   - since keeps those updated at or after it, and a value that isn't a
//     time is a 422;
//   - creator and assignee are logins (an unknown one keeps none), assignee
//     also none or *; milestone is none, * or a number, and a number with no
//     milestone is a 422; labels is a comma-separated list of names, all of
//     which an issue must have (GitHub's documented rule);
//   - pages are numbered, and the Link header carries keyset cursors
//     (after and before) as well: see issueLink.
//
// type is none, * or the name of an issue type (believed: no capture lists by
// type). mentioned and issue_field_values aren't implemented: see
// msgRepoMentioned, and the twin has no issue fields.
func (s *service) IssuesListForRepo(ctx context.Context, params oas.IssuesListForRepoParams) (oas.IssuesListForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if params.Mentioned.Set {
		return nil, x.notImplemented(msgRepoMentioned)
	}
	if params.IssueFieldValues.Set {
		return nil, x.notImplemented("issue_field_values")
	}
	q, err := s.issueQuery(ctx, x, v, r.FullName(), params)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if q.Page, err = issuePage(x, pg, q.Sort); err != nil {
		return nil, err
	}
	page, err := s.pulls.Issues(ctx, v, r.FullName(), q)
	if err != nil {
		return nil, fmt.Errorf("issues: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, p := range page.Items {
		if objs[i], err = s.issueObj(ctx, x, v, p); err != nil {
			return nil, err
		}
	}
	items, err := decodeAll[oas.Issue](objs)
	if err != nil {
		return nil, err
	}
	link, err := x.issueLink(fmt.Sprintf("/repositories/%d/issues", r.ID), pg, q.Sort, page)
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListForRepoOKHeaders{Link: optLink(link), Response: items}, nil
}

// issueListParams are the parameters every issue list shares, which are
// all text on the wire.
type issueListParams struct {
	state, labels, sort, direction, since string
	// stateDocs is the documentation_url of a bad state or filter, and
	// sinceDocs that of a bad since (observed on the repository's list; the
	// lists across repositories send the first for a bad filter, captured,
	// and are believed to send it for a bad state, and their operation's own
	// documentation for a bad since).
	stateDocs, sinceDocs string
}

// issueListQuery reads the states, order, since and labels of an issue list.
func (x *exchange) issueListQuery(p issueListParams) (prproj.PullQuery, error) {
	// A REST issue list has pull requests, unless the harness says not.
	q := prproj.PullQuery{RESTList: true}
	switch p.state {
	case "", stateOpen:
		q.States = []prdomain.State{prdomain.Open}
	case stateClosed:
		q.States = []prdomain.State{prdomain.Closed, prdomain.Merged}
	case wordAll:
	default:
		return q, x.invalidParam("Issue", "state", p.state, p.stateDocs)
	}
	switch p.sort {
	case sortUpdated:
		q.Sort = prproj.SortUpdated
	case "comments":
		q.Sort = prproj.SortComments
	default:
		q.Sort = prproj.SortCreated
	}
	q.Descending = desc(p.direction, true)
	if p.since != "" {
		var c prproj.CommentQuery
		if err := x.since(p.since, &c); err != nil {
			return q, x.failDocs(x.problem.status, errIssuesSince, p.sinceDocs)
		}
		q.Since = c.Since
	}
	for l := range strings.SplitSeq(p.labels, ",") {
		if l = strings.TrimSpace(l); l != "" {
			q.AllLabels = append(q.AllLabels, l)
		}
	}
	return q, nil
}

// issueQuery reads the repository list's filters and order.
func (s *service) issueQuery(ctx context.Context, x *exchange, v auth.Viewer, repo string, params oas.IssuesListForRepoParams) (prproj.PullQuery, error) {
	q, err := x.issueListQuery(issueListParams{
		state: params.State.Value, labels: params.Labels.Value, sort: params.Sort.Value, direction: params.Direction.Value, since: params.Since.Value,
		stateDocs: issuesValidationDocs, sinceDocs: issuesListDocs,
	})
	if err != nil {
		return q, err
	}
	q.Creator = params.Creator.Value
	q.Assignee = params.Assignee.Value
	q.Type = params.Type.Value
	if m := params.Milestone.Value; m != "" && m != prproj.FilterNone && m != prproj.FilterAny {
		n, ok := wholeNumber(m)
		if !ok {
			return q, x.invalidParam("Issue", "milestone", m, issuesValidationDocs)
		}
		found, err := s.pulls.HasMilestone(ctx, v, repo, n)
		if err != nil {
			return q, fmt.Errorf("milestone: %w", err)
		}
		if !found {
			return q, x.invalidParam("Issue", "milestone", m, issuesValidationDocs)
		}
		q.Milestone = strconv.FormatInt(n, 10)
	} else {
		q.Milestone = m
	}
	return q, nil
}

// issuePage is the window: a keyset one when the request has an after or
// before cursor (from a Link), else the numbered page.
func issuePage(x *exchange, pg pagination, sort prproj.PullSort) (projection.PageArgs, error) {
	vals, err := url.ParseQuery(x.rawQuery)
	if err != nil {
		vals = url.Values{}
	}
	args := projection.PageArgs{Size: int(pg.perPage)}
	switch {
	case vals.Get(paramAfter) != "":
		args.After, err = fromIssueCursor(vals.Get(paramAfter), sort)
	case vals.Get(paramBefore) != "":
		args.Before, err = fromIssueCursor(vals.Get(paramBefore), sort)
		args.Backward = true
	default:
		return pg.args(), nil
	}
	if err != nil {
		return args, x.notImplemented(fmt.Sprintf("a cursor the twin didn't give (%v)", err))
	}
	return args, nil
}

// issueLink is the issue list's Link header (observed 2026-12-01): next with
// the page's last cursor as after, then prev with its first as before, each
// only when rows lie that way, and no first or last. Each carries the
// request's query with the cursor set (replacing one sent, or appended), the
// other cursor dropped, and page moved by one (in place, or appended).
func (x *exchange) issueLink(path string, pg pagination, sort prproj.PullSort, page projection.Paged[prproj.Issue]) (string, error) {
	n := len(page.Cursors)
	if n == 0 {
		return "", nil
	}
	var rels []string
	add := func(rel, set, drop, cursor string, p int64) error {
		c, err := toIssueCursor(cursor, sort)
		if err != nil {
			return err
		}
		q := x.queryWith([][2]string{{set, c}, {"page", strconv.FormatInt(max(1, p), 10)}}, drop)
		rels = append(rels, fmt.Sprintf("<%s>; rel=%q", x.api+path+"?"+q, rel))
		return nil
	}
	if page.HasNext {
		if err := add("next", paramAfter, paramBefore, page.Cursors[n-1], pg.page+1); err != nil {
			return "", err
		}
	}
	if page.HasPrevious {
		if err := add("prev", paramBefore, paramAfter, page.Cursors[0], pg.page-1); err != nil {
			return "", err
		}
	}
	return strings.Join(rels, ", "), nil
}

// issueCursorPrefix starts GitHub's REST issue cursor: standard base64 of
// "cursor:v2:" and the MessagePack array [key, issue ID], where the key is
// the sort's value, a time in milliseconds or a comment count, as an
// unsigned integer (observed 2026-12-01). The twin's is the same, with its
// own values, so a consumer that follows the Link reads the page after.
const issueCursorPrefix = "cursor:v2:"

// toIssueCursor turns a projection cursor (key, issue ID) into GitHub's
// issue cursor (key as a number, issue ID).
func toIssueCursor(s string, sort prproj.PullSort) (string, error) {
	c, err := projection.DecodeCursor(s)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errIssueCursor, err)
	}
	var k uint64
	if sort == prproj.SortComments {
		n, err := strconv.ParseUint(c.Key, 10, 64)
		if err != nil {
			return "", fmt.Errorf("%w: %q", errIssueCursor, c.Key)
		}
		k = n
	} else {
		t, err := projection.ParseTime(c.Key)
		if err != nil {
			return "", fmt.Errorf("%w: %w", errIssueCursor, err)
		}
		k = uint64(t.UnixMilli())
	}
	buf := append([]byte(issueCursorPrefix), msgpack.Array2)
	buf = msgpack.AppendUint(buf, k)
	buf = msgpack.AppendUint(buf, uint64(c.ID)) //nolint:gosec // database IDs are positive sequence numbers
	return base64.StdEncoding.EncodeToString(buf), nil
}

// fromIssueCursor reads what toIssueCursor made back into the projection's.
func fromIssueCursor(s string, sort prproj.PullSort) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil || !strings.HasPrefix(string(raw), issueCursorPrefix) || len(raw) <= len(issueCursorPrefix) {
		return "", fmt.Errorf("%w: %q", errIssueCursor, s)
	}
	body := raw[len(issueCursorPrefix):]
	if body[0] != msgpack.Array2 {
		return "", fmt.Errorf("%w: %q", errIssueCursor, s)
	}
	k, rest, err := msgpack.ReadUint(body[1:])
	if err != nil {
		return "", fmt.Errorf("%w: %w", errIssueCursor, err)
	}
	issueID, rest, err := msgpack.ReadUint(rest)
	if err != nil || len(rest) != 0 || issueID%ids.ChildrenPerSequence != 1 {
		return "", fmt.Errorf("%w: %q", errIssueCursor, s)
	}
	c := projection.Cursor{HasKey: true, ID: int64(issueID)} //nolint:gosec // decoded from a twin ID
	if sort == prproj.SortComments {
		c.Key = fmt.Sprintf("%010d", k)
	} else {
		c.Key = projection.FormatTime(time.UnixMilli(int64(k))) //nolint:gosec // a time the twin encoded
	}
	return c.Encode(), nil
}

// issueObj is an issue as GitHub's issue. Its id is the issue's (a pull
// request's is its issue facet's, ids.Child(seq, 1):
// docs/pull-request-events.md), its node_id I_ for a plain issue and the pull
// request's PR_ for a pull request's (observed). A pull request's has the
// pull_request object and draft; a plain issue's has neither, and has
// sub_issues_summary, issue_dependencies_summary, status and pinned_comment
// instead (captured 2026-12-03, issues-rest; GitHub sends none of the four
// for a pull request).
// typeOfIssue is an issue's type object, null for none (and a pull
// request's): keyed off the issue's repository, read through the viewer's.
func (s *service) typeOfIssue(ctx context.Context, is prproj.Issue) (any, error) {
	if is.TypeID == 0 {
		return json.RawMessage("null"), nil
	}
	t, err := s.reader.IssueTypeByID(ctx, is.Repository.Owner.ID, is.TypeID)
	if err != nil {
		return nil, fmt.Errorf("issue type: %w", err)
	}
	ot := issueTypeObj(t)
	return &ot, nil
}

func (s *service) issueObj(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue) (*obj, error) {
	api, web := x.issueAPI(is.IssueRef), webOfIssue(is.IssueRef)
	if is.Pull == nil && is.Author.Kind == orgproj.KindBot {
		return nil, x.notImplemented("performed_via_github_app on an issue an App's bot opened")
	}
	labels, err := s.labels(ctx, x, v, is.ID)
	if err != nil {
		return nil, err
	}
	users, err := s.assignees(ctx, x, v, is.ID)
	if err != nil {
		return nil, err
	}
	reactions, err := s.reactions(ctx, v, is.ID, prdomain.OnIssue, 0, api)
	if err != nil {
		return nil, err
	}
	issueType, err := s.typeOfIssue(ctx, is)
	if err != nil {
		return nil, err
	}
	var closedBy any
	if is.ClosedBy != nil {
		closedBy = x.simpleUser(is.ClosedBy.Actor)
	}
	o := newObj().
		set("id", is.ID).set("node_id", is.NodeID()).set("url", api).set("repository_url", x.repoAPI(is.Repo)).
		set("labels_url", api+"/labels{/name}").set("comments_url", api+"/comments").
		set("events_url", api+"/events").set("html_url", web).set("number", is.Number).
		set("state", restState(is.State)).set("state_reason", stateReason(is)).set("title", is.Title).
		set("body", optString(is.Body)).set("user", x.simpleUser(is.Author.Actor)).set("labels", labels)
	if err := x.renderedBody(o, is.Body); err != nil {
		return nil, err
	}
	if x.version == Version20221128 {
		var first any
		if len(users) > 0 {
			first = users[0]
		}
		o.set("assignee", first)
	}
	var milestone any
	if is.Milestone != nil {
		milestone = x.milestone(*is.Milestone)
	}
	o.set("assignees", users).set("milestone", milestone).set("locked", is.Locked).
		set("active_lock_reason", optString(is.LockReason)).set("comments", is.Comments).
		set("closed_at", optTimestamp(is.ClosedAt)).set("created_at", timestamp(is.CreatedAt)).
		set("updated_at", timestamp(is.UpdatedAt)).set("closed_by", closedBy).
		set("timeline_url", api+"/timeline").set("type", issueType).
		set("performed_via_github_app", issuePerformedViaApp(is)).
		set("author_association", string(is.AuthorAssociation)).set("reactions", reactions).
		set("issue_field_values", issueFieldValues(is))
	return s.issueKindFields(ctx, x, v, o, is, users)
}

// issueKindFields adds what differs between a pull request's issue and a plain
// issue's.
func (s *service) issueKindFields(ctx context.Context, x *exchange, v auth.Viewer, o *obj, is prproj.Issue, users []*obj) (*obj, error) {
	web := webOfIssue(is.IssueRef)
	if p := is.Pull; p != nil {
		return o.set("pull_request", newObj().set("url", x.pullURLs(p.PullRef).self).set("html_url", web).
			set("diff_url", web+".diff").set("patch_url", web+".patch").
			set("merged_at", optTimestamp(p.MergedAt))).
			set("draft", p.IsDraft), nil
	}
	pinned, err := s.pinnedComment(ctx, x, v, is)
	if err != nil {
		return nil, err
	}
	links, err := s.pulls.IssueLinks(ctx, v, is.ID)
	if err != nil {
		return nil, fmt.Errorf("issue links: %w", err)
	}
	return o.set("sub_issues_summary", subIssuesSummary(links)).
		set("issue_dependencies_summary", issueDependenciesSummary(links)).
		set("status", issueStatus(is, len(users))).set("pinned_comment", pinned), nil
}

// pinnedComment is a plain issue's pinned comment, null (captured, every
// issue of issues-rest) while none is, else the comment as GET .../comments/{id}
// gives it (the description's nullable-issue-comment; believed: no capture
// read an issue with a comment pinned).
func (s *service) pinnedComment(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue) (any, error) {
	c, ok, err := s.pulls.PinnedComment(ctx, v, is.ID)
	if err != nil {
		return nil, fmt.Errorf("pinned comment: %w", err)
	}
	if !ok {
		return nil, nil //nolint:nilnil // null: nothing is pinned
	}
	if _, text, html := x.bodyReps(); text || html {
		return nil, x.notImplemented("body_text and body_html of an issue with a pinned comment (whether its pinned_comment has them too isn't known)")
	}
	return s.issueComment(ctx, x, v, c)
}
