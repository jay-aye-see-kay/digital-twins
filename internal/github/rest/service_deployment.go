package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Deployments and their statuses (card 370, docs/domain-deployments.md): the
// three writes and four reads. Every rule here is believed, from GitHub's
// pinned description, its documentation and what people report of its
// answers; no capture has a deployment.

const (
	scopeRepoDeployment orgdomain.Scope = "repo_deployment"
	// msgNoRefFound is the 422 for a ref GitHub can't find (believed:
	// GitHub's wording as clients report it; no capture).
	msgNoRefFound = "No ref found for: "
	// msgDeploymentContexts is the 409 for a commit whose contexts aren't
	// all successful, before the ref and a full stop (reported, in several
	// repositories' issues: docs/domain-deployments.md#sources).
	msgDeploymentContexts = "Conflict: Commit status checks failed for "
	// msgDeploymentActive is the 422's one error for deleting an active
	// deployment (reported, the same).
	msgDeploymentActive = "We cannot delete an active deployment unless it is the only deployment in a given environment."
	resourceDeployment  = "Deployment"
)

// errDeploymentLost is a written deployment or status the projection can't
// read back.
var errDeploymentLost = errors.New("the written deployment isn't in the projection")

// deploymentReadRepo is the repository of a deployment read as the viewer
// sees it: a private one needs a classic token's repo or repo_deployment
// scope (believed, from the scopes the writes' descriptions name).
func (s *service) deploymentReadRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	if r.Private() {
		return r, x.requireScope(x.notFound, scopeRepo, scopeRepoDeployment)
	}
	return r, nil
}

