package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Stars and watching (card 069, docs/rest-organisation.md): activity/starring
// and activity/watching's reads. What was captured (org-users, 2026-12-03,
// both versions, as admin, alpha, bravo and charlie on sandbox-a and
// private-sandbox): every list empty, every count 0, the subscription and
// the starred check 404, a repository the viewer can't read 404 on all but
// the public one's count and history, and a user's watched list a 204. The
// rest (a non-empty list, its order, the star media type, a subscription's
// body) is from GitHub's description, believed.

// starredJSON writes a list in the star media type past the encoder, with
// the page's Link.
func (x *exchange) starredJSON(items []*obj, link string) error {
	body, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	x.text = &textBody{contentType: jsonContentType, body: string(body), link: link}
	return errTextBody
}

// ascending is a list's direction=asc.
const ascending = "asc"

// repoWord is GitHub's word "repo" wherever it is one: the key of a
// repository inside another object (a starred repository in the star media
// type, a pull request's head and base), the classic scope and the octicon.
const repoWord = "repo"

// starOrder reads sort and direction of a user's starred repositories:
// created (when starred, the default) or updated (when the repository was
// last pushed to), descending unless asc. believed: any other value is the
// default, as on GitHub's other lists.
func starOrder(sort, direction string) orgproj.StarQuery {
	q := orgproj.StarQuery{Sort: orgproj.StarSortStarred, Descending: direction != ascending}
	if sort == "updated" {
		q.Sort = orgproj.StarSortPushed
	}
	return q
}

// ActivityListStargazersForRepo is GET /repos/{owner}/{repo}/stargazers: the
// users who starred it, oldest star first (believed: GitHub's docs show no
// order; its own UI lists the oldest first), to anyone who can read it.
func (s *service) ActivityListStargazersForRepo(ctx context.Context, params oas.ActivityListStargazersForRepoParams) (oas.ActivityListStargazersForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.Stargazers(ctx, v, r.FullName(), orgproj.StarQuery{Sort: orgproj.StarSortID, Page: p.args()})
	if err != nil {
		return nil, fmt.Errorf("stargazers: %w", err)
	}
	link := x.link(fmt.Sprintf("/repositories/%d/stargazers", r.ID), p, page.Total)
	if x.media == mediaStar {
		items := make([]*obj, len(page.Items))
		for i, sg := range page.Items {
			items[i] = newObj().set("starred_at", timestamp(sg.StarredAt)).set("user", x.simpleUser(sg.Actor))
		}
		return nil, x.starredJSON(items, link)
	}
	accounts := make([]orgproj.Account, len(page.Items))
	for i, sg := range page.Items {
		accounts[i] = sg.Account
	}
	users, err := x.simpleUsers(accounts)
	if err != nil {
		return nil, err
	}
	return &oas.ActivityListStargazersForRepoOKHeaders{Link: optLink(link), Response: users}, nil
}

// ActivityGetStargazerCountForRepo is GET
// /repos/{owner}/{repo}/stargazers/count: every star, whoever made it.
func (s *service) ActivityGetStargazerCountForRepo(ctx context.Context, params oas.ActivityGetStargazerCountForRepoParams) (oas.ActivityGetStargazerCountForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	stars, _, err := s.reader.StarCounts(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("stargazer count: %w", err)
	}
	return &oas.ActivityGetStargazerCountForRepoOK{Count: stars}, nil
}

// Star history pages: at most 30 weeks a page and 100 pages (GitHub's
// description).
const (
	historyPerPage  = 30
	historyMaxPages = 100
	week            = 7 * 24 * time.Hour
)

// ActivityGetStargazerHistoryForRepo is GET
// /repos/{owner}/{repo}/stargazers/history: the stars made in each week,
// from the week of the clock's now back to the week the repository was
// created, newest first, each with its count per day from Sunday. Weeks
// start on Sunday at 00:00 UTC (captured: org-users, sandbox-a created on
// Saturday 2026-11-28 and read on Thursday 2026-12-03 gave the weeks of
// 2026-11-29 and 2026-11-22, all zero; GitHub's description says the
// boundaries "are not guaranteed to align with UTC"). A page past the 100th
// is not implemented: GitHub's description caps the page there, and what it
// answers past it wasn't observed.
func (s *service) ActivityGetStargazerHistoryForRepo(ctx context.Context, params oas.ActivityGetStargazerHistoryForRepoParams) (oas.ActivityGetStargazerHistoryForRepoRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	p.perPage = min(p.perPage, historyPerPage)
	if p.page > historyMaxPages {
		return nil, x.notImplemented(fmt.Sprintf("a page of the star history past %d", historyMaxPages))
	}
	dates, err := s.reader.StarDates(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("star history: %w", err)
	}
	newest, oldest := weekOf(s.clock.Now()), weekOf(r.CreatedAt)
	weeks := int(newest.Sub(oldest)/week) + 1
	from := min(int64(weeks), (p.page-1)*p.perPage)
	to := min(int64(weeks), from+p.perPage)
	out := make([]oas.StargazerHistory, 0, to-from)
	for i := from; i < to; i++ {
		start := newest.Add(-time.Duration(i) * week)
		h := oas.StargazerHistory{Week: int(start.Unix()), Days: make([]int, 7)}
		for _, d := range dates {
			if !d.Before(start) && d.Before(start.Add(week)) {
				h.Days[int(d.Sub(start)/(24*time.Hour))]++
				h.Total++
			}
		}
		out = append(out, h)
	}
	link := x.link(fmt.Sprintf("/repositories/%d/stargazers/history", r.ID), p, weeks)
	return &oas.ActivityGetStargazerHistoryForRepoOKHeaders{Link: optLink(link), Response: out}, nil
}

