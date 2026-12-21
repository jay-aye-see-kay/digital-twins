package graphql

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Check runs, their annotations and steps, and check suites as GraphQL
// reads them (card 142, docs/checks.md), from card 140's runs and card
// 141's suites. Believed from the schema's docs and the REST operations
// reading the same: no capture has a check run yet (card 147).

func (r *Resolver) CheckRun() exec.CheckRunResolver { return checkRunResolver{r: r} }

func (r *Resolver) CheckSuite() exec.CheckSuiteResolver { return checkSuiteResolver{r: r} }

// checkRunPath is a run's page on the web, as REST's html_url.
func checkRunPath(repo string, id int64) string {
	return "/" + repo + "/runs/" + strconv.FormatInt(id, 10)
}

// checkRunModel is a check run as GraphQL shows it; repo is its
// repository's full name. detailsUrl is the one given, else the App's
// homepage, as REST's details_url (believed, C11). url and permalink are
// its page, as REST's html_url (believed). Its suite, repository,
// annotations and steps are read when asked for.
func checkRunModel(run prproj.CheckRun, repo string) (*model.CheckRun, error) {
	status := model.CheckStatusState(strings.ToUpper(string(run.Status)))
	if !status.IsValid() {
		return nil, fmt.Errorf("%w: check run status %q", ErrUnexpected, run.Status)
	}
	conclusion, err := checkConclusion(run.Conclusion)
	if err != nil {
		return nil, err
	}
	details := run.DetailsURL
	if details == nil {
		details = run.App.URL
	}
	path := checkRunPath(repo, run.ID)
	return &model.CheckRun{
		ID: run.NodeID(), DatabaseID: intp(run.ID), Name: run.Name, Status: status, Conclusion: conclusion,
		StartedAt: optionalTimestamp(run.StartedAt), CompletedAt: optionalTimestamp(run.CompletedAt),
		DetailsURL: details, ExternalID: run.ExternalID,
		Title: run.Output.Title, Summary: run.Output.Summary, Text: run.Output.Text,
		URL: webURL + strings.TrimPrefix(path, "/"), Permalink: webURL + strings.TrimPrefix(path, "/"), ResourcePath: path,
	}, nil
}

// checkConclusion is a run's or suite's conclusion as GraphQL's enum, nil
// for none.
func checkConclusion(c prdomain.CheckConclusion) (*model.CheckConclusionState, error) {
	if c == "" {
		return nil, nil //nolint:nilnil // no conclusion until completed
	}
	m := model.CheckConclusionState(strings.ToUpper(string(c)))
	if !m.IsValid() {
		return nil, fmt.Errorf("%w: check conclusion %q", ErrUnexpected, c)
	}
	return &m, nil
}

// checkRunOf reads the run a model holds again, as the viewer sees it now,
// with its repository's full name.
func (r *Resolver) checkRunOf(ctx context.Context, nodeID string) (prproj.CheckRun, string, error) {
	k, repoID, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || k != ids.CheckRun {
		return prproj.CheckRun{}, "", fmt.Errorf("%w: %q is not a check run's node ID", ErrUnexpected, nodeID)
	}
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return prproj.CheckRun{}, "", fail(err, "Could not resolve to a Repository.")
	}
	run, err := r.pulls.CheckRun(ctx, v, repoID, id)
	if err != nil {
		return prproj.CheckRun{}, "", fail(err, "Could not resolve to a CheckRun.")
	}
	return run, repo.FullName(), nil
}

type checkRunResolver struct {
	UnimplementedCheckRun
	r *Resolver
}

// CheckSuite is the suite the run is in.
func (cr checkRunResolver) CheckSuite(ctx context.Context, obj *model.CheckRun) (*model.CheckSuite, error) {
	run, _, err := cr.r.checkRunOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	s, err := cr.r.pulls.CheckSuite(ctx, viewerOf(ctx), run.RepoID, run.SuiteID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a CheckSuite.")
	}
	return checkSuiteModel(s)
}

// Repository is the run's repository.
func (cr checkRunResolver) Repository(ctx context.Context, obj *model.CheckRun) (*model.Repository, error) {
	return cr.r.repositoryOfNode(ctx, obj.ID, ids.CheckRun)
}

