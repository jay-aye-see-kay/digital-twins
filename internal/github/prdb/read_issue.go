package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// The issue reads (card 089, docs/domain-issues.md): an issue is a number of
// a repository, a plain issue or a pull request's issue facet, read through
// the one issues table. Cards 091 and 092 build REST and GraphQL on these.
// Visibility is the repository's, as for a pull request: every read binds
// orgdb.AccessKey through issueFrom, or starts from an issue requireIssue
// read that way.

// IssueRef says which issue, in which repository, a thing belongs to: what a
// node ID or a URL needs, without the rest of the issue.
type IssueRef struct {
	// ID is the issue's database ID (ids.Child of the opening write's
	// sequence), RepoID its repository's.
	ID, RepoID int64
	Number     int
	// Repo is "owner/name" as the repository spells it.
	Repo string
	// PullID is the pull request's database ID when the issue is a pull
	// request's facet, 0 for a plain issue.
	PullID int64
}

// IsPull says whether the issue is a pull request's.
func (r IssueRef) IsPull() bool { return r.PullID != 0 }

// AsPull is the pull request a pull request's issue is the facet of.
func (r IssueRef) AsPull() PullRef {
	return PullRef{ID: r.PullID, RepoID: r.RepoID, Number: r.Number, Repo: r.Repo}
}

// NodeID is the issue's node ID: the pull request's for a pull request's
// issue (observed: REST's issue for a pull request has a PR_ node ID), and
// I_ with the repository's and the issue's IDs for a plain one (captured).
func (r IssueRef) NodeID() string {
	if r.IsPull() {
		return r.AsPull().NodeID()
	}
	return ids.NodeInRepo(ids.Issue, r.RepoID, r.ID)
}

// WebPath is the issue's web path: "/owner/name/issues/n", or the pull
// request's "/owner/name/pull/n".
func (r IssueRef) WebPath() string {
	if r.IsPull() {
		return r.AsPull().WebPath()
	}
	return fmt.Sprintf("/%s/issues/%d", r.Repo, r.Number)
}

// IssueID is the database ID of the pull request's issue facet.
func (r PullRef) IssueID() int64 { return ids.Child(r.ID, 1) }

// Issue is the pull request's issue facet's reference.
func (r PullRef) Issue() IssueRef {
	return IssueRef{ID: r.IssueID(), RepoID: r.RepoID, Number: r.Number, Repo: r.Repo, PullID: r.ID}
}

// Issue is an issue as a viewer sees it: a plain issue, or a pull request's
// issue facet (Pull set).
type Issue struct {
	IssueRef
	// Repository is the issue's repository as the viewer sees it.
	Repository orgdb.Repo
	Author     orgdb.Account
	// AuthorAssociation is computed on read (read_assoc.go).
	AuthorAssociation Association
	Title             string
	Body              *string
	// State is open or closed, or merged for a merged pull request (REST's
	// closed).
	State prdomain.State
	// StateReason is a plain issue's state_reason ("" for null: never
	// closed, and always on a pull request's), and DuplicateOf the number it
	// duplicates (0 for none).
	StateReason prdomain.StateReason
	DuplicateOf int
	Locked      bool
	// LockReason is the model's lower case, nil without one.
	LockReason *string
	// Milestone is nil without one.
	Milestone *Milestone
	// TypeID is the issue type's database ID (orgdb.Reader.IssueTypeByID,
	// with the repository owner's ID), 0 for none: always 0 on a pull
	// request's (card 091).
	TypeID               int64
	CreatedAt, UpdatedAt time.Time
	ClosedAt             *time.Time
	// ClosedBy is who last closed it, nil while open.
	ClosedBy *orgdb.Account
	// LastEditedAt is the last body edit's time, nil if never edited.
	LastEditedAt *time.Time
	// Editor is who last edited a plain issue's body, nil if no one has.
	Editor *orgdb.Account
	// Comments are its issue comments, and TotalComments GraphQL's
	// totalCommentsCount (a pull request's counts its reviews' too).
	Comments, TotalComments int
	// Pull is the pull request when the issue is one's, nil for a plain
	// issue.
	Pull *Pull
}