// weekOf is the start of t's week: the Sunday before, at 00:00 UTC.
func weekOf(t time.Time) time.Time {
	t = t.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return day.AddDate(0, 0, -int(day.Weekday()))
}

// starredRepos answers a page of a user's starred repositories: as
// repository, or in the star media type as {starred_at, repo}.
func (s *service) starredRepos(ctx context.Context, x *exchange, v auth.Viewer, page []orgproj.StarredRepo, link string) ([]oas.Repository, error) {
	objs := make([]*obj, len(page))
	for i, sr := range page {
		o, err := s.repoObj(ctx, x, v, sr.Repo)
		if err != nil {
			return nil, err
		}
		objs[i] = o
		if x.media == mediaStar {
			objs[i] = newObj().set("starred_at", timestamp(sr.StarredAt)).set(repoWord, o)
		}
	}
	if x.media == mediaStar {
		return nil, x.starredJSON(objs, link)
	}
	return decodeAll[oas.Repository](objs)
}

// ActivityListReposStarredByAuthenticatedUser is GET /user/starred: the
// viewer's starred repositories that they can still read. 401 to an
// anonymous caller (believed: not captured anonymously), the integration
// 403 to an App's bot.
func (s *service) ActivityListReposStarredByAuthenticatedUser(ctx context.Context, params oas.ActivityListReposStarredByAuthenticatedUserParams) (oas.ActivityListReposStarredByAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	me, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	items, link, err := s.listStarred(ctx, x, v, me, "/user/starred", params.Sort.Value, params.Direction.Value, params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	return &oas.ActivityListReposStarredByAuthenticatedUserOKHeaders{Link: optLink(link), Response: items}, nil
}

// ActivityListReposStarredByUser is GET /users/{username}/starred: the
// user's starred repositories the viewer can read, to anyone. Its Link is
// /user/{id}/starred (believed, as /users/{u}/repos is /user/{id}/repos).
func (s *service) ActivityListReposStarredByUser(ctx context.Context, params oas.ActivityListReposStarredByUserParams) (*oas.ActivityListReposStarredByUserOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	u, err := s.reader.User(ctx, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("user: %w", err)
	}
	items, link, err := s.listStarred(ctx, x, v, u, fmt.Sprintf("/user/%d/starred", u.ID), params.Sort.Value, params.Direction.Value, params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	return &oas.ActivityListReposStarredByUserOKHeaders{Link: optLink(link), Response: items}, nil
}

func (s *service) listStarred(ctx context.Context, x *exchange, v auth.Viewer, u orgproj.Account, path, sort, direction, perPage, pageNo string) ([]oas.Repository, string, error) {
	p, err := x.paginate(perPage, pageNo)
	if err != nil {
		return nil, "", err
	}
	q := starOrder(sort, direction)
	q.Page = p.args()
	page, err := s.reader.StarredRepos(ctx, v, u.Login, false, q)
	if err != nil {
		return nil, "", fmt.Errorf("starred repositories: %w", err)
	}
	link := x.link(path, p, page.Total)
	items, err := s.starredRepos(ctx, x, v, page.Items, link)
	return items, link, err
}

// ActivityCheckRepoIsStarredByAuthenticatedUser is GET
// /user/starred/{owner}/{repo}: 204 if the viewer starred it, 404 if not
// (captured: org-users, every persona, with the operation's documentation
// URL) or if they can't read it (believed: the same 404).
func (s *service) ActivityCheckRepoIsStarredByAuthenticatedUser(ctx context.Context, params oas.ActivityCheckRepoIsStarredByAuthenticatedUserParams) (oas.ActivityCheckRepoIsStarredByAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, genericDocs); err != nil {
		return nil, err
	}
	// A private repository's check accepts repo alone, its 204 and its 404
	// (captured: org-writes repo-1 and repo-2 081 and 088, cap-writes); a
	// public one's is the table's.
	if r, err := s.reader.Repo(ctx, v, params.Owner+"/"+params.Repo); err == nil && r.Private() {
		repo := string(scopeRepo)
		x.acceptedScopes = &repo
	}
	starred, err := s.reader.HasStarred(ctx, v, params.Owner+"/"+params.Repo)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
		return nil, fmt.Errorf("star: %w", err)
	case !starred:
		return nil, x.notFound()
	}
	return &oas.ActivityCheckRepoIsStarredByAuthenticatedUserNoContent{}, nil
}

