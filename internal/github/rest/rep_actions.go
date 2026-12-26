package rest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// GitHub Actions' workflow runs, jobs and workflows (card 300), for their own
// reads, for the lists of them and for the payloads of their webhooks. How sure
// each value is stands in docs/actions.md#reading-it. TestActionsBodiesMatchPublic
// compares them with those of public repositories.

// workflowRunURL is a run's API URL, which its jobs name too.
func (x *exchange) workflowRunURL(repo string, id int64) string {
	return x.repoAPI(repo) + "/actions/runs/" + strconv.FormatInt(id, 10)
}

// attemptPath is what an attempt has under its run's address.
func attemptPath(attempt int) string { return "/attempts/" + strconv.Itoa(attempt) }

// workflowAttemptObj is workflowRunObj for an attempt asked for by its number, whose own
// jobs its jobs_url names (observed), and whose own logs its logs_url (believed).
func (s *service) workflowAttemptObj(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, suite prproj.CheckSuite, pulls []prproj.Pull) (*obj, error) {
	o, err := s.workflowRunObj(ctx, x, v, r, suite, pulls)
	if err != nil {
		return nil, err
	}
	api := x.workflowRunURL(r.FullName(), suite.WorkflowRun.ID) + attemptPath(suite.WorkflowRun.RunAttempt)
	return o.set("jobs_url", api+"/jobs").set("logs_url", api+"/logs"), nil
}

// workflowRunObj is the workflow run a check suite is, in the attempt it was read in.
// pulls are its pull_requests (prproj.Reader.WorkflowRunPulls), none for
// exclude_pull_requests.
func (s *service) workflowRunObj(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, suite prproj.CheckSuite, pulls []prproj.Pull) (*obj, error) {
	run := suite.WorkflowRun
	if run.HeadRepository == nil {
		return nil, x.notImplemented("the head_repository of a workflow run whose branch is in a repository that is deleted, that the viewer can't see, or that the twin can't tell")
	}
	c, err := s.pulls.Commit(ctx, v, r.ID, suite.HeadSHA)
	if err != nil {
		return nil, fmt.Errorf("workflow run head commit: %w", err)
	}
	actor, err := s.reader.AccountByID(ctx, suite.TriggerActorID, orgproj.KindUser, orgproj.KindBot)
	if err != nil {
		return nil, fmt.Errorf("workflow run actor: %w", err)
	}
	asked := actor
	if run.TriggeringActorID != suite.TriggerActorID {
		if asked, err = s.reader.AccountByID(ctx, run.TriggeringActorID, orgproj.KindUser, orgproj.KindBot); err != nil {
			return nil, fmt.Errorf("workflow run triggering actor: %w", err)
		}
	}
	prs := make([]*obj, 0, len(pulls))
	for _, p := range pulls {
		prs = append(prs, x.checkPullObj(p, r))
	}
	var conclusion any
	if suite.Conclusion != "" {
		conclusion = string(suite.Conclusion)
	}
	id, repo := strconv.FormatInt(run.ID, 10), x.repoAPI(r.FullName())
	api := x.workflowRunURL(r.FullName(), run.ID)
	var previous any
	if run.RunAttempt > 1 {
		previous = api + attemptPath(run.RunAttempt-1)
	}
	return newObj().set("id", run.ID).set("name", run.Name).set("node_id", run.NodeID()).
		set("head_branch", optString(suite.HeadBranch)).set("head_sha", suite.HeadSHA).set("path", run.Workflow.Path).
		set("display_title", run.DisplayTitle).set("run_number", run.RunNumber).set("event", run.Event).
		set("status", string(suite.Status)).set("conclusion", conclusion).set("workflow_id", run.Workflow.ID).
		set("check_suite_id", suite.ID).set("check_suite_node_id", suite.NodeID()).
		set("url", api).set("html_url", webURL+r.FullName()+"/actions/runs/"+id).set("pull_requests", prs).
		set("created_at", timestamp(suite.CreatedAt)).set("updated_at", timestamp(suite.UpdatedAt)).
		set("actor", x.simpleUser(actor.Actor)).set("run_attempt", run.RunAttempt).
		// A plan can't say that a job came from a reusable workflow.
		set("referenced_workflows", []*obj{}).
		set("run_started_at", timestamp(run.StartedAt)).set("triggering_actor", x.simpleUser(asked.Actor)).
		set("jobs_url", api+"/jobs").set("logs_url", api+"/logs").
		set("check_suite_url", repo+"/check-suites/"+strconv.FormatInt(suite.ID, 10)).
		set("artifacts_url", api+"/artifacts").set("cancel_url", api+"/cancel").set("rerun_url", api+"/rerun").
		set("previous_attempt_url", previous).set("workflow_url", x.workflowURL(r.FullName(), run.Workflow.ID)).
		set("head_commit", suiteCommit(c)).
		set("repository", x.simpleRepoObj(r)).set("head_repository", x.simpleRepoObj(*run.HeadRepository)), nil
}

