package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Reads of stars and watching (card 069), for REST's activity/starring and
// activity/watching and GraphQL's stargazers, starredRepositories, watchers
// and watching. Who may see a repository is decided as everywhere else
// (repoVisible); a star or subscription on a repository the viewer can't see
// is never shown. Every star counts, whoever made it (believed: GitHub's
// count is the repository's, not the viewer's).

// Stargazer is a user who starred a repository, and when.
type Stargazer struct {
	Account
	StarredAt time.Time
}

// StarredRepo is a repository a user starred, and when.
type StarredRepo struct {
	Repo
	StarredAt time.Time
}

// Subscription is a user's subscription to a repository: watching or
// ignoring it, since CreatedAt.
type Subscription struct {
	State     orgdomain.Subscription
	CreatedAt time.Time
}

// StarSort is a list of stars' order.
type StarSort string

// Star orders. StarSortID is the order of the stars themselves (when they
// were made, by ID, so same-second stars keep their order); its cursors hold
// the ID alone, as GraphQL's default orders do. StarSortStarred is the same
// order keyed by starred_at (REST's sort=created, GraphQL's STARRED_AT), and
// StarSortPushed orders starred repositories by when they were last pushed
// to (REST's sort=updated, as its description says). believed: ties break by
// the star's ID in the sort's direction.
const (
	StarSortID      StarSort = "id"
	StarSortStarred StarSort = "created"
	StarSortPushed  StarSort = "updated"
)

// StarQuery is one page of a list of stars.
type StarQuery struct {
	Sort       StarSort
	Descending bool
	Page       projection.PageArgs
}

func (q StarQuery) key() (expr string, ok bool) {
	switch q.Sort {
	case StarSortID, "":
		return "", true
	case StarSortStarred:
		return "s.starred_at", true
	case StarSortPushed:
		return "COALESCE(" + repoPushedAt + ", '')", true
	}
	return "", false
}

// starID is a star's (or a subscription's) ID in the reads below.
const starID = "s.id"

// StarCounts is a repository's stargazers and watchers (GitHub's
// subscribers: users subscribed to it, not those ignoring it), every one
// whether or not the viewer can see who they are.
func (r *Reader) StarCounts(ctx context.Context, repoID int64) (stars, subscribers int, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("read star counts: %w", err)
	}
	type counts struct{ stars, subscribers int }
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (counts, error) {
		var c counts
		return c, scanErr(rows.Scan(&c.stars, &c.subscribers))
	}, `SELECT (SELECT count(*) FROM stars WHERE repo_id = ?),
		(SELECT count(*) FROM subscriptions WHERE repo_id = ? AND state = 'subscribed')`, repoID, repoID)
	if err != nil {
		return 0, 0, err
	}
	return rows[0].stars, rows[0].subscribers, nil
}

