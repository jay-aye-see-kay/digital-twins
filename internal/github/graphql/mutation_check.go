package graphql

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The check mutations (card 143, docs/checks.md): createCheckRun,
// updateCheckRun, createCheckSuite, rerequestCheckSuite and
// updateCheckSuitePreferences, on the events REST's checks/create,
// checks/update, checks/create-suite, checks/rerequest-suite and
// checks/set-suites-preferences append (cards 140 and 141), through the same
// domain rules. An input maps field for field to the REST body's event, so
// the same write through either API is the same event
// (TestCheckWritesAreTheSameEvent in internal/server).
//
// No capture sends one of these mutations (card 147), so every answer is
// believed: a user's token creating or updating a run or a suite is
// FORBIDDEN in REST's words; an App without checks:write FORBIDDEN
// "Resource not accessible by integration"; another App's run, and a run or
// suite not in the repository, NOT_FOUND as node(id:) words it; a SHA that
// isn't the repository's UNPROCESSABLE in REST's words; the documented
// refusals (a completed run without a conclusion, a stale conclusion, more
// than 50 annotations) UNPROCESSABLE; and what REST answers 501, or with a
// validation error GitHub's GraphQL wording isn't known for,
// NOT_IMPLEMENTED, before anything is appended. Requested actions are kept
// in the event and not read (the webhooks milestone).

// msgCheckAppRequired is REST's refusal of a user's check write (believed
// for GraphQL too).
const msgCheckAppRequired = "You must authenticate via a GitHub App."

// checksWrite is what a check write needs of an installation, as REST's
// optable has it.
var checksWrite = auth.Permissions{{permChecks: levelWrite}} //nolint:gochecknoglobals // a constant set

// fullSHA is a commit's full SHA, as REST's check writes take it.
var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// noCommit is REST's 422 for a SHA that isn't one of the repository's
// commits, as UNPROCESSABLE (believed).
func noCommit(sha string) error { return unprocessable("No commit found for SHA: %s", sha) }

// checkMutationRepo authorizes the target before checking its state or any
// run, suite or App inputs. A user needs userRole, or is refused without
// resolving the repository if the mutation is App-only (userRole is None).
func (r *Resolver) checkMutationRepo(ctx context.Context, mutation, repositoryID string, userRole orgdomain.Permission) (orgproj.Repo, error) {
	if err := r.writeGate(ctx); err != nil {
		return orgproj.Repo{}, err
	}
	g := auth.CredentialFrom(ctx).Installation
	if g == nil && userRole == orgdomain.None {
		return orgproj.Repo{}, forbidden(msgCheckAppRequired)
	}
	repo, err := r.repoOfNode(ctx, repositoryID)
	if err != nil {
		return orgproj.Repo{}, err
	}
	return repo, r.mayWriteRepo(ctx, mutation, repo, repositoryID, userRole)
}

// mayWriteRepo is checkMutationRepo once the repository is found, by id: its
// own, or that of something in it.
func (r *Resolver) mayWriteRepo(ctx context.Context, mutation string, repo orgproj.Repo, id string, userRole orgdomain.Permission) error {
	if g := auth.CredentialFrom(ctx).Installation; g != nil {
		if err := r.checkRepoReach(ctx, g, repo, id); err != nil {
			return err
		}
	} else if !repo.Permission.AtLeast(userRole) {
		return noPermission(viewerOf(ctx), mutation)
	}
	if repo.Archived {
		return notImplementedArg("Mutation." + lowerFirst(mutation) + " in an archived repository")
	}
	return nil
}

// checkRepoReach distinguishes public read access from permission to write.
// A token is bounded by both its own narrowing and its installation's selection.
// id is the node the mutation named, which a private repository's refusal says
// isn't there. A repository it reaches is recorded for requireReach.
func (r *Resolver) checkRepoReach(ctx context.Context, g *orgproj.Grant, repo orgproj.Repo, id string) error {
	covers, err := r.reader.GrantCovers(ctx, g, repo)
	if err != nil {
		return fmt.Errorf("twin: write installation: %w", err)
	}
	if covers {
		if reached := reachedOf(ctx); reached != nil {
			reached[repo.FullName()] = true
		}
		return nil
	}
	if repo.Private() {
		return nodeMissing(id)
	}
	return integrationForbidden()
}