// issueOfPull is a pull request's issue facet, read with the pull request.
func issueOfPull(p Pull) Issue {
	pr := p
	return Issue{
		IssueRef: p.Issue(), Repository: p.Repository, Author: p.Author, AuthorAssociation: p.AuthorAssociation,
		Title: p.Title, Body: p.Body, State: p.State, Locked: p.Locked, LockReason: p.LockReason, Milestone: p.Milestone,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ClosedAt: p.ClosedAt, ClosedBy: p.ClosedBy, LastEditedAt: p.LastEditedAt,
		Comments: p.Comments, TotalComments: p.TotalComments, Pull: &pr,
	}
}

// issueColumns is the issues row a read takes, in scanIssue's order, from a
// query on issues i, repos r and the repository's owner o.
const issueColumns = `i.id, i.repo_id, o.login || '/' || r.name, i.number, COALESCE(i.pull_id, 0), i.author_id, i.title, i.body,
	i.state, COALESCE(i.state_reason, ''), COALESCE(i.duplicate_of, 0), i.locked, i.lock_reason, i.milestone_id, COALESCE(i.type_id, 0),
	i.created_at, ` + pullUpdatedAt + `, i.closed_at, i.closed_by_id, i.last_edited_at, i.comment_count, i.total_comment_count, i.editor_id`

// issueFrom joins a viewer to the issues of the repositories they may see.
// It has one bind argument, orgdb.AccessKey.
const issueFrom = `FROM issues i JOIN repos r ON r.id = i.repo_id JOIN actors o ON o.id = r.owner_id` + orgdb.ViewerJoin

// issueRow is an issues row before its relations are read.
type issueRow struct {
	Issue
	authorID, closedID sql.NullInt64
	editorID           sql.NullInt64
	milestoneID        sql.NullInt64
	created, updated   string
	closed, edited     sql.NullString
	body, lockReason   sql.NullString
	state, reason      string
	locked             int
}

func scanIssue(scan func(dest ...any) error) (issueRow, error) {
	var x issueRow
	err := scan(&x.ID, &x.RepoID, &x.Repo, &x.Number, &x.PullID, &x.authorID, &x.Title, &x.body,
		&x.state, &x.reason, &x.DuplicateOf, &x.locked, &x.lockReason, &x.milestoneID, &x.TypeID,
		&x.created, &x.updated, &x.closed, &x.closedID, &x.edited, &x.Comments, &x.TotalComments, &x.editorID)
	return x, err
}

// issue turns a row into an Issue: a pull request's is read whole as the
// pull request (Reader.Pull's read), and its facet taken from it.
func (e *env) issue(ctx context.Context, x issueRow) (Issue, error) {
	if x.PullID != 0 {
		p, err := e.pullByID(ctx, x.PullID)
		if err != nil {
			return Issue{}, err
		}
		return issueOfPull(p), nil
	}
	is := x.Issue
	var err error
	if is.CreatedAt, err = parseTime(x.created, "created_at", is.ID); err != nil {
		return Issue{}, err
	}
	if is.UpdatedAt, err = parseTime(x.updated, "updated_at", is.ID); err != nil {
		return Issue{}, err
	}
	if is.ClosedAt, err = parseOptionalTime(x.closed, "closed_at", is.ID); err != nil {
		return Issue{}, err
	}
	if is.LastEditedAt, err = parseOptionalTime(x.edited, "last_edited_at", is.ID); err != nil {
		return Issue{}, err
	}
	is.State, is.StateReason, is.Locked = prdomain.State(x.state), prdomain.StateReason(x.reason), x.locked != 0
	is.Body, is.LockReason = optional(x.body), optional(x.lockReason)
	if is.Repository, err = e.repo(ctx, is.RepoID); err != nil {
		return Issue{}, err
	}
	if !x.authorID.Valid {
		return Issue{}, fmt.Errorf("%w: issue %d has no author", ErrInconsistent, is.ID)
	}
	if is.Author, err = e.account(ctx, x.authorID.Int64); err != nil {
		return Issue{}, err
	}
	if is.ClosedBy, err = e.optionalAccount(ctx, x.closedID); err != nil {
		return Issue{}, err
	}
	if is.Editor, err = e.optionalAccount(ctx, x.editorID); err != nil {
		return Issue{}, err
	}
	if x.milestoneID.Valid {
		m, err := e.milestone(ctx, x.milestoneID.Int64)
		if err != nil {
			return Issue{}, err
		}
		is.Milestone = &m
	}
	assoc, err := e.associations(ctx, is.RepoID, []int64{x.authorID.Int64})
	if err != nil {
		return Issue{}, err
	}
	is.AuthorAssociation = assoc[x.authorID.Int64]
	return is, nil
}

