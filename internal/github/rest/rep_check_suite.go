package rest

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// suiteCommit is the pinned simple-commit shape, independent of GitHub user
// identities. Its timestamp is the git committer time (believed).
func suiteCommit(c prproj.Commit) *obj {
	identity := func(s prproj.GitIdentity) *obj {
		return newObj().set("name", s.Name).set("email", s.Email)
	}
	return newObj().set("id", c.SHA).set("tree_id", c.TreeSHA).set("message", c.Message).
		set("timestamp", timestamp(c.Committer.At)).set("author", identity(c.Author)).set("committer", identity(c.Committer))
}

// checkSuiteObj is a check suite, for its own reads and for the payloads of its
// webhooks. c is its head commit.
func (s *service) checkSuiteObj(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, c prproj.Commit, suite prproj.CheckSuite) (*obj, error) {
	app, err := s.appObj(x, suite.App, nil)
	if err != nil {
		return nil, err
	}
	pulls, err := s.pulls.CheckSuitePulls(ctx, v, suite)
	if err != nil {
		return nil, fmt.Errorf("check suite pull requests: %w", err)
	}
	prs := make([]*obj, 0, len(pulls))
	for _, p := range pulls {
		prs = append(prs, x.checkPullObj(p, r))
	}
	api := x.repoAPI(r.FullName()) + "/check-suites/" + strconv.FormatInt(suite.ID, 10)
	var conclusion any
	if suite.Conclusion != "" {
		conclusion = string(suite.Conclusion)
	}
	return newObj().set("id", suite.ID).set("node_id", suite.NodeID()).set("head_sha", suite.HeadSHA).
		set("head_branch", optString(suite.HeadBranch)).set("before", optString(suite.Before)).set("after", optString(suite.After)).
		set("status", string(suite.Status)).set("conclusion", conclusion).set("url", api).
		set("pull_requests", prs).set("app", app).set("repository", x.simpleRepoObj(r)).
		set("created_at", timestamp(suite.CreatedAt)).set("updated_at", timestamp(suite.UpdatedAt)).
		set("head_commit", suiteCommit(c)).set("latest_check_runs_count", suite.LatestRunsCount).
		set("check_runs_url", api+"/check-runs"), nil
}

func (s *service) checkSuiteResponse(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, c prproj.Commit, suite prproj.CheckSuite) (*oas.CheckSuite, error) {
	o, err := s.checkSuiteObj(ctx, x, v, r, c, suite)
	if err != nil {
		return nil, err
	}
	var out oas.CheckSuite
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
