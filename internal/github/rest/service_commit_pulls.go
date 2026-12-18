package rest

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// ReposListPullRequestsAssociatedWithCommit is GET
// /repos/{owner}/{repo}/commits/{commit_sha}/pulls (card 127,
// docs/rest-pull-requests.md#a-commits-pull-requests): the pull requests of
// the repository a commit belongs to, as pulls/list shows them, oldest
// first, paginated as the other lists.
//
// GitHub's description is the rule, believed (no capture sends it; backlog
// rest-rerequest-and-associated-captures): a commit the default branch
// holds lists "the merged pull request that introduced the commit", and
// any other "merged and open pull requests associated with the commit". A
// pull request is associated with a commit when its commits (as
// pulls/list-commits reads them) hold it, or its merge made it: a merge
// commit, a squash, or one of a rebase's commits. On the default branch
// that keeps the merged ones (each that brought it in, if several did);
// elsewhere the open and merged ones, never a closed one. commit_sha may
// name a branch (documented) or any revision get-commit takes.
//
// An empty repository is the 409 list-commits answers (the description
// documents a 409; its body there is captured, believed the same here).
// Not implemented: a revision that names no commit (GitHub's answer isn't
// captured), and a fork (GitHub may list the pull requests a fork's head
// branch opened on its parent; the twin doesn't know).
func (s *service) ReposListPullRequestsAssociatedWithCommit(ctx context.Context, params oas.ReposListPullRequestsAssociatedWithCommitParams) (oas.ReposListPullRequestsAssociatedWithCommitRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if r.Fork {
		return nil, x.notImplemented("the pull requests of a fork's commit, which GitHub may list from the fork's parent")
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	if g.Store.Empty() {
		return nil, x.fail(http.StatusConflict, msgRepoEmpty)
	}
	c, ok := g.Commit(params.CommitSha)
	if !ok {
		return nil, x.unrecorded("a commit_sha that names no commit")()
	}
	onDefault := false
	if tip, ok := g.Store.Tip(r.DefaultBranch); ok {
		onDefault = g.Store.IsAncestor(c.SHA, tip.SHA)
	}
	pulls, err := s.associatedPulls(ctx, v, r, g.Store, c.SHA, onDefault)
	if err != nil {
		return nil, err
	}
	args := pg.args()
	var objs []*obj
	for i := args.Offset; i < len(pulls) && i < args.Offset+args.Size; i++ {
		o, err := s.pullObj(ctx, x, v, pulls[i], false)
		if err != nil {
			return nil, err
		}
		objs = append(objs, o)
	}
	items, err := decodeAll[oas.PullRequestSimple](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/commits/%s/pulls", r.ID, params.CommitSha)
	return &oas.ReposListPullRequestsAssociatedWithCommitOKHeaders{Link: optLink(x.link(path, pg, len(pulls))), Response: items}, nil
}

// associatedPulls are the pull requests of r associated with the commit
// sha, by ID (oldest first): the merged ones when the default branch holds
// it, else the open and merged ones.
func (s *service) associatedPulls(ctx context.Context, v auth.Viewer, r orgproj.Repo, store *gitmodel.Store, sha string, onDefault bool) ([]prproj.Pull, error) {
	states := []prdomain.State{prdomain.Open, prdomain.Merged}
	if onDefault {
		states = []prdomain.State{prdomain.Merged}
	}
	found, err := s.allPulls(ctx, v, r, prproj.PullQuery{States: states, Commit: sha})
	if err != nil {
		return nil, err
	}
	// A rebase's commits other than the last (its merge_commit_sha) are in
	// no pull request's commits: walk each rebase back from its last.
	merged, err := s.allPulls(ctx, v, r, prproj.PullQuery{States: []prdomain.State{prdomain.Merged}})
	if err != nil {
		return nil, err
	}
	for _, p := range merged {
		if p.MergeMethod != gitmodel.Rebase || p.MergeCommit == nil || slices.ContainsFunc(found, func(q prproj.Pull) bool { return q.ID == p.ID }) {
			continue
		}
		if rebased(store, p.MergeCommit.SHA, p.Commits, sha) {
			found = append(found, p)
		}
	}
	slices.SortFunc(found, func(a, b prproj.Pull) int { return int(a.ID - b.ID) })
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

// allPulls is every pull request of r the query keeps, in ID order.
func (s *service) allPulls(ctx context.Context, v auth.Viewer, r orgproj.Repo, q prproj.PullQuery) ([]prproj.Pull, error) {
	var out []prproj.Pull
	q.Page = projection.PageArgs{Size: maxPerPage}
	for {
		page, err := s.pulls.Pulls(ctx, v, r.FullName(), q)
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