// deploymentWriteRepo is the repository of a deployment write: a user needs
// push access ("Users with push access can create deployment statuses",
// documented), and an App the deployments permission, which the domain
// checks. One who sees the repository and may not write is refused as a
// status's poster is (statusNeedsPush, believed).
func (s *service) deploymentWriteRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	if err := x.requireAccepted(x.notFound); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	if !auth.IsBot(v) && !r.Permission.AtLeast(orgdomain.Write) {
		return r, s.deploymentNeedsPush(x, r)
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

func (s *service) deploymentNeedsPush(x *exchange, r orgproj.Repo) error {
	if r.Private() {
		return x.notFound()
	}
	return x.unrecorded("a deployment written by a viewer without push access to a public repository")()
}

// deploymentRefusals are the answers to what the domain refuses of a
// deployment write, besides the operation's own cases.
func (s *service) deploymentRefusals(x *exchange, v auth.Viewer, r orgproj.Repo, cases ...refusalCase) refusals {
	return refusals{
		cases: append(cases, refusalCase{err: prdomain.ErrDeploymentUnmodelled, detail: func(err error) error {
			return x.notImplemented(prdomain.DeploymentCase(err))
		}}),
		notAllowed: func() error {
			if auth.IsBot(v) {
				return x.bot()
			}
			return s.deploymentNeedsPush(x, r)
		},
		reference: x.notFound,
	}
}

// deploymentObj is a deployment as REST shows it. A deployment made without
// a payload has an empty object (the description's example).
func (x *exchange) deploymentObj(repo string, d prproj.Deployment) *obj {
	api := x.repoAPI(repo)
	url := api + "/deployments/" + strconv.FormatInt(d.ID, 10)
	payload := json.RawMessage(`{}`)
	if len(d.Payload) > 0 {
		payload = d.Payload
	}
	return newObj().
		set("url", url).set("id", d.ID).set("node_id", d.NodeID()).set("sha", d.SHA).set("ref", d.Ref).set("task", d.Task).
		set("payload", payload).set("original_environment", d.OriginalEnvironment).set("environment", d.Environment).
		set("description", d.Description).set("creator", x.simpleUser(d.Creator.Actor)).
		set("created_at", timestamp(d.CreatedAt)).set("updated_at", timestamp(d.UpdatedAt)).
		set("statuses_url", url+"/statuses").set("repository_url", api).
		set("transient_environment", d.Transient).set("production_environment", d.Production)
}

// deploymentStatusObj is a deployment status as REST shows it. target_url is
// its log_url ("Setting log_url will automatically set target_url to the
// same value", documented; the other way round believed), and a URL or a
// description it was made without is the empty string, the create body's
// default.
//
// payload says the object is a webhook's: there a URL the status was made
// without is left out, as the webhook's schema takes a URI alone
// (docs/domain-deployments.md, DP8).
func (x *exchange) deploymentStatusObj(repo string, st prproj.DeploymentStatus, payload bool) *obj {
	api := x.repoAPI(repo)
	deployment := api + "/deployments/" + strconv.FormatInt(st.DeploymentID, 10)
	text := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	o := newObj().
		set("url", deployment+"/statuses/"+strconv.FormatInt(st.ID, 10)).set("id", st.ID).set("node_id", st.NodeID()).
		set("state", string(st.State)).set("creator", x.simpleUser(st.Creator.Actor)).set("description", text(st.Description)).
		set("environment", st.Environment).set("target_url", text(st.LogURL)).
		set("created_at", timestamp(st.CreatedAt)).set("updated_at", timestamp(st.CreatedAt)).
		set("deployment_url", deployment).set("repository_url", api)
	if !payload || st.EnvironmentURL != nil {
		o.set("environment_url", text(st.EnvironmentURL))
	}
	if !payload || st.LogURL != nil {
		o.set("log_url", text(st.LogURL))
	}
	return o
}

func (s *service) deployment(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, id int) (prproj.Deployment, error) {
	d, err := s.pulls.Deployment(ctx, v, r.ID, int64(id))
	if errors.Is(err, prproj.ErrNotFound) {
		return d, x.notFound()
	}
	if err != nil {
		return d, fmt.Errorf("deployment: %w", err)
	}
	return d, nil
}

// ReposListDeployments is GET /repos/{owner}/{repo}/deployments: the
// repository's deployments, newest first (believed), narrowed by sha, ref,
// task and environment, each matched whole, and paged with a Link header.
func (s *service) ReposListDeployments(ctx context.Context, params oas.ReposListDeploymentsParams) (*oas.ReposListDeploymentsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, err := s.deploymentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	f := prproj.DeploymentFilter{SHA: params.Sha.Value, Ref: params.Ref.Value, Task: params.Task.Value}
	if params.Environment.Value != "" {
		f.Environments = []string{params.Environment.Value}
	}
	all, err := s.pulls.Deployments(ctx, v, r.ID, f, true, pg.args())
	if err != nil {
		return nil, fmt.Errorf("deployments: %w", err)
	}
	objs := []*obj{}
	for _, d := range all.Items {
		objs = append(objs, x.deploymentObj(r.FullName(), d))
	}
	items, err := decodeAll[oas.Deployment](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/deployments", r.ID)
	return &oas.ReposListDeploymentsOKHeaders{Link: optLink(x.link(path, pg, all.Total)), Response: items}, nil
}

// ReposGetDeployment is GET /repos/{owner}/{repo}/deployments/{id}.
func (s *service) ReposGetDeployment(ctx context.Context, params oas.ReposGetDeploymentParams) (oas.ReposGetDeploymentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.deploymentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	d, err := s.deployment(ctx, x, v, r, params.DeploymentID)
	if err != nil {
		return nil, err
	}
	var out oas.Deployment
	if err := decodeInto(x.deploymentObj(r.FullName(), d), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReposCreateDeployment is POST /repos/{owner}/{repo}/deployments: 201 with
// the deployment of the commit the ref names. What it refuses, in order: a
// ref that names nothing (422), a merge that auto_merge would make (not
// implemented), and a commit whose contexts aren't all successful, among
// those required (409, listing every context).
func (s *service) ReposCreateDeployment(ctx context.Context, req *oas.ReposCreateDeploymentReq, params oas.ReposCreateDeploymentParams) (oas.ReposCreateDeploymentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.deploymentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	p, err := s.deploymentPayload(ctx, x, v, r, req)
	if err != nil {
		return nil, err
	}
	ev, err := s.commandEvent(x, v, p, s.deploymentRefusals(x, v, r, refusalCase{err: prdomain.ErrDeploymentContexts, detail: func(err error) error {
		contexts := []*obj{}
		for _, c := range prdomain.RefusedDeploymentContexts(err) {
			contexts = append(contexts, newObj().set("context", c.Context).set("state", string(c.State)))
		}
		x.problem = &problem{status: http.StatusConflict, message: msgDeploymentContexts + p.Ref + ".", docs: x.op.docs, entries: []*obj{
			newObj().set("contexts", contexts).set("resource", resourceDeployment).set("field", "required_contexts").set("code", codeInvalid),
		}}
		return ErrProblem
	}}))
	if err != nil {
		return nil, err
	}
	d, err := s.pulls.Deployment(ctx, v, r.ID, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("%w: deployment %d: %w", errDeploymentLost, ev.Seq, err)
	}
	var out oas.Deployment
	if err := decodeInto(x.deploymentObj(r.FullName(), d), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// deploymentPayload is the event a create-deployment body asks for, with
// GitHub's defaults for what it leaves out: the task "deploy", the
// environment "production" and the description "" (documented).
func (s *service) deploymentPayload(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, req *oas.ReposCreateDeploymentReq) (prdomain.DeploymentCreated, error) {
	p := prdomain.DeploymentCreated{
		Repo: r.FullName(), Ref: req.Ref, Task: prdomain.DefaultDeploymentTask, Environment: prdomain.DefaultDeploymentEnvironment,
		TransientEnvironment: req.TransientEnvironment.Value, RequiredContexts: req.RequiredContexts,
	}
	sha, err := s.deploymentCommit(ctx, x, v, r, req.Ref)
	if err != nil {
		return p, err
	}
	p.SHA = sha
	if req.Task.Set {
		p.Task = req.Task.Value
	}
	if req.Environment.Set {
		p.Environment = req.Environment.Value
	}
	if p.Task == "" || p.Environment == "" {
		return p, x.unrecorded("a deployment with an empty task or environment")()
	}
	empty := ""
	p.Description = &empty
	if req.Description.Set {
		p.Description = nil
		if !req.Description.Null {
			p.Description = &req.Description.Value
		}
	}
	if req.AutoMerge.Set {
		p.AutoMerge = &req.AutoMerge.Value
	}
	if req.ProductionEnvironment.Set {
		p.ProductionEnvironment = &req.ProductionEnvironment.Value
	}
	if req.Payload.Set {
		var raw []byte
		switch req.Payload.Value.Type {
		case oas.ReposCreateDeploymentReqPayload0ReposCreateDeploymentReqPayload:
			raw, err = json.Marshal(req.Payload.Value.ReposCreateDeploymentReqPayload0)
		case oas.StringReposCreateDeploymentReqPayload:
			raw, err = json.Marshal(req.Payload.Value.String)
		}
		if err != nil {
			return p, fmt.Errorf("%w: a deployment's payload: %w", ErrRepresentation, err)
		}
		if p.Payload, err = prdomain.CompactDeploymentPayload(raw); err != nil {
			return p, fmt.Errorf("%w: %w", ErrRepresentation, err)
		}
	}
	return p, nil
}

// deploymentCommit is the commit a deployment's ref names, or the answer to
// one that names none, or that the twin doesn't take.
func (s *service) deploymentCommit(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, ref string) (string, error) {
	for _, prefix := range []string{"refs/", "heads/", "tags/"} {
		if strings.HasPrefix(ref, prefix) {
			return "", x.notImplemented("a deployment of a ref named with its prefix, " + prefix + ": how GitHub then names the deployment's ref isn't known")
		}
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return "", err
	}
	if _, ok := g.Resolve(ref); !ok {
		if _, abbreviated := g.Commit(ref); abbreviated {
			return "", x.notImplemented("a deployment of an abbreviated SHA")
		}
		return "", x.fail(http.StatusUnprocessableEntity, msgNoRefFound+ref)
	}
	c, ok := g.Commit(ref)
	if !ok {
		return "", x.notImplemented("a deployment of a ref that names no commit")
	}
	return c.SHA, nil
}

// ReposDeleteDeployment is DELETE /repos/{owner}/{repo}/deployments/{id}:
// 204, or 422 for an active deployment that isn't the only one.
func (s *service) ReposDeleteDeployment(ctx context.Context, params oas.ReposDeleteDeploymentParams) (oas.ReposDeleteDeploymentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.deploymentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	d, err := s.deployment(ctx, x, v, r, params.DeploymentID)
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.DeploymentDeleted{Repo: r.FullName(), Deployment: d.ID}, s.deploymentRefusals(x, v, r, refusalCase{err: prdomain.ErrDeploymentActive, answer: func() error {
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: x.op.docs, errorTexts: []string{msgDeploymentActive}}
		return ErrProblem
	}}))
	if err != nil {
		return nil, err
	}
	return &oas.ReposDeleteDeploymentNoContent{}, nil
}

// ReposListDeploymentStatuses is GET
// /repos/{owner}/{repo}/deployments/{id}/statuses: the deployment's
// statuses, newest first (believed), paged with a Link header.
func (s *service) ReposListDeploymentStatuses(ctx context.Context, params oas.ReposListDeploymentStatusesParams) (oas.ReposListDeploymentStatusesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, err := s.deploymentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	d, err := s.deployment(ctx, x, v, r, params.DeploymentID)
	if err != nil {
		return nil, err
	}
	all, err := s.pulls.DeploymentStatuses(ctx, v, r.ID, d.ID, true, pg.args())
	if err != nil {
		return nil, fmt.Errorf("deployment statuses: %w", err)
	}
	objs := []*obj{}
	for _, st := range all.Items {
		objs = append(objs, x.deploymentStatusObj(r.FullName(), st, false))
	}
	items, err := decodeAll[oas.DeploymentStatus](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/deployments/%d/statuses", r.ID, d.ID)
	return &oas.ReposListDeploymentStatusesOKHeaders{Link: optLink(x.link(path, pg, all.Total)), Response: items}, nil
}

func (s *service) deploymentStatus(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, deployment, id int64) (*oas.DeploymentStatus, error) {
	st, err := s.pulls.DeploymentStatus(ctx, v, r.ID, deployment, id)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("deployment status: %w", err)
	}
	var out oas.DeploymentStatus
	if err := decodeInto(x.deploymentStatusObj(r.FullName(), st, false), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReposGetDeploymentStatus is GET
// /repos/{owner}/{repo}/deployments/{id}/statuses/{status_id}: a status of
// that deployment, and 404 for another's.
func (s *service) ReposGetDeploymentStatus(ctx context.Context, params oas.ReposGetDeploymentStatusParams) (oas.ReposGetDeploymentStatusRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.deploymentReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	return s.deploymentStatus(ctx, x, v, r, int64(params.DeploymentID), int64(params.StatusID))
}

// ReposCreateDeploymentStatus is POST
// /repos/{owner}/{repo}/deployments/{id}/statuses: 201 with the status and
// its Location. A successful one makes the earlier successful deployments to
// its environment inactive, unless auto_inactive is false or they are
// transient or production ones (documented): each such status is an event of
// its own, by the same actor, that the twin makes next.
func (s *service) ReposCreateDeploymentStatus(ctx context.Context, req *oas.ReposCreateDeploymentStatusReq, params oas.ReposCreateDeploymentStatusParams) (oas.ReposCreateDeploymentStatusRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.deploymentWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	d, err := s.deployment(ctx, x, v, r, params.DeploymentID)
	if err != nil {
		return nil, err
	}
	p := prdomain.DeploymentStatusCreated{Repo: r.FullName(), Deployment: d.ID, State: prdomain.DeploymentStatusState(req.State)}
	empty := ""
	p.Description = &empty
	if req.Description.Set {
		p.Description = &req.Description.Value
		if len([]rune(req.Description.Value)) > prdomain.MaxDeploymentStatusDescription {
			return nil, x.unrecorded("a deployment status whose description is over 140 characters")()
		}
	}
	if req.Environment.Set {
		if req.Environment.Value == "" {
			return nil, x.unrecorded("a deployment status with an empty environment")()
		}
		p.Environment = &req.Environment.Value
	}
	for _, u := range []struct {
		sent oas.OptString
		to   **string
	}{{req.EnvironmentURL, &p.EnvironmentURL}, {req.LogURL, &p.LogURL}, {req.TargetURL, &p.TargetURL}} {
		if u.sent.Set && u.sent.Value != "" {
			*u.to = &u.sent.Value
		}
	}
	if req.AutoInactive.Set {
		p.AutoInactive = &req.AutoInactive.Value
	}
	ev, err := s.commandEvent(x, v, p, s.deploymentRefusals(x, v, r))
	if err != nil {
		return nil, err
	}
	out, err := s.deploymentStatus(ctx, x, v, r, d.ID, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("%w: status %d: %w", errDeploymentLost, ev.Seq, err)
	}
	return &oas.DeploymentStatusHeaders{Location: oas.NewOptString(out.URL), Response: *out}, nil
}
