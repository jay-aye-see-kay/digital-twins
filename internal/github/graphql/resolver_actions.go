package graphql

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// GitHub Actions' workflow runs, workflows and job steps (card 146,
// docs/checks.md), from Actions' check suites and runs. Believed from the
// pinned schema's docs: no capture has one yet (card 147). WorkflowRun's
// deployment and file fields are the Actions milestone's.

// actionsJobPath is an Actions job's page: GitHub's check run of a job is
// the job, under its workflow run (believed).
func actionsJobPath(repo string, runID, jobID int64) string {
	return workflowRunPath(repo, runID) + "/job/" + strconv.FormatInt(jobID, 10)
}

// workflowRunPath is a workflow run's page.
func workflowRunPath(repo string, runID int64) string {
	return "/" + repo + "/actions/runs/" + strconv.FormatInt(runID, 10)
}

// workflowModel is a workflow as GraphQL shows it. Its page is its file's
// name under the repository's actions (believed). Its state is ACTIVE: no
// event disables a workflow (enabling and disabling are the Actions API's,
// a later milestone), so every workflow the twin has is active.
func workflowModel(w prproj.Workflow, repo string) *model.Workflow {
	p := "/" + repo + "/actions/workflows/" + url.PathEscape(path.Base(w.Path))
	return &model.Workflow{
		ID: w.NodeID(), DatabaseID: intp(w.ID), Name: w.Name, State: model.WorkflowStateActive,
		CreatedAt: timestamp(w.CreatedAt), UpdatedAt: timestamp(w.CreatedAt),
		ResourcePath: p, URL: webURL + strings.TrimPrefix(p, "/"),
	}
}

// workflowRunModel is the workflow run a suite is, with suite as its
// checkSuite. Its times are the suite's (believed).
func workflowRunModel(w prproj.WorkflowRun, suite *model.CheckSuite) *model.WorkflowRun {
	p := workflowRunPath(w.Repo, w.ID)
	title := w.DisplayTitle
	return &model.WorkflowRun{
		ID: w.NodeID(), DatabaseID: intp(w.ID), RunNumber: w.RunNumber, RunAttempt: w.RunAttempt,
		Event: w.Event, DisplayTitle: &title, CheckSuite: suite, Workflow: workflowModel(w.Workflow, w.Repo),
		CreatedAt: suite.CreatedAt, UpdatedAt: suite.UpdatedAt,
		ResourcePath: p, URL: webURL + strings.TrimPrefix(p, "/"),
	}
}

func (r *Resolver) Workflow() exec.WorkflowResolver { return workflowResolver{r: r} }

type workflowResolver struct {
	UnimplementedWorkflow
	r *Resolver
}

// Runs are the workflow's runs, by when they were created, newest first unless
// asked otherwise (the schema's default), ties by ID (docs/actions.md#the-lists).
func (wr workflowResolver) Runs(ctx context.Context, obj *model.Workflow, after, before *string, first, last *int, orderBy *model.WorkflowRunOrder) (*model.WorkflowRunConnection, error) {
	kind, repoID, id, err := ids.ParseRepoNode(obj.ID)
	if err != nil || kind != ids.Workflow {
		return nil, fmt.Errorf("%w: %q is not a workflow's node ID", ErrUnexpected, obj.ID)
	}
	oldest := orderBy != nil && orderBy.Direction == model.OrderDirectionAsc
	return serveConn(ctx, prArgs(first, last, after, before, "runs"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.CheckSuite], error) {
			runs, err := wr.r.pulls.WorkflowRuns(ctx, viewerOf(ctx), repoID, prproj.WorkflowRunFilter{WorkflowID: id}, oldest, p)
			if errors.Is(err, prproj.ErrNotFound) {
				err = fail(err, "Could not resolve to a Workflow.")
			}
			return runs, err
		},
		plainConn[model.WorkflowRunEdge, model.WorkflowRunConnection](func(s prproj.CheckSuite) (*model.WorkflowRun, error) {
			m, err := checkSuiteModel(s)
			if err != nil {
				return nil, err
			}
			return m.WorkflowRun, nil
		}))
}

// Steps are an Actions job's steps by number, with positional cursors;
// number keeps the step with that number. Another App's run has none
// (the checks API takes no steps). secondsToCompletion is from its start to
// its completion, null until both are known (believed).
func (cr checkRunResolver) Steps(ctx context.Context, obj *model.CheckRun, after, before *string, first, last, number *int) (*model.CheckStepConnection, error) {
	run, _, err := cr.r.checkRunOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	steps, err := cr.r.pulls.CheckRunSteps(ctx, viewerOf(ctx), run.RepoID, run.ID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a CheckRun.")
	}
	if number != nil {
		kept := []prproj.CheckStep{}
		for _, s := range steps {
			if s.Number == *number {
				kept = append(kept, s)
			}
		}
		steps = kept
	}
	return serveConn(ctx, prArgs(first, last, after, before, "steps"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.CheckStep], error) {
			return projection.PaginatePositions(steps, p)
		},
		plainConn[model.CheckStepEdge, model.CheckStepConnection](checkStepModel))
}

func checkStepModel(s prproj.CheckStep) (*model.CheckStep, error) {
	status := model.CheckStatusState(strings.ToUpper(string(s.Status)))
	if !status.IsValid() {
		return nil, fmt.Errorf("%w: check step status %q", ErrUnexpected, s.Status)
	}
	conclusion, err := checkConclusion(s.Conclusion)
	if err != nil {
		return nil, err
	}
	out := &model.CheckStep{
		Name: s.Name, Number: s.Number, Status: status, Conclusion: conclusion, ExternalID: s.ExternalID,
		StartedAt: optionalTimestamp(s.StartedAt), CompletedAt: optionalTimestamp(s.CompletedAt),
	}
	if s.StartedAt != nil && s.CompletedAt != nil {
		secs := int(s.CompletedAt.Sub(*s.StartedAt).Seconds())
		out.SecondsToCompletion = &secs
	}
	return out, nil
}
