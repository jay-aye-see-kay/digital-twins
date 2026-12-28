package prproj

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Milestone is a repository's milestone, as a pull request carries it.
type Milestone struct {
	ID, RepoID int64
	// Repo is "owner/name".
	Repo        string
	Number      int
	Title       string
	Description *string
	// Closed is the milestone's state.
	Closed               bool
	DueOn, ClosedAt      *time.Time
	CreatedAt, UpdatedAt time.Time
	Creator              orgproj.Account
	// OpenIssues and ClosedIssues count the pull requests in it by state (a
	// merged one is closed): GitHub counts issues too (believed), and the twin
	// has none.
	OpenIssues, ClosedIssues int
}

// NodeID is the milestone's node ID.
func (m Milestone) NodeID() string { return ids.NodeInRepo(ids.Milestone, m.RepoID, m.ID) }

func (e *env) milestone(ctx context.Context, ref IssueRef, id int64) (*Milestone, error) {
	type row struct {
		m                 Milestone
		desc, due, closed sql.NullString
		state             string
		created, updated  string
		creatorID         int64
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		x.m.RepoID, x.m.Repo = ref.RepoID, ref.Repo
		return x, scanErr(rows.Scan(&x.m.ID, &x.m.Number, &x.m.Title, &x.desc, &x.state, &x.due, &x.creatorID, &x.created, &x.updated, &x.closed,
			&x.m.OpenIssues, &x.m.ClosedIssues))
	}, `SELECT m.id, m.number, m.title, m.description, m.state, m.due_on, m.creator_id, m.created_at, m.updated_at, m.closed_at,
		(SELECT COUNT(*) FROM issues i WHERE i.milestone_id = m.id AND i.state = 'open'),
		(SELECT COUNT(*) FROM issues i WHERE i.milestone_id = m.id AND i.state != 'open')
		FROM milestones m WHERE m.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%w: issue %d has milestone %d, which isn't there", ErrInconsistent, ref.ID, id)
	}
	x := rows[0]
	m := x.m
	m.Description, m.Closed = optional(x.desc), x.state == string(prdomain.MilestoneClosed)
	if m.CreatedAt, err = parseTime(x.created, "created_at", id); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = parseTime(x.updated, "updated_at", id); err != nil {
		return nil, err
	}
	if m.DueOn, err = parseOptionalTime(x.due, "due_on", id); err != nil {
		return nil, err
	}
	if m.ClosedAt, err = parseOptionalTime(x.closed, "closed_at", id); err != nil {
		return nil, err
	}
	if m.Creator, err = e.account(ctx, x.creatorID); err != nil {
		return nil, err
	}
	return &m, nil
}

// Label is a repository's label, or one a pull request carries.
type Label struct {
	ID, RepoID int64
	// Repo is "owner/name".
	Repo                 string
	Name, Color          string
	Description          *string
	CreatedAt, UpdatedAt time.Time
	// Default is true for one of GitHub's default labels (prdomain.DefaultLabels)
	// that the repository was given when it was created.
	Default bool
}

// NodeID is the label's node ID.
func (l Label) NodeID() string { return ids.NodeInRepo(ids.Label, l.RepoID, l.ID) }

// LabelSort is how a pull request's labels are ordered.
type LabelSort string

// Label orders: GitHub's default is creation, ascending (docs/
// domain-pull-requests.md "Labels and milestones").
const (
	LabelsByCreated LabelSort = "created"
	LabelsByName    LabelSort = "name"
)

// Labels lists the labels of an issue (a plain issue or a pull request's,
// by issue ID) by position, as GraphQL's cursors are (a label added between
// pages shifts the next page). The default order is the labels' creation,
// then ID.
func (r *Reader) Labels(ctx context.Context, v Viewer, issueID int64, sortBy LabelSort, descending bool, page projection.PageArgs) (projection.Paged[Label], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Label]{}, err
	}
	ref, err := e.requireIssue(ctx, issueID)
	if err != nil {
		return projection.Paged[Label]{}, err
	}
	all, err := e.labels(ctx, ref.RepoID, ref.Repo, `FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = ?`, issueID)
	if err != nil {
		return projection.Paged[Label]{}, err
	}
	return paginatePositions(sortLabels(all, sortBy, descending), page)
}

// RepoLabels lists the labels of the repository "owner/name" the viewer can
// read, by position, in the order given (by default their creation, then ID:
// GitHub's default labels come first, in their names' order). An unknown or
// hidden repository is ErrNotFound.
func (r *Reader) RepoLabels(ctx context.Context, v Viewer, repo string, sortBy LabelSort, descending bool, page projection.PageArgs) (projection.Paged[Label], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Label]{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return projection.Paged[Label]{}, err
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return projection.Paged[Label]{}, err
	}
	all, err := e.labels(ctx, repoID, rp.FullName(), `FROM labels l WHERE l.repo_id = ?`, repoID)
	if err != nil {
		return projection.Paged[Label]{}, err
	}
	return paginatePositions(sortLabels(all, sortBy, descending), page)
}

// RepoLabel is the label of a repository the viewer can read by its name,
// ignoring case. An unknown or hidden repository, or an unknown label, is
// ErrNotFound.
func (r *Reader) RepoLabel(ctx context.Context, v Viewer, repo, name string) (Label, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Label{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return Label{}, err
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return Label{}, err
	}
	all, err := e.labels(ctx, repoID, rp.FullName(), `FROM labels l WHERE l.repo_id = ? AND l.name_key = ?`, repoID, strings.ToLower(name))
	if err != nil {
		return Label{}, err
	}
	if len(all) == 0 {
		return Label{}, fmt.Errorf("%w: label %q in %s", ErrNotFound, name, repo)
	}
	return all[0], nil
}

// A label l's times as a read sees them: a default one's are when GitHub makes
// it (made_at) once the last is made, so that they keep their order, and the
// repository's creation before (docs/consistency.md#repository-set-up).
const (
	labelCreatedAt = `CASE WHEN l.made_visible_at <= ` + projection.ReadNow + ` THEN l.made_at ELSE l.created_at END`
	labelUpdatedAt = `CASE WHEN l.made_visible_at <= ` + projection.ReadNow + ` THEN max(l.updated_at, l.made_at) ELSE l.updated_at END`
)

// labels reads the labels a FROM clause (with its WHERE) selects, as l.
func (e *env) labels(ctx context.Context, repoID int64, repo, from string, args ...any) ([]Label, error) {
	return queryAll(ctx, e.db, func(rows *sql.Rows) (Label, error) {
		l := Label{RepoID: repoID, Repo: repo}
		var desc sql.NullString
		var created, updated string
		if err := rows.Scan(&l.ID, &l.Name, &l.Color, &desc, &l.Default, &created, &updated); err != nil {
			return Label{}, scanErr(err)
		}
		l.Description = optional(desc)
		var perr error
		if l.CreatedAt, perr = parseTime(created, "created_at", l.ID); perr != nil {
			return Label{}, perr
		}
		l.UpdatedAt, perr = parseTime(updated, "updated_at", l.ID)
		return l, perr
	}, `SELECT l.id, l.name, l.color, l.description, l.is_default, `+labelCreatedAt+`, `+labelUpdatedAt+` `+from, args...)
}

// sortLabels orders labels by sortBy, then ID, in the direction given.
func sortLabels(all []Label, sortBy LabelSort, descending bool) []Label {
	slices.SortFunc(all, func(a, b Label) int {
		var c int
		switch sortBy {
		case LabelsByName:
			c = cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		case LabelsByCreated:
			c = a.CreatedAt.Compare(b.CreatedAt)
		}
		if c == 0 {
			c = cmp.Compare(a.ID, b.ID)
		}
		if descending {
			return -c
		}
		return c
	})
	return all
}

func paginatePositions[T any](items []T, page projection.PageArgs) (projection.Paged[T], error) {
	p, err := projection.PaginatePositions(items, page)
	if err != nil {
		return projection.Paged[T]{}, fmt.Errorf("page by position: %w", err)
	}
	return p, nil
}

// Assignees lists the users assigned to an issue (by issue ID: a plain
// issue or a pull request's), by position, in the order they were assigned
// (believed: the observed order of two assignees fits that and a sort by user
// ID alike).
func (r *Reader) Assignees(ctx context.Context, v Viewer, issueID int64, page projection.PageArgs) (projection.Paged[orgproj.Account], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[orgproj.Account]{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return projection.Paged[orgproj.Account]{}, err
	}
	userIDs, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT user_id FROM issue_assignees WHERE issue_id = ? ORDER BY seq, pos`, issueID)
	if err != nil {
		return projection.Paged[orgproj.Account]{}, err
	}
	accounts := make([]orgproj.Account, len(userIDs))
	for i, id := range userIDs {
		if accounts[i], err = e.account(ctx, id); err != nil {
			return projection.Paged[orgproj.Account]{}, err
		}
	}
	return paginatePositions(accounts, page)
}