// ActivityListWatchersForRepo is GET /repos/{owner}/{repo}/subscribers: the
// users watching it (subscribed; ignoring isn't watching), in the order
// they subscribed (believed), to anyone who can read it, unless private.
func (s *service) ActivityListWatchersForRepo(ctx context.Context, params oas.ActivityListWatchersForRepoParams) (*oas.ActivityListWatchersForRepoOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	// A private repository's watchers are hidden from a viewer who can only
	// read it: 404 (captured: org-writes repo-1 and repo-2 075, alpha with
	// read on cap-writes, where alpha with push on private-sandbox got them,
	// org-users). Believed: write is the line; triage wasn't seen apart.
	if r.Private() && !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.notFound()
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.Watchers(ctx, v, r.FullName(), p.args())
	if err != nil {
		return nil, fmt.Errorf("watchers: %w", err)
	}
	users, err := x.simpleUsers(page.Items)
	if err != nil {
		return nil, err
	}
	link := x.link(fmt.Sprintf("/repositories/%d/subscribers", r.ID), p, page.Total)
	return &oas.ActivityListWatchersForRepoOKHeaders{Link: optLink(link), Response: users}, nil
}

// ActivityGetRepoSubscription is GET /repos/{owner}/{repo}/subscription: the
// viewer's subscription, 404 if they have none (captured: org-users, every
// persona, with the operation's documentation URL) or can't read the
// repository (captured: charlie on private-sandbox, the same body). The
// body is the description's, believed: reason is null (GitHub sets it for
// automatic subscriptions, which the twin doesn't make), and created_at is
// when the subscription was last set.
func (s *service) ActivityGetRepoSubscription(ctx context.Context, params oas.ActivityGetRepoSubscriptionParams) (oas.ActivityGetRepoSubscriptionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, genericDocs); err != nil {
		return nil, err
	}
	full := params.Owner + "/" + params.Repo
	sub, err := s.reader.ViewerSubscription(ctx, v, full)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.notFound()
	case err != nil:
		return nil, fmt.Errorf("subscription: %w", err)
	case sub == nil:
		return nil, x.notFound()
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	return x.subscriptionBody(r, *sub)
}

// ActivityListWatchedReposForAuthenticatedUser is GET /user/subscriptions:
// the repositories the viewer watches and can still read, by repository ID
// (believed).
func (s *service) ActivityListWatchedReposForAuthenticatedUser(ctx context.Context, params oas.ActivityListWatchedReposForAuthenticatedUserParams) (oas.ActivityListWatchedReposForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	me, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	items, link, err := s.listWatched(ctx, x, v, me, "/user/subscriptions", params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	return &oas.ActivityListWatchedReposForAuthenticatedUserOKHeaders{Link: optLink(link), Response: items}, nil
}

// ActivityListReposWatchedByUser is GET /users/{username}/subscriptions: the
// repositories the user watches that the viewer can read. A page with none
// is a 204 with no body (captured: org-users, every persona asking about
// admin, alpha and charlie, who watch nothing, in both versions), where
// GET /user/subscriptions is a 200 with []. believed: a page past the end of
// a non-empty list is the same 204.
func (s *service) ActivityListReposWatchedByUser(ctx context.Context, params oas.ActivityListReposWatchedByUserParams) (*oas.ActivityListReposWatchedByUserOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	u, err := s.reader.User(ctx, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("user: %w", err)
	}
	items, link, err := s.listWatched(ctx, x, v, u, fmt.Sprintf("/user/%d/subscriptions", u.ID), params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		x.text = &textBody{status: http.StatusNoContent, link: link}
		return nil, errTextBody
	}
	return &oas.ActivityListReposWatchedByUserOKHeaders{Link: optLink(link), Response: items}, nil
}

func (s *service) listWatched(ctx context.Context, x *exchange, v auth.Viewer, u orgproj.Account, path, perPage, pageNo string) ([]oas.MinimalRepository, string, error) {
	p, err := x.paginate(perPage, pageNo)
	if err != nil {
		return nil, "", err
	}
	page, err := s.reader.WatchedRepos(ctx, v, u.Login, orgproj.RepoQuery{Sort: orgproj.SortID, Page: p.args()})
	if err != nil {
		return nil, "", fmt.Errorf("watched repositories: %w", err)
	}
	items, err := s.minimalRepos(ctx, x, v, page.Items)
	if err != nil {
		return nil, "", err
	}
	return items, x.link(path, p, page.Total), nil
}