// checkAppWritable matches REST's preflight for writes whose results must
// render an App body. Do not append a run, suite or comment REST can't serve, even if the mutation's selection doesn't ask for the App.
func checkAppWritable(field string, app orgproj.App) error {
	if app.URL == nil || app.Permissions == nil {
		return notImplementedArg("Mutation." + field + " with an App registered without its homepage or permissions")
	}
	return nil
}

// checkCallerWritable is checkAppWritable for the calling token's App: a
// comment, review or thread mutation asks it once the token's grant and reach
// are known, as REST refuses the same write before appending.
func (r *Resolver) checkCallerWritable(ctx context.Context, field string, g *orgproj.Grant) error {
	app, err := r.reader.AppBySlug(ctx, g.App)
	if err != nil {
		return fmt.Errorf("twin: the writing App: %w", err)
	}
	return checkAppWritable(field, app)
}

// checkRefusals are a check mutation's answers to the domain's refusals.
// reference is what an unknown reference names (a SHA or a node).
func checkRefusals(field string, reference func() error) refusals {
	unknown := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	return refusals{
		reference:  reference,
		notAllowed: unknown("a check write the repository doesn't allow"),
		invalid:    unknown("an input the domain refuses"),
		exists:     unknown("a check suite that already exists"),
		cases: []refusalCase{
			{err: prdomain.ErrCheckNeedsApp, answer: func() error { return forbidden(msgCheckAppRequired) }},
			{err: prdomain.ErrCheckPermission, answer: integrationForbidden},
			{err: prdomain.ErrCheckRerequestApp, answer: integrationForbidden},
			{err: prdomain.ErrCheckRunApp, answer: reference},
			{err: prdomain.ErrCheckIncomplete, answer: func() error {
				return unprocessable("A conclusion is required for a completed check run.")
			}},
			{err: prdomain.ErrCheckConclusionStale, answer: func() error {
				return unprocessable("Only GitHub can set a check run's conclusion to stale.")
			}},
			{err: prdomain.ErrCheckTooManyAnnotations, answer: func() error {
				return unprocessable("At most %d annotations are allowed per request.", prdomain.MaxAnnotationsPerRequest)
			}},
			{err: prdomain.ErrCheckUnmodelled, detail: func(err error) error {
				// Name the case, not the append's wrapping of it.
				_, what, _ := strings.Cut(err.Error(), prdomain.ErrCheckUnmodelled.Error()+": ")
				return notImplementedArg("Mutation." + field + ": " + what)
			}},
		},
	}
}

// CreateCheckRun is REST's checks/create: the App's run on a commit, which
// joins (or makes) the App's suite for it.
func (m mutationResolver) CreateCheckRun(ctx context.Context, input model.CreateCheckRunInput) (*model.CreateCheckRunPayload, error) {
	const mutation, field = "CreateCheckRun", "createCheckRun"
	repo, err := m.r.checkMutationRepo(ctx, mutation, input.RepositoryID, orgdomain.None)
	if err != nil {
		return nil, err
	}
	app, err := m.r.reader.AppBySlug(ctx, auth.CredentialFrom(ctx).Installation.App)
	if err != nil {
		return nil, fmt.Errorf("twin: check run App: %w", err)
	}
	if err := checkAppWritable(field, app); err != nil {
		return nil, err
	}
	if !fullSHA.MatchString(input.HeadSha) {
		return nil, noCommit(input.HeadSha)
	}
	p, err := checkRunCreatedOf(field, repo.FullName(), input)
	if err != nil {
		return nil, err
	}
	if err := m.r.checkAnnotationPaths(ctx, field, repo, p.HeadSHA, p.Output); err != nil {
		return nil, err
	}
	ev, err := m.r.commandEvent(ctx, "Mutation."+field, p, checkRefusals(field, func() error { return noCommit(input.HeadSha) }))
	if err != nil {
		return nil, err
	}
	out, err := m.r.writtenCheckRun(ctx, repo, ids.Database(ev.Seq))
	if err != nil {
		return nil, err
	}
	return &model.CreateCheckRunPayload{ClientMutationID: input.ClientMutationID, CheckRun: out}, nil
}

