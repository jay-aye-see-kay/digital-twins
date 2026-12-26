package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/search"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// SearchCommits is GET /search/commits (card 112): the commits on the
// default branch of every repository the viewer can read, matched by
// search.ParseCommits, as GitHub's docs describe it (believed: no lab
// recording has an answer yet). Each item is the commit as list-commits
// shows it, with its repository as minimal-repository and a score of 1.0.
// Its committer is a git-user (name, email, date), as the description
// says, not the account list-commits gives: believed, and open (the
// description's example has an empty committer; every other commit
// shape's committer is the account). A search delay
// (consistency settings) is not implemented here: the twin keeps no time
// a commit reached a default branch, so it can't hold one back.
func (s *service) SearchCommits(ctx context.Context, params oas.SearchCommitsParams) (oas.SearchCommitsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	q, err := search.ParseCommits(params.Q.Value)
	if errors.Is(err, search.ErrMissing) {
		return nil, x.queryError(err)
	}
	if ferr := s.flaggedSearch(ctx, x, v); ferr != nil {
		return nil, ferr
	}
	if err != nil {
		return nil, x.queryError(err)
	}
	if err := s.searchable(ctx, x, v, q.Scopes); err != nil {
		return nil, err
	}
	p, err := x.searchWindow(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if err := x.refuseMedia(); err != nil {
		return nil, err
	}
	if delay, err := s.pulls.SearchDelay(ctx); err != nil {
		return nil, fmt.Errorf("search commits: %w", err)
	} else if delay > 0 {
		return nil, x.notImplemented("commit search with a search delay")
	}
	found, err := s.commitHits(ctx, v, q)
	if err != nil {
		return nil, err
	}
	if err := search.SortCommits(found, params.Sort.Value, params.Order.Value); err != nil {
		return nil, x.queryError(err)
	}
	page := searchPage(found, p)
	items := make([]*obj, len(page))
	for i, h := range page {
		repo, err := s.repoObj(ctx, x, v, h.Repo)
		if err != nil {
			return nil, err
		}
		c := h.Commit.Committer
		items[i] = x.commit(h.Commit).
			set("committer", newObj().set("name", c.Name).set("email", c.Email).set("date", timestamp(c.At))).
			set("repository", repo).set("score", scoreOne)
	}
	return nil, x.searchResult("/search/commits", p, len(found), items, &oas.SearchCommitsOK{})
}

// commitHits are the commits the search finds: each readable repository's
// default branch history, as git log walks it, repositories by ID. The search takes
// no permission, but an installation token without contents=read finds nothing in a
// private repository, whose commits it can't read otherwise (believed).
func (s *service) commitHits(ctx context.Context, v auth.Viewer, q search.Commits) ([]search.CommitHit, error) {
	repos, err := s.reader.SearchableRepos(ctx, v)
	if err != nil {
		return nil, fmt.Errorf("search commits: %w", err)
	}
	g := auth.CredentialFrom(ctx).Installation
	var found []search.CommitHit
	for _, r := range repos {
		if g != nil && r.Private() && !contentsRead.Permits(g.Permissions) {
			continue
		}
		hits, err := s.repoCommitHits(ctx, v, r.Repo, q)
		if err != nil {
			return nil, err
		}
		found = append(found, hits...)
	}
	return found, nil
}

func (s *service) repoCommitHits(ctx context.Context, v auth.Viewer, r orgproj.Repo, q search.Commits) ([]search.CommitHit, error) {
	g, err := s.pulls.GitObjects(ctx, v, r.FullName())
	if err != nil {
		return nil, fmt.Errorf("search commits: %w", err)
	}
	tip, ok := g.Commit(r.DefaultBranch)
	if !ok {
		return nil, nil
	}
	var out []search.CommitHit
	for _, sha := range g.Store.Log(tip.SHA, "") {
		c, err := s.pulls.Commit(ctx, v, r.ID, sha)
		if err != nil {
			return nil, fmt.Errorf("search commits: commit %s: %w", sha, err)
		}
		if h := (search.CommitHit{Repo: r, Commit: c}); q.Match(h) {
			out = append(out, h)
		}
	}
	return out, nil
}
