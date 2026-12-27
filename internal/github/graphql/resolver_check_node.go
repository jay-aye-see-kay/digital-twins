package graphql

import (
	"context"
	"errors"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// node(id:) of the checks and statuses domain (card 142): a check run
// ("CR_"), a check suite ("CS_"), a status ("SC_", superseded or not), a
// commit's Status ("S_") and its rollup ("SCR_"), and GitHub Actions'
// workflow runs ("WFR_") and workflows ("W_", card 146), all believed prefixes
// (docs/domain-checks.md C11). As in the pull request domain the prefix is
// a key and the repository in the ID must be the thing's. After parsing
// the ID, check the token's permissions before looking up the node so
// neither its existence nor its state affects a permission error. For an
// allowed read, a missing or hidden node is NOT_FOUND, including a Status
// or rollup of a commit with nothing of the relevant kinds reported.
func (r *Resolver) checkNode(ctx context.Context, id string) (found model.Node, ok bool, err error) {
	prefix, _, hasPrefix := strings.Cut(id, "_")
	if !hasPrefix {
		return nil, false, nil
	}
	switch ids.Kind(prefix) { //nolint:exhaustive // other kinds aren't this domain's
	case ids.CheckRun, ids.CheckSuite, ids.StatusContext, ids.WorkflowRun, ids.Workflow:
		found, err = r.checkEntityNode(ctx, ids.Kind(prefix), id)
	case ids.Status:
		found, err = r.commitStatusNode(ctx, id)
	case ids.StatusCheckRollup:
		found, err = r.rollupNode(ctx, id)
	case ids.BranchProtectionRule: // card 144
		found, err = r.ruleNode(ctx, id)
	case ids.PushAllowance, ids.BypassForcePushAllowance, ids.BypassPullRequestAllowance, ids.ReviewDismissalAllowance: // card 176
		found, err = r.allowanceNode(ctx, id)
	case ids.Ruleset: // card 231
		found, err = r.rulesetNode(ctx, id)
	case ids.RepositoryRule:
		found, err = r.rulesetRuleNode(ctx, id)
	case ids.RulesetBypassActor:
		found, err = r.rulesetBypassNode(ctx, id)
	case ids.MergeQueue: // card 257
		found, err = r.mergeQueueNode(ctx, id)
	case ids.MergeQueueEntry:
		found, err = r.queueEntryNode(ctx, id)
	case ids.EventAddedToMergeQueue, ids.EventRemovedFromMergeQueue:
		found, err = r.queueEventNode(ctx, ids.Kind(prefix), id)
	default:
		return nil, false, nil
	}
	return found, true, err
}

// checkEntityNode is node(id:) of a run, a suite, a status, a workflow run
// or a workflow: [0, repository, database ID]. An installation token needs
// checks read for the Actions ones too (believed: they are read through
// check suites).
func (r *Resolver) checkEntityNode(ctx context.Context, kind ids.Kind, id string) (model.Node, error) {
	_, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	need := needChecks
	if kind == ids.StatusContext {
		need = needStatuses
	}
	if err := r.requirePermissions(ctx, repoID, need); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, missing)
	}
	switch kind { //nolint:exhaustive // checkNode passes only these
	case ids.CheckRun:
		run, err := r.pulls.CheckRun(ctx, v, repoID, n)
		if err != nil {
			return nil, fail(err, missing)
		}
		return checkRunModel(run, repo.FullName())
	case ids.CheckSuite:
		s, err := r.pulls.CheckSuite(ctx, v, repoID, n)
		if err != nil {
			return nil, fail(err, missing)
		}
		return checkSuiteModel(s)
	case ids.WorkflowRun, ids.Workflow:
		return r.actionsNode(ctx, kind, repoID, n, repo.FullName(), missing)
	}
	st, err := r.pulls.StatusByID(ctx, v, repoID, n)
	if err != nil {
		return nil, fail(err, missing)
	}
	commit, err := r.commit(ctx, repoID, st.SHA)
	if err != nil {
		return nil, err
	}
	return statusContextModel(st, commit)
}

// commitStatusNode is node(id:) of a commit's Status.
func (r *Resolver) commitStatusNode(ctx context.Context, id string) (model.Node, error) {
	repoID, sha, err := ids.ParseStatusNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if err := r.requirePermissions(ctx, repoID, needStatuses); err != nil {
		return nil, err
	}
	commit, err := r.commitOfNode(ctx, repoID, sha, id)
	if err != nil {
		return nil, err
	}
	st, err := commitResolver{r: r}.Status(ctx, commit)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, notFound("Could not resolve to a node with the global id of '%s'.", id)
	}
	return st, nil
}

// rollupNode is node(id:) of a commit's rollup.
func (r *Resolver) rollupNode(ctx context.Context, id string) (model.Node, error) {
	repoID, sha, err := ids.ParseStatusCheckRollupNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if public, err := r.isPublic(ctx, repoID); err != nil {
		return nil, err
	} else if !public {
		if err := requireRollupPermissions(ctx, "StatusCheckRollup"); err != nil {
			return nil, err
		}
	}
	commit, err := r.commitOfNode(ctx, repoID, sha, id)
	if err != nil {
		return nil, err
	}
	ru, err := r.rollup(ctx, repoID, sha, commit)
	if err != nil {
		return nil, err
	}
	if ru == nil {
		return nil, notFound("Could not resolve to a node with the global id of '%s'.", id)
	}
	return ru, nil
}

// commitOfNode is the commit a Status's or rollup's ID names, NOT_FOUND if
// the viewer can't see it.
func (r *Resolver) commitOfNode(ctx context.Context, repoID int64, sha, id string) (*model.Commit, error) {
	c, err := r.pulls.Commit(ctx, viewerOf(ctx), repoID, sha)
	if err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return commitModel(c), nil
}

// malformedNode is NOT_FOUND for an ID of the domain that doesn't decode, in
// the pull request domain's words.
func malformedNode(err error, id string) error {
	if errors.Is(err, ids.ErrNodeTemplate) {
		return notFound("Invalid global ID template")
	}
	return notFound("Could not resolve to a node with the global id of '%s'", id)
}

// actionsNode is node(id:) of a workflow run or a workflow (card 146).
func (r *Resolver) actionsNode(ctx context.Context, kind ids.Kind, repoID, n int64, repo, missing string) (model.Node, error) {
	v := viewerOf(ctx)
	if kind == ids.Workflow {
		w, err := r.pulls.Workflow(ctx, v, repoID, n)
		if err != nil {
			return nil, fail(err, missing)
		}
		if w.Idle {
			return nil, notImplementedArg("a fork's workflow that has never run, whose state isn't known (docs/actions.md, open question A33)")
		}
		return workflowModel(w, repo), nil
	}
	s, err := r.pulls.WorkflowRunSuite(ctx, v, repoID, n)
	if err != nil {
		return nil, fail(err, missing)
	}
	m, err := checkSuiteModel(s)
	if err != nil {
		return nil, err
	}
	return m.WorkflowRun, nil
}
