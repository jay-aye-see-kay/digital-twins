package rest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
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
//
// The rule is prproj.Reader.AssociatedPulls, which GraphQL's
// Commit.associatedPullRequests shares (card 130).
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
	pulls, err := s.pulls.AssociatedPulls(ctx, v, g, r.DefaultBranch, c.SHA)
	if err != nil {
		return nil, fmt.Errorf("associated pull requests: %w", err)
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