// ReviewRequest is a request for a user's review, or a team's. Its ID comes
// from the sequence of the event that made it (requestID), in a sequence of
// its own on GitHub.
type ReviewRequest struct {
	PullRef
	ID int64
	// Reviewer is the user asked, and Team the team, when it is a team's:
	// then Reviewer is the zero Account.
	Reviewer orgproj.Account
	Team     *orgproj.Team
	// Hidden says it is a team's that the viewer, an App's installation, can't
	// see: then neither is set.
	Hidden bool
	// AsCodeOwner says it was made because they own a file the pull request
	// changes (card 178).
	AsCodeOwner bool
}

// NodeID is the review request's node ID.
func (q ReviewRequest) NodeID() string { return ids.NodeInRepo(ids.ReviewRequest, q.RepoID, q.ID) }

// reviewRequestsFrom is a pull request's users and teams asked to review, as
// rr, with the teams joined as t for orgproj.TeamVisible.
const reviewRequestsFrom = `FROM (SELECT pull_id, id, user_id, NULL AS team_id, as_code_owner FROM pull_review_requests
		UNION ALL SELECT pull_id, id, NULL, team_id, as_code_owner FROM pull_team_review_requests) rr
	LEFT JOIN teams t ON t.id = rr.team_id`

// TeamReviewRequested says whether any team is asked to review the pull
// request, whether or not the viewer may see the team: for a write that
// must know before it changes anything (requestReviews refuses to replace the
// requests then). The pull request itself must be visible.
func (r *Reader) TeamReviewRequested(ctx context.Context, v Viewer, pullID int64) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	if _, err := e.requirePull(ctx, pullID); err != nil {
		return false, err
	}
	var n int
	if err := e.db.QueryRowContext(ctx, `SELECT count(*) FROM pull_team_review_requests WHERE pull_id = ?`, pullID).Scan(&n); err != nil {
		return false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return n > 0, nil
}

// TeamEverAsked says whether any team was ever asked to review the pull
// request, seen or not, whatever became of the request. The pull request itself
// must be visible.
func (r *Reader) TeamEverAsked(ctx context.Context, v Viewer, pullID int64) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	if _, err := e.requirePull(ctx, pullID); err != nil {
		return false, err
	}
	var is bool
	if err := e.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM issue_events ev JOIN issues i ON i.id = ev.issue_id
		WHERE i.pull_id = ? AND ev.kind = ? AND ev.ref_id IS NOT NULL)`, pullID, evReviewRequested).Scan(&is); err != nil {
		return false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return is, nil
}

// InTeamsAsked is how a viewer stands to the teams asked to review a pull
// request, which decides what their review does to the teams' requests
// (reviewwrite.TeamAsked).
type InTeamsAsked struct {
	// Member says they are in a team asked, or in a team under one.
	Member bool
	// ChildOnly says they are in one only through a team under it.
	ChildOnly bool
}

// InTeamsAsked reads how the viewer stands to the teams asked to review the
// pull request, seen or not. The pull request itself must be visible.
func (r *Reader) InTeamsAsked(ctx context.Context, v Viewer, pullID int64) (InTeamsAsked, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return InTeamsAsked{}, err
	}
	if _, err := e.requirePull(ctx, pullID); err != nil {
		return InTeamsAsked{}, err
	}
	const viewer = `(SELECT id FROM actors WHERE login_key = ?1)`
	var in InTeamsAsked
	if err := e.db.QueryRowContext(ctx, `SELECT count(*) > 0,
			COALESCE(max(NOT EXISTS (SELECT 1 FROM team_members d WHERE d.team_id = tr.team_id AND d.user_id = `+viewer+`)), 0)
		FROM pull_team_review_requests tr WHERE tr.pull_id = ?2 AND `+memberOfAsked(viewer),
		key(string(v)), pullID).Scan(&in.Member, &in.ChildOnly); err != nil {
		return InTeamsAsked{}, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return in, nil
}

// ReviewRequests lists the open requests for review on a pull request, users
// and teams together by ID (observed: cursors are [id]; graphql-shape 012,
// bravo asked before the team in one request, then the team). A team's
// request is listed to those who may see the team (believed: as every
// team read; an outsider of a public repository sees none), and to an App's
// installation that may not (one without Members: read) without its team (W27).
func (r *Reader) ReviewRequests(ctx context.Context, v Viewer, pullID int64, page projection.PageArgs) (projection.Paged[ReviewRequest], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[ReviewRequest]{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return projection.Paged[ReviewRequest]{}, err
	}
	type row struct {
		id         int64
		user, team sql.NullInt64
		owner      bool
	}
	installed := orgproj.CredentialFrom(ctx).Installation != nil
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[row]{
		Select: `rr.id, rr.user_id, rr.team_id, rr.as_code_owner`, From: reviewRequestsFrom,
		Where: []string{`rr.pull_id = ?`, `(rr.team_id IS NULL OR ` + orgproj.TeamVisible + ` OR ?)`},
		Args:  append(append([]any{pullID}, orgproj.TeamVisibleArgs(ctx, v)...), installed),
		ID:    `rr.id`, Page: page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var x row
			return x, scanErr(scan(&x.id, &x.user, &x.team, &x.owner))
		},
	})
	if err != nil {
		return projection.Paged[ReviewRequest]{}, fmt.Errorf("list review requests: %w", err)
	}
	return mapPaged(paged, func(x row) (ReviewRequest, error) {
		q := ReviewRequest{PullRef: ref, ID: x.id, AsCodeOwner: x.owner}
		if x.team.Valid {
			t, err := r.org.TeamByID(ctx, v, x.team.Int64)
			if installed && errors.Is(err, orgproj.ErrNotFound) {
				q.Hidden = true
				return q, nil
			}
			if err != nil {
				return q, fmt.Errorf("review request team: %w", err)
			}
			q.Team = &t
			return q, nil
		}
		var err error
		q.Reviewer, err = e.account(ctx, x.user.Int64)
		return q, err
	})
}

// File is a changed file of a pull request.
type File struct {
	PullRef
	Path string
	// Status is "added", "removed", "modified" or "renamed" (found as git
	// finds renames).
	Status string
	// PreviousPath is a renamed file's path before.
	PreviousPath         string
	Additions, Deletions int
	Patch                string
	// BlobSHA is the file's blob: at the head, or for a removed file at the
	// merge base (REST's sha; observed: a removed file's is the old blob).
	// A submodule's is the commit it pins, as git's index line shows it
	// (believed, not observed).
	BlobSHA string
	// ViewedState is the viewer's mark on the file (card 125): "VIEWED" if
	// they marked it at the blob it shows now, "DISMISSED" if it has changed
	// since, "UNVIEWED" if they never marked it or took the mark back
	// (believed, from FileViewedState's words). An anonymous viewer's is
	// UNVIEWED.
	ViewedState string
}

// Files lists the changed files of a pull request by path, by position (a
// push between pages shifts the next page). A viewer who can see the pull
// request sees every file.
func (r *Reader) Files(ctx context.Context, v Viewer, pullID int64, page projection.PageArgs) (projection.Paged[File], error) {
	all, err := r.files(ctx, v, pullID)
	if err != nil {
		return projection.Paged[File]{}, err
	}
	return paginatePositions(all, page)
}

// FileAt is the changed file of a pull request at path (its path at the
// head), ErrNotFound if the pull request shows none there.
func (r *Reader) FileAt(ctx context.Context, v Viewer, pullID int64, path string) (File, error) {
	all, err := r.files(ctx, v, pullID)
	if err != nil {
		return File{}, err
	}
	for _, f := range all {
		if f.Path == path {
			return f, nil
		}
	}
	return File{}, fmt.Errorf("%w: changed file %q of pull request %d", ErrNotFound, path, pullID)
}

// files is every changed file of a pull request, by path.
func (r *Reader) files(ctx context.Context, v Viewer, pullID int64) ([]File, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	_, files, err := e.shownTables(ctx, pullID)
	if err != nil {
		return nil, err
	}
	all, err := queryAll(ctx, e.db, func(rows *sql.Rows) (File, error) {
		f := File{PullRef: ref}
		var viewed sql.NullString
		if err := rows.Scan(&f.Path, &f.Status, &f.PreviousPath, &f.Additions, &f.Deletions, &f.Patch, &f.BlobSHA, &viewed); err != nil {
			return f, scanErr(err)
		}
		switch {
		case !viewed.Valid:
			f.ViewedState = "UNVIEWED"
		case viewed.String == f.BlobSHA:
			f.ViewedState = "VIEWED"
		default:
			f.ViewedState = "DISMISSED"
		}
		return f, nil
	}, `SELECT f.path, f.status, COALESCE(f.previous_path, ''), f.additions, f.deletions, f.patch,
		`+fileBlobSHA(shownHeadSHA, shownMergeBaseSHA)+`,
		(SELECT w.blob_sha FROM pull_file_views w WHERE w.pull_id = f.pull_id AND w.path = f.path
			AND w.user_id = (SELECT id FROM actors WHERE login_key = ?))
		FROM `+files+` f JOIN pulls p ON p.id = f.pull_id WHERE f.pull_id = ? ORDER BY f.path`, key(string(v)), pullID)
	if err != nil {
		return nil, err
	}
	for _, f := range all {
		if f.BlobSHA == "" {
			return nil, fmt.Errorf("%w: changed file %s of pull request %d has no blob", ErrInconsistent, f.Path, pullID)
		}
	}
	return all, nil
}

// GitIdentity is an author or committer of a commit.
type GitIdentity struct {
	Name, Email string
	// At is the date the commit gives, which the commit chose, not the clock.
	At time.Time
	// User is the account the email belongs to, nil if it maps to none
	// (userOfEmail).
	User *orgproj.Account
}

// Commit is a git commit of a repository.
type Commit struct {
	RepoID int64
	// Repo is "owner/name".
	Repo        string
	SHA         string
	Message     string
	Author      GitIdentity
	Committer   GitIdentity
	ParentCount int
	// TreeSHA is the commit's tree, and ParentSHAs its parents, first parent
	// first (REST's commit.tree and parents).
	TreeSHA    string
	ParentSHAs []string
	// CoAuthors are the people the message's Co-authored-by trailers name,
	// in order (coAuthors), each dated as the author.
	CoAuthors []GitIdentity
	// NodeRepoID, when set, is the repository the node ID names in place of
	// RepoID: a fork's commit listed in the pull request it opened against
	// its source (Commits).
	NodeRepoID int64
}

// NodeID is the commit's node ID.
func (c Commit) NodeID() string {
	repoID := c.RepoID
	if c.NodeRepoID != 0 {
		repoID = c.NodeRepoID
	}
	return ids.CommitNode(repoID, c.SHA, c.Committer.At)
}

const commitColumns = `c.sha, c.message, c.author_name, c.author_email, c.authored_at,
	c.committer_name, c.committer_email, c.committed_at,
	(SELECT COUNT(*) FROM git_parents gp WHERE gp.repo_id = c.repo_id AND gp.sha = c.sha),
	o.login || '/' || r.name, c.repo_id, c.tree_sha`

const commitFrom = `FROM git_commits c JOIN repos r ON r.id = c.repo_id JOIN actors o ON o.id = r.owner_id`

// commitRow is a commit as the table holds it, before its emails are mapped
// to accounts (which reads other rows, so only once the rows are closed).
type commitScan struct{ Commit }

func scanCommit(scan func(dest ...any) error) (commitScan, error) {
	var c Commit
	var authored, committed string
	if err := scan(&c.SHA, &c.Message, &c.Author.Name, &c.Author.Email, &authored,
		&c.Committer.Name, &c.Committer.Email, &committed, &c.ParentCount, &c.Repo, &c.RepoID, &c.TreeSHA); err != nil {
		return commitScan{}, scanErr(err)
	}
	var err error
	if c.Author.At, err = time.Parse(gitTime, authored); err != nil {
		return commitScan{}, fmt.Errorf("%w: author date of %s: %w", projection.ErrDatabase, c.SHA, err)
	}
	if c.Committer.At, err = time.Parse(gitTime, committed); err != nil {
		return commitScan{}, fmt.Errorf("%w: committer date of %s: %w", projection.ErrDatabase, c.SHA, err)
	}
	return commitScan{Commit: c}, nil
}

// withUsers maps a commit's two emails to the accounts they belong to, and
// reads its parents.
func (e *env) withUsers(ctx context.Context, x commitScan) (Commit, error) {
	c := x.Commit
	var err error
	if c.ParentSHAs, err = queryAll(ctx, e.db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT parent_sha FROM git_parents WHERE repo_id = ? AND sha = ? ORDER BY pos`, c.RepoID, c.SHA); err != nil {
		return Commit{}, err
	}
	return c, e.mapIdentities(ctx, &c)
}

