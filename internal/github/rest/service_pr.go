package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The pull request domain over REST (docs/rest-pull-requests.md). As for the
// organisation domain, prproj.Reader decides who sees what: a pull request,
// and everything under it, is visible exactly when its repository is, and a
// hidden one is the same 404 as a missing one. What lives here is REST's own:
// the query parameters, their quirks (observed 2026-11-29), Link headers and
// the 404 for an ID that is real but not under the path's pull request or
// repository.

// GitHub's caps on a pull request's lists (believed, from the docs: "a
// maximum of 250 commits", "a maximum of 3000 files").
const (
	maxPullCommits = 250
	maxPullFiles   = 3000
)

// sortUpdated is the sort parameter's value for update order.
const sortUpdated = "updated"

// errSince is GitHub's 422 for a since that isn't a time (observed).
const errSince = "Time values must be in ISO 8601 format: YYYY-MM-DDTHH:MM:SSZ"

// pull finds a pull request by repository and number, or answers 404 (also
// for a hidden repository: observed).
func (s *service) pull(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Pull, error) {
	p, err := s.pulls.Pull(ctx, v, owner+"/"+repo, number)
	if errors.Is(err, prproj.ErrNotFound) {
		return prproj.Pull{}, x.notFound()
	}
	if err != nil {
		return prproj.Pull{}, fmt.Errorf("pull request: %w", err)
	}
	return p, nil
}

// pullPath is the Link path of a pull request's list: GitHub's
// /repositories/{id}/... form (observed on every list here).
func pullPath(p prproj.Pull, suffix string) string {
	return fmt.Sprintf("/repositories/%d/pulls/%d%s", p.RepoID, p.Number, suffix)
}

// capped is a page of a list GitHub cuts at limit rows: the window, and the
// total the Link header counts.
func capped(p pagination, total, limit int) (projection.PageArgs, int) {
	a := p.args()
	if a.Offset >= limit {
		a.Offset, a.Size = limit, 0
	} else {
		a.Size = min(a.Size, limit-a.Offset)
	}
	return a, min(total, limit)
}

// The deep-page cap of the repository's issue comments (captured 2026-12-02
// on cli/cli, pr-orders): per_page=1 pages to 30000 and per_page=100 pages to
// 300 answer, with page 1's last link at that page and no next link on it;
// per_page=1 page 30001 (and 100000) and per_page=100 page 301 are this 422.
// Pull requests have no such cap (pulls?per_page=100&page=1000 is a 200).
const (
	deepPageLimit = 30000
	errDeepPage   = "In order to keep the API fast for everyone, pagination is limited for this resource."
	deepPageDocs  = "https://docs.github.com/v3/#pagination"
)

// deepPage is the window of a list GitHub stops paging at deepPageLimit rows:
// a page that starts at or past the limit is GitHub's 422, and otherwise the
// rows up to the limit, as capped (the Link header counts at most
// deepPageLimit rows). believed: the rule
// for a per_page that doesn't divide 30000 (that the page starting before the
// limit answers, with the rows up to it), and that the cap holds however few
// rows the list has (cli/cli has more than 30000).
func (x *exchange) deepPage(p pagination) (projection.PageArgs, error) {
	if p.args().Offset >= deepPageLimit {
		return projection.PageArgs{}, x.failDocs(http.StatusUnprocessableEntity, errDeepPage, deepPageDocs)
	}
	a, _ := capped(p, 0, deepPageLimit)
	return a, nil
}

// desc reads a direction as GitHub does for the comment lists and pulls
// (observed): "asc" is ascending, no value is the list's default, and any
// other value, "bogus" included, is descending.
func desc(direction string, byDefault bool) bool {
	switch direction {
	case "":
		return byDefault
	case "asc":
		return false
	}
	return true
}

// since reads the since parameter into q: an ISO 8601 time, a date alone
// (observed: accepted, as midnight UTC) or no value (no filter); anything
// else is GitHub's 422.
func (x *exchange) since(value string, q *prproj.CommentQuery) error {
	return x.sinceOr(value, q, errSince)
}

// sinceOr is since with the 422's message the operation sends.
func (x *exchange) sinceOr(value string, q *prproj.CommentQuery, message string) error {
	if value == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			t = t.UTC()
			q.Since = &t
			return nil
		}
	}
	return x.fail(http.StatusUnprocessableEntity, message)
}

