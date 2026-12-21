package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The status check rollup (card 142, docs/checks.md): a commit's statuses
// and check runs together (prproj.Rollup), on Commit, PullRequest (its
// head) and Status (combinedContexts). Believed from the schema's docs and
// docs/domain-checks.md#derived-state: no capture has a rollup yet (card
// 147).

func (r *Resolver) StatusCheckRollup() exec.StatusCheckRollupResolver {
	return statusCheckRollupResolver{r: r}
}

// StatusCheckRollup is the commit's rollup, null when it has no status and
// no check run (believed, C3).
func (cr commitResolver) StatusCheckRollup(ctx context.Context, obj *model.Commit) (*model.StatusCheckRollup, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	return cr.r.rollup(ctx, repoID, sha, obj)
}

// StatusCheckRollup is the rollup of the pull request's head commit as
// read now, in the pull request's repository (where a fork's head commits
// are too, under refs/pull/N/head): the same as its last commit's
// (believed, the schema's "for the PR's head ref").
func (pr pullRequestResolver) StatusCheckRollup(ctx context.Context, obj *model.PullRequest) (*model.StatusCheckRollup, error) {
	id, err := pullIDOf(obj.ID)
	if err != nil {
		return nil, err
	}
	p, err := pr.r.pulls.PullByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return nil, fail(err, fmt.Sprintf(missingPull, obj.Number))
	}
	commit, err := pr.r.commit(ctx, p.RepoID, p.HeadSHA)
	if err != nil {
		return nil, err
	}
	return pr.r.rollup(ctx, p.RepoID, p.HeadSHA, commit)
}

// rollup is a commit's rollup as a model, or null if it is empty.
func (r *Resolver) rollup(ctx context.Context, repoID int64, sha string, commit *model.Commit) (*model.StatusCheckRollup, error) {
	ru, err := r.pulls.Rollup(ctx, viewerOf(ctx), repoID, sha)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Commit.")
	}
	if ru.Empty() {
		return nil, nil //nolint:nilnil // a commit with no status and no run has a null rollup (C3)
	}
	return &model.StatusCheckRollup{ID: ids.NodeStatusCheckRollup(repoID, sha), Commit: commit}, nil
}

type statusCheckRollupResolver struct {
	UnimplementedStatusCheckRollup
	r *Resolver
}

// State refuses unsettled verdicts at the selected field, without requiring
// a verdict to read the rollup's contexts and counts.
func (sr statusCheckRollupResolver) State(ctx context.Context, obj *model.StatusCheckRollup) (model.StatusState, error) {
	repoID, sha, err := ids.ParseStatusCheckRollupNode(obj.ID)
	if err != nil {
		return "", fmt.Errorf("%w: %q is not a rollup's node ID", ErrUnexpected, obj.ID)
	}
	ru, err := sr.r.pulls.Rollup(ctx, viewerOf(ctx), repoID, sha)
	if err != nil {
		return "", fail(err, "Could not resolve to a Commit.")
	}
	state, err := ru.State()
	if errors.Is(err, prproj.ErrRollupState) {
		return "", notImplementedArg("StatusCheckRollup.state: " + err.Error())
	}
	if err != nil {
		return "", fmt.Errorf("twin: %w", err)
	}
	m := model.StatusState(strings.ToUpper(string(state)))
	if !m.IsValid() {
		return "", fmt.Errorf("%w: rollup state %q", ErrUnexpected, state)
	}
	return m, nil
}

// Contexts are the rollup's contexts.
func (sr statusCheckRollupResolver) Contexts(ctx context.Context, obj *model.StatusCheckRollup, after, before *string, first, last *int) (*model.StatusCheckRollupContextConnection, error) {
	repoID, sha, err := ids.ParseStatusCheckRollupNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a rollup's node ID", ErrUnexpected, obj.ID)
	}
	return sr.r.rollupContexts(ctx, repoID, sha, obj.Commit, prArgs(first, last, after, before, "contexts"))
}

