package prproj

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// AssociatedPulls are the pull requests of the repository g is the git
// database of that are associated with the commit sha, oldest first (by
// ID): REST's repos/list-pull-requests-associated-with-commit (card 127)
// and GraphQL's Commit.associatedPullRequests (card 130), one rule for
// both. GitHub's descriptions are the rule, believed: a commit the default
// branch (defaultBranch) holds lists the merged pull requests that brought
// it in; any other, the open and merged ones associated with it, never a
// closed one. A pull request is associated with a commit when its commits
// hold it, or its merge made it: a merge commit, a squash, or one of a
// rebase's commits.
func (r *Reader) AssociatedPulls(ctx context.Context, v Viewer, g GitObjects, defaultBranch, sha string) ([]Pull, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	onDefault := false
	if tip, ok := g.Store.Tip(defaultBranch); ok {
		onDefault = g.Store.IsAncestor(sha, tip.SHA)
	}
	states := []prdomain.State{prdomain.Open, prdomain.Merged}
	if onDefault {
		states = []prdomain.State{prdomain.Merged}
	}
	found, err := e.allPulls(ctx, g.RepoID, PullQuery{States: states, Commit: sha})
	if err != nil {
		return nil, err
	}
	// A rebase's commits other than the last (its merge_commit_sha) are in
	// no pull request's commits: walk each rebase back from its last.
	merged, err := e.allPulls(ctx, g.RepoID, PullQuery{States: []prdomain.State{prdomain.Merged}})
	if err != nil {
		return nil, err
	}
	for _, p := range merged {
		if p.MergeMethod != gitmodel.Rebase || p.MergeCommit == nil || slices.ContainsFunc(found, func(q Pull) bool { return q.ID == p.ID }) {
			continue
		}
		if rebased(g.Store, p.MergeCommit.SHA, p.Commits, sha) {
			found = append(found, p)
		}
	}
	slices.SortFunc(found, func(a, b Pull) int { return int(a.ID - b.ID) })
	return found, nil
}

// rebased says whether sha is one of the n commits a rebase made, the last
// of which is last: last and its first parents, n in all.
func rebased(store *gitmodel.Store, last string, n int, sha string) bool {
	cur := last
	for range n {
		if cur == sha {
			return true
		}
		c, ok := store.Commit(cur)
		if !ok || len(c.Parents) == 0 {
			return false
		}
		cur = c.Parents[0]
	}
	return false
}

// allPulls is every pull request of the repository the query keeps, in ID
// order.
func (e *env) allPulls(ctx context.Context, repoID int64, q PullQuery) ([]Pull, error) {
	var out []Pull
	q.Page = projection.PageArgs{Size: 100}
	for {
		page, err := e.pulls(ctx, q, []string{`p.repo_id = ?`}, []any{repoID})
		if err != nil {
			return nil, fmt.Errorf("pull requests: %w", err)
		}
		out = append(out, page.Items...)
		if !page.HasNext || page.EndCursor == "" {
			return out, nil
		}
		q.Page.After = page.EndCursor
	}
}