// mapIdentities maps a commit's emails (author, committer and co-authors) to
// the accounts they belong to.
func (e *env) mapIdentities(ctx context.Context, c *Commit) error {
	var err error
	if c.Author.User, err = e.userOfEmail(ctx, c.Author.Email); err != nil {
		return err
	}
	if c.Committer.User, err = e.userOfEmail(ctx, c.Committer.Email); err != nil {
		return err
	}
	c.CoAuthors = coAuthors(c.Message, c.Author)
	for i := range c.CoAuthors {
		if c.CoAuthors[i].User, err = e.userOfEmail(ctx, c.CoAuthors[i].Email); err != nil {
			return err
		}
	}
	return nil
}

// testMerge reads a pull request's test merge (test_merges), parents base
// then head. A missing one is a bug, as for commit.
func (e *env) testMerge(ctx context.Context, repoID int64, sha string) (Commit, error) {
	type row struct {
		commitScan
		base, head string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		c, err := scanCommit(func(dest ...any) error { return rows.Scan(append(dest, &x.base, &x.head)...) })
		x.commitScan = c
		return x, err
	}, `SELECT c.sha, c.message, c.author_name, c.author_email, c.authored_at, c.committer_name, c.committer_email, c.committed_at,
		2, o.login || '/' || r.name, c.repo_id, c.tree_sha, c.base_sha, c.head_sha
		FROM test_merges c JOIN repos r ON r.id = c.repo_id JOIN actors o ON o.id = r.owner_id WHERE c.repo_id = ? AND c.sha = ?`, repoID, sha)
	if err != nil {
		return Commit{}, err
	}
	if len(rows) == 0 {
		return Commit{}, fmt.Errorf("%w: test merge %s of repository %d", ErrInconsistent, sha, repoID)
	}
	c := rows[0].Commit
	c.ParentSHAs = []string{rows[0].base, rows[0].head}
	return c, e.mapIdentities(ctx, &c)
}

// testMergeBySHA is a pull request's test merge read by its SHA, as
// refs/pull/N/merge's target or a commit read by SHA (card 137), else
// ErrNotFound.
func (e *env) testMergeBySHA(ctx context.Context, repoID int64, sha string) (Commit, error) {
	n, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM test_merges WHERE repo_id = ? AND sha = ?`, repoID, sha)
	if err != nil {
		return Commit{}, err
	}
	if n[0] == 0 {
		return Commit{}, fmt.Errorf("%w: commit %s", ErrNotFound, sha)
	}
	return e.testMerge(ctx, repoID, sha)
}

// commit reads one commit of a repository the viewer can see. A commit that
// isn't there is a bug, as the caller read its SHA from a table that points
// at it.
func (e *env) commit(ctx context.Context, repoID int64, sha string) (Commit, error) {
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (commitScan, error) { return scanCommit(rows.Scan) },
		`SELECT `+commitColumns+` `+commitFrom+` WHERE c.repo_id = ? AND c.sha = ?`, repoID, sha)
	if err != nil {
		return Commit{}, err
	}
	if len(rows) == 0 {
		return Commit{}, fmt.Errorf("%w: commit %s of repository %d", ErrInconsistent, sha, repoID)
	}
	return e.withUsers(ctx, rows[0])
}

// userOfEmail maps a commit's email to the account that owns it: the
// account's noreply address, "<id>+<login>@users.noreply.github.com", which
// is what the twin gives a commit pushed without an identity, or GitHub's own
// for its web-flow account (captured: new-repos 019). Anything else maps to no
// account (believed: GitHub maps any verified email).
func (e *env) userOfEmail(ctx context.Context, email string) (*orgproj.Account, error) {
	if strings.EqualFold(email, orgdomain.WebFlowEmail) {
		return new(orgproj.WebFlow()), nil
	}
	id, login, ok := gitmodel.ParseNoReplyEmail(email)
	if !ok {
		return nil, nil //nolint:nilnil // an email that maps to no account
	}
	a, err := e.account(ctx, id)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // an ID that is no account: the email maps to none
	}
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(a.Login, login) {
		return nil, nil //nolint:nilnil // somebody else's address
	}
	return &a, nil
}

// PullCommit is an entry in a pull request's commit list.
type PullCommit struct {
	PullRef
	Commit Commit
}

// NodeID is the entry's node ID.
func (c PullCommit) NodeID() string { return ids.NodePullRequestCommit(c.RepoID, c.ID, c.Commit.SHA) }

// Commits lists a pull request's commits oldest first (the order the
// projection computed, by topology and then committer date, believed), by
// position.
func (r *Reader) Commits(ctx context.Context, v Viewer, pullID int64, page projection.PageArgs) (projection.Paged[PullCommit], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[PullCommit]{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return projection.Paged[PullCommit]{}, err
	}
	commits, _, err := e.shownTables(ctx, pullID)
	if err != nil {
		return projection.Paged[PullCommit]{}, err
	}
	shas, err := queryAll(ctx, e.db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT sha FROM `+commits+` WHERE pull_id = ? ORDER BY pos`, pullID)
	if err != nil {
		return projection.Paged[PullCommit]{}, err
	}
	paged, err := paginatePositions(shas, page)
	if err != nil {
		return projection.Paged[PullCommit]{}, err
	}
	headRepo, err := e.commitNodeRepo(ctx, pullID)
	if err != nil {
		return projection.Paged[PullCommit]{}, err
	}
	return mapPaged(paged, func(sha string) (PullCommit, error) {
		c, err := e.commit(ctx, ref.RepoID, sha)
		c.NodeRepoID = headRepo
		return PullCommit{PullRef: ref, Commit: c}, err
	})
}

