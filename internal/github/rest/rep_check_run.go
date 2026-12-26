package rest

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Check run representations follow the pinned descriptions, not a capture.
func (x *exchange) checkRunURL(repo string, id int64) string {
	return x.repoAPI(repo) + "/check-runs/" + strconv.FormatInt(id, 10)
}

// checkPullObj is the check-run schema's minimal PR, not the full pull. Its head is
// in head, which for a check is the pull request's own repository (forks aren't
// detected), and for a workflow run the run's.
func (x *exchange) checkPullObj(p prproj.Pull, head orgproj.Repo) *obj {
	repoObj := func(r orgproj.Repo) *obj {
		return newObj().set("id", r.ID).set("url", x.repoAPI(r.FullName())).set("name", r.Name)
	}
	return newObj().set("id", p.ID).set("number", p.Number).set("url", x.repoAPI(p.Repository.FullName())+"/pulls/"+strconv.Itoa(p.Number)).
		set("head", newObj().set("ref", p.HeadBranch).set("sha", p.HeadSHA).set("repo", repoObj(head))).
		set("base", newObj().set("ref", p.BaseBranch).set("sha", p.BaseSHA).set("repo", repoObj(p.Repository)))
}

// annotationBlob uses the actual git blob at the checked commit, so the
// annotation's API link goes back to an object the twin can serve. The
// description's example uses the Git Data API. Its link for a path without
// a blob is not specified; refuse that representation instead of inventing
// a SHA or URL.
func (x *exchange) annotationBlob(r orgproj.Repo, g prproj.GitObjects, c *gitmodel.Commit, path string) (string, error) {
	e, ok, err := entryAt(g.Store, c, path)
	if err != nil {
		return "", err
	}
	if !ok || e.mode.Kind() != gitmodel.KindBlob {
		return "", x.notImplemented("blob_href for a check annotation without a blob at its path")
	}
	return x.objectURL(r.FullName(), gitmodel.KindBlob, e.sha), nil
}

// checkRunObj is a check run, for its own reads and for the payloads of its
// webhooks.
func (s *service) checkRunObj(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, run prproj.CheckRun) (*obj, error) {
	app, err := s.appObj(x, run.App, nil)
	if err != nil {
		return nil, err
	}
	pulls, err := s.pulls.CheckRunPulls(ctx, v, run)
	if err != nil {
		return nil, fmt.Errorf("check run pull requests: %w", err)
	}
	prs := make([]*obj, 0, len(pulls))
	for _, p := range pulls {
		prs = append(prs, x.checkPullObj(p, r))
	}
	api := x.checkRunURL(r.FullName(), run.ID)
	output := newObj().set("title", optString(run.Output.Title)).set("summary", optString(run.Output.Summary)).
		set("text", optString(run.Output.Text)).set("annotations_count", run.Output.AnnotationsCount).set("annotations_url", api+"/annotations")
	// An Actions job's page is under its workflow run, and it links there
	// unless told otherwise (believed, card 146); another App's run links to
	// the App's homepage (the create body's description).
	html := webURL + r.FullName() + "/runs/" + strconv.FormatInt(run.ID, 10)
	if run.WorkflowRunID != 0 {
		html = jobPage(r.FullName(), run.WorkflowRunID, run.ID)
	}
	details := run.DetailsURL
	switch {
	case details != nil:
	case run.WorkflowRunID != 0:
		details = &html
	default:
		details = run.App.URL
	}
	var conclusion any
	if run.Conclusion != "" {
		conclusion = string(run.Conclusion)
	}
	return newObj().set("id", run.ID).set("head_sha", run.HeadSHA).set("node_id", run.NodeID()).
		set("external_id", optString(run.ExternalID)).set("url", api).
		set("html_url", html).
		set("details_url", optString(details)).set("status", string(run.Status)).set("conclusion", conclusion).
		set("started_at", optTimestamp(run.StartedAt)).set("completed_at", optTimestamp(run.CompletedAt)).
		set("output", output).set("name", run.Name).set("check_suite", newObj().set("id", run.SuiteID)).
		set("app", app).set("pull_requests", prs), nil
}

func (s *service) checkRunResponse(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, run prproj.CheckRun) (*oas.CheckRun, error) {
	o, err := s.checkRunObj(ctx, x, v, r, run)
	if err != nil {
		return nil, err
	}
	var out oas.CheckRun
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *service) checkAnnotations(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, sha string, annotations []prproj.CheckAnnotation) ([]oas.CheckAnnotation, error) {
	if len(annotations) == 0 {
		return []oas.CheckAnnotation{}, nil
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	c, ok := g.Commit(sha)
	if !ok {
		return nil, fmt.Errorf("check annotations: %w: commit %s", errWrittenMissing, sha)
	}
	objs := make([]*obj, 0, len(annotations))
	for _, a := range annotations {
		href, err := x.annotationBlob(r, g, c, a.Path)
		if err != nil {
			return nil, err
		}
		objs = append(objs, newObj().set("path", a.Path).set("start_line", a.StartLine).set("end_line", a.EndLine).
			set("start_column", a.StartColumn).set("end_column", a.EndColumn).set("annotation_level", string(a.Level)).
			set("title", optString(a.Title)).set("message", a.Message).set("raw_details", optString(a.RawDetails)).set("blob_href", href))
	}
	return decodeAll[oas.CheckAnnotation](objs)
}
