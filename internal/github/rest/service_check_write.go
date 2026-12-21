package rest

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// ChecksCreate accepts a commit's full SHA, not a resolved ref. The domain
// creates the implicit suite and supplies the defaults (status/times).
func (s *service) ChecksCreate(ctx context.Context, req *oas.ChecksCreateReq, params oas.ChecksCreateParams) (*oas.CheckRun, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := s.checkAppWritable(ctx, x, x.cred.Installation.App); err != nil {
		return nil, err
	}
	unknownSHA := func() error { return x.fail(http.StatusUnprocessableEntity, msgNoCommitFound+req.HeadSha) }
	if !fullSHA.MatchString(req.HeadSha) {
		return nil, unknownSHA()
	}
	// The domain still checks head_sha in the actual git store; the REST
	// store used to check annotation paths also has synthetic merge objects.
	refused := x.checkWriteRefusals()
	refused.reference = unknownSHA
	p := checkCreatePayload(r.FullName(), req)
	if err := s.checkAnnotationPaths(ctx, x, v, r, p.HeadSHA, p.Output); err != nil {
		return nil, err
	}
	ev, err := s.commandEvent(x, v, p, refused)
	if err != nil {
		return nil, err
	}
	return s.writtenCheckRun(ctx, x, v, r, ids.Database(ev.Seq))
}

// ChecksUpdate changes just the supplied fields; the domain enforces App
// ownership and appends any annotations from the patch.
func (s *service) ChecksUpdate(ctx context.Context, req *oas.ChecksUpdateReq, params oas.ChecksUpdateParams) (*oas.CheckRun, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	run, err := s.checkRun(ctx, x, v, r, params.CheckRunID)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(run.App.Slug, x.cred.Installation.App) {
		return nil, x.notFound()
	}
	if _, err := s.appObj(x, run.App, nil); err != nil {
		return nil, err
	}
	if req.Actions != nil && len(req.Actions) == 0 {
		return nil, x.notImplemented("clearing a check run's actions")
	}
	p := checkUpdatePayload(r.FullName(), run.ID, req)
	if err := s.checkAnnotationPaths(ctx, x, v, r, run.HeadSHA, p.Output); err != nil {
		return nil, err
	}
	if err := s.command(x, v, p, x.checkWriteRefusals()); err != nil {
		return nil, err
	}
	return s.writtenCheckRun(ctx, x, v, r, run.ID)
}

// checkAnnotationPaths refuses writes that would make the annotations list
// unrenderable. The domain still validates the annotation shape and limit.
func (s *service) checkAnnotationPaths(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, sha string, output *prdomain.CheckOutput) error {
	if output == nil || len(output.Annotations) == 0 || len(output.Annotations) > prdomain.MaxAnnotationsPerRequest {
		return nil
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return err
	}
	c, ok := g.Store.Commit(sha)
	if !ok {
		return x.fail(http.StatusUnprocessableEntity, msgNoCommitFound+sha)
	}
	for _, a := range output.Annotations {
		if a.Path == "" {
			continue // a missing required path is a domain validation error
		}
		if _, err := x.annotationBlob(r, g, c, a.Path); err != nil {
			return err
		}
	}
	return nil
}

// Refuse before appending if the App lacks the metadata required for the
// success representation, as appObj already does on reads.
func (s *service) checkAppWritable(ctx context.Context, x *exchange, slug string) error {
	a, err := s.reader.AppBySlug(ctx, slug)
	if err != nil {
		return fmt.Errorf("check run App: %w", err)
	}
	_, err = s.appObj(x, a, nil)
	return err
}

func (s *service) writtenCheckRun(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, id int64) (*oas.CheckRun, error) {
	run, err := s.pulls.CheckRun(ctx, v, r.ID, id)
	if err != nil {
		return nil, fmt.Errorf("read back the check run: %w", err)
	}
	return s.checkRunResponse(ctx, x, v, r, run)
}