// Issue returns the issue with the number in the repository "owner/name": a
// plain issue or a pull request's (Pull set), or ErrNotFound if there is
// none or the viewer can't read the repository.
func (r *Reader) Issue(ctx context.Context, v Viewer, repo string, number int) (Issue, error) {
	return r.oneIssue(ctx, v, `r.full_name_key = ? AND i.number = ?`, fmt.Sprintf("%s#%d", repo, number), strings.ToLower(repo), number)
}

// IssueByID returns the issue with the database ID (what a plain issue's
// node ID holds), or ErrNotFound as Issue does.
func (r *Reader) IssueByID(ctx context.Context, v Viewer, id int64) (Issue, error) {
	return r.oneIssue(ctx, v, `i.id = ?`, fmt.Sprintf("issue %d", id), id)
}

func (r *Reader) oneIssue(ctx context.Context, v Viewer, cond, what string, args ...any) (Issue, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Issue{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (issueRow, error) { return scanIssue(rows.Scan) },
		`SELECT `+issueColumns+` `+issueFrom+` WHERE `+orgdb.RepoVisible+` AND `+cond, append([]any{orgdb.AccessKey(ctx, v)}, args...)...)
	if err != nil {
		return Issue{}, err
	}
	if len(rows) == 0 {
		return Issue{}, fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return e.issue(ctx, rows[0])
}

// IssueScope says which issues a list covers: one repository's, or those
// across the repositories the viewer can read (card 093).
type IssueScope struct {
	// Repo is "owner/name": one repository's issues. An unknown or hidden
	// one is ErrNotFound. Without it the list is across repositories.
	Repo string
	// RepoID is one repository's by database ID, for a caller that read the
	// repository through the viewer already (GraphQL's IssueType.issues).
	RepoID int64
	// Related keeps the repositories the viewer owns, has a direct grant on,
	// or belongs to the owning organisation of (REST's GET /issues, whose
	// documentation says it covers "organization repositories" too).
	Related bool
	// Direct keeps the repositories the viewer owns or has a direct grant on,
	// not those they reach as a member of the owning organisation (REST's GET
	// /user/issues, "owned and member repositories": believed to be that, as
	// the one capture, admin's, an organisation's owner, listed nothing
	// though admin was assigned an issue in the organisation's repository).
	Direct bool
	// Owner keeps the repositories of the account with that login.
	Owner string
}

// Issues lists the issues of the repository "owner/name" the viewer can read,
// plain issues and pull requests together, as REST's issue list does: by the
// sort (created, updated or a comment count; SortID is the issue ID), each
// ending in the issue ID as a tie-break in the same direction, with the
// query's states, labels and the issue list's filters (PullQuery's Base,
// Head and HeadOwner are a pull request's, and refused here). An unknown or
// hidden repository is ErrNotFound. Cursors' IDs are issue IDs.
func (r *Reader) Issues(ctx context.Context, v Viewer, repo string, q PullQuery) (statedb.Paged[Issue], error) {
	return r.IssuesIn(ctx, v, IssueScope{Repo: repo}, q)
}

// IssuesIn is Issues for a scope: one repository's issues, or the issues
// across the repositories the viewer can read. Visibility is the
// repository's, bound once through orgdb.ViewerJoin (issueFrom), so a list
// across repositories holds nothing the viewer couldn't read one by one.
func (r *Reader) IssuesIn(ctx context.Context, v Viewer, scope IssueScope, q PullQuery) (statedb.Paged[Issue], error) {
	if q.Base != "" || q.Head != "" || q.HeadOwner != "" {
		return statedb.Paged[Issue]{}, fmt.Errorf("%w: base, head and head owner filter pull requests, not issues", orgdb.ErrFilter)
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[Issue]{}, err
	}
	filters, filterArgs := q.filters()
	conds := []string{orgdb.RepoVisible}
	args := []any{orgdb.AccessKey(ctx, v)}
	if scope.Repo == "" {
		conds = append(conds, issuesShown(ctx, v))
	} else {
		repoID, err := e.visibleRepo(ctx, scope.Repo)
		if err != nil {
			return statedb.Paged[Issue]{}, err
		}
		conds, args = append(conds, `i.repo_id = ?`), append(args, repoID)
	}
	if scope.RepoID != 0 {
		conds, args = append(conds, `i.repo_id = ?`), append(args, scope.RepoID)
	}
	if scope.Owner != "" {
		conds, args = append(conds, `o.login_key = ?`), append(args, key(scope.Owner))
	}
	const viewer = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	if scope.Related {
		conds = append(conds, `(r.owner_id = `+viewer+`
			OR EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = r.id AND c.user_id = `+viewer+`)
			OR EXISTS (SELECT 1 FROM memberships vm WHERE vm.org_id = r.owner_id AND vm.user_id = `+viewer+` AND vm.state = 'active'))`)
		args = append(args, key(string(v)), key(string(v)), key(string(v)))
	}
	if scope.Direct {
		conds = append(conds, `(r.owner_id = `+viewer+`
			OR EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = r.id AND c.user_id = `+viewer+`))`)
		args = append(args, key(string(v)), key(string(v)))
	}
	spec := statedb.Spec[issueRow]{
		Select: issueColumns, From: issueFrom, Where: append(conds, filters...), Args: append(args, filterArgs...), ID: "i.id",
		Descending: q.Descending, Page: q.Page, Scan: scanIssue,
	}
	if spec.Key, spec.CheckKey, err = q.Sort.key(); err != nil {
		return statedb.Paged[Issue]{}, err
	}
	page, err := statedb.Paginate(ctx, e.db, spec)
	if err != nil {
		return statedb.Paged[Issue]{}, fmt.Errorf("list issues: %w", err)
	}
	return mapPaged(page, func(x issueRow) (Issue, error) { return e.issue(ctx, x) })
}

// key is the sort's keyset column on an issue i, and the check a cursor's key
// must pass; "" for the ID order.
func (s PullSort) key() (string, func(string) bool, error) {
	switch s {
	case SortID:
		return "", nil, nil
	case SortCreated:
		return "i.created_at", isTimestamp, nil
	case SortUpdated:
		return pullUpdatedAt, isTimestamp, nil
	case SortComments:
		// Zero-padded, so the count sorts as text as it does as a number.
		return `printf('%010d', i.total_comment_count)`, isCount, nil
	case SortIssueComments:
		return `printf('%010d', i.comment_count)`, isCount, nil
	case SortState:
		return stateKey, isStateKey, nil
	}
	return "", nil, fmt.Errorf("%w: %q", orgdb.ErrSort, s)
}

// requireIssue checks the viewer can read the issue and returns its
// reference. Every read of something on an issue starts here.
func (e *env) requireIssue(ctx context.Context, issueID int64) (IssueRef, error) {
	return kept(&e.issueRefs, issueID, func() (IssueRef, error) { return e.readIssueRef(ctx, issueID) })
}

func (e *env) readIssueRef(ctx context.Context, issueID int64) (IssueRef, error) {
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (IssueRef, error) {
		var ref IssueRef
		return ref, rows.Scan(&ref.ID, &ref.RepoID, &ref.Repo, &ref.Number, &ref.PullID)
	}, `SELECT i.id, i.repo_id, o.login || '/' || r.name, i.number, COALESCE(i.pull_id, 0) `+issueFrom+` WHERE `+orgdb.RepoVisible+` AND i.id = ?`,
		orgdb.AccessKey(ctx, e.v), issueID)
	if err != nil {
		return IssueRef{}, err
	}
	if len(rows) == 0 {
		return IssueRef{}, fmt.Errorf("%w: issue %d", ErrNotFound, issueID)
	}
	return rows[0], nil
}