// commentQuery reads sort, direction and since for a comment list.
// directionNeedsSort is pulls/comments' rule: without a sort the order is by
// ID ascending whatever the direction (observed); issues/comments honours a
// direction alone.
func (x *exchange) commentQuery(sort, direction, since string, directionNeedsSort bool) (prproj.CommentQuery, error) {
	var q prproj.CommentQuery
	if err := x.since(since, &q); err != nil {
		return q, err
	}
	if sort == sortUpdated {
		q.Sort = prproj.CommentsByUpdated
	} else {
		q.Sort = prproj.CommentsByCreated // created, and anything else (observed for "bogus")
	}
	if sort != "" || !directionNeedsSort {
		q.Descending = desc(direction, false)
	}
	return q, nil
}

// PullsList is GET /repos/{owner}/{repo}/pulls. Observed 2026-11-29:
//
//   - state is open (also for an unknown value), closed (closed and merged)
//     or all;
//   - sort is created (the default, newest first), updated, popularity or
//     long-running (oldest first by default), and an unknown sort is created,
//     oldest first;
//   - popularity is by the issue comment count (review comments don't
//     count), long-running by created_at, each then by ID in the same
//     direction (captured 2026-12-02, pr-orders). believed: long-running
//     keeps every closed pull request (the capture's, a few days old, were
//     all listed). GitHub's docs say it keeps those open more than a month
//     with activity in the last month, which no capture shows (it had none
//     open), so while the list could include an open one it is not
//     implemented (card 136) rather than a guess;
//   - head is "owner:branch", the owner being the head repository's (a
//     fork's, captured 2026-12-02 forks 033; kept after the fork is
//     deleted, believed); a value without a colon is ignored;
//   - base is a branch name.
func (s *service) PullsList(ctx context.Context, params oas.PullsListParams) (oas.PullsListRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	q := pullQuery(params)
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q.Page = p.args()
	if params.Sort.Value == "long-running" && (len(q.States) == 0 || slices.Contains(q.States, prdomain.Open)) {
		open := q
		open.States = []prdomain.State{prdomain.Open}
		some, err := s.pulls.Pulls(ctx, v, r.FullName(), open)
		if err != nil {
			return nil, fmt.Errorf("pull requests: %w", err)
		}
		if some.Total > 0 {
			return nil, x.notImplemented("sort=long-running over open pull requests (GitHub's docs keep only some; not recorded)")
		}
	}
	page, err := s.pulls.Pulls(ctx, v, r.FullName(), q)
	if err != nil {
		return nil, fmt.Errorf("pull requests: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, pr := range page.Items {
		if objs[i], err = s.pullObj(ctx, x, v, pr, false); err != nil {
			return nil, err
		}
	}
	items, err := decodeAll[oas.PullRequestSimple](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/pulls", r.ID)
	return &oas.PullsListOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}

// pullQuery reads PullsList's filters and order.
func pullQuery(params oas.PullsListParams) prproj.PullQuery {
	q := prproj.PullQuery{Base: params.Base.Value}
	switch params.State.Value {
	case stateClosed:
		q.States = []prdomain.State{prdomain.Closed, prdomain.Merged}
	case wordAll:
	default:
		q.States = []prdomain.State{prdomain.Open}
	}
	byDefault := false
	switch params.Sort.Value {
	case "", "created":
		q.Sort, byDefault = prproj.SortCreated, true
	case sortUpdated:
		q.Sort = prproj.SortUpdated
	case "popularity":
		q.Sort = prproj.SortIssueComments
	default: // long-running (captured: created's order), and an unknown sort
		q.Sort = prproj.SortCreated
	}
	q.Descending = desc(params.Direction.Value, byDefault)
	if headOwner, branch, ok := strings.Cut(params.Head.Value, ":"); ok {
		q.Head, q.HeadOwner = branch, headOwner
	}
	return q
}

// PullsGet is GET /repos/{owner}/{repo}/pulls/{pull_number}.
func (s *service) PullsGet(ctx context.Context, params oas.PullsGetParams) (oas.PullsGetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	x.lastModified = p.UpdatedAt // observed: its updated_at, also for the diff and patch
	if x.media != "" {
		return nil, s.pullText(ctx, x, v, p)
	}
	o, err := s.pullObj(ctx, x, v, p, true)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequest
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PullsCheckIfMerged is GET /repos/{owner}/{repo}/pulls/{pull_number}/merge:
// 204 with no body once merged, else 404 Not Found as for a pull request
// that isn't there (captured 2026-12-02 in merge-gate and merge-ok; neither
// carries a last-modified).
func (s *service) PullsCheckIfMerged(ctx context.Context, params oas.PullsCheckIfMergedParams) (oas.PullsCheckIfMergedRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	if p.State != prdomain.Merged {
		return nil, x.notFound()
	}
	return &oas.PullsCheckIfMergedNoContent{}, nil
}

// PullsListFiles is GET /repos/{owner}/{repo}/pulls/{pull_number}/files, by
// path, at most 3000.
func (s *service) PullsListFiles(ctx context.Context, params oas.PullsListFilesParams) (oas.PullsListFilesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	// Observed: the pull request's updated_at, though it is a list.
	x.lastModified = p.UpdatedAt
	args, total := capped(pg, p.ChangedFiles, maxPullFiles)
	page, err := s.pulls.Files(ctx, v, p.ID, args)
	if err != nil {
		return nil, fmt.Errorf("files: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, f := range page.Items {
		objs[i] = x.file(p, f)
	}
	items, err := decodeAll[oas.DiffEntry](objs)
	if err != nil {
		return nil, err
	}
	return &oas.PullsListFilesOKHeaders{Link: optLink(x.link(pullPath(p, "/files"), pg, total)), Response: items}, nil
}

// PullsListCommits is GET /repos/{owner}/{repo}/pulls/{pull_number}/commits,
// oldest first, at most 250.
func (s *service) PullsListCommits(ctx context.Context, params oas.PullsListCommitsParams) (*oas.PullsListCommitsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	x.lastModified = p.UpdatedAt // captured: the pull request's updated_at
	args, total := capped(pg, p.Commits, maxPullCommits)
	page, err := s.pulls.Commits(ctx, v, p.ID, args)
	if err != nil {
		return nil, fmt.Errorf("commits: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, c := range page.Items {
		objs[i] = x.commit(c.Commit)
	}
	items, err := decodeAll[oas.Commit](objs)
	if err != nil {
		return nil, err
	}
	return &oas.PullsListCommitsOKHeaders{Link: optLink(x.link(pullPath(p, "/commits"), pg, total)), Response: items}, nil
}

// PullsListRequestedReviewers is GET
// /repos/{owner}/{repo}/pulls/{pull_number}/requested_reviewers: the users
// and the teams asked (captured: graphql-shape 010). It isn't
// paginated (observed: no Link).
func (s *service) PullsListRequestedReviewers(ctx context.Context, params oas.PullsListRequestedReviewersParams) (*oas.PullRequestReviewRequestHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	users, teams, err := s.reviewRequests(ctx, x, v, p)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequestReviewRequest
	if err := decodeInto(newObj().set("users", users).set("teams", teams), &out); err != nil {
		return nil, err
	}
	return &oas.PullRequestReviewRequestHeaders{Response: out}, nil
}

// PullsListReviews is GET /repos/{owner}/{repo}/pulls/{pull_number}/reviews,
// in submission order.
func (s *service) PullsListReviews(ctx context.Context, params oas.PullsListReviewsParams) (*oas.PullsListReviewsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.Reviews(ctx, v, p.ID, prproj.ReviewQuery{Page: pg.args()})
	if err != nil {
		return nil, fmt.Errorf("reviews: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, r := range page.Items {
		objs[i] = x.review(r)
	}
	items, err := decodeAll[oas.PullRequestReview](objs)
	if err != nil {
		return nil, err
	}
	return &oas.PullsListReviewsOKHeaders{Link: optLink(x.link(pullPath(p, "/reviews"), pg, page.Total)), Response: items}, nil
}

// review finds a review of the path's pull request: one that exists on
// another is the same 404 (observed).
func (s *service) review(ctx context.Context, x *exchange, v auth.Viewer, p prproj.Pull, id int) (prproj.Review, error) {
	r, err := s.pulls.ReviewByID(ctx, v, int64(id))
	if errors.Is(err, prproj.ErrHidden) {
		// Someone else's pending review: GitHub's 404 names the node it
		// couldn't resolve (captured 2026-12-02, on the review's own pull
		// request). believed: an ID that is no review gets the plain 404.
		return prproj.Review{}, x.notFoundNode("review", prproj.Review{PullRef: p.PullRef, ID: int64(id)}.NodeID())
	}
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && r.PullRef.ID != p.ID) {
		return prproj.Review{}, x.notFound()
	}
	if err != nil {
		return prproj.Review{}, fmt.Errorf("review: %w", err)
	}
	return r, nil
}

// PullsGetReview is GET /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}.
func (s *service) PullsGetReview(ctx context.Context, params oas.PullsGetReviewParams) (oas.PullsGetReviewRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	r, err := s.review(ctx, x, v, p, params.ReviewID)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequestReview
	if err := decodeInto(x.review(r), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PullsListCommentsForReview is GET
// /repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/comments:
// the review's comments as review-comment, oldest first.
func (s *service) PullsListCommentsForReview(ctx context.Context, params oas.PullsListCommentsForReviewParams) (oas.PullsListCommentsForReviewRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	r, err := s.review(ctx, x, v, p, params.ReviewID)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.ReviewComments(ctx, v, r.ID, pg.args())
	if err != nil {
		return nil, fmt.Errorf("review comments: %w", err)
	}
	items, err := reviewComments[oas.ReviewComment](ctx, s, x, v, page.Items, false)
	if err != nil {
		return nil, err
	}
	path := pullPath(p, fmt.Sprintf("/reviews/%d/comments", r.ID))
	return &oas.PullsListCommentsForReviewOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}

// reviewComments builds a list of review comments as T.
func reviewComments[T any, P interface {
	*T
	coder
}](ctx context.Context, s *service, x *exchange, v auth.Viewer, comments []prproj.ReviewComment, where bool) ([]T, error) {
	objs := make([]*obj, len(comments))
	for i, c := range comments {
		var err error
		if objs[i], err = s.reviewComment(ctx, x, v, c, where); err != nil {
			return nil, err
		}
	}
	return decodeAll[T, P](objs)
}

// PullsListReviewComments is GET /repos/{owner}/{repo}/pulls/{pull_number}/comments:
// every review comment, replies and outdated ones included.
func (s *service) PullsListReviewComments(ctx context.Context, params oas.PullsListReviewCommentsParams) (*oas.PullsListReviewCommentsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	q, err := x.commentQuery(params.Sort.Value, params.Direction.Value, params.Since.Value, true)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q.Page = pg.args()
	page, err := s.pulls.PullReviewComments(ctx, v, p.ID, q)
	if err != nil {
		return nil, fmt.Errorf("review comments: %w", err)
	}
	items, err := reviewComments[oas.PullRequestReviewComment](ctx, s, x, v, page.Items, true)
	if err != nil {
		return nil, err
	}
	return &oas.PullsListReviewCommentsOKHeaders{Link: optLink(x.link(pullPath(p, "/comments"), pg, page.Total)), Response: items}, nil
}

// PullsListReviewCommentsForRepo is GET /repos/{owner}/{repo}/pulls/comments.
func (s *service) PullsListReviewCommentsForRepo(ctx context.Context, params oas.PullsListReviewCommentsForRepoParams) (*oas.PullsListReviewCommentsForRepoOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	q, err := x.commentQuery(params.Sort.Value, params.Direction.Value, params.Since.Value, true)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q.Page = pg.args()
	page, err := s.pulls.RepoReviewComments(ctx, v, r.FullName(), q)
	if err != nil {
		return nil, fmt.Errorf("review comments: %w", err)
	}
	items, err := reviewComments[oas.PullRequestReviewComment](ctx, s, x, v, page.Items, true)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/pulls/comments", r.ID)
	return &oas.PullsListReviewCommentsForRepoOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}

// reviewCommentIn finds a review comment of the path's repository: one in
// another is the same 404 (observed).
func (s *service) reviewCommentIn(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.ReviewComment, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return prproj.ReviewComment{}, err
	}
	c, err := s.pulls.ReviewCommentByID(ctx, v, id)
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && c.RepoID != r.ID) {
		return prproj.ReviewComment{}, x.notFound()
	}
	if err != nil {
		return prproj.ReviewComment{}, fmt.Errorf("review comment: %w", err)
	}
	return c, nil
}

// PullsGetReviewComment is GET /repos/{owner}/{repo}/pulls/comments/{comment_id}.
func (s *service) PullsGetReviewComment(ctx context.Context, params oas.PullsGetReviewCommentParams) (oas.PullsGetReviewCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.reviewCommentIn(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	o, err := s.reviewComment(ctx, x, v, c, true)
	if err != nil {
		return nil, err
	}
	var out oas.PullRequestReviewComment
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// issueComments builds a list of issue comments.
func (s *service) issueComments(ctx context.Context, x *exchange, v auth.Viewer, comments []prproj.IssueComment) ([]oas.IssueComment, error) {
	objs := make([]*obj, len(comments))
	for i, c := range comments {
		var err error
		if objs[i], err = s.issueComment(ctx, x, v, c); err != nil {
			return nil, err
		}
	}
	return decodeAll[oas.IssueComment](objs)
}

// IssuesListComments is GET /repos/{owner}/{repo}/issues/{issue_number}/comments,
// by ID, with since: a plain issue's or a pull request's.
func (s *service) IssuesListComments(ctx context.Context, params oas.IssuesListCommentsParams) (oas.IssuesListCommentsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	var q prproj.CommentQuery
	// An issue's own comment list words it as the issue lists do (captured:
	// issues-rest 116 and 456, on a plain issue); the repository's list's
	// "Time values must be..." is believed from an older observation.
	if err := x.sinceOr(params.Since.Value, &q, errIssuesSince); err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if !p.IsPull() && plainIssuesHidden(ctx) {
		return nil, x.fail(http.StatusForbidden, msgIntegration)
	}
	q.Page = pg.args()
	page, err := s.pulls.IssueCommentsOf(ctx, v, p.ID, q)
	if err != nil {
		return nil, fmt.Errorf("issue comments: %w", err)
	}
	items, err := s.issueComments(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/issues/%d/comments", p.RepoID, p.Number)
	return &oas.IssuesListCommentsOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}

// IssuesListCommentsForRepo is GET /repos/{owner}/{repo}/issues/comments: the
// comments of every issue, plain issues and pull requests, up to the
// deep-page cap (deepPage).
func (s *service) IssuesListCommentsForRepo(ctx context.Context, params oas.IssuesListCommentsForRepoParams) (oas.IssuesListCommentsForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	q, err := x.commentQuery(params.Sort.Value, params.Direction.Value, params.Since.Value, false)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if q.Page, err = x.deepPage(pg); err != nil {
		return nil, err
	}
	q.PullsOnly = plainIssuesHidden(ctx)
	page, err := s.pulls.RepoIssueComments(ctx, v, r.FullName(), q)
	if err != nil {
		return nil, fmt.Errorf("issue comments: %w", err)
	}
	items, err := s.issueComments(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/issues/comments", r.ID)
	return &oas.IssuesListCommentsForRepoOKHeaders{Link: optLink(x.link(path, pg, min(page.Total, deepPageLimit))), Response: items}, nil
}

// msgIntegration is GitHub's 403 for what an installation token's
// permissions don't cover (believed, as installationGate's).
const msgIntegration = "Resource not accessible by integration"

// plainIssuesHidden says the caller is an installation token without
// issues=read. The comment reads accept issues=read or pull_requests=read
// (optable); with pull_requests alone a token reads a pull request's comments
// but not a plain issue's, which is a 403, and the repository's list leaves
// them out (believed, from GitHub's docs on the two permissions: no capture
// has an installation token reading issues). A public repository's are read without any.
func plainIssuesHidden(ctx context.Context) bool {
	g := auth.CredentialFrom(ctx).Installation
	return g != nil && g.Permissions["issues"] == "" && !exchangeFrom(ctx).publicly
}

// issueCommentIn finds an issue comment of the path's repository: one in
// another is the same 404 (observed).
func (s *service) issueCommentIn(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, id int64) (prproj.IssueComment, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return prproj.IssueComment{}, err
	}
	c, err := s.pulls.IssueCommentByID(ctx, v, id)
	if errors.Is(err, prproj.ErrNotFound) || (err == nil && c.RepoID != r.ID) {
		return prproj.IssueComment{}, x.notFound()
	}
	if err != nil {
		return prproj.IssueComment{}, fmt.Errorf("issue comment: %w", err)
	}
	if !c.IsPull() && plainIssuesHidden(ctx) {
		return prproj.IssueComment{}, x.fail(http.StatusForbidden, msgIntegration)
	}
	return c, nil
}

// IssuesGetComment is GET /repos/{owner}/{repo}/issues/comments/{comment_id}.
func (s *service) IssuesGetComment(ctx context.Context, params oas.IssuesGetCommentParams) (oas.IssuesGetCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.issueCommentIn(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	o, err := s.issueComment(ctx, x, v, c)
	if err != nil {
		return nil, err
	}
	var out oas.IssueComment
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// reactionsParams are a reactions list's parameters.
type reactionsParams struct{ content, perPage, page string }

// reactionList lists the reactions on one subject, oldest first, with the
// Link header for path. An unknown content is ignored (observed:
// content=bogus lists every reaction).
func (s *service) reactionList(ctx context.Context, x *exchange, v auth.Viewer, issueID int64, subject prdomain.Subject, id int64, params reactionsParams, path string) ([]oas.Reaction, oas.OptString, error) {
	q := prproj.ReactionQuery{}
	for _, c := range prproj.ReactionContents() {
		if string(c) == params.content {
			q.Content = c
		}
	}
	pg, err := x.paginate(params.perPage, params.page)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	q.Page = pg.args()
	page, err := s.pulls.Reactions(ctx, v, issueID, subject, id, q)
	if err != nil {
		return nil, oas.OptString{}, fmt.Errorf("reactions: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, r := range page.Items {
		objs[i] = x.reaction(r)
	}
	items, err := decodeAll[oas.Reaction](objs)
	return items, optLink(x.link(path, pg, page.Total)), err
}

// ReactionsListForIssue is GET /repos/{owner}/{repo}/issues/{issue_number}/reactions:
// the reactions on a plain issue or a pull request.
func (s *service) ReactionsListForIssue(ctx context.Context, params oas.ReactionsListForIssueParams) (oas.ReactionsListForIssueRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	items, link, err := s.reactionList(ctx, x, v, p.ID, prdomain.OnIssue, 0,
		reactionsParams{params.Content.Value, params.PerPage.Value, params.Page.Value},
		fmt.Sprintf("/repositories/%d/issues/%d/reactions", p.RepoID, p.Number))
	if err != nil {
		return nil, err
	}
	return &oas.ReactionsListForIssueOKHeaders{Link: link, Response: items}, nil
}

// ReactionsListForIssueComment is GET
// /repos/{owner}/{repo}/issues/comments/{comment_id}/reactions.
func (s *service) ReactionsListForIssueComment(ctx context.Context, params oas.ReactionsListForIssueCommentParams) (oas.ReactionsListForIssueCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.issueCommentIn(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	items, link, err := s.reactionList(ctx, x, v, c.IssueRef.ID, prdomain.OnIssueComment, c.ID,
		reactionsParams{params.Content.Value, params.PerPage.Value, params.Page.Value},
		fmt.Sprintf("/repositories/%d/issues/comments/%d/reactions", c.RepoID, c.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ReactionsListForIssueCommentOKHeaders{Link: link, Response: items}, nil
}

// ReactionsListForPullRequestReviewComment is GET
// /repos/{owner}/{repo}/pulls/comments/{comment_id}/reactions.
func (s *service) ReactionsListForPullRequestReviewComment(ctx context.Context, params oas.ReactionsListForPullRequestReviewCommentParams) (oas.ReactionsListForPullRequestReviewCommentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	c, err := s.reviewCommentIn(ctx, x, v, params.Owner, params.Repo, params.CommentID)
	if err != nil {
		return nil, err
	}
	items, link, err := s.reactionList(ctx, x, v, c.IssueID(), prdomain.OnReviewComment, c.ID,
		reactionsParams{params.Content.Value, params.PerPage.Value, params.Page.Value},
		fmt.Sprintf("/repositories/%d/pulls/comments/%d/reactions", c.RepoID, c.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ReactionsListForPullRequestReviewCommentOKHeaders{Link: link, Response: items}, nil
}