// UpdateCheckRun is REST's checks/update: only the App that made the run
// may change it (another App's run is NOT_FOUND, as REST's 404), and only
// the fields given change; annotations and images are appended.
func (m mutationResolver) UpdateCheckRun(ctx context.Context, input model.UpdateCheckRunInput) (*model.UpdateCheckRunPayload, error) {
	const mutation, field = "UpdateCheckRun", "updateCheckRun"
	repo, err := m.r.checkMutationRepo(ctx, mutation, input.RepositoryID, orgdomain.None)
	if err != nil {
		return nil, err
	}
	missing := func() error { return nodeMissing(input.CheckRunID) }
	kind, repoID, n, err := ids.ParseRepoNode(input.CheckRunID)
	if err != nil || kind != ids.CheckRun || repoID != repo.ID {
		return nil, missing()
	}
	run, err := m.r.pulls.CheckRun(ctx, viewerOf(ctx), repo.ID, n)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, missing()
	}
	if err != nil {
		return nil, fmt.Errorf("twin: check run %d: %w", n, err)
	}
	if !strings.EqualFold(run.App.Slug, auth.CredentialFrom(ctx).Installation.App) {
		return nil, missing()
	}
	if err := checkAppWritable(field, run.App); err != nil {
		return nil, err
	}
	if input.Actions != nil && len(input.Actions) == 0 {
		return nil, notImplementedArg("Mutation." + field + " clearing a check run's actions")
	}
	p, err := checkRunUpdatedOf(field, repo.FullName(), run.ID, input)
	if err != nil {
		return nil, err
	}
	if err := m.r.checkAnnotationPaths(ctx, field, repo, run.HeadSHA, p.Output); err != nil {
		return nil, err
	}
	if err := m.r.command(ctx, "Mutation."+field, p, checkRefusals(field, missing)); err != nil {
		return nil, err
	}
	out, err := m.r.writtenCheckRun(ctx, repo, run.ID)
	if err != nil {
		return nil, err
	}
	return &model.UpdateCheckRunPayload{ClientMutationID: input.ClientMutationID, CheckRun: out}, nil
}