// IndexedStars is the repository's star count as the search index has it at
// the clock's now (runStarIndex): the count search's stars: qualifier and
// sort=stars read, which trails a star by search_delay.
func (r *Reader) IndexedStars(ctx context.Context, repoID int64) (int, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("read indexed stars: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COALESCE((SELECT stars FROM star_index WHERE repo_id = ? AND indexed_at <= `+projection.ReadNow+`
		ORDER BY seq DESC LIMIT 1), 0)`, repoID)
	if err != nil {
		return 0, err
	}
	return rows[0], nil
}

// StarDates is when each of a repository's stars was made, oldest first.
func (r *Reader) StarDates(ctx context.Context, repoID int64) ([]time.Time, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read star dates: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (time.Time, error) {
		var at string
		if err := rows.Scan(&at); err != nil {
			return time.Time{}, scanErr(err)
		}
		return parseTime(at, repoID, "starred_at")
	}, `SELECT starred_at FROM stars WHERE repo_id = ? ORDER BY id`, repoID)
}

// Stargazers lists the users who starred the repository "owner/name", or
// ErrNotFound if the viewer can't read it. StarSortPushed isn't an order of
// users.
func (r *Reader) Stargazers(ctx context.Context, v Viewer, fullName string, q StarQuery) (projection.Paged[Stargazer], error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return projection.Paged[Stargazer]{}, err
	}
	keyExpr, ok := q.key()
	if !ok || q.Sort == StarSortPushed {
		return projection.Paged[Stargazer]{}, fmt.Errorf("%w: %q", ErrSort, q.Sort)
	}
	spec := projection.Spec[Stargazer]{
		Select: accountColumns + `, s.starred_at`, From: `FROM stars s JOIN actors a ON a.id = s.user_id`,
		Where: []string{`s.repo_id = ?`}, Args: []any{repo.ID},
		Key: keyExpr, ID: starID, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (Stargazer, error) {
			var at string
			a, err := scanAccount(scan, &at)
			if err != nil {
				return Stargazer{}, err
			}
			t, err := parseTime(at, repo.ID, "starred_at")
			return Stargazer{Account: a, StarredAt: t}, err
		},
	}
	if keyExpr != "" {
		spec.CheckKey = timeKey(false)
	}
	return paginateStars(ctx, r, spec)
}

// StarredRepos lists the repositories the user starred that the viewer can
// see, or ErrNotFound if there is no such user. ownedByViewer keeps the
// viewer's own (GraphQL's ownedByViewer).
func (r *Reader) StarredRepos(ctx context.Context, v Viewer, user string, ownedByViewer bool, q StarQuery) (projection.Paged[StarredRepo], error) {
	if _, err := r.User(ctx, user); err != nil {
		return projection.Paged[StarredRepo]{}, err
	}
	keyExpr, ok := q.key()
	if !ok {
		return projection.Paged[StarredRepo]{}, fmt.Errorf("%w: %q", ErrSort, q.Sort)
	}
	conds := []string{repoVisible, `s.user_id = ` + userIDOf}
	args := []any{AccessKey(ctx, v), key(user)} // the viewer is bound in repoFrom
	if ownedByViewer {
		conds, args = append(conds, `o.login_key = ?`), append(args, key(string(v)))
	}
	spec := projection.Spec[StarredRepo]{
		Select: repoColumns + `, s.starred_at`, From: strings.TrimSpace(repoFrom) + ` JOIN stars s ON s.repo_id = r.id`,
		Where: conds, Args: args,
		Key: keyExpr, ID: starID, Descending: q.Descending, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (StarredRepo, error) {
			var at string
			repo, err := scanRepo(func(dest ...any) error { return scan(append(dest, &at)...) })
			if err != nil {
				return StarredRepo{}, err
			}
			t, err := parseTime(at, repo.ID, "starred_at")
			return StarredRepo{Repo: repo, StarredAt: t}, err
		},
	}
	if keyExpr != "" {
		spec.CheckKey = timeKey(q.Sort == StarSortPushed)
	}
	return paginateStars(ctx, r, spec)
}

func paginateStars[T any](ctx context.Context, r *Reader, spec projection.Spec[T]) (projection.Paged[T], error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[T]{}, fmt.Errorf("read stars: %w", err)
	}
	page, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[T]{}, fmt.Errorf("list stars: %w", err)
	}
	return page, nil
}

// HasStarred is whether the viewer starred the repository "owner/name", or
// ErrNotFound if the viewer can't read it. An anonymous viewer has starred
// nothing.
func (r *Reader) HasStarred(ctx context.Context, v Viewer, fullName string) (bool, error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return false, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read star: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (bool, error) {
		var n int
		return n > 0, scanErr(rows.Scan(&n))
	}, `SELECT count(*) FROM stars WHERE repo_id = ? AND user_id = `+userIDOf, repo.ID, key(string(v)))
	if err != nil {
		return false, err
	}
	return rows[0], nil
}

// ViewerSubscription is the viewer's subscription to the repository
// "owner/name": nil if they neither watch nor ignore it, ErrNotFound if they
// can't read it.
func (r *Reader) ViewerSubscription(ctx context.Context, v Viewer, fullName string) (*Subscription, error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return nil, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read subscription: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (Subscription, error) {
		var state, at string
		if err := rows.Scan(&state, &at); err != nil {
			return Subscription{}, scanErr(err)
		}
		t, err := parseTime(at, repo.ID, "subscription created_at")
		return Subscription{State: orgdomain.Subscription(state), CreatedAt: t}, err
	}, `SELECT state, created_at FROM subscriptions WHERE repo_id = ? AND user_id = `+userIDOf, repo.ID, key(string(v)))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// Watchers lists the users watching (subscribed to) the repository
// "owner/name", in the order they subscribed, or ErrNotFound if the viewer
// can't read it. A user ignoring it isn't one.
func (r *Reader) Watchers(ctx context.Context, v Viewer, fullName string, page projection.PageArgs) (projection.Paged[Account], error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return projection.Paged[Account]{}, err
	}
	return paginateStars(ctx, r, projection.Spec[Account]{
		Select: accountColumns, From: `FROM subscriptions s JOIN actors a ON a.id = s.user_id`,
		Where: []string{`s.repo_id = ?`, `s.state = 'subscribed'`}, Args: []any{repo.ID},
		ID: starID, Page: page,
		Scan: func(scan func(dest ...any) error) (Account, error) { return scanAccount(scan) },
	})
}

// WatchedRepos lists the repositories the user watches (is subscribed to)
// that the viewer can see, in q's order, or ErrNotFound if there is no such
// user.
func (r *Reader) WatchedRepos(ctx context.Context, v Viewer, user string, q RepoQuery) (projection.Paged[Repo], error) {
	if _, err := r.User(ctx, user); err != nil {
		return projection.Paged[Repo]{}, err
	}
	return r.listRepos(ctx, v, q, []string{`EXISTS (SELECT 1 FROM subscriptions s
		WHERE s.repo_id = r.id AND s.state = 'subscribed' AND s.user_id = ` + userIDOf + `)`}, []any{key(user)})
}
