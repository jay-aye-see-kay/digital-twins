package orgproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// RepoState is what a repository webhook's changes are of (internal/webhook,
// docs/webhooks.md), for no viewer: to be compared before an event and after,
// never to answer a viewer.
type RepoState struct {
	DefaultBranch string
	// Description and Homepage are as REST shows them, nil for none.
	Description, Homepage *string
	// Topics are in name order, as every read has them.
	Topics []string
}

// RepoState is the state of the repository "owner/name", or ErrNotFound.
func (r *Reader) RepoState(ctx context.Context, fullName string) (RepoState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return RepoState{}, fmt.Errorf("read repository state: %w", err)
	}
	found, err := queryAll(ctx, db, func(rows *sql.Rows) (RepoState, error) {
		var (
			s      RepoState
			of     Repo
			topics string
		)
		if err := rows.Scan(&of.ID, &s.DefaultBranch, &s.Description, &s.Homepage, &topics); err != nil {
			return s, scanErr(err)
		}
		err := scanTopics(topics, &of)
		s.Topics = of.TopicNames()
		return s, err
	}, `SELECT r.id, r.default_branch, r.description, r.homepage, `+repoTopicsColumn+` FROM repos r WHERE r.full_name_key = ?`, key(fullName))
	if err != nil {
		return RepoState{}, err
	}
	if len(found) == 0 {
		return RepoState{}, fmt.Errorf("%w: repository %q", ErrNotFound, fullName)
	}
	return found[0], nil
}

// Stars is how many have starred a repository, whoever can read it: for the
// star webhook's rule, as StarredBy.
func (r *Reader) Stars(ctx context.Context, repo string) (int, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("read stars: %w", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM stars WHERE repo_id = `+repoIDOf, key(repo)).Scan(&n); err != nil {
		return 0, fmt.Errorf("%w: count stars: %w", projection.ErrDatabase, err)
	}
	return n, nil
}

// StarredBy are the IDs of the repositories a user has starred, in order,
// whoever can read them: for the star webhook's rule.
func (r *Reader) StarredBy(ctx context.Context, login string) ([]int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read stars: %w", err)
	}
	return queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT repo_id FROM stars WHERE user_id = `+userIDOf+` ORDER BY repo_id`, key(login))
}