// Annotations are the run's annotations in the order its events gave them
// (believed, C10), with positional cursors. blobUrl is the file's page at
// the run's commit, its path escaped as a pull request file's blob_url is
// (believed: REST's blob_href is an API link to the blob instead).
// Annotations have no ID of their own, so databaseId and fullDatabaseId
// are not implemented.
func (cr checkRunResolver) Annotations(ctx context.Context, obj *model.CheckRun, after, before *string, first, last *int) (*model.CheckAnnotationConnection, error) {
	run, repo, err := cr.r.checkRunOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	all, err := cr.r.pulls.CheckRunAnnotations(ctx, viewerOf(ctx), run.RepoID, run.ID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a CheckRun.")
	}
	blob := webURL + repo + "/blob/" + run.HeadSHA + "/"
	return serveConn(ctx, prArgs(first, last, after, before, "annotations"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.CheckAnnotation], error) {
			return projection.PaginatePositions(all, p)
		},
		plainConn[model.CheckAnnotationEdge, model.CheckAnnotationConnection](func(a prproj.CheckAnnotation) (*model.CheckAnnotation, error) {
			level := model.CheckAnnotationLevel(strings.ToUpper(string(a.Level)))
			if !level.IsValid() {
				return nil, fmt.Errorf("%w: annotation level %q", ErrUnexpected, a.Level)
			}
			return &model.CheckAnnotation{
				AnnotationLevel: &level, BlobURL: blob + url.PathEscape(a.Path), Path: a.Path,
				Message: a.Message, Title: a.Title, RawDetails: a.RawDetails,
				Location: &model.CheckAnnotationSpan{
					Start: &model.CheckAnnotationPosition{Line: a.StartLine, Column: a.StartColumn},
					End:   &model.CheckAnnotationPosition{Line: a.EndLine, Column: a.EndColumn},
				},
			}, nil
		}))
}

// Steps are an Actions job's steps. Every run the twin has is an App's,
// made through the checks API, which takes no steps, so the list is empty
// (believed; Actions' jobs are card 146's).
func (cr checkRunResolver) Steps(ctx context.Context, obj *model.CheckRun, after, before *string, first, last, _ *int) (*model.CheckStepConnection, error) {
	if _, _, err := cr.r.checkRunOf(ctx, obj.ID); err != nil {
		return nil, err
	}
	return serveConn(ctx, prArgs(first, last, after, before, "steps"), true,
		func(p projection.PageArgs) (projection.Paged[model.CheckStep], error) {
			return projection.PaginatePositions([]model.CheckStep{}, p)
		},
		plainConn[model.CheckStepEdge, model.CheckStepConnection](infallible(func(s model.CheckStep) *model.CheckStep { return &s })))
}

// checkSuiteModel is a check suite as GraphQL shows it; repo is its
// repository's full name. workflowRun is null: only GitHub Actions' suites
// have one, and the twin has none until card 146. Its App, branch, runs,
// commit, pull requests and repository are read when asked for.
func checkSuiteModel(s prproj.CheckSuite) (*model.CheckSuite, error) {
	out := &model.CheckSuite{
		ID: s.NodeID(), DatabaseID: intp(s.ID),
		CreatedAt: timestamp(s.CreatedAt), UpdatedAt: timestamp(s.UpdatedAt),
		WorkflowRun: nil,
	}
	if err := suiteState(s, out); err != nil {
		return nil, err
	}
	return out, nil
}

// checkSuiteOf reads the suite a model holds again, as the viewer sees it
// now.
func (r *Resolver) checkSuiteOf(ctx context.Context, nodeID string) (prproj.CheckSuite, error) {
	k, repoID, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || k != ids.CheckSuite {
		return prproj.CheckSuite{}, fmt.Errorf("%w: %q is not a check suite's node ID", ErrUnexpected, nodeID)
	}
	s, err := r.pulls.CheckSuite(ctx, viewerOf(ctx), repoID, id)
	if err != nil {
		return prproj.CheckSuite{}, fail(err, "Could not resolve to a CheckSuite.")
	}
	return s, nil
}

type checkSuiteResolver struct {
	UnimplementedCheckSuite
	r *Resolver
}