// CreateCheckSuite is REST's checks/create-suite: the App's suite for a
// commit, queued with no runs. If the App has one for the commit already,
// that suite is the answer and nothing is appended (REST's 200, believed
// for GraphQL). An abbreviated SHA is not implemented, as REST's.
func (m mutationResolver) CreateCheckSuite(ctx context.Context, input model.CreateCheckSuiteInput) (*model.CreateCheckSuitePayload, error) {
	const mutation, field = "CreateCheckSuite", "createCheckSuite"
	repo, err := m.r.checkMutationRepo(ctx, mutation, input.RepositoryID, orgdomain.None)
	if err != nil {
		return nil, err
	}
	if !fullSHA.MatchString(input.HeadSha) {
		return nil, notImplementedArg("Mutation." + field + " without its head's full SHA")
	}
	v := viewerOf(ctx)
	c, err := m.r.pulls.Commit(ctx, v, repo.ID, input.HeadSha)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, noCommit(input.HeadSha)
	}
	if err != nil {
		return nil, fmt.Errorf("twin: check suite head commit: %w", err)
	}
	app, err := m.r.reader.AppBySlug(ctx, auth.CredentialFrom(ctx).Installation.App)
	if err != nil {
		return nil, fmt.Errorf("twin: check suite App: %w", err)
	}
	if err := checkAppWritable(field, app); err != nil {
		return nil, err
	}
	s, err := m.r.pulls.CheckSuiteFor(ctx, v, repo.ID, app.ID, c.SHA)
	if errors.Is(err, prproj.ErrNotFound) {
		// The domain also refuses a synthetic test merge's SHA.
		ev, err := m.r.commandEvent(ctx, "Mutation."+field, prdomain.CheckSuiteCreated{Repo: repo.FullName(), HeadSHA: c.SHA},
			checkRefusals(field, func() error { return noCommit(input.HeadSha) }))
		if err != nil {
			return nil, err
		}
		s, err = m.r.pulls.CheckSuite(ctx, v, repo.ID, ids.Child(ev.Seq, 1))
		if err != nil {
			return nil, fmt.Errorf("twin: the check suite just created: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("twin: check suite: %w", err)
	}
	out, err := checkSuiteModel(s)
	if err != nil {
		return nil, err
	}
	return &model.CreateCheckSuitePayload{ClientMutationID: input.ClientMutationID, CheckSuite: out}, nil
}

// RerequestCheckSuite is REST's checks/rerequest-suite: the suite's App, or
// a user with write (FORBIDDEN for one without, believed, as other
// mutations'), sends it back to queued until one of its runs changes.
// Another App is FORBIDDEN as REST's 403. A user's rerequest of a suite of GitHub Actions'
// is a re-run of the workflow run it is, all its jobs, as over REST.
func (m mutationResolver) RerequestCheckSuite(ctx context.Context, input model.RerequestCheckSuiteInput) (*model.RerequestCheckSuitePayload, error) {
	const mutation, field = "RerequestCheckSuite", "rerequestCheckSuite"
	repo, err := m.r.checkMutationRepo(ctx, mutation, input.RepositoryID, orgdomain.Write)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	missing := func() error { return nodeMissing(input.CheckSuiteID) }
	kind, repoID, n, err := ids.ParseRepoNode(input.CheckSuiteID)
	if err != nil || kind != ids.CheckSuite || repoID != repo.ID {
		return nil, missing()
	}
	was, err := m.r.pulls.CheckSuite(ctx, v, repo.ID, n)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, missing()
	}
	if err != nil {
		return nil, fmt.Errorf("twin: check suite %d: %w", n, err)
	}
	rf := checkRefusals(field, missing)
	rf.notAllowed = func() error { return noPermission(v, mutation) }
	var p eventlog.Payload = prdomain.CheckSuiteRerequested{Repo: repo.FullName(), Suite: n}
	if was.WorkflowRun != nil && auth.CredentialFrom(ctx).Installation == nil {
		p = prdomain.WorkflowRunRerequested{Repo: repo.FullName(), Run: was.WorkflowRun.ID}
		// The words of GitHub's refusals here aren't known: each is named.
		rf.cases = append([]refusalCase{{err: prdomain.ErrWorkflowDisabled, detail: rerunRefused(field)}}, rf.cases...)
		rf.cases = append(rf.cases, refusalCase{err: eventlog.ErrInvalid, detail: rerunRefused(field)})
	}
	if err := m.r.command(ctx, "Mutation."+field, p, rf); err != nil {
		return nil, err
	}
	s, err := m.r.pulls.CheckSuite(ctx, v, repo.ID, n)
	if err != nil {
		return nil, fmt.Errorf("twin: the check suite rerequested: %w", err)
	}
	out, err := checkSuiteModel(s)
	if err != nil {
		return nil, err
	}
	return &model.RerequestCheckSuitePayload{ClientMutationID: input.ClientMutationID, CheckSuite: out}, nil
}

// rerunRefused names why a workflow run can't be run again.
func rerunRefused(field string) func(error) error {
	return func(err error) error {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to re-running a workflow run that it refuses: " + err.Error())
	}
}

// UpdateCheckSuitePreferences is REST's checks/set-suites-preferences: an
// admin (an App's with administration=write) sets whether a push makes a
// suite for each App named; the Apps not named keep theirs. An appId is the
// App's node ID: one that names no App is NOT_FOUND as node(id:) words it
// (believed). An empty list appends nothing, as REST's.
func (m mutationResolver) UpdateCheckSuitePreferences(ctx context.Context, input model.UpdateCheckSuitePreferencesInput) (*model.UpdateCheckSuitePreferencesPayload, error) {
	const mutation, field = "UpdateCheckSuitePreferences", "updateCheckSuitePreferences"
	repo, err := m.r.checkMutationRepo(ctx, mutation, input.RepositoryID, orgdomain.Admin)
	if err != nil {
		return nil, err
	}
	p := prdomain.CheckSuitePreferencesSet{Repo: repo.FullName()}
	for _, pref := range input.AutoTriggerPreferences {
		id, err := m.r.appOfNode(ctx, pref.AppID)
		if err != nil {
			return nil, err
		}
		p.AutoTriggerChecks = append(p.AutoTriggerChecks, prdomain.AutoTrigger{AppID: id, Setting: pref.Setting})
	}
	v := viewerOf(ctx)
	if len(p.AutoTriggerChecks) > 0 {
		rf := checkRefusals(field, func() error { return notImplementedArg("Mutation." + field + " naming an App the twin doesn't know") })
		rf.notAllowed = func() error { return noPermission(v, mutation) }
		if err := m.r.command(ctx, "Mutation."+field, p, rf); err != nil {
			return nil, err
		}
	}
	after, err := m.r.reader.RepoByID(ctx, v, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the repository: %w", err)
	}
	out, err := repoModel(after, v)
	if err != nil {
		return nil, err
	}
	return &model.UpdateCheckSuitePreferencesPayload{ClientMutationID: input.ClientMutationID, Repository: out}, nil
}

