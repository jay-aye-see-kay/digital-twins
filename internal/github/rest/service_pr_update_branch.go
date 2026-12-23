package rest

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// Updating a pull request's branch over REST (milestone 4, card 121,
// docs/rest-pull-requests.md#writes): PUT
// /repos/{owner}/{repo}/pulls/{pull_number}/update-branch merges the base
// branch's tip into the head branch, as GitHub's "Update branch" button
// does. It is a command handler (write.go) on the domain's branches_merged
// (card 110), the merge repos/merge makes, with the base merged into the
// head: a real merge commit, parents the head's tip and the base's, authored
// by the caller and committed by GitHub, which the head branch moves to as
// a push moves it, so the pull request's commits, files, head SHA and
// updated_at follow.
//
// Nothing here is captured. From GitHub's pinned description: the optional
// expected_head_sha, refused with a 422 when it isn't the head; the 202 with
// {"message", "url"}; a 403 for a caller who may not.
//
// Believed: the 202's message "Updating pull request branch." and its url,
// GitHub's web origin with the API's path (both the description's example);
// the 422's message, "expected head sha didn't match current head ref."; the
// merge commit's message, git's "Merge branch '<base>' into <head>"; an
// archived repository's 403, as every pull request write's; the update
// made at once (GitHub's is asynchronous, hence the 202).
//
// Not implemented, as no capture shows GitHub's answer: a caller without
// write, a pull request that isn't open, a head in a fork, a head already
// up to date with the base, a conflict, a head or base branch that is gone,
// and a head branch under a review rule.
//
// An App needs contents:write on the head's repository besides the row's
// pull_requests:write (docs/app-writers.md#merges), so a head in a fork is
// refused to it as a missing grant.

// GitHub's words for update-branch (believed: the description's example,
// and the 422 as GitHub's clients quote it).
const (
	msgUpdatingBranch = "Updating pull request branch."
	msgHeadSHAChanged = "expected head sha didn't match current head ref."
)

// opPullsUpdateBranch is PUT /repos/{owner}/{repo}/pulls/{pull_number}/update-branch.
const opPullsUpdateBranch = "pulls/update-branch"

// PullsUpdateBranch is PUT /repos/{owner}/{repo}/pulls/{pull_number}/update-branch:
// the base merged into the head, 202.
func (s *service) PullsUpdateBranch(ctx context.Context, req oas.OptNilPullsUpdateBranchReq, params oas.PullsUpdateBranchParams) (oas.PullsUpdateBranchRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	p, err := s.pull(ctx, x, v, params.Owner, params.Repo, params.PullNumber)
	if err != nil {
		return nil, err
	}
	if err := x.issueWritable(p.Repository, false); err != nil {
		return nil, err
	}
	switch may, err := pullwrite.AppPushesHead(ctx, s.reader, x.cred.Installation, p); {
	case err != nil:
		return nil, fmt.Errorf("update branch: %w", err)
	case !may:
		return nil, x.bot()
	}
	if u := pullwrite.UpdateBranch(p); u != nil {
		return nil, x.unsupported(u)
	}
	body, _ := req.Get()
	if want, ok := body.ExpectedHeadSha.Get(); ok && want != p.HeadSHA {
		return nil, x.fail(http.StatusUnprocessableEntity, msgHeadSHAChanged)
	}
	merge := pullwrite.UpdateBranchMerge(p)
	if err := s.command(x, v, merge, refusals{
		cases: []refusalCase{
			{err: prdomain.ErrNothingToMerge, answer: x.unrecorded("updating a head branch already up to date with its base")},
			{err: prdomain.ErrBranchConflict, answer: x.unrecorded("updating a head branch that conflicts with its base")},
			{err: prdomain.ErrRefUnmodelled, answer: x.unrecorded("updating a head branch under a review rule")},
		},
		notAllowed: x.unrecorded("an update of a pull request's branch the domain refuses"),
		invalid:    x.unrecorded("an update of a pull request's branch the domain refuses as invalid"),
		reference:  x.unrecorded("updating a pull request whose head or base branch is gone"),
	}); err != nil {
		return nil, err
	}
	return &oas.PullsUpdateBranchAccepted{
		Message: oas.NewOptString(msgUpdatingBranch),
		URL:     oas.NewOptString(webURL + "repos/" + p.Repository.FullName() + "/pulls/" + strconv.Itoa(p.Number)),
	}, nil
}