// App is the App whose suite it is, shown to whoever sees the suite, as
// REST's check run and suite bodies show it (believed).
func (sr checkSuiteResolver) App(ctx context.Context, obj *model.CheckSuite) (*model.App, error) {
	s, err := sr.r.checkSuiteOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	return appModel(s.App)
}

// Commit is the suite's head commit.
func (sr checkSuiteResolver) Commit(ctx context.Context, obj *model.CheckSuite) (*model.Commit, error) {
	s, err := sr.r.checkSuiteOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	return sr.r.commit(ctx, s.RepoID, s.HeadSHA)
}

// Repository is the suite's repository.
func (sr checkSuiteResolver) Repository(ctx context.Context, obj *model.CheckSuite) (*model.Repository, error) {
	return sr.r.repositoryOfNode(ctx, obj.ID, ids.CheckSuite)
}

// CheckRuns are the suite's runs, newest first as REST's
// checks/list-for-suite lists them, with positional cursors. filterBy's
// checkType is LATEST unless ALL is asked for (believed: REST's default);
// checkName, status, appId and the rest keep the runs that match, after
// the latest are taken, as REST's filters (believed). status and statuses
// both given keep the runs whose status is both (believed).
func (sr checkSuiteResolver) CheckRuns(ctx context.Context, obj *model.CheckSuite, after, before *string, filterBy *model.CheckRunFilter, first, last *int) (*model.CheckRunConnection, error) {
	s, err := sr.r.checkSuiteOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	repo, err := sr.r.reader.RepoByID(ctx, v, s.RepoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	f, keep, err := checkRunFilterOf(filterBy)
	if err != nil {
		return nil, err
	}
	runs, err := sr.r.pulls.CheckRunsForSuite(ctx, v, s.RepoID, s.ID, f)
	if err != nil {
		return nil, fail(err, "Could not resolve to a CheckSuite.")
	}
	runs = slices.DeleteFunc(runs, func(run prproj.CheckRun) bool { return !keep(run) })
	return serveConn(ctx, prArgs(first, last, after, before, "checkRuns"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.CheckRun], error) {
			return projection.PaginatePositions(runs, p)
		},
		plainConn[model.CheckRunEdge, model.CheckRunConnection](func(run prproj.CheckRun) (*model.CheckRun, error) {
			return checkRunModel(run, repo.FullName())
		}))
}

// checkRunFilterOf is a CheckRunFilter as the reader's filter, and what it
// keeps of the runs the reader returns.
func checkRunFilterOf(in *model.CheckRunFilter) (prproj.CheckRunFilter, func(prproj.CheckRun) bool, error) {
	all := func(prproj.CheckRun) bool { return true }
	if in == nil {
		return prproj.CheckRunFilter{}, all, nil
	}
	var f prproj.CheckRunFilter
	if in.CheckType != nil {
		f.All = *in.CheckType == model.CheckRunTypeAll
	}
	if in.CheckName != nil {
		if *in.CheckName == "" {
			// As REST's empty check_name: what it keeps isn't known.
			return f, nil, notImplementedArg(`CheckRunFilter.checkName: ""`)
		}
		f.Name = *in.CheckName
	}
	if in.AppID != nil && *in.AppID <= 0 {
		return f, nil, notImplementedArg("CheckRunFilter.appId must be positive")
	}
	// The schema gives statuses precedence over the singular status.
	statuses := in.Statuses
	if statuses == nil && in.Status != nil {
		statuses = []model.CheckStatusState{*in.Status}
	}
	if statuses != nil && len(statuses) == 0 {
		return f, nil, notImplementedArg("CheckRunFilter.statuses: []")
	}
	keep := func(run prproj.CheckRun) bool {
		if in.AppID != nil && int64(*in.AppID) != run.App.ID {
			return false
		}
		status := model.CheckStatusState(strings.ToUpper(string(run.Status)))
		if statuses != nil && !slices.Contains(statuses, status) {
			return false
		}
		if in.Conclusions != nil {
			c := model.CheckConclusionState(strings.ToUpper(string(run.Conclusion)))
			if run.Conclusion == "" || !slices.Contains(in.Conclusions, c) {
				return false
			}
		}
		return true
	}
	return f, keep, nil
}