// appOfNode is the database ID of an App visible to the caller, or
// node(id:)'s NOT_FOUND. Administering a repository doesn't grant visibility
// into private Apps, even if they are installed there.
func (r *Resolver) appOfNode(ctx context.Context, id string) (int64, error) {
	kind, n, err := ids.ParseNode(id)
	if err != nil || kind != ids.App {
		return 0, nodeMissing(id)
	}
	a, err := r.reader.AppByID(ctx, n)
	if errors.Is(err, orgproj.ErrNotFound) {
		return 0, nodeMissing(id)
	}
	if err != nil {
		return 0, fmt.Errorf("twin: App %d: %w", n, err)
	}
	sees, err := r.reader.SeesApp(ctx, viewerOf(ctx), a)
	if err != nil {
		return 0, fmt.Errorf("twin: App %d visibility: %w", n, err)
	}
	if !sees {
		return 0, nodeMissing(id)
	}
	return a.ID, nil
}

// writtenCheckRun reads a run just written back, as the viewer sees it.
func (r *Resolver) writtenCheckRun(ctx context.Context, repo orgproj.Repo, id int64) (*model.CheckRun, error) {
	run, err := r.pulls.CheckRun(ctx, viewerOf(ctx), repo.ID, id)
	if err != nil {
		return nil, fmt.Errorf("twin: the check run written: %w", err)
	}
	return checkRunModel(run, repo.FullName())
}

// checkAnnotationPaths refuses annotations REST couldn't show (its
// blob_href is the blob at the path in the run's commit), as REST's check
// writes refuse them before appending, so a run written over GraphQL reads
// over REST too. The domain checks the rest of an annotation's shape.
func (r *Resolver) checkAnnotationPaths(ctx context.Context, field string, repo orgproj.Repo, sha string, output *prdomain.CheckOutput) error {
	if output == nil || len(output.Annotations) == 0 || len(output.Annotations) > prdomain.MaxAnnotationsPerRequest {
		return nil
	}
	g, err := r.pulls.GitObjects(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return fail(err, "Could not resolve to a Repository.")
	}
	c, ok := g.Store.Object(sha)
	if !ok || c.Kind != gitmodel.KindCommit {
		return noCommit(sha)
	}
	for _, a := range output.Annotations {
		if a.Path == "" {
			continue // a missing path is the domain's to refuse
		}
		o, found, err := walkPath(g.Store, c, strings.Trim(a.Path, "/"))
		if err != nil {
			return err
		}
		if !found || o.Kind != gitmodel.KindBlob {
			return notImplementedArg("Mutation." + field + " with an annotation whose path isn't a file at the run's commit")
		}
	}
	return nil
}

// checkRunCreatedOf is createCheckRun's input as the event REST's
// checks/create body makes.
func checkRunCreatedOf(field, repo string, in model.CreateCheckRunInput) (prdomain.CheckRunCreated, error) {
	times, err := checkRunTimesOf(field, in.StartedAt, in.CompletedAt)
	if err != nil {
		return prdomain.CheckRunCreated{}, err
	}
	return prdomain.CheckRunCreated{
		Repo: repo, HeadSHA: in.HeadSha, Name: in.Name,
		Status: checkStatusOf(in.Status), Conclusion: checkConclusionOf(in.Conclusion),
		StartedAt: times.startedAt, CompletedAt: times.completedAt, DetailsURL: in.DetailsURL, ExternalID: in.ExternalID,
		Output: checkOutputOf(in.Output), Actions: checkActionsOf(in.Actions),
	}, nil
}