// CombinedContexts are the commit's rollup's contexts, reached from its
// statuses (the schema's "A list of status contexts and check runs for this
// commit"): the check runs among them too.
func (sr statusResolver) CombinedContexts(ctx context.Context, obj *model.Status, after, before *string, first, last *int) (*model.StatusCheckRollupContextConnection, error) {
	repoID, sha, err := ids.ParseStatusNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a status's node ID", ErrUnexpected, obj.ID)
	}
	return sr.r.rollupContexts(ctx, repoID, sha, obj.Commit, prArgs(first, last, after, before, "combinedContexts"))
}

// rollupContexts is the connection of a commit's rollup's contexts: the
// latest status of each context, then the latest run of each name in each
// suite (believed, C10), with positional cursors, and the counts of each
// kind and by state over all of them, whatever the page.
func (r *Resolver) rollupContexts(ctx context.Context, repoID int64, sha string, commit *model.Commit, a connArgs) (*model.StatusCheckRollupContextConnection, error) {
	v := viewerOf(ctx)
	ru, err := r.pulls.Rollup(ctx, v, repoID, sha)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Commit.")
	}
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	counts, err := rollupCounts(ru)
	if err != nil {
		return nil, err
	}
	all := ru.Contexts()
	node := func(c prproj.RollupContext) (model.StatusCheckRollupContext, error) {
		if c.Status != nil {
			return statusContextModel(*c.Status, commit)
		}
		return checkRunModel(*c.Run, repo.FullName())
	}
	return serve(ctx, a, true,
		func(p projection.PageArgs) (projection.Paged[prproj.RollupContext], error) {
			return projection.PaginatePositions(all, p)
		},
		func(page projection.Paged[prproj.RollupContext], fault bool) (*model.StatusCheckRollupContextConnection, error) {
			out := counts
			out.TotalCount, out.PageInfo = page.Total, pageInfo(page)
			if fault {
				return &out, nil
			}
			out.Nodes = make([]model.StatusCheckRollupContext, len(page.Items))
			out.Edges = make([]*model.StatusCheckRollupContextEdge, len(page.Items))
			for i, it := range page.Items {
				n, err := node(it)
				if err != nil {
					return nil, err
				}
				out.Nodes[i] = n
				out.Edges[i] = &model.StatusCheckRollupContextEdge{Cursor: page.Cursors[i], Node: n}
			}
			return &out, nil
		})
}

// rollupCounts is a rollup's connection with its counts of each kind and
// by state set, as every page of it has them.
func rollupCounts(ru prproj.Rollup) (model.StatusCheckRollupContextConnection, error) {
	out := model.StatusCheckRollupContextConnection{CheckRunCount: len(ru.Runs), StatusContextCount: len(ru.Statuses)}
	runs, err := countsOf(ru.RunCountsByState(), func(s string) (model.CheckRunState, bool) {
		m := model.CheckRunState(strings.ToUpper(s))
		return m, m.IsValid()
	})
	if err != nil {
		return out, err
	}
	statuses, err := countsOf(ru.StatusCountsByState(), func(s string) (model.StatusState, bool) {
		m := model.StatusState(strings.ToUpper(s))
		return m, m.IsValid()
	})
	if err != nil {
		return out, err
	}
	out.CheckRunCountsByState = make([]*model.CheckRunStateCount, len(runs))
	for i, c := range runs {
		out.CheckRunCountsByState[i] = &model.CheckRunStateCount{State: c.state, Count: c.count}
	}
	out.StatusContextCountsByState = make([]*model.StatusContextStateCount, len(statuses))
	for i, c := range statuses {
		out.StatusContextCountsByState[i] = &model.StatusContextStateCount{State: c.state, Count: c.count}
	}
	return out, nil
}

// stateCount is a count by state as one of GraphQL's enums.
type stateCount[S any] struct {
	state S
	count int
}

// countsOf converts the projection's counts by state to an enum's.
func countsOf[S any](counts []prproj.StateCount, enum func(string) (S, bool)) ([]stateCount[S], error) {
	out := make([]stateCount[S], len(counts))
	for i, c := range counts {
		s, ok := enum(c.State)
		if !ok {
			return nil, fmt.Errorf("%w: rollup count state %q", ErrUnexpected, c.State)
		}
		out[i] = stateCount[S]{s, c.Count}
	}
	return out, nil
}