// commitNodeRepo is the repository a pull request's commits take their node
// IDs from, 0 for its own. A fork's commit keeps the fork's node ID in the
// source's list (captured: forks 016, the contents write on the fork, and
// 032, the same node in #11's commits). Once the fork is gone, believed: the
// source's. A private fork, which some who see the pull request can't, keeps
// the source's too (believed: no capture has one, and a node they can't
// resolve would be no node).
func (e *env) commitNodeRepo(ctx context.Context, pullID int64) (int64, error) {
	var headRepo sql.NullInt64
	if err := e.db.QueryRowContext(ctx, `SELECT r.id FROM pulls p JOIN repos r ON r.id = p.head_repo_id WHERE p.id = ? AND p.head_repo_id IS NOT p.repo_id AND r.visibility = 'public'`, pullID).Scan(&headRepo); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("prproj: a pull request's head repository: %w", err)
	}
	return headRepo.Int64, nil
}

// Commit returns a commit of a repository the viewer can read, or ErrNotFound.
func (r *Reader) Commit(ctx context.Context, v Viewer, repoID int64, sha string) (Commit, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Commit{}, err
	}
	if c, ok := memoOf(ctx).commit(commitKey{r.memoKey(v, repoID), sha}); ok {
		return c, nil // PreloadCommits read it
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return Commit{}, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM git_commits WHERE repo_id = ? AND sha = ?`, repoID, sha)
	if err != nil {
		return Commit{}, err
	}
	if rows[0] == 0 {
		return e.testMergeBySHA(ctx, repoID, sha)
	}
	return e.commit(ctx, repoID, sha)
}

// Parents lists a commit's parents by position, first parent first.
func (r *Reader) Parents(ctx context.Context, v Viewer, repoID int64, sha string, page projection.PageArgs) (projection.Paged[Commit], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Commit]{}, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return projection.Paged[Commit]{}, err
	}
	parents, err := queryAll(ctx, e.db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT parent_sha FROM git_parents WHERE repo_id = ? AND sha = ? ORDER BY pos`, repoID, sha)
	if err != nil {
		return projection.Paged[Commit]{}, err
	}
	if len(parents) == 0 { // a test merge (potentialMergeCommit) keeps its own
		tm, err := queryAll(ctx, e.db, func(rows *sql.Rows) ([]string, error) {
			var b, h string
			err := scanErr(rows.Scan(&b, &h))
			return []string{b, h}, err
		}, `SELECT base_sha, head_sha FROM test_merges WHERE repo_id = ? AND sha = ?`, repoID, sha)
		if err != nil {
			return projection.Paged[Commit]{}, err
		}
		if len(tm) == 1 {
			parents = tm[0]
		}
	}
	paged, err := paginatePositions(parents, page)
	if err != nil {
		return projection.Paged[Commit]{}, err
	}
	return mapPaged(paged, func(parent string) (Commit, error) { return e.commit(ctx, repoID, parent) })
}