// checkRunUpdatedOf is updateCheckRun's input as the event REST's
// checks/update body makes.
func checkRunUpdatedOf(field, repo string, run int64, in model.UpdateCheckRunInput) (prdomain.CheckRunUpdated, error) {
	times, err := checkRunTimesOf(field, in.StartedAt, in.CompletedAt)
	if err != nil {
		return prdomain.CheckRunUpdated{}, err
	}
	return prdomain.CheckRunUpdated{
		Repo: repo, Run: run, Name: in.Name,
		Status: checkStatusOf(in.Status), Conclusion: checkConclusionOf(in.Conclusion),
		StartedAt: times.startedAt, CompletedAt: times.completedAt, DetailsURL: in.DetailsURL, ExternalID: in.ExternalID,
		Output: checkOutputOf(in.Output), Actions: checkActionsOf(in.Actions),
	}, nil
}

// checkStatusOf is a RequestableCheckStatusState as the event's status
// (REST's spelling); "" for none. The domain refuses Actions' own.
func checkStatusOf(s *model.RequestableCheckStatusState) prdomain.CheckStatus {
	if s == nil {
		return ""
	}
	return prdomain.CheckStatus(strings.ToLower(string(*s)))
}

// checkConclusionOf is a CheckConclusionState as the event's conclusion;
// "" for none. The domain refuses stale and Actions' startup failure.
func checkConclusionOf(c *model.CheckConclusionState) prdomain.CheckConclusion {
	if c == nil {
		return ""
	}
	return prdomain.CheckConclusion(strings.ToLower(string(*c)))
}

type checkRunTimes struct {
	startedAt, completedAt *time.Time
}

// checkRunTimesOf preserves omitted timestamps when mapping a check run input.
func checkRunTimesOf(field string, startedAt, completedAt *string) (checkRunTimes, error) {
	var times checkRunTimes
	if startedAt != nil {
		t, err := checkTimeOf(field, "startedAt", *startedAt)
		if err != nil {
			return checkRunTimes{}, err
		}
		times.startedAt = new(t)
	}
	if completedAt != nil {
		t, err := checkTimeOf(field, "completedAt", *completedAt)
		if err != nil {
			return checkRunTimes{}, err
		}
		times.completedAt = new(t)
	}
	return times, nil
}

// checkTimeOf is a DateTime input in UTC, as REST's; one that isn't
// ISO 8601 with a zone is not implemented (what GitHub accepts isn't
// known). A fractional second is the domain's to refuse.
func checkTimeOf(field, arg, s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, notImplementedArg("Mutation." + field + "(input: {" + arg + "}) not in ISO 8601 with a zone")
	}
	return t.UTC(), nil
}

// checkOutputOf is a CheckRunOutput as the event's output. GraphQL's
// requires a title on update too, so an update always gives one.
func checkOutputOf(o *model.CheckRunOutput) *prdomain.CheckOutput {
	if o == nil {
		return nil
	}
	out := &prdomain.CheckOutput{Title: new(o.Title), Summary: new(o.Summary), Text: o.Text}
	for _, a := range o.Annotations {
		ca := prdomain.CheckAnnotation{
			Path: a.Path, Message: a.Message, Level: prdomain.AnnotationLevel(strings.ToLower(string(a.AnnotationLevel))),
			Title: a.Title, RawDetails: a.RawDetails,
		}
		if l := a.Location; l != nil {
			ca.StartLine, ca.EndLine, ca.StartColumn, ca.EndColumn = l.StartLine, l.EndLine, l.StartColumn, l.EndColumn
		}
		out.Annotations = append(out.Annotations, ca)
	}
	for _, im := range o.Images {
		out.Images = append(out.Images, prdomain.CheckImage{Alt: im.Alt, ImageURL: im.ImageURL, Caption: im.Caption})
	}
	return out
}

// checkActionsOf is the requested actions, kept for the webhooks milestone.
func checkActionsOf(as []*model.CheckRunAction) []prdomain.CheckAction {
	if len(as) == 0 {
		return nil // as REST's: none given is none, not an empty list
	}
	out := make([]prdomain.CheckAction, 0, len(as))
	for _, a := range as {
		out = append(out, prdomain.CheckAction{Label: a.Label, Description: a.Description, Identifier: a.Identifier})
	}
	return out
}
