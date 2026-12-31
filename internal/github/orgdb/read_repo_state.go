package orgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
	return lookup(ctx, r.db, fmt.Sprintf("repository %q", fullName), func(scan scanFunc) (RepoState, error) {
		var (
			s      RepoState
			of     Repo
			topics string
		)
		if err := scan(&of.ID, &s.DefaultBranch, &s.Description, &s.Homepage, &topics); err != nil {
			return s, err
		}
		err := scanTopics(topics, &of)
		s.Topics = of.TopicNames()
		return s, err
	}, `SELECT r.id, r.default_branch, r.description, r.homepage, `+repoTopicsColumn+` FROM repos r WHERE r.full_name_key = ?`, key(fullName))
}

// Stars is how many have starred a repository, whoever can read it: for the
// star webhook's rule, as StarredBy.
func (r *Reader) Stars(ctx context.Context, repo string) (int, error) {
	return value[int](ctx, r.db, `SELECT count(*) FROM stars WHERE repo_id = `+repoIDOf, key(repo))
}

// StarredBy are the IDs of the repositories a user has starred, in order,
// whoever can read them: for the star webhook's rule.
func (r *Reader) StarredBy(ctx context.Context, login string) ([]int64, error) {
	return queryAll(ctx, r.db, statedb.Column[int64], `SELECT repo_id FROM stars WHERE user_id = `+userIDOf+` ORDER BY repo_id`, key(login))
}