// workflowJobObj is a job, which is a check run with its ID.
func (x *exchange) workflowJobObj(r orgproj.Repo, j prproj.Job) (*obj, error) {
	if j.Labels == nil {
		return nil, x.notImplemented("the labels of a matrix skipped or cancelled before it was expanded, whose jobs run on different ones (A21)")
	}
	var conclusion any
	if j.Conclusion != "" {
		conclusion = string(j.Conclusion)
	}
	steps := make([]*obj, 0, len(j.Steps))
	for _, st := range j.Steps {
		var ended any
		if st.Conclusion != "" {
			ended = string(st.Conclusion)
		}
		steps = append(steps, newObj().set("name", st.Name).set("status", string(st.Status)).set("conclusion", ended).
			set("number", st.Number).set("started_at", optTimestamp(st.StartedAt)).set("completed_at", optTimestamp(st.CompletedAt)))
	}
	id, run := strconv.FormatInt(j.ID, 10), x.workflowRunURL(r.FullName(), j.Run.ID)
	o := newObj().set("id", j.ID).set("run_id", j.Run.ID).set("workflow_name", j.Run.Name).
		set("head_branch", optString(j.HeadBranch)).set("run_url", run).set("run_attempt", j.Attempt).
		set("node_id", j.NodeID()).set("head_sha", j.HeadSHA).set("url", x.repoAPI(r.FullName())+"/actions/jobs/"+id).
		set("html_url", jobPage(r.FullName(), j.Run.ID, j.ID)).
		set("status", string(j.Status)).set("conclusion", conclusion).set("created_at", timestamp(j.CreatedAt)).
		set("started_at", optTimestamp(j.StartedAt)).set("completed_at", optTimestamp(j.CompletedAt)).
		set("name", j.Name).set("steps", steps).set("check_run_url", x.checkRunURL(r.FullName(), j.ID)).
		set("labels", j.Labels).set("runner_id", nil).set("runner_name", nil).
		set("runner_group_id", nil).set("runner_group_name", nil)
	if j.Runner != nil {
		o.set("runner_id", j.Runner.ID).set("runner_name", j.Runner.Name).
			set("runner_group_id", j.Runner.GroupID).set("runner_group_name", j.Runner.GroupName)
		if j.Copied && j.Runner.GroupID == 0 { // GitHub's own (observed, docs/public-ci.md)
			o.set("runner_group_id", nil)
		}
	}
	return o, nil
}

// jobPage is a job's page, under its run.
func jobPage(repo string, run, job int64) string {
	return webURL + repo + "/actions/runs/" + strconv.FormatInt(run, 10) + "/job/" + strconv.FormatInt(job, 10)
}

func (x *exchange) workflowURL(repo string, id int64) string {
	return x.repoAPI(repo) + "/actions/workflows/" + strconv.FormatInt(id, 10)
}

// workflowObj is a workflow, all of it believed: no answer with one was seen. Its
// times are written as the description's examples are, with milliseconds in the
// reader's time zone.
func (s *service) workflowObj(ctx context.Context, x *exchange, r orgproj.Repo, w prproj.Workflow) (*obj, error) {
	name, err := s.pulls.WorkflowName(ctx, w)
	switch {
	case errors.Is(err, prproj.ErrNameUnknown):
		return nil, x.notImplemented(err.Error())
	case err != nil:
		return nil, fmt.Errorf("workflow name: %w", err)
	}
	if w.Idle {
		return nil, x.notImplemented("the state of " + w.Path + ", a fork's workflow that has never run (docs/actions.md, open question A33)")
	}
	zone, err := s.zoneOf(ctx, x.viewer)
	if err != nil {
		return nil, err
	}
	page := webURL + r.FullName()
	o := newObj().set("id", w.ID).set("node_id", w.NodeID()).set("name", name).set("path", w.Path).
		set("state", string(w.State)).set("created_at", localTimestamp(w.CreatedAt, zone)).set("updated_at", localTimestamp(w.UpdatedAt, zone)).
		set("url", x.workflowURL(r.FullName(), w.ID)).
		set("html_url", page+"/blob/"+escapedPath(r.DefaultBranch)+"/"+escapedPath(w.Path)).
		set("badge_url", page+"/workflows/"+url.PathEscape(name)+"/badge.svg")
	if w.DeletedAt != nil {
		o.set("deleted_at", localTimestamp(*w.DeletedAt, zone))
	}
	return o, nil
}