func (x *exchange) checkWriteRefusals() refusals {
	invalid := func(field, message string) func() error {
		return func() error {
			return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceCheckRun, Code: codeInvalid, Field: field, Message: message})
		}
	}
	return refusals{
		reference:  x.notFound,
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgArchived) },
		invalid:    func() error { return x.fail(http.StatusUnprocessableEntity, msgValidationFailed) },
		cases: []refusalCase{
			{err: prdomain.ErrCheckNeedsApp, answer: func() error { return x.fail(http.StatusForbidden, msgCheckAppRequired) }},
			{err: prdomain.ErrCheckPermission, answer: x.bot},
			{err: prdomain.ErrCheckRunApp, answer: x.notFound},
			{err: prdomain.ErrCheckIncomplete, answer: invalid("conclusion", "A conclusion is required for a completed check run.")},
			{err: prdomain.ErrCheckConclusionStale, answer: invalid("conclusion", "Only GitHub can set a check run's conclusion to stale.")},
			{err: prdomain.ErrCheckTooManyAnnotations, answer: invalid("output.annotations", "At most 50 annotations are allowed per request.")},
			{err: prdomain.ErrCheckUnmodelled, detail: func(err error) error { return x.notImplemented(err.Error()) }},
		},
	}
}

func checkCreatePayload(repo string, req *oas.ChecksCreateReq) prdomain.CheckRunCreated {
	p := prdomain.CheckRunCreated{
		Repo: repo, HeadSHA: req.HeadSha, Name: req.Name,
		Status: prdomain.CheckStatus(req.Status.Value), Conclusion: prdomain.CheckConclusion(req.Conclusion.Value),
		StartedAt: checkTime(req.StartedAt), CompletedAt: checkTime(req.CompletedAt),
		DetailsURL: checkOpt(req.DetailsURL), ExternalID: checkOpt(req.ExternalID),
	}
	if o, ok := req.Output.Get(); ok {
		p.Output = &prdomain.CheckOutput{Title: &o.Title, Summary: &o.Summary, Text: checkOpt(o.Text)}
		for _, a := range o.Annotations {
			p.Output.Annotations = append(p.Output.Annotations, checkAnnotation(a.Path, a.Message, string(a.AnnotationLevel), a.StartLine, a.EndLine, a.StartColumn, a.EndColumn, a.Title, a.RawDetails))
		}
		for _, image := range o.Images {
			p.Output.Images = append(p.Output.Images, checkImage(image))
		}
	}
	for _, action := range req.Actions {
		p.Actions = append(p.Actions, prdomain.CheckAction(action))
	}
	return p
}

func checkUpdatePayload(repo string, id int64, req *oas.ChecksUpdateReq) prdomain.CheckRunUpdated {
	p := prdomain.CheckRunUpdated{
		Repo: repo, Run: id, Name: checkOpt(req.Name),
		Status: prdomain.CheckStatus(req.Status.Value), Conclusion: prdomain.CheckConclusion(req.Conclusion.Value),
		StartedAt: checkTime(req.StartedAt), CompletedAt: checkTime(req.CompletedAt),
		DetailsURL: checkOpt(req.DetailsURL), ExternalID: checkOpt(req.ExternalID),
	}
	if o, ok := req.Output.Get(); ok {
		p.Output = &prdomain.CheckOutput{Title: checkOpt(o.Title), Summary: &o.Summary, Text: checkOpt(o.Text)}
		for _, a := range o.Annotations {
			p.Output.Annotations = append(p.Output.Annotations, checkAnnotation(a.Path, a.Message, string(a.AnnotationLevel), a.StartLine, a.EndLine, a.StartColumn, a.EndColumn, a.Title, a.RawDetails))
		}
		for _, image := range o.Images {
			p.Output.Images = append(p.Output.Images, checkImage(oas.ChecksCreateReqOutputImagesItem(image)))
		}
	}
	for _, action := range req.Actions {
		p.Actions = append(p.Actions, prdomain.CheckAction(action))
	}
	return p
}

func checkImage(i oas.ChecksCreateReqOutputImagesItem) prdomain.CheckImage {
	return prdomain.CheckImage{Alt: i.Alt, ImageURL: i.ImageURL, Caption: checkOpt(i.Caption)}
}

func checkAnnotation(path, message, level string, start, end int, cs, ce oas.OptInt, title, raw oas.OptString) prdomain.CheckAnnotation {
	return prdomain.CheckAnnotation{
		Path: path, Message: message, Level: prdomain.AnnotationLevel(level), StartLine: start, EndLine: end,
		StartColumn: checkOpt(cs), EndColumn: checkOpt(ce), Title: checkOpt(title), RawDetails: checkOpt(raw),
	}
}

func checkOpt[T any](o interface{ Get() (T, bool) }) *T {
	if v, ok := o.Get(); ok {
		return &v
	}
	return nil
}

func checkTime(o oas.OptDateTime) *time.Time {
	if t, ok := o.Get(); ok {
		// The domain uses UTC whole seconds. A fractional value is refused
		// by the domain rather than silently changing the supplied instant.
		return new(t.UTC())
	}
	return nil
}