// Authors lists a commit's authors by position: the git author, then its
// co-authors (Commit.CoAuthors). The commit is one of the repository's, or a
// pull request's test merge (potentialMergeCommit).
func (r *Reader) Authors(ctx context.Context, v Viewer, repoID int64, sha string, page projection.PageArgs) (projection.Paged[GitIdentity], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[GitIdentity]{}, err
	}
	if _, err := e.repo(ctx, repoID); err != nil {
		return projection.Paged[GitIdentity]{}, err
	}
	n, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM git_commits WHERE repo_id = ? AND sha = ?`, repoID, sha)
	if err != nil {
		return projection.Paged[GitIdentity]{}, err
	}
	var c Commit
	if n[0] > 0 {
		c, err = e.commit(ctx, repoID, sha)
	} else {
		c, err = e.testMerge(ctx, repoID, sha)
	}
	if err != nil {
		return projection.Paged[GitIdentity]{}, err
	}
	return paginatePositions(append([]GitIdentity{c.Author}, c.CoAuthors...), page)
}

// IssueComment is a comment in an issue's or a pull request's conversation.
type IssueComment struct {
	IssueRef
	ID                   int64
	Author               orgproj.Account
	AuthorAssociation    Association
	Body                 string
	CreatedAt, UpdatedAt time.Time
	// LastEditedAt is the last edit's time, nil if never edited, and Editor
	// who made it.
	LastEditedAt *time.Time
	Editor       *orgproj.Account
	// Pin is when and by whom the comment was pinned to its issue, nil if it
	// isn't (card 094).
	Pin *CommentPin
	// Minimized is the classifier the comment was hidden behind, "" while it
	// is shown (card 094).
	Minimized prdomain.Classifier
}

// CommentPin is who pinned a comment, and when.
type CommentPin struct {
	At time.Time
	By orgproj.Account
}

// NodeID is the comment's node ID.
func (c IssueComment) NodeID() string { return ids.NodeInRepo(ids.IssueComment, c.RepoID, c.ID) }

// IssueComments lists an issue's comments (by issue ID: a plain issue or a
// pull request's) by ID (observed: cursors are [databaseId]).
func (r *Reader) IssueComments(ctx context.Context, v Viewer, issueID int64, page projection.PageArgs) (projection.Paged[IssueComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[IssueComment]{}, err
	}
	ref, err := e.requireIssue(ctx, issueID)
	if err != nil {
		return projection.Paged[IssueComment]{}, err
	}
	return e.issueComments(ctx, ref, `c.issue_id = ?`, []any{issueID}, page)
}

// IssueCommentByID returns one comment by database ID, or ErrNotFound.
func (r *Reader) IssueCommentByID(ctx context.Context, v Viewer, id int64) (IssueComment, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return IssueComment{}, err
	}
	issues, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var n int64
		return n, scanErr(rows.Scan(&n))
	}, `SELECT issue_id FROM issue_comments WHERE id = ?`, id)
	if err != nil {
		return IssueComment{}, err
	}
	if len(issues) == 0 {
		return IssueComment{}, fmt.Errorf("%w: issue comment %d", ErrNotFound, id)
	}
	ref, err := e.requireIssue(ctx, issues[0])
	if err != nil {
		return IssueComment{}, err
	}
	page, err := e.issueComments(ctx, ref, `c.id = ?`, []any{id}, projection.PageArgs{Size: 1})
	if err != nil {
		return IssueComment{}, err
	}
	if len(page.Items) != 1 {
		return IssueComment{}, fmt.Errorf("%w: issue comment %d is on issue %d but wasn't found there", ErrInconsistent, id, ref.ID)
	}
	return page.Items[0], nil
}

func (e *env) issueComments(ctx context.Context, ref IssueRef, cond string, args []any, page projection.PageArgs) (projection.Paged[IssueComment], error) {
	return e.issueCommentsIn(ctx, commentScope{repoID: ref.RepoID, cond: cond, args: args}, func(int64) (IssueRef, error) { return ref, nil }, CommentQuery{Page: page})
}

// commentScope is which comments a listing reads, all in one repository:
// the condition on comment c (and pull request p for review comments) with
// its arguments, and the pull request of a row (review comments only).
type commentScope struct {
	repoID int64
	cond   string
	args   []any
	ref    func(pullID int64) (PullRef, error)
}

// issueCommentsIn lists the issue comments sc selects; ref is the issue of a
// row, by issue ID.
func (e *env) issueCommentsIn(ctx context.Context, sc commentScope, ref func(issueID int64) (IssueRef, error), q CommentQuery) (projection.Paged[IssueComment], error) {
	type row struct {
		c                IssueComment
		issue, author    int64
		created, updated string
		edited           sql.NullString
		editor, pinnedBy sql.NullInt64
		pinnedAt         sql.NullString
		minimized        sql.NullString
	}
	conds, args := q.where(sc)
	spec := projection.Spec[row]{
		Select: `c.id, c.issue_id, c.author_id, c.body, c.created_at, c.updated_at, c.last_edited_at, c.editor_id, c.pinned_at, c.pinned_by, c.minimized`,
		From:   `FROM issue_comments c`, Where: conds, Args: args,
		ID: commentIDColumn, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var x row
			return x, scanErr(scan(&x.c.ID, &x.issue, &x.author, &x.c.Body, &x.created, &x.updated, &x.edited, &x.editor, &x.pinnedAt, &x.pinnedBy, &x.minimized))
		},
	}
	if err := q.key(&spec.Key, &spec.CheckKey, `c.created_at`, `c.updated_at`); err != nil {
		return projection.Paged[IssueComment]{}, err
	}
	paged, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return projection.Paged[IssueComment]{}, fmt.Errorf("list issue comments: %w", err)
	}
	assoc, err := e.associations(ctx, sc.repoID, authorsOf(paged.Items, func(x row) int64 { return x.author }))
	if err != nil {
		return projection.Paged[IssueComment]{}, err
	}
	return mapPaged(paged, func(x row) (IssueComment, error) {
		c := x.c
		var err error
		if c.IssueRef, err = ref(x.issue); err != nil {
			return IssueComment{}, err
		}
		if c.Author, err = e.account(ctx, x.author); err != nil {
			return IssueComment{}, err
		}
		c.AuthorAssociation = assoc[x.author]
		if c.CreatedAt, c.UpdatedAt, c.LastEditedAt, err = commentTimes(x.created, x.updated, x.edited, c.ID); err != nil {
			return IssueComment{}, err
		}
		if err := e.commentExtras(ctx, &c, x.editor, x.pinnedBy, x.pinnedAt); err != nil {
			return IssueComment{}, err
		}
		c.Minimized = prdomain.Classifier(x.minimized.String)
		return c, nil
	})
}

// commentExtras reads a comment's last editor and its pin.
func (e *env) commentExtras(ctx context.Context, c *IssueComment, editor, pinnedBy sql.NullInt64, pinnedAt sql.NullString) error {
	if editor.Valid {
		a, err := e.account(ctx, editor.Int64)
		if err != nil {
			return err
		}
		c.Editor = &a
	}
	if pinnedAt.Valid && pinnedBy.Valid {
		pin := CommentPin{}
		var err error
		if pin.At, err = parseTime(pinnedAt.String, "pinned_at", c.ID); err != nil {
			return err
		}
		if pin.By, err = e.account(ctx, pinnedBy.Int64); err != nil {
			return err
		}
		c.Pin = &pin
	}
	return nil
}

// commentTimes parses a comment's stored created_at, updated_at and
// last_edited_at.
func commentTimes(created, updated string, edited sql.NullString, id int64) (createdAt, updatedAt time.Time, editedAt *time.Time, err error) {
	if createdAt, err = parseTime(created, "created_at", id); err != nil {
		return createdAt, updatedAt, nil, err
	}
	if updatedAt, err = parseTime(updated, "updated_at", id); err != nil {
		return createdAt, updatedAt, nil, err
	}
	editedAt, err = parseOptionalTime(edited, "last_edited_at", id)
	return createdAt, updatedAt, editedAt, err
}

func authorsOf[T any](items []T, id func(T) int64) []int64 {
	out := make([]int64, 0, len(items))
	for _, it := range items {
		out = append(out, id(it))
	}
	return out
}

// findOne looks up the pull request something (a comment, review, thread or
// review comment, in table) belongs to, checks the viewer can read it, and
// reads the thing with get. A missing or hidden thing is ErrNotFound, and
// the page get returns must hold exactly it.
func findOne[T any](ctx context.Context, r *Reader, v Viewer, table string, id int64, get func(e *env, ref PullRef) (projection.Paged[T], error)) (T, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		var zero T
		return zero, err
	}
	return findOneIn(ctx, e, table, id, get)
}

// findOneIn is findOne in an env.
func findOneIn[T any](ctx context.Context, e *env, table string, id int64, get func(e *env, ref PullRef) (projection.Paged[T], error)) (T, error) {
	var zero T
	pulls, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var n int64
		return n, scanErr(rows.Scan(&n))
	}, `SELECT pull_id FROM `+table+` WHERE id = ?`, id) // table is one of this package's names
	if err != nil {
		return zero, err
	}
	if len(pulls) == 0 {
		return zero, fmt.Errorf("%w: %s %d", ErrNotFound, table, id)
	}
	ref, err := e.requirePull(ctx, pulls[0])
	if err != nil {
		return zero, err
	}
	page, err := get(e, ref)
	if err != nil {
		return zero, err
	}
	if len(page.Items) == 0 && hideable(table) {
		return zero, fmt.Errorf("%w: %s %d: %w", ErrNotFound, table, id, ErrHidden)
	}
	if len(page.Items) != 1 {
		return zero, fmt.Errorf("%w: %s %d is on pull request %d but wasn't found there", ErrInconsistent, table, id, ref.ID)
	}
	return page.Items[0], nil
}

// hideable are the tables whose rows a viewer may not see on a pull request
// they can see: a pending review's, its threads' and its comments'.
func hideable(table string) bool {
	return table == `reviews` || table == `review_threads` || table == `review_comments`
}

// The conditions that a pending review r, or a pending review comment c, is
// the viewer's (its one argument is orgproj.ViewerKey): what makes it
// visible. A submitted review, and a published comment, are visible to all
// who can see the pull request.
const (
	reviewVisible  = `(r.state <> 'pending' OR r.author_id IN (SELECT id FROM actors WHERE login_key = ?))`
	commentVisible = `(c.published_at IS NOT NULL OR c.author_id IN (SELECT id FROM actors WHERE login_key = ?))`
)

// ReviewState is a review's state as GraphQL names it.
type ReviewState string

// Review states served. PENDING is a review_started review until it is
// submitted, which only its author sees.
const (
	ReviewApproved         ReviewState = "APPROVED"
	ReviewChangesRequested ReviewState = "CHANGES_REQUESTED"
	ReviewCommented        ReviewState = "COMMENTED"
	ReviewDismissed        ReviewState = "DISMISSED"
	ReviewPending          ReviewState = "PENDING"
)

// Review is a review of a pull request, including a reply in a thread (a
// one-comment COMMENTED review).
type Review struct {
	PullRef
	ID                int64
	Author            orgproj.Account
	AuthorAssociation Association
	State             ReviewState
	// Body is empty for a review with no text (GraphQL's is non-null).
	Body      string
	CommitSHA string
	// CreatedAt is when it was started, which is also GraphQL's publishedAt
	// (captured 2026-12-02: a review started at :49 and submitted at 04:09:11
	// read publishedAt :49), and SubmittedAt when it was submitted, nil while
	// pending. A review submitted at once has them equal.
	CreatedAt   time.Time
	SubmittedAt *time.Time
	// UpdatedAt starts at CreatedAt and moves at the submission and by the
	// bump rules (a dismissal moves it, captured).
	UpdatedAt time.Time
	// Comments is how many review comments it holds.
	Comments int
	// LastEditedAt and Editor describe the latest body edit.
	LastEditedAt  *time.Time
	Editor        *orgproj.Account
	AuthorCanPush bool
}

// NodeID is the review's node ID.
func (rv Review) NodeID() string { return ids.NodeInRepo(ids.PullRequestReview, rv.RepoID, rv.ID) }

// ReviewQuery filters a pull request's reviews.
type ReviewQuery struct {
	Page projection.PageArgs
	// States keeps those states; empty means all.
	States []ReviewState
	// Author keeps the reviews of the user with the login, if set.
	Author string
}

// reviewState is the SQL condition for a state a client names.
func reviewStateCond(s ReviewState) (string, bool) {
	switch s {
	case ReviewApproved:
		return `(r.state = 'approved' AND r.dismissed = 0)`, true
	case ReviewChangesRequested:
		return `(r.state = 'changes_requested' AND r.dismissed = 0)`, true
	case ReviewCommented:
		return `(r.state = 'commented')`, true
	case ReviewDismissed:
		return `(r.dismissed = 1)`, true
	case ReviewPending:
		return `(r.state = 'pending')`, true // the viewer's own, as reviews filters the rest
	}
	return "", false
}

// reviewUpdatedAt is a review r's updatedAt: a dismissal moves it, once the
// clock reaches the dismissal (a push's reaches its pull requests late, lag.go).
const reviewUpdatedAt = `CASE WHEN r.dismissed_at <= ` + projection.ReadNow + ` THEN max(r.updated_at, r.dismissed_at) ELSE r.updated_at END`

const reviewColumns = `r.id, r.author_id, r.state, r.dismissed, r.body, r.commit_sha, r.created_at, r.submitted_at, ` + reviewUpdatedAt + `,
	(SELECT COUNT(*) FROM review_comments c WHERE c.review_id = r.id), r.last_edited_at, r.editor_id,
	COALESCE((SELECT rp.rank FROM repo_permissions rp JOIN pulls p ON p.repo_id = rp.repo_id WHERE p.id = r.pull_id AND rp.actor_id = r.author_id), 0)`

// Reviews lists a pull request's reviews in the order GitHub does (observed:
// by submission time, then creation time, then ID, with those three in the
// cursor), with the viewer's pending review among them (captured 2026-12-02:
// bravo's own listed it, alpha's didn't), at its creation time (believed:
// one pending review was never listed beside another).
func (r *Reader) Reviews(ctx context.Context, v Viewer, pullID int64, q ReviewQuery) (projection.Paged[Review], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Review]{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return projection.Paged[Review]{}, err
	}
	conds, args := []string{`r.pull_id = ?`}, []any{pullID}
	if len(q.States) > 0 {
		alternatives := make([]string, 0, len(q.States))
		for _, s := range q.States {
			c, ok := reviewStateCond(s)
			if !ok {
				return projection.Paged[Review]{}, fmt.Errorf("%w: review state %q", orgproj.ErrFilter, s)
			}
			alternatives = append(alternatives, c)
		}
		conds = append(conds, strings.Join(alternatives, " OR "))
	}
	if q.Author != "" {
		conds, args = append(conds, `r.author_id IN (SELECT id FROM actors WHERE login_key = ?)`), append(args, strings.ToLower(q.Author))
	}
	return e.reviews(ctx, ref, conds, args, q.Page, false)
}

// LatestQuery chooses a pull request's latest reviews.
type LatestQuery struct {
	Page projection.PageArgs
	// Opinionated keeps each reviewer's latest approval or change request
	// (latestOpinionatedReviews), else each reviewer's latest review of any
	// kind (latestReviews).
	Opinionated bool
	// WritersOnly keeps reviewers with write on the repository.
	WritersOnly bool
}

// LatestReviews lists latestReviews or latestOpinionatedReviews (card 027),
// newest first, as captured in pr-bumps and review-decision (2026-11-29):
//
//   - latestReviews is each reviewer's last review, of any state (a comment
//     after a change request replaces it; a dismissed one reads DISMISSED),
//     leaving out the pull request's author (their reply was never listed;
//     believed: for being the author, not for being a reply);
//   - latestOpinionatedReviews is each reviewer's last approval or change
//     request, and none for a reviewer whose last one was dismissed (an
//     earlier one doesn't stand in);
//   - newest first by submission, then ID: always for the opinionated list;
//     latestReviews once put an older review first (a declared divergence).
func (r *Reader) LatestReviews(ctx context.Context, v Viewer, pullID int64, q LatestQuery) (projection.Paged[Review], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Review]{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return projection.Paged[Review]{}, err
	}
	// A pending review is nobody's latest, its author's included (captured
	// 2026-12-02: bravo's latestReviews was empty beside its pending review).
	conds := []string{`r.pull_id = ?`, `r.author_id <> (SELECT author_id FROM issues WHERE pull_id = r.pull_id)`, `r.state <> 'pending'`}
	args := []any{pullID}
	if q.Opinionated {
		conds = append(conds, `r.id = (SELECT MAX(l.id) FROM reviews l WHERE l.pull_id = r.pull_id AND l.author_id = r.author_id
			AND l.state IN ('approved', 'changes_requested'))`, `r.dismissed = 0`)
	} else {
		conds = append(conds, `r.id = (SELECT MAX(l.id) FROM reviews l WHERE l.pull_id = r.pull_id AND l.author_id = r.author_id AND l.state <> 'pending')`)
	}
	if q.WritersOnly {
		conds = append(conds, `EXISTS (SELECT 1 FROM repo_permissions rp WHERE rp.repo_id = ? AND rp.actor_id = r.author_id AND rp.rank >= ?)`)
		args = append(args, ref.RepoID, orgdomain.Write.Rank())
	}
	return e.reviews(ctx, ref, conds, args, q.Page, true)
}

// ReviewByID returns one review by database ID, or ErrNotFound.
func (r *Reader) ReviewByID(ctx context.Context, v Viewer, id int64) (Review, error) {
	return findOne(ctx, r, v, `reviews`, id, func(e *env, ref PullRef) (projection.Paged[Review], error) {
		return e.reviews(ctx, ref, []string{`r.id = ?`}, []any{id}, projection.PageArgs{Size: 1}, false)
	})
}

func (e *env) reviews(ctx context.Context, ref PullRef, conds []string, args []any, page projection.PageArgs, desc bool) (projection.Paged[Review], error) {
	type row struct {
		rv                         Review
		author                     int64
		state, created, updated    string
		dismissed                  int
		body, edited, submittedRaw sql.NullString
		editor                     sql.NullInt64
		authorRank                 int
	}
	conds, args = append(slices.Clone(conds), reviewVisible), append(slices.Clone(args), orgproj.ViewerKey(e.v))
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[row]{
		Select: reviewColumns, From: `FROM reviews r`, Where: conds, Args: args,
		Key: `coalesce(r.submitted_at, r.created_at)`, Key2: `r.created_at`, ID: `r.id`, CheckKey: isTimestamp, Page: page, Descending: desc,
		Scan: func(scan func(dest ...any) error) (row, error) {
			x := row{rv: Review{PullRef: ref}}
			return x, scanErr(scan(&x.rv.ID, &x.author, &x.state, &x.dismissed, &x.body, &x.rv.CommitSHA, &x.created, &x.submittedRaw, &x.updated, &x.rv.Comments, &x.edited, &x.editor, &x.authorRank))
		},
	})
	if err != nil {
		return projection.Paged[Review]{}, fmt.Errorf("list reviews: %w", err)
	}
	assoc, err := e.associations(ctx, ref.RepoID, authorsOf(paged.Items, func(x row) int64 { return x.author }))
	if err != nil {
		return projection.Paged[Review]{}, err
	}
	return mapPaged(paged, func(x row) (Review, error) {
		rv := x.rv
		var err error
		if rv.Author, err = e.account(ctx, x.author); err != nil {
			return Review{}, err
		}
		rv.AuthorAssociation = assoc[x.author]
		rv.AuthorCanPush = x.authorRank >= orgdomain.Write.Rank()
		if rv.Editor, err = e.optionalAccount(ctx, x.editor); err != nil {
			return Review{}, err
		}
		rv.Body = x.body.String
		rv.State = ReviewState(strings.ToUpper(x.state))
		if x.dismissed != 0 {
			rv.State = ReviewDismissed
		}
		if rv.CreatedAt, err = parseTime(x.created, "created_at", rv.ID); err != nil {
			return Review{}, err
		}
		if rv.SubmittedAt, err = parseOptionalTime(x.submittedRaw, "submitted_at", rv.ID); err != nil {
			return Review{}, err
		}
		if rv.LastEditedAt, err = parseOptionalTime(x.edited, "last_edited_at", rv.ID); err != nil {
			return Review{}, err
		}
		rv.UpdatedAt, err = parseTime(x.updated, "updated_at", rv.ID)
		return rv, err
	})
}

// Thread is a review thread: a root comment and its replies at one place in
// the diff.
type Thread struct {
	PullRef
	// ID is the root comment's database ID.
	ID   int64
	Path string
	// SubjectType is what it is on: "line" (a line or a range) or "file".
	SubjectType prdomain.CommentSubject
	// Side is "LEFT" or "RIGHT". Line and StartLine are where the thread was
	// made, on OriginalCommitSHA.
	Side      string
	Line      int
	StartLine *int
	// StartSide is a range's start's side ("LEFT" or "RIGHT", Side's unless
	// the range is across the sides, card 134), "" for one line.
	StartSide         string
	OriginalCommitSHA string
	IsResolved        bool
	ResolvedBy        *orgproj.Account
	IsOutdated        bool
	// CurrentLine and CurrentStartLine are where it is at the head, nil if
	// outdated. CurrentStartLine is nil for a one-line comment.
	CurrentLine, CurrentStartLine *int
}

// NodeID is the thread's node ID.
func (t Thread) NodeID() string { return ids.NodeInRepo(ids.ReviewThread, t.RepoID, t.ID) }

const threadColumns = `t.id, t.path, t.subject_type, t.side, t.line, t.start_line, COALESCE(t.start_side, ''), t.original_commit_sha, t.is_resolved, t.resolved_by_id,
	t.is_outdated, t.current_line, t.current_start_line`

// rootCreated is a thread's order key: its root comment's creation time.
const rootCreated = `(SELECT c.created_at FROM review_comments c WHERE c.id = t.id)`

// Threads lists a pull request's review threads by the root comment's
// creation time, then ID (observed: cursors are [createdAt, threadID]). A
// thread whose root comment is pending is its author's alone (captured
// 2026-12-02: bravo's reviewThreads held it, alpha's didn't).
func (r *Reader) Threads(ctx context.Context, v Viewer, pullID int64, page projection.PageArgs) (projection.Paged[Thread], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Thread]{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return projection.Paged[Thread]{}, err
	}
	return e.threads(ctx, ref, `t.pull_id = ?`, []any{pullID}, page)
}

// ThreadByID returns one thread by its ID (its root comment's database ID), or
// ErrNotFound.
func (r *Reader) ThreadByID(ctx context.Context, v Viewer, id int64) (Thread, error) {
	return findOne(ctx, r, v, `review_threads`, id, func(e *env, ref PullRef) (projection.Paged[Thread], error) {
		return e.threads(ctx, ref, `t.id = ?`, []any{id}, projection.PageArgs{Size: 1})
	})
}

func (e *env) threads(ctx context.Context, ref PullRef, cond string, args []any, page projection.PageArgs) (projection.Paged[Thread], error) {
	type row struct {
		t                        Thread
		resolved, outdated       int
		resolver                 sql.NullInt64
		start, curLine, curStart sql.NullInt64
	}
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[row]{
		Select: threadColumns, From: `FROM review_threads t`,
		Where: []string{cond, `EXISTS (SELECT 1 FROM review_comments c WHERE c.id = t.id AND ` + commentVisible + `)`},
		Args:  append(slices.Clone(args), orgproj.ViewerKey(e.v)),
		Key:   rootCreated, ID: `t.id`, CheckKey: isTimestamp, Page: page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			x := row{t: Thread{PullRef: ref}}
			return x, scanErr(scan(&x.t.ID, &x.t.Path, &x.t.SubjectType, &x.t.Side, &x.t.Line, &x.start, &x.t.StartSide, &x.t.OriginalCommitSHA,
				&x.resolved, &x.resolver, &x.outdated, &x.curLine, &x.curStart))
		},
	})
	if err != nil {
		return projection.Paged[Thread]{}, fmt.Errorf("list review threads: %w", err)
	}
	return mapPaged(paged, func(x row) (Thread, error) {
		t := x.t
		t.IsResolved, t.IsOutdated = x.resolved != 0, x.outdated != 0
		t.StartLine, t.CurrentLine, t.CurrentStartLine = intOf(x.start), intOf(x.curLine), intOf(x.curStart)
		if x.resolver.Valid {
			a, err := e.account(ctx, x.resolver.Int64)
			if err != nil {
				return Thread{}, err
			}
			t.ResolvedBy = &a
		}
		return t, nil
	})
}

func intOf(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	i := int(n.Int64)
	return &i
}

// ReviewComment is an inline comment, the root of a thread or a reply in it.
type ReviewComment struct {
	PullRef
	ID, ThreadID, ReviewID int64
	Author                 orgproj.Account
	AuthorAssociation      Association
	Body                   string
	// ReplyToID is the thread's root comment for a reply, 0 for the root.
	ReplyToID int64
	Path      string
	// SubjectType is its thread's: "line" or "file". A file-level comment is
	// on line 1 of the RIGHT side, with no diff hunk and at position 1, as
	// GitHub's REST reads it (captured 2026-12-02, review-extras).
	SubjectType prdomain.CommentSubject
	// Side is "LEFT" or "RIGHT". OriginalLine and OriginalStartLine are where
	// the comment was made; Line and StartLine where it is now (nil when
	// outdated; StartLine is nil for a one-line comment).
	Side string
	// StartSide is a range's start's side, "" for one line (Thread's).
	StartSide                    string
	OriginalLine                 int
	OriginalStartLine, Line      *int
	StartLine                    *int
	Outdated                     bool
	OriginalCommitSHA, CommitSHA string
	CreatedAt, UpdatedAt         time.Time
	// PublishedAt is its review's submission, nil while that is pending.
	PublishedAt *time.Time
	// LastEditedAt and Editor describe the latest edit.
	LastEditedAt *time.Time
	Editor       *orgproj.Account
	// DiffHunk, Position and OriginalPosition come from the diff (read_place.go).
	DiffHunk         string
	Position         int
	OriginalPosition int
}

// NodeID is the comment's node ID.
func (c ReviewComment) NodeID() string { return ids.NodeInRepo(ids.ReviewComment, c.RepoID, c.ID) }

// ThreadComments lists the comments of a review thread by creation time, then
// ID (observed: cursors are [createdAt, databaseId]).
func (r *Reader) ThreadComments(ctx context.Context, v Viewer, threadID int64, page projection.PageArgs) (projection.Paged[ReviewComment], error) {
	return r.reviewComments(ctx, v, `review_threads`, threadID, `c.thread_id = ?`, page)
}

// ReviewComments lists the comments of a review, in the same order.
func (r *Reader) ReviewComments(ctx context.Context, v Viewer, reviewID int64, page projection.PageArgs) (projection.Paged[ReviewComment], error) {
	return r.reviewComments(ctx, v, `reviews`, reviewID, `c.review_id = ?`, page)
}

// ReviewCommentByID returns one review comment by database ID, or ErrNotFound.
// With a Memo in ctx (WithMemo), a comment read again in the same state is
// the one read before.
func (r *Reader) ReviewCommentByID(ctx context.Context, v Viewer, id int64) (ReviewComment, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return ReviewComment{}, err
	}
	m, key := memoOf(ctx), r.memoKey(v, id)
	if c, ok := m.reviewComment(key); ok {
		return c, nil
	}
	c, err := findOneIn(ctx, e, `review_comments`, id, func(e *env, ref PullRef) (projection.Paged[ReviewComment], error) {
		return e.reviewComments(ctx, ref, `c.id = ?`, []any{id}, projection.PageArgs{Size: 1})
	})
	if err == nil {
		m.keepReviewComment(key, c)
	}
	return c, err
}

func (r *Reader) reviewComments(ctx context.Context, v Viewer, table string, id int64, cond string, page projection.PageArgs) (projection.Paged[ReviewComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[ReviewComment]{}, err
	}
	pulls, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var n int64
		return n, scanErr(rows.Scan(&n))
	}, `SELECT pull_id FROM `+table+` WHERE id = ?`, id) // table is one of this package's names
	if err != nil {
		return projection.Paged[ReviewComment]{}, err
	}
	if len(pulls) == 0 {
		return projection.Paged[ReviewComment]{}, fmt.Errorf("%w: %s %d", ErrNotFound, table, id)
	}
	ref, err := e.requirePull(ctx, pulls[0])
	if err != nil {
		return projection.Paged[ReviewComment]{}, err
	}
	return e.reviewComments(ctx, ref, cond, []any{id}, page)
}

// reviewComments reads comments of a thread, a review or one by ID: the
// viewer's pending ones among them (captured 2026-12-02: bravo's
// reviews/{id}/comments and reviewThreads held its pending comment).
func (e *env) reviewComments(ctx context.Context, ref PullRef, cond string, args []any, page projection.PageArgs) (projection.Paged[ReviewComment], error) {
	return e.reviewCommentsIn(ctx, commentScope{
		repoID: ref.RepoID, cond: `c.pull_id = ? AND ` + cond + ` AND ` + commentVisible,
		args: append(append([]any{ref.ID}, args...), orgproj.ViewerKey(e.v)),
		ref:  func(int64) (PullRef, error) { return ref, nil },
	}, CommentQuery{Page: page, byCreated: true})
}

func (e *env) reviewCommentsIn(ctx context.Context, sc commentScope, q CommentQuery) (projection.Paged[ReviewComment], error) {
	type row struct {
		c                        ReviewComment
		pull, author             int64
		replyTo, editor          sql.NullInt64
		created, updated         string
		edited, published        sql.NullString
		start, curLine, curStart sql.NullInt64
		outdated                 int
		mergeBase, head          sql.NullString
		originalMergeBase        sql.NullString
	}
	conds, args := q.where(sc)
	spec := projection.Spec[row]{
		Select: `c.id, c.pull_id, c.thread_id, c.review_id, c.author_id, c.reply_to_id, c.body, c.created_at, c.updated_at,
			t.path, t.subject_type, t.side, t.line, t.start_line, COALESCE(t.start_side, ''), t.original_commit_sha, t.is_outdated, t.current_line, t.current_start_line,
			p.merge_base_sha, p.head_sha, c.last_edited_at, c.published_at, c.editor_id, t.original_merge_base_sha`,
		From:  `FROM review_comments c JOIN review_threads t ON t.id = c.thread_id JOIN pulls p ON p.id = c.pull_id`,
		Where: conds, Args: args, ID: commentIDColumn, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var x row
			err := scan(&x.c.ID, &x.pull, &x.c.ThreadID, &x.c.ReviewID, &x.author, &x.replyTo, &x.c.Body, &x.created, &x.updated,
				&x.c.Path, &x.c.SubjectType, &x.c.Side, &x.c.OriginalLine, &x.start, &x.c.StartSide, &x.c.OriginalCommitSHA, &x.outdated, &x.curLine, &x.curStart, &x.mergeBase, &x.head, &x.edited, &x.published, &x.editor, &x.originalMergeBase)
			return x, scanErr(err)
		},
	}
	// GraphQL's order and cursors are [createdAt, databaseId] (observed).
	if err := q.key(&spec.Key, &spec.CheckKey, `c.created_at`, `c.updated_at`); err != nil {
		return projection.Paged[ReviewComment]{}, err
	}
	paged, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return projection.Paged[ReviewComment]{}, fmt.Errorf("list review comments: %w", err)
	}
	assoc, err := e.associations(ctx, sc.repoID, authorsOf(paged.Items, func(x row) int64 { return x.author }))
	if err != nil {
		return projection.Paged[ReviewComment]{}, err
	}
	return mapPaged(paged, func(x row) (ReviewComment, error) {
		c := x.c
		var err error
		if c.PullRef, err = sc.ref(x.pull); err != nil {
			return ReviewComment{}, err
		}
		if c.Author, err = e.account(ctx, x.author); err != nil {
			return ReviewComment{}, err
		}
		c.AuthorAssociation = assoc[x.author]
		c.Outdated = x.outdated != 0
		c.OriginalStartLine = intOf(x.start)
		c.Line = intOf(x.curLine)
		// A one-line comment has no start line of its own, but the thread
		// reports one equal to its line (observed: docs/domain-pull-requests.md
		// "Review threads and comments"), which Thread does; the comment's is
		// the range's start, if any.
		c.StartLine = intOf(x.curStart)
		c.ReplyToID = x.replyTo.Int64
		c.CommitSHA = x.head.String
		if c.Outdated {
			c.CommitSHA = c.OriginalCommitSHA
		}
		if err = e.reviewCommentMetadata(ctx, &c, x.created, x.updated, x.edited, x.published, x.editor); err != nil {
			return ReviewComment{}, err
		}
		return c, e.place(ctx, &c, x.originalMergeBase.String, x.mergeBase.String, x.head.String)
	})
}

// reviewCommentMetadata reads the editor and parses the stored times.
func (e *env) reviewCommentMetadata(ctx context.Context, c *ReviewComment, created, updated string, edited, published sql.NullString, editor sql.NullInt64) error {
	var err error
	if c.Editor, err = e.optionalAccount(ctx, editor); err != nil {
		return err
	}
	if c.CreatedAt, c.UpdatedAt, c.LastEditedAt, err = commentTimes(created, updated, edited, c.ID); err != nil {
		return err
	}
	c.PublishedAt, err = parseOptionalTime(published, "published_at", c.ID)
	return err
}

// Reaction is one actor's emoji on an issue or pull request, a comment, or
// a review.
type Reaction struct {
	IssueRef
	ID      int64
	Subject prdomain.Subject
	// SubjectID is the database ID of the comment or review, 0 for the issue
	// itself.
	SubjectID int64
	User      orgproj.Account
	Content   prdomain.Content
	CreatedAt time.Time
}

// NodeID is the reaction's node ID: [subject, repository, subject ID, ID].
// On a pull request the subject ID is the pull's (observed); on a plain
// issue, the issue's (believed: no capture reads one).
func (rc Reaction) NodeID() string {
	var on ids.ReactionSubject
	switch rc.Subject {
	case prdomain.OnIssue:
		on = ids.OnPullRequest
	case prdomain.OnIssueComment:
		on = ids.OnIssueComment
	case prdomain.OnReview:
		on = ids.OnReview
	case prdomain.OnReviewComment:
		on = ids.OnReviewComment
	case prdomain.OnCommitComment:
		on = ids.OnCommitComment
	case prdomain.OnRelease:
		on = ids.OnRelease
	}
	subject := rc.SubjectID
	if rc.Subject == prdomain.OnIssue {
		subject = rc.IssueRef.ID
		if rc.PullID != 0 {
			subject = rc.PullID
		}
	}
	return ids.NodeReaction(on, rc.RepoID, subject, rc.ID)
}

// ReactionQuery filters and orders the reactions on one thing.
type ReactionQuery struct {
	Page projection.PageArgs
	// Content keeps one emoji, if set.
	Content    prdomain.Content
	Descending bool
}

// Reactions lists the reactions on an issue or pull request (by issue ID,
// subjectID 0) or on a comment or review of it, by ID (observed: cursors are
// [databaseId]).
func (r *Reader) Reactions(ctx context.Context, v Viewer, issueID int64, subject prdomain.Subject, subjectID int64, q ReactionQuery) (projection.Paged[Reaction], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Reaction]{}, err
	}
	on, err := e.reactedTo(ctx, issueID, subject, subjectID)
	if err != nil {
		return projection.Paged[Reaction]{}, err
	}
	ref := on.ref
	conds, args := on.where("x."), on.args
	if q.Content != "" {
		conds, args = append(conds, `x.content = ?`), append(args, string(q.Content))
	}
	type row struct {
		rc      Reaction
		user    int64
		created string
	}
	paged, err := projection.Paginate(ctx, e.db, projection.Spec[row]{
		Select: `x.id, x.user_id, x.content, x.created_at`, From: `FROM ` + on.table + ` x`, Where: conds, Args: args,
		ID: `x.id`, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			x := row{rc: Reaction{IssueRef: ref, Subject: subject, SubjectID: subjectID}}
			var content string
			err := scan(&x.rc.ID, &x.user, &content, &x.created)
			x.rc.Content = prdomain.Content(content)
			return x, scanErr(err)
		},
	})
	if err != nil {
		return projection.Paged[Reaction]{}, fmt.Errorf("list reactions: %w", err)
	}
	return mapPaged(paged, func(x row) (Reaction, error) {
		rc := x.rc
		var err error
		if rc.User, err = e.account(ctx, x.user); err != nil {
			return Reaction{}, err
		}
		rc.CreatedAt, err = parseTime(x.created, "created_at", rc.ID)
		return rc, err
	})
}

// ReactionGroup is the reactions of one emoji on one thing.
type ReactionGroup struct {
	Content prdomain.Content
	// Count is how many actors reacted; CreatedAt is the first reaction's
	// time, nil when none (observed on cli/cli#9208: the group's time is the
	// earliest reaction's).
	Count     int
	CreatedAt *time.Time
	// ViewerHasReacted is whether the viewer is one of the group's actors.
	ViewerHasReacted bool
}

// ReactionContents are the eight emoji in GitHub's order (observed: a pull
// request lists all eight groups, empty ones included).
func ReactionContents() []prdomain.Content {
	return []prdomain.Content{
		prdomain.ThumbsUp, prdomain.ThumbsDown, prdomain.Laugh, prdomain.Hooray,
		prdomain.Confused, prdomain.Heart, prdomain.Rocket, prdomain.Eyes,
	}
}

// ReactionGroups returns all eight groups for an issue or pull request (by
// issue ID, subjectID 0) or one of its comments or reviews.
func (r *Reader) ReactionGroups(ctx context.Context, v Viewer, issueID int64, subject prdomain.Subject, subjectID int64) ([]ReactionGroup, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	on, err := e.reactedTo(ctx, issueID, subject, subjectID)
	if err != nil {
		return nil, err
	}
	type row struct {
		content string
		n       int
		first   string
		viewer  bool
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.content, &x.n, &x.first, &x.viewer))
	}, `SELECT content, COUNT(*), MIN(created_at), COALESCE(MAX(user_id = (SELECT id FROM actors WHERE login_key = ?)), 0)
		FROM `+on.table+` WHERE `+strings.Join(on.where(""), " AND ")+` GROUP BY content`,
		append([]any{key(string(v))}, on.args...)...)
	if err != nil {
		return nil, err
	}
	byContent := map[string]row{}
	for _, x := range rows {
		byContent[x.content] = x
	}
	groups := make([]ReactionGroup, 0, len(ReactionContents()))
	for _, c := range ReactionContents() {
		g := ReactionGroup{Content: c}
		if x, ok := byContent[string(c)]; ok {
			g.Count, g.ViewerHasReacted = x.n, x.viewer
			t, err := parseTime(x.first, "created_at", issueID)
			if err != nil {
				return nil, err
			}
			g.CreatedAt = &t
		}
		groups = append(groups, g)
	}
	return groups, nil
}

// ViewerReacted says whether the viewer has any reaction on the issue or
// pull request (subjectID 0) or the comment or review of it (card 096:
// GraphQL's ReactionConnection.viewerHasReacted, which is any emoji).
func (r *Reader) ViewerReacted(ctx context.Context, v Viewer, issueID int64, subject prdomain.Subject, subjectID int64) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	on, err := e.reactedTo(ctx, issueID, subject, subjectID)
	if err != nil {
		return false, err
	}
	got, err := queryAll(ctx, e.db, func(rows *sql.Rows) (bool, error) {
		var b bool
		return b, scanErr(rows.Scan(&b))
	}, `SELECT EXISTS (SELECT 1 FROM `+on.table+` WHERE `+strings.Join(on.where(""), " AND ")+`
		AND user_id = (SELECT id FROM actors WHERE login_key = ?))`, append(slices.Clone(on.args), key(string(v)))...)
	if err != nil {
		return false, err
	}
	return got[0], nil
}

// ReactionByID is a reaction by its database ID, on an issue the viewer can
// see: ErrNotFound for one that isn't there or that they can't see (card
// 096: REST's delete names a reaction by ID).
func (r *Reader) ReactionByID(ctx context.Context, v Viewer, id int64) (Reaction, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Reaction{}, err
	}
	type row struct {
		issue, subjectID, user int64
		subject, content       string
		created                string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.issue, &x.subject, &x.subjectID, &x.user, &x.content, &x.created))
	}, `SELECT issue_id, subject, subject_id, user_id, content, created_at FROM reactions WHERE id = ?`, id)
	if err != nil {
		return Reaction{}, err
	}
	if len(rows) == 0 {
		return e.commitCommentReaction(ctx, id)
	}
	x := rows[0]
	ref, err := e.requireIssue(ctx, x.issue)
	if err != nil {
		return Reaction{}, err
	}
	rc := Reaction{IssueRef: ref, ID: id, Subject: prdomain.Subject(x.subject), SubjectID: x.subjectID, Content: prdomain.Content(x.content)}
	if rc.User, err = e.account(ctx, x.user); err != nil {
		return Reaction{}, err
	}
	rc.CreatedAt, err = parseTime(x.created, "created_at", id)
	return rc, err
}
