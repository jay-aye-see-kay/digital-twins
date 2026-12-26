package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// ChecksCreateSuite follows the two success statuses in the pin: 201 for
// a new suite, 200 (without another event) if the App already has one on
// that SHA. The check and the append run inside the same simulation lock.
func (s *service) ChecksCreateSuite(ctx context.Context, req *oas.ChecksCreateSuiteReq, params oas.ChecksCreateSuiteParams) (oas.ChecksCreateSuiteRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !fullSHA.MatchString(req.HeadSha) {
		return nil, x.notImplemented("creating a check suite without its head's full SHA")
	}
	unknownSHA := func() error { return x.fail(http.StatusUnprocessableEntity, msgNoCommitFound+req.HeadSha) }
	c, err := s.pulls.Commit(ctx, v, r.ID, req.HeadSha)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, unknownSHA()
	}
	if err != nil {
		return nil, fmt.Errorf("check suite head commit: %w", err)
	}
	app, err := s.reader.AppBySlug(ctx, x.cred.Installation.App)
	if err != nil {
		return nil, fmt.Errorf("check suite App: %w", err)
	}
	if _, err := s.appObj(x, app, nil); err != nil {
		return nil, err
	}
	existing, err := s.pulls.CheckSuiteFor(ctx, v, r.ID, app.ID, c.SHA)
	if err == nil {
		out, err := s.checkSuiteResponse(ctx, x, v, r, c, existing)
		return (*oas.ChecksCreateSuiteOK)(out), err
	}
	if !errors.Is(err, prproj.ErrNotFound) {
		return nil, checkReadError(x, err)
	}
	p := prdomain.CheckSuiteCreated{Repo: r.FullName(), HeadSHA: c.SHA}
	refused := x.checkSuiteWriteRefusals()
	refused.reference = unknownSHA // the domain excludes synthetic test merges
	ev, err := s.commandEvent(x, v, p, refused)
	if err != nil {
		return nil, err
	}
	suite, err := s.pulls.CheckSuite(ctx, v, r.ID, ids.Child(ev.Seq, 1))
	if err != nil {
		return nil, checkReadError(x, err)
	}
	out, err := s.checkSuiteResponse(ctx, x, v, r, c, suite)
	return (*oas.ChecksCreateSuiteCreated)(out), err
}

// ChecksRerequestRun resets its suite, not the run itself, per the pinned
// operation. The 403 for another App is specified; its wording is believed.
func (s *service) ChecksRerequestRun(ctx context.Context, params oas.ChecksRerequestRunParams) (oas.ChecksRerequestRunRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.suiteWriteRepo(ctx, x, v, params.Owner, params.Repo, orgdomain.Write)
	if err != nil {
		return nil, err
	}
	p := prdomain.CheckRunRerequested{Repo: r.FullName(), Run: params.CheckRunID}
	if err := s.command(x, v, p, x.checkSuiteWriteRefusals()); err != nil {
		return nil, err
	}
	return &oas.EmptyObject{}, nil
}

// ChecksRerequestSuite answers 201 with the pinned empty-object schema. A suite of GitHub
// Actions' is a workflow run, which is run again, all its jobs (believed,
// docs/actions.md#re-running), for a person: an App has suites of its own to rerequest.
func (s *service) ChecksRerequestSuite(ctx context.Context, params oas.ChecksRerequestSuiteParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.suiteWriteRepo(ctx, x, v, params.Owner, params.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	if x.cred.Installation == nil {
		suite, err := s.pulls.CheckSuite(ctx, v, r.ID, int64(params.CheckSuiteID))
		if err != nil {
			return checkReadError(x, err)
		}
		if suite.WorkflowRun != nil {
			return s.command(x, v, prdomain.WorkflowRunRerequested{Repo: r.FullName(), Run: suite.WorkflowRun.ID}, x.rerunRefusals())
		}
	}
	p := prdomain.CheckSuiteRerequested{Repo: r.FullName(), Suite: int64(params.CheckSuiteID)}
	return s.command(x, v, p, x.checkSuiteWriteRefusals())
}

// ChecksSetSuitesPreferences applies the entire request as one cause. The
// response is read back from the projection, not echoed from the request.
func (s *service) ChecksSetSuitesPreferences(ctx context.Context, req *oas.ChecksSetSuitesPreferencesReq, params oas.ChecksSetSuitesPreferencesParams) (*oas.CheckSuitePreference, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.suiteWriteRepo(ctx, x, v, params.Owner, params.Repo, orgdomain.Admin)
	if err != nil {
		return nil, err
	}
	if len(req.AutoTriggerChecks) > 0 {
		p := prdomain.CheckSuitePreferencesSet{Repo: r.FullName()}
		for _, item := range req.AutoTriggerChecks {
			p.AutoTriggerChecks = append(p.AutoTriggerChecks, prdomain.AutoTrigger{AppID: int64(item.AppID), Setting: item.Setting})
		}
		refused := x.checkSuiteWriteRefusals()
		refused.reference = x.unrecorded("check suite preferences for an unknown App")
		if err := s.command(x, v, p, refused); err != nil {
			return nil, err
		}
	}
	prefs, err := s.pulls.CheckSuitePreferences(ctx, v, r.ID)
	if err != nil {
		return nil, fmt.Errorf("read back check suite preferences: %w", err)
	}
	items := make([]*obj, 0, len(prefs))
	for _, pref := range prefs {
		items = append(items, newObj().set("app_id", pref.AppID).set("setting", pref.Setting))
	}
	o := newObj().set("preferences", newObj().set("auto_trigger_checks", items)).set("repository", x.simpleRepoObj(r))
	var out oas.CheckSuitePreference
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *service) suiteWriteRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string, role orgdomain.Permission) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	if x.cred.Installation == nil {
		if !r.Permission.AtLeast(role) {
			return r, x.notFound() // believed, as for repository writes
		}
		if err := x.requireScope(x.notFound, repoScopes(r)...); err != nil {
			return r, err
		}
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

func (x *exchange) checkSuiteWriteRefusals() refusals {
	return refusals{
		reference:  x.notFound,
		notAllowed: x.unrecorded("check suite permission or repository state"),
		invalid:    x.unrecorded("invalid check suite command"),
		cases: []refusalCase{
			{err: prdomain.ErrCheckPermission, answer: x.bot},
			{err: prdomain.ErrCheckRerequestApp, answer: x.bot},
			{err: prdomain.ErrCheckUnmodelled, detail: func(err error) error { return x.notImplemented(err.Error()) }},
		},
	}
}
