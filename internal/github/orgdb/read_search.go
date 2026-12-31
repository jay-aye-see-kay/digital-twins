package orgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Reads for search (card 071): everything a search could find, with the
// counts its qualifiers and sorts read. The search itself (the query, the
// match and the order) is internal/github/search's; the twin's world is
// small, so it reads every candidate and filters in Go.

// everything is a page size larger than any listing the twin holds.
const everything = 1 << 30

// SearchRepo is a repository as search sees it: what the viewer can read of
// it, with its star and fork counts (stars: and forks:, sort=stars and
// sort=forks). Stars is the index's count, which trails a star by the
// consistency setting search_delay (IndexedStars); an item's
// stargazers_count is read live.
type SearchRepo struct {
	Repo
	Stars, Forks int
}

// SearchableRepos is every repository the viewer can read, by ID: search
// never finds one they can't (a private repository only for those who can
// read it, as every listing).
func (r *Reader) SearchableRepos(ctx context.Context, v Viewer) ([]SearchRepo, error) {
	page, err := r.VisibleRepos(ctx, v, RepoQuery{Sort: SortID, Page: statedb.PageArgs{Size: everything}})
	if err != nil {
		return nil, fmt.Errorf("searchable repositories: %w", err)
	}
	out := make([]SearchRepo, len(page.Items))
	for i, repo := range page.Items {
		stars := r.IndexedStars(ctx, repo.ID)
		forks := r.ForkCount(ctx, repo.ID)
		out[i] = SearchRepo{Repo: repo, Stars: stars, Forks: forks}
	}
	return out, nil
}

// SearchAccount is a user or an organisation as search sees it: the
// account, with its follower count (followers:, sort=followers) and its
// public repositories (repos:, sort=repositories).
type SearchAccount struct {
	Account
	Followers, PublicRepos int
}

// SearchableAccounts is every user and organisation, by ID, as GET /users
// lists them (AllAccounts: no bots), but for a flagged account, which
// GitHub's user search never finds, even for itself (captured: org-users,
// charlie; search, admin). Accounts are public, so every viewer gets the
// same.
func (r *Reader) SearchableAccounts(ctx context.Context) []SearchAccount {
	all, _ := r.AllAccounts(ctx, 0, everything)
	out := make([]SearchAccount, 0, len(all))
	for _, a := range all {
		if r.Flagged(ctx, a.Login) {
			continue
		}
		followers, _ := r.FollowCounts(ctx, a.ID)
		repos := r.PublicRepoCount(ctx, a.Login)
		out = append(out, SearchAccount{Account: a, Followers: followers, PublicRepos: repos})
	}
	return out
}

// Flagged reports whether GitHub has flagged the user as spam
// (orgdomain.UserFlagged); false for anyone else, an unknown login too.
func (r *Reader) Flagged(ctx context.Context, login string) bool {
	return r.db(ctx).Has(`SELECT 1 FROM flagged f JOIN actors a ON a.id = f.user_id WHERE a.login_key = ?`, key(login))
}
