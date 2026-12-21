package graphql

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The parts of a check suite card 141 derives (prproj.CheckSuite): its
// status and conclusion, its push's branch, a commit's suites and the pull
// requests a suite matches. Believed, as card 141's rules are.

// checkSuitePath is the commit's checks page with this suite selected (believed).
func checkSuitePath(s prproj.CheckSuite) string {
	return "/" + s.RepoName + "/commit/" + s.HeadSHA + "/checks?check_suite_id=" + strconv.FormatInt(s.ID, 10)
}

// suiteState sets a suite's derived status and conclusion: queued until a
// run starts, in progress until every latest run completes, then the most
// severe conclusion (prdomain.SuiteState); a rerequest reads queued.
func suiteState(s prproj.CheckSuite, out *model.CheckSuite) error {
	status := model.CheckStatusState(strings.ToUpper(string(s.Status)))
	if !status.IsValid() {
		return fmt.Errorf("%w: check suite status %q", ErrUnexpected, s.Status)
	}
	conclusion, err := checkConclusion(s.Conclusion)
	if err != nil {
		return err
	}
	out.Status, out.Conclusion = status, conclusion
	return nil
}

// CheckSuites are a commit's suites, newest first as REST's
// checks/list-suites-for-ref lists them, with positional cursors (believed,
// C10). filterBy's appId and checkName keep what REST's app_id and
// check_name do (a suite with any run of that name).
func (cr commitResolver) CheckSuites(ctx context.Context, obj *model.Commit, after, before *string, filterBy *model.CheckSuiteFilter, first, last *int) (*model.CheckSuiteConnection, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	var f prproj.CheckSuiteFilter
	if filterBy != nil && filterBy.AppID != nil {
		if *filterBy.AppID <= 0 {
			return nil, notImplementedArg("CheckSuiteFilter.appId must be positive")
		}
		f.AppID = int64(*filterBy.AppID)
	}
	if filterBy != nil && filterBy.CheckName != nil {
		if *filterBy.CheckName == "" {
			// As REST's empty check_name: what it keeps isn't known.
			return nil, notImplementedArg(`CheckSuiteFilter.checkName: ""`)
		}
		f.CheckName = *filterBy.CheckName
	}
	suites, err := cr.r.pulls.CheckSuitesForRef(ctx, viewerOf(ctx), repoID, sha, f)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Commit.")
	}
	return serveConn(ctx, prArgs(first, last, after, before, "checkSuites"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.CheckSuite], error) {
			return projection.PaginatePositions(suites, p)
		},
		plainConn[model.CheckSuiteEdge, model.CheckSuiteConnection](checkSuiteModel))
}

// Creator is the user who triggered the suite (pinned schema, CheckSuite.creator).
// For a user-triggered push this is the original event actor (believed), not
// the commit author or a later rerequester. The schema does not establish
// what GitHub returns when a bot triggered the suite.
func (sr checkSuiteResolver) Creator(ctx context.Context, obj *model.CheckSuite) (*model.User, error) {
	s, err := sr.r.checkSuiteOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	a, err := sr.r.reader.AccountByID(ctx, s.TriggerActorID, orgproj.KindUser, orgproj.KindBot, orgproj.KindOrganization)
	if err != nil {
		return nil, fmt.Errorf("read check suite trigger: %w", err)
	}
	if a.Kind != orgproj.KindUser {
		return nil, notImplementedArg("CheckSuite.creator for a non-user trigger")
	}
	return userModel(a), nil
}

// Branch is the branch the suite's push moved to its commit, null when it
// has none (a fork's push, a commit no push left at a tip) or the branch is
// gone (believed).
func (sr checkSuiteResolver) Branch(ctx context.Context, obj *model.CheckSuite) (*model.Ref, error) {
	s, err := sr.r.checkSuiteOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	if s.HeadBranch == nil {
		return nil, nil //nolint:nilnil // a suite with no push has no branch
	}
	return sr.r.branchRef(ctx, s.RepoID, *s.HeadBranch)
}

// MatchingPullRequests are REST's pull_requests of the suite: the open pull
// requests of its repository, not from a fork, whose head as read now is
// its commit, by number, with positional cursors (believed). states keeps
// them only if it has OPEN; baseRefName and headRefName keep those with that
// branch. labels and orderBy are not implemented.
func (sr checkSuiteResolver) MatchingPullRequests(ctx context.Context, obj *model.CheckSuite, after, baseRefName, before *string, first *int, headRefName *string, labels []string, last *int, orderBy *model.IssueOrder, states []model.PullRequestState) (*model.PullRequestConnection, error) {
	switch {
	case labels != nil:
		return nil, notImplementedArg("CheckSuite.matchingPullRequests(labels:)")
	case orderBy != nil:
		return nil, notImplementedArg("CheckSuite.matchingPullRequests(orderBy:)")
	}
	s, err := sr.r.checkSuiteOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	pulls, err := sr.r.pulls.CheckSuitePulls(ctx, v, s)
	if err != nil {
		return nil, fail(err, "Could not resolve to a CheckSuite.")
	}
	pulls = slices.DeleteFunc(pulls, func(p prproj.Pull) bool {
		return (states != nil && !slices.Contains(states, model.PullRequestStateOpen)) ||
			(baseRefName != nil && p.BaseBranch != *baseRefName) || (headRefName != nil && p.HeadBranch != *headRefName)
	})
	return serveConn(ctx, prArgs(first, last, after, before, "matchingPullRequests"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.Pull], error) {
			return projection.PaginatePositions(pulls, p)
		},
		plainConn[model.PullRequestEdge, model.PullRequestConnection](func(p prproj.Pull) (*model.PullRequest, error) { return pullModel(p, v) }))
}
